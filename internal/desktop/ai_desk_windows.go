package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"
)

const (
	studioW        = 984
	studioH        = 612
	studioClass    = "WallpaperFlowAIStudio"
	studioTimer    = 8102
	studioPageSize = 9
)
const (
	adPicks = 5100 + iota
	adTags
	adSearch
	adTaste
	adPlay
	adModels
	adCurate
	adAssistant
	adScoring
	adRefresh
	adDaily
	adLike
	adExplore
	adRank
	adAxis
	adTag
	adText
	adFind
	adPrev
	adNext
	adAlbumName
	adSave
	adSavePlay
	adSimilar
	adView
	adMore
	adLess
	adFav
	adApply
	adReset
	adTasteBrowse
	adRotation
	adPair
	adAlbums
	adStandard
	adCLIP
	adNima
	adChinese
	adDropNima
	adDropChinese
	adStart
	adPause
	adCancel
	adEco
	adAuto
	adIdle
	adBattery
	adFull
	adClear
	adInspect
	adCorrect
	adManual
	adCorrectSave
	adManualSave
	adSetup
	adNeutral
	adDislike

	adGetStandard
	adGetChinese
	adResources

	adLearn
	adFavPct
	adSimPct
	adNewPct
	adApplyPct
	adSample
	adSampleDefault

	adPersonalTaste
	adDevice
	adEngine
	adDynamic
	adFullscreen
)

var studioNav = []string{"AI 精选", "虚拟分类", "智能搜索", "推荐权重", "智能播放", "模型管理", "批量甄选", "本地影像助理", "审美模型"}
var studioIcons = []string{"\ue734", "\ue8a9", "\ue721", "\ue77b", "\ue768", "\ue950", "\ue8b7", "\ue8bd", "\ue8d4"}
var studioModes = []string{"daily", "like", "explore", "score", "elite", "top100", "best", "S+", "S", "A", "B", "C", "D", "best5", "best20", "portrait"}
var studioRanks = []string{"高分优先", "前 1%", "前 100 张", "相似组优选", "95–100", "90–94", "80–89", "70–79", "60–69", "< 60", "前 5%", "前 20%", "我的人像精选"}
var studioRotation = []string{"按原规则播放", "每日精选", "猜你喜欢", "探索发现"}
var studioPairs = []string{"关闭智能搭配", "同色系", "同主题", "同风格", "昼夜呼应", "情绪一致", "智能构图", "同系列 · 不同构图", "同主题 · 不同场景", "色彩和谐", "主屏人像 · 副屏风景", "主屏收藏 · 副屏探索", "多屏统一色调", "冷暖对比", "画展 · 同光异景", "同一人物 · 不同构图", "人像 · 视觉中心相向", "主屏画质 · 副屏探索"}
var studioAxes = []string{"内容主体", "艺术风格", "情绪氛围", "时间季节", "色彩风格", "桌面用途", "图片质量", "个人偏好"}

type studioResult struct {
	cards []aiCard
	err   error
}
type studioQuery func(context.Context, string, string) ([]aiCard, error)
type studioUI struct {
	panels               [3]*analysisPanel
	mounting, savedStyle uintptr
	savedBounds          rect
	wasZoomed            bool
	settingsBounds       map[uintptr]rect
	dx, dy               int32
	resizing             bool
	base                 map[uintptr]point
	evidenceWorkers      sync.WaitGroup
	evidence             <-chan [512]int8
	evidenceVector       [512]int8
	find                 studioQuery
	chooseModelDir       func(uintptr, string) (string, error)
	h, tab               uintptr
	controls             map[uintptr]uintptr
	thumbs               *galleryThumbs
	cancel               context.CancelFunc
	incoming             <-chan studioResult
	cards                []aiCard
	mode, param, notice  string
	pick                 int
	restorePath          string
	restoreIndex         int
	ratingDirty          bool
	status               aiState
	ready                [3]bool
	categories           map[string][]string
	profile              map[string]int
	interests            []string
	press                overviewPress
	nextCheck            time.Time
	poll, editing        bool
	offset, limit        point
	names                map[string]string
}

var studio *studioUI
var studioRegistered bool

