package desktop

import (
	"fmt"
	"time"
)

const (
	idRailToggle = 4630 + iota
	idPairNext
	idPairSettings
	idForYou
	idNavSearch
	idNavTaste
	idNavGroup
	idTasteReport = 13950
	idSpot        = 13951
	idTaste5      = 13952
	idOrganizer   = 13953
	idPeople      = 13954
	idModel6      = 13955
	idPickRules6  = 13956
	idPickReview6 = 13957
)

const (
	idRotationHub = 14761 + iota
	idVisionHub
	idCullHub
	idSpaces
	idMyTaste
	idPhotoMentor
	idAssets
	idOffline
	idWorkbench
)

var homeShortcuts = [...]deskLink{
	{idRotationHub, "轮换管理", "\ue895"}, {idVisionHub, "模型管理", "\ue721"}, {idCullHub, "选片", "\ue8b3"},
	{idDisplaySettings, "显示器设置", ""}, {idSpaces, "桌面空间", ""}, {idSafe, "安全壁纸", ""},
}

type navItem struct {
	id    uintptr
	label string
}

const (
	idProfiles95 = 27910 + iota
	idInbox95
	idStudy95
	idAssistant95
	idAssets95
)

// Keep persisted rail slot numbers. Each action belongs to one section.
// An empty title places everyday actions directly in the popup.
type navSection struct {
	title, en string
	items     []navItem
}

var navigation = map[int][]navSection{
	0: {{"", "", []navItem{{idOverview, "桌面总览"}, {idBrief20, "摄影日报"}, {idStart, "播放或暂停"}, {idNext, "下一张"}, {idPeek, "预览下一张"}, {idHomeFullscreen, "全屏浏览    F11"}, {idRotationHub, "轮换管理"}}},
		{"多屏与场景", "Displays and scenes", []navItem{{idDisplaySettings, "显示器设置"}, {idSpaces, "桌面空间"}, {idRules, "智能场景"}, {idMedia, "动态桌面"}, {idLANShare, "局域网同享"}}},
		{"播放记录", "Playback", []navItem{{idHistory, "播放历史"}, {idSceneHistory, "整组历史"}, {idCoverageLab, "轮换洞察"}}},
		{"作品欣赏", "Showcase", []navItem{{idSpot, "私人精选"}, {idJournal, "今日画报"}, {idArtGallery, "艺术画廊"}, {idMemoryRoom, "那年今日"}, {idSalon, "私人策展人"}}}},
	1: {{"", "", []navItem{{idLibrary, "我的图库"}, {idQuickSearch, "全局搜索    Ctrl+K"}, {idFavorites, "我的收藏"}, {idRecycle85, "拾景回收站"}}},
		{"搜索与分类", "Find and organize", []navItem{{idSmartShelf, "智能分类"}, {idSeries105, "摄影系列"}}},
		{"文件与版本", "Files and versions", []navItem{{idFileSync, "文件同步"}, {idAssets95, "文件与副本核对"}, {idAssets, "星级与色标"}, {idAsset105, "版本比较与关键词"}, {idMatch111, "照片匹配中心"}, {idOffline, "离线图库与 NAS"}}}},
	3: {{"", "", []navItem{{idCullHub, "选片"}, {idInbox95, "新片收件箱"}, {idCurate, "批量甄选"}, {idMyTaste, "个人审美"}, {idAIStudio, "智能分析"}}},
		{"摄影学习", "Photography", []navItem{{idPhotoStudio, "摄影工作台"}, {idRetouch, "人像精修"}}}},
	6: {{"", "", []navItem{{idLayout, "设置中心"}, {idPrivacyCenter, "隐私中心"}, {vaultMenuID, "应用锁与私密相册"}}},
		{"任务与维护", "Tasks and maintenance", []navItem{{idJobs, "任务中心"}, {idProductCenter, "资源中心"}, {idWorkbench, "产品维护"}, {idExtensions, "扩展与性能"}}},
		{"帮助与更新", "Help and updates", []navItem{{idHelp, "帮助与关于"}, {idAbout, "版本与更新"}}}},
}

