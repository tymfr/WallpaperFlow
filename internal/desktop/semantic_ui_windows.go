package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"photo-rotator/internal/intent"
)

// All handles belong to the UI thread. Each request gets a new mailbox, so
// a canceled ONNX run cannot publish over a later search or a reopened form.
type semanticPanel struct {
	cancel  context.CancelFunc
	pending <-chan semanticReply
	active  bool
	req     semanticRequest
	result  semanticResults
}
type semanticReply struct {
	result semanticResults
	err    error
}

func (u *intelligenceUI) previewCurrent() bool {
	return u.search.cancel == nil && (u.rule != "" || u.search.active) && u.rule == editText(u.controls[iqRule]) &&
		(u.tab != 2 || u.phrase == editText(u.controls[iqPhrase])) && (!u.search.active || selected(u.controls[iqLevel]) == u.search.req.level)
}
func (u *intelligenceUI) stopSearch() {
	if u.search.cancel != nil {
		u.search.cancel()
	}
	u.search = semanticPanel{}
}
func (u *intelligenceUI) resetSearch() {
	u.clearFollow()
	u.stopSearch()
	u.pos, u.rule, u.items, u.score = 0, "", nil, nil
	setText(u.controls[iqSemantic], iqText("语义搜索", "Semantic search"))
	setText(u.controls[iqBrowse], iqText("在图库查看全部", "Open results"))
	setText(u.controls[iqRule], "")
	u.detail()
}
func (u *intelligenceUI) semanticAction(id uintptr) error {
	if id == iqModels {
		return openVisionCenter()
	}
	if id == iqSemantic && u.search.cancel != nil {
		u.resetSearch()
		u.status = iqText("已停止检索。", "Search canceled.")
		return nil
	}
	q := semanticRequest{text: editText(u.controls[iqPhrase]), pairs: id == iqPairs}
	if id == iqReference {
		if u.search.req.reference != "" {
			u.resetSearch()
			u.status = iqText("已取消参考图。", "Reference cleared.")
			return nil
		}
		if len(u.items) == 0 {
			q.reference = flowPath(desk.selected)
			if q.reference == "" {
				return errors.New(iqText("请先搜索并选中一张预览图。", "Find and select a preview first."))
			}
		} else {
			q.reference = u.items[u.pos].Path
		}
		if u.phrase == q.text {
			q.text = ""
			setText(u.controls[iqPhrase], "")
		}
	} else {
		q.reference = u.search.req.reference
	}
	return u.startSearch(q)
}
func (u *intelligenceUI) startSearch(q semanticRequest) error {
	parsed, e := intent.Describe(q.text)
	if e != nil {
		return errors.New(iqText("请输入描述和筛选条件，暂不支持此操作。", "Use a description and supported filters."))
	}
	if parsed.Reference && q.reference == "" {
		q.reference = flowPath(desk.selected)
		if q.reference == "" {
			return errors.New(iqText("暂无当前壁纸，请先选中预览图。", "No current wallpaper. Select a preview first."))
		}
	}
	if q.reference != "" && (vaultHidden(q.reference) || viewerPending(q.reference)) {
		return errLocalOnly
	}
	q.level = selected(u.controls[iqLevel])
	q.dates = prefs.FavoriteTimes // immutable, replaced on favorite changes
	u.resetSearch()
	u.phrase = q.text
	u.rule = parsed.Filter.Query()
	if q.override != nil {
		u.rule = *q.override
	}
	setText(u.controls[iqRule], u.rule)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan semanticReply, 1)
	u.search = semanticPanel{cancel: cancel, pending: done, req: q}
	setText(u.controls[iqSemantic], iqText("停止检索", "Stop search"))
	if q.reference != "" {
		setText(u.controls[iqReference], iqText("取消参考图", "Clear reference"))
	}
	u.status = iqText("正在后台检索本机索引，可随时停止。", "Searching the local index in the background.")
	go func() {
		result, err := semanticLibrary(ctx, q)
		done <- semanticReply{result, err}
	}()
	return nil
}

