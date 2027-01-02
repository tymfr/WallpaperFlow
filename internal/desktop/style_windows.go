package desktop

import (
	"unsafe"

	"photo-rotator/internal/art"
)

const (
	panelW = 960
	panelH = 650
	bg     = 0xf0f4f8
	ink    = 0x183947
	muted  = 0x526d79
	teal   = 0x087968
	pale   = 0xe1f3f0
	white  = 0xffffff
)

var (
	boldFont, headingFont, smallFont, whiteBrush uintptr
	headerIcon                                   uintptr
)

func initStyle() {
	makeFont := func(size int32, weight uintptr) uintptr {
		h, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-size), 0, 0, 0, weight, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
		return h
	}
	font = makeFont(14, 400)
	boldFont = makeFont(15, 600)
	headingFont = makeFont(22, 700)
	smallFont = makeFont(13, 400)
	appType.init()
	whiteBrush, _, _ = gdi.NewProc("GetStockObject").Call(0)
	initDeskStyle(makeFont)
	// Draw the original alpha channel over the actual sidebar, including
	// tinted wallpaper. Source builds and UI tests have no PE resources.
	if frames, err := art.IconFrames(); err == nil {
		for _, frame := range frames {
			if frame.Size == 40 {
				headerIcon, _, _ = user.NewProc("CreateIconFromResourceEx").Call(uintptr(unsafe.Pointer(&frame.PNG[0])), uintptr(len(frame.PNG)), 1, 0x30000, 40, 40, 0)
				break
			}
		}
	}
}

func drawBrand(dc, x, y uintptr) {
	if headerIcon != 0 {
		user.NewProc("DrawIconEx").Call(dc, x, y, headerIcon, 40, 40, 0, 0, 3)
	}
}

func freeStyle() {
	appType.close()
	freeDeskStyle()
	if headerIcon != 0 {
		user.NewProc("DestroyIcon").Call(headerIcon)
		headerIcon = 0
	}
	for _, h := range []uintptr{font, boldFont, headingFont, smallFont} {
		gdi.NewProc("DeleteObject").Call(h)
	}
}

func refreshPanel() {
	if mainWindow == 0 {
		return
	}
	user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x81)
	if trayReady {
		notifyIcon(1)
	}
}

func rgb(c uintptr) uintptr { c = themeColor(c); return c&0xff00 | c<<16&0xff0000 | c>>16 }
func box(dc uintptr, r rect, fill, border uintptr, radius int32) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	if radius > 0 && smoothBox(dc, r, fill, border, radius) {
		return
	}
	gdiBox(dc, r, fill, border, radius)
}

func gdiBox(dc uintptr, r rect, fill, border uintptr, radius int32) {
	brush, _, _ := gdi.NewProc("GetStockObject").Call(18)
	pen, _, _ := gdi.NewProc("GetStockObject").Call(19)
	gdi.NewProc("SelectObject").Call(dc, brush)
	gdi.NewProc("SelectObject").Call(dc, pen)
	gdi.NewProc("SetDCBrushColor").Call(dc, rgb(fill))
	gdi.NewProc("SetDCPenColor").Call(dc, rgb(border))
	gdi.NewProc("RoundRect").Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(2*radius), uintptr(2*radius))
}

func label(dc uintptr, r rect, text string, face, color, alignment uintptr) {
	if appearance.Language != 0 {
		if _, exists := english[text]; exists {
			text = tr(text)
		}
	}
	if text == "" || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	color = uiTextInk(color)
	if appType.draw(dc, r, text, appType.face(face), color, alignment) {
		return
	}
	gdi.NewProc("SetBkMode").Call(dc, 1)
	gdi.NewProc("SetTextColor").Call(dc, rgb(color))
	gdi.NewProc("SelectObject").Call(dc, face)
	flags := uintptr(0x824)
	if alignment&0x10 != 0 {
		flags = 0x800
	}
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(text))), 0xffffffff, uintptr(unsafe.Pointer(&r)), flags|alignment)
}

