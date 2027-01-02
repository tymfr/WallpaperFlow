package desktop

import (
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestHomeRepaintScope(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, oldBoard, oldHero, oldBounds, oldFlow := mainWindow, board, hero, setupBounds, flow
	start, due, wasMini, watch, photos, oldGlass := rotationStart, nextChange, mini.active, watchWallpaper, systemPhotos, glass
	defer func() {
		mainWindow, board, hero, setupBounds, flow = old, oldBoard, oldHero, oldBounds, oldFlow
		rotationStart, nextChange, mini.active, watchWallpaper, systemPhotos, glass = start, due, wasMini, watch, photos, oldGlass
	}()
	flow, mini.active, watchWallpaper, systemPhotos = flowView{}, false, false, nil
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const cls = "WallpaperFlowTickTest"
	if e := register(cls, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(h, msg, w, l)
	}, 0); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, panelW, panelH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	initStyle()
	defer freeStyle()
	defer user.NewProc("DestroyWindow").Call(h)
	displays.screens = []monitor{{"A", rect{0, 0, 1920, 1080}}, {"B", rect{1920, 0, 3840, 1080}}}
	buildControls()
	user.NewProc("ShowWindow").Call(h, 4)
	wall, paused, plan = &playlist{}, false, AutomationPlan{}
	current.Mirror = false
	flow.pair = true
	// Native messages must run on the owner thread of this test window.
	func() {
		previous, hot, compact := desk.selected, flow.hot, appearance.CompactRail
		defer func() { desk.selected, flow.hot, appearance.CompactRail = previous, hot, compact }()
		for _, index := range []int{0, 1, 0} {
			desk.selected = index
			appearance.CompactRail = index == 1
			flow.hot = 0
			flowPrepare()
			layoutPhotoTools(flowPanels())
			panel := flowPanels()[index]
			last := panel.Left
			for _, id := range []uintptr{idHomeRate, idHomeExif, idPickStar, idFlowFocus} {
				r := flowControlRect(controlID(id))
				if r.Left < last || r.Right > panel.Right || r.Right <= r.Left || r.Top < panel.Top || r.Bottom > panel.Bottom {
					t.Fatal("tool outside selected panel", id, index, r, panel)
				}
				if r.Left < desk.monitorRight && r.Top < hero.Top+51 {
					t.Fatal("photo action overlaps monitor tabs", id, r, desk.monitorRight)
				}
				last = r.Right
			}
			note := homeNotice()
			if n := send(desk.actionTips.tooltip, 0x40d, 0, 0); n != 4 {
				t.Fatalf("expected four tooltips, got %d", n)
			}
			for _, id := range []uintptr{idFlowExclude, idFlowDelete, idHomeRate, idHomeExif} {
				child := controlID(id)
				var buf [256]uint16
				info := tipInfo{owner: mainWindow, flags: 0x11, id: child, text: &buf[0]}
				info.size = uint32(unsafe.Offsetof(info.reserved))
				user.NewProc("SendMessageW").Call(desk.actionTips.tooltip, 0x438, uintptr(len(buf)), uintptr(unsafe.Pointer(&info)))
				got := syscall.UTF16ToString(buf[:])
				if got != editText(child) || !strings.Contains(got, string(rune('1'+index))) {
					t.Fatalf("wrong tip for %d: %q", id, got)
				}
				flow.hot = child
				if homeNotice() != note {
					t.Fatalf("tooltip replaced queue note %q", homeNotice())
				}
			}
		}
	}()
	rotationStart, nextChange = time.Now().Add(-time.Minute), time.Now().Add(time.Minute)
	for i, r := range flowPanels() {
		w, h := r.Right-r.Left, r.Bottom-r.Top
		desk.previews[i] = deskPreview{w: w, h: h, pixels: make([]byte, int(w*h*4))}
	}
	redraw := user.NewProc("RedrawWindow")
	dirty := func(target uintptr) rect {
		var r rect
		user.NewProc("GetUpdateRect").Call(target, uintptr(unsafe.Pointer(&r)), 0)
		return r
	}
	tile := controlID(idFlowTile)
	func() {
		oldMode := appearance.ExposureMode
		defer func() { appearance.ExposureMode = oldMode; flow.exposureHover = rect{} }()
		appearance.ExposureMode = 1
		p := flowPanels()[0]
		redraw.Call(h, 0, 0, 0x88)
		setExposureHover(p)
		if dirty(h) != homeExposureArea(p) || dirty(tile) != (rect{}) {
			t.Fatal("unexpected hover damage", dirty(h))
		}
		redraw.Call(h, 0, 0, 0x88)
		setExposureHover(p)
		if dirty(h) != (rect{}) {
			t.Fatal("stationary panel invalidation")
		}
		setExposureHover(rect{})
		if dirty(h) != homeExposureArea(p) {
			t.Fatal("label not cleared")
		}
	}()
	redraw.Call(h, 0, 0, 0x81)
	if dirty(h) != board || dirty(tile) == (rect{}) {
		t.Fatalf("invalid full redraw control %v / %v / %v", dirty(h), board, dirty(tile))
	}
	tick := func() rect {
		redraw.Call(h, 0, 0, 0x88) // RDW_VALIDATE | RDW_ALLCHILDREN
		desk.tick = time.Time{}
		deskTick()
		return dirty(h)
	}
	setDeckHidden(true)
	tick()
	idle, tiles := 0, 0
	for range 5 {
		if tick() != (rect{}) {
			idle++
		}
		if dirty(tile) != (rect{}) {
			tiles++
		}
	}
	t.Logf("five idle ticks: parent=%d thumbnail=%d", idle, tiles)
	if idle+tiles != 0 {
		t.Error("idle repaint")
	}
	flow.lastMove = time.Now()
	setDeckHidden(false)
	tick()
	nextChange = nextChange.Add(-2 * time.Second)
	r := tick()
	t.Logf("countdown update=%v hero=%v thumbnail=%v", r, hero, dirty(tile))
	if r.Top < hero.Bottom-90 || r.Bottom > hero.Bottom || r.Right <= r.Left || dirty(tile) != (rect{}) || dirty(controlID(idRotationSource)) != (rect{}) {
		t.Error("countdown repainted unrelated content")
	}
	redraw.Call(h, 0, 0, 0x88)
	flowEvent(0x20, controlID(idNext), 1)
	if dirty(controlID(idNext)) == (rect{}) || dirty(tile) != (rect{}) || dirty(h).Top < hero.Bottom {
		t.Errorf("unexpected hover damage %v / %v", dirty(h), dirty(tile))
	}
	before, ok := cursorPoint()
	flow.pointer, flow.pointerKnown = before, ok
	setDeckHidden(true)
	flowEvent(0x200, 0, 0)
	if after, valid := cursorPoint(); ok && valid && before == after && before == flow.pointer && !flow.hidden {
		t.Error("stationary pointer woke up the player")
	}
	redraw.Call(h, 0, 0, 0x181)
	redraw.Call(h, 0, 0, 0x88)
	flowWakeButton(tile)
	flowEvent(wmTimer, flowTimer, 0)
	if dirty(tile) == (rect{}) || dirty(h) != (rect{}) || dirty(controlID(idFlowTile+1)) != (rect{}) {
		t.Error("tile animation must stay local")
	}
	wall.shown = []string{"first.jpg", "second.jpg"}
	if tick() != board {
		t.Error("new wallpaper did not refresh backdrop")
	}
	showDeskPage(true)
	user.NewProc("SetWindowPos").Call(h, 0, 0, 0, 1920, 1009, 2|4|swpNoActivate)
	flow.hot = 0
	if damage := tick(); damage != centerLayout().footer || dirty(folderList) != (rect{}) {
		t.Errorf("settings clock damaged more than the footer: %v / %v", damage, dirty(folderList))
	}
}

