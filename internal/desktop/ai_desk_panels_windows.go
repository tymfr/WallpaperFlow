package desktop

import (
	"syscall"
	"unsafe"
)

// Use the same logical rectangles for controls, painted labels and charts.
type paneLayout struct{ left, width, height, w, h int32 }

func (p paneLayout) mapRect(r rect) rect {
	if p.w == 0 {
		return r
	}
	x := func(n int32) int32 { return p.left + (n-p.left)*p.w/p.width }
	y := func(n int32) int32 { return n * p.h / p.height }
	return rect{x(r.Left), y(r.Top), x(r.Right), y(r.Bottom)}
}
func (p paneLayout) place(h uintptr, b rect, off point) {
	r := p.mapRect(b)
	height := min(r.Bottom-r.Top, b.Bottom-b.Top+12)
	y := (r.Top + r.Bottom - height) / 2
	var name [16]uint16
	user.NewProc("GetClassNameW").Call(h, uintptr(unsafe.Pointer(&name[0])), 16)
	if syscall.UTF16ToString(name[:]) == "ComboBox" {
		height = 300
	}
	user.NewProc("SetWindowPos").Call(h, 0, uintptr(r.Left-off.X), uintptr(y-off.Y), uintptr(r.Right-r.Left), uintptr(height), 4|swpNoActivate)
}
func (u *studioUI) editorLayout() paneLayout {
	return paneLayout{160, 546, 578, 546 + u.dx, 578 + u.dy}
}
func (u *studioUI) settingsLayout() paneLayout {
	return paneLayout{160, studioW - 160, 578, studioW - 160 + u.dx, 578 + u.dy}
}

type analysisPanel struct {
	h, style uintptr
	original rect
	controls map[uintptr]rect
	layout   paneLayout
}

func (u *studioUI) panel(tab uintptr) *analysisPanel {
	if tab < adCurate || tab > adScoring {
		return nil
	}
	return u.panels[tab-adCurate]
}
func displayAnalysisTool(h, tab uintptr) {
	u := studio
	if u == nil || h == 0 {
		if h != 0 {
			displayForm(h)
		}
		return
	}
	p := u.panel(tab)
	if p == nil || p.h != h {
		if u.mounting != tab {
			displayForm(h)
			return
		}
		style, _, _ := user.NewProc("GetWindowLongW").Call(h, ^uintptr(15))
		p = &analysisPanel{h: h, style: style, original: windowBounds(h), controls: map[uintptr]rect{}}
		var b rect
		user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&b)))
		p.layout = paneLayout{width: b.Right, height: b.Bottom}
		get := user.NewProc("GetWindow")
		for c, _, _ := get.Call(h, 5); c != 0; c, _, _ = get.Call(c, 2) {
			r := windowBounds(c)
			user.NewProc("MapWindowPoints").Call(0, h, uintptr(unsafe.Pointer(&r)), 2)
			p.controls[c] = r
		}
		user.NewProc("ShowWindow").Call(h, 0)
		user.NewProc("SetWindowLongW").Call(h, ^uintptr(15), 0x46000000)
		user.NewProc("SetParent").Call(h, u.h)
		u.panels[tab-adCurate] = p
	}
	if u.tab != tab {
		u.setTab(tab)
	} else {
		u.layoutPanels()
	}
	if u.mounting == 0 {
		displayForm(u.h)
	}
}
func (u *studioUI) layoutPanels() {
	for i, p := range u.panels {
		if p == nil {
			continue
		}
		if p != u.panel(u.tab) {
			deskShow(p.h, false)
			continue
		}
		top := int32(58)
		if i == 2 {
			top = 0
		}
		p.layout.w, p.layout.h = studioW-160+u.dx, studioH+u.dy-top
		user.NewProc("SetWindowPos").Call(p.h, 0, uintptr(160-u.offset.X), uintptr(top-u.offset.Y), uintptr(p.layout.w), uintptr(p.layout.h), 0x34)
		for c, b := range p.controls {
			p.layout.place(c, b, point{})
		}
		deskShow(p.h, true)
		user.NewProc("RedrawWindow").Call(p.h, 0, 0, 0x85)
	}
}
func panelClosed(h uintptr) {
	if studio == nil {
		return
	}
	for i, p := range studio.panels {
		if p != nil && p.h == h {
			studio.panels[i] = nil
			if studio.tab == adCurate+uintptr(i) {
				studio.setTab(adPicks)
			}
		}
	}
}
func (u *studioUI) releaseBatch() {
	p := u.panel(adCurate)
	if p == nil || curateUI.job == nil && curateUI.managedID == "" {
		return
	}
	deskShow(p.h, false)
	user.NewProc("SetParent").Call(p.h, 0)
	user.NewProc("SetWindowLongW").Call(p.h, ^uintptr(15), p.style&^0x10000000)
	r := p.original
	user.NewProc("SetWindowPos").Call(p.h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x34)
	for c, b := range p.controls {
		(paneLayout{}).place(c, b, point{})
	}
	u.panels[0] = nil
}
func (u *studioUI) toggleFullscreen() {
	defer func() {
		caption := iqText("全屏 F11", "Full F11")
		if u.savedStyle != 0 {
			caption = iqText("退出 F11", "Exit F11")
		}
		setText(u.controls[adFullscreen], caption)
	}()
	h := u.h
	if u.savedStyle != 0 {
		user.NewProc("SetWindowLongW").Call(h, ^uintptr(15), u.savedStyle)
		r := u.savedBounds
		user.NewProc("SetWindowPos").Call(h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x34)
		u.savedStyle = 0
		if u.wasZoomed {
			user.NewProc("ShowWindow").Call(h, 3)
		}
		return
	}
	z, _, _ := user.NewProc("IsZoomed").Call(h)
	u.wasZoomed = z != 0
	r := windowBounds(h)
	screen := fullScreenAt(point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2})
	if u.wasZoomed {
		user.NewProc("ShowWindow").Call(h, 9)
	}
	u.savedBounds = windowBounds(h)
	u.savedStyle, _, _ = user.NewProc("GetWindowLongW").Call(h, ^uintptr(15))
	user.NewProc("SetWindowLongW").Call(h, ^uintptr(15), u.savedStyle&^0xcf0000|wsPopup)
	user.NewProc("SetWindowPos").Call(h, 0, uintptr(screen.Left), uintptr(screen.Top), uintptr(screen.Right-screen.Left), uintptr(screen.Bottom-screen.Top), 0x34)
}