func aiDeskWindow() uintptr {
	if studio != nil {
		return studio.h
	}
	return 0
}
func closeAIDesk() {
	if h := aiDeskWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openAIDesk() error { return openAnalysisTab(0) }

// Zero resumes the existing view or opens daily picks on first use.
func openAnalysisTab(tab uintptr) error {
	if privateMode() {
		return nil
	}
	if !studioRegistered {
		if err := register(studioClass, studioProc, whiteBrush); err != nil {
			return err
		}
		studioRegistered = true
	}
	if studio == nil {
		w, height := int32(studioW), int32(studioH)
		style := uintptr(studioStyle)
		if target, ok := popupLocation(); ok {
			work := target.work
			w = min(w, max(320, work.Right-work.Left-22))
			height = min(height, max(280, work.Bottom-work.Top-52))
			if w < studioW || height < studioH {
				style |= 0x00300000
			}
		}
		h, e := centered(studioClass, "拾景  ·  "+tr("智能分析"), w, height, style)
		if e != nil {
			return e
		}
		if tab == 0 {
			tab = adPicks
		}
		setupStudio(h, aiQuery, tab)
	} else if tab != 0 && studio.tab != tab && !studio.editing && !studio.ratingDirty {
		studio.setTab(tab)
	}
	displayForm(studio.h)
	return nil
}
func setupStudio(h uintptr, find studioQuery, tab uintptr) {
	u := &studioUI{h: h, find: find, chooseModelDir: chooseFolder, tab: adPicks, controls: make(map[uintptr]uintptr), thumbs: newGalleryThumbs(), categories: aiCategories(), status: aiStatus()}
	studio = u
	u.names = make(map[string]string)
	for _, tags := range u.categories {
		for _, tag := range tags {
			u.names[strings.ToLower(studioTag(tag))] = tag
		}
	}
	u.fit()
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, name string, x, y, w, height int32) {
		u.controls[id] = formControl(h, "BUTTON", tr(name), 0x1000b, x, y, w, height, id)
	}
	combo := func(id uintptr, choices []string, x, y, w int32) {
		u.controls[id] = formCombo(h, x, y, w, choices, id)
	}
	edit := func(id uintptr, cue string, x, y, w int32, limit uintptr) {
		style, height := uintptr(0x810080), int32(29)
		if id == adCorrect || id == adManual {
			style, height = 0xa10044, 54
		}
		child := formControl(h, "EDIT", "", style, x, y, w, height, id)
		u.controls[id] = child
		send(child, 0xc5, limit, 0)
		send(child, 0x1501, 1, uintptr(unsafe.Pointer(wide(tr(cue)))))
	}
	for i, name := range studioNav {
		btn(adPicks+uintptr(i), name, 10, 74+int32(i)*41, 140, 36)
	}
	btn(adFullscreen, iqText("全屏 F11", "Full F11"), 54, 32, 101, 27)
	btn(adSetup, "打开模型管理", 341, 355, 184, 40)
	btn(adRefresh, "刷新", 608, 17, 80, 34)
	for i, s := range studioRotation[1:] {
		btn(adDaily+uintptr(i), s, 178+int32(i)*115, 66, 108, 36)
	}
	combo(adRank, append([]string{"更多筛选"}, studioRanks...), 524, 70, 164)
	combo(adAxis, studioAxes, 178, 70, 185)
	combo(adTag, nil, 375, 70, 313)
	u.setTags()
	edit(adText, "试试「85mm 人像」或「我喜欢但半年没看过的」", 245, 69, 344, 200)
	btn(adFind, "搜索", 598, 65, 90, 36)
	btn(adPrev, "‹", 178, 500, 51, 31)
	btn(adNext, "›", 637, 500, 51, 31)
	edit(adAlbumName, "虚拟相册名称", 245, 543, 184, 64)
	btn(adSave, "保存相册", 438, 539, 111, 36)
	btn(adSavePlay, "保存并轮换", 557, 539, 131, 36)
	for i, s := range []string{"找相似", "看原图", "非常喜欢", "减少此类推荐", "收藏", "设为壁纸"} {
		btn(adSimilar+uintptr(i), s, 724+int32(i%2)*123, 436+int32(i/2)*38, 115, 33)
	}
	btn(adNeutral, "偏好反馈 ▾", 724, 550, 115, 33)
	btn(adDislike, "不感兴趣", 847, 550, 115, 33)
	btn(adPersonalTaste, "个人审美", 794, 14, 164, 39)
	u.controls[adLearn] = formControl(h, "BUTTON", tr("自动学习"), 0x10003, 205, 435, 130, 32, adLearn)
	for i := 0; i < 3; i++ {
		edit(adFavPct+uintptr(i), "", 433+int32(119*i), 435, 83, 3)
	}
	btn(adApplyPct, "保存", 805, 431, 138, 37)
	btn(adReset, "重置偏好", 784, 495, 160, 40)
	btn(adTasteBrowse, "浏览猜你喜欢", 205, 495, 182, 40)
	combo(adRotation, studioRotation, 620, 139, 302)
	combo(adPair, studioPairs, 620, 300, 302)
	btn(adAlbums, "打开我的相册", 711, 475, 210, 40)
	combo(adEngine, visionModes, 318, 19, 230)
	btn(adDevice, "设备建议", 595, 90, 131, 36)
	btn(adDynamic, "保存动态相册", 450, 17, 147, 34)
	btn(adGetStandard, "一键安装标准包", 558, 15, 205, 38)
	btn(adStandard, "导入标准包", 773, 15, 169, 38)
	btn(adGetChinese, "在线安装", 595, 226, 131, 36)
	btn(adResources, "资源中心", 776, 513, 163, 34)
	btn(adCLIP, "管理 CLIP", 735, 90, 207, 36)
	btn(adNima, "导入组件", 735, 158, 106, 36)
	btn(adChinese, "导入组件", 735, 226, 106, 36)
	btn(adDropNima, "卸载", 848, 158, 94, 36)
	btn(adDropChinese, "卸载", 848, 226, 94, 36)
	btn(adStart, "开始分析", 205, 364, 142, 38)
	btn(adPause, "暂停", 357, 364, 119, 38)
	btn(adCancel, "取消任务", 486, 364, 142, 38)
	btn(adClear, "清理 AI 缓存", 770, 364, 170, 38)
	btn(adInspect, "详情", 882, 7, 81, 31)
	edit(adCorrect, "", 205, 362, 344, 4095)
	edit(adManual, "", 205, 462, 344, 4095)
	btn(adCorrectSave, "保存标签", 562, 370, 102, 36)
	btn(adManualSave, "保存标签", 562, 471, 102, 36)
	for i, s := range []string{"节能分析", "自动分析新增图片", "仅在空闲时运行", "电池供电时暂停", "全屏时暂停"} {
		id := adEco + uintptr(i)
		u.controls[id] = formControl(h, "BUTTON", tr(s), 0x10003, 207+int32(i%3)*242, 466+int32(i/3)*39, 238, 32, id)
	}
	u.rememberControls()
	u.setTab(tab)
}

