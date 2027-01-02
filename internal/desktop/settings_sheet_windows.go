package desktop

import "unsafe"

// Settings share one grid. Edits, comboboxes and the focus order remain native.
const sheetW, sheetH = 800, 616

type sheetGroup struct {
	top, step int32
	n         int
}
type sheetItem struct {
	h     uintptr
	b     rect
	combo bool
}
type settingsSheet struct {
	w, h    int32
	title   string
	primary uintptr
	groups  []sheetGroup
	items   []sheetItem
}

var settingsSheets = map[uintptr]*settingsSheet{}

func attachSheet(h uintptr, title string, primary uintptr, groups ...sheetGroup) {
	p := &settingsSheet{w: sheetW, h: sheetH, title: title, primary: primary, groups: groups}
	for item, _, _ := user.NewProc("GetWindow").Call(h, 5); item != 0; item, _, _ = user.NewProc("GetWindow").Call(item, 2) {
		b := windowBounds(item)
		user.NewProc("MapWindowPoints").Call(0, h, uintptr(unsafe.Pointer(&b)), 2)
		var class [64]uint16
		user.NewProc("GetClassNameW").Call(item, uintptr(unsafe.Pointer(&class)), 64)
		p.items = append(p.items, sheetItem{item, b, class[0] == 'C' && class[1] == 'o'})
	}
	settingsSheets[h] = p
}
func (p *settingsSheet) x(v int32) int32 {
	return expandAxis(v, 32, sheetW-32, p.w-sheetW) + min(0, p.w-sheetW)*v/sheetW
}
func (p *settingsSheet) y(v int32) int32 {
	return expandAxis(v, 60, sheetH-60, p.h-sheetH) + min(0, p.h-sheetH)*v/sheetH
}
func (p *settingsSheet) resize() {
	for _, i := range p.items {
		b := i.b
		h := b.Bottom - b.Top
		y := p.y((b.Top+b.Bottom)/2) - h/2
		if i.combo {
			h = 290
		}
		settingMove(i.h, p.x(b.Left), y, p.x(b.Right)-p.x(b.Left), h)
	}
}
func sheetMessage(h uintptr, msg uint32, w, l uintptr) (bool, uintptr) {
	p := settingsSheets[h]
	if p == nil {
		return false, 0
	}
	switch msg {
	case 0x24:
		settingMinimum(l, sheetW, sheetH, settingsFrame)
	case wmSize:
		if w != 1 {
			p.w, p.h = int32(l&65535), int32(l>>16)
			p.resize()
			settingInvalidate(h)
		}
	case 0x14:
		return true, 1
	case wmPaint:
		settingPaint(h, func(dc uintptr) {
			label(dc, rect{p.x(33), p.y(11), p.x(470), p.y(60)}, tr(p.title), desk.title, settingsText, 0)
			for _, g := range p.groups {
				left, right := p.x(32), p.x(768)
				box(dc, rect{left, p.y(g.top), right, p.y(g.top + g.step*int32(g.n))}, white, settingsLine, 14)
				for i := 1; i < g.n; i++ {
					settingRule(dc, left+19, p.y(g.top+g.step*int32(i)), right-19)
				}
			}
		})
	case 0x2b:
		if h == dashboardRotation.h && w >= 16101 && w <= 16104 {
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d != nil {
				settingAction(d, false, true)
			}
			return true, 1
		}
		return true, settingButton(l, p.primary)
	case wmDestroy:
		delete(settingsSheets, h)
		return false, 0
	default:
		return false, 0
	}
	return true, 0
}
func sheetLabel(h uintptr, s string, x, y, width int32) uintptr {
	return formControl(h, "STATIC", tr(s), 0x4080, x, y, width, 28, 0)
}
func sheetAction(h, id uintptr, s string, x, y, w int32) uintptr {
	return formControl(h, "BUTTON", tr(s), 0x1000b, x, y, w, 36, id)
}
