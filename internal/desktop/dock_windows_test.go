package desktop

import (
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestSnapRight(t *testing.T) {
	primary := rect{0, 0, 1920, 1032}
	right := rect{1920, -356, 4480, 1036}
	for _, tc := range []struct {
		win, work, want rect
		ok              bool
	}{
		{rect{1200, 10, 1880, 640}, primary, rect{}, false},
		{rect{1224, 10, 1904, 640}, primary, rect{1240, 10, 1920, 640}, true},
		{rect{1360, -40, 2040, 590}, primary, rect{1240, 0, 1920, 630}, true},
		{rect{1360, -40, 2040, 590}, right, rect{}, false},
		{rect{3810, -311, 4490, 319}, right, rect{3800, -311, 4480, 319}, true},
		{rect{3810, 600, 4490, 1230}, right, rect{3800, 406, 4480, 1036}, true},
		{rect{-684, -40, -4, 590}, rect{-1920, -120, 0, 960}, rect{-680, -40, 0, 590}, true},
	} {
		if got, ok := snapRight(tc.win, tc.work); got != tc.want || ok != tc.ok {
			t.Errorf("snap %v in %v got %v %v", tc.win, tc.work, got, ok)
		}
	}
}

func TestHoverAndLeave(t *testing.T) {
	d := edgeDock{tab: 1, folded: true, waitForLeave: true, panel: rect{1240, 200, 1920, 830}}
	edge := point{1919, 510}
	d.drop = edge
	inside := point{1550, 360}
	outside := point{1100, 510}
	now := time.Now()
	if d.shouldToggle(edge, now) || d.shouldToggle(edge, now.Add(time.Second)) {
		t.Fatal("drop immediately reopened")
	}
	moved := point{1919, 540}
	if d.shouldToggle(moved, now) || !d.shouldToggle(moved, now.Add(edgeHover)) {
		t.Fatal("could not approach handle along the edge")
	}
	d.shouldToggle(inside, now)
	if d.shouldToggle(edge, now) || d.shouldToggle(edge, now.Add(100*time.Millisecond)) || d.shouldToggle(point{1921, 510}, now.Add(time.Second)) {
		t.Fatal("passing into the other display should not reveal")
	}
	if d.shouldToggle(edge, now) || !d.shouldToggle(edge, now.Add(edgeHover)) {
		t.Fatal("hover failed")
	}
	d.folded = false
	d.since = time.Time{}
	if d.shouldToggle(outside, now) || d.shouldToggle(inside, now.Add(time.Second)) {
		t.Fatal("returned inside but folded")
	}
	if d.shouldToggle(outside, now) || !d.shouldToggle(outside, now.Add(edgeLeave)) {
		t.Fatal("leave failed")
	}
	d.moving = true
	if d.shouldToggle(outside, now.Add(time.Second)) {
		t.Fatal("folded during a drag")
	}
}

func TestEdgeWindows(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	if err := register(edgeClass, edgeProc, 0); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	var err error
	mainWindow, err = createWindow(0x08000080, "STATIC", "", wsPopup, -18000, -18000, 670, 592, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		dock.detach()
		user.NewProc("DestroyWindow").Call(mainWindow)
		mainWindow = 0
	}()
	visible := func(h uintptr) bool { v, _, _ := user.NewProc("IsWindowVisible").Call(h); return v != 0 }
	where := func(h uintptr) rect {
		var r rect
		user.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&r)))
		return r
	}
	// Exercise actual Win32 show/hide transitions offscreen without moving the mouse.
	target := rect{-18000, -18000, -17330, -17408}
	dock.attach(target, point{})
	if !dock.folded || visible(mainWindow) || !visible(dock.tab) || where(dock.tab) != dock.tabRect() {
		t.Fatal("fold failed", dock, where(dock.tab))
	}
	send(dock.tab, 0x201, 0, 0)
	if dock.folded || !visible(mainWindow) || visible(dock.tab) || where(mainWindow) != target {
		t.Fatal("reveal failed", dock, where(mainWindow))
	}
	dock.since = time.Now().Add(-time.Second)
	panelProc(mainWindow, wmTimer, edgeTimer, 0)
	if !dock.folded || visible(mainWindow) {
		t.Fatal("timer failed to fold")
	}
	dock.reveal()
	dock.moving = true
	dock.finishMove()
	if dock.tab != 0 || dock.moving || !visible(mainWindow) {
		t.Fatal("failed to undock")
	}
}
