package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"time"
)

const (
	gTimeline = 810 + iota
	gTransferCopy
	gTransferMove
	gTileSize
)

type galleryDrag struct {
	armed, active bool
	start, end    point
	keep          map[string]bool
}

func (d galleryDrag) selectionBox(offset int32) rect {
	return rect{min(d.start.X, d.end.X), min(d.start.Y, d.end.Y) - offset, max(d.start.X, d.end.X) + 1, max(d.start.Y, d.end.Y) + 1 - offset}
}

func (v *galleryView) armDrag(p point, add bool) {
	if p.X < 8 || p.X >= v.width-v.sideWidth()-16 || p.Y < v.gridTop() || p.Y >= v.gridTop()+v.grid.height {
		return
	}
	p.Y += v.grid.offset
	v.drag = galleryDrag{armed: true, start: p, end: p}
	if add {
		v.drag.keep = v.sel.paths
	}
}
func (v *galleryView) dragTo(p point) bool {
	d := &v.drag
	if !d.armed {
		return false
	}
	if !d.active {
		if absMini(p.X-d.start.X)+absMini(p.Y+v.grid.offset-d.start.Y) < 6 {
			return false
		}
		d.active = true
		lastTileClick = time.Time{}
		user.NewProc("SetCapture").Call(gallery.window)
	}
	if p.Y < v.gridTop() {
		v.scrollTo(v.grid.offset - 30)
	}
	if p.Y >= v.gridTop()+v.grid.height {
		v.scrollTo(v.grid.offset + 30)
	}
	p.Y += v.grid.offset
	d.end = p
	v.redraw()
	return true
}
func (v *galleryView) endDrag() {
	d := v.drag
	v.drag = galleryDrag{}
	if !d.active {
		return
	}
	user.NewProc("ReleaseCapture").Call()
	hit := d.selectionBox(v.grid.offset)
	paths := map[string]bool{}
	for k := range d.keep {
		paths[k] = true
	}
	first := -1
	for i := range v.grid.boxes {
		b := v.bounds(i)
		if b.Left >= hit.Right || b.Right <= hit.Left || b.Top >= hit.Bottom || b.Bottom <= hit.Top {
			continue
		}
		if first < 0 {
			first = i
		}
		paths[gallery.tiles[i].item.Path] = true
	}
	if first >= 0 {
		gallery.pick = first
		v.sel = gallerySelection{anchor: first, paths: paths}
		galleryDetails(true)
	}
	v.redraw()
}
func (v *galleryView) dragOutline(dc uintptr) {
	if !v.drag.active {
		return
	}
	b := v.drag.selectionBox(v.grid.offset)
	c := galleryAccent()
	for _, line := range []rect{
		{b.Left, b.Top, b.Right, b.Top + 2}, {b.Left, b.Bottom - 2, b.Right, b.Bottom},
		{b.Left, b.Top, b.Left + 2, b.Bottom}, {b.Right - 2, b.Top, b.Right, b.Bottom},
	} {
		box(dc, line, c, c, 0)
	}
}

func galleryAccent() uintptr {
	if appearance.NoTint || privateMode() || vaultLocked() {
		return teal
	}
	if t, ok := selectedTile(); ok {
		if d := t.item.Dominant; len(d) == 7 && d[0] == '#' {
			if c, err := strconv.ParseUint(d[1:], 16, 24); err == nil {
				if darkUI {
					return flowMix(0xf0f5fa, flowTone(uintptr(c)), 185)
				}
				return flowMix(0x082432, flowTone(uintptr(c)), 143)
			}
		}
	}
	return teal
}

func galleryBatch() []CatalogItem {
	t, ok := selectedTile()
	if !ok {
		return nil
	}
	v := gallery.view
	if len(v.sel.paths) < 2 || !v.sel.paths[t.item.Path] {
		return []CatalogItem{t.item}
	}
	var items []CatalogItem
	seen := map[string]bool{}
	for _, tile := range gallery.tiles {
		path := tile.item.Path
		if v.sel.paths[path] && !seen[path] && !vaultHidden(path) {
			items = append(items, tile.item)
			seen[path] = true
		}
	}
	return items
}

func galleryMonth(ts int64) int {
	if ts <= 0 {
		return 0
	}
	t := time.Unix(ts, 0)
	return t.Year()*100 + int(t.Month())
}
func galleryTimeline(items []tile) ([]int, map[int]int) {
	counts := map[int]int{}
	var months []int
	for i := range items {
		m := galleryMonth(items[i].item.Added)
		if counts[m] == 0 {
			months = append(months, m)
		}
		counts[m]++
	}
	slices.Sort(months)
	slices.Reverse(months)
	return months, counts
}

func (v *galleryView) timeline() {
	if len(gallery.tiles) == 0 {
		return
	}
	months, counts := galleryTimeline(gallery.tiles)
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, m := range months {
		name := fmt.Sprintf("%04d / %02d", m/100, m%100)
		if m == 0 {
			name = tr("未记录")
		}
		menuItem(menu, uintptr(i+1), fmt.Sprintf("%s    ·    %d", name, counts[m]), 0)
	}
	b := windowBounds(galleryChild(gTimeline))
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(b.Left), uintptr(b.Bottom), 0, gallery.window, 0)
	if id == 0 || id > uintptr(len(months)) || gallery.view != v || privateMode() || vaultLocked() {
		return
	}
	v.jumpMonth(months[id-1])
}

func (v *galleryView) jumpMonth(month int) {
	if selected(gallery.sort) != 9 {
		setSelection(gallery.sort, 9)
		galleryReload(true)
	}
	for i := range gallery.tiles {
		if galleryMonth(gallery.tiles[i].item.Added) != month {
			continue
		}
		gallery.pick = i
		v.sel = gallerySelection{anchor: i}
		v.scrollTo(v.grid.boxes[i].Top)
		galleryDetails(true)
		user.NewProc("SetFocus").Call(gallery.window)
		break
	}
}

func galleryTransfer(move bool) error {
	h := gallery.window
	count, err := transferPhotos(h, galleryBatch(), move)
	if count > 0 && h == gallery.window {
		gallery.view.sel = gallerySelection{}
		setText(gallery.progress, fmt.Sprintf(tr("已处理 %d 张图片"), count))
	}
	return err
}

func init() {
	for zh, en := range map[string]string{
		"时间轴": "Timeline", "小图": "Small", "中图": "Medium", "大图": "Large",
		"拖动框选 · Ctrl 多选 · 右键批量操作": "Drag to select · Ctrl · Right-click",
		"按添加月份跳转":                 "Jump by month added",
	} {
		english[zh] = en
	}
}