func primarySlot(i int) bool { return len(navigation[i]) != 0 }
func actionAliases(id uintptr) string {
	switch id {
	case idLANShare:
		return "局域网共享 自动共享 共享壁纸 壁纸同步 开机共享 LAN"
	case idMasterPhoto:
		return "调整预览 试调"
	case idPhotoNotes:
		return "写笔记 我的摄影笔记"
	case idPhotoGrid:
		return "构图分析 裁剪"
	case idPhotoLight:
		return "光影分析"
	case idPhotoData:
		return "EXIF 焦距 快门 光圈 感光度 ISO 闪光"
	case idAlbums:
		return "我的相册 加入相册"
	case idScoreBrowser:
		return "AI 低分"
	case idLayout:
		return tr("轮换设置") + " 轮换设置"
	case hubSettings:
		return "导入配置 导出配置 恢复备份 便携模式 导出诊断"
	case idNavTaste:
		return "审美学习 推荐偏好 Weights"
	case idPersonalLab:
		return "个性化学习"
	case idTrain85:
		return "审美对练 审美训练营"
	case idSalonTaste:
		return "审美画像 2.0"
	case tpDNA:
		return "我的审美 DNA"
	case idMyTaste:
		return tr("私人审美") + " 私人审美"
	case idCurate:
		return tr("图片甄选") + " 图片甄选"
	case idPhotoStudio:
		return tr("看图") + " 看图"
	case idAssets95:
		return tr("数字资产中心") + " 数字资产中心"
	case idAssets:
		return tr("影像资产") + " 影像资产 XMP"
	case idCullHub:
		return "专业选片 摄影级选片"
	case idAIStudio:
		return "AI 中心 AI 工作台 AI Studio"
	case idVisionHub:
		return "视觉中心 Vision"
	case idModel6:
		return "审美模型 6.0"
	case idSceneHistory:
		return "本屏搭配与主体避让"
	case idOverview:
		return "首页"
	case idQuickSearch:
		return "搜索"
	case idPeople:
		return "人物"
	}
	return ""
}

