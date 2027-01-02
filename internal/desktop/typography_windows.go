package desktop

import (
	"math"
	"syscall"
	"unsafe"
)

// The UI is drawn both on screen and into off-screen buffers. Use
// grayscale glyph coverage in both cases, independent of the LCD subpixel order.
// Fonts and the mutable format/brush belong to a single UI thread.
type uiTypography struct {
	token, body, caption, title, emphasis, section, tiny, symbol, format, wrapped, brush uintptr
}

var (
	appType          uiTypography
	uiGraphicsFromDC = gdip.NewProc("GdipCreateFromHDC")
	uiDeleteGraphics = gdip.NewProc("GdipDeleteGraphics")
	uiTextHint       = gdip.NewProc("GdipSetTextRenderingHint")
	uiTextAlign      = gdip.NewProc("GdipSetStringFormatAlign")
	uiTextTrim       = gdip.NewProc("GdipSetStringFormatTrimming")
	uiTextColor      = gdip.NewProc("GdipSetSolidFillColor")
	uiDrawString     = gdip.NewProc("GdipDrawString")
)

func (s *uiTypography) init() {
	if s.token != 0 {
		return
	}
	s.token, _ = initGraphics()
	if s.token == 0 {
		return
	}
	var family uintptr
	gdip.NewProc("GdipCreateFontFamilyFromName").Call(uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))), 0, uintptr(unsafe.Pointer(&family)))
	if family == 0 {
		return
	}
	defer gdip.NewProc("GdipDeleteFontFamily").Call(family)
	create := func(px float32, style uintptr) uintptr {
		var h uintptr
		const unitPixel = 2
		gdip.NewProc("GdipCreateFont").Call(family, uintptr(math.Float32bits(px)), style, unitPixel, uintptr(unsafe.Pointer(&h)))
		return h
	}
	s.title = create(22, 1)
	s.emphasis = create(15, 1)
	s.section = create(20, 1)
	s.tiny = create(12, 0)
	s.body = create(14, 0)
	s.caption = create(13, 0)
	// Keep MDL2's private-use mapping. Use the same antialiased text pipeline
	// as button captions only if the exact icon family is installed.
	var icons uintptr
	gdip.NewProc("GdipCreateFontFamilyFromName").Call(uintptr(unsafe.Pointer(wide("Segoe MDL2 Assets"))), 0, uintptr(unsafe.Pointer(&icons)))
	if icons != 0 {
		gdip.NewProc("GdipCreateFont").Call(icons, uintptr(math.Float32bits(18)), 0, 2, uintptr(unsafe.Pointer(&s.symbol)))
		gdip.NewProc("GdipDeleteFontFamily").Call(icons)
	}
	gdip.NewProc("GdipCreateStringFormat").Call(0, 0, uintptr(unsafe.Pointer(&s.wrapped)))
	const noWrap = 0x1000
	gdip.NewProc("GdipCreateStringFormat").Call(noWrap, 0, uintptr(unsafe.Pointer(&s.format)))
	if s.format != 0 {
		gdip.NewProc("GdipSetStringFormatLineAlign").Call(s.format, 1)
	}
	gdip.NewProc("GdipCreateSolidFill").Call(0xff000000, uintptr(unsafe.Pointer(&s.brush)))
}

func (s *uiTypography) close() {
	if s.token == 0 {
		return
	}
	for _, h := range []uintptr{s.title, s.body, s.caption, s.emphasis, s.section, s.tiny, s.symbol} {
		if h != 0 {
			gdip.NewProc("GdipDeleteFont").Call(h)
		}
	}
	if s.brush != 0 {
		gdip.NewProc("GdipDeleteBrush").Call(s.brush)
	}
	if s.wrapped != 0 {
		gdip.NewProc("GdipDeleteStringFormat").Call(s.wrapped)
	}
	if s.format != 0 {
		gdip.NewProc("GdipDeleteStringFormat").Call(s.format)
	}
	gdip.NewProc("GdiplusShutdown").Call(s.token)
	*s = uiTypography{}
}

