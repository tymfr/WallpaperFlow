package desktop

import (
	"time"
	"unsafe"
)

const (
	edgeClass     = "PhotoRotatorEdge"
	edgeTimer     = 3
	edgeSnap      = 16
	edgeWidth     = 8
	edgeHeight    = 108
	edgeHover     = 150 * time.Millisecond
	edgeLeave     = 550 * time.Millisecond
	swpNoSize     = 1
	swpNoMove     = 2
	swpNoActivate = 0x10
	swpShow       = 0x40
	topMost       = ^uintptr(0)
	notTopMost    = ^uintptr(1)
)

type edgeDock struct {
	side                         edgeSide
	tab                          uintptr
	panel                        rect
	drop                         point
	folded, moving, waitForLeave bool
	since                        time.Time
}

type edgeSide uint8

const (
	edgeRight edgeSide = iota
	edgeLeft
	edgeTop
	edgeBottom
)

var dock edgeDock

func (r rect) contains(p point) bool {
	return p.X >= r.Left && p.X < r.Right && p.Y >= r.Top && p.Y < r.Bottom
}

// The pointer determines the intended monitor even when most of the dragged
// window has crossed onto a neighbouring display.
func snapRight(win, work rect) (rect, bool) {
	w, h := win.Right-win.Left, win.Bottom-win.Top
	if win.Right < work.Right-edgeSnap || win.Left >= work.Right || w > work.Right-work.Left || h > work.Bottom-work.Top {
		return rect{}, false
	}
	y := max(work.Top, min(win.Top, work.Bottom-h))
	return rect{work.Right - w, y, work.Right, y + h}, true
}

func placeAtEdge(win, work rect, side edgeSide) (rect, bool) {
	w, h := win.Right-win.Left, win.Bottom-win.Top
	if w <= 0 || h <= 0 || w > work.Right-work.Left || h > work.Bottom-work.Top {
		return rect{}, false
	}
	fit := fitWindow(win, work)
	switch side {
	case edgeBottom:
		fit.Bottom = work.Bottom
		fit.Top = fit.Bottom - h
	case edgeTop:
		fit.Top = work.Top
		fit.Bottom = fit.Top + h
	case edgeLeft:
		fit.Left = work.Left
		fit.Right = fit.Left + w
	default:
		fit.Right = work.Right
		fit.Left = fit.Right - w
	}
	return fit, true
}

func snapEdge(win, work rect, p point) (rect, edgeSide, bool) {
	if win.Right <= work.Left || win.Left >= work.Right || win.Bottom <= work.Top || win.Top >= work.Bottom {
		return rect{}, 0, false
	}
	// At a corner, the pointer position disambiguates which edge is intended.
	nearest := int32(1 << 30)
	var side edgeSide
	for _, c := range []struct {
		side          edgeSide
		gap, distance int32
	}{
		{edgeRight, work.Right - win.Right, work.Right - p.X},
		{edgeLeft, win.Left - work.Left, p.X - work.Left},
		{edgeTop, win.Top - work.Top, p.Y - work.Top},
		{edgeBottom, work.Bottom - win.Bottom, work.Bottom - p.Y},
	} {
		if c.gap <= edgeSnap && c.distance < nearest {
			nearest, side = c.distance, c.side
		}
	}
	if nearest == 1<<30 {
		return rect{}, 0, false
	}
	r, ok := placeAtEdge(win, work, side)
	return r, side, ok
}

func (d *edgeDock) tabRect() rect {
	r := d.panel
	if d.side == edgeTop || d.side == edgeBottom {
		width := min(int32(edgeHeight), r.Right-r.Left)
		x := r.Left + (r.Right-r.Left-width)/2
		if d.side == edgeBottom {
			return rect{x, r.Bottom - edgeWidth, x + width, r.Bottom}
		}
		return rect{x, r.Top, x + width, r.Top + edgeWidth}
	}
	height := min(int32(edgeHeight), r.Bottom-r.Top)
	y := r.Top + (r.Bottom-r.Top-height)/2
	if d.side == edgeLeft {
		return rect{r.Left, y, r.Left + edgeWidth, y + height}
	}
	return rect{r.Right - edgeWidth, y, r.Right, y + height}
}

