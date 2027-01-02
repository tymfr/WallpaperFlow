package desktop

import (
	"image"
	"image/png"
	"os"
	"runtime"
	"testing"
	"unsafe"
)

func TestUIRoundedButtons(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	initStyle()
	defer freeStyle()
	const width, height = 620, 150
	info := [10]int32{40, width, -height, 1 | 32<<16}
	var bits *uint32
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		t.Fatal("offscreen DC")
	}
	defer gdi.NewProc("DeleteDC").Call(dc)
	bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bmp == 0 || bits == nil {
		t.Fatal("offscreen bitmap")
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, bmp)
	defer gdi.NewProc("SelectObject").Call(dc, old)
	pixels := unsafe.Slice(bits, width*height)
	flush := func() { gdi.NewProc("GdiFlush").Call() }
	at := func(x, y int32) uintptr { return uintptr(pixels[y*width+x]) & 0xffffff }
	for _, tc := range []struct {
		w, h, r             int32
		surface, body, edge uintptr
	}{
		{122, 38, 8, 0xfafafa, 0x127960, 0x127960},
		{103, 33, 9, 0x182131, 0x212835, 0x99bad8},
		{39, 23, 12, 0xfdfdfd, 0x208768, 0x208768},
		{17, 17, 9, 0x147661, 0xfefefe, 0xfefefe},
		{6, 12, 3, 0x222222, 0xeeeeee, 0xeeeeee},
	} {
		box(dc, rect{0, 0, width, height}, tc.surface, tc.surface, 0)
		b := rect{5, 5, 5 + tc.w, 5 + tc.h}
		if !smoothBox(dc, b, tc.body, tc.edge, tc.r) {
			t.Fatal("antialiasing failed")
		}
		flush()
		if at(5+tc.w/2, 5+tc.h/2) != themeColor(tc.body) || tc.w > 2*tc.r && at(5+tc.w/2, 5) != themeColor(tc.edge) {
			t.Errorf("blurred fill or edge %+v %x %x", tc, at(5+tc.w/2, 5+tc.h/2), at(5+tc.w/2, 5))
		}
		var edges [4]int
		for y := int32(-1); y <= tc.h; y++ {
			for x := int32(-1); x <= tc.w; x++ {
				c := at(x+5, y+5)
				if x < 0 || y < 0 || x >= tc.w || y >= tc.h {
					if c != themeColor(tc.surface) {
						t.Fatalf("escaped bounds %+v at %d %d: %x", tc, x, y, c)
					}
					continue
				}
				if c != themeColor(tc.surface) && c != themeColor(tc.body) && c != themeColor(tc.edge) {
					i := 0
					if x >= tc.w/2 {
						i++
					}
					if y >= tc.h/2 {
						i += 2
					}
					edges[i]++
				}
			}
		}
		for _, count := range edges {
			if count < 2 {
				t.Error("hard corner", tc, edges)
				break
			}
		}
	}
	// The focus ring must not erase the content of the button.
	box(dc, rect{0, 0, width, height}, 0x121314, 0x121314, 0)
	flowFocusRing(dc, rect{5, 5, 115, 41})
	flush()
	if at(54, 23) != 0x121314 || at(54, 7) != 0xfefefe || at(54, 8) != 0x2259ac {
		t.Error("focus outline missing or covered caption")
	}
	// A narrow invalidation region is common while hovering or resizing.
	// The path must respect the caller's clip, and must leave it in place.
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	gdi.NewProc("IntersectClipRect").Call(dc, 35, 15, 62, 30)
	box(dc, rect{5, 5, 115, 41}, 0x6688aa, 0x6688aa, 9)
	flush()
	gdi.NewProc("RestoreDC").Call(dc, saved)
	if at(34, 23) != 0x121314 || at(35, 23) != 0x6688aa || at(62, 23) != 0x121314 {
		t.Fatal("repaint crossed the invalidation region")
	}
	handles := func() uintptr {
		flush()
		proc, _, _ := kernel.NewProc("GetCurrentProcess").Call()
		n, _, _ := user.NewProc("GetGuiResources").Call(proc, 0)
		return n
	}
	before := handles()
	for i := range 1000 {
		box(dc, rect{0, 0, 120, 39}, bg, bg, 0)
		box(dc, rect{0, 0, 120, 39}, pale, teal, 8)
		if i%2 == 0 {
			flowFocusRing(dc, rect{0, 0, 120, 39})
		}
	}
	after := handles()
	t.Logf("GDI objects over 1000 repaint cycles: %d -> %d", before, after)
	if after > before+3 {
		t.Error("GDI object growth", before, after)
	}
	if path := os.Getenv("WF_SHAPE_CAPTURE"); path != "" {
		box(dc, rect{0, 0, width, height}, bg, bg, 0)
		for i, draw := range []func(uintptr, rect, uintptr, uintptr, int32){gdiBox, box} {
			y := int32(23 + i*65)
			label(dc, rect{14, y, 102, y + 39}, []string{"改前", "改后"}[i], boldFont, ink, 1)
			for j, text := range []string{"重新扫描", "双向同步", "启动同步"} {
				x := int32(113 + j*134)
				b := rect{x, y, x + 120, y + 39}
				draw(dc, b, []uintptr{white, pale, teal}[j], []uintptr{0xdce6ea, teal, teal}[j], 8)
				label(dc, b, text, font, []uintptr{ink, teal, 0xfefefe}[j], 1)
			}
			draw(dc, rect{544, y + 8, 583, y + 31}, teal, teal, 12)
			draw(dc, rect{563, y + 11, 580, y + 28}, 0xfefefe, 0xfefefe, 9)
		}
		flush()
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		for i, c := range pixels {
			img.Pix[4*i], img.Pix[4*i+1], img.Pix[4*i+2], img.Pix[4*i+3] = byte(c>>16), byte(c>>8), byte(c), 255
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, img); err != nil {
			t.Fatal(err)
		}
	}
}
