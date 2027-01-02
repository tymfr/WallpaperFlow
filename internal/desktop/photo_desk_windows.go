package desktop

import (
	"fmt"
	"slices"
	"syscall"
	"unsafe"
)

// Studio pages are modeless children of the panel. Keep their native controls,
// drafts, timers and keyboard handling alive while switching sections.
const (
	workClass     = "WallpaperFlow.PhotoDesk"
	workViewClass = "WallpaperFlow.PhotoViewport"
	workFolders   = 31200 + iota
	workExcluded
	workBasket
	workResults
	workViewer
	workNavPrev
	workNavNext
	workFocus
	workUp
	workDown
	workChoose
	workReturn
	workFolderList
	workLib
	workPickSection
	workEmpty
	workRestore
	workKept
	workInfo
	workMenu
)

type workEntry struct {
	id                     uintptr
	name, en, glyph, group string
	tabs                   []uintptr
}

var workNav = [][]workEntry{
	{
		{idLibrary, "全部照片", "All photos", "\ue91b", "浏览", nil},
		{idFavorites, "我的收藏", "Favorites", "\ueb51", "", nil},
		{workFolders, "文件夹", "Folders", "\ue8b7", "", nil},
		{idAlbums, "智能相册", "Albums", "\ue8b9", "", nil},
		{idPeople, "人物相册", "People", "\ue716", "", nil},
		{idSeries105, "摄影系列", "Series", "\ue722", "", nil},
		{idSmartShelf, "智能分类", "Categories", "\ue8fd", "整理", nil},
		{idAssets, "星级与色标", "Stars and labels", "\ue734", "", nil},
		{idAsset105, "版本与匹配", "Versions", "\ue8c8", "", []uintptr{idAsset105, idMatch111, idAssets95}},
		{idDedup, "清理与归档", "Cleanup", "\ue74d", "", []uintptr{idDedup, idClean85, idOrganizer, idArchiveDesk}},
		{idFileSync, "文件同步", "File sync", "\ue895", "文件", nil},
		{idOffline, "离线图库与 NAS", "Offline & NAS", "\uede2", "", nil},
		{workExcluded, "已排除", "Excluded", "\ue711", "", nil},
		{idRecycle85, "拾景回收站", "Recycle bin", "\ue74d", "", nil},
	},
	{
		{idInbox95, "新片收件箱", "Inbox", "\ue715", "选片流程", nil},
		{idCullHub, "对比选片", "Compare", "\ue89f", "", nil},
		{idCurate, "批量甄选", "Batch selection", "\ue71c", "", nil},
		{idPickReview6, "甄选审核", "Review", "\ue8a1", "", nil},
		{workResults, "保留与导出", "Keep & export", "\ue74e", "", nil},
		{idScoreBrowser, "AI 评分浏览器", "AI scores", "\ue9d2", "评分与偏好", nil},
		{idMyTaste, "个人审美", "My taste", "\ueb51", "", nil},
		{idAIStudio, "智能分析", "Analysis", "\ue945", "", nil},
		{idPhotoStudio, "摄影工作台", "Photo studio", "\ue722", "摄影工具", nil},
		{idRetouch, "人像精修", "Retouch", "\ue790", "", nil},
	},
}
var workAux = []workEntry{{workKept, "本轮保留", "Kept photos", "", "", nil}, {workInfo, "详细说明", "Details", "", "", nil}, {workBasket, "临时篮", "Basket", "\ue7bf", "", nil}, {idQuickSearch, "全局搜索", "Search", "\ue721", "", nil}, {idJobs, "任务中心", "Tasks", "\ue9d5", "", nil}, {workViewer, "大图查看", "Viewer", "\ue8a7", "", nil}}

func workLookup(id uintptr) (workEntry, int, bool) {
	for section, group := range workNav {
		for _, a := range group {
			if a.id == id || slices.Contains(a.tabs, id) {
				return a, section, true
			}
		}
	}
	for _, a := range workAux {
		if a.id == id {
			return a, -1, true
		}
	}
	return workEntry{}, 0, false
}
func (a workEntry) text() string { return iqText(a.name, a.en) }

