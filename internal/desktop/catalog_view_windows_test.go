package desktop

import (
	"image/color"
	"math"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCatViewport(t *testing.T) {
	v := catViewport{imageW: 1920, imageH: 1080}
	v.reset(800, 600)
	w, h := v.size()
	if w != 800 || h != 450 || v.x != 0 || v.y != 75 {
		t.Fatal(v, w, h)
	}
	p := point{300, 250}
	source := func() (float64, float64) { w, h := v.size(); return (float64(p.X) - v.x) / w, (float64(p.Y) - v.y) / h }
	ax, ay := source()
	v.wheel(p, 600)
	bx, by := source()
	if math.Abs(ax-bx) > 1e-6 || math.Abs(ay-by) > 1e-6 {
		t.Fatal("cursor anchor moved", ax, ay, bx, by)
	}
	v.x, v.y = -99999, 99999
	v.keepVisible()
	w, _ = v.size()
	if v.x != 800-w || v.y != 0 {
		t.Fatal("pan outside viewport", v)
	}
	v.wheel(p, -30000)
	if v.zoom != 1 || v.x != 0 || v.y != 75 {
		t.Fatal(v)
	}
	v.wheel(p, 30000)
	if v.zoom != 32 {
		t.Fatal("unbounded zoom")
	}
	v.reset(400, 900)
	if v.x != 0 || v.y != 337.5 {
		t.Fatal(v)
	}
}

func TestCatalogViewerOffscreen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	dir := t.TempDir()
	path := catTestPNG(t, dir, "测试.png", 320, 180, color.RGBA{231, 55, 37, 255})
	area := rect{-18000, -18000, -17600, -17700}
	saved := saver.image
	defer closePhotoViewer()
	if err := prepareCatalogViewer(path, area); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(h); visible != 0 {
		t.Fatal("test window should stay hidden")
	}
	if !((catViewer.canvas.imageW == 320) && (catViewer.canvas.imageH == 180)) {
		t.Fatal(catViewer.canvas)
	}
	dc, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, dc)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, 400, 300)
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	if err := drawCatalogViewer(mem); err != nil {
		t.Fatal(err)
	}
	center, _, _ := gdi.NewProc("GetPixel").Call(mem, 200, 150)
	letterbox, _, _ := gdi.NewProc("GetPixel").Call(mem, 10, 10)
	if center&255 < 220 || letterbox == center {
		t.Fatal("unexpected pixel values", center, letterbox)
	}
	pack := func(x, y int32) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }
	send(h, 0x20a, 480<<16, pack(area.Left+200, area.Top+150))
	before := catViewer.canvas.x
	send(h, 0x201, 1, pack(150, 120))
	send(h, 0x200, 1, pack(200, 140))
	send(h, 0x202, 0, pack(200, 140))
	if catViewer.canvas.zoom <= 1 || catViewer.canvas.x != before+50 || catViewer.dragging {
		t.Fatal("pan/zoom failed", catViewer.canvas)
	}
	if err := drawCatalogViewer(mem); err != nil {
		t.Fatal(err)
	}
	send(h, 0x203, 1, pack(200, 120))
	if w, h := catViewer.canvas.size(); math.Abs(w-320) > .01 || math.Abs(h-180) > .01 {
		t.Fatal("not native size", w, h)
	}
	send(h, 0x203, 1, pack(200, 120))
	if catViewer.canvas.zoom != 1 {
		t.Fatal("double click fit failed")
	}
	send(h, 0x100, 27, 0)
	if catViewer.image != 0 || catViewer.window != 0 || catViewer.token != 0 || saver.image != saved {
		t.Fatal("escape did not close cleanly")
	}
	if err := prepareCatalogViewer(path, area); err != nil {
		t.Fatal(err)
	}
	send(catViewer.window, 0x100, 27, 0)
	if catViewer.window != 0 {
		t.Fatal("Esc did not close")
	}
	if err := prepareCatalogViewer(filepath.Join(dir, "missing.jpg"), area); err == nil || catViewer.token != 0 {
		t.Fatal("missing file not cleaned up")
	}
}