func railWidth() int32 {
	if hideHomeRail() {
		return 0
	}
	if appearance.CompactRail {
		return 68
	}
	return 184
}
func moveHome(id uintptr, x, y, w, h int32) {
	user.NewProc("SetWindowPos").Call(controlID(id), 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 4|swpNoActivate)
}
func layoutHome() {
	hero.Left = railWidth() + 17
	hero.Right = board.Right - 21
	hero.Top = 112
	hero.Bottom = board.Bottom - 170 - min(int32(42), (board.Bottom-panelH)/6)
	if !showHomeShortcuts() {
		hero.Bottom += 48
	}
	if !showHomeQueue() {
		hero.Bottom = board.Bottom - 58
		if !showHomeShortcuts() {
			hero.Bottom = board.Bottom - 16
		}
	}
	positionSettings()
	moveHome(idHomeMode, hero.Left, 7, 159, 50)
	flowSetCaption(idHomeMode, homeModeLabel()+"  ▾")
	moveHome(idRailToggle, 12, board.Bottom-49, 42, 40)
	extra := int32(44)
	if hero.Right-hero.Left >= 860 {
		extra = 122
	}
	moveHome(idHomeFullscreen, hero.Right-86-extra, 15, extra-4, 38)
	moveHome(idFlowAdd, hero.Right-299-extra, 15, 115, 38)
	moveHome(idAppearance, hero.Right-175-extra, 15, 40, 38)
	moveHome(idFlowTheme, hero.Right-131-extra, 15, 40, 38)
	moveHome(idMini, hero.Right-86, 15, 40, 38)
	moveHome(idHide, hero.Right-40, 15, 40, 38)
	layoutBrief20(hero.Left+174, hero.Right-hero.Left-488-extra)
	layoutPhotoTools(flowPanels())
	appearance.Home.Rail.place(!hideHomeRail())
	deskShow(controlID(idRailToggle), !hideHomeRail())
	title := "折叠导航"
	if appearance.CompactRail {
		title = "展开导航"
	}
	flowSetCaption(idRailToggle, tr(title))
	width := hero.Right - hero.Left
	moveHome(idRotationSource, hero.Left, 64, width-137, 37)
	moveHome(idSourceAction, hero.Right-127, 64, 127, 37)
	for i := range flowQueueSize {
		a, b := int32(i)*(width+12)/flowQueueSize, int32(i+1)*(width+12)/flowQueueSize
		id := idFlowTile + uintptr(i)
		deskShow(controlID(id), !desk.settings && showHomeQueue())
		if showHomeQueue() {
			height := board.Bottom - hero.Bottom - 100
			if !showHomeShortcuts() {
				height += 48
			}
			moveHome(id, hero.Left+a, hero.Bottom+44, b-a-12, height)
		}
	}
	links := workspaceLinks105(appearance.Home.Space105)
	for i, slot := range appearance.Home.order() {
		id := homeShortcuts[slot].id
		deskShow(controlID(id), !desk.settings && showHomeShortcuts() && len(links) == 0)
		a, b := int32(i)*(width+12)/6, int32(i+1)*(width+12)/6
		moveHome(id, hero.Left+a, board.Bottom-47, b-a-12, 38)
		alt := uintptr(idWork105 + i)
		deskShow(controlID(alt), !desk.settings && showHomeShortcuts() && len(links) > 0)
		if len(links) > 0 {
			moveHome(alt, hero.Left+a, board.Bottom-47, b-a-12, 38)
			flowSetCaption(alt, tr(links[slot].label))
		}
	}
	for _, id := range []uintptr{idJournalCover, idPairNext} {
		moveHome(id, hero.Right-237, hero.Bottom+6, 105, 32)
	}
	for _, id := range []uintptr{idFlowLibrary, idPairSettings} {
		moveHome(id, hero.Right-124, hero.Bottom+6, 122, 32)
	}
	layoutTransport()
}

const deckHalf = 187

// Keep actions inside the selected panel, even with three unequal monitors.
func layoutPhotoTools(panels []rect) {
	if mainWindow == 0 || mini.active || flow.focus || desk.settings {
		return
	}
	for i, r := range panels {
		if flowPanelIndex(i) != desk.selected {
			continue
		}
		x, y := r.Right-210, r.Top+12
		// In narrow two/three-display views the selected photo may sit
		// directly under the monitor tabs or pager. Keep both clickable.
		if x < desk.monitorRight+8 {
			y += 46
		}
		if flow.toolOrigin == (point{x, y}) {
			return
		}
		flow.toolOrigin = point{x, y}
		moveHome(idHomeRate, x, y, 50, 40)
		moveHome(idHomeExif, x+56, y, 50, 40)
		moveHome(idPickStar, x+112, y, 40, 40)
		moveHome(idFlowFocus, x+158, y, 40, 40)
		return
	}
}
func layoutTransport() {
	mid, y := homeCenter(), hero.Bottom-51
	for i, id := range deckIDs {
		if id == idStart {
			moveHome(id, mid-27, y-27, 54, 54)
			continue
		}
		x := [...]int32{-150, -104, -58, 0, 58, 104, 150}[i]
		moveHome(id, mid+x-20, y-22, 40, 44)
	}
}
func layoutPairActions() {
	if mini.active || flow.focus {
		return
	}
	visible := !desk.settings && showHomeQueue()
	show := visible && flow.pair
	deskShow(controlID(idPairSettings), show)
	deskShow(controlID(idPairNext), show && !mirrorMode() && !panoramaActive())
	deskShow(controlID(idJournalCover), visible && !show)
	deskShow(controlID(idFlowLibrary), visible && !show)
}
func paintRail(dc uintptr) {
	if hideHomeRail() {
		return
	}
	divider := appearance.Home.Rail.divider()
	if appearance.CompactRail {
		drawBrand(dc, 14, 23)
	} else {
		drawBrand(dc, 19, 23)
		label(dc, rect{70, 13, 184, 47}, "拾景", desk.title, ink, 0)
		label(dc, rect{71, 44, 184, 67}, "WallpaperFlow", smallFont, glassText(), 0)
		label(dc, rect{26, divider + 3, 170, divider + 36}, tr("常用工具"), smallFont, glassText(), 0)
		label(dc, rect{61, board.Bottom - 49, 175, board.Bottom - 9}, "v"+productVersion, smallFont, glassText(), 0)
	}
	for _, y := range []int32{divider, board.Bottom - 58} {
		box(dc, rect{17, y, railWidth() - 17, y + 1}, glassLine(), glassLine(), 0)
	}
}
func drawNavButton(d drawItem) bool {
	id := uintptr(d.ID)
	if id != idRailToggle && (id < idNavGroup || id >= idNavGroup+uintptr(len(homeGroups))) {
		return false
	}
	glyph := "\ue76c"
	if id == idRailToggle {
		glyph = "\ue700"
	}
	glassButtonBase(d, flowRail())
	fg := glassText()
	if flowHot(d) {
		box(d.DC, d.Bounds, flowWash(), flowWash(), 10)
		fg = flowInk()
	}
	label(d.DC, d.Bounds, glyph, desk.symbol, fg, 1)
	return true
}