func (d *edgeDock) overEdge(p point) bool {
	// Keep the visible handle small. The last three pixels along the panel
	// are also active so the user can reach it from the title bar.
	if d.tabRect().contains(p) {
		return true
	}
	if !d.panel.contains(p) {
		return false
	}
	switch d.side {
	case edgeBottom:
		return p.Y >= d.panel.Bottom-3
	case edgeTop:
		return p.Y < d.panel.Top+3
	case edgeLeft:
		return p.X < d.panel.Left+3
	default:
		return p.X >= d.panel.Right-3
	}
}

func (d *edgeDock) shouldToggle(p point, now time.Time) bool {
	if d.moving || d.tab == 0 {
		return false
	}
	delay := edgeLeave
	if d.folded {
		if !d.overEdge(p) {
			d.waitForLeave = false
			d.since = time.Time{}
			return false
		}
		if d.waitForLeave {
			// The pointer may already be at the screen edge on release.
			// Moving along the edge to the handle should still work.
			delta := p.Y - d.drop.Y
			if d.side == edgeTop || d.side == edgeBottom {
				delta = p.X - d.drop.X
			}
			if delta >= -6 && delta <= 6 {
				return false
			}
			d.waitForLeave = false
		}
		delay = edgeHover
	} else {
		r := d.panel
		if (rect{r.Left - 5, r.Top - 5, r.Right + 5, r.Bottom + 5}).contains(p) {
			d.since = time.Time{}
			return false
		}
	}
	if d.since.IsZero() {
		d.since = now
	}
	return now.Sub(d.since) >= delay
}

func cursorPoint() (point, bool) {
	var p point
	ok, _, _ := user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
	return p, ok != 0
}

func monitorWork(p point) (rect, bool) {
	return workForRect(rect{p.X, p.Y, p.X + 1, p.Y + 1})
}
func workForRect(probe rect) (rect, bool) {
	monitor, _, _ := user.NewProc("MonitorFromRect").Call(uintptr(unsafe.Pointer(&probe)), 2)
	var info struct {
		size         uint32
		screen, work rect
		flags        uint32
	}
	info.size = uint32(unsafe.Sizeof(info))
	ok, _, _ := user.NewProc("GetMonitorInfoW").Call(monitor, uintptr(unsafe.Pointer(&info)))
	return info.work, ok != 0
}

func (d *edgeDock) detach() {
	if d.tab != 0 {
		user.NewProc("KillTimer").Call(mainWindow, edgeTimer)
		user.NewProc("DestroyWindow").Call(d.tab)
		order := notTopMost
		if mini.active {
			order = topMost
		}
		user.NewProc("SetWindowPos").Call(mainWindow, order, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
	}
	*d = edgeDock{}
}

func (d *edgeDock) fold(p point) {
	hideMiniPreview()
	r := d.tabRect()
	ok, _, _ := user.NewProc("SetWindowPos").Call(d.tab, topMost, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), swpNoActivate|swpShow)
	if ok == 0 {
		d.detach()
		return
	}
	d.folded = true
	d.since = time.Time{}
	d.waitForLeave = d.overEdge(p)
	d.drop = p
	user.NewProc("ShowWindow").Call(mainWindow, 0)
}

func (d *edgeDock) reveal() {
	if !d.folded {
		return
	}
	r := d.panel
	ok, _, _ := user.NewProc("SetWindowPos").Call(mainWindow, topMost, uintptr(r.Left), uintptr(r.Top), 0, 0, swpNoActivate|swpNoSize|swpShow)
	if ok == 0 {
		return
	}
	d.folded = false
	d.since = time.Time{}
	user.NewProc("ShowWindow").Call(d.tab, 0)
}

