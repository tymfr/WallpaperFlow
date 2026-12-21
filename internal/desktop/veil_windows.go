package desktop

import "unsafe"

// When a dialog is in front, soften the dashboard we render ourselves.
// Never capture the desktop, other windows or the user's screen.
const veilW, veilH = panelW / 3, panelH / 3

var veil struct {
	pixels    []byte
	composing bool
}

func clearVeil() {
	clear(veil.pixels)
	veil.pixels = nil
}
func popupInFront() bool {
	if privateMode() || appearance.NoBackdrop || mini.active || mainWindow == 0 {
		return false
	}
	h, _, _ := user.NewProc("GetActiveWindow").Call()
	if h == 0 || h == mainWindow {
		return false
	}
	if v, _, _ := user.NewProc("IsWindowVisible").Call(h); v == 0 {
		return false
	}
	if v, _, _ := user.NewProc("IsIconic").Call(h); v != 0 {
		return false
	}
	// Exclude the edge handle, player hover previews and tooltips.
	style, _, _ := user.NewProc("GetWindowLongW").Call(h, ^uintptr(15))
	if style&0xc00000 == 0 {
		return false
	}
	a, b := windowBounds(mainWindow), windowBounds(h)
	return a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}
func redrawBehindPopup() {
	if mainWindow != 0 && !mini.active {
		user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x81)
	}
}
func veilButton(d drawItem) bool {
	if veil.composing || len(veil.pixels) == 0 || privateMode() || mini.active || appearance.NoBackdrop {
		return false
	}
	r := flowControlRect(d.Window)
	glassStretch(d.DC, r.Left, r.Top, veil.pixels, veilW, veilH)
	return true
}
func composeVeil(mem uintptr) {
	if !popupInFront() {
		clearVeil()
		return
	}
	veil.composing = true
	defer func() { veil.composing = false }()
	// Native child windows are normally clipped out of the panel DC. Paint
	// their client areas into the offscreen frame before downsampling it.
	h, _, _ := user.NewProc("GetWindow").Call(mainWindow, 5)
	for h != 0 {
		if visible, _, _ := user.NewProc("IsWindowVisible").Call(h); visible != 0 {
			r := flowControlRect(h)
			w, hgt := r.Right-r.Left, r.Bottom-r.Top
			saved, _, _ := gdi.NewProc("SaveDC").Call(mem)
			gdi.NewProc("SetViewportOrgEx").Call(mem, uintptr(r.Left), uintptr(r.Top), 0)
			gdi.NewProc("IntersectClipRect").Call(mem, 0, 0, uintptr(w), uintptr(hgt))
			send(h, 0x318, mem, 4) // WM_PRINTCLIENT, PRF_CLIENT
			gdi.NewProc("RestoreDC").Call(mem, saved)
		}
		h, _, _ = user.NewProc("GetWindow").Call(h, 2)
	}
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(mem)
	if dc == 0 {
		clearVeil()
		return
	}
	defer gdi.NewProc("DeleteDC").Call(dc)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(mem, veilW, veilH)
	if bmp == 0 {
		clearVeil()
		return
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, bmp)
	gdi.NewProc("SetStretchBltMode").Call(dc, 4)
	gdi.NewProc("SetBrushOrgEx").Call(dc, 0, 0, 0)
	ok, _, _ := gdi.NewProc("StretchBlt").Call(dc, 0, 0, veilW, veilH, mem, 0, 0, uintptr(board.Right), uintptr(board.Bottom), 0x00cc0020)
	gdi.NewProc("SelectObject").Call(dc, old)
	if ok == 0 {
		clearVeil()
		return
	}
	if veil.pixels == nil {
		veil.pixels = make([]byte, veilW*veilH*4)
	}
	p := veil.pixels
	info := [10]int32{40, veilW, -veilH, 1 | 32<<16}
	rows, _, _ := gdi.NewProc("GetDIBits").Call(dc, bmp, 0, veilH, uintptr(unsafe.Pointer(&p[0])), uintptr(unsafe.Pointer(&info)), 0)
	if rows != veilH || privateMode() {
		clearVeil()
		return
	}
	softenVeil(p)
	glassStretch(mem, 0, 0, p, veilW, veilH)
}

func softenVeil(p []byte) {
	// Two separable [1, 2, 1] passes soften small text and edges while
	// leaving the surrounding photo recognizable behind the dialog.
	tmp := make([]byte, len(p))
	for range 2 {
		for y := range veilH {
			for x := range veilW {
				i := 4 * (y*veilW + x)
				left, right := max(i-4, y*veilW*4), min(i+4, ((y+1)*veilW-1)*4)
				for k := range 3 {
					tmp[i+k] = byte((int(p[left+k]) + 2*int(p[i+k]) + int(p[right+k]) + 2) / 4)
				}
			}
		}
		for y := range veilH {
			top, bottom := max(0, y-1)*veilW*4, min(veilH-1, y+1)*veilW*4
			for x := range veilW * 4 {
				i := y*veilW*4 + x
				p[i] = byte((int(tmp[top+x]) + 2*int(tmp[i]) + int(tmp[bottom+x]) + 2) / 4)
			}
		}
	}
	for i := 0; i < len(p); i += 4 {
		for k := range 3 {
			p[i+k] = byte((int(p[i+k])*3 + [3]int{27, 14, 8}[k]) / 4)
		}
		p[i+3] = 255
	}
}
