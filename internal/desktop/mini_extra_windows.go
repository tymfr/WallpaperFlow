package desktop

import (
	"math"
	"time"
	"unsafe"
)

// The main controller supplies the combined manual/automatic privacy policy.
var miniPreviewAllowed = func() bool { return true }

type miniFeatures struct {
	size, opacity      int
	light              bool
	fraction           float64
	wheel              int
	lastPress, hoverAt time.Time
	lastPoint          point
	layered            bool
}

var miniExtra = miniFeatures{size: 100, opacity: 100, fraction: -1}

func scaled(n int) int32 { return int32((n*miniExtra.size + 50) / 100) }
func miniKeyBounds(k playerButton) rect {
	if prefs.PlayerLayout != miniClassic {
		return miniBounds(k)
	}
	x, y, s := scaled(int(k.left)), scaled(9), scaled(miniSize)
	return rect{x, y, x + s, y + s}
}

// Repaint at the requested resolution, without resetting controls or rotation.
func configureMini(size, opacity int, light bool) {
	if size != 80 && size != 120 {
		size = 100
	}
	if opacity == 0 {
		opacity = 100
	}
	opacity = max(50, min(100, opacity))
	if miniExtra.size == size && miniExtra.opacity == opacity && miniExtra.light == light {
		return
	}
	miniExtra.size, miniExtra.opacity, miniExtra.light = size, opacity, light
	if mainWindow == 0 || !mini.active {
		return
	}
	miniResize()
}

func miniResize() {
	setHotPlayerButton(0)
	syncMiniSkin()
	hideMiniPreview()
	r := windowBounds(mainWindow)
	if dock.tab != 0 {
		r = dock.panel
	}
	if miniCollapsed() && mini.floatingAnchor != (rect{}) {
		r = mini.floatingAnchor
		mini.floatingAnchor = rect{}
	}
	center := point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2}
	w, h := miniDimensions()
	if prefs.PlayerLayout == miniFloating {
		r.Left, r.Top = center.X-w/2, center.Y-h/2
	}
	r.Right, r.Bottom = r.Left+w, r.Top+h
	if work, ok := monitorWork(center); ok {
		r = fitWindow(r, work)
		if dock.tab != 0 {
			if target, ok := placeAtEdge(r, work, dock.side); ok {
				r = target
			}
		}
	}
	placeControls()
	user.NewProc("SetWindowPos").Call(mainWindow, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 4|swpNoActivate)
	applyMiniFrame()
	if dock.tab != 0 {
		dock.panel = r
		if dock.folded {
			p, _ := cursorPoint()
			dock.fold(p)
		}
	}
	user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x81)
}

func applyMiniFrame() {
	var region uintptr
	if mini.active {
		w, h := miniDimensions()
		radius := h
		if prefs.PlayerLayout != miniClassic && !miniCollapsed() {
			radius = scaled(36)
		}
		region, _, _ = gdi.NewProc("CreateRoundRectRgn").Call(0, 0, uintptr(w+1), uintptr(h+1), uintptr(radius), uintptr(radius))
	}
	if ok, _, _ := user.NewProc("SetWindowRgn").Call(mainWindow, region, 1); ok == 0 && region != 0 {
		gdi.NewProc("DeleteObject").Call(region)
	}
	const layered = 0x80000
	const exStyle = ^uintptr(19)
	style, _, _ := user.NewProc("GetWindowLongW").Call(mainWindow, exStyle)
	if mini.active && miniExtra.opacity < 100 {
		if style&layered == 0 {
			user.NewProc("SetWindowLongW").Call(mainWindow, exStyle, style|layered)
			miniExtra.layered = true
		}
		alpha := uintptr((255*miniExtra.opacity + 50) / 100)
		user.NewProc("SetLayeredWindowAttributes").Call(mainWindow, 0, alpha, 2)
	} else if miniExtra.layered {
		user.NewProc("SetWindowLongW").Call(mainWindow, exStyle, style&^layered)
		miniExtra.layered = false
	}
}

func miniProgressTrack() rect {
	if prefs.PlayerLayout != miniClassic {
		w, h := miniDimensions()
		return rect{scaled(21), h - scaled(9), w - scaled(21), h - scaled(6)}
	}
	return rect{scaled(33), scaled(60), scaled(miniW - 33), scaled(62)}
}

