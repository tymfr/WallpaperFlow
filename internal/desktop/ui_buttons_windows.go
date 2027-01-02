package desktop

import (
	"strings"
	"syscall"
	"unsafe"
)

const (
	uiPush uintptr = 1 + iota
	uiCheck
	uiDropdown
)

// Keep Win32 responsible for accessibility, commands, keyboard handling and
// the popup list. Only the closed face of a non-editable combo is replaced.
func nativeButtonKind(class string, style uintptr) uintptr {
	switch class {
	case "BUTTON":
		switch style & 15 {
		case 0, 1:
			return uiPush
		case 3:
			return uiCheck
		}
	case "COMBOBOX":
		if style&3 == 3 && style&0x30 == 0 {
			return uiDropdown
		}
	}
	return 0
}

// Leave the original system renderer in charge under a Windows contrast theme.
func systemContrastButtons() bool {
	var hc struct {
		size, flags uint32
		scheme      uintptr
	}
	hc.size = uint32(unsafe.Sizeof(hc))
	ok, _, _ := user.NewProc("SystemParametersInfoW").Call(0x42, uintptr(hc.size), uintptr(unsafe.Pointer(&hc)), 0)
	return ok != 0 && hc.flags&1 != 0
}

var nativeButtonProc = syscall.NewCallback(paintNativeButton)

func paintNativeButton(h, msg, w, l, id, kind uintptr) uintptr {
	if appType.brush != 0 {
		switch msg {
		case wmPaint, 0x318: // WM_PRINTCLIENT
			var b rect
			user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&b)))
			draw := func(dc uintptr) { drawNativeButton(dc, h, b, kind) }
			if msg == wmPaint {
				var ps paintStruct
				dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
				bufferedRect(dc, b, draw)
				user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			} else if w != 0 {
				draw(w)
			}
			return 0
		case 0x14: // WM_ERASEBKGND, painted together with the control
			return 1
		}
	}
	result, _, _ := settingsComctl.NewProc("DefSubclassProc").Call(h, msg, w, l)
	// Some native controls draw a state transition directly to their DC.
	// Refresh after the native state has changed, not before.
	switch msg {
	case 7, 8, 10, 12, 0x30, 0xf1, 0xf3, 0x14e, 0x14b, 0x14d, 0x14f, 0x100, 0x101, 0x201, 0x202, 0x215, 0x2a3, 0x128:
		if live, _, _ := user.NewProc("IsWindow").Call(h); live != 0 {
			settingInvalidate(h)
		}
	}
	return result
}

func drawNativeButton(dc, h uintptr, b rect, kind uintptr) {
	parent, _, _ := user.NewProc("GetParent").Call(h)
	brush := send(parent, 0x138, dc, h)
	if syncUI != nil && syncUI.h == parent && kind == uiDropdown {
		box(dc, b, bg, bg, 0)
	} else if brush != 0 {
		user.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&b)), brush)
	} else {
		box(dc, b, white, white, 0)
	}
	enabled, _, _ := user.NewProc("IsWindowEnabled").Call(h)
	focus, _, _ := user.NewProc("GetFocus").Call()
	focused := focus == h && enabled != 0
	color, line, surface := uintptr(ink), uintptr(settingsLine), uintptr(white)
	if enabled == 0 {
		color, surface = muted, settingsSide
	} else if focused {
		line = teal
	}
	text := editText(h)
	mid := b.Bottom / 2
	switch kind {
	case uiDropdown:
		open := send(h, 0x157, 0, 0) != 0
		if open {
			line = teal
		}
		box(dc, b, surface, line, 6)
		right := b.Right - 23
		field := rect{6, 0, right, b.Bottom}
		// The selection can be a file name. Do not translate its contents.
		if field.Right > field.Left && text != "" {
			if !appType.draw(dc, field, text, appType.caption, uiTextInk(color), 0) {
				label(dc, field, text, smallFont, color, 0x8000)
			}
		}
		drawMark(dc, b.Right-13, mid, color, true, open)
	case uiCheck:
		state := send(h, 0xf2, 0, 0)
		checked := state&3 == 1
		if enabled != 0 && !focused {
			line = muted
		}
		if checked {
			surface, line = teal, teal
			if enabled == 0 {
				surface, line = muted, muted
			}
		} else if enabled != 0 && state&4 != 0 {
			surface = pale
		}
		box(dc, rect{3, mid - 8, 19, mid + 8}, surface, line, 4)
		if checked {
			drawMark(dc, 11, mid, accentText(), false, false)
		}
		label(dc, rect{25, 0, b.Right, b.Bottom}, text, smallFont, color, 0x8000)
	case uiPush:
		if enabled != 0 && send(h, 0xf2, 0, 0)&4 != 0 {
			surface, line = pale, teal
		}
		box(dc, b, surface, line, 8)
		label(dc, b, text, smallFont, color, 0x8001)
	}
	if focused && send(h, 0x129, 0, 0)&1 == 0 && kind != uiDropdown {
		flowFocusRing(dc, b)
	}
}

// Preserve the accessible text on the original control. Use geometry for
// the check indicator so its weight is independent of the caption font.
func toggleCaption(dc uintptr, b rect, text string, checked bool, face, fg uintptr) {
	x, y := b.Left+min(int32(19), max(13, (b.Right-b.Left)/7)), (b.Top+b.Bottom)/2
	surface, edge := uintptr(white), uintptr(muted)
	if checked {
		surface, edge = teal, teal
	}
	box(dc, rect{x - 7, y - 7, x + 7, y + 7}, surface, edge, 4)
	if checked {
		drawMark(dc, x, y, accentText(), false, false)
	}
	label(dc, rect{x + 8, b.Top, b.Right - 5, b.Bottom}, text, face, fg, 0x8001)
}
func markedCaption(dc uintptr, b rect, s string, face, fg uintptr) bool {
	checked := strings.HasPrefix(s, "✓ ")
	if !checked && !strings.HasPrefix(s, "□ ") {
		return false
	}
	_, name, _ := strings.Cut(s, " ")
	toggleCaption(dc, b, strings.TrimSpace(name), checked, face, fg)
	return true
}

// Filled vectors avoid jagged bitmap arrows, even at 16 px checkbox size.
func drawMark(dc uintptr, x, y int32, color uintptr, arrow, up bool) {
	v := [6][2]float32{{-5, -.2}, {-3.7, -1.5}, {-1, 1.2}, {3.9, -3.7}, {5.2, -2.4}, {-1, 3.8}}
	if arrow {
		v = [6][2]float32{{-4.6, -1.4}, {-3.5, -2.5}, {0, 1}, {3.5, -2.5}, {4.6, -1.4}, {0, 3.2}}
	}
	for i := range v {
		if up {
			v[i][1] = -v[i][1]
		}
		v[i][0] += float32(x)
		v[i][1] += float32(y)
	}
	if !drawSmooth(dc, func(g uintptr) bool {
		return fillUIPath(g, v[:], []byte{0, 1, 1, 1, 1, 0x81}, themeColor(color))
	}) {
		glyph := "✓"
		if arrow {
			glyph = "▾"
			if up {
				glyph = "▴"
			}
		}
		label(dc, rect{x - 9, y - 10, x + 9, y + 10}, glyph, smallFont, color, 1)
	}
}