func (u *studioUI) setTags() {
	axis := studioAxes[selected(u.controls[adAxis])]
	tags := u.categories[axis]
	names := make([]string, len(tags))
	for i, s := range tags {
		names[i] = studioTag(s)
	}
	setRawChoices(u.controls[adTag], names)
}
func (u *studioUI) tagQuery() {
	tags := u.categories[studioAxes[selected(u.controls[adAxis])]]
	if i := selected(u.controls[adTag]); i < len(tags) {
		mode, text := "search", tags[i]
		if selected(u.controls[adAxis]) == 6 && slices.Contains(studioModes[7:], text) {
			mode, text = text, ""
		}
		u.query(mode, text)
	}
}

func (u *studioUI) updateModels() {
	u.nextCheck = time.Now().Add(4 * time.Second)
	for i, k := range []string{"clip", "nima", "chinese"} {
		u.ready[i] = aiModelReady(k)
	}
}
func (u *studioUI) setOptions() {
	s := u.status
	for i, v := range []bool{s.Economy, s.Auto, s.IdleOnly, s.Battery, s.Fullscreen} {
		setTick(u.controls[adEco+uintptr(i)], v)
	}
	if s.Paused {
		setText(u.controls[adPause], tr("继续"))
	} else {
		setText(u.controls[adPause], tr("暂停"))
	}
	setSelection(u.controls[adEngine], visionMode())
	u.enable(adEngine, !s.Running)
	u.enable(adClear, !s.Running)
	start := "开始分析"
	if s.Background {
		start = "立即分析"
	}
	setText(u.controls[adStart], tr(start))
	u.enable(adStart, (!s.Running && !s.Paused) || s.Background)
	for _, id := range []uintptr{adStandard, adCLIP, adNima, adChinese, adGetStandard, adGetChinese} {
		u.enable(id, !s.Running)
	}
	u.enable(adPause, (s.Running && s.Total > 0) || s.Paused)
	u.enable(adCancel, s.Running || s.Paused)
	u.enable(adDropNima, u.ready[1] && !s.Running)
	u.enable(adDropChinese, u.ready[2] && !s.Running)
}
func (u *studioUI) layout() {
	u.positionControls()
	for id, h := range u.controls {
		var show bool
		switch {
		case id == adFullscreen:
			show = true
		case id == adDynamic:
			show = u.tab == adSearch && !u.editing
		case id == adDevice || id == adEngine:
			show = u.tab == adModels
		case id >= adLearn:
			show = u.tab == adTaste
		case id == adNeutral || id == adDislike:
			show = u.tab <= adSearch
		case id >= adGetStandard:
			show = u.tab == adModels
		case id == adSetup:
			show = false
		case id == adInspect:
			show = u.tab <= adSearch
		case id >= adCorrect:
			show = u.editing
		case u.editing:
			show = id <= adScoring || id >= adView && id <= adApply
		case id <= adScoring:
			show = true
		case id >= adDaily && id <= adRank:
			show = u.tab == adPicks
		case id == adAxis || id == adTag:
			show = u.tab == adTags
		case id == adText || id == adFind:
			show = u.tab == adSearch
		case id <= adApply:
			show = u.tab <= adSearch
		case id <= adTasteBrowse:
			show = u.tab == adTaste
		case id <= adAlbums:
			show = u.tab == adPlay
		default:
			show = u.tab == adModels
		}
		deskShow(h, show)
	}
	u.layoutPanels()
	u.syncSelection()
	if u.tab == adModels {
		u.setOptions()
	}
	u.redraw()
}
func (u *studioUI) redraw() {
	if studio == u {
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x81)
	}
}
func (u *studioUI) enable(id uintptr, enabled bool) {
	var flag uintptr
	if enabled {
		flag = 1
	}
	user.NewProc("EnableWindow").Call(u.controls[id], flag)
}

