package desktop

import (
	"runtime"
	"testing"
)

// Paint through Win32 into an off-screen bitmap. No system wallpaper, global
// hotkeys or user configuration are touched by this test.
func TestMini7NativePalette(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	m, extra, app, safe, main, inst, oldPlan := mini, miniExtra, appearance, prefs.Safety, mainWindow, instance, plan
	defer func() {
		mini, miniExtra, appearance, prefs.Safety, mainWindow, instance, plan = m, extra, app, safe, main, inst, oldPlan
	}()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	var err error
	mainWindow, err = createWindow(0x80, "STATIC", "", wsPopup, -18000, -18000, miniW, miniH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(mainWindow)
	dc, _, _ := user.NewProc("GetDC").Call(mainWindow)
	defer user.NewProc("ReleaseDC").Call(mainWindow, dc)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, miniW, miniH)
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	expect := func(x, y, c uintptr) {
		t.Helper()
		v, _, _ := gdi.NewProc("GetPixel").Call(mem, x, y)
		if v != rgb(c) {
			t.Fatalf("pixel %d,%d: COLORREF %#x, expected %#x", x, y, v, rgb(c))
		}
	}
	prefs.Safety, plan.Safe = false, false
	appearance = appearanceSettings{NoTint: true, FixedColor: 2}
	miniExtra = miniFeatures{size: 100, opacity: 100, fraction: .5}
	mini.active = true
	mini.pixels = make(map[playerDrawing][]uint32)
	play, _ := playerKey(idStart)
	drawPlayer(mem, play, 0, false)
	expect(10, 24, flowColors[2])
	drawPlayer(mem, playerButton{}, 0, false)
	expect(50, 60, flowColors[2])
	if len(mini.pixels) != 2 || !mini.skin.Glow {
		t.Fatal("missing primary or background")
	}
	appearance.FixedColor = 1
	miniProgress(.5)
	if len(mini.pixels) != 0 {
		t.Fatal("stale palette while paused")
	}
	drawPlayer(mem, play, 0, false)
	expect(10, 24, flowColors[1])
	drawPlayer(mem, play, 0x10, true)
	if len(mini.pixels) != 2 {
		t.Fatal("keyboard focus was not cached separately")
	}
	prefs.Safety = true
	drawPlayer(mem, play, 4, false)
	if mini.skin.Glow || mini.skin.Accent != uint32(flowColors[0]) || len(mini.pixels) != 1 {
		t.Fatal("privacy mode retained old glow or colour")
	}
	drawPlayer(mem, playerButton{}, 0, false)
	expect(50, 60, uintptr(mini.pixels[playerDrawing{}][60*miniW+50]))
}
