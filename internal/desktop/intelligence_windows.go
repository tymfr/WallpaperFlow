package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"photo-rotator/internal/intent"
	"photo-rotator/internal/rotation"
	"slices"
	"strconv"
	"strings"
	"unsafe"
)

const (
	iqShelf = 22701 + iota
	iqLearn
	iqAsk
	iqGroup
	iqFacet
	iqAdd
	iqReplace
	iqPhrase
	iqParse
	iqEvidence
	iqRule
	iqCheck
	iqPrevious
	iqNext
	iqBrowse
	iqName
	iqSave
	iqPlay
	iqPause
	iqUndo
	iqRebuild
	iqReset
	iqTransfer
	iqPortrait
	iqMix
	iqTick
	iqLevel
	iqSemantic
	iqReference
	iqPairs
	iqModels
	iqFollowText
	iqFollow
	iqBack
	iqConfirmFacet
	iqDenyFacet
	iqClearFacet
	iqVirtual
)
const iqClass = "WallpaperFlow.Intelligence"

var iqView *intelligenceUI
var iqRegistered bool

type intelligenceUI struct {
	dx, dy       int32
	base         map[uintptr]rect
	steps        []refineStep
	minutes      int
	search       semanticPanel
	h            uintptr
	controls     map[uintptr]uintptr
	tab, pos     int
	status, rule string
	thumbs       *galleryThumbs
	items        []CatalogItem
	score        *aiCard
	phrase       string
}