type workPage struct {
	flow        pageFlow
	h, route    uintptr
	min, design point
	grow        bool
	offset      point
}
type photoDesk struct {
	keptPaths                                      []string
	info                                           uintptr
	linked                                         uintptr
	root, view, active, page, opening, galleryPage uintptr
	filter                                         int
	results                                        bool
	pages                                          map[uintptr]*workPage
	controls                                       map[uintptr]uintptr
	back, forward                                  []uintptr
	last                                           [2]uintptr
	section                                        int
	shown, focus, changing, compact                bool
	width, height, left, rail, top                 int32
	navOffset, navMax                              int32
	groups                                         map[string]int32
	viewport, limit                                point
	folders                                        []string
	message                                        string
}

var photoUI photoDesk
var photoClasses bool

func workVisible() bool { return photoUI.shown && photoUI.root != 0 }
func (u *photoDesk) create() error {
	if !photoClasses {
		if err := register(workClass, workProc, whiteBrush); err != nil {
			return err
		}
		if err := register(workViewClass, workViewProc, whiteBrush); err != nil {
			return err
		}
		photoClasses = true
	}
	h, e := createWindow(0x10000, workClass, "", wsChild|0x06000000, 0, 0, 1, 1, mainWindow, 0)
	if e != nil {
		return e
	}
	*u = photoDesk{root: h, controls: map[uintptr]uintptr{}, pages: map[uintptr]*workPage{}, last: [2]uintptr{idLibrary, idCullHub}}
	u.view, e = createWindow(0x10000, workViewClass, "", wsChild|0x02000000, 0, 0, 1, 1, h, 0)
	if e != nil {
		user.NewProc("DestroyWindow").Call(h)
		return e
	}
	add := func(id uintptr, name string) {
		if u.controls[id] == 0 {
			u.controls[id] = formControl(h, "BUTTON", name, 0x1000b, 0, 0, 1, 1, id)
		}
	}
	for _, g := range workNav {
		for _, a := range g {
			add(a.id, a.text())
		}
	}
	for _, a := range workAux {
		add(a.id, a.text())
	}
	for id, name := range map[uintptr]string{workMenu: "导航", workLib: "图库", workPickSection: "选片", idLayout: "设置", idOverview: "桌面", workNavPrev: "←", workNavNext: "→", workFocus: "专注  F11", workUp: "⌃", workDown: "⌄", workChoose: "去选片", workReturn: "在图库查看", workEmpty: "", workRestore: "返回", idClean85: "智能清理", idOrganizer: "智能整理", idArchiveDesk: "归档助手", idMatch111: "照片匹配", idAssets95: "副本核对"} {
		add(id, tr(name))
	}
	u.controls[workFolderList] = formCombo(h, 0, 0, 200, []string{"全部文件夹"}, workFolderList)
	deskShow(u.view, true)
	return nil
}
func (u *photoDesk) resize() {
	if !workVisible() || mini.active {
		return
	}
	var r rect
	user.NewProc("GetClientRect").Call(mainWindow, uintptr(unsafe.Pointer(&r)))
	if r.Right <= 0 || r.Bottom <= 0 {
		return
	}
	u.width, u.height = r.Right, r.Bottom
	user.NewProc("SetWindowPos").Call(u.root, 0, 0, 0, uintptr(u.width), uintptr(u.height), swpNoActivate)
	u.layout(true)
}
func (u *photoDesk) layout(reveal bool) {
	if !u.shown {
		return
	}
	w, h := u.width, u.height
	u.rail, u.left, u.top = 72, 280, 68
	step := int32(43)
	if w < 1250 || h < 780 {
		u.rail, u.left, u.top, step = 60, 231, 54, 36
	}
	if u.focus {
		u.left, u.rail, u.top = 0, 0, 46
	}
	a, _, _ := workLookup(u.page)
	extra := int32(0)
	if len(a.tabs) > 0 || u.page == workFolders {
		extra = 42
	}
	u.compact = false
	if p := u.pages[u.active]; p != nil && (w-u.left < p.min.X || h-u.top-extra < p.min.Y) {
		// Move navigation into the header before resorting to outer scrolling.
		// Do not switch focus mode or change the user's navigation history.
		u.compact = true
		u.left, u.rail, u.top = 0, 0, 38
	}
	used := map[uintptr]bool{}
	place := func(id uintptr, x, y, width, height int32) {
		used[id] = true
		settingMove(u.controls[id], x, y, width, height)
	}
	u.groups = map[string]int32{}
	if !u.focus && !u.compact {
		r := u.rail
		for i, id := range []uintptr{idOverview, workLib, workPickSection, idLayout} {
			place(id, 6, 60+int32(i)*62, r-12, 56)
		}
		// Leave room for the full four-character task label in the 60px rail.
		place(idJobs, 1, h-73, r-2, 57)
		place(workBasket, r+10, h-54, u.left-r-20, 41)
		pos := int32(0)
		var here int32
		for _, it := range workNav[u.section] {
			if it.group != "" {
				pos += 32
			}
			if it.id == a.id {
				here = pos
			}
			pos += step
		}
		start, end := int32(61), h-65
		u.navMax = max(0, pos-(end-start))
		if u.navMax > 0 {
			start += 23
			end -= 24
			u.navMax += 47
			place(workUp, r+12, 58, u.left-r-24, 24)
			place(workDown, r+12, end+2, u.left-r-24, 24)
		}
		if reveal {
			u.navOffset = max(here+step-(end-start), min(u.navOffset, here-32))
		}
		u.navOffset = min(u.navMax, max(0, u.navOffset))
		y := start - u.navOffset
		for _, it := range workNav[u.section] {
			if it.group != "" {
				if y >= start && y+32 <= end {
					u.groups[it.group] = y
				}
				y += 32
			}
			if y >= start && y+step <= end {
				place(it.id, r+9, y, u.left-r-18, step-3)
			}
			y += step
		}
	}
	mid := (u.top - 34) / 2
	place(workNavPrev, u.left+12, mid, 34, 34)
	place(workNavNext, u.left+48, mid, 34, 34)
	place(workFocus, w-114, mid, 100, 34)
	if u.compact && !u.focus {
		place(workMenu, 88, mid, 166, 34)
	}
	if !u.focus {
		place(idQuickSearch, w-270, mid, 144, 34)
	}
	x := w - 286
	if u.focus {
		x = w - 128
	}
	if u.active == gallery.window && u.active != 0 {
		place(workChoose, x-112, mid, 112, 34)
	}
	if u.page == workResults && u.active != 0 {
		place(workReturn, x-120, mid, 120, 34)
	}
	if len(a.tabs) > 0 || u.page == workFolders {
		if u.page == workFolders {
			place(workFolderList, u.left+18, u.top, w-u.left-36, 300)
		} else {
			for i, id := range a.tabs {
				if i == 0 {
					id = workEmpty
				}
				if u.compact {
					place(id, 260+int32(i)*102, mid, 98, 33)
				} else {
					place(id, u.left+17+int32(i)*131, u.top, 126, 33)
				}
			}
		}
		if !u.compact || u.page == workFolders {
			u.top += 42
		}
	}
	if u.page == workInfo || u.page == workKept || u.page == workViewer || u.endpoint() {
		if u.page == workKept {
			x -= 114
		}
		place(workRestore, x-88, mid, 84, 34)
	}
	for id, c := range u.controls {
		deskShow(c, used[id])
		if used[id] {
			settingInvalidate(c)
		}
	}
	settingMove(u.view, u.left, u.top, max(1, w-u.left), max(1, h-u.top))
	u.position()
	settingInvalidate(u.root)
}
func (u *photoDesk) position() {
	p := u.pages[u.active]
	if p == nil {
		settingInvalidate(u.view)
		return
	}
	w, h := u.width-u.left, u.height-u.top
	bw, _, _ := user.NewProc("GetSystemMetrics").Call(2)
	bh, _, _ := user.NewProc("GetSystemMetrics").Call(3)
	v := paneArea(w, h, p.min.X, p.min.Y, int32(bw), int32(bh))
	u.viewport = v
	u.limit = point{max(0, p.min.X-v.X), max(0, p.min.Y-v.Y)}
	scroll := func(axis uintptr, size, limit, offset int32) int32 {
		s := galleryScrollInfo{mask: 7, high: size + limit - 1, page: uint32(size), position: min(limit, max(0, offset))}
		s.size = uint32(unsafe.Sizeof(s))
		user.NewProc("SetScrollInfo").Call(u.view, axis, uintptr(unsafe.Pointer(&s)), 1)
		return s.position
	}
	p.offset = point{scroll(0, v.X, u.limit.X, p.offset.X), scroll(1, v.Y, u.limit.Y, p.offset.Y)}
	size := point{max(p.min.X, v.X), max(p.min.Y, v.Y)}
	settingMove(p.h, -p.offset.X, -p.offset.Y, size.X, size.Y)
	if !p.grow {
		p.flow.resize(p.h, p.route, p.design, size)
	}
	deskShow(p.h, true)
}

