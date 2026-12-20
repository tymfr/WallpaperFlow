package desktop

import (
	"os"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestOverviewPress(t *testing.T) {
	first := overviewPress{point{215, 109}, 100, 0, "a.jpg"}
	interval, _, _ := user.NewProc("GetDoubleClickTime").Call()
	next := first
	next.tick += uint32(interval)
	next.at = point{220, 105}
	if !first.matches(next, false) {
		t.Fatal("two ordinary presses with minor drift were missed")
	}
	next.tick++
	if first.matches(next, false) || !first.matches(next, true) {
		t.Fatal("system timing or native double-click ignored")
	}
	next = first
	next.at.X += 240
	if first.matches(next, false) {
		t.Fatal("distant clicks opened the viewer")
	}
	for _, native := range []bool{true, false} {
		next = first
		next.slot++
		if first.matches(next, native) {
			t.Fatal("different panels on a mirrored desktop")
		}
		next = first
		next.path = "b.jpg"
		if first.matches(next, native) {
			t.Fatal("rotation changed target")
		}
	}
	next = first
	first.tick = ^uint32(0) - 3
	next.tick = 2
	if !first.matches(next, false) {
		t.Fatal("message time wrapped")
	}
}

// Use a real hidden Win32 panel and image viewer. Keep both invisible and
// never capture input or change the user's desktop.
func TestOverviewFullscreenRouting(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	oldWindow, oldFlow, oldArea, oldPhotos := mainWindow, flow, hero, systemPhotos
	defer func() { mainWindow, flow, hero, systemPhotos = oldWindow, oldFlow, oldArea, oldPhotos }()
	screen := fullScreenAt(point{})
	h, err := createWindow(0x08000080, "STATIC", "", wsPopup, 0, 0, panelW, panelH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	defer closePhotoViewer()
	mainWindow, systemPhotos = h, nil
	hero = rect{201, 66, 939, 434}
	flow = flowView{pair: true}
	desk.selected, desk.offset, desk.settings = 0, 0, false
	wall = &playlist{shown: photoSet{c.paths[0], c.paths[1]}}
	appearance.PanelRatio = 1
	count := 0
	open := func(path string, bounds rect) error {
		count++
		if bounds != screen || bounds == displays.screens[desk.selected].bounds {
			t.Fatal("viewer did not use click monitor", bounds, screen)
		}
		if err := prepareCatalogViewer(path, bounds); err != nil {
			t.Fatal(err)
		}
		if catViewer.rating.path != path || windowBounds(catViewer.window) != bounds {
			t.Fatal("wrong image or viewer geometry")
		}
		return nil
	}
	hit := func(p point) uintptr {
		if ok, _, _ := user.NewProc("ClientToScreen").Call(h, uintptr(unsafe.Pointer(&p))); ok == 0 {
			t.Fatal("client origin")
		}
		return panelHitTest(h, 0, uintptr(uint16(p.X))|uintptr(uint16(p.Y))<<16)
	}
	if hit(point{350, 69}) != 1 || hit(point{350, 55}) != 2 {
		t.Fatal("title drag region overlapped the image")
	}
	if !flowEvent(0x201, 1, 710|180<<16) || desk.selected != 1 || flow.press.path != wall.shown[1] {
		t.Fatal("left press was not routed to the right tile")
	}
	flowEvent(6, 0, 0)
	if flow.press.path != "" {
		t.Fatal("click survived deactivation")
	}
	desk.selected = 0
	for i := 0; i < 8; i++ {
		idx := (i + 1) % 2
		p := point{350 + int32(idx)*348, 69}
		tick := uint32(i*2000 + 1)
		if !overviewClick(p, tick, false, open) || count != i || desk.selected != idx {
			t.Fatal("first press must select only", i)
		}
		p.X += 5
		p.Y += 3
		if !overviewClick(p, tick+15, i%3 == 0, open) || count != i+1 || catViewer.rating.path != wall.shown[idx] || flow.press.path != "" {
			t.Fatal("second press must open the selected photo once", i)
		}
		send(catViewer.window, 0x100, 27, 0)
		if catViewer.window != 0 {
			t.Fatal("Esc did not close")
		}
	}
	p := point{350, 200}
	overviewClick(p, 100, false, open)
	flowEvent(0x1f, 0, 0)
	overviewClick(p, 125, false, open)
	wall.shown[0] = c.paths[2]
	overviewClick(p, 145, true, open)
	if count != 8 {
		t.Fatal("cancel or rotation was ignored")
	}
	desk.settings = true
	if overviewClick(p, 170, true, open) || flow.press.path != "" || count != 8 {
		t.Fatal("settings passed clicks to photos")
	}
	desk.settings = false
	flow = flowView{focus: true}
	if hit(point{24, 42}) != 1 || !overviewClick(point{24, 42}, 190, true, open) || count != 9 {
		t.Fatal("immersive photo")
	}
	if os.Getenv("PHOTO_ROTATOR_CHECK") == "" {
		return
	}
	if err := windows.CoInitializeEx(0, 2); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	d, err := connectWallpaper()
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	screens, err := d.monitors()
	if err != nil || len(screens) == 0 {
		t.Fatal("monitor enumeration", err)
	}
	flow = flowView{pair: true}
	for _, m := range screens {
		screen = m.bounds
		for slot, p := range []point{{350, 150}, {710, 180}} {
			// Position the click itself, independent of window center and cursor.
			x := screen.Left + (screen.Right-screen.Left)/2 - p.X
			y := screen.Top + (screen.Bottom-screen.Top)/2 - p.Y
			ok, _, _ := user.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(y), 0, 0, 1|4|swpNoActivate)
			if ok == 0 {
				t.Fatal("could not position hidden panel")
			}
			before := count
			overviewClick(p, 100, false, open)
			overviewClick(p, 120, true, open)
			if count != before+1 || catViewer.rating.path != wall.shown[slot] {
				t.Fatal("wrong panel on physical screen")
			}
		}
		t.Logf("Both photos routed to %+v", screen)
	}
}
