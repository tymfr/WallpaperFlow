package desktop

import (
	"syscall"
	"unsafe"
)

// Show complete path endpoints when an edit is idle. While focused, Windows
// handles caret positioning, IME, horizontal scrolling and text selection.
var syncEditProc = syscall.NewCallback(func(h, msg, w, l, id, data uintptr) uintptr {
	if u := syncUI; u != nil && u.controls[int(id)] == h && (msg == wmPaint || msg == 0x318) {
		if focus, _, _ := user.NewProc("GetFocus").Call(); focus != h {
			paint := func(dc uintptr) {
				var r rect
				user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
				box(dc, r, white, white, 0)
				align := uintptr(0x8000)
				if id == 24 || id == 25 || id == detailPathA || id == detailPathB {
					align = 0x4000
				}
				// Values are user data, even if a folder matches a translated label.
				value := editText(h)
				if value != "" && !appType.draw(dc, r, value, appType.body, uiTextInk(ink), align) {
					label(dc, r, value, smallFont, ink, align)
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
	if msg == 7 || msg == 8 || msg == 0xc {
		settingInvalidate(h)
	}
	return ret
})
