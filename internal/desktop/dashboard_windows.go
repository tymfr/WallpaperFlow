package desktop

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"time"
	"unsafe"
)

const (
	idOverview = 4100 + iota
	idFavorites
	idAlbums
	idHistory
	idDedup
	idJobs
	idLayout
	idHelp
	idPickStar
	idAppearance
	idAbout
	idWelcome
	idDisplaySettings
	idMedia
	idPrevScreen
	idMoreScreen
	idDeskScreen
)

const settingsButton = 30170

var settingsLinks = []navItem{{idOptions, "偏好设置"}, {idAdvanced, "快捷键"}, {idAppearance, "外观与语言"}, {hubSettings, "数据与恢复"}}
var settingsButtons = append([]navItem{{idRotationHub, "轮换管理"}, {idDisplaySettings, "显示器设置"}, {idLANShare, "局域网同享"}}, settingsLinks...)

const idAIStudio = 4750
const idArtGallery = 4782

const rail = 0x0b1019

type deskLink struct {
	id         uintptr
	name, icon string
}

var deskLinks = []deskLink{
	{idOverview, "桌面", "\ue80f"},
	{idLibrary, "图库", "\ueb9f"},
	{idJournal, "发现", "\ue774"},
	{idAIStudio, "选片", "\ue945"},
	{idPhotoStudio, "摄影", "\ue722"},
	{idHomeDesktop, "桌面", "\ue7f4"},
	{idLayout, "设置", "\ue713"},
	{idCurate, "批量甄选", "\ue71c"},
	{idJobs, "任务中心", "\ue9d5"},
	{idProductCenter, "资源中心", "\ue9d9"},
	{idPrivacyCenter, "隐私中心", "\ue72e"},
}

// Map presentation order to stable menu IDs. Tools remain in Home.
var homeGroups = [...]int{0, 1, 2, 3, 4, 5, 6}

const idHomeDesktop = 22358

type deskPreview struct {
	shaded     []byte
	protected  bool
	file       string
	w, h       int32
	pixels     []byte
	ready      <-chan photoPreview
	mist       []byte
	tone       uintptr
	failed     bool
	waiting    bool
	old, blend []byte
	since      time.Time
}

type photoPreview struct {
	image, mist []byte
	protected   bool
}

func previewPixels(file string, w, h int32, backdrop bool) photoPreview {
	img, err := renderOpen(file, true)
	if err != nil {
		return photoPreview{}
	}
	defer img.close()
	size := renderSize{int(w), int(h)}
	var data []byte
	if backdrop {
		data, _ = displayPixels(img, size, "portrait-blur", file)
	} else {
		data, _ = displayPixels(img, size, "portrait-blur")
	}
	p := photoPreview{image: data, protected: img.size.h >= img.size.w}
	if backdrop && len(data) > 0 {
		size := renderSize{glassWidth, glassHeight}
		crop, _ := renderLayout(img.size, size, "fill")
		p.mist, _ = renderSample(img, crop, size)
		if len(p.mist) == glassBytes {
			renderSoften(p.mist, size)
		}
	}
	return p
}

// A freshly imported library may take a while to generate thumbnails.
// Decode the large preview and visible thumbnails off the message thread.
var flowDecoders = make(chan struct{}, 2)