func (d *edgeDock) finishMove() {
	if !d.moving {
		return
	}
	d.detach()
	if homeMaximized() {
		return
	}
	p, ok := cursorPoint()
	if !ok {
		return
	}
	var win rect
	if success, _, _ := user.NewProc("GetWindowRect").Call(mainWindow, uintptr(unsafe.Pointer(&win))); success == 0 {
		return
	}
	work, ok := monitorWork(p)
	if !ok {
		return
	}
	target, side, ok := snapEdge(win, work, p)
	if !ok {
		return
	}
	d.side = side
	d.attach(target, p)
}

func (d *edgeDock) attach(target rect, p point) {
	// A separate, non-activating tool window avoids placing a hidden panel
	// over a second monitor. It never gets a taskbar button.
	const tabStyle = 0x08000080
	tab, err := createWindow(tabStyle, edgeClass, title, wsPopup, 0, 0, edgeWidth, edgeHeight, 0, 0)
	if err != nil {
		return
	}
	d.tab, d.panel = tab, target
	if id, _, _ := user.NewProc("SetTimer").Call(mainWindow, edgeTimer, 75, 0); id == 0 {
		d.detach()
		return
	}
	d.fold(p)
	if d.folded {
		user.NewProc("SetWindowPos").Call(mainWindow, notTopMost, uintptr(target.Left), uintptr(target.Top), 0, 0, swpNoSize|swpNoActivate)
	}
}

func (d *edgeDock) reposition() {
	r := d.panel
	work, ok := monitorWork(point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2})
	if !ok {
		return
	}
	target, ok := placeAtEdge(r, work, d.side)
	if !ok {
		d.detach()
		user.NewProc("SetWindowPos").Call(mainWindow, 0, uintptr(work.Left), uintptr(work.Top), 0, 0, swpNoActivate|swpNoSize|swpShow)
		return
	}
	d.panel = target
	user.NewProc("SetWindowPos").Call(mainWindow, 0, uintptr(target.Left), uintptr(target.Top), 0, 0, swpNoActivate|swpNoSize|4)
	if d.folded {
		p, _ := cursorPoint()
		d.fold(p)
	}
}

func (d *edgeDock) tick() {
	if d.tab == 0 || d.moving || mini.popup {
		return
	}
	if !d.folded {
		enabled, _, _ := user.NewProc("IsWindowEnabled").Call(mainWindow)
		captured, _, _ := user.NewProc("GetCapture").Call()
		if enabled == 0 || captured != 0 {
			d.since = time.Time{}
			return
		}
	}
	p, ok := cursorPoint()
	if !ok || !d.shouldToggle(p, time.Now()) {
		return
	}
	if d.folded {
		d.reveal()
	} else {
		d.fold(p)
	}
}

// Let the illustrated header act as a title bar, too.
func panelHitTest(hwnd, w, l uintptr) uintptr {
	hit, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, 0x84, w, l)
	if hit == 1 {
		p := point{int32(int16(l)), int32(int16(l >> 16))}
		user.NewProc("ScreenToClient").Call(hwnd, uintptr(unsafe.Pointer(&p)))
		if mini.active {
			if miniCollapsed() {
				return 2
			}
			if prefs.PlayerLayout != miniClassic {
				for _, key := range miniActions {
					if miniKeyBounds(key).contains(p) {
						return 1
					}
				}
			}
			for _, key := range playerKeys {
				if miniKeyBounds(key).contains(p) {
					return 1
				}
			}
			return 2
		}
		// The photo starts above the bottom of the title drag area.
		if p.Y >= 0 && p.Y < 78 && (desk.settings || !flow.focus && !hero.contains(p)) {
			return 2
		}
	}
	return hit
}

func edgeProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case wmPaint:
		var ps paintStruct
		dc, _, _ := user.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		var r rect
		user.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&r)))
		box(dc, r, teal, teal, 0)
		grip := rect{3, r.Bottom / 3, 5, 2 * r.Bottom / 3}
		if r.Right > r.Bottom {
			grip = rect{r.Right / 3, 3, 2 * r.Right / 3, 5}
		}
		box(dc, grip, 0xb4f2de, 0xb4f2de, 1)
		user.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	case 0x201: // Explicit click opens immediately, even just after a drop.
		dock.reveal()
	case 0x21: // MA_NOACTIVATE
		return 3
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return v
	}
	return 0
}
