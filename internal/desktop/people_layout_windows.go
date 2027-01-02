package desktop

import "unsafe"

const peopleStyle = 0x02cf0000 // WS_CLIPCHILDREN | WS_OVERLAPPEDWINDOW

type peopleLayout struct {
	width, height int32
	cols, rows    int
}

func peopleGrid(w, h int32) peopleLayout {
	return peopleLayout{w, h, max(1, min(12, int(w-34)/230)), max(1, min(8, int(h-257)/164))}
}

func (g peopleLayout) size() int { return max(1, g.cols*g.rows) }

func (g peopleLayout) page(pick, count int) (int, int) {
	n := g.size()
	start := pick / n * n
	return start, min(count, start+n)
}

func (g peopleLayout) tile(i int) rect {
	// Distribute rounding across the cells, keeping equal gutters even on portrait monitors.
	x, y := int32(i%g.cols), int32(i/g.cols)
	w, h := g.width-34, g.height-257
	return rect{22 + x*w/int32(g.cols), 133 + y*h/int32(g.rows),
		12 + (x+1)*w/int32(g.cols), 123 + (y+1)*h/int32(g.rows)}
}

func (g peopleLayout) selectorWidth() int32 { return min(440, max(100, g.width-738)) }

func (g peopleLayout) pageLabel() rect {
	return rect{g.selectorWidth() + 474, 82, g.width - 158, 119}
}

func (u *peopleUI) resize() {
	var r rect
	user.NewProc("GetClientRect").Call(u.h, uintptr(unsafe.Pointer(&r)))
	if r.Right <= 0 || r.Bottom <= 0 || u.edit == 0 {
		return
	}
	g := peopleGrid(r.Right, r.Bottom)
	if u.grid == g {
		return
	}
	before := u.grid.size()
	u.grid, u.press = g, overviewPress{}
	w, h := g.width, g.height
	move := func(child uintptr, x, y, width, height int32) {
		// A button can cross another button's old position. Never copy from
		// that surface or paint a child before all siblings have moved.
		const flags = 0x04 | 0x08 | 0x10 | 0x100 // NOZORDER | NOREDRAW | NOACTIVATE | NOCOPYBITS
		user.NewProc("SetWindowPos").Call(child, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), flags)
	}
	btn := func(id uintptr, x, y, width int32) { move(u.buttons[id], x, y, width, 36) }
	btn(pmPrivacy, w-179, 17, 157)
	move(u.search, 190, 19, min(404, w-770), 32)
	btn(pmAll, w-572, 17, 72)
	btn(pmReview, w-492, 17, 133)
	btn(pmReject, w-351, 17, 78)
	btn(pmUndo, w-265, 17, 78)
	btn(pmClear, w-203, 17, 181)
	btn(pmOff, w-305, 17, 93)
	btn(pmNames, w-412, 17, 98)
	btn(pmMatch, w-580, 17, 159)
	btn(pmControls, 195, 17, 112)
	x := g.selectorWidth() + 32
	move(u.choice, 22, 87, g.selectorWidth(), 300)
	btn(pmPrev, x, 82, 46)
	btn(pmNext, x+54, 82, 46)
	btn(pmFull, x+108, 82, 93)
	btn(pmAlbumFull, x+209, 82, 117)
	btn(pmManage95, x+334, 82, 106)
	btn(pmScan, w-154, 82, 132)
	// Keep the edit field and all five actions together, close to the selected row.
	base := max(int32(0), (w-1140)/2)
	right := w - base
	move(u.edit, base+22, h-124, right-base-739, 32)
	btn(pmAssign, right-707, h-126, 121)
	btn(pmMerge, right-578, h-126, 159)
	btn(pmAccept, right-411, h-126, 118)
	btn(pmSeparate, right-285, h-126, 117)
	btn(pmSkip, right-159, h-126, 137)
	btn(pmHighlights, w-425, h-83, 134)
	btn(pmReference, w-284, h-83, 119)
	btn(pmRotate, w-158, h-83, 136)
	if g.size() != before {
		u.loadPage()
	}
	// WS_CLIPCHILDREN keeps normal thumbnail updates away from the toolbar.
	// Include the native controls and their borders only after a layout change.
	user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x481) // RDW_INVALIDATE | RDW_ALLCHILDREN | RDW_FRAME
}

// WINDOWPLACEMENT preserves the normal bounds even when entering from maximized.
type peopleFrame struct {
	length, flags, show uint32
	minPos, maxPos      point
	normal              rect
}

func (u *peopleUI) screen() rect {
	r := windowBounds(u.h)
	return fullScreenAt(point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2})
}

func (u *peopleUI) toggleAlbum() {
	if photoUI.pages[u.h] != nil {
		describeError(photoUI.action(workFocus))
		return
	}
	h := u.h
	if u.restore == nil {
		if people.mode == 0 || privateMode() || vaultLocked() {
			return
		}
		var saved peopleFrame
		saved.length = uint32(unsafe.Sizeof(saved))
		if ok, _, _ := user.NewProc("GetWindowPlacement").Call(h, uintptr(unsafe.Pointer(&saved))); ok == 0 {
			return
		}
		screen := u.screen()
		if saved.show == 3 {
			user.NewProc("ShowWindow").Call(h, 9)
		}
		u.restore = &saved
		style, _, _ := user.NewProc("GetWindowLongW").Call(h, ^uintptr(15))
		u.style = style
		user.NewProc("SetWindowLongW").Call(h, ^uintptr(15), style&^0xcf0000|wsPopup)
		setText(u.buttons[pmAlbumFull], iqText("退出全屏  Esc", "Exit full screen"))
		if ok, _, _ := user.NewProc("SetWindowPos").Call(h, 0, uintptr(screen.Left), uintptr(screen.Top), uintptr(screen.Right-screen.Left), uintptr(screen.Bottom-screen.Top), 0x24); ok == 0 {
			u.toggleAlbum()
		}
		return
	}
	saved := u.restore
	u.restore = nil
	user.NewProc("SetWindowLongW").Call(h, ^uintptr(15), u.style)
	user.NewProc("SetWindowPos").Call(h, 0, 0, 0, 0, 0, 0x37)
	user.NewProc("SetWindowPlacement").Call(h, uintptr(unsafe.Pointer(saved)))
	setText(u.buttons[pmAlbumFull], iqText("相册全屏  F11", "Full album  F11"))
	u.resize()
}

func (u *peopleUI) albumKey(key, l uintptr) bool {
	if key != vkFullscreen && (key != 27 || u.restore == nil) {
		return false
	}
	if send(u.choice, 0x157, 0, 0) != 0 {
		return false
	} // CB_GETDROPPEDSTATE: let Esc dismiss the list.
	if l&(1<<30) == 0 {
		u.toggleAlbum()
	}
	return true
}

func peopleKeyMessage(m message) bool {
	u := peopleView
	if u == nil || m.ID != 0x100 || !belongs(u.h, m.Window) || keyPressed(18) || keyPressed(16) {
		return false
	}
	if !keyPressed(17) && u.albumKey(m.WParam, m.LParam) {
		return true
	}
	if people.mode == 0 || privateMode() || vaultLocked() || send(u.choice, 0x157, 0, 0) != 0 {
		return false
	}
	return u.quickKey(m, keyPressed(17))
}

func (u *peopleUI) minSize(l uintptr) {
	size := rect{Right: 900, Bottom: 530}
	user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&size)), peopleStyle, 0)
	m := *(**[5]point)(unsafe.Pointer(&l))
	m[3] = point{size.Right - size.Left, size.Bottom - size.Top}
}