func originalPreview(file string, w, h int32, backdrop bool) <-chan photoPreview {
	select {
	case flowDecoders <- struct{}{}:
	default:
		return nil
	}
	result := make(chan photoPreview, 1)
	go func() {
		defer close(result)
		defer func() { <-flowDecoders }()
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		token, err := initGraphics()
		if err != nil {
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		result <- previewPixels(file, w, h, backdrop)
	}()
	return result
}

var desk struct {
	actionTips                          buttonTips
	settings                            bool
	title, number, symbol, exposureFont uintptr
	overview, setup                     []uintptr
	cards                               [3]uintptr
	previews                            [3]deskPreview
	offset, count, selected             int
	monitorRight                        int32
	tick                                time.Time
	stats                               struct {
		Date   string
		Played int
	}
}

func initDeskStyle(makeFont func(int32, uintptr) uintptr) {
	desk.title = makeFont(20, 650)
	desk.number = makeFont(22, 600)
	desk.exposureFont = makeFont(12, 400)
	name := wide("Segoe MDL2 Assets")
	h := int32(-18)
	desk.symbol, _, _ = gdi.NewProc("CreateFontW").Call(uintptr(h), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(name)))
}
func freeDeskStyle() {
	for _, h := range []uintptr{desk.title, desk.number, desk.symbol, desk.exposureFont} {
		gdi.NewProc("DeleteObject").Call(h)
	}
	flowReset()
}
func buildDashboard(button func(uintptr, string, int32, int32, int32, int32) uintptr) {
	flowReset()
	board = homeClient()
	desk.settings = false
	desk.offset = 0
	desk.selected = 0
	desk.count = 0
	desk.overview = nil
	desk.setup = nil
	button(idPeopleTop105, tr("人物相册"), 12, 158, 160, 38)
	button(idRailToggle, tr("折叠导航"), 12, 601, 42, 40)
	for i, n := range deskLinks {
		button(n.id, tr(n.name), 12, 80, 160, 40)
		if i < len(homeGroups) {
			button(idNavGroup+uintptr(homeGroups[i]), tr(n.name)+" ›", 139, 80, 34, 40)
		}
	}
	for _, link := range extraTools {
		button(link.id, tr(link.name), 12, 80, 160, 40)
	}
	button(idMini, tr("迷你视图"), 853, 14, 38, 38)
	button(idHide, tr("隐藏到托盘"), 899, 14, 38, 38)
	for i := range desk.cards {
		desk.cards[i] = button(idDeskScreen+uintptr(i), fmt.Sprintf(tr("显示器 %d"), i+1), 206, 14, 100, 38)
	}
	home := func(id uintptr, s string, x, y, w, h int32) uintptr {
		child := button(id, tr(s), x, y, w, h)
		desk.overview = append(desk.overview, child)
		return child
	}
	home(idHomeMode, "首页布局", 201, 8, 159, 49)
	for i, title := range briefLinks20 {
		home(idBrief20+uintptr(i), title, 0, 0, 40, 38)
	}
	home(idRotationSource, "轮换来源", 201, 59, 601, 37)
	home(idSourceAction, "管理目录", 812, 59, 127, 37)
	home(idAskLibrary, "全局搜索    Ctrl+K", 415, 14, 226, 38)
	home(idFlowAdd, "添加照片", 685, 14, 112, 38)
	home(idAppearance, "外观与语言", 761, 14, 38, 38)
	home(idHomeFullscreen, "全屏浏览    F11", 805, 14, 40, 38)
	home(idFlowTheme, "切换明暗主题", 805, 14, 38, 38)
	desk.actionTips = newButtonTips()
	desk.actionTips.update(home(idFlowExclude, "排除", 399, 366, 40, 44))
	desk.actionTips.update(home(idFlowDelete, "删除", 699, 366, 40, 44))
	home(idFlowLock, "锁定此屏", 445, 366, 40, 44)
	prevBtn = home(idPrev, "上一张", 491, 366, 40, 44)
	startBtn = home(idStart, "开始轮换", 542, 361, 54, 54)
	nextBtn = home(idNext, "下一张", 607, 366, 40, 44)
	home(idPeek, "预览下一张", 653, 366, 40, 44)
	desk.actionTips.update(home(idHomeRate, "快速评分", 0, 0, 50, 40))
	desk.actionTips.update(home(idHomeExif, "拍摄参数", 0, 0, 50, 40))
	home(idPickStar, "收藏此屏", 836, hero.Top+15, 40, 40)
	home(idFlowFocus, "沉浸查看", 882, hero.Top+15, 40, 40)
	home(idJournalCover, "今日画报", 702, 440, 105, 32)
	home(idFlowLibrary, "查看图库", 815, 440, 122, 32)
	home(idPairNext, "只换此屏", 702, 440, 105, 32)
	home(idPairSettings, "搭配策略", 815, 440, 122, 32)
	for i := range flowQueueSize {
		h := home(idFlowTile+uintptr(i), "等待壁纸", 201+int32(i)*150, 478, 138, 68)
		user.NewProc("EnableWindow").Call(h, 0)
	}
	for i := range 6 {
		home(idWork105+uintptr(i), "", 201, 554, 113, 38)
	}
	for i, entry := range homeShortcuts {
		home(entry.id, entry.name, 201+int32(i)*125, 554, 113, 38)
	}
	button(idFlowPair, tr("多屏同览"), 520, 14, 105, 38)
	button(idPrevScreen, "‹", 604, 14, 32, 38)
	button(idMoreScreen, "›", 640, 14, 32, 38)
	setup := func(id uintptr, s string, x, y, w, h int32) {
		desk.setup = append(desk.setup, button(id, tr(s), x, y, w, h))
	}
	setup(idBrowse, "＋ 添加文件夹", 651, 105, 154, 36)
	setup(idRemove, "移除", 818, 105, 90, 36)
	folderList = control("LISTBOX", "", 0x10000|0x200000|0x150, 238, 155, 668, 125, idFolders)
	send(folderList, 0x1a0, 0, 41)
	timeEdit = control("EDIT", strconv.Itoa(current.Minutes), 0x10000|0x2000|0x81, 379, 342, 55, 23, 0)
	send(timeEdit, 0xc5, 4, 0)
	desk.setup = append(desk.setup, folderList, timeEdit)
	setup(idAuto, "开机自启动", 746, 334, 162, 38)
	setup(idDifferent, "每屏不同", 236, 395, 162, 38)
	setup(idIndependent, "虚拟桌面独立", 746, 395, 162, 38)
	setup(idPreview, "预览屏保", 630, 458, 128, 36)
	setup(idInstall, "安装屏保", 771, 458, 137, 36)
	setup(idWelcome, "初始向导", 646, 22, 148, 38)
	for i, item := range settingsButtons {
		setup(settingsButton+uintptr(i), item.label, 220, 140+int32(i)*50, 184, 45)
	}
	setup(idSettingsBack, iqText("‹  常规设置", "‹  General"), 774, 544, 158, 38)
	setup(idSave, "保存设置", 774, 544, 158, 38)
	refillFolders(0)
	rememberSetupBounds()
	showDeskPage(false)
}

