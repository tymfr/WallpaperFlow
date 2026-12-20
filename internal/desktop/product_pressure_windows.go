package desktop

import (
	"context"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The UI samples at most once every two seconds. Workers see only the
// reason code. No process names, titles or samples are persisted.
const (
	pressureClear uint32 = iota
	pressureMeeting
	pressureGame
	pressurePresenting
	pressureFull
	pressureMemory
	pressureCPU
	pressureSettling
)

type systemTimes struct{ idle, total uint64 }

func (s systemTimes) utilization(prev systemTimes) int {
	if prev.total == 0 || s.total <= prev.total || s.idle < prev.idle || s.idle-prev.idle > s.total-prev.total {
		return -1
	}
	return int(100*(1-float64(s.idle-prev.idle)/float64(s.total-prev.total)) + .5)
}
func sampleSystemTimes() systemTimes {
	var idle, kernelTime, userTime windows.Filetime
	ok, _, _ := kernel.NewProc("GetSystemTimes").Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernelTime)), uintptr(unsafe.Pointer(&userTime)))
	if ok == 0 {
		return systemTimes{}
	}
	ticks := func(v windows.Filetime) uint64 { return uint64(v.HighDateTime)<<32 | uint64(v.LowDateTime) }
	// Windows includes idle time in the kernel counter.
	return systemTimes{ticks(idle), ticks(kernelTime) + ticks(userTime)}
}

type systemPressure struct {
	foreground uint32
	cpu        int
	memoryLoad uint32
	available  uint64
}

func foregroundPressure(front string, full bool, state uint32) uint32 {
	switch {
	case appMatches(meetingApps, front):
		return pressureMeeting
	case state == 3:
		return pressureGame
	case state == 4:
		return pressurePresenting
	case full:
		return pressureFull
	}
	return pressureClear
}
func sampleForegroundPressure() uint32 {
	front, full := foregroundRuleApp()
	var state uint32
	if hr, _, _ := shell.NewProc("SHQueryUserNotificationState").Call(uintptr(unsafe.Pointer(&state))); hr != 0 {
		state = 0
	}
	return foregroundPressure(front, full, state)
}

type pressureGuard struct {
	next, quietSince time.Time
	previous         systemTimes
	hot              int
	cause            uint32
}

func (g *pressureGuard) observe(now time.Time, s systemPressure) uint32 {
	if s.cpu >= 85 {
		g.hot = min(g.hot+1, 3)
	} else {
		g.hot = 0
	}
	reason := s.foreground
	if reason == pressureClear {
		switch {
		case s.memoryLoad >= 90 && s.available <= 512<<20 || g.cause == pressureMemory && s.memoryLoad >= 85 && s.available < 896<<20:
			reason = pressureMemory
		case g.hot >= 3 || g.cause == pressureCPU && s.cpu >= 68:
			reason = pressureCPU
		}
	}
	if reason != pressureClear {
		g.cause = reason
		g.quietSince = time.Time{}
		return reason
	}
	if g.cause == pressureClear {
		return pressureClear
	}
	if g.quietSince.IsZero() || now.Before(g.quietSince) {
		g.quietSince = now
	}
	if now.Sub(g.quietSince) < 10*time.Second {
		return pressureSettling
	}
	g.cause = pressureClear
	return pressureClear
}

var pressureUI pressureGuard
var activePressure atomic.Uint32
var pressureSampling atomic.Bool

func productPressureReset() {
	pressureUI = pressureGuard{next: time.Now().Add(time.Second)}
	pressureSampling.Store(false)
	activePressure.Store(pressureClear)
}
func productPressureTick(now time.Time) {
	if now.Before(pressureUI.next) {
		return
	}
	pressureUI.next = now.Add(2 * time.Second)
	times := sampleSystemTimes()
	p := systemPressure{cpu: times.utilization(pressureUI.previous), foreground: sampleForegroundPressure()}
	pressureUI.previous = times
	var memory struct {
		Size, Load       uint32
		Total, Available uint64
		Other            [5]uint64
	}
	memory.Size = uint32(unsafe.Sizeof(memory))
	if ok, _, _ := kernel.NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&memory))); ok != 0 {
		p.memoryLoad, p.available = memory.Load, memory.Available
	}
	activePressure.Store(pressureUI.observe(now, p))
	pressureSampling.Store(true)
}
func productBusy() bool { return activePressure.Load() != pressureClear }
func productBusyReason() string {
	switch activePressure.Load() {
	case pressureMeeting:
		return "会议应用在前台，已暂停"
	case pressureGame:
		return "全屏游戏中，已暂停"
	case pressurePresenting:
		return "演示中，已暂停"
	case pressureFull:
		return "全屏应用在前台，已暂停"
	case pressureMemory:
		return "可用内存不足，已暂停"
	case pressureCPU:
		return "系统负载较高，已暂停"
	case pressureSettling:
		return "等待负载稳定，已暂停"
	}
	return ""
}

// Background-only workers wait without holding an inference slot or
// transaction. A cancelled worker must not depend on the UI timer to exit.
func waitMaintenance(ctx context.Context) error {
	if !productBusy() {
		return ctx.Err()
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for productBusy() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
	return ctx.Err()
}

func init() {
	english["全屏游戏中，已暂停"] = "Paused during full-screen gaming"
	english["演示中，已暂停"] = "Paused during a presentation"
	english["全屏应用在前台，已暂停"] = "Paused for a full-screen app"
	english["可用内存不足，已暂停"] = "Paused due to low memory"
	english["系统负载较高，已暂停"] = "Paused due to high CPU load"
	english["等待负载稳定，已暂停"] = "Waiting for the system to settle"
}
