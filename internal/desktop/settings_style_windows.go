package desktop

import (
	"syscall"
	"unsafe"
)

// Shared geometry and painting for local settings. Colours fall back to the
// active preset in dark mode and for user-selected themes.
const (
	settingsFrame  = 0x02cf0000
	settingsBlue   = 0x2069d6
	settingsLine   = 0xe5e5e7
	settingsSide   = 0xf7f7f8
	settingsActive = 0xe9e9eb
	settingsText   = 0x202124
	settingsHint   = 0x696d74
)

func settingMove(h uintptr, x, y, w, height int32) {
	if h != 0 {
		user.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(height), 4|swpNoActivate)
	}
}
func settingID(h, id uintptr) uintptr { v, _, _ := user.NewProc("GetDlgItem").Call(h, id); return v }
func settingInvalidate(h uintptr) {
	if h != 0 {
		user.NewProc("InvalidateRect").Call(h, 0, 0)
	}
}
func settingMinimum(l uintptr, w, h int32, style uintptr) {
	if l == 0 {
		return
	}
	r := rect{Right: w, Bottom: h}
	user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), style, 0)
	(*(**[5]point)(unsafe.Pointer(&l)))[3] = point{r.Right - r.Left, r.Bottom - r.Top}
}
func settingPaint(h uintptr, draw func(uintptr)) {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	bufferedRect(dc, ps.Paint, func(dc uintptr) { box(dc, ps.Paint, white, white, 0); draw(dc) })
}
func settingSwitch(dc uintptr, x, cy int32, on bool) {
	fill := uintptr(0xb6bbc3)
	if on {
		fill = settingsBlue
	}
	box(dc, rect{x, cy - 11, x + 39, cy + 12}, fill, fill, 12)
	x += 3
	if on {
		x += 16
	}
	box(dc, rect{x, cy - 8, x + 17, cy + 9}, 0xfefefe, 0xfefefe, 9)
}
func settingRule(dc uintptr, x, y, right int32) {
	box(dc, rect{x, y, right, y + 1}, settingsLine, settingsLine, 0)
}
func settingGroup(dc uintptr, x, y, w, step int32, n int) {
	box(dc, rect{x, y, x + w, y + step*int32(n)}, white, settingsLine, 14)
	for i := 1; i < n; i++ {
		settingRule(dc, x+20, y+step*int32(i), x+w-20)
	}
}
func settingAction(d *drawItem, primary, link bool) {
	dc, b := d.DC, d.Bounds
	fill, edge, col := uintptr(white), uintptr(settingsLine), uintptr(settingsText)
	if link {
		edge = white
	}
	if primary {
		fill, edge, col = settingsBlue, settingsBlue, 0xfefefe
	}
	if d.State&4 != 0 {
		fill, edge, col = white, settingsLine, settingsHint
	}
	if d.State&1 != 0 {
		fill, col = settingsActive, settingsText
	}
	box(dc, b, white, white, 0)
	box(dc, flowInset(b, 1), fill, edge, 9)
	label(dc, b, editText(d.Window), smallFont, col, 1|0x8000)
	if d.State&0x210 == 0x10 {
		flowFocusRing(dc, b)
	}
}

// Keep the native checkbox state, keyboard navigation and accessible name.
var settingsComctl = syscall.NewLazyDLL("comctl32.dll")
var settingCheckProc = syscall.NewCallback(paintSettingCheck)

func settingCheck(parent, id uintptr, title string, x, y, w, height int32) uintptr {
	h := formControl(parent, "BUTTON", title, 0x10003, x, y, w, height, id)
	// This checkbox has its own switch presentation.
	settingsComctl.NewProc("RemoveWindowSubclass").Call(h, nativeButtonProc, 1)
	settingsComctl.NewProc("SetWindowSubclass").Call(h, settingCheckProc, 1, 0)
	return h
}
func paintSettingCheck(h, msg, w, l, id, data uintptr) uintptr {
	if msg == wmPaint || msg == 0x318 {
		var r rect
		user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
		draw := func(dc uintptr) {
			box(dc, r, white, white, 0)
			if r.Right > 60 {
				label(dc, rect{0, 0, r.Right - 49, r.Bottom}, editText(h), smallFont, settingsText, 0x8000)
			}
			settingSwitch(dc, r.Right-42, r.Bottom/2, ticked(h))
			if focus, _, _ := user.NewProc("GetFocus").Call(); focus == h {
				flowFocusRing(dc, r)
			}
		}
		if msg == wmPaint {
			settingPaint(h, draw)
		} else {
			draw(w)
		}
		return 0
	}
	ret, _, _ := settingsComctl.NewProc("DefSubclassProc").Call(h, msg, w, l)
	if msg == 0xf1 || msg == 7 || msg == 8 {
		settingInvalidate(h)
	}
	return ret
}
func settingMenu(owner, btn uintptr, items []navItem) uintptr {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for _, item := range items {
		if item.id == 0 && item.label == "" {
			menuItem(menu, 0, "", 0x800)
			continue
		}
		menuItem(menu, item.id, tr(item.label), 0)
	}
	r := windowBounds(btn)
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(r.Left), uintptr(r.Bottom), 0, owner, 0)
	return id
}
func settingButton(l uintptr, primary uintptr) uintptr {
	d := *(**drawItem)(unsafe.Pointer(&l))
	if d == nil {
		return 0
	}
	settingAction(d, uintptr(d.ID) == primary, false)
	return 1
}
