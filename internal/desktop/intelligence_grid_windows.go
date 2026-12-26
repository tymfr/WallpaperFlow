package desktop

import (
	"fmt"
	"unsafe"
)

const iqStyle = 0x02cf0000

func (u *intelligenceUI) layoutGrid() {
	for id, r := range u.base {
		x, y, w := r.Left, r.Top, r.Right-r.Left
		switch {
		case id == 2 || id == iqEvidence || id == iqParse || id == iqCheck:
			x += u.dx
		case id == iqPhrase || id == iqRule:
			w += u.dx
		case y >= 400 && !(id >= iqPause && id < iqTick):
			x += u.dx / 2
			y += u.dy
		case y >= 70:
			x += u.dx / 2
		}
		flags := uintptr(4 | swpNoActivate)
		if id != iqPhrase && id != iqRule {
			flags |= swpNoSize
		}
		user.NewProc("SetWindowPos").Call(u.controls[id], 0, uintptr(x), uintptr(y), uintptr(w), uintptr(r.Bottom-r.Top), flags)
	}
}

func (u *intelligenceUI) rememberGrid() {
	u.base = map[uintptr]rect{}
	for id, h := range u.controls {
		r := windowBounds(h)
		user.NewProc("MapWindowPoints").Call(0, u.h, uintptr(unsafe.Pointer(&r)), 2)
		u.base[id] = r
	}
}

func (u *intelligenceUI) gridPage() (int, []rect) {
	n := len(u.items)
	if n == 0 || u.tab == 1 {
		return 0, nil
	}
	if u.search.result.pairs {
		return u.pos, []rect{{33, 212, 443, 373}, {459, 212, 869, 373}}
	}
	cols := min(n, 6, int((383+u.dx)/180))
	rows := min((n+cols-1)/cols, 5, int((205+u.dy)/100))
	if n <= cols+1 && rows == 1 {
		cols = n
	}
	page := cols * rows
	first := u.pos / page * page
	cells := make([]rect, min(page, n-first))
	for i := range cells {
		x, y := int32(i%cols), int32(i/cols)
		cells[i] = rect{33 + x*(383+u.dx)/int32(cols), 212 + y*(205+u.dy)/int32(rows), 25 + (x+1)*(383+u.dx)/int32(cols), 204 + (y+1)*(205+u.dy)/int32(rows)}
	}
	return first, cells
}

func (u *intelligenceUI) pickGrid(p point) {
	if privateMode() || !vaultGalleryAllowed() || u.search.result.pairs {
		return
	}
	first, cells := u.gridPage()
	for i, b := range cells {
		if b.contains(p) {
			it := u.items[first+i]
			if vaultHidden(it.Path) || viewerPending(it.Path) {
				return
			}
			u.pos = first + i
			u.detail()
			u.redraw()
			return
		}
	}
}

func (u *intelligenceUI) paintGrid(dc uintptr) {
	first, cells := u.gridPage()
	for i, b := range cells {
		idx := first + i
		it := u.items[idx]
		if vaultHidden(it.Path) || viewerPending(it.Path) {
			continue
		}
		edge := uintptr(studioLine)
		if idx == u.pos {
			edge = teal
		}
		box(dc, b, edge, edge, 10)
		r := rect{b.Left + 3, b.Top + 3, b.Right - 3, b.Bottom - 3}
		box(dc, r, white, white, 8)
		if img := u.thumbs.get(it.Thumb); img != nil {
			flowRound(dc, r, 8, func() { drawGalleryImage(dc, img, r) })
		}
		badge := rect{b.Left + 7, b.Top + 7, b.Left + 53, b.Top + 30}
		fill := uintptr(0x142735)
		if idx == u.pos {
			fill = 0x126d66
		}
		box(dc, badge, fill, fill, 6)
		label(dc, badge, fmt.Sprintf("#%d", idx+1), smallFont, white, 1)
	}
}
