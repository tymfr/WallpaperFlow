package desktop

import (
	"math"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"photo-rotator/internal/art"
)

func TestMiniPresentation(t *testing.T) {
	before := miniExtra
	defer func() { miniExtra = before }()
	for _, size := range []int{80, 100, 120} {
		configureMini(size, 75, false)
		if scaled(miniW) != int32((size*miniW+50)/100) {
			t.Fatal("width", size, scaled(miniW))
		}
		prev := int32(0)
		for _, key := range playerKeys {
			r := miniKeyBounds(key)
			if r.Left <= prev || r.Right >= scaled(miniW) || r.Top < 1 || r.Bottom >= scaled(miniH) {
				t.Fatal("buttons overlap", r)
			}
			w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
			dark := art.PlayerPixelsStyled(int(r.Left), int(r.Top), w, h, key.icon, false, false, false, size, false)
			light := art.PlayerPixelsStyled(int(r.Left), int(r.Top), w, h, key.icon, false, false, false, size, true)
			if slices.Equal(dark, light) || len(dark) != w*h || len(light) != w*h {
				t.Fatal("theme missing")
			}
			prev = r.Right
		}
	}
	configureMini(0, 0, false)
	if miniExtra.opacity != 100 || scaled(100) != 100 {
		t.Fatal("default size")
	}
	configureMini(120, 1, true)
	if miniExtra.opacity != 50 || !miniExtra.light {
		t.Fatal("opacity bounds")
	}
	miniProgress(5)
	if miniExtra.fraction != 1 {
		t.Fatal("fraction overflow")
	}
	miniProgress(math.NaN())
	if miniExtra.fraction != -1 {
		t.Fatal("NaN not hidden")
	}
}

func TestMiniGestures(t *testing.T) {
	old := miniExtra
	defer func() { miniExtra = old }()
	if stepMiniWheel(60) != 0 || stepMiniWheel(60) != idPrev || stepMiniWheel(-120) != idNext {
		t.Fatal("wheel direction")
	}
	if stepMiniWheel(90) != 0 || stepMiniWheel(-50) != 0 || stepMiniWheel(-70) != idNext {
		t.Fatal("trackpad reversal")
	}
	now := time.Now()
	p := point{55, 27}
	if miniDoubleClick(p, now) || !miniDoubleClick(p, now.Add(20*time.Millisecond)) {
		t.Fatal("missing double click")
	}
	if miniDoubleClick(p, now) || miniDoubleClick(point{120, 27}, now.Add(20*time.Millisecond)) {
		t.Fatal("drag is not a click")
	}
}

func TestAdditionalEdges(t *testing.T) {
	work := rect{1920, -356, 4480, 1036}
	for _, tc := range []struct {
		win   rect
		mouse point
		side  edgeSide
		want  rect
	}{
		{rect{1900, 100, 2144, 166}, point{1930, 122}, edgeLeft, rect{1920, 100, 2164, 166}},
		{rect{2500, -345, 2744, -279}, point{2540, -340}, edgeTop, rect{2500, -356, 2744, -290}},
		{rect{4233, 500, 4477, 566}, point{4460, 540}, edgeRight, rect{4236, 500, 4480, 566}},
		{rect{1922, -353, 2166, -287}, point{1924, -320}, edgeLeft, rect{1920, -353, 2164, -287}},
		{rect{1922, -353, 2166, -287}, point{1960, -349}, edgeTop, rect{1922, -356, 2166, -290}},
	} {
		panel, side, ok := snapEdge(tc.win, work, tc.mouse)
		if !ok || panel != tc.want || side != tc.side {
			t.Fatal(panel, side, ok, tc)
		}
		d := edgeDock{side: side, panel: panel, folded: true, tab: 1}
		handle := d.tabRect()
		if !work.contains(point{handle.Left, handle.Top}) || !work.contains(point{handle.Right - 1, handle.Bottom - 1}) {
			t.Fatal("handle outside work area")
		}
		p := point{handle.Left, handle.Top}
		if !d.overEdge(p) {
			t.Fatal("inactive edge")
		}
		now := time.Now()
		if d.shouldToggle(p, now) || !d.shouldToggle(p, now.Add(edgeHover)) {
			t.Fatal("hover delay")
		}
	}
}

func TestMiniNativeOverlay(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	oldMini, oldState, oldWindow := mini, miniExtra, mainWindow
	oldWall, oldCurrent, oldGuard := wall, current, miniPreviewAllowed
	defer func() {
		hideMiniPreview()
		mini, miniExtra, mainWindow = oldMini, oldState, oldWindow
		wall, current, miniPreviewAllowed = oldWall, oldCurrent, oldGuard
	}()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	var err error
	mainWindow, err = createWindow(0x80, "STATIC", "", wsPopup, -18000, -18000, 670, 592, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(mainWindow)
	current = photoLibrary(t, 4)
	current.Mirror = true
	wall, err = newPlaylist(current)
	if err != nil {
		t.Fatal(err)
	}
	if err = wall.next(func(string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	next := wall.queue[0]
	shown := wall.last
	work := rect{-20000, -20000, -15000, -15000}
	for _, side := range []edgeSide{edgeRight, edgeLeft, edgeTop} {
		configureMini(120, 70, true)
		target := rect{-18000, -18000, -18000 + scaled(miniW), -18000 + scaled(miniH)}
		applyPlayerLayout(true, target)
		user.NewProc("ShowWindow").Call(mainWindow, 4)
		var alpha byte
		var flags uint32
		ok, _, _ := user.NewProc("GetLayeredWindowAttributes").Call(mainWindow, 0, uintptr(unsafe.Pointer(&alpha)), uintptr(unsafe.Pointer(&flags)))
		if ok == 0 || flags&2 == 0 || alpha != 179 {
			t.Fatal("missing alpha", alpha, flags)
		}
		if err := register(edgeClass, edgeProc, 0); err != nil && err != syscall.Errno(1410) {
			t.Fatal(err)
		}
		dock.side = side
		dock.attach(target, point{})
		if !dock.folded || windowBounds(dock.tab) != dock.tabRect() {
			t.Fatal("handle geometry", side, windowBounds(dock.tab), dock.tabRect())
		}
		dock.reveal()
		dock.detach()
		miniPreviewAllowed = func() bool { return false }
		showMiniPreview(target, work)
		if miniPreview.hwnd != 0 {
			t.Fatal("sensitive thumbnail visible")
		}
		miniPreviewAllowed = func() bool { return true }
		showMiniPreview(target, work)
		if miniPreview.hwnd == 0 || miniPreview.bitmap == 0 {
			t.Fatal("missing overlay")
		}
		user.NewProc("UpdateWindow").Call(miniPreview.hwnd)
		hideMiniPreview()
		if peek.hwnd != 0 || peek.token != 0 || saver.image != 0 || miniPreview.hwnd != 0 || miniPreview.bitmap != 0 {
			t.Fatal("leaked preview")
		}
		if wall.last != shown {
			t.Fatal("hover changed wallpaper")
		}
		if err = preparePeek(); err != nil {
			t.Fatal(err)
		}
		if peek.path != next {
			t.Fatal("hover consumed the next photo")
		}
		showMiniPreview(target, work)
		if miniPreview.hwnd != 0 || peek.hwnd == 0 {
			t.Fatal("opened second preview")
		}
		closePeek()
		applyPlayerLayout(false, mini.full)
		style, _, _ := user.NewProc("GetWindowLongW").Call(mainWindow, ^uintptr(19))
		if style&0x80000 != 0 {
			t.Fatal("full window left translucent")
		}
	}
}