func uiTextInk(c uintptr) uintptr {
	// White glyphs over a photograph stay bright in every theme. Pure white
	// otherwise represents the theme's surface and turns dark at night.
	if c == white {
		return 0xfefefe
	}
	if !darkUI && appearance.Preset == 0 {
		switch c {
		case ink:
			return 0x283448
		case muted:
			return 0x637189
		}
	}
	return c
}

// Unknown fonts retain the native GDI fallback.
func (s *uiTypography) face(h uintptr) uintptr {
	if h == 0 {
		return 0
	}
	switch h {
	case font:
		return s.body
	case headingFont, desk.number:
		return s.title
	case boldFont:
		return s.emphasis
	case smallFont:
		return s.caption
	case desk.title:
		return s.section
	case desk.symbol:
		return s.symbol
	case desk.exposureFont:
		return s.tiny
	}
	return 0
}

func (s *uiTypography) draw(dc uintptr, r rect, text string, f, color, align uintptr) bool {
	format := s.format
	if align&0x10 != 0 {
		format = s.wrapped
	}
	if f == 0 || format == 0 || s.brush == 0 || dc == 0 || r.Right <= r.Left || r.Bottom <= r.Top {
		return false
	}
	// GDI also draws icons and backgrounds into this DC between labels. Do
	// not keep a Graphics object bound to it outside the text operation.
	var g uintptr
	if rc, _, _ := uiGraphicsFromDC.Call(dc, uintptr(unsafe.Pointer(&g))); rc != 0 {
		return false
	}
	defer uiDeleteGraphics.Call(g)
	const antiAlias = 4
	uiTextHint.Call(g, antiAlias)
	uiTextAlign.Call(format, align&3)
	trim := uintptr(3) // StringTrimmingEllipsisCharacter
	if align&0x4000 != 0 {
		trim = 5
	} // StringTrimmingEllipsisPath
	uiTextTrim.Call(format, trim)
	uiTextColor.Call(s.brush, 0xff000000|themeColor(color))
	bounds := [4]float32{float32(r.Left), float32(r.Top), float32(r.Right - r.Left), float32(r.Bottom - r.Top)}
	rc, _, _ := uiDrawString.Call(g, uintptr(unsafe.Pointer(wide(text))), 0xffffffff, f, uintptr(unsafe.Pointer(&bounds)), format, s.brush)
	return rc == 0
}

// Standard static text is still a native HWND for accessibility. Retain the
// parent-selected background and text colors. Never subclass image, owner-
// drawn or input controls using this procedure.
var uiStaticProc = syscall.NewCallback(func(h, msg, w, l, id, style uintptr) uintptr {
	if msg == wmPaint || msg == 0x318 {
		face := send(h, 0x31, 0, 0)
		if f := appType.face(face); f != 0 {
			paint := func(dc uintptr) {
				var r rect
				user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
				parent, _, _ := user.NewProc("GetParent").Call(h)
				brush := send(parent, 0x138, dc, h)
				if brush != 0 {
					user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), brush)
				}
				color, _, _ := gdi.NewProc("GetTextColor").Call(dc)
				c := color&0xff00 | (color&0xff)<<16 | color>>16&0xff
				if c == white {
					c = 0xfefefe
				}
				align := style & 3
				if style&0x8000 != 0 {
					align |= 0x4000
				} else if style&0x200 == 0 && r.Bottom >= 36 {
					align |= 0x10
				}
				value := editText(h)
				if value != "" && !appType.draw(dc, r, value, f, uiTextInk(c), align) {
					label(dc, r, value, face, c, align)
				}
			}
			if msg == wmPaint {
				settingPaint(h, paint)
			} else {
				paint(w)
			}
			return 0
		}
	}
	ret, _, _ := settingsComctl.NewProc("DefSubclassProc").Call(h, msg, w, l)
	if msg == 0xc {
		settingInvalidate(h)
	}
	return ret
})
