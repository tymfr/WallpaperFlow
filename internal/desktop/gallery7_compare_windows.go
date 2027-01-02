package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func galleryMatch(path string, profile map[string]int) int {
	c := catalogLive.Load()
	if c == nil {
		return -1
	}
	c.mu.RLock()
	r := c.rows[catKey(path)]
	if r == nil || r.Broken || r.HealthMark || r.Digest == "" || r.Snooze > time.Now().Unix() {
		c.mu.RUnlock()
		return -1
	}
	d, tags, ai := r.Digest, r.AutoTags, r.AI
	c.mu.RUnlock()
	if feedbackBlocked(d) || sensitivePending(d) || vaultHidden(path) {
		return -1
	}
	if score, ok := personalRating(d); ok {
		return score.Score
	}
	if ai == nil {
		return -1
	}
	return dnaMatch(d, tags, tasteInterest(tasteFor(tags), nil, d, aiInterest(tags, profile)))
}
func galleryMatchText(item CatalogItem) string {
	score := galleryMatch(item.Path, aiProfile())
	if score < 0 {
		return fmt.Sprintf(tr("画质 %d"), item.Quality)
	}
	if r, ok := ratingSource(item.Path); ok {
		if _, yes := personalRating(r.Digest); yes {
			return fmt.Sprintf(tr("我的 %d"), score)
		}
	}
	return fmt.Sprintf(tr("匹配 %d"), score)
}
func (v *galleryView) toggleCompare() error {
	if len(v.compare) > 0 {
		v.compare = nil
		setText(galleryChild(gCompare), tr("多图对比"))
		v.redraw()
		return nil
	}
	var indexes []int
	seen := map[string]bool{}
	for i, t := range gallery.tiles {
		if !v.sel.paths[t.item.Path] || seen[t.item.Path] || len(t.group) > 0 || t.item.Broken || vaultHidden(t.item.Path) {
			continue
		}
		seen[t.item.Path] = true
		indexes = append(indexes, i)
		if len(indexes) > 4 {
			break
		}
	}
	if len(indexes) < 2 || len(indexes) > 4 {
		return fmt.Errorf("请按住 Ctrl 选中 2 到 4 张图片。")
	}
	v.compare = indexes
	v.hover = -1
	v.hot = 0
	if !slices.Contains(v.compare, gallery.pick) {
		gallery.pick = indexes[0]
	}
	setText(galleryChild(gCompare), tr("退出对比"))
	user.NewProc("SetFocus").Call(gallery.window)
	galleryDetails(false)
	v.redraw()
	return nil
}
func (v *galleryView) compareBounds(i int) rect {
	rows := int32(1)
	if len(v.compare) > 2 {
		rows = 2
	}
	col, row := int32(i%2), int32(i/2)
	width := (v.width - v.sideWidth() - 28) / 2
	height := (v.height - v.gridTop() - 43) / rows
	x, y := galleryLeft+col*width, v.gridTop()+row*height
	return rect{x, y, x + width - 10, y + height - 10}
}
func (v *galleryView) paintCompare(dc uintptr, paths *[]string) {
	for i, idx := range v.compare {
		if idx >= len(gallery.tiles) {
			continue
		}
		it := gallery.tiles[idx].item
		if vaultHidden(it.Path) {
			continue
		}
		b := v.compareBounds(i)
		edge := uintptr(studioLine)
		if idx == gallery.pick {
			edge = teal
		}
		box(dc, b, white, edge, 14)
		pic := flowInset(b, 4)
		pic.Bottom -= 44
		path := it.Thumb
		if path == "" {
			path = it.Path
		}
		*paths = append(*paths, path)
		if img := v.thumbs.get(path); img != nil {
			flowRound(dc, pic, 10, func() { drawViewerFit(dc, pic, renderSize{img.Rect.Dx(), img.Rect.Dy()}, img.Pix) })
		}
		label(dc, rect{b.Left + 9, b.Bottom - 42, b.Right - 109, b.Bottom - 2}, filepath.Base(it.Path), smallFont, ink, 0x8000)
		label(dc, rect{b.Right - 109, b.Bottom - 42, b.Right - 9, b.Bottom - 2}, galleryMatchText(it), boldFont, teal, 2)
	}
}
func (v *galleryView) quickRate(i int) error {
	if privateMode() || i < 0 || i >= len(gallery.tiles) {
		return nil
	}
	t := gallery.tiles[i]
	path := t.item.Path
	if len(t.group) > 0 {
		return nil
	}
	return ratePhotoMenu(gallery.window, path, func() bool { return gallery.view == v }, pickRating, func() {
		if selected(gallery.sort) == 11 || strings.Contains(strings.ToLower(editText(gallery.query)), "match") {
			galleryReload(false)
		} else {
			v.redraw()
		}
	})
}

