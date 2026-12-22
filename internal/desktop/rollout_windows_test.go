package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"photo-rotator/internal/release"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSpotlightEligibility(t *testing.T) {
	c := ratingFixture(t)
	now := time.Now()
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	for _, key := range c.paths {
		c.rows[key].Added = now.Unix()
	}
	b.Added = now.AddDate(0, 0, -31).Unix()
	for i, row := range []*catalogRow{a, b} {
		src, _ := ratingSource(row.Path)
		if e := savePhotoRating(row.Path, src, []int{40, 97}[i], false); e != nil {
			t.Fatal(e)
		}
	}
	for mode := range spotNames {
		out := spotList(context.Background(), c, mode, 2, now)
		seen := map[string]bool{}
		for _, p := range out {
			if p.row.Digest == a.Digest || seen[p.row.Digest] {
				t.Fatalf("veto or duplicate %d", mode)
			}
			seen[p.row.Digest] = true
		}
		if (mode == spotRare || mode == spotHall) && !seen[b.Digest] {
			t.Fatal("high score absent", mode)
		}
		if (mode == spotReview || mode == spotNew) && seen[b.Digest] {
			t.Fatal("unexpected", mode)
		}
		if mode == spotPair && len(out) != 2 {
			t.Fatal("pair")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if len(spotList(ctx, c, 0, 2, now)) != 0 {
		t.Fatal("stale result")
	}
}
func TestSpotlightNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !spotRegistered {
		if e := register(spotClass, spotProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		spotRegistered = true
	}
	h, e := createWindow(0x08000080, spotClass, "", wsPopup|0x02000000, -18000, -18000, 952, 618, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	prior := mainWindow
	defer func() { mainWindow = prior }()
	mainWindow = h
	setupSpot(h)
	defer closeSpot()
	u := spot
	for _, i := range []int{spotHall, spotReview, spotLike, spotToday} {
		send(u.buttons[spotTab+uintptr(i)], 0xf5, 0, 0)
	}
	until := time.Now().Add(time.Second * 6)
	for time.Now().Before(until) {
		u.tick()
		if u.pending == nil && len(u.picks) > 0 && u.thumbs.get(u.picks[0].row.Thumb) != nil {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if u.mode != spotToday || len(u.picks) < 2 {
		t.Fatal("page", u.mode, len(u.picks))
	}
	if out := os.Getenv("WF_SPOT_CAPTURE"); out != "" {
		time.Sleep(250 * time.Millisecond)
		user.NewProc("ShowWindow").Call(h, 4)
		capturePlayer(t, out, 952, 618)
	}
	prefs.Safety = true
	u.tick()
	if spotWindow() != 0 {
		t.Fatal("lock")
	}
}
func TestTransferOnlyPreferences(t *testing.T) {
	deskSession(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(dataPath("ai-settings.json"), aiSettings{Battery: true, Pair: 2, Affinity: map[string]int{"old": 8}}); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(dataPath("dna.json"), dnaConfig{Enabled: false}); e != nil {
		t.Fatal(e)
	}
	if e := prefs.save(); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(dataPath("settings.json"))
	favorites, _ := os.ReadFile(dataPath("preferences.json"))
	f := tasteFile{Profile: "旅行", Ratings: []photoRating{{Score: 95, Digest: "synthetic"}}, Profiles: map[string]tasteFile{"自然": {Profile: "自然"}}}
	a, e := sealTaste(f, [8]int{2}, map[string]int{"sea": 21})
	if e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(t.TempDir(), "taste.wfbak")
	pass := []byte("test-local-key-756")
	if e = exportOffline(path, pass, a); e != nil {
		t.Fatal(e)
	}
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte("synthetic")) {
		t.Fatal("plaintext")
	}
	if _, e = importOffline(path, []byte("wrong secret")); e == nil {
		t.Fatal("wrong password")
	}
	a, e = importOffline(path, pass)
	if e != nil {
		t.Fatal(e)
	}
	if e = stageRestore(appBase, a, nil, 7, func(int, int) bool { return true }); e != nil {
		t.Fatal(e)
	}
	if e = applyScheduledRestore(appBase); e != nil {
		t.Fatal(e)
	}
	var after tasteFile
	var ai aiSettings
	var cfg dnaConfig
	if readJSON("taste.json", &after) != nil || len(after.Profiles) != 1 || after.Ratings[0].Score != 95 || readJSON("ai-settings.json", &ai) != nil || !ai.Battery || ai.Pair != 2 || ai.Affinity["sea"] != 21 || readJSON("dna.json", &cfg) != nil || cfg.Enabled || cfg.Weights[0] != 2 {
		t.Fatal("policy or preferences lost")
	}
	for name, old := range map[string][]byte{"settings.json": before, "preferences.json": favorites} {
		now, _ := os.ReadFile(dataPath(name))
		if len(now) == 0 || !bytes.Equal(old, now) {
			t.Fatal("overwrote", name)
		}
	}
	if len(archiveList(appBase)) == 0 {
		t.Fatal("no fallback")
	}
	a.Payload.Files["settings.json"] = json.RawMessage("{}")
	if _, e = archiveSeal(a.Payload); e == nil {
		t.Fatal("extra file")
	}
	f.Ratings[0].Score = 101
	if _, e = sealTaste(f, [8]int{}, nil); e == nil {
		t.Fatal("rating")
	}
}
func TestExitUpgradeAndCrashPolicy(t *testing.T) {
	deskSession(t)
	p := defaultPolicy
	p.Silent, p.Check, p.Download = true, true, true
	var major int
	if _, e := fmt.Sscanf(productVersion, "%d.", &major); e != nil {
		t.Fatal(e)
	}
	future := fmt.Sprintf("%d.2.3", major+1)
	file := "WallpaperFlow-" + future + "-x64.msi"
	v := githubVersion{Result: release.Result{Manifest: release.Manifest{Version: future, Product: "WallpaperFlow", File: file, SHA256: strings.Repeat("a", 64)}, Newer: true, Path: dataPath(filepath.Join("updates", file))}}
	if !exitUpdateReady(v, p) || exitUpdateReady(v, defaultPolicy) {
		t.Fatal("consent")
	}
	v.Path = dataPath(file)
	if exitUpdateReady(v, p) || release.VerifyPublisher(v.Path) == nil {
		t.Fatal("untrusted")
	}
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	prev, repeat := databaseRecoveryPending, repeatedFailure
	defer func() { databaseRecoveryPending, repeatedFailure = prev, repeat }()
	sessionMarker(appBase)
	if repeatedFailure {
		t.Fatal("clean boot")
	}
	sessionMarker(appBase)
	if repeatedFailure || !databaseRecoveryPending {
		t.Fatal("first interruption")
	}
	clearSession := sessionMarker(appBase)
	if !repeatedFailure || failedSessions(dataPath("session-active.dat"), time.Now().Add(15*time.Minute)) != 0 {
		t.Fatal("repeat guard")
	}
	clearSession()
	sessionMarker(appBase)()
	if databaseRecoveryPending || repeatedFailure {
		t.Fatal("normal exit")
	}
}