func deskShow(h uintptr, on bool) {
	if h == 0 {
		return
	}
	var flag uintptr
	if on {
		flag = 4
	}
	user.NewProc("ShowWindow").Call(h, flag)
}
func showDeskPage(settings bool) {
	photoUI.hide()
	if flow.focus {
		flowFocus(false)
	}
	if !settings {
		closeSettingsPane()
	}
	desk.settings = settings
	if mini.active {
		return
	}
	showSettingsControls()
	for _, h := range desk.overview {
		deskShow(h, !settings)
	}
	flow.hidden = false
	flow.lastMove = time.Now()
	layoutHome()
	desk.count = 0
	layoutMonitors()
	if mainWindow != 0 {
		user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x85)
	}
}
func layoutMonitors() {
	if mini.active || flow.focus {
		return
	}
	n := max(1, len(displays.screens))
	if desk.count == n {
		return
	}
	desk.count = n
	desk.offset = min(desk.offset, (n-1)/3*3)
	desk.selected = min(n-1, max(desk.offset, min(desk.offset+2, desk.selected)))
	for _, id := range []uintptr{idPrevScreen, idMoreScreen} {
		deskShow(controlID(id), n > 3 && !desk.settings)
	}
	k := min(n-desk.offset, 3)
	if n < 2 {
		flow.pair = false
	}
	w := int32(101)
	y := hero.Top + 13
	if n > 3 {
		w = 92
	}
	pair := controlID(idFlowPair)
	xPair := hero.Left + 14 + int32(k)*(w+4)
	deskShow(pair, k > 1 && !desk.settings)
	if k <= 1 {
		flow.pair = false
	}
	if n == 2 {
		setText(pair, tr("双屏同览"))
	} else {
		setText(pair, tr("多屏同览"))
	}
	user.NewProc("SetWindowPos").Call(pair, 0, uintptr(xPair), uintptr(y), 105, 38, 4|swpNoActivate)
	for i, h := range desk.cards {
		if i >= k || desk.settings {
			deskShow(h, false)
			continue
		}
		x := hero.Left + 14 + int32(i)*(w+4)
		user.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(y), uintptr(w), 38, 4|swpNoActivate|swpShow)
		setText(h, fmt.Sprintf(tr("显示器 %d"), desk.offset+i+1))
	}
	moveHome(idPrevScreen, xPair+110, y, 36, 38)
	moveHome(idMoreScreen, xPair+150, y, 36, 38)
	desk.monitorRight = xPair
	if k > 1 {
		desk.monitorRight = xPair + 105
	}
	if n > 3 {
		desk.monitorRight = xPair + 186
	}
	layoutPhotoTools(flowPanels())
	layoutPairActions()
}
func deskDialog(child uintptr) uintptr {
	if lanForm.h != 0 && belongs(lanForm.h, child) {
		return lanForm.h
	}
	if endpointUI != nil && belongs(endpointUI.h, child) {
		return endpointUI.h
	}
	if syncUI != nil && belongs(syncUI.h, child) {
		return syncUI.h
	}
	for _, h := range v5Windows() {
		if h != 0 && belongs(h, child) {
			return h
		}
	}
	for _, h := range []uintptr{reportUI105.h, dirUI105.h, profile95.h, inbox95.h, brief20.h, assetsWindow95(), assistantWindow95(), spaceWindow(), tastePortraitWindow(), assetCenterWindow(), scoreWindow(), dashboardRotation.h, cullingWindow(), photoStudioWindow(), photoCoachWindow(), journalWindow(), productCenterWindow(), spotWindow(), peopleWindow(), taste6Window(), pickRulesWindow(), pickReviewWindow(), taste5Window(), organizerWindow(), tasteWindow(), reportWindow(), tasteLabWindow(), dnaWindow(), healthWindow(), privacyCenterWindow(), vaultWindow(), sensitiveWindow(), artGalleryWindow(), sceneDialogWindow()} {
		if h != 0 && belongs(h, child) {
			return h
		}
	}
	for _, h := range []uintptr{hub.window, jobsUI.window, albumsUI.window, duplicatesUI.window, releaseWindow, mediaWindow, galleryAI.window, aiDeskWindow()} {
		if h != 0 && belongs(h, child) {
			return h
		}
	}
	return 0
}

