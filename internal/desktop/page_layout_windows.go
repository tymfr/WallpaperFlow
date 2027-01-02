package desktop

import (
	"strings"
	"syscall"
	"unsafe"
)

// Coordinates are relative to the original client area, never the previous
// resize. A flexible body takes spare height between the toolbar and footer.
type pageGrid struct {
	route      uintptr
	base, size point
}

func expandAxis(v, first, last, extra int32) int32 {
	if extra <= 0 || last <= first {
		return v
	}
	return v + min(max(v-first, 0), last-first)*extra/(last-first)
}
func (g pageGrid) x(x int32) int32 {
	dx := g.size.X - g.base.X
	if dx < 0 {
		return x * g.size.X / g.base.X
	}
	if g.route == idFileSync && g.base.X == syncWidth {
		// Keep the task rail compact and spend the remaining width on both paths.
		rail := min(int32(92), dx/5)
		return expandAxis(x, 16, 190, rail) + expandAxis(x, 232, syncWidth-26, dx-rail) - x
	}
	return expandAxis(x, 20, g.base.X-20, dx)
}
func (g pageGrid) y(y int32) int32 {
	if g.size.Y < g.base.Y {
		return y * g.size.Y / g.base.Y
	}
	top, end := int32(48), g.base.Y-64
	switch g.route {
	case idQuickSearch:
		top, end = 98, 402
	case idSeries105, idAsset105:
		top, end = 137, 296
	case idAssets:
		top, end = 112, 320
	case idMatch111:
		top, end = 132, 382
	case idAssets95:
		top, end = 115, 403
	case idArchiveDesk:
		top, end = 147, 433
	case idDedup:
		top, end = 94, 455
	case idOrganizer:
		top, end = 142, 345
	case idPickReview6:
		top, end = 86, 410
	case idMyTaste:
		top, end = 98, 489
	case idOffline:
		top, end = 142, 405
	case idJobs:
		top, end = 104, 490
	case idAlbums:
		top, end = 60, 365
	case idFileSync:
		if g.base.X == syncWidth {
			dy := g.size.Y - g.base.Y
			header := min(int32(80), dy/4)
			return expandAxis(y, 55, 305, header) + expandAxis(y, 384, 573, dy-header) - y
		}
	}
	return expandAxis(y, top, end, g.size.Y-g.base.Y)
}
func (g pageGrid) area(r rect) rect {
	return rect{g.x(r.Left), g.y(r.Top), g.x(r.Right), g.y(r.Bottom)}
}
func (g pageGrid) control(c pageControl) rect {
	r := g.area(c.b)
	// Text lines, single-line editors and action buttons stay at native heights.
	// Lists, multiline editors and previews use the entire allocated area.
	if !c.fill {
		height := c.b.Bottom - c.b.Top
		r.Top = (r.Top + r.Bottom - height) / 2
		r.Bottom = r.Top + height
	}
	return r
}

type pageControl struct {
	h           uintptr
	b           rect
	combo, fill bool
}
type pageFlow struct {
	grid     pageGrid
	controls []pageControl
}

func editorGrid(h uintptr) pageGrid {
	if p := photoUI.pages[h]; p != nil && !p.grow {
		return p.flow.grid
	}
	if h != 0 && h == pane.child {
		return pane.flow.grid
	}
	return pageGrid{}
}
func (f *pageFlow) resize(h, route uintptr, base, size point) {
	grid := pageGrid{route, base, size}
	if grid == f.grid {
		return
	}
	if f.controls == nil {
		f.controls = []pageControl{}
		for child, _, _ := user.NewProc("GetWindow").Call(h, 5); child != 0; child, _, _ = user.NewProc("GetWindow").Call(child, 2) {
			b := windowBounds(child)
			user.NewProc("MapWindowPoints").Call(0, h, uintptr(unsafe.Pointer(&b)), 2)
			var buf [64]uint16
			user.NewProc("GetClassNameW").Call(child, uintptr(unsafe.Pointer(&buf[0])), 64)
			class := strings.ToLower(syscall.UTF16ToString(buf[:]))
			style, _, _ := user.NewProc("GetWindowLongW").Call(child, ^uintptr(15))
			fill := class == "listbox" || class == "edit" && style&4 != 0 || class == "static" && b.Bottom-b.Top > 40
			f.controls = append(f.controls, pageControl{child, b, class == "combobox", fill})
		}
	}
	f.grid = grid
	for _, c := range f.controls {
		r := grid.control(c)
		height := r.Bottom - r.Top
		if c.combo {
			height = 300
		}
		// Defer painting until all siblings have moved. Do not copy stale pixels.
		user.NewProc("SetWindowPos").Call(c.h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(height), 4|8|swpNoActivate|0x100)
	}
	if syncUI != nil && h == syncUI.h {
		syncUI.layoutRows(grid)
	}
	user.NewProc("RedrawWindow").Call(h, 0, 0, 0x85)
}