// Queue only visible images. A large query never retains off-screen pixels.
func (u *studioUI) requestThumbnails() {
	first := u.pick / u.pageSize() * u.pageSize()
	paths := make([]string, 0, u.pageSize())
	for i := first; i < min(first+u.pageSize(), len(u.cards)); i++ {
		paths = append(paths, studioThumb(u.cards[i]))
	}
	if u.thumbs.update(paths) {
		u.pollSoon()
	}
	u.thumbs.mu.Lock()
	for p := range u.thumbs.cache {
		if !u.thumbs.wanted[p] {
			delete(u.thumbs.cache, p)
		}
	}
	u.thumbs.mu.Unlock()
}
func (u *studioUI) syncSelection() {
	u.requestThumbnails()
	some := len(u.cards) > 0
	deskShow(u.controls[adSetup], u.tab <= adSearch && !some && u.incoming == nil && (u.tab != adSearch || u.mode != ""))
	u.enable(adDynamic, some && u.mode == "search" && u.incoming == nil)
	u.enable(adInspect, some)
	u.enable(adNeutral, some)
	u.enable(adDislike, some)
	if u.editing {
		setText(u.controls[adInspect], tr("返回"))
	} else {
		setText(u.controls[adInspect], tr("详情"))
	}
	for id := uintptr(adSave); id <= adApply; id++ {
		u.enable(id, some)
	}
	u.enable(adPrev, u.pick >= u.pageSize())
	u.enable(adNext, (u.pick/u.pageSize()+1)*u.pageSize() < len(u.cards))
	fav := "收藏"
	if some && pathIndex(prefs.Favorites, u.cards[u.pick].Item.Path) >= 0 {
		fav = "取消收藏"
	}
	setText(u.controls[adFav], tr(fav))
}
func (u *studioUI) selectCard(index int) {
	if len(u.cards) == 0 {
		return
	}
	u.pick = min(len(u.cards)-1, max(0, index))
	if u.incoming != nil {
		u.restorePath, u.restoreIndex = u.cards[u.pick].Item.Path, u.pick
	}
	u.notice = ""
	u.syncSelection()
	u.redraw()
}
func (u *studioUI) setTab(tab uintptr) {
	u.stopQuery()
	u.ratingDirty = false
	u.tab = tab
	u.editing = false
	u.notice = ""
	u.cards = nil
	u.pick = 0
	u.press = overviewPress{}
	u.mode, u.param = "", ""
	switch tab {
	case adPicks:
		setSelection(u.controls[adRank], 0)
		u.query("daily", "")
	case adTags:
		u.tagQuery()

	case adTaste:
		mix, off := portraitPolicy()
		setTick(u.controls[adLearn], !off)
		for i, x := range mix {
			setText(u.controls[adFavPct+uintptr(i)], fmt.Sprint(x))
		}
		u.profile = aiProfile()
		u.interests = nil
		for k := range u.profile {
			u.interests = append(u.interests, k)
		}
		sort.Slice(u.interests, func(i, j int) bool {
			a, b := u.interests[i], u.interests[j]
			if u.profile[a] == u.profile[b] {
				return a < b
			}
			return u.profile[a] > u.profile[b]
		})
	case adPlay:
		setSelection(u.controls[adRotation], 1+slices.Index(studioModes[:3], aiPlayingMode()))
		setSelection(u.controls[adPair], aiPairMode())
	case adModels:
		u.status = aiStatus()
		u.updateModels()
	}
	u.layout()
	if tab == adSearch {
		user.NewProc("SetFocus").Call(u.controls[adText])
	}
}
func (u *studioUI) stopQuery() {
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
	u.incoming = nil
}
func (u *studioUI) pollSoon() {
	if !u.poll && studio == u {
		u.poll = true
		user.NewProc("SetTimer").Call(u.h, studioTimer, 65, 0)
	}
}

// Never re-run search on each keystroke. Every request owns its return
// channel, so even a canceled native inference can't overwrite a newer view.
func (u *studioUI) query(mode, text string) {
	u.startQuery(mode, text, false)
}

func (u *studioUI) startQuery(mode, text string, keep bool) {
	u.stopQuery()
	u.restorePath, u.restoreIndex, u.ratingDirty = "", 0, false
	u.mode, u.param = mode, text
	if !keep {
		u.cards = nil
		u.pick = 0
		u.press = overviewPress{}
	}
	u.notice = ""
	u.syncSelection()
	ch := make(chan studioResult, 1)
	ctx, cancel := context.WithCancel(context.Background())
	u.incoming, u.cancel = ch, cancel
	deskShow(u.controls[adSetup], false)
	root := ""
	if mode == "portrait" && aiModelReady("clip") {
		dir := portraitRoot()
		if sample := portraitReference.Load(); sample == nil || sample.root != dir {
			root = dir
		}
	}
	go func() {
		if root != "" {
			var excluded map[string]bool
			if skip := aiExcluded.Load(); skip != nil {
				excluded = *skip
			}
			if _, err := portraitBuild(ctx, root, excluded, nil); err != nil {
				if ctx.Err() == nil {
					ch <- studioResult{nil, err}
				}
				return
			}
		}
		cards, err := u.find(ctx, mode, text)
		if ctx.Err() == nil {
			ch <- studioResult{cards, err}
		}
	}()
	u.pollSoon()
	u.redraw()
}

// Preserve the same photo across a re-sort, or stay near its old position
// when it no longer qualifies. Do not discard unsaved edits in the tag editor.
func (u *studioUI) refreshRatings() {
	path, index := "", u.pick
	if index >= 0 && index < len(u.cards) {
		path = u.cards[index].Item.Path
	}
	// Re-ranking can scan thousands of images. Keep the remaining picks
	// interactive, but never leave a vetoed photo in the grid meanwhile.
	keep := proactiveQuery(u.mode) && len(u.cards) != 0
	if keep {
		u.cards = slices.DeleteFunc(u.cards, func(c aiCard) bool { return skipRecommendation(c.digest) })
		u.pick = max(0, min(index, len(u.cards)-1))
	}
	u.startQuery(u.mode, u.param, keep)
	u.restorePath, u.restoreIndex = path, index
}

func (u *studioUI) ratingChanged(digest string) {
	if u.editing && len(u.cards) > 0 {
		u.ratingDirty = true
		card := &u.cards[u.pick]
		if r, ok := ratingSource(card.Item.Path); ok && r.Digest == digest {
			_, card.Rated = personalRating(digest)
			card.Score, card.Original = r.Score, r.Original
			card.Total, card.Selection = 0, ""
			if card.Rated {
				card.Personal, card.Preference = r.Score, r.Score
			} else {
				card.Personal = aiAffinity(card.Tags)
				card.Preference = card.Personal
			}
			card.Reason = "评分已更新，返回后重新排序"
		}
		u.redraw()
	} else {
		if proactiveQuery(u.mode) {
			for i := range u.cards {
				c := &u.cards[i]
				if c.digest == digest {
					if r, ok := personalRating(digest); ok {
						c.Rated, c.Score, c.Original = true, r.Score, r.Original
						c.Personal, c.Preference = r.Score, r.Score
					} else {
						c.Rated, c.Score = false, c.Original
						c.Personal = aiAffinity(c.Tags)
						c.Preference = c.Personal
					}
					c.Selection, c.Total = "", 0
				}
			}
		}
		u.refreshRatings()
	}
	if belowRecommendationFloor(digest) {
		u.notice = tr("个人评分低于 60 分，已退出主动推荐")
	}
}