func deskCommand(id uintptr) (bool, error) {
	if id >= settingsButton && id < settingsButton+uintptr(len(settingsButtons)) {
		return true, openSettingsPage(settingsButtons[id-settingsButton].id)
	}
	if id == idSettingsBack {
		return true, openSettingsPage(0)
	}
	if desk.settings && !mini.active && pane.opening == 0 && settingsMenuID(id) != 0 {
		return true, openSettingsPage(id)
	}
	if handled, err := flowCommand(id); handled {
		return true, err
	}
	if privateMode() {
		switch id {
		case idFavorites, idHistory, idAlbums, idDedup, idJobs, idPickStar, idDisplaySettings, idWelcome, hubSettings:
			return true, nil
		}
	}
	switch id {
	case idJournal, idJournalCover:
		return true, openJournal()
	case idHomeDesktop:
		return true, openSpaces(idSpaces)
	case idProductCenter:
		return true, openProductCenter()
	case idPrivacyCenter:
		return true, openPrivacyCenter()
	case idArtGallery:
		return true, openArtGallery()
	case idAIStudio:
		return true, openAIDesk()
	case idOverview, idLayout:
		showDeskPage(id == idLayout)
	case idHelp, idAppearance, idWelcome, idDisplaySettings, hubSettings:
		return true, openHub(id)
	case idAbout:
		return true, openRelease()
	case idMedia:
		return true, openMedia()
	case idAlbums:
		return true, openAlbums()
	case idDedup:
		return true, openDuplicates()
	case idJobs:
		return true, openJobs()
	case idHistory, idFavorites, idLibrary:
		return true, openLibrarySection(map[uintptr]int{idHistory: 1, idLibrary: 2, idFavorites: 3}[id])
	case idDeskScreen, idDeskScreen + 1, idDeskScreen + 2:
		flow.pair = false
		desk.selected = desk.offset + int(id-idDeskScreen)
		layoutPairActions()
		if mainWindow != 0 {
			user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x81)
		}
	case idPrevScreen, idMoreScreen:
		if id == idMoreScreen {
			desk.offset += 3
			if desk.offset >= desk.count {
				desk.offset = 0
			}
		} else {
			desk.offset -= 3
			if desk.offset < 0 {
				desk.offset = (desk.count - 1) / 3 * 3
			}
		}
		desk.count = 0
		layoutMonitors()
		refreshPanel()
	case idPickStar:
		path, targetErr := selectedPreviewPath(desk.selected)
		if targetErr != nil {
			return true, targetErr
		}
		if path == "" {
			return true, fmt.Errorf("当前屏幕暂无壁纸。")
		}
		err := markFavorite(path)
		if err == nil && flowMotion() {
			flow.pulse = time.Now()
			flowWakeButton(controlID(idPickStar))
		}
		refreshPanel()
		return true, err
	default:
		return false, nil
	}
	return true, nil
}