func paintPanel(hwnd uintptr) {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if mini.active {
		drawPlayer(dc, playerButton{}, 0, false)
		return
	}
	if font == 0 {
		return
	}
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(board.Right), uintptr(board.Bottom))
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("DeleteDC").Call(mem)
	defer gdi.NewProc("DeleteObject").Call(bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	// Preserve the parent's update region. Only the requested pixels are
	// transferred, including when Windows has merged two small dirty regions.
	if !popupInFront() && ps.Paint.Right > ps.Paint.Left && ps.Paint.Bottom > ps.Paint.Top {
		r := ps.Paint
		gdi.NewProc("IntersectClipRect").Call(mem, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
	}
	paintDashboard(mem)
	if ps.Paint == board && !desk.settings {
		flow.update = homeUpdateState()
	}
	composeVeil(mem)
	gdi.NewProc("BitBlt").Call(dc, 0, 0, uintptr(board.Right), uintptr(board.Bottom), mem, 0, 0, 0x00cc0020)
}

type drawItem struct {
	Type, ID, Index, Action, State uint32
	Window, DC                     uintptr
	Bounds                         rect
	Data                           uintptr
}

// WM_DRAWITEM supplies a pointer to a DRAWITEMSTRUCT for the duration of the callback.
func drawControl(param uintptr) uintptr {
	d := *(**drawItem)(unsafe.Pointer(&param))
	if d == nil {
		return 0
	}
	dc, r, id := d.DC, d.Bounds, uintptr(d.ID)
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	defer gdi.NewProc("RestoreDC").Call(dc, saved)
	if mini.active {
		if key, ok := playerKey(id); ok {
			drawPlayer(dc, key, d.State, mini.hot == d.Window || (d.State&0x10 != 0 && d.State&0x200 == 0))
			return 1
		}
	}
	if hwnd, _, _ := user.NewProc("GetParent").Call(d.Window); hwnd == mainWindow && paintHomeButton(*d) {
		return 1
	}
	if id == idFolders {
		if int(d.Index) >= len(folders) {
			return 1
		}
		fill, fg := uintptr(white), uintptr(ink)
		if d.State&1 != 0 {
			fill, fg = pale, teal
		}
		box(dc, r, fill, fill, 0)
		x, y := r.Left+14, r.Top+13
		box(dc, rect{x, y, x + 10, y + 8}, 0xd59831, 0xd59831, 2)
		box(dc, rect{x, y + 3, x + 20, y + 16}, 0xf3b84d, 0xf3b84d, 2)
		r.Left += 46
		r.Right -= 10
		path := folders[d.Index]
		if privateMode() {
			path = "安全模式 · 路径已隐藏"
		}
		label(dc, r, path, font, fg, 0x4000)
		return 1
	}
	if id == idAuto || id == idDifferent || id == idIndependent {
		box(dc, r, white, white, 0)
		label(dc, rect{4, 0, 104, 38}, editText(d.Window), font, ink, 0)
		fill, x := uintptr(0x9eafb7), int32(110)
		if (id == idAuto && autoStart) || (id == idDifferent && !current.Mirror) || (id == idIndependent && !current.SharedDesktops) {
			fill, x = teal, 132
		}
		box(dc, rect{106, 6, 158, 32}, fill, fill, 13)
		box(dc, rect{x, 10, x + 18, 28}, white, white, 9)
	} else {
		fill, border, fg, base := uintptr(white), uintptr(0xcfdde1), uintptr(ink), uintptr(white)
		switch id {
		case 1, gApply, gTag, optSave, curateStart:
			fill, border, fg = teal, teal, white
			if darkUI {
				fg = 0x081727
			}
		case idLibrary:
			fill, border, fg, base = teal, teal, white, bg
			if darkUI {
				fg = 0x081727
			}
		case idSafe:
			fill, border, fg, base = 0xfff2d8, 0xf2d194, 0x784716, bg
		case idRules, idOptions:
			base = bg
		case idStart:
			fill, border, fg, base = teal, teal, white, bg
		case idPrev, idNext, idHide, idMini, idAdvanced:
			base = bg
		case idAppearance, idPickStar, idDisplaySettings, idWelcome, idMedia:
			base = bg
		case idPeek, idCurate:
			fill, border, fg, base = pale, 0xafdcd3, teal, bg
		case curateBackground:
			fill, border, fg = pale, 0xafdcd3, teal
		case idSave:
			fill, border, fg, base = teal, teal, white, bg
		case idBrowse:
			fill, border, fg = pale, pale, teal
		}
		if d.State&4 != 0 {
			fg = 0x99aab3
		}
		if d.State&1 != 0 {
			if fg == white {
				fill = 0x10483f
			} else {
				fill = 0xd3e7e5
			}
		}
		if (id == idSave || id == idWelcome) && d.Window == controlID(id) {
			glassButtonBase(*d, base)
		} else {
			box(dc, r, base, base, 0)
		}
		if fg == white && (fill == teal || fill == pale) {
			fg = readable95(0xfefefe, fill)
		}
		box(dc, r, fill, border, 10)
		label(dc, r, editText(d.Window), font, fg, 1)
	}
	if d.State&0x10 != 0 && d.State&0x200 == 0 {
		flowFocusRing(dc, r)
	}
	return 1
}
