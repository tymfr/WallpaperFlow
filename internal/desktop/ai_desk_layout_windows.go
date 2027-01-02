package desktop

import "unsafe"

const studioStyle = 0x02cf0000 // WS_OVERLAPPEDWINDOW | WS_CLIPCHILDREN

func (u *studioUI) columns() int {
	if len(u.cards) >= 4 && len(u.cards) <= 6 {
		return 2
	}
	return min(7, 3+int(u.dx/230))
}
func (u *studioUI) rows() int     { return min(6, 3+int(u.dy/170)) }
func (u *studioUI) pageSize() int { return u.columns() * u.rows() }
func (u *studioUI) tileBounds(i int) rect {
	cols, rows := u.columns(), int32(u.rows())
	x, y := int32(i%cols), int32(i/cols)
	w, h := 519+u.dx, 378+u.dy
	return rect{178 + x*w/int32(cols), 119 + y*h/rows, 169 + (x+1)*w/int32(cols), 110 + (y+1)*h/rows}
}

func (u *studioUI) rememberControls() {
	u.settingsBounds = make(map[uintptr]rect)
	u.base = make(map[uintptr]point)
	for id, h := range u.controls {
		r := windowBounds(h)
		user.NewProc("MapWindowPoints").Call(0, u.h, uintptr(unsafe.Pointer(&r)), 2)
		u.settingsBounds[id] = r
		u.base[id] = point{r.Left, r.Top}
	}
}

func (u *studioUI) positionControls() {
	for id, p := range u.base {
		switch {
		case id <= adScoring || id == adFullscreen:
		case id >= adCorrect && id <= adManualSave:
			u.editorLayout().place(u.controls[id], u.settingsBounds[id], u.offset)
			continue
		case id >= adReset && id <= adClear || id >= adGetStandard && id != adDynamic:
			u.settingsLayout().place(u.controls[id], u.settingsBounds[id], u.offset)
			continue
		case id == adInspect || id >= adSimilar && id <= adApply || id == adNeutral || id == adDislike:
			p.X += u.dx
		case id >= adPrev && id <= adSavePlay:
			p.Y += u.dy
			if id == adNext {
				p.X += u.dx
			} else if id != adPrev {
				p.X += u.dx / 2
			}
		case id == adRefresh || id == adDynamic:
			p.X += u.dx
		case id >= adDaily && id <= adFind:
			p.X += u.dx / 2
		default:
			p.X += u.dx / 2
			p.Y += u.dy / 2
		}
		user.NewProc("SetWindowPos").Call(u.controls[id], 0, uintptr(p.X-u.offset.X), uintptr(p.Y-u.offset.Y), 0, 0, 4|swpNoActivate|swpNoSize)
	}
}

func (u *studioUI) resizeStudio() {
	if u.resizing || u.base == nil {
		return
	}
	u.resizing = true
	defer func() { u.resizing = false }()
	u.press = overviewPress{}
	u.offset, u.limit = point{}, point{}
	u.fit()
	var b rect
	user.NewProc("GetClientRect").Call(u.h, uintptr(unsafe.Pointer(&b)))
	u.dx, u.dy = max(panelW-studioW, b.Right-studioW), max(0, b.Bottom-studioH)
	u.positionControls()
	u.layoutPanels()
	u.syncSelection()
	u.redraw()
}

func studioOrigin(dc uintptr, x, y int32) {
	gdi.NewProc("SetViewportOrgEx").Call(dc, uintptr(x), uintptr(y), 0)
}