func (u *studioUI) pollResults() {
	select {
	case vec := <-u.evidence:
		u.evidence = nil
		if u.editing && !privateMode() {
			u.evidenceVector = vec
			u.redraw()
		}
	default:
	}
	changed := u.thumbs.changed()
	// Keep the clicked card under the pointer between the two presses.
	if u.incoming != nil && u.press.path != "" {
		now, _, _ := kernel.NewProc("GetTickCount").Call()
		wait, _, _ := user.NewProc("GetDoubleClickTime").Call()
		if uint32(now)-u.press.tick <= uint32(wait) {
			if changed {
				u.redraw()
			}
			return
		}
	}
	select {
	case result := <-u.incoming:
		u.stopQuery()
		if result.err != nil {
			u.notice = galleryError(result.err)
		} else {
			u.cards = result.cards
			u.pick = 0
			if u.restorePath != "" && len(u.cards) > 0 {
				u.pick = slices.IndexFunc(u.cards, func(c aiCard) bool { return c.Item.Path == u.restorePath })
				if u.pick < 0 {
					u.pick = min(u.restoreIndex, len(u.cards)-1)
				}
			}
		}
		u.syncSelection()
		changed = true
	default:
	}
	if changed {
		u.redraw()
	}
	if u.incoming == nil && u.evidence == nil && !changed {
		u.thumbs.mu.Lock()
		quiet := len(u.thumbs.queue) == 0 && u.thumbs.loading == "" && !u.thumbs.dirty
		u.thumbs.mu.Unlock()
		if quiet {
			user.NewProc("KillTimer").Call(u.h, studioTimer)
			u.poll = false
		}
	}
}
func aiDeskTick() {
	u := studio
	if u == nil {
		return
	}
	if privateMode() {
		closeAIDesk()
		return
	}
	s := aiStatus()
	prior := u.ready
	if u.tab == adModels && time.Now().After(u.nextCheck) || s.Running != u.status.Running {
		u.updateModels()
	}
	if s == u.status && prior == u.ready {
		return
	}
	finished := u.status.Running && !s.Running && !s.Paused
	old := u.status
	u.status = s
	if u.tab == adModels {
		if old.Running != s.Running || old.Background != s.Background || old.Paused != s.Paused || old.Auto != s.Auto || old.Economy != s.Economy || old.IdleOnly != s.IdleOnly || old.Total != s.Total || prior != u.ready {
			u.setOptions()
		}
	} else if !finished {
		// Avoid repainting nine thumbnails for every index progress update.
		r := rect{10, 450, 150, 595}
		user.NewProc("InvalidateRect").Call(u.h, uintptr(unsafe.Pointer(&r)), 0)
		return
	}
	if finished && !u.editing && u.tab <= adSearch && u.incoming == nil && u.mode != "" {
		u.refreshRatings()
	}
	u.redraw()
}
func (u *studioUI) saveAlbum(play bool) error {
	name := editText(u.controls[adAlbumName])
	if name == "" {
		user.NewProc("SetFocus").Call(u.controls[adAlbumName])
		return errors.New(tr("请先输入虚拟相册名称。"))
	}
	paths := make([]string, len(u.cards))
	for i, c := range u.cards {
		paths[i] = c.Item.Path
	}
	if err := aiSaveAlbum(name, paths, play); err != nil {
		return err
	}
	u.notice = fmt.Sprintf(tr("已保存 %d 张图片到虚拟相册，原图位置未变。"), len(paths))
	if play {
		u.notice = fmt.Sprintf(tr("已设为轮换相册（%d 张），可在桌面总览切回目录。"), len(paths))
	}
	return nil
}