func homePopup(button uintptr, slot int) uintptr {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, section := range navigation[slot] {
		target := menu
		if section.title != "" {
			if i == 1 {
				menuItem(menu, 0, "", 0x800)
			}
			target, _, _ = user.NewProc("CreatePopupMenu").Call()
			if target == 0 {
				continue
			}
			menuItem(menu, target, iqText(section.title, section.en), 0x10)
		}
		for _, item := range section.items {
			menuItem(target, item.id, item.label, 0)
		}
	}
	return trackNavMenu(button, menu)
}

func navPopup(button uintptr, items []navItem, checked map[uintptr]bool) uintptr {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for _, item := range items {
		var flags uintptr
		if item.id == 0 {
			flags = 0x800
		}
		if item.id == sourceMenuInfo {
			flags = 3
		}
		if checked[item.id] {
			flags |= 8
		}
		menuItem(menu, item.id, item.label, flags)
	}
	return trackNavMenu(button, menu)
}
func trackNavMenu(button, menu uintptr) uintptr {
	bounds := windowBounds(controlID(button))
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(bounds.Left), uintptr(bounds.Bottom), 0, mainWindow, 0)
	return id
}
func saveHome(a appearanceSettings) error {
	pending := a
	var stored appearanceSettings
	if readJSON("appearance.json", &stored) == nil {
		pending.Language = stored.Language
	}
	if err := atomicJSON(dataPath("appearance.json"), pending); err != nil {
		return err
	}
	appearance = a
	glass.clear()
	showDeskPage(desk.settings)
	repaintTheme()
	return nil
}
func navCommand(id uintptr) (bool, error) {
	if handled, e := workspaceAction105(id); handled {
		return true, e
	}
	switch id {
	case idAsset105:
		return true, openAssets105()
	case idShoot110:
		return true, openShoot110()
	case idMatch111:
		return true, openMatch111()
	case idJourney110:
		return true, openJourney110()
	case idMentor105:
		return true, openMentor105()
	case idTaste105:
		return true, openLearning105()
	case idSeries105:
		return true, openSeries105("")
	case idDirector105:
		return true, openDirector105()
	case idProfiles95:
		return true, openProfiles95()
	case idInbox95:
		return true, openInbox95()
	case idStudy95:
		return true, openStudy95()
	case idAssistant95:
		return true, openAssistant95()
	case idAssets95:
		return true, openAssets95()
	case idBrief20, idBriefCloud20, idBriefInbox20, idBriefPicks20, idBriefShoot20, idBriefTaste20:
		return true, openBriefLink20(id)
	case idHomeMode:
		return true, homeModeMenu()
	case idSalon, idSalonTaste:
		return true, openSalon(int(id - idSalon))
	case idSpaces, idMyTaste, idPhotoMentor, idAssets, idOffline, idWorkbench:
		if privateMode() || vaultLocked() {
			return true, nil
		}
		switch id {
		case idMyTaste:
			return true, openTastePortrait()
		case idPhotoMentor:
			return true, openPhotoMentor()
		case idAssets:
			return true, openAssetCenter()
		default:
			return true, openSpaces(id)
		}
	case idRotationHub, idVisionHub, idCullHub:
		if privateMode() || vaultLocked() {
			return true, nil
		}
		if needsSetup {
			return true, openHub(idWelcome)
		}
		if id == idRotationHub {
			return true, openRotationDashboard(mainWindow)
		}
		if id == idVisionHub {
			return true, openVisionCenter()
		}
		return true, openCullingStudio()
	case idRotationSource, idSourceAction:
		return true, sourceCommand(id)
	case hub18, psInspire, psGrowth, idPhotoStudio, idPhotoGrid, idPhotoLight, idPhotoData, idPhotoProfile, idPhotoNotes, idPhotoDiff, idPhotoPlan, idPhotoGear, idPhotoSim, idPhotoChat, idPhotoDaily:
		return true, openPhotoStudio("", id)
	case idDesktop85:
		return true, experienceCommand(idSceneHistory)
	case idClean85:
		return true, openScoreCleanup()
	case idRecycle85:
		return true, openScoreRecycle()
	case tpLab:
		return true, openTasteLab()
	case tpDNA:
		return true, openDNA()
	case tpPortrait:
		if err := openTaste(); err != nil {
			return true, err
		}
		if v := tasteView; v != nil && !privateMode() && vaultGalleryAllowed() {
			setSelection(v.scope, 1)
			return true, v.action(trainScope)
		}
		return true, nil
	case idTrain85:
		return true, openTastePairs85()
	case idPhoto85:
		return true, openPhotoCompare85()
	case tpMine:
		return true, openScoreView(prefs.ScoreGate.Minimum, viewMyRatings)
	case idScoreBrowser:
		return true, openScoreBrowser(prefs.ScoreGate.Minimum)
	case idPeople:
		return true, openPeople(false)
	case idModel6:
		return true, openTaste6()
	case idPickRules6:
		return true, openPickRules()
	case idPickReview6:
		return true, openPickReview()
	case idSpot:
		return true, openSpot()
	case idTaste5:
		return true, openTaste5("")
	case idRetouch:
		return true, openRetouch()
	case idLANShare:
		return true, openLANShare()
	case idFileSync:
		return true, openFileSync()
	case idOrganizer:
		return true, openOrganizer()
	}
	if id == idTasteReport {
		return true, openReport()
	}
	if id == idQuickSearch {
		return true, openQuickSearch()
	}
	if id >= idNavGroup && id < idNavGroup+uintptr(len(homeGroups)) {
		if id == idNavGroup+1 || id == idNavGroup+3 {
			return true, photoUI.show(map[uintptr]uintptr{idNavGroup + 1: idLibrary, idNavGroup + 3: idCullHub}[id], true)
		}
		if picked := homePopup(id, int(id-idNavGroup)); picked != 0 {
			return true, command(picked)
		}
		return true, nil
	}
	switch id {
	case idRailToggle:
		a := appearance
		a.CompactRail = !a.CompactRail
		return true, saveHome(a)
	case idPairNext:
		if privateMode() || !flow.pair || panoramaActive() || mirrorMode() {
			return true, nil
		}
		return true, singleScreen(desk.selected, "")
	case idPairSettings:
		return true, pairPopup()
	case idForYou, idNavSearch, idNavTaste:
		if privateMode() || needsSetup {
			return true, command(idAIStudio)
		}
		if id == idNavTaste {
			return true, openAnalysisTab(adTaste)
		}
		if id == idNavSearch {
			return true, openAnalysisTab(adSearch)
		}
		if e := openAnalysisTab(adPicks); e != nil {
			return true, e
		}
		if studio != nil && !studio.editing && !studio.ratingDirty {
			return true, studio.action(adLike)
		}
		return true, nil
	}
	return false, nil
}
func pairPopup() error {
	items := []navItem{{idDirector105, "桌面导演"}, {1, "等分"}, {2, "突出选中屏幕"}, {3, "按显示器比例"}, {0, ""}}
	checked := map[uintptr]bool{uintptr(1 + appearance.PanelRatio): true}
	if !privateMode() && !mirrorMode() && !panoramaActive() {
		items = append(items, navItem{4, "收藏当前多屏组合"}, navItem{5, "恢复收藏组合…"}, navItem{6, "移除收藏组合…"}, navItem{0, ""})
		for i, name := range studioPairs {
			items = append(items, navItem{uintptr(10 + i), name})
		}
		checked[uintptr(10+aiPairMode())] = true
	}
	action := navPopup(idPairSettings, items, checked)
	if !privateMode() && !vaultLocked() {
		switch action {
		case idDirector105:
			return openDirector105()
		case 4:
			if e := savePairScene(); e != nil {
				return e
			}
			trayNotice("拾景", "已收藏当前多屏组合，可在搭配策略中恢复。")
			return nil
		case 5, 6:
			return restorePairMenu(action == 6)
		}
	}
	if action >= 10 && !privateMode() && !vaultLocked() {
		return aiSetPair(int(action) - 10)
	}
	if action >= 1 && action <= 3 {
		a := appearance
		a.PanelRatio = int(action) - 1
		return saveHome(a)
	}
	return nil
}
func pairCaption() string {
	if privateMode() || mirrorMode() || panoramaActive() {
		return tr("调整比例")
	}
	mode := aiPairMode()
	desc := tr("色彩和谐")
	if mode > 0 && mode < len(studioPairs) {
		desc = tr(studioPairs[mode])
	}
	score := "—"
	if n, ok := currentPairScore(); ok {
		score = fmt.Sprint(n)
	}
	return tr("搭配分") + "  " + score + "    ·    " + desc
}