func miniProgressWidth(fraction float64) int32 {
	if fraction < 0 {
		return -1
	}
	r := miniProgressTrack()
	return int32(math.Round(float64(r.Right-r.Left) * fraction))
}

func miniProgress(fraction float64) {
	if math.IsNaN(fraction) || fraction < 0 {
		fraction = -1
	}
	fraction = min(1, fraction)
	before := miniProgressWidth(miniExtra.fraction)
	miniExtra.fraction = fraction
	if mainWindow != 0 && mini.active {
		syncMiniSkin()
		if before == miniProgressWidth(fraction) {
			return
		}
		r := miniProgressTrack()
		user.NewProc("InvalidateRect").Call(mainWindow, uintptr(unsafe.Pointer(&r)), 0)
	}
}

func paintMiniProgress(dc uintptr) {
	if miniExtra.fraction < 0 || privateMode() {
		return
	}
	base, accent := mini.skin.ProgressColors()
	r := miniProgressTrack()
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	box(dc, r, uintptr(base), uintptr(base), 1)
	r.Right = r.Left + miniProgressWidth(miniExtra.fraction)
	if r.Right > r.Left {
		box(dc, r, uintptr(accent), uintptr(accent), 1)
	}
	gdi.NewProc("RestoreDC").Call(dc, saved)
}

// The panel uses HTCAPTION for dragging the free area. Classes without
// CS_DBLCLKS report two separate non-client presses instead of WM_NCLBUTTONDBLCLK.
func miniDoubleClick(p point, now time.Time) bool {
	last := miniExtra.lastPoint
	interval, _, _ := user.NewProc("GetDoubleClickTime").Call()
	width, _, _ := user.NewProc("GetSystemMetrics").Call(36)
	height, _, _ := user.NewProc("GetSystemMetrics").Call(37)
	if !miniExtra.lastPress.IsZero() && now.Sub(miniExtra.lastPress) <= time.Duration(interval)*time.Millisecond &&
		absMini(p.X-last.X) <= int32(width)/2 && absMini(p.Y-last.Y) <= int32(height)/2 {
		miniExtra.lastPress = time.Time{}
		return true
	}
	miniExtra.lastPress, miniExtra.lastPoint = now, p
	return false
}
func absMini(n int32) int32 {
	if n < 0 {
		return -n
	}
	return n
}

func stepMiniWheel(delta int) uintptr {
	if delta > 0 && miniExtra.wheel < 0 || delta < 0 && miniExtra.wheel > 0 {
		miniExtra.wheel = 0
	}
	miniExtra.wheel += delta
	if miniExtra.wheel >= 120 {
		miniExtra.wheel %= 120
		return idPrev
	}
	if miniExtra.wheel <= -120 {
		miniExtra.wheel %= 120
		return idNext
	}
	return 0
}

func miniEvent(msg uint32, w, l uintptr) bool {
	p := point{int32(int16(l)), int32(int16(l >> 16))}
	switch msg {
	case 0x20a: // WM_MOUSEWHEEL
		if !windowBounds(mainWindow).contains(p) {
			return false
		}
		if id := stepMiniWheel(int(int16(w >> 16))); id != 0 {
			hideMiniPreview()
			if wall != nil && (id != idPrev || canGoBack()) {
				user.NewProc("PostMessageW").Call(mainWindow, wmCommand, id, 0)
			}
		}
		return true
	case 0xa1, 0xa3: // WM_NCLBUTTONDOWN, WM_NCLBUTTONDBLCLK
		hideMiniPreview()
		if w == 2 && (msg == 0xa3 || miniDoubleClick(p, time.Now())) {
			showPanel()
			return true
		}
	case wmCommand:
		hideMiniPreview()
		miniExtra.lastPress = time.Time{}
		if w>>16 != 0 {
			return false
		}
		switch w & 0xffff {
		case miniFavorite:
			if p := miniPhoto(); p != "" {
				describeError(markFavorite(p))
				refreshPanel()
			}
			return true
		case miniRate:
			if miniPhoto() != "" {
				describeError(miniMenu(true))
				refreshPanel()
			}
			return true
		}
	case wmTimer:
		if w == miniMouseTimer {
			miniPoll()
			return true
		}
		if w == miniHoverTimer {
			checkMiniPreview()
		}
	case 0x18: // WM_SHOWWINDOW
		if w == 0 {
			hideMiniPreview()
		}
	case wmSize, wmDestroy:
		hideMiniPreview()
	}
	return false
}