func TestHomeDecoderWake(t *testing.T) {
	deskSession(t)
	prior, oldRenderer, oldWindow, wasMini := flow, renderer, mainWindow, mini.active
	defer func() { flow, renderer, mainWindow, mini.active = prior, oldRenderer, oldWindow, wasMini }()
	flow, renderer, mainWindow, mini.active = flowView{}, &renderService{}, 0, false
	desk.settings = false
	desk.previews = [3]deskPreview{}
	results := make(chan photoPreview, 1)
	pending := deskPreview{file: "fixture.jpg", w: 8, h: 6, waiting: true, ready: results}
	desk.previews[0] = pending
	pollHomeImages()
	if flow.panelFrame || !desk.previews[0].waiting {
		t.Fatal("repaint before decoder completion")
	}
	results <- photoPreview{image: make([]byte, 8*6*4)}
	pollHomeImages()
	if !flow.panelFrame || desk.previews[0].waiting || len(desk.previews[0].pixels) == 0 {
		t.Fatal("missing decoded wallpaper")
	}
	flow.panelFrame = false
	flow.queue[0] = pending
	results <- photoPreview{image: make([]byte, 8*6*4)}
	pollHomeImages()
	if flow.panelFrame || flow.queue[0].waiting || len(flow.queue[0].pixels) == 0 {
		t.Fatal("thumbnail should update independently")
	}
}