var deckIDs = []uintptr{idFlowExclude, idFlowLock, idPrev, idStart, idNext, idPeek, idFlowDelete}

func setDeckHidden(hidden bool) {
	if flow.hidden == hidden || desk.settings || flow.focus || mini.active {
		return
	}
	flow.hidden = hidden
	for _, id := range deckIDs {
		deskShow(controlID(id), !hidden)
	}
	user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x81)
}
func hideDeckIfIdle() {
	if !rotating() {
		setDeckHidden(false)
		return
	}
	if flow.hidden || desk.settings || flow.focus || time.Since(flow.lastMove) < 3*time.Second || len(desk.previews[0].pixels) == 0 {
		return
	}
	focus, _, _ := user.NewProc("GetFocus").Call()
	for _, id := range deckIDs {
		h := controlID(id)
		// Respect keyboard focus cues. Mouse-activated buttons also get
		// focus, but should not pin the deck after the pointer leaves.
		if flow.hot == h || focus == h && send(h, 0x129, 0, 0)&1 == 0 {
			return
		}
	}
	setDeckHidden(true)
}
func init() {
	for zh, en := range map[string]string{"首页": "Home", "摄影": "Photography", "AI 中心": "AI center", "早上好": "Morning", "下午好": "Afternoon", "晚上好": "Evening", "搜索照片或描述画面": "Find by description", "沉浸 · 跟随壁纸": "Immersive · wallpaper", "极简": "Minimal", "常用工具": "Quick access", "折叠导航": "Collapse sidebar", "展开导航": "Expand sidebar", "桌面": "Desktop", "发现": "Discover", "图库": "Library", "工具": "Tools", "设置": "Settings", "播放或暂停": "Play or pause", "审美学习": "Taste learning"} {
		english[zh] = en
	}
}

func init() {
	english["文件与副本核对"] = "Files and copies"
	english["星级与色标"] = "Stars and color labels"
	english["拾景 · 星级与色标"] = "WallpaperFlow · Stars and color labels"
}
func init() {
	english["个人审美"] = "Personal taste"
	english["批量甄选"] = "Batch picks"
}
