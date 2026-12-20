package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPressureHysteresis(t *testing.T) {
	var g pressureGuard
	now := time.Unix(100, 0)
	sample := func(offset int, s systemPressure, want uint32) {
		t.Helper()
		if v := g.observe(now.Add(time.Duration(offset)*time.Second), s); v != want {
			t.Fatalf("%ds: got %d, want %d", offset, v, want)
		}
	}
	sample(0, systemPressure{cpu: 90}, pressureClear)
	sample(2, systemPressure{cpu: 90}, pressureClear)
	sample(4, systemPressure{cpu: 90}, pressureCPU)
	sample(6, systemPressure{cpu: 72}, pressureCPU)
	sample(8, systemPressure{cpu: 30}, pressureSettling)
	sample(14, systemPressure{foreground: foregroundPressure("ms-teams.exe", false, 5)}, pressureMeeting)
	sample(16, systemPressure{}, pressureSettling)
	sample(18, systemPressure{foreground: foregroundPressure("unknown", false, 3)}, pressureGame)
	sample(20, systemPressure{foreground: foregroundPressure("powerpnt", true, 4)}, pressurePresenting)
	sample(22, systemPressure{foreground: foregroundPressure("player.exe", true, 5)}, pressureFull)
	sample(24, systemPressure{}, pressureSettling)
	sample(33, systemPressure{}, pressureSettling)
	sample(34, systemPressure{}, pressureClear)
	sample(36, systemPressure{memoryLoad: 95, available: 200 << 20}, pressureMemory)
	sample(38, systemPressure{memoryLoad: 87, available: 780 << 20}, pressureMemory)
	sample(40, systemPressure{memoryLoad: 78, available: 1200 << 20}, pressureSettling)
	sample(51, systemPressure{cpu: -1}, pressureClear)
	if (systemTimes{25, 200}).utilization(systemTimes{5, 100}) != 80 || (systemTimes{25, 200}).utilization(systemTimes{30, 199}) != -1 || (systemTimes{}).utilization(systemTimes{}) != -1 {
		t.Fatal("invalid CPU delta")
	}
}
func TestPressureAIReleaseAndCancel(t *testing.T) {
	privateTest(t)
	productPressureReset()
	defer productPressureReset()
	aiRuntimeStart()
	defer aiRuntimeStop()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	a := &aiAnalyzer{ctx: ctx}
	defer a.release()
	if e := a.enter(); e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	a.lastInference = now
	a.releaseIdle(now.Add(time.Second))
	if !a.held {
		t.Fatal("eager release")
	}
	a.releaseIdle(now.Add(3 * time.Second))
	if a.held || len(aiSlot) > 0 {
		t.Fatal("idle slot not released")
	}
	if e := a.enter(); e != nil {
		t.Fatal(e)
	}
	activePressure.Store(pressureMeeting)
	pressureSampling.Store(true)
	if aiWaitReason(aiState{}) != "" {
		t.Fatal("manual fullscreen opt-out ignored")
	}
	if !productBusy() || !productLowEffects() || productLimit() != 2 || aiWaitReason(aiState{Background: true}) == "" {
		t.Fatal("missing protection")
	}
	var paused bool
	e := a.wait(true, func(s string) {
		paused = s != "" && !a.held && len(aiSlot) == 0
		cancel()
	})
	if !paused || !errors.Is(e, context.Canceled) {
		t.Fatal("wait did not release or cancel", paused, e)
	}
	productPressureReset()
	if productBusy() || productBusyReason() != "" {
		t.Fatal("stuck pressure")
	}
}

func TestPressureAIResume(t *testing.T) {
	privateTest(t)
	productPressureReset()
	defer productPressureReset()
	aiRuntimeStart()
	defer aiRuntimeStop()
	pressureSampling.Store(true)
	activePressure.Store(pressureFull)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	a := &aiAnalyzer{ctx: ctx}
	defer a.release()
	if e := a.enter(); e != nil {
		t.Fatal(e)
	}
	n := 0
	if e := a.wait(true, func(string) { n++; activePressure.Store(pressureClear) }); e != nil || n != 1 || a.held {
		t.Fatal("did not continue after quiet period", e, n)
	}
	if e := a.enter(); e != nil || !a.held {
		t.Fatal("cannot acquire inference slot", e)
	}
}

func TestPressureDeferredCacheMaintenance(t *testing.T) {
	productPressureReset()
	defer productPressureReset()
	base := t.TempDir()
	dir := filepath.Join(base, "thumbs-v1")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	p := filepath.Join(dir, strings.Repeat("b", 64)+".jpg")
	if e := os.WriteFile(p, []byte("test"), 0600); e != nil {
		t.Fatal(e)
	}
	activePressure.Store(pressureGame)
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	_, e := measureCaches(ctx, base, 1, nil)
	cancel()
	if !errors.Is(e, context.DeadlineExceeded) {
		t.Fatal(e)
	}
	if _, e = os.Stat(p); e != nil {
		t.Fatal("removed during game")
	}
	ctx, cancel = context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, e := measureCaches(ctx, base, 1, nil); done <- e }()
	activePressure.Store(pressureClear)
	if e = <-done; e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(p); !os.IsNotExist(e) {
		t.Fatal("maintenance did not resume")
	}
}

func TestPressureDefersDatabase(t *testing.T) {
	privateTest(t)
	old := needsSetup
	needsSetup = false
	defer func() { needsSetup = old }()
	productStart()
	defer productStop()
	pressureUI.next = time.Now().Add(time.Hour)
	product.nextInspect = time.Now().Add(-time.Minute)
	activePressure.Store(pressurePresenting)
	productTick()
	if product.inspecting != nil {
		t.Fatal("database scan during presentation")
	}
	activePressure.Store(pressureClear)
	productTick()
	if product.inspecting == nil {
		t.Fatal("queued maintenance not resumed")
	}
}