const miniPreviewClass = "PhotoRotatorHoverPreview"

var miniPreview struct {
	registered   bool
	hwnd, bitmap uintptr
}

func hideMiniPreview() {
	miniExtra.hoverAt = time.Time{}
	if miniPreview.hwnd != 0 {
		user.NewProc("DestroyWindow").Call(miniPreview.hwnd)
		miniPreview.hwnd = 0
	}
	if miniPreview.bitmap != 0 {
		gdi.NewProc("DeleteObject").Call(miniPreview.bitmap)
		miniPreview.bitmap = 0
		if mini.tooltip != 0 {
			send(mini.tooltip, 0x401, 1, 0)
		}
	}
}

func checkMiniPreview() {
	if mini.hot == 0 || childID(mini.hot) != idPeek || peek.hwnd != 0 || wall == nil || !miniPreviewAllowed() {
		hideMiniPreview()
		return
	}
	if miniPreview.hwnd != 0 || miniExtra.hoverAt.IsZero() || time.Since(miniExtra.hoverAt) < 330*time.Millisecond {
		return
	}
	miniExtra.hoverAt = time.Time{}
	p, ok := cursorPoint()
	if !ok || !windowBounds(mini.hot).contains(p) {
		return
	}
	visible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow)
	if visible == 0 {
		return
	}
	if work, ok := monitorWork(p); ok {
		showMiniPreview(windowBounds(mainWindow), work)
	}
}

// Render only once, then free GDI+ immediately. This overlay never owns the
// preview viewer or the original photo files and cannot consume a queue entry.
func showMiniPreview(bar, work rect) {
	if !mini.active || peek.hwnd != 0 || wall == nil || miniPreview.hwnd != 0 || !miniPreviewAllowed() {
		return
	}
	if !miniPreview.registered {
		if err := register(miniPreviewClass, miniPreviewProc, 0); err != nil {
			return
		}
		miniPreview.registered = true
	}
	if err := loadPeek(); err != nil {
		closePeek()
		return
	}
	defer closePeek()
	w := scaled(304)
	h := max(scaled(80), min(scaled(202), int32(float64(w)*float64(saver.height)/max(1, float64(saver.width)))))
	x, y := bar.Right-w, bar.Top-h-8
	if y < work.Top {
		y = bar.Bottom + 8
	}
	where := fitWindow(rect{x, y, x + w, y + h}, work)
	dc, _, _ := user.NewProc("GetDC").Call(0)
	if dc == 0 {
		return
	}
	defer user.NewProc("ReleaseDC").Call(0, dc)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(w), uintptr(h))
	if bmp == 0 {
		return
	}
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	err := drawPhoto(mem, w, h)
	gdi.NewProc("SelectObject").Call(mem, old)
	if err != nil {
		gdi.NewProc("DeleteObject").Call(bmp)
		return
	}
	hwnd, err := createWindow(0x08000088, miniPreviewClass, "", wsPopup, where.Left, where.Top, w, h, mainWindow, 0)
	if err != nil {
		gdi.NewProc("DeleteObject").Call(bmp)
		return
	}
	miniPreview.hwnd, miniPreview.bitmap = hwnd, bmp
	if mini.tooltip != 0 {
		send(mini.tooltip, 0x401, 0, 0)
	}
	user.NewProc("ShowWindow").Call(hwnd, 4)
}
func miniPreviewProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case wmPaint:
		var ps paintStruct
		dc, _, _ := user.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if miniPreview.bitmap != 0 {
			mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
			old, _, _ := gdi.NewProc("SelectObject").Call(mem, miniPreview.bitmap)
			r := windowBounds(hwnd)
			gdi.NewProc("BitBlt").Call(dc, 0, 0, uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), mem, 0, 0, 0x00cc0020)
			gdi.NewProc("SelectObject").Call(mem, old)
			gdi.NewProc("DeleteDC").Call(mem)
		}
		user.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	case 0x21:
		return 3
	case wmDestroy:
		miniPreview.hwnd = 0
	default:
		result, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return result
	}
	return 0
}