func ratePhotoMenu(owner uintptr, path string, current func() bool, pick func(uintptr) uintptr, after func()) error {
	if privateMode() || vaultLocked() || !current() {
		return nil
	}
	src, ok := ratingSource(path)
	if !ok {
		return fmt.Errorf("请等待图片索引完成。")
	}
	id := pick(owner)
	if id < 1 || id > 5 || privateMode() || vaultLocked() {
		return nil
	}
	if !current() {
		return changedPhotoError()
	}
	if err := savePhotoRating(path, src, []int{100, 85, 50, 20, 0}[id-1], id == 5); err != nil {
		return err
	}
	if after != nil {
		after()
	}
	return nil
}
func pickRating(owner uintptr) uintptr {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, n := range []string{"非常喜欢 · 100", "喜欢 · 85", "一般 · 50", "不喜欢 · 20", "恢复原分"} {
		menuItem(menu, uintptr(1+i), n, 0)
	}
	pos, _ := cursorPoint()
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pos.X), uintptr(pos.Y), 0, owner, 0)
	return id
}
func matchBadge(b rect) rect { return rect{b.Left + 8, b.Bottom - 65, b.Left + 100, b.Bottom - 36} }

// Use canonical references from the catalog and preserve gallery order
// within each cluster. No pairwise scan or access to the original files.
func gallerySeries(images []tile) []tile {
	parents := make(map[string]string, len(images))
	var roots []string
	find := func(key string) string {
		for parents[key] != "" {
			next := parents[key]
			if parents[next] != "" {
				parents[key] = parents[next]
			}
			key = next
		}
		return key
	}
	for _, img := range images {
		t := img.item
		a := find(catKey(t.Path))
		for _, s := range []string{t.DuplicateOf, t.SimilarTo} {
			if s == "" {
				continue
			}
			b := find(catKey(s))
			if a != b {
				parents[a] = b
				a = b
			}
		}
	}
	counts := map[string]int{}
	for _, img := range images {
		r := find(catKey(img.item.Path))
		if counts[r] == 0 {
			roots = append(roots, r)
		}
		counts[r]++
	}
	next := map[string]int{}
	pos := 0
	for _, r := range roots {
		if counts[r] > 1 {
			next[r] = pos
			pos += counts[r]
		}
	}
	out := make([]tile, len(images))
	for _, img := range images {
		r := find(catKey(img.item.Path))
		if counts[r] == 1 {
			out[pos] = img
			pos++
		} else {
			out[next[r]] = img
			next[r]++
		}
	}
	return out
}

func init() {
	for zh, en := range map[string]string{
		"多图对比": "Compare", "退出对比": "Exit compare", "个人匹配度": "Taste match", "相似聚合": "Group similar", "画质 %d": "Quality %d", "我的 %d": "Mine %d", "匹配 %d": "Match %d", "快速评分": "Quick rating",
		"私人精选": "For you", "配比   %d · %d · %d · %d": "Mix   %d · %d · %d · %d",
		"多屏统一色调": "Shared palette", "收藏当前多屏组合": "Save this display set", "恢复收藏组合…": "Restore display set…", "移除收藏组合…": "Remove display set…",
		"未看": "Unseen", "旧藏": "Old favorites", "探索": "Explore", "偏好": "Taste",
		"恢复默认   6 / 2 / 1 / 1": "Reset   6 / 2 / 1 / 1",
		"非常喜欢 · 100":           "Love · 100", "喜欢 · 85": "Like · 85", "一般 · 50": "Neutral · 50", "不喜欢 · 20": "Dislike · 20", "恢复原分": "Reset score",
	} {
		english[zh] = en
	}
}