func (u *studioUI) action(id uintptr) error {
	if privateMode() {
		return nil
	}
	if id == adFullscreen {
		u.toggleFullscreen()
		return nil
	}
	if id >= adCurate && id <= adScoring {
		if vaultLocked() {
			return nil
		}
		u.mounting = id
		defer func() { u.mounting = 0 }()
		switch id {
		case adCurate:
			return openCuration()
		case adAssistant:
			return openAssistant95()
		case adScoring:
			return openTaste6()
		}
	}
	if id >= adPicks && id <= adModels {
		u.setTab(id)
		return nil
	}
	if id >= adDaily && id <= adExplore {
		setSelection(u.controls[adRank], 0)
		u.query(studioModes[id-adDaily], "")
		return nil
	}
	u.notice = ""
	switch id {
	case 2:
		if u.editing {
			u.editing = false
			u.layout()
			if u.ratingDirty {
				u.refreshRatings()
			}
			return nil
		}
		closeAIDesk()
	case adPersonalTaste:
		return command(idMyTaste)
	case adSample, adSampleDefault:
		dir := ""
		if id == adSample {
			var err error
			dir, err = chooseFolder(u.h, tr("人像样本目录"))
			if err != nil || dir == "" {
				return err
			}
		}
		if err := portraitFolder(dir); err != nil {
			return err
		}
		u.notice = tr("人像样本已更新，自动排除各级甄选目录。")
		u.redraw()
	case adLearn:
		mix, _ := portraitPolicy()
		return portraitSettings(mix, !ticked(u.controls[adLearn]))
	case adApplyPct:
		var mix [3]int
		for i := range mix {
			x, e := strconv.Atoi(editText(u.controls[adFavPct+uintptr(i)]))
			if e != nil {
				return errors.New(tr("请填写整数比例。"))
			}
			mix[i] = x
		}
		if err := portraitSettings(mix, !ticked(u.controls[adLearn])); err != nil {
			return err
		}
		u.notice = tr("已保存探索比例。")
	case adDevice:
		u.showDevice()
	case adEngine:
		if err := setVisionMode(selected(u.controls[id])); err != nil {
			u.setOptions()
			return err
		}
		u.notice = "已切换。仅启用已安装组件，原索引保留。"
	case adDynamic:
		return u.saveDynamic()
	case adResources:
		return openProductCenter()
	case adGetStandard, adGetChinese:
		kind := "standard"
		if id == adGetChinese {
			kind = "chinese"
		}
		if err := aiDownloadPack(kind); err != nil {
			return err
		}
		u.nextCheck = time.Time{}
		aiDeskTick()
	case adSetup:
		u.setTab(adModels)
	case adInspect:
		if len(u.cards) == 0 {
			return nil
		}
		u.editing = !u.editing
		if u.editing {
			if u.incoming != nil {
				u.stopQuery()
				u.ratingDirty = true
			}
			u.loadTagEditor()
		} else if u.ratingDirty {
			u.refreshRatings()
		}
		u.layout()
	case adCorrectSave, adManualSave:
		return u.saveTags(id == adCorrectSave)
	case adClear:
		if albumConfirm(u.h, tr("清除本地 AI 标签、评分和特征，并关闭自动分析？原图和手动标签会保留。")) && studio == u {
			if err := aiClearCache(); err != nil {
				return err
			}
			aiDeskTick()
		}
	case adRefresh:
		if u.mode != "" {
			u.query(u.mode, u.param)
		}
	case adAxis:
		u.setTags()
		u.tagQuery()
	case adTag:
		u.tagQuery()
	case adRank:
		if i := selected(u.controls[id]); i > 0 {
			u.query(studioModes[2+i], "")
		}
	case adFind, 1:
		if id == 1 {
			focus, _, _ := user.NewProc("GetFocus").Call()
			if focus == u.controls[adManual] {
				return u.saveTags(false)
			}
			if focus == u.controls[adCorrect] {
				return u.saveTags(true)
			}
			if focus == u.controls[adAlbumName] && len(u.cards) > 0 {
				return u.saveAlbum(false)
			}
		}
		if u.tab == adSearch {
			q := editText(u.controls[adText])
			if q == "" {
				return errors.New(tr("请输入关键词或图片描述。"))
			}
			u.query("search", u.tagKey(q))
		} else if len(u.cards) > 0 {
			return u.openPreview(catFullScreen())
		}
	case adPrev:
		u.selectCard((u.pick/u.pageSize() - 1) * u.pageSize())
	case adNext:
		u.selectCard((u.pick/u.pageSize() + 1) * u.pageSize())
	case adSave, adSavePlay:
		if len(u.cards) > 0 {
			return u.saveAlbum(id == adSavePlay)
		}
	case adSimilar, adView, adMore, adLess, adNeutral, adDislike, adFav, adApply:
		if len(u.cards) == 0 {
			return nil
		}
		path := u.cards[u.pick].Item.Path
		if vaultHidden(path) || !privacyLocalPath(path) {
			u.query(u.mode, u.param)
			return nil
		}
		switch id {
		case adSimilar:
			u.setTab(adSearch)
			setText(u.controls[adText], "")
			u.query("similar", path)
		case adView:
			return u.openPreview(catFullScreen())
		case adMore, adLess, adNeutral, adDislike:
			level := map[uintptr]int{adMore: 2, adLess: -1, adDislike: -2}[id]
			if id == adNeutral {
				var ok bool
				level, ok = feedbackMenu(u.h)
				if !ok || studio != u || privateMode() {
					return nil
				}
			}
			if err := recordFeedback(path, level); err != nil {
				return err
			}
			if level == feedbackNever {
				u.query(u.mode, u.param)
			}
			u.notice = tr("已更新偏好，下次推荐时生效。")
		case adFav:
			if err := markFavorite(path); err != nil {
				return err
			}
			u.syncSelection()
		case adApply:
			if !allowed(path) {
				return errors.New(tr("此图片不符合当前轮换筛选条件。"))
			}
			return singleScreen(flowSlot(), path)
		}
	case adReset:
		if albumConfirm(u.h, tr("重置所有审美档案？将清除档案、评分、训练、偏好、评测和人像参考数据。原图与收藏保留。")) && studio == u {
			if err := aiResetProfile(); err != nil {
				return err
			}
			u.setTab(adTaste)
		}
	case adTasteBrowse:
		u.tab = adPicks
		setSelection(u.controls[adRank], 0)
		u.layout()
		u.query("like", "")
	case adRotation:
		n := selected(u.controls[id])
		mode := ""
		if n > 0 {
			mode = studioModes[n-1]
		}
		if err := aiPlayMode(mode); err != nil {
			u.setTab(adPlay)
			return err
		}
		u.notice = tr("已更新播放偏好。")
	case adPair:
		if err := aiSetPair(selected(u.controls[id])); err != nil {
			u.setTab(adPlay)
			return err
		}
		u.notice = tr("已更新播放偏好。")
	case adAlbums:
		return openAlbums()
	case adCLIP:
		return openGalleryAI()
	case adStandard, adNima, adChinese:
		kind := "nima"
		if id == adChinese {
			kind = "chinese"
		}
		title := "选择包含模型文件的目录"
		if id == adStandard {
			kind = "standard"
			title = "选择解压后的标准包目录"
		}
		source, err := u.chooseModelDir(u.h, tr(title))
		if err != nil || source == "" || studio != u || privateMode() {
			return err
		}
		if err = aiInstall(kind, source); err != nil {
			return err
		}
		u.nextCheck = time.Time{}
		aiDeskTick()
	case adDropNima, adDropChinese:
		kind := "nima"
		if id == adDropChinese {
			kind = "chinese"
		}
		if albumConfirm(u.h, tr("卸载所选模型？原图会保留。")) && studio == u {
			if err := aiRemove(kind); err != nil {
				return err
			}
			u.updateModels()
			u.setOptions()
		}
	case adStart:
		if err := aiStart(); err != nil {
			return err
		}
		aiDeskTick()
	case adPause:
		aiPause(!u.status.Paused)
		aiDeskTick()
	case adCancel:
		aiCancel()
		aiDeskTick()
	case adEco, adAuto, adIdle, adBattery, adFull:
		s := u.status
		s.Economy = ticked(u.controls[adEco])
		s.Auto = ticked(u.controls[adAuto])
		s.IdleOnly = ticked(u.controls[adIdle])
		s.Battery = ticked(u.controls[adBattery])
		s.Fullscreen = ticked(u.controls[adFull])
		if id == adAuto && s.Auto && productMode() == 0 {
			u.setOptions()
			return errors.New(tr("极致节能仅支持手动分析，请先在资源中心切换模式。"))
		}
		if err := aiOptions(s); err != nil {
			u.setOptions()
			return err
		}
		u.status = aiStatus()
		u.setOptions()
	}
	return nil
}

