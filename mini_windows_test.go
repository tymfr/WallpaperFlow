package main

import (
	"image"
	"image/png"
	"os"
	"runtime"
	"syscall"
	"testing"
	"unsafe"
)

// Exercise the real buttons and window styles offscreen, with test images only.
func TestPlayerControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const testClass = "RotatorTestPlayer"
	err := register(testClass, func(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(hwnd, msg, w, l)
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	const style = 0x02ca0000
	r := rect{Right: panelW, Bottom: panelH}
	user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), style, 0)
	mainWindow, err = createWindow(0x80, testClass, title, style, -18000, -18000, r.Right-r.Left, r.Bottom-r.Top, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	initStyle()
	defer freeStyle()
	oldSettings, oldFolders, oldWall, oldPause, oldApply := current, folders, wall, paused, applyWallpaper
	oldDisplays, oldStatus, oldAuto := displays, status, autoStart
	defer func() {
		if mini.active {
			applyPlayerLayout(false, mini.full)
		}
		user.NewProc("DestroyWindow").Call(mainWindow)
		mainWindow = 0
		current, folders, wall, paused, applyWallpaper = oldSettings, oldFolders, oldWall, oldPause, oldApply
		displays, status, autoStart = oldDisplays, oldStatus, oldAuto
	}()
	current = photoLibrary(t, 5)
	folders = current.Directories
	wall, paused = nil, false
	autoStart = true
	buildControls()
	changes := 0
	applyWallpaper = func(string) error { changes++; return nil }
	if err = command(idStart); err != nil {
		t.Fatal(err)
	}
	first := wall.last
	normal := windowBounds(mainWindow)
	originalButton := windowBounds(startBtn)
	target := rect{-18000, -18000, -18000 + miniW, -18000 + miniH}
	applyPlayerLayout(true, target)
	user.NewProc("ShowWindow").Call(mainWindow, 4)
	if got := windowBounds(mainWindow); got != target {
		t.Fatalf("mini bounds %+v, want %+v", got, target)
	}
	if n := send(mini.tooltip, 0x40d, 0, 0); n != 4 {
		t.Fatalf("got %d button tooltips (handle %d, %d added)", n, mini.tooltip, len(mini.tips))
	}
	visible := 0
	for child := range mini.normalControls {
		if ok, _, _ := user.NewProc("IsWindowVisible").Call(child); ok != 0 {
			visible++
			k, ok := playerKey(childID(child))
			if !ok {
				t.Fatal("extra visible control")
			}
			b := windowBounds(child)
			if b.Left-target.Left != k.left || b.Top-target.Top != 9 {
				t.Fatal("incorrect key placement", b)
			}
			pos := uintptr(uint16(b.Left+24)) | uintptr(uint16(b.Top+24))<<16
			if send(mainWindow, 0x84, 0, pos) != 1 {
				t.Fatal("button is blocked by drag region")
			}
		}
	}
	if visible != 4 {
		t.Fatal("visible controls", visible)
	}
	send(nextBtn, 0xf5, 0, 0)
	second := wall.last
	if first == second || changes != 2 {
		t.Fatal("next failed")
	}
	if err = preparePeek(); err != nil {
		t.Fatal(err)
	}
	if changes != 2 || peek.hwnd == 0 {
		t.Fatal("preview affected wallpaper")
	}
	closePeek()
	if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
		user.NewProc("SetFocus").Call(0)
		capturePlayer(t, "mini.png", miniW, miniH)
	}
	send(startBtn, 0xf5, 0, 0)
	if rotating() || editText(startBtn) != "继续轮换" {
		t.Fatal("pause failed")
	}
	if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
		user.NewProc("SetFocus").Call(0)
		capturePlayer(t, "mini-paused.png", miniW, miniH)
	}
	send(prevBtn, 0xf5, 0, 0)
	if wall.last != first || rotating() {
		t.Fatal("previous failed")
	}
	send(nextBtn, 0xf5, 0, 0)
	send(startBtn, 0xf5, 0, 0)
	if !rotating() || wall.last != second || changes != 4 {
		t.Fatal("play changed queue")
	}
	if err := register(edgeClass, edgeProc, 0); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	dock.attach(target, point{})
	if !dock.folded || windowBounds(dock.tab) != dock.tabRect() {
		t.Fatal("player edge handle", windowBounds(dock.tab))
	}
	dock.reveal()
	if dock.folded || windowBounds(mainWindow) != target {
		t.Fatal("player failed to unfold")
	}
	dock.detach()
	applyPlayerLayout(false, mini.full)
	user.NewProc("ShowWindow").Call(mainWindow, 4)
	if windowBounds(mainWindow) != normal || windowBounds(startBtn) != originalButton || mini.tooltip != 0 {
		t.Fatal("full layout not restored", windowBounds(mainWindow), normal)
	}
	if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
		displays.screens = make([]monitor, 2)
		displays.desktop = virtualDesktop{"example", 1, 2}
		folders = []string{examplePictures}
		refillFolders(0)
		status = "当前壁纸   /   晨曦.jpg   ·   山间日落.jpg"
		showDeskPage(true)
		capturePlayer(t, "panel.png", panelW, panelH)
		showDeskPage(false)
	}
}

func capturePlayer(t *testing.T, name string, w, h int, popup ...uintptr) {
	t.Helper()
	user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x181)
	syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmFlush").Call()
	dc, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, dc)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(w), uintptr(h))
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	// The first print after the offscreen style change can still contain
	// the previous DWM surface. Wait for a full frame before reading back.
	user.NewProc("PrintWindow").Call(mainWindow, mem, 3)
	syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmFlush").Call()
	user.NewProc("PrintWindow").Call(mainWindow, mem, 3)
	// Some headless Windows workers expose an empty PrintWindow surface.
	// Still exercise the production painter and both per-monitor score checks.
	if pix, _, _ := gdi.NewProc("GetPixel").Call(mem, 10, uintptr(h/2)); pix&0xff00 == 0 && flow.pair && !mini.active && len(popup) == 0 && w == panelW && h == panelH {
		t.Log("Printing offscreen pair directly into the test DC")
		box(mem, rect{0, 0, panelW, panelH}, white, white, 0)
		paintOverview(mem)
	}
	for _, h := range popup {
		// Read only our private test HWNDs, even if the user's desktop is active.
		r := flowControlRect(h)
		pw, ph := uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top)
		sub, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
		pic, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, pw, ph)
		prior, _, _ := gdi.NewProc("SelectObject").Call(sub, pic)
		user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
		user.NewProc("PrintWindow").Call(h, sub, 2)
		gdi.NewProc("BitBlt").Call(mem, uintptr(r.Left), uintptr(r.Top), pw, ph, sub, 0, 0, 0xcc0020)
		gdi.NewProc("SelectObject").Call(sub, prior)
		gdi.NewProc("DeleteObject").Call(pic)
		gdi.NewProc("DeleteDC").Call(sub)
	}
	gdi.NewProc("SelectObject").Call(mem, old)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	info := [10]int32{40, int32(w), -int32(h), 1 | 32<<16}
	gdi.NewProc("GetDIBits").Call(dc, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&info)), 0)
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2], img.Pix[i+3] = img.Pix[i+2], img.Pix[i], 255
		if mini.active {
			x, y := (i/4)%w, (i/4)/w
			dx, dy := max(h/2-x, x-(w-h/2), 0), y-h/2
			if dx*dx+dy*dy > (h/2)*(h/2) {
				clear(img.Pix[i : i+4])
			}
		}
	}
	if img.RGBAAt(10, h/2).G == 0 {
		t.Fatal("empty capture", name)
	}
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
