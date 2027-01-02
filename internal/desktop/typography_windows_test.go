package desktop

import (
	"runtime"
	"testing"
	"unsafe"
)

// Check actual rasterized pixels instead of depending on one OS version's
// exact glyph outlines. Grayscale edges must not add LCD color fringes.
func TestUITypography(t *testing.T) {
	if uiTextInk(white) != 0xfefefe {
		t.Fatal("photo text must not be remapped to the theme surface")
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var s uiTypography
	s.init()
	defer s.close()
	const w, h = 360, 44
	info := [10]int32{40, w, -h, 1 | 32<<16}
	var bits *uint32
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		t.Fatal("DC")
	}
	defer gdi.NewProc("DeleteDC").Call(dc)
	bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		t.Fatal("DIB")
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, bmp)
	defer gdi.NewProc("SelectObject").Call(dc, old)
	pixels := unsafe.Slice(bits, w*h)
	for _, c := range []struct {
		text        string
		face, align uintptr
	}{
		{"同步详情", s.title, 0}, {"全屏查看", s.section, 1}, {"偏好设置", s.emphasis, 0}, {"ISO 400", s.tiny, 2}, {"多行文本示例", s.caption, 0x10}, {"01 川西 · 秋日 / DSC_0834.jpg", s.body, 1}, {"7.5 MiB", s.caption, 2}, {"sftp://nas.home:22/照片/长路径/旅行/壁纸/相册/DSC_0935.jpg", s.body, 0x4000},
	} {
		for i := range pixels {
			pixels[i] = 0xffffffff
		}
		if !s.draw(dc, rect{4, 2, w - 4, h - 2}, c.text, c.face, 0, c.align) {
			t.Fatal("render", c.text)
		}
		gdi.NewProc("GdiFlush").Call()
		edges := 0
		for i, px := range pixels {
			b := byte(px)
			if byte(px>>8) != b || byte(px>>16) != b {
				t.Fatal("colored edge", c.text)
			}
			if b != 255 && (i%w < 4 || i%w >= w-4 || i/w < 2 || i/w >= h-2) {
				t.Fatal("escaped bounds", c.text)
			}
			if b > 0 && b < 255 {
				edges++
			}
		}
		if edges < 20 {
			t.Fatal("no smoothed glyphs", c.text, edges)
		}
	}
	s.close()
	if s != (uiTypography{}) {
		t.Fatal("font resources not reset")
	}
}