func (u *studioUI) photoAt(p point) int {
	if u.tab > adSearch || len(u.cards) == 0 {
		return -1
	}
	if studioDetailPhoto.contains(point{p.X - u.dx, p.Y}) {
		return u.pick
	}
	if u.editing {
		return -1
	}
	for n := range u.pageSize() {
		i := u.pick/u.pageSize()*u.pageSize() + n
		if i >= len(u.cards) {
			break
		}
		if u.tileBounds(n).contains(p) {
			return i
		}
	}
	return -1
}

func (u *studioUI) click(client point, tick uint32, native bool) error {
	first := u.press
	u.press = overviewPress{}
	p := point{client.X + u.offset.X, client.Y + u.offset.Y}
	i := u.photoAt(p)
	if i < 0 {
		return nil
	}
	next := overviewPress{client, tick, i, u.cards[i].Item.Path}
	user.NewProc("SetFocus").Call(u.h)
	if i != u.pick {
		u.selectCard(i)
	}
	if first.matches(next, native) {
		return u.openPreview(clickScreen(u.h, client))
	}
	u.press = next
	return nil
}
func studioProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := studio
	if u != nil && h == u.h {
		var err error
		if msg == wmCommand || msg == 0x100 || msg == 0x20a || msg == 0x1f || msg == 0x204 || msg == 0x114 || msg == 0x115 || msg == 6 && w&0xffff == 0 {
			u.press = overviewPress{}
		}
		switch msg {
		case 0x24:
			if l != 0 {
				r := rect{Right: studioW, Bottom: studioH}
				user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), studioStyle, 0)
				m := *(**[5]point)(unsafe.Pointer(&l))
				m[3] = point{min(r.Right-r.Left, m[1].X), min(r.Bottom-r.Top, m[1].Y)}
				return 0
			}
		case wmSize:
			if w != 1 {
				u.resizeStudio()
			}
			return 0
		case wmDestroy:
			u.releaseBatch()
			user.NewProc("KillTimer").Call(h, studioTimer)
			u.stopQuery()
			u.evidenceWorkers.Wait()
			close(u.thumbs.stop)
			studio = nil
			return 0
		case wmPaint:
			u.paint()
			return 0
		case 0x14:
			return 1
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d != nil && d.Type == 4 {
				u.drawButton(*d)
				return 1
			}
		case wmTimer:
			if w == studioTimer {
				u.pollResults()
				return 0
			}
		case 0x87:
			return 0x85
		case 0x114, 0x115:
			u.scroll(msg == 0x115, w)
			return 0
		case 0x201, 0x203:
			tick, _, _ := user.NewProc("GetMessageTime").Call()
			err = u.click(point{int32(int16(l)), int32(int16(l >> 16))}, uint32(tick), msg == 0x203)
		case 0x20a:
			if u.tab <= adSearch && !u.editing {
				if int16(w>>16) < 0 && (u.pick/u.pageSize()+1)*u.pageSize() < len(u.cards) {
					err = u.action(adNext)
				} else if int16(w>>16) > 0 {
					err = u.action(adPrev)
				}
				return 0
			}
		case 0x100:
			if w == 27 {
				_ = u.action(2)
				return 0
			}
			if len(u.cards) > 0 && !u.editing {
				switch w {
				case 13:
					err = u.action(adView)
				case 37:
					u.selectCard(u.pick - 1)
				case 38:
					u.selectCard(u.pick - u.columns())
				case 39:
					u.selectCard(u.pick + 1)
				case 40:
					u.selectCard(u.pick + u.columns())
				case 33:
					u.selectCard(u.pick - u.pageSize())
				case 34:
					u.selectCard(u.pick + u.pageSize())
				}
			}
		case wmCommand:
			if w>>16 == 0 || w>>16 == 1 {
				err = u.action(w & 0xffff)
				u.redraw()
			}
		}
		if err != nil && studio == u {
			u.notice = galleryError(err)
			u.redraw()
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}