func (u *intelligenceUI) pollSearch() {
	select {
	case p := <-u.search.pending:
		defer u.redraw()
		q := u.search.req
		u.search.cancel()
		u.search.pending = nil
		u.search.cancel = nil
		u.search.active = true
		if privateMode() || !vaultGalleryAllowed() || p.err != nil || !u.previewCurrent() {
			u.resetSearch()
			u.status = iqText("条件已变化，请重新搜索。", "Filters changed. Search again.")
			if p.err != nil {
				u.status = p.err.Error()
			}
			return
		}
		setText(u.controls[iqSemantic], iqText("语义搜索", "Semantic search"))
		setText(u.controls[iqBrowse], iqText("按排名全屏浏览", "View in ranked order"))
		u.search.result = p.result
		u.items = p.result.items
		u.detail()
		method := iqText("标签与构图", "Tags & layout")
		if !p.result.visual && q.reference == "" {
			method = iqText("按规则筛选", "Metadata filters")
		}
		if p.result.ranked > 0 {
			method = fmt.Sprintf(iqText("中文图文向量 %d 张", "Chinese vectors %d"), p.result.ranked)
		} else if q.level > 0 && p.result.visual {
			method = iqText("无可用图文向量，按标签与构图检索。可在模型管理中开启自动分析", "No text vectors. Using tags & layout. Enable Auto indexing in Models.")
		}
		if p.result.imageVector {
			method += " · CLIP"
		}
		if q.level == 2 {
			method += fmt.Sprintf(" · NIMA %d", p.result.nima)
		}
		if p.result.unknown > 0 {
			method += fmt.Sprintf(iqText(" · %d 张无收藏日期已略过", " · %d favorites without dates skipped"), p.result.unknown)
		}
		u.status = fmt.Sprintf(iqText("返回 %d 张   ·   %s", "%d results   ·   %s"), len(u.items), method)
	default:
	}
}

func (p semanticPanel) describe(rule string) string {
	line := iqText("排名快照", "Ranked snapshot")
	if p.req.reference != "" && !vaultHidden(p.req.reference) && !viewerPending(p.req.reference) {
		line += "  ·  " + iqText("参照 ", "Reference ") + filepath.Base(p.req.reference)
	}
	if rule != "" {
		rule = strings.NewReplacer("@favyear", iqText("去年收藏", "Last year's favorites"), "@fav6", iqText("近半年收藏", "Favorited in last 6 months"), "@fav", iqText("仅收藏", "Favorites"), "@unfav", iqText("未收藏", "Not favorited")).Replace(rule)
		line += "   ·   " + iqText("严格筛选 ", "Filters ") + rule
	}
	return line
}
func (u *intelligenceUI) resultPaths() ([]string, error) {
	if len(u.items) == 0 {
		return nil, errors.New(iqText("没有可保存的匹配图片。", "No matches to save."))
	}
	paths := make([]string, len(u.items))
	c := catalogLive.Load()
	if c == nil {
		return nil, errLocalOnly
	}
	for i, item := range u.items {
		row, _, ok := semanticRow(c, catKey(item.Path))
		if !ok || row.Modified != item.Modified {
			return nil, errors.New(iqText("图库已变化，请重新搜索。", "Library changed. Search again."))
		}
		paths[i] = item.Path
	}
	return paths, nil
}
func (u *intelligenceUI) paintSearchPair(dc uintptr) {
	for i := 0; i < 2; i++ {
		x := int32(33+426*i) + int32(i)*u.dx/2
		r := rect{x, 212, x + 410 + u.dx/2, 373 + u.dy}
		it := u.items[u.pos+i]
		if vaultHidden(it.Path) || viewerPending(it.Path) {
			continue
		}
		box(dc, r, white, studioLine, 12)
		if thumb := u.thumbs.get(it.Thumb); thumb != nil {
			flowRound(dc, r, 12, func() { drawGalleryImage(dc, thumb, r) })
		}
		caption := filepath.Base(it.Path)
		if i == 0 {
			caption = fmt.Sprintf(iqText("第 %d / %d 组 · 搭配 %d   ", "Pair %d / %d · Fit %d   "), u.pos/2+1, len(u.items)/2, u.search.result.scores[u.pos/2]) + caption
		}
		label(dc, rect{x, 377 + u.dy, x + 410 + u.dx/2, 406 + u.dy}, caption, smallFont, ink, 0x8000)
	}
}
