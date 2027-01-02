package desktop

import (
	"fmt"
	"path/filepath"
)

const (
	gSide85 = 17800 + iota
	gBatch85
)

func (v *galleryView) sideWidth() int32 {
	if v.folded {
		return 0
	}
	return gallerySide
}

func (v *galleryView) fold(on bool) {
	if gallery.sidebar {
		v.details(false)
	}
	v.folded = on
	if v.inDesk() {
		p := photoUI.pages[gallery.window]
		p.min = point{650, 464}
		if !on {
			p.min = point{850, 644}
		}
		if !photoUI.changing && photoUI.active == gallery.window {
			photoUI.position()
		}
	}
	for _, b := range v.actions {
		deskShow(b, !on)
	}
	label := iqText("收起侧栏", "Hide panel")
	if on {
		label = iqText("展开侧栏", "Show panel")
	}
	setText(galleryChild(gSide85), label)
	v.resize()
	user.NewProc("SetFocus").Call(gallery.window)
	v.redraw()
}
func (v *galleryView) modeLabel() {
	text := tr("切换到瀑布流")
	if v.grid.waterfall {
		text = iqText("切换到列表", "Use list")
	}
	if v.grid.list {
		text = tr("切换到网格")
	}
	setText(galleryChild(gMode), text)
}
func (v *galleryView) batchLabel() {
	if v.inDesk() {
		v.workSelection()
		return
	}
	count := len(v.sel.paths)
	if count == v.batchCount {
		return
	}
	v.batchCount = count
	btn := galleryChild(gBatch85)
	deskShow(btn, count > 1)
	if count > 1 {
		setText(btn, fmt.Sprintf(iqText("批量 · %d ▾", "Batch · %d ▾"), count))
	}
}
func (v *galleryView) batchMenu() error {
	if len(v.sel.paths) < 2 && !v.inDesk() {
		return nil
	}
	choices := []string{iqText("多屏沉浸画展", "Immersive exhibit"), iqText("加入临时篮", "Add to basket"), tr("多图对比"), tr("复制到文件夹…"), tr("移动到文件夹…"), tr("移到拾景回收站…")}
	n := pickMenu(gallery.window, choices)
	if n <= 0 || n > len(choices) || gallery.view != v {
		return nil
	}
	if n == 1 {
		return startGalleryExhibit()
	}
	return galleryAction([]uintptr{gAddBasket, gCompare, gTransferCopy, gTransferMove, gRecycle}[n-2])
}
func (v *galleryView) listRow(dc uintptr, b rect, t tile, name string, fg uintptr) {
	x := b.Left + int32(144+v.grid.zoom*20)
	right := b.Right - 164
	label(dc, rect{x, b.Top + 6, right, b.Top + 33}, name, boldFont, fg, 0x8000)
	p := t.item
	desc := fmt.Sprintf("%d × %d     %.2f MB     %s", p.Width, p.Height, float64(p.Size)/(1<<20), p.Camera)
	label(dc, rect{x, b.Top + 32, right, b.Top + 56}, desc, smallFont, muted, 0x8000)
	label(dc, rect{x, b.Top + 55, right, b.Bottom - 3}, filepath.Dir(p.Path), smallFont, muted, 0x8000)
	if len(t.group) == 0 {
		text := fmt.Sprintf(iqText("展示 %d 次", "Shown %d times"), p.Plays)
		if row, ok := scoreRow(p.Path); ok {
			s := rowScore(&row)
			switch {
			case s.ai >= 0 && s.mine >= 0:
				text = fmt.Sprintf(iqText("AI %d   ·   我 %d", "AI %d   ·   Me %d"), s.ai, s.mine)
			case s.ai >= 0:
				text = fmt.Sprintf("AI %d", s.ai)
			case s.mine >= 0:
				text = fmt.Sprintf(tr("我的 %d"), s.mine)
			}
		}
		label(dc, rect{right, b.Top + 42, b.Right - 15, b.Bottom - 6}, text, smallFont, fg, 2)
	}
}

// Resume only inside this process. Never write file names, queries or
// selections to disk. A fresh selection avoids repeating batch commands.
type galleryPosition struct {
	filter, sort, zoom      int
	query, anchor, pick     string
	scope                   galleryScope
	waterfall, list, folded bool
	delta                   int32
	album                   string
	transient               *album
}

var lastGallery galleryPosition

func (v *galleryView) remember() {
	lastGallery = galleryPosition{}
	if privateMode() || vaultEnabled() || vaultLocked() || gallery.window == 0 || len(gallery.tiles) == 0 {
		return
	}
	i, d := v.grid.anchor()
	if i >= len(gallery.tiles) || gallery.pick < 0 || gallery.pick >= len(gallery.tiles) {
		return
	}
	filter := selected(gallery.filter)
	if filter == albumFilter || filter == basketFilter || filter == resultsFilter95 {
		return
	}
	lastGallery = galleryPosition{filter: filter, sort: selected(gallery.sort), zoom: v.grid.zoom, query: editText(gallery.query), anchor: gallery.tiles[i].item.Path, pick: gallery.tiles[gallery.pick].item.Path, scope: v.scope, waterfall: v.grid.waterfall, list: v.grid.list, folded: v.folded, delta: d}
}

func (v *galleryView) resume() {
	s := lastGallery
	lastGallery = galleryPosition{}
	if s.anchor == "" || vaultEnabled() || privateMode() || vaultLocked() || vaultHidden(s.pick) || vaultHidden(s.anchor) {
		return
	}
	setSelection(gallery.filter, s.filter)
	setSelection(gallery.sort, s.sort)
	v.scope = s.scope
	v.grid.waterfall, v.grid.list, v.grid.zoom = s.waterfall, s.list, s.zoom
	v.modeLabel()
	setText(galleryChild(gTileSize), tr([]string{"小图", "中图", "大图"}[s.zoom+1]))
	if s.query != "" {
		setText(gallery.query, s.query)
	}
	galleryReload(true)
	if s.folded {
		v.fold(true)
	}
	anchor := 0
	for i, t := range gallery.tiles {
		if t.item.Path == s.anchor {
			anchor = i
		}
		if t.item.Path == s.pick {
			gallery.pick = i
		}
	}
	v.layout(anchor, s.delta)
	galleryDetails(true)
}