func (u *studioUI) subtitle() string {
	if u.incoming != nil {
		return tr("正在查找…")
	}
	if u.mode == "similar" {
		return tr("相似图片") + "  ·  " + filepath.Base(u.param)
	}
	if u.mode == "search" {
		return studioTag(u.param)
	}
	if i := slices.Index(studioModes, u.mode); i >= 3 {
		return tr(studioRanks[i-3])
	}
	if i := slices.Index(studioModes, u.mode); i >= 0 {
		return tr(studioRotation[i+1])
	}
	return ""
}
func studioTag(s string) string {
	if appearance.Language == 2 {
		if en := studioEnglishTags[s]; en != "" {
			return en
		}
	}
	return tr(s)
}
func studioTags(tags []string) string {
	t := make([]string, len(tags))
	for i, s := range tags {
		t[i] = studioTag(s)
	}
	return strings.Join(t, "   ·   ")
}

func (u *studioUI) tagKey(text string) string {
	if key := u.names[strings.ToLower(strings.TrimSpace(text))]; key != "" {
		return key
	}
	return text
}
func studioLabels(tags []string) string {
	names := make([]string, len(tags))
	for i, tag := range tags {
		names[i] = studioTag(tag)
	}
	return strings.Join(names, ", ")
}
func (u *studioUI) loadTagEditor() {
	c := u.cards[u.pick]
	u.evidenceVector = [512]int8{}
	u.evidence = nil
	if c.digest != "" && !aiPrivate.Load() && !vaultHidden(c.Item.Path) {
		ch := make(chan [512]int8, 1)
		u.evidence = ch
		u.evidenceWorkers.Add(1)
		go func(digest string) {
			defer u.evidenceWorkers.Done()
			v, _ := aiPickVector(digest)
			ch <- v
		}(c.digest)
		u.pollSoon()
	}
	setText(u.controls[adCorrect], studioLabels(c.Tags))
	setText(u.controls[adManual], strings.Join(c.Item.Tags, ", "))
}

func (u *studioUI) saveTags(automatic bool) error {
	if !u.editing || len(u.cards) == 0 {
		return nil
	}
	c := &u.cards[u.pick]
	path := c.Item.Path
	current, ok := catalogLookup(path)
	if !ok || current.Thumb != c.Item.Thumb || automatic && !slices.Equal(c.Tags, current.AutoTags) || !automatic && !slices.Equal(c.Item.Tags, current.Tags) {
		return errors.New(tr("图片已变化，请刷新后重试。"))
	}
	field := uintptr(adManual)
	save := catalogTags
	if automatic {
		field = adCorrect
		save = aiSetTags
	}
	tags := strings.FieldsFunc(editText(u.controls[field]), func(r rune) bool { return strings.ContainsRune("，,、;；\r\n", r) })
	if automatic {
		for i, t := range tags {
			tags[i] = u.tagKey(t)
		}
	}
	if err := save(path, tags); err != nil {
		return err
	}
	if item, ok := catalogLookup(path); ok {
		if automatic {
			c.Tags, c.Item.AutoTags = item.AutoTags, item.AutoTags
			tags = item.AutoTags
		} else {
			c.Item.Tags = item.Tags
			tags = item.Tags
		}
		if automatic {
			setText(u.controls[field], studioLabels(tags))
		} else {
			setText(u.controls[field], strings.Join(tags, ", "))
		}
	}
	u.notice = tr("已保存标签。")
	return nil
}

// Keep every action reachable on small desktops and at high Windows zoom.
// Native scroll bars move the child controls along with the painted page.
func (u *studioUI) fit() {
	var b rect
	user.NewProc("GetClientRect").Call(u.h, uintptr(unsafe.Pointer(&b)))
	if b.Right >= panelW && b.Bottom >= studioH {
		u.offset, u.limit = point{}, point{}
		user.NewProc("ShowScrollBar").Call(u.h, 3, 0)
		return
	}
	for axis, size := range []int{panelW, studioH} {
		n := b.Right
		if axis == 1 {
			n = b.Bottom
		}
		scroll := galleryScrollInfo{mask: 7 | 8, high: int32(size - 1), page: uint32(n)}
		scroll.size = uint32(unsafe.Sizeof(scroll))
		user.NewProc("SetScrollInfo").Call(u.h, uintptr(axis), uintptr(unsafe.Pointer(&scroll)), 1)
	}
	u.limit = point{max(0, panelW-b.Right), max(0, studioH-b.Bottom)}
}
func (u *studioUI) scroll(vertical bool, w uintptr) {
	old := u.offset
	axis, pos, end := uintptr(0), &u.offset.X, u.limit.X
	if vertical {
		axis, pos, end = 1, &u.offset.Y, u.limit.Y
	}
	switch w & 0xffff {
	case 0:
		*pos -= 40
	case 1:
		*pos += 40
	case 2, 6:
		*pos = 0
	case 3, 7:
		*pos = end
	case 4, 5:
		*pos = int32(w >> 16)
	default:
		return
	}
	*pos = min(end, max(0, *pos))
	if old == u.offset {
		return
	}
	user.NewProc("SetScrollPos").Call(u.h, axis, uintptr(*pos), 1)
	user.NewProc("ScrollWindow").Call(u.h, uintptr(old.X-u.offset.X), uintptr(old.Y-u.offset.Y), 0, 0)
	u.redraw()
}