func iqText(zh, en string) string {
	if appearance.Language == 2 {
		return en
	}
	return tr(zh)
}
func intelligenceWindow() uintptr {
	if iqView != nil {
		return iqView.h
	}
	return 0
}
func closeIntelligence() {
	if h := intelligenceWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openPhraseSearch(query string) error { return openIntelligenceWithText(2, query) }
func openIntelligence(tab int) error      { return openIntelligenceWithText(tab, "") }
func openIntelligenceWithText(tab int, query string) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if iqView == nil {
		if !iqRegistered {
			if e := register(iqClass, intelligenceProc, whiteBrush); e != nil {
				return e
			}
			iqRegistered = true
		}
		h, e := centered(iqClass, iqText("拾景 · 智能图库", "WallpaperFlow · Smart library"), 912, 622, iqStyle)
		if e != nil {
			return e
		}
		setupIntelligence(h)
	}
	u := iqView
	if query != "" {
		u.resetSearch()
		setText(u.controls[iqPhrase], query)
	}
	u.show(tab)
	if iqView == u {
		displayForm(u.h)
	}
	return nil
}
func setupIntelligence(h uintptr) {
	u := &intelligenceUI{h: h, controls: map[uintptr]uintptr{}, thumbs: newGalleryThumbs()}
	iqView = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, zh, en string, x, y, w int32) {
		u.controls[id] = formControl(h, "BUTTON", iqText(zh, en), 0x1000b, x, y, w, 36, id)
	}
	edit := func(id uintptr, name string, x, y, w int32) {
		u.controls[id] = formControl(h, "EDIT", name, 0x810080, x, y, w, 31, id)
		send(u.controls[id], 0xc5, 512, 0)
	}
	btn(iqShelf, "智能图库", "Smart library", 24, 15, 145)
	btn(iqLearn, "审美学习", "Taste learning", 181, 15, 145)
	btn(iqAsk, "一句话找图", "Ask library", 338, 15, 156)
	btn(2, "关闭", "Close", 787, 15, 98)
	groups := intent.Groups
	if appearance.Language == 2 {
		groups = intent.English
	}
	u.controls[iqGroup] = formCombo(h, 35, 80, 182, groups, iqGroup)
	u.controls[iqFacet] = formCombo(h, 229, 80, 221, nil, iqFacet)
	setSelection(u.controls[iqGroup], 0)
	u.facets()
	btn(iqReplace, "查看分类", "Select", 466, 77, 165)
	btn(iqAdd, "叠加此条件", "Add filter", 644, 77, 227)
	edit(iqPhrase, iqText("最近三个月加入图库、评分超过 90 分、还没有展示过的图片", "last 3 months quality above 90 never shown"), 35, 80, 647)
	btn(iqParse, "解析并预览", "Interpret", 694, 77, 177)
	u.controls[iqLevel] = formCombo(h, 35, 520, 232, []string{iqText("轻量 · 标签与构图", "Lite · Tags & layout"), iqText("标准 · 中文图文检索", "Standard · Chinese CLIP"), iqText("专业 · 画质与偏好重排", "Pro · Quality & taste")}, iqLevel)
	setSelection(u.controls[iqLevel], 1)
	btn(iqSemantic, "语义搜索", "Semantic search", 278, 515, 148)
	btn(iqReference, "用预览图找相似", "Use preview", 436, 515, 164)
	btn(iqPairs, "双屏搭配", "Find pairs", 610, 515, 124)
	btn(iqModels, "管理模型", "Models", 745, 515, 128)
	btn(iqEvidence, "影像档案", "Photo profile", 623, 15, 151)
	edit(iqFollowText, "", 35, 567, 559)
	send(u.controls[iqFollowText], 0x1501, 1, uintptr(unsafe.Pointer(wide(iqText("排除最近一个月展示过的，前50张，每5分钟轮换", "Try landscape, top 50")))))
	btn(iqFollow, "追问筛选", "Refine", 604, 562, 133)
	btn(iqBack, "撤回条件", "Undo filter", 747, 562, 126)
	u.controls[iqVirtual] = formCombo(h, 35, 515, 298, themeChoices(), iqVirtual)
	setSelection(u.controls[iqVirtual], 0)
	btn(iqConfirmFacet, "确认分类", "Confirm", 345, 560, 164)
	btn(iqDenyFacet, "移出分类", "Remove", 522, 560, 164)
	btn(iqClearFacet, "恢复自动判断", "Use analysis", 699, 560, 174)
	edit(iqRule, "", 121, 130, 561)
	btn(iqCheck, "更新预览", "Update", 694, 127, 177)
	btn(iqPrevious, "‹", "‹", 34, 421, 65)
	btn(iqNext, "›", "›", 109, 421, 65)
	btn(iqBrowse, "在图库查看全部", "Open results", 193, 421, 211)
	edit(iqName, "", 482, 421, 186)
	btn(iqSave, "保存相册", "Save", 680, 418, 88)
	btn(iqPlay, "保存并轮换", "Save + play", 777, 418, 103)
	btn(iqPause, "暂停行为学习", "Pause learning", 38, 367, 190)
	btn(iqUndo, "撤销上条", "Undo latest", 239, 367, 171)
	btn(iqRebuild, "从收藏和评分重训", "Rebuild from ratings", 421, 367, 233)
	btn(iqReset, "重置行为记录", "Clear signals", 665, 367, 204)
	btn(iqTransfer, "加密导入与导出", "Import / export", 38, 417, 218)
	btn(iqPortrait, "查看审美画像", "Taste report", 269, 417, 210)
	btn(iqMix, "启用混合推荐  ·  60 / 25 / 15", "Blend   60 / 25 / 15", 491, 417, 378)
	u.rememberGrid()
	user.NewProc("SetTimer").Call(h, iqTick, 300, 0)
}
func (u *intelligenceUI) facets() {
	var labels []string
	for _, v := range intent.Sets[selected(u.controls[iqGroup])] {
		labels = append(labels, iqText(v.ZH, v.EN))
	}
	setRawChoices(u.controls[iqFacet], labels)
	setSelection(u.controls[iqFacet], 0)
}
func (u *intelligenceUI) show(tab int) {
	if u.tab != tab && (u.snapshot() || u.search.cancel != nil) {
		u.resetSearch()
	}
	u.tab = tab
	u.layoutGrid()
	u.status = ""
	if tab == 2 && u.rule != "" && u.phrase != editText(u.controls[iqPhrase]) {
		u.status = iqText("请解析当前语句，或编辑规则并更新预览。", "Interpret your request, or edit the rule and update.")
	}
	for id, h := range u.controls {
		deskShow(h, id <= iqAsk || tab == 0 && id >= iqGroup && id <= iqReplace || tab == 2 && (id == iqPhrase || id == iqParse) || tab != 1 && id >= iqEvidence && id <= iqPlay || tab == 1 && id >= iqPause && id < iqTick || tab == 2 && id >= iqLevel && id <= iqBack || tab == 0 && id >= iqConfirmFacet)
	}
	if tab == 1 {
		u.learning()
	} else if u.rule == "" {
		id := uintptr(iqReplace)
		if tab == 2 {
			id = iqParse
		}
		if e := u.action(id, 0); e != nil {
			u.status = e.Error()
		}
	}
	u.redraw()
}
func (u *intelligenceUI) learning() {
	s := adaptiveModel()
	caption := iqText("暂停行为学习", "Pause learning")
	if s.Paused {
		caption = iqText("继续行为学习", "Resume learning")
	}
	setText(u.controls[iqPause], caption)
}
func (u *intelligenceUI) redraw() { user.NewProc("InvalidateRect").Call(u.h, 0, 0) }
func (u *intelligenceUI) preview(q string) error {
	if u.search.active || u.search.cancel != nil {
		u.resetSearch()
	}
	q = strings.Join(strings.Fields(q), " ")
	words, rules, e := galleryQuery(q)
	if e != nil {
		return e
	}
	if len(words)+len(rules) == 0 || len(words)+len(rules) > 30 {
		return errors.New(iqText("请输入 1 至 30 个条件。", "Use 1–30 conditions."))
	}
	for _, w := range words {
		if strings.HasPrefix(w, "@i:") {
			if _, ok := intent.Lookup[w[3:]]; !ok {
				return errors.New(iqText("未知分类。", "Unknown facet."))
			}
		}
	}
	u.clearFollow()
	u.phrase = editText(u.controls[iqPhrase])
	u.rule = q
	setText(u.controls[iqRule], q)
	u.items = album{Query: q}.filter(catalogItems())
	u.items = slices.DeleteFunc(u.items, func(i CatalogItem) bool { return i.Broken || viewerPending(i.Path) })
	u.pos = 0
	u.detail()
	u.status = fmt.Sprintf(iqText("匹配 %d 张   ·   保存后随索引自动更新，原片始终留在原目录。", "%d matches   ·   Smart albums follow the index and never move files."), len(u.items))
	return nil
}
func (u *intelligenceUI) detail() {
	u.score = nil
	if u.search.req.reference == "" {
		caption := iqText("用预览图找相似", "Use preview")
		if len(u.items) == 0 {
			caption = iqText("用当前壁纸找相似", "Use wallpaper")
		}
		setText(u.controls[iqReference], caption)
	}
	var paths []string
	first, cells := u.gridPage()
	for n := 0; n < len(cells) && first+n < len(u.items); n++ {
		it := u.items[first+n]
		if !vaultHidden(it.Path) && !viewerPending(it.Path) {
			paths = append(paths, it.Thumb)
		}
	}
	u.thumbs.update(paths)
	c := catalogLive.Load()
	if len(u.items) == 0 || c == nil {
		return
	}
	c.mu.RLock()
	r := c.rows[catKey(u.items[u.pos].Path)]
	if r != nil && r.AI != nil && r.AI.Version == aiVersion && adaptiveUsable(r) {
		score := aiMakeCard(r, aiInterest(r.AutoTags, aiProfile()))
		u.score = &score
	}
	c.mu.RUnlock()
}
func (u *intelligenceUI) save(play bool) error {
	if !u.previewCurrent() {
		return errors.New(iqText("条件已变化，请先更新预览。", "Refresh the filter preview first."))
	}
	if play && len(u.items) == 0 {
		return errors.New(iqText("没有可轮换的图片。", "No matches to play."))
	}
	if len(u.steps) > 0 || play {
		summary := fmt.Sprintf(iqText("保存相册「%s」 · 当前匹配 %d 张", "Save album %s · %d matches"), editText(u.controls[iqName]), len(u.items))
		if play {
			summary += iqText("\n切换全局轮换来源到此相册。", "\nUse this album for global rotation.")
			if u.minutes != 0 {
				summary += fmt.Sprintf(iqText("\n全局随机不重复，每 %d 分钟切换。", "\nShuffle without repeats every %d minutes."), u.minutes)
			}
		}
		if !albumConfirm(u.h, summary) || iqView != u || privateMode() || !vaultGalleryAllowed() || !u.previewCurrent() {
			return nil
		}
	}
	b, e := loadAlbums()
	if e != nil {
		return e
	}
	if albumsUI.window != 0 {
		return errors.New(iqText("请先保存并关闭相册编辑器。", "Save and close the album editor first."))
	}
	a := album{Name: strings.TrimSpace(editText(u.controls[iqName])), Query: u.rule}
	if u.snapshot() {
		paths, err := u.resultPaths()
		if err != nil {
			return err
		}
		a.Query, a.Paths = "", paths
	}
	if e = b.save(-1, a); e != nil {
		return e
	}
	u.status = iqText("已保存动态相册 · ", "Smart album saved · ") + a.Name
	if u.snapshot() {
		u.status = iqText("已保存当前结果快照 · ", "Result snapshot saved · ") + a.Name
	}
	if play {
		if e = b.play(len(b.Albums) - 1); e != nil {
			return fmt.Errorf("%s   ·   %w", u.status, e)
		}
		if u.minutes > 0 {
			cfg := prefs.Rotation
			if !cfg.Valid() {
				cfg = rotation.Default()
			}
			cfg.Mode = rotation.Once
			if err := changeRotation(cfg, false); err != nil {
				return fmt.Errorf("%s · %w", u.status, err)
			}
			if err := applySearchMinutes(u.minutes); err != nil {
				return fmt.Errorf("%s · %w", u.status, err)
			}
		}
	}
	return nil
}
func (u *intelligenceUI) action(id, code uintptr) error {
	if privateMode() || !vaultGalleryAllowed() {
		closeIntelligence()
		return nil
	}
	defer u.redraw()
	switch id {
	case 2:
		closeIntelligence()
	case iqShelf, iqLearn, iqAsk:
		u.show(int(id - iqShelf))
	case iqVirtual:
		if code == 1 {
			return u.chooseVirtual(selected(u.controls[iqVirtual]))
		}
	case iqGroup:
		if code == 1 {
			u.facets()
		}
	case iqReplace, iqAdd:
		f := intent.Sets[selected(u.controls[iqGroup])][selected(u.controls[iqFacet])]
		q := "@i:" + f.ID
		if id == iqAdd {
			old := strings.Fields(editText(u.controls[iqRule]))
			if !slices.Contains(old, q) {
				old = append(old, q)
			}
			q = strings.Join(old, " ")
		}
		return u.preview(q)
	case iqEvidence, iqConfirmFacet, iqDenyFacet, iqClearFacet:
		return u.profileAction(id)
	case iqFollow, iqBack:
		return u.follow(id == iqBack)
	case iqSemantic, iqReference, iqPairs, iqModels:
		return u.semanticAction(id)
	case iqParse:
		raw := editText(u.controls[iqPhrase])
		if u.search.req.reference != "" {
			return u.startSearch(semanticRequest{text: raw, reference: u.search.req.reference})
		}
		u.resetSearch()
		p, e := intent.Parse(raw)
		if parsed, err := intent.Describe(raw); err == nil && (e != nil || parsed.Pairs || parsed.Reference || slices.Contains(parsed.Filter.Terms, "@fav6") || slices.Contains(parsed.Filter.Terms, "@favyear")) {
			return u.startSearch(semanticRequest{text: raw})
		}
		if e != nil {
			u.rule = ""
			u.items = nil
			u.detail()
			setText(u.controls[iqRule], "")
			return errors.New(iqText("无法完整识别。请换成分类、评分或时间条件，或在下方手动编辑。", "Unrecognized request. Use category, score or date terms, or edit the rule."))
		}
		if p.Report {
			u.rule = ""
			u.items = nil
			u.detail()
			setText(u.controls[iqRule], "")
			return openTastePortrait()
		}
		if p.Album && editText(u.controls[iqName]) == "" {
			setText(u.controls[iqName], iqText("我的精选", "My selection"))
		}
		return u.preview(p.Query())
	case iqCheck:
		if u.search.active || u.search.cancel != nil {
			q := u.search.req
			rule := editText(u.controls[iqRule])
			q.override = &rule
			q.text = editText(u.controls[iqPhrase])
			if q.text != u.phrase {
				q.override = nil
			}
			return u.startSearch(q)
		}
		return u.preview(editText(u.controls[iqRule]))
	case iqBrowse:
		if !u.previewCurrent() {
			return errors.New(iqText("请先更新预览。", "Update the preview first."))
		}
		if u.snapshot() {
			paths, err := u.resultPaths()
			if err != nil {
				return err
			}
			return photoSequence(paths, u.pos).open(catFullScreen(), nil)
		}
		return showAlbum(album{Name: iqText("智能图库", "Smart library"), Query: u.rule})
	case iqPrevious, iqNext:
		if n := len(u.items); n > 0 {
			d := 1
			if id == iqPrevious {
				d = -1
			}
			if u.search.result.pairs {
				d *= 2
			}
			u.pos = (u.pos + n + d) % n
			u.detail()
		}
	case iqSave, iqPlay:
		return u.save(id == iqPlay)
	case iqPause, iqUndo, iqReset, iqRebuild:
		m := adaptiveModel()
		if (id == iqReset || id == iqRebuild) && (!albumConfirm(u.h, iqText("替换当前档案的行为学习记录？保留收藏、原评分和人工训练。", "Replace this profile's behavior signals? Ratings and manual training stay intact.")) || iqView != u || privateMode() || !vaultGalleryAllowed()) {
			return nil
		}
		if id == iqRebuild {
			if e := adaptiveRetrain(); e != nil {
				return e
			}
		} else {
			if id == iqPause {
				m.Paused = !m.Paused
			} else {
				m = m.Remove(tasteCurrent().ProfileKey, id == iqReset)
			}
			if e := adaptiveSave(m); e != nil {
				return e
			}
		}
		u.learning()
		for _, p := range allLists() {
			p.deck = nil
			p.clearPending()
		}
		u.status = iqText("已更新行为模型。", "Behavior model updated.")
	case iqTransfer:
		return adaptiveTransfer()
	case iqPortrait:
		return openSalon(1)
	case iqMix:
		if !services || wall == nil {
			return errors.New(tr("请先完成轮换设置。"))
		}
		cfg := rotation.Default()
		if prefs.Rotation.Valid() {
			cfg.Days = prefs.Rotation.Days
		}
		cfg.Mode = rotation.Mix
		if e := changeRotation(cfg, false); e != nil {
			return e
		}
		u.status = iqText("已启用偏好 60%、探索 25%、新图 15%。", "Enabled 60% taste, 25% discovery and 15% new.")
	}
	return nil
}
func intelligenceProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := iqView; u != nil && u.h == h {
		switch msg {
		case 0x24:
			if l != 0 {
				r := rect{Right: 912, Bottom: 622}
				user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), iqStyle, 0)
				m := *(**[5]point)(unsafe.Pointer(&l))
				m[3] = point{r.Right - r.Left, r.Bottom - r.Top}
				return 0
			}
		case wmSize:
			if w != 1 && u.base != nil && !privateMode() && vaultGalleryAllowed() {
				u.dx = max(0, int32(l&65535)-912)
				u.dy = max(-10, int32(l>>16&65535)-622)
				u.layoutGrid()
				u.detail()
				u.redraw()
			}
			return 0
		case 0x201:
			u.pickGrid(point{int32(int16(l)), int32(int16(l >> 16))})
			return 0
		case wmDestroy:
			u.stopSearch()
			user.NewProc("KillTimer").Call(h, iqTick)
			close(u.thumbs.stop)
			<-u.thumbs.done
			iqView = nil
			return 0
		case wmTimer:
			if privateMode() || !vaultGalleryAllowed() {
				closeIntelligence()
				return 0
			}
			u.pollSearch()
			if u.thumbs.changed() {
				u.redraw()
			}
			return 0
		case wmCommand:
			if e := u.action(w&0xffff, w>>16); e != nil && iqView == u {
				u.status = e.Error()
				u.redraw()
			}
			return 0
		case wmPaint:
			var ps paintStruct
			dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			if dc != 0 {
				u.paint(dc)
			}
			user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			return 0
		case 0x14:
			return 1
		case 0x135, 0x138:
			return formBackground(w)
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d == nil {
				return 0
			}
			id := uintptr(d.ID)
			fill, fg := uintptr(white), uintptr(ink)
			if id == iqShelf+uintptr(u.tab) || id == iqSemantic || id == iqCheck || id == iqPlay || id == iqMix || d.State&1 != 0 {
				fill, fg = teal, accentText()
			}
			edge := uintptr(studioLine)
			if d.State&16 != 0 {
				edge = teal
			}
			box(d.DC, d.Bounds, bg, bg, 0)
			box(d.DC, d.Bounds, fill, edge, 12)
			label(d.DC, d.Bounds, editText(d.Window), smallFont, fg, 1)
			return 1
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
func (u *intelligenceUI) paint(dc uintptr) {
	box(dc, rect{0, 0, 912 + u.dx, 622 + u.dy}, bg, bg, 0)
	if privateMode() || !vaultGalleryAllowed() {
		return
	}
	line := func(x, y, w int32, s string, font, color uintptr) {
		if u.tab == 1 || y >= 418 {
			x += u.dx / 2
			if u.tab != 1 {
				y += u.dy
			}
		}
		label(dc, rect{x, y, x + w, y + 25}, s, font, color, 0x8000)
	}
	status := u.status
	if u.tab == 1 {
		m := adaptiveModel()
		key := tasteCurrent().ProfileKey
		s := m.Train(key)
		box(dc, rect{24 + u.dx/2, 68, 885 + u.dx/2, 215}, white, studioLine, 20)
		line(47, 83, 788, iqText("行为学习   /   ", "Behavior signals   /   ")+taste5Name(), boldFont, teal)
		line(47, 119, 788, fmt.Sprintf(iqText("近期样本   %d / 256     ·     收藏 %d     ·     个人评分 %d", "Recent signals   %d / 256     ·     Favorites %d     ·     Ratings %d"), s.Samples, len(prefs.Favorites), len(tasteCurrent().Ratings)), headingFont, ink)
		line(47, 152, 795, fmt.Sprintf(iqText("主动查看  %d     长留  %d     快速跳过  %d     手动设为桌面  %d", "Views  %d     Long views  %d     Quick skips  %d     Set as wallpaper  %d"), s.Counts[0], s.Counts[1], s.Counts[2], s.Counts[4]), smallFont, muted)
		box(dc, rect{47 + u.dx/2, 188, 844 + u.dx/2, 194}, studioLine, studioLine, 4)
		if s.Samples > 0 {
			box(dc, rect{47 + u.dx/2, 188, 47 + u.dx/2 + int32(s.Samples*797/256), 194}, teal, teal, 4)
		}
		var names []string
		for _, set := range intent.Sets {
			for _, f := range set {
				if v := s.Factors[f.ID]; v != 0 {
					names = append(names, fmt.Sprintf("%s %+d", iqText(f.ZH, f.EN), v))
				}
			}
		}
		if len(names) == 0 {
			names = []string{iqText("尚无足够记录，可以从收藏和评分中重训。", "No evidence yet. Rebuild from favorites and ratings.")}
		}
		line(38, 236, 820, strings.Join(names, "    ·    "), boldFont, teal)
		line(38, 272, 818, iqText("手动换图时，15 秒内跳过是弱负反馈，停留两分钟以上是弱正反馈。自动轮换不计入。", "Manual skips under 15s count weakly against a style. Keeping it over 2 min counts in favor. Timed changes are ignored."), smallFont, ink)
		line(38, 300, 818, iqText("只保存类别和信号，不保存图片路径。暂停后不再采集或使用这些信号，主动打分和收藏仍然有效。", "Only category signals are saved. Pause stops their collection and use. Ratings and favorites still apply."), smallFont, muted)
		line(38, 328, 818, iqText("混合推荐按偏好、探索与新图分配；样本上限由所有档案共享。", "Blend balances taste, exploration and new images. All profiles share the sample limit."), smallFont, muted)
	} else {
		box(dc, rect{22, 62, 889 + u.dx, 174}, white, studioLine, 15)
		line(35, 132, 81, iqText("规则", "Rule"), boldFont, teal)
		var title []string
		for _, v := range strings.Fields(u.rule) {
			if f, ok := intent.Lookup[strings.TrimPrefix(v, "@i:")]; ok {
				v = iqText(f.ZH, f.EN)
			}
			title = append(title, v)
		}
		summary := strings.Join(title, "   +   ")
		if u.search.active {
			summary = u.search.describe(summary)
		}
		for _, s := range u.steps {
			summary += "  +  " + s.text
		}
		line(35, 178, 830+u.dx, summary, boldFont, teal)

		if u.search.result.pairs && len(u.items) > 1 {
			u.paintSearchPair(dc)
		} else if len(u.items) > 0 {
			u.paintGrid(dc)
			it := u.items[u.pos]
			if !vaultHidden(it.Path) && !viewerPending(it.Path) {
				line(432+u.dx, 210, 436, fmt.Sprintf("%d / %d    ·    %s", u.pos+1, len(u.items), filepath.Base(it.Path)), boldFont, ink)
				if a := u.score; a != nil {
					for n, v := range []int{a.Composition, a.Technical, a.Color, a.Clean, a.Fit, a.Preference} {
						y := int32(241 + 24*n)
						name := []string{"构图", "技术质量", "色彩", "画面整洁", "桌面适配", "个人匹配"}[n]
						en := []string{"Composition", "Technical", "Color", "Clarity", "Desktop fit", "Preference"}[n]
						line(432+u.dx, y, 132, iqText(name, en), smallFont, ink)
						box(dc, rect{568 + u.dx, y + 9, 777 + u.dx, y + 16}, studioLine, studioLine, 3)
						if v > 0 {
							box(dc, rect{568 + u.dx, y + 9, 568 + u.dx + int32(209*v/100), y + 16}, teal, teal, 3)
						}
						line(793+u.dx, y, 65, strconv.Itoa(v), smallFont, ink)
					}
					source := iqText("基础评估", "Estimated")
					if a.HasNima {
						source = "NIMA"
					}
					if a.Rated {
						source = iqText("我的评分", "My rating")
					}
					line(432+u.dx, 387, 443, fmt.Sprintf("%s %d   ·   %s   ·   %s", iqText("综合", "Total"), a.Score, source, a.Reason), smallFont, teal)
				} else {
					line(432+u.dx, 263, 430, fmt.Sprintf("%d × %d   ·   %s %d", it.Width, it.Height, iqText("画质", "Quality"), it.Quality), boldFont, ink)
					line(432+u.dx, 303, 430, iqText("请先在模型管理中完成分析，查看 AI 分项。", "Run analysis in Models first for AI scores."), smallFont, muted)
				}
			}
		} else {
			hint := iqText("没有匹配，尝试减少条件。", "No results. Try fewer filters.")
			if u.search.cancel != nil {
				hint = iqText("正在检索本机图库…", "Searching local library…")
			}
			label(dc, rect{33, 212, 408 + u.dx, 409 + u.dy}, hint, boldFont, muted, 1)
		}
		line(417, 424, 63, iqText("名称", "Name"), smallFont, ink)
	}
	line(35, 481, 835, status, smallFont, teal)
	if u.tab == 2 {
		return
	}
	if u.tab == 0 {
		line(35, 565, 303, iqText("修正当前照片的上方所选分类", "Edit selected facet for this photo"), smallFont, ink)
		line(345, 517, 528, iqText("仅引用本机原图，保存后随索引更新。", "Local references only. Saved rules follow the index."), smallFont, muted)
		return
	}
	line(35, 517, 835, iqText("仅使用本机数据    ·    相册可随时在轮换管理中切回目录    ·    评分为估计值", "On-device only    ·    Restore folders in Rotation at any time    ·    Scores are estimates"), smallFont, muted)
}