func drawDeskControl(d drawItem) bool {
	id := uintptr(d.ID)
	r, dc := d.Bounds, d.DC
	if desk.settings && drawSettingsControl(d) {
		return true
	}
	if drawFlowButton(d) {
		return true
	}
	if workspaceButton105(d) || drawNavButton(d) {
		return true
	}
	for i := 0; i < len(deskLinks)+len(extraTools); i++ {
		var link deskLink
		if i < len(deskLinks) {
			link = deskLinks[i]
		} else {
			link = extraTools[i-len(deskLinks)]
		}
		if link.id != id {
			continue
		}
		active := id == idLayout && desk.settings || id == idOverview && !desk.settings
		fill, fg := flowRail(), glassText()
		if active {
			fill = flowWash()
			fg = flowInk()
		}
		if flowHot(d) {
			fill = flowMix(flowRail(), flowInk(), homeHover(d, 55))
		}
		if d.State&4 != 0 {
			fg = 0x79969e
		}
		glassButtonBase(d, flowRail())
		if active || flowHot(d) {
			fill = glassSurface(d, fill, 187)
			box(dc, r, fill, fill, 15)
		}
		if active {
			box(dc, rect{0, 12, 3, r.Bottom - 12}, flowInk(), flowInk(), 2)
		}
		if appearance.CompactRail {
			label(dc, r, link.icon, desk.symbol, fg, 1)
		} else {
			label(dc, rect{8, 0, 43, r.Bottom}, link.icon, desk.symbol, fg, 1)
			face := font
			if id == idPhotoStudio && appearance.Language == 2 {
				face = smallFont
			}
			label(dc, rect{46, 0, r.Right, r.Bottom}, editText(d.Window), face, fg, 0x8000)
		}
		return true
	}
	return false
}
func paintDashboard(dc uintptr) {
	prepareDashboard()
	if flow.focus {
		paintOverview(dc)
		return
	}
	glassBase(dc)
	paintRail(dc)
	if !desk.settings {
		paintOverview(dc)
		return
	}
	p := centerLayout()
	box(dc, rect{railWidth(), 0, board.Right, board.Bottom}, white, white, 0)
	if p.body == p.left {
		label(dc, rect{p.left + 14, 4, p.right - 250, 50}, tr("设置中心"), boldFont, ink, 0)
		settingRule(dc, p.left, 53, p.right)
		return
	}
	label(dc, rect{p.left, 15, p.right - 170, 53}, tr("设置中心"), desk.title, ink, 0)
	description := desktopLabel()
	if !privateMode() && !vaultLocked() {
		src := currentSource(flowSlot())
		description += "   ·   " + src.kind + " · " + src.name
	}
	label(dc, rect{p.left + 1, 54, p.right - 162, p.top - 8}, description, smallFont, glassText(), 0x8000)
	paintRotationSettings(dc, p)
	note := status
	if note == "" {
		note = tr("选择屏幕后可以收藏当前壁纸")
	}
	if flow.hot != 0 && (flowIconOnly(childID(flow.hot)) || appearance.CompactRail) {
		note = editText(flow.hot)
	}
	if loadWarning != "" {
		note = loadWarning
	}
	if privateMode() {
		note = tr("安全模式 · 已暂停轮换并隐藏预览")
		if safetyError != nil {
			note = "未能设置安全壁纸，请勿共享屏幕，正在重试。"
		}
	} else if keysProblem != nil {
		note = "快捷键未启用，请在设置中心打开「快捷键」。"
	}
	f := p.footer
	settingRule(dc, f.Left, f.Top, f.Right)
	label(dc, rect{f.Left + 2, f.Top + 1, f.Right - 234, f.Bottom}, note, smallFont, glassText(), 0x8000)
	if !privateMode() {
		label(dc, rect{f.Right - 230, f.Top + 1, f.Right, f.Bottom}, jobsSummary(), smallFont, flowInk(), 2|0x8000)
	}
}
func drawSettingsControl(d drawItem) bool {
	id, b, dc := uintptr(d.ID), d.Bounds, d.DC
	if id == idWelcome || id >= settingsButton && id < settingsButton+uintptr(len(settingsButtons)) {
		sym := "\ue8f2"
		if id != idWelcome {
			sym = []string{"\ue895", "\ue7f4", "\ue701", "\ue713", "\ue765", "\ue790", "\ue8b7"}[id-settingsButton]
		}
		box(dc, b, settingsSide, settingsSide, 0)
		active := settingsMenuID(pane.page) == id
		if active || flowHot(d) || d.State&1 != 0 {
			box(dc, b, settingsActive, settingsActive, 9)
		}
		label(dc, rect{4, 0, 36, b.Bottom}, sym, desk.symbol, settingsText, 1)
		face := smallFont
		if b.Right >= 220 {
			face = font
		}
		label(dc, rect{42, 0, b.Right - 16, b.Bottom}, editText(d.Window), face, settingsText, 0x8000)
		if active {
			box(dc, rect{0, b.Bottom / 4, 3, b.Bottom * 3 / 4}, teal, teal, 2)
		}
	} else if id == idAuto || id == idDifferent || id == idIndependent {
		box(dc, b, white, white, 0)
		label(dc, rect{0, 0, b.Right - 70, b.Bottom}, editText(d.Window), font, settingsText, 0)
		settingSwitch(dc, b.Right-41, b.Bottom/2, id == idAuto && autoStart || id == idDifferent && !current.Mirror || id == idIndependent && !current.SharedDesktops)
	} else if id == idBrowse || id == idRemove || id == idSave || id == idSettingsBack || id == idPreview || id == idInstall {
		settingAction(&d, id == idSave, id == idRemove)
		return true
	} else {
		return false
	}
	if d.State&0x210 == 0x10 {
		flowFocusRing(dc, b)
	}
	return true
}
func paintRotationSettings(dc uintptr, p settingsCenterLayout) {
	box(dc, rect{p.left, p.top, p.navRight, p.bottom}, settingsSide, settingsSide, 14)
	label(dc, rect{p.left + 19, p.top + 3, p.navRight - 7, p.navTop(0)}, iqText("桌面与共享", "Desktop"), smallFont, settingsHint, 0)
	label(dc, rect{p.left + 19, p.navTop(3) - p.navHeader - 4, p.navRight - 7, p.navTop(3)}, iqText("应用设置", "Application"), smallFont, settingsHint, 0)
	settingRule(dc, p.left+20, p.bottom-p.navStep-7, p.navRight-20)
	if pane.child != 0 {
		return
	}
	x, right := p.body, p.right
	settingGroup(dc, x, p.top, right-x, p.folderBottom()-p.top, 1)
	label(dc, rect{x + 20, p.top + 16, right - 230, p.top + 54}, tr("图片文件夹"), boldFont, settingsText, 0)
	settingGroup(dc, x, p.rotation, right-x, p.step, 4)
	label(dc, rect{x + 20, p.rotation + 1, right - 170, p.rotation + p.step - 1}, tr("轮换间隔"), font, settingsText, 0)
	y := p.intervalY()
	box(dc, rect{right - 146, y - 17, right - 76, y + 18}, white, settingsLine, 8)
	label(dc, rect{right - 68, p.rotation, right - 14, p.rotation + p.step}, tr("分钟"), smallFont, settingsHint, 0)
	settingGroup(dc, x, p.saver, right-x, p.bottom-p.saver, 1)
	label(dc, rect{x + 20, p.saver + 8, right - 245, p.bottom - 8}, tr("屏幕保护"), font, settingsText, 0)
}
func playedToday(t time.Time) int {
	if desk.stats.Date != t.Format("2006-01-02") {
		return 0
	}
	return desk.stats.Played
}
func countPhotosToday(n int) {
	now := time.Now()
	desk.stats.Played = playedToday(now) + n
	desk.stats.Date = now.Format("2006-01-02")
	if appBase != "" {
		_ = atomicJSON(filepath.Join(appBase, "daily.json"), desk.stats)
	}
}
func deskStart() {
	desk.stats.Played = 0
	_ = readJSON("daily.json", &desk.stats)
}
func deskTick() {
	if mini.active || mainWindow == 0 || time.Since(desk.tick) < time.Second {
		return
	}
	desk.tick = time.Now()
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow); visible != 0 {
		if minimized, _, _ := user.NewProc("IsIconic").Call(mainWindow); minimized != 0 {
			return
		}
		layoutMonitors()
		hideDeckIfIdle()
		refreshHomeTick()
	}
}
func deskPrivate() {
	clearVeil()
	if flow.focus {
		flowFocus(false)
	}
	flowReset()
	flowClearLabels()
	if hub.window != 0 {
		user.NewProc("DestroyWindow").Call(hub.window)
	}
}
func deskStop() { deskPrivate() }