func (u *photoDesk) draw(id, l uintptr) uintptr {
	d := *(**drawItem)(unsafe.Pointer(&l))
	b, dc := d.Bounds, d.DC
	a, _, _ := workLookup(u.page)
	col, fill := uintptr(settingsText), uintptr(settingsSide)
	on := false
	var glyph string
	text := editText(d.Window)
	switch id {
	case workLib, workPickSection, idLayout, idOverview, idJobs:
		glyph = map[uintptr]string{workLib: "\ueb9f", workPickSection: "\ue89f", idLayout: "\ue713", idOverview: "\ue80f", idJobs: "\ue9d5"}[id]
		on = id == workLib && u.section == 0 || id == workPickSection && u.section == 1 || id == u.page
	case workMenu, workNavPrev, workNavNext, workFocus, idQuickSearch, workRestore, workChoose, workReturn, workEmpty, idMatch111, idAssets95, idClean85, idOrganizer, idArchiveDesk:
		fill = white
		if id == workChoose || id == workReturn {
			settingAction(d, true, false)
			return 1
		}
		if id == workMenu {
			text = "☰   " + a.text() + "    ▾"
		}
		if id == workEmpty {
			if a.id == idAsset105 {
				text = iqText("版本与关键词", "Versions")
			} else {
				text = tr("重复管理")
			}
		}
		if id == workFocus && u.focus {
			text = iqText("退出专注", "Exit focus")
		}
		if id == idQuickSearch {
			text = iqText("搜索   Ctrl + K", "Search   Ctrl + K")
		}
		on = id == u.page || id == workEmpty && a.id == u.page
		if id == workNavPrev && len(u.back) == 0 || id == workNavNext && len(u.forward) == 0 {
			col = muted
		}
	case workUp, workDown:
	default:
		it, _, _ := workLookup(id)
		glyph = it.glyph
		if id == workBasket {
			text = fmt.Sprintf("%s   %d", it.text(), len(pickBasket))
		}
		on = id == a.id || id == idLibrary && u.page == workKept
	}
	box(dc, b, fill, fill, 0)
	if on || d.State&1 != 0 {
		fill = flowMix(white, settingsBlue, 14)
		col = settingsBlue
		box(dc, flowInset(b, 1), fill, fill, 10)
	}
	if glyph != "" && b.Right < 90 {
		label(dc, rect{0, 2, b.Right, 31}, glyph, desk.symbol, col, 1)
		label(dc, rect{0, 28, b.Right, b.Bottom}, text, smallFont, col, 1)
	} else if glyph != "" {
		label(dc, rect{6, 0, 37, b.Bottom}, glyph, desk.symbol, col, 1)
		label(dc, rect{42, 0, b.Right - 5, b.Bottom}, text, smallFont, col, 0x8800)
	} else {
		label(dc, b, text, smallFont, col, 1|0x8000)
	}
	if d.State&0x210 == 0x10 {
		flowFocusRing(dc, b)
	}
	return 1
}
func (u *photoDesk) paint(dc uintptr) {
	if !u.focus && !u.compact {
		box(dc, rect{0, 0, u.left, u.height}, settingsSide, settingsSide, 0)
		label(dc, rect{0, 6, u.rail, 55}, "\ue91b", desk.symbol, settingsBlue, 1)
		label(dc, rect{u.rail + 17, 3, u.left - 4, 56}, tr("拾景"), desk.title, ink, 0)
		for n, y := range u.groups {
			label(dc, rect{u.rail + 19, y, u.left - 3, y + 31}, tr(n), smallFont, muted, 0)
		}
		box(dc, rect{u.rail - 1, 0, u.rail, u.height}, settingsLine, settingsLine, 0)
		box(dc, rect{u.left - 1, 0, u.left, u.height}, settingsLine, settingsLine, 0)
	}
	a, _, _ := workLookup(u.page)
	title := a.text()
	if u.width > 1120 {
		title = tr([]string{"图库", "选片"}[u.section]) + "    /    " + title
	}
	bottom := u.top
	if len(a.tabs) > 0 && !u.compact || u.page == workFolders {
		bottom -= 42
	}
	if !u.compact || u.focus && len(a.tabs) == 0 {
		label(dc, rect{u.left + 95, 0, u.width - 285, bottom}, title, boldFont, ink, 0x8800)
	}
	settingRule(dc, u.left, u.top-1, u.width)
}
func (u *photoDesk) hide() {
	if !u.shown {
		return
	}
	u.shown = false
	deskShow(u.root, false)
}
func (u *photoDesk) activate() {
	if u.shown {
		return
	}
	showDeskPage(true)
	for _, h := range desk.setup {
		deskShow(h, false)
	}
	deskShow(pane.host, false)
	u.shown = true
	u.resize()
	deskShow(u.root, true)
}
func (u *photoDesk) attach(id, h uintptr, w, height int32, grow bool) {
	if _, ok := u.pages[h]; !ok {
		switch id {
		case idLibrary, idFavorites, workBasket, workFolders, workExcluded, workKept:
			w, height, grow = 650, 464, true
		case workViewer:
			w, height, grow = 380, 320, true
		case idCullHub, workResults:
			w, height, grow = 660, 480, true
		}
		design := point{w, height}
		if !grow || id == idPeople || id == idSmartShelf || id == idAIStudio || id == idScoreBrowser || id == idClean85 || id == idRecycle85 || id == idRetouch {
			w, height = min(w, panelW), min(height, panelH-38)
		}
		u.pages[h] = &workPage{h: h, route: id, design: design, min: point{w, height}, grow: grow}
	}
	u.active = h
}

// A form first opened from a tray shortcut may already exist. Preserve the
// editor and any running work when moving it into the common viewport.
func (u *photoDesk) adopt(h uintptr) bool {
	if h == 0 || u.opening == 0 || u.view == 0 {
		return false
	}
	if u.pages[h] != nil {
		u.active = h
		return true
	}
	style, _, _ := user.NewProc("GetWindowLongW").Call(h, ^uintptr(15))
	if style&wsChild != 0 {
		return false
	}
	var r rect
	user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
	deskShow(h, false)
	user.NewProc("SetWindowLongW").Call(h, ^uintptr(15), wsChild|0x02000000)
	user.NewProc("SetParent").Call(h, u.view)
	user.NewProc("SetWindowPos").Call(h, 0, 0, 0, uintptr(r.Right), uintptr(r.Bottom), 0x34)
	u.attach(u.opening, h, r.Right, r.Bottom, style&0x40000 != 0)
	return true
}
func (u *photoDesk) show(id uintptr, record bool) error {
	if privateMode() || vaultLocked() || mini.active || mainWindow == 0 || u.changing {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if needsSetup {
		return openHub(idWelcome)
	}
	a, section, ok := workLookup(id)
	if !ok {
		return fmt.Errorf("未知页面 %d", id)
	}
	if u.root == 0 {
		if e := u.create(); e != nil {
			return e
		}
	}
	if workVisible() && u.page == id && u.active != 0 && id != workViewer && u.linked == 0 {
		return nil
	}
	u.changing = true
	defer func() { u.changing = false }()
	if u.page == workViewer && u.active != 0 && id != workViewer {
		if !mayExitViewer(u.active) {
			return nil
		}
		closePhotoViewer()
	}
	u.activate()
	old := u.page
	if record && old != 0 && old != id && old != workViewer {
		u.back = append(u.back, old)
		if len(u.back) > 48 {
			u.back = u.back[1:]
		}
		u.forward = nil
	}
	if id == workKept {
		u.section = 0
		u.last[0] = idLibrary
		u.navOffset = 0
	}
	if section >= 0 {
		if section != u.section {
			u.navOffset = 0
		}
		u.section = section
		u.last[section] = id
	}
	prev := u.active
	if prev != 0 {
		deskShow(prev, false)
	}
	u.active = 0
	u.message = ""
	u.page = id
	u.opening = id
	defer func() { u.opening = 0 }()
	var err error
	if u.linked != 0 {
		u.adopt(u.linked)
	} else {
		switch id {
		case workInfo:
			u.active = u.info
		case workViewer:
			u.active = catViewer.window
		case idLibrary, idFavorites, workExcluded, workBasket, workFolders, workKept:
			err = u.openGrid(id)
			if err != nil {
				u.active = 0
			}
		case workResults, idCullHub:
			err = openCullingStudio()
			if cullUI != nil {
				if cullUI.desk.w == 0 && u.pages[cullUI.h] != nil {
					cullUI.deskLayout(cullW, cullH)
				}
				f := selected(cullUI.controls[cuFilter])
				if id == workResults {
					if !u.results {
						u.filter = f
					}
					setSelection(cullUI.controls[cuFilter], 2+cullKeep)
					cullUI.filtered()
				} else if old == workResults || u.results {
					setSelection(cullUI.controls[cuFilter], u.filter)
					cullUI.filtered()
				}
				u.results = id == workResults
			}
		default:
			err = command(id)
		}
	}
	if err != nil {
		u.message = err.Error()
	}
	if u.active == 0 && u.message == "" {
		u.message = a.text() + "   ·   " + iqText("暂无可用内容，请检查图库或任务状态。", "No data available. Check your library or tasks.")
	}
	u.layout(true)
	if u.active != 0 {
		target := u.active
		if id == idQuickSearch && quick != nil {
			target = quick.input
		}
		user.NewProc("SetFocus").Call(target)
	} else {
		user.NewProc("SetFocus").Call(u.root)
	}
	return nil
}
func (u *photoDesk) history(next bool) error {
	from, to := &u.back, &u.forward
	if next {
		from, to = to, from
	}
	if len(*from) == 0 {
		return nil
	}
	i := len(*from) - 1
	id, old := (*from)[i], u.page
	if err := u.show(id, false); err != nil {
		return err
	}
	if u.page == id {
		*from = (*from)[:i]
		if old != workViewer {
			*to = append(*to, old)
		}
	}
	return nil
}
func (u *photoDesk) action(id uintptr) error {
	switch id {
	case workMenu:
		items := []navItem{{idOverview, "桌面"}, {idLayout, "设置"}, {idJobs, "任务中心"}, {workBasket, "临时篮"}}
		for _, group := range workNav {
			items = append(items, navItem{})
			for _, e := range group {
				items = append(items, navItem{e.id, e.text()})
			}
		}
		next := settingMenu(u.root, u.controls[workMenu], items)
		if next == 0 {
			return nil
		}
		return u.action(next)
	case workLib, workPickSection:
		return u.show(u.last[id-workLib], true)
	case idLayout, idOverview:
		if u.page == workViewer && u.active != 0 {
			if !mayExitViewer(u.active) {
				return nil
			}
			closePhotoViewer()
		}
		u.hide()
		showDeskPage(id == idLayout)
		user.NewProc("SetFocus").Call(mainWindow)
		return nil
	case workRestore, workNavPrev, workNavNext:
		if u.endpoint() && id != workNavNext {
			if endpointUI.browser != nil {
				endpointUI.browser.leave()
				return nil
			}
			return endpointUI.action(2)
		}
		return u.history(id == workNavNext)
	case workFocus:
		u.focus = !u.focus
		u.layout(true)
		if u.active != 0 {
			user.NewProc("SetFocus").Call(u.active)
		}
		return nil
	case workDown, workUp:
		if id == workUp {
			u.navOffset -= 128
		} else {
			u.navOffset += 128
		}
		u.layout(false)
		return nil
	case workEmpty:
		a, _, _ := workLookup(u.page)
		id = a.id
	case workFolderList:
		if v := gallery.view; v != nil && u.active == gallery.window {
			i := selected(u.controls[id])
			if i >= 0 && i < len(u.folders) {
				v.scope = galleryScope{folder: u.folders[i]}
				galleryReload(true)
			}
		}
		return nil
	case workChoose:
		return u.choose()
	case workReturn:
		return u.returnKept()
	}
	return u.show(id, true)
}
func workProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := &photoUI
	if h == u.root {
		switch msg {
		case wmPaint:
			settingPaint(h, u.paint)
			return 0
		case 0x14:
			return 1
		case 0x2b:
			return u.draw(w, l)
		case wmCommand:
			if l != 0 && (w>>16 == 0 || uint16(w) == workFolderList && w>>16 == 1) {
				describeError(u.action(w & 0xffff))
			}
			return 0
		case 0x20a:
			u.navOffset -= int32(int16(w>>16)) * 100 / 120
			u.layout(false)
			return 0
		case wmDestroy:
			*u = photoDesk{}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
func workViewProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := &photoUI
	if h == u.view {
		switch msg {
		case wmPaint:
			settingPaint(h, func(dc uintptr) {
				if u.active == 0 {
					label(dc, rect{24, 36, u.width - u.left - 24, 126}, u.message, font, muted, 1|0x8000)
				}
			})
			return 0
		case 0x14:
			return 1
		case 0x210:
			if uint16(w) == wmDestroy {
				delete(u.pages, l)
				if l == u.active {
					u.active = 0
					if !u.changing && u.shown && !privateMode() && !vaultLocked() {
						user.NewProc("PostMessageW").Call(h, workClosed, u.page, 0)
					}
				}
			}
		case workClosed:
			if u.shown && u.page == w && u.active == 0 {
				if w == idFileSync && syncUI != nil && u.pages[syncUI.h] != nil {
					u.active = syncUI.h
					u.layout(true)
					user.NewProc("SetFocus").Call(u.active)
					return 0
				}
				if len(u.back) > 0 {
					describeError(u.history(false))
				} else {
					describeError(u.action(idOverview))
				}
			}
			return 0
		case 0x114, 0x115, 0x20a, 0x20e:
			if p := u.pages[u.active]; p != nil {
				x, n, size := &p.offset.Y, u.limit.Y, u.viewport.Y
				if msg == 0x114 || msg == 0x20e || msg == 0x20a && (w&4 != 0 || n == 0) {
					x, n, size = &p.offset.X, u.limit.X, u.viewport.X
				}
				if msg == 0x20a || msg == 0x20e {
					d := int32(int16(w>>16)) * 80 / 120
					if msg == 0x20a {
						d = -d
					}
					*x += d
				} else {
					switch uint16(w) {
					case 0:
						*x -= 40
					case 1:
						*x += 40
					case 2:
						*x -= size
					case 3:
						*x += size
					case 4, 5:
						*x = int32(w >> 16)
					case 6:
						*x = 0
					case 7:
						*x = n
					}
				}
				u.position()
			}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}

const workClosed = 0x8000 + 873

func workKey(m message) bool {
	u := &photoUI
	if !workVisible() || (m.ID != 0x100 && m.ID != 0x104) || !belongs(u.root, m.Window) {
		return false
	}
	var id uintptr
	switch {
	case m.WParam == vkFullscreen:
		id = workFocus
	case keyPressed(17) && m.WParam == 'K':
		id = idQuickSearch
	case keyPressed(17) && m.WParam == 'B':
		id = workBasket
	case keyPressed(18) && m.WParam == 37:
		id = workNavPrev
	case keyPressed(18) && m.WParam == 39:
		id = workNavNext
	case m.WParam == 27 && u.endpoint():
		if endpointUI.browser != nil {
			return false
		}
		id = workRestore
	case m.WParam == 27 && u.focus:
		id = workFocus
	case m.WParam == 27 && u.page != workViewer && u.page != idQuickSearch && u.active != gallery.window:
		id = workNavPrev
	default:
		return false
	}
	if m.LParam&(1<<30) == 0 {
		describeError(u.action(id))
	}
	return true
}
func workCreate(class, title string, width, height int32, style uintptr) (uintptr, error) {
	u := &photoUI
	h, e := createWindow(0x10000, class, title, wsChild|0x02000000, 0, 0, width, height, u.view, 0)
	if e == nil {
		u.attach(u.opening, h, width, height, style&0x40000 != 0)
	}
	return h, e
}
func workDisplay(h uintptr) bool {
	u := &photoUI
	if u.opening != 0 {
		return u.adopt(h)
	}
	if h == 0 {
		return false
	}
	if u.pages[h] == nil {
		if !workVisible() || u.changing {
			return false
		}
		var name [128]uint16
		user.NewProc("GetClassNameW").Call(h, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
		id := map[string]uintptr{studyClass: idPhotoStudio, peopleClass: idPeople, qsClass: idQuickSearch, assetClass: idAssets, galleryClass: idLibrary, rtClass: idRetouch, studioClass: idAIStudio, "WallpaperFlowAlbums": idAlbums, matchClass111: idMatch111, inboxClass95: idInbox95, assetsClass95: idAssets95, jobsClass: idJobs, orgClass: idOrganizer, tastePortraitClass: idMyTaste, craftClass: idArchiveDesk, cullClass: idCullHub, scoreClass: idScoreBrowser}[syscall.UTF16ToString(name[:])]
		if id == 0 {
			return false
		}
		return u.present(h, id)
	}
	if h == u.active && workVisible() {
		return true
	}
	if u.changing {
		return true
	}
	id := u.pages[h].route
	if h == gallery.window {
		id = idLibrary
		u.galleryPage = idLibrary
	}
	if h == cullingWindow() {
		id = idCullHub
	}
	if id != 0 {
		if !u.shown {
			showPanel()
		}
		return u.present(h, id)
	}
	return true
}
func (u *photoDesk) present(h, id uintptr) bool {
	u.linked = h
	defer func() { u.linked = 0 }()
	describeError(u.show(id, true))
	return u.pages[h] != nil
}
func (u *photoDesk) endpoint() bool {
	return endpointUI != nil && u.active == endpointUI.h && u.page == idFileSync
}
func (u *photoDesk) reset() {
	h := u.root
	if h != 0 {
		u.hide()
		user.NewProc("DestroyWindow").Call(h)
	}
}
