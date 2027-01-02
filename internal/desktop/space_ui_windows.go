package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"photo-rotator/internal/sources"
	"photo-rotator/internal/spaces"
	"photo-rotator/internal/vision"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const (
	wsScope = 18401 + iota
	wsMood
	wsStart
	wsEnd
	wsPeriod
	wsEco
	wsSave
	wsInherit
	wsAutomation
	wsLook
	wsRoot
	wsSearch
	wsPrevious
	wsNext
	wsLocate
	wsDrive
	wsImport
	wsStop
	wsBackup
	wsRestore
	wsArchives
	wsDiagnostics
	wsUpdates
	wsPrivacy
	wsGuide
	wsResources
	wsSnapshot
	wsTimer
)
const wsClass = "WallpaperFlow.Spaces"

var workspace *spaceUI
var spaceRegistered bool

type spaceUI struct {
	h, tab    uintptr
	controls  map[uintptr]uintptr
	desktop   string
	note      string
	roots     []string
	rows      []sources.Entry
	page      sources.Page
	thumbs    *galleryThumbs
	mirror    <-chan nasResult
	stop      context.CancelFunc
	restoring bool
	snapshot  <-chan error
	usage     usageSample
	graphics  string
}

func spaceWindow() uintptr {
	if workspace != nil {
		return workspace.h
	}
	return 0
}
func openSpaces(tab uintptr) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if tab == idOffline && !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if workspace == nil {
		if !spaceRegistered {
			if e := register(wsClass, spaceProc, whiteBrush); e != nil {
				return e
			}
			spaceRegistered = true
		}
		h, e := centered(wsClass, "拾景  ·  "+tr("桌面空间"), 836, 575, 0x02ca0000)
		if e != nil {
			return e
		}
		setupSpaces(h)
	}
	workspace.show(tab)
	displayForm(workspace.h)
	return nil
}
func setupSpaces(h uintptr) {
	u := &spaceUI{h: h, controls: map[uintptr]uintptr{}, desktop: displays.desktop.id, usage: sampleUsage(usageSample{})}
	workspace = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, name string, x, y, w int32) {
		u.controls[id] = formControl(h, "BUTTON", tr(name), 0x1000b, x, y, w, 36, id)
	}
	edit := func(id uintptr, x, y, w int32) {
		u.controls[id] = formControl(h, "EDIT", "", 0x810080, x, y, w, 29, id)
	}
	combo := func(id uintptr, x, y, w int32, list []string) {
		u.controls[id] = formCombo(h, x, y, w, list, id)
		setSelection(u.controls[id], 0)
	}
	btn(idSpaces, "桌面空间", 22, 17, 148)
	btn(idOffline, "离线图库与 NAS", 182, 17, 175)
	btn(idWorkbench, "产品维护", 369, 17, 145)
	btn(2, "关闭", 704, 17, 108)
	combo(wsScope, 46, 135, 222, []string{"全局默认", "当前虚拟桌面"})
	combo(wsMood, 303, 135, 222, spaceNames)
	edit(wsPeriod, 568, 135, 194)
	hours := make([]string, 24)
	for i := range hours {
		hours[i] = fmt.Sprintf("%02d:00", i)
	}
	combo(wsStart, 46, 235, 177, hours)
	combo(wsEnd, 246, 235, 177, hours)
	u.controls[wsEco] = formControl(h, "BUTTON", tr("电池供电时优先专注留白"), 0x10003, 465, 230, 308, 35, wsEco)
	btn(wsAutomation, "智能场景", 46, 452, 150)
	btn(wsLook, "外观与语言", 208, 452, 153)
	btn(wsInherit, "跟随全局", 466, 452, 148)
	btn(wsSave, "应用空间", 627, 452, 156)
	combo(wsRoot, 33, 85, 363, []string{"—"})
	edit(wsSearch, 413, 85, 203)
	btn(wsPrevious, "‹", 633, 81, 50)
	btn(wsNext, "›", 695, 81, 50)
	btn(wsLocate, "↗", 757, 81, 47)
	edit(wsDrive, 34, 458, 466)
	btn(wsImport, "导入 NAS", 516, 454, 145)
	btn(wsStop, "停止导入", 675, 454, 129)
	btn(wsResources, "资源中心", 45, 179, 165)
	btn(wsDiagnostics, "导出诊断", 234, 179, 165)
	btn(wsPrivacy, "隐私中心", 423, 179, 165)
	btn(wsGuide, "使用指南", 612, 179, 165)
	combo(wsArchives, 45, 304, 339, []string{"—"})
	btn(wsBackup, "保存索引快照", 407, 300, 173)
	btn(wsRestore, "恢复索引", 603, 300, 174)
	btn(wsUpdates, "在线更新", 45, 445, 170)
	btn(wsSnapshot, "备份与恢复", 232, 445, 165)
	user.NewProc("SetTimer").Call(h, wsTimer, 500, 0)
}
func (u *spaceUI) status(note string) { u.note = note; u.redraw() }
func (u *spaceUI) redraw()            { user.NewProc("InvalidateRect").Call(u.h, 0, 0) }
func (u *spaceUI) show(tab uintptr) {
	u.tab = tab
	for id, h := range u.controls {
		deskShow(h, id < wsScope || tab == idSpaces && id < wsRoot || tab == idOffline && id >= wsRoot && id < wsBackup || tab == idWorkbench && id >= wsBackup)
	}
	switch tab {
	case idSpaces:
		u.loadProfile()
		u.status(tr("不改变目录和相册。会议、锁定和暂停规则始终优先。"))
	case idOffline:
		u.roots = slices.Clone(current.Directories)
		labels := slices.Clone(u.roots)
		for i, path := range labels {
			if vaultHidden(path) {
				labels[i] = tr("不可用目录")
			}
		}
		setRawChoices(u.controls[wsRoot], labels)
		if len(labels) > 0 {
			setSelection(u.controls[wsRoot], 0)
		}
		u.loadRoot()
	case idWorkbench:
		u.listSnapshots()
		u.sample()
		u.status(tr("诊断仅保存到本机，不包含原片、路径和文件名。"))
	}
}
func (u *spaceUI) sample() {
	u.usage = sampleUsage(u.usage)
	var parts []string
	for _, g := range vision.Inspect().GPUs {
		used := "—"
		if g.UsageKnown {
			used = strconv.FormatUint(g.LocalUsage>>20, 10)
		}
		part := fmt.Sprintf("%s  ·  %s / %d MiB", g.Name, used, g.Dedicated>>20)
		if !slices.Contains(parts, part) {
			parts = append(parts, part)
		}
	}
	u.graphics = strings.Join(parts, " | ")
	u.redraw()
}
func (u *spaceUI) loadProfile() {
	u.desktop = displays.desktop.id
	p := spaceSettings.Default
	if selected(u.controls[wsScope]) == 1 {
		p = spaceSettings.For(u.desktop)
	}
	if p.Morning == p.Evening {
		p.Morning, p.Evening = 7, 20
	}
	for k, v := range map[uintptr]int{wsMood: p.Mood, wsStart: p.Morning, wsEnd: p.Evening} {
		setSelection(u.controls[k], v)
	}
	setText(u.controls[wsPeriod], strconv.Itoa(p.Minutes))
	setTick(u.controls[wsEco], p.OnBattery)
	u.redraw()
}
func (u *spaceUI) save(inherit bool) error {
	scoped := selected(u.controls[wsScope]) == 1
	next := spaces.Settings{Default: spaceSettings.Default, Overrides: map[string]spaces.Profile{}}
	for id, p := range spaceSettings.Overrides {
		next.Overrides[id] = p
	}
	if scoped && (u.desktop == "" || u.desktop != displays.desktop.id) {
		return errors.New(tr("请重新选择当前虚拟桌面。"))
	}
	if inherit {
		if !scoped {
			return errors.New(tr("请先选择当前虚拟桌面。"))
		}
		delete(next.Overrides, u.desktop)
	} else {
		n, e := strconv.Atoi(strings.TrimSpace(editText(u.controls[wsPeriod])))
		p := spaces.Profile{Mood: selected(u.controls[wsMood]), Morning: selected(u.controls[wsStart]), Evening: selected(u.controls[wsEnd]), Minutes: n, OnBattery: ticked(u.controls[wsEco])}
		if e != nil || !p.Valid() || p.Morning >= p.Evening {
			return errors.New(tr("请检查清晨和入夜顺序，间隔应为 0 至 1440 分钟。"))
		}
		if scoped {
			next.Overrides[u.desktop] = p
		} else {
			next.Default = p
		}
	}
	if !next.Valid() {
		return errPrivateData
	}
	if e := atomicJSON(dataPath(spaceFile), next); e != nil {
		return e
	}
	spaceSettings = next
	u.loadProfile()
	updatePlan(automationPoll(screenCount()))
	if workspace == u {
		u.status(tr("已保存。选图偏好从下一次轮换开始生效。"))
	}
	return nil
}
func (u *spaceUI) loadRoot() {
	i := selected(u.controls[wsRoot])
	u.rows = nil
	if i >= 0 && i < len(u.roots) && pathIndex(current.Directories, u.roots[i]) >= 0 && vaultGalleryAllowed() {
		u.rows = cachedSource(catalogLive.Load(), u.roots[i])
	}
	u.filter(0)
}
func (u *spaceUI) filter(offset int) {
	u.page = sources.Filter(u.rows, editText(u.controls[wsSearch]), offset)
	if u.thumbs == nil {
		u.thumbs = newGalleryThumbs()
	}
	var paths []string
	for _, v := range u.page.Items {
		paths = append(paths, v.Thumb)
	}
	u.thumbs.update(paths)
	u.status(fmt.Sprintf(tr("缓存索引 %d 项  ·  第 %d 页  ·  右上角 ↗ 重新定位目录"), u.page.Count, 1+u.page.Offset/sources.PageSize))
}
func (u *spaceUI) action(id, code uintptr) error {
	if privateMode() || vaultLocked() {
		closeV4Windows()
		return nil
	}
	switch id {
	case idSpaces, idOffline, idWorkbench:
		if id == idOffline && !vaultGalleryAllowed() {
			return vaultGalleryPrompt()
		}
		u.show(id)
	case 2:
		user.NewProc("DestroyWindow").Call(u.h)
	case wsScope:
		if code == 1 {
			u.loadProfile()
		}
	case wsMood, wsStart, wsEnd:
		if code == 1 {
			u.redraw()
		}
	case wsInherit, wsSave:
		return u.save(id == wsInherit)
	case wsLook:
		return openHub(idAppearance)
	case wsAutomation:
		return openSmartScenes()
	case wsRoot:
		if code == 1 {
			u.loadRoot()
		}
	case wsSearch:
		if code == 0x300 && u.tab == idOffline {
			u.filter(0)
		}
	case wsNext, wsPrevious:
		delta := sources.PageSize
		if id == wsPrevious {
			delta = -delta
		}
		u.filter(u.page.Offset + delta)
	case wsLocate:
		return openHealth()
	case wsImport:
		return u.startMirror()
	case wsStop:
		if u.stop != nil {
			u.stop()
		}
	case wsPrivacy:
		return openPrivacyCenter()
	case wsResources:
		return openProductCenter()
	case wsGuide:
		return openHub(idHelp)
	case wsSnapshot, wsUpdates:
		if e := openProductCenter(); e != nil {
			return e
		}
		if center != nil {
			if id == wsSnapshot {
				return center.action(pcBackup)
			}
			return center.action(pcUpdate)
		}
	case wsDiagnostics:
		path, e := exportDiagnostics(appBase)
		if e != nil {
			return e
		}
		u.status(filepath.Base(path))
		return openLocal(filepath.Dir(path))
	case wsBackup, wsRestore:
		return u.snapshotAction(id)
	}
	return nil
}
func (u *spaceUI) tick() {
	if privateMode() || vaultLocked() {
		closeV4Windows()
		return
	}
	if u.tab == idOffline && (!vaultGalleryAllowed() || !slices.Equal(current.Directories, u.roots)) {
		user.NewProc("DestroyWindow").Call(u.h)
		return
	}
	if u.thumbs != nil && u.thumbs.changed() {
		u.redraw()
	}
	if u.tab == idWorkbench && time.Since(u.usage.at) > 2*time.Second {
		u.sample()
	}
	select {
	case r := <-u.mirror:
		u.stop()
		u.stop = nil
		u.mirror = nil
		note := fmt.Sprintf(tr("NAS  ·  已复制 %d  ·  跳过 %d  ·  失败 %d"), r.copied, r.skipped, r.failed)
		if r.err != nil {
			note += "  ·  " + tr("已停止")
		}
		if r.copied > 0 {
			rescan()
		}
		u.status(note)
	case e := <-u.snapshot:
		u.snapshot = nil
		restore := u.restoring
		u.restoring = false
		if e != nil {
			u.status(e.Error())
		} else if restore {
			u.status(tr("下次启动时恢复索引。"))
		} else {
			u.listSnapshots()
			u.status(tr("索引快照已校验并保存。"))
		}
	default:
	}
}
func spaceProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := workspace; u != nil && h == u.h {
		switch msg {
		case wmDestroy:
			if u.stop != nil {
				u.stop()
			}
			if u.thumbs != nil {
				close(u.thumbs.stop)
				<-u.thumbs.done
			}
			user.NewProc("KillTimer").Call(h, wsTimer)
			workspace = nil
			return 0
		case wmTimer:
			if w == wsTimer {
				u.tick()
				return 0
			}
		case wmCommand:
			if e := u.action(w&0xffff, w>>16); e != nil && workspace == u {
				u.status(e.Error())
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
			fill, fg, edge := uintptr(white), uintptr(ink), uintptr(studioLine)
			if id == u.tab || id == wsSave || d.State&1 != 0 {
				fill, fg, edge = teal, accentText(), teal
			}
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

func (u *spaceUI) paint(dc uintptr) {
	grid := editorGrid(u.h)
	box(dc, grid.area(rect{0, 0, 836, 575}), bg, bg, 0)
	if privateMode() || vaultLocked() {
		return
	}
	text := func(x, y, width int32, s string, face, color uintptr) {
		label(dc, grid.area(rect{x, y, x + width, y + 29}), tr(s), face, color, 0x8000)
	}
	card := func(y, b int32) { box(dc, grid.area(rect{22, y, 814, b}), white, studioLine, 18) }
	switch u.tab {
	case idSpaces:
		card(71, 282)
		text(46, 92, 235, "桌面范围", boldFont, ink)
		text(303, 92, 240, "画面偏好", boldFont, ink)
		text(568, 92, 224, "轮换间隔（分钟，0 沿用）", smallFont, ink)
		text(46, 197, 177, "清晨", boldFont, ink)
		text(246, 197, 177, "入夜", boldFont, ink)
		m := selected(u.controls[wsMood])
		if m < 0 || m >= len(spaceNames) {
			m = 0
		}
		dark := uintptr(0x101c30)
		colors := []uintptr{0x6eb0df, 0x8095ea, 0x72c7c2, 0x74d999, 0xffb275, 0x9b95e9, 0xf2b8dd, 0xe89d71}
		banner := grid.area(rect{22, 299, 814, 428})
		flowRound(dc, banner, 18, func() {
			for x := int32(22); x < 814; x++ {
				col := flowMix(dark, colors[m], uintptr((x-22)*92/792))
				box(dc, grid.area(rect{x, 299, x + 1, 428}), col, col, 0)
			}
			a, b := selected(u.controls[wsStart]), selected(u.controls[wsEnd])
			for i := 0; i < 24; i++ {
				p := spaces.Profile{Mood: m, Morning: a, Evening: b}
				mode := p.Resolve(time.Date(2026, 2, 2, i, 0, 0, 0, time.Local), false)
				x := int32(48 + i*31)
				box(dc, grid.area(rect{x, 385, x + 27, 396}), colors[mode], colors[mode], 5)
			}
		})
		text(48, 314, 711, spaceNames[m], headingFont, 0xffffff)
		desc := []string{"不干预原有的选图规则", "工作日清晨与午间偏自然，白天留白，傍晚暖色，周末探索。", "优先极简、留白和低干扰画面", "优先森林、湖泊、蓝绿与自然风光", "优先日落、金色和温暖的照片", "优先低亮度画面，亮度上限 62%", "优先尚未展示的照片", "优先高评分和高清晰度作品"}
		text(48, 348, 734, desc[m], smallFont, 0xe6f2ff)
		text(46, 397, 400, "00:00     ·     "+tr("工作日预览"), smallFont, 0xc2deff)
		text(749, 397, 55, "24:00", smallFont, 0xc2deff)
	case idOffline:
		if !vaultGalleryAllowed() || !slices.Equal(current.Directories, u.roots) {
			return
		}
		text(34, 121, 730, "按名称或标签搜索缓存，离线原图不会参与轮换。", smallFont, muted)
		if len(u.page.Items) == 0 {
			text(60, 248, 710, "此目录没有可用的缓存索引。", boldFont, ink)
		}
		for i, it := range u.page.Items {
			if vaultHidden(it.Path) {
				continue
			}
			x, y := int32(34+194*(i%4)), int32(156+127*(i/4))
			r := grid.area(rect{x, y, x + 185, y + 91})
			box(dc, r, bg, studioLine, 10)
			if img := u.thumbs.get(it.Thumb); img != nil {
				flowRound(dc, r, 10, func() { drawGalleryImage(dc, img, r) })
			} else {
				label(dc, r, fmt.Sprintf("%d × %d", it.W, it.H), smallFont, muted, 1)
			}
			text(x+1, y+91, 183, filepath.Base(it.Path), smallFont, ink)
		}
		text(34, 416, 760, "NAS · 输入已映射的目录（如 Z:\\Photos），复制到所选本机目录的 NAS 子目录。", smallFont, muted)
	case idWorkbench:
		card(70, 234)
		text(45, 86, 714, fmt.Sprintf("CPU  %.2f%%      ·      RAM  %d MiB      ·      %s", u.usage.cpu, u.usage.memory>>20, tr("进程资源")), boldFont, ink)
		for n, line := range strings.SplitN(u.graphics, " | ", 2) {
			prefix := ""
			if n == 0 {
				prefix = tr("显存占用 / 专用容量") + "   "
			}
			text(45, 116+int32(n*26), 720, prefix+line, smallFont, muted)
		}
		card(249, 389)
		text(45, 260, 730, "图库数据库  /  同一 Windows 用户下保存和恢复", boldFont, ink)
		text(45, 347, 730, "恢复先备份当前索引，下次启动生效。照片原件不包含在快照中。", smallFont, muted)
		text(45, 402, 731, "GitHub · ECDSA P-256  +  SHA-256    /    "+tr("系统签名与清单签名独立校验"), smallFont, teal)
	}
	text(33, 516, 772, u.note, smallFont, teal)
}
func init() {
	for zh, en := range map[string]string{
		"请先选择索引快照。": "Select a snapshot first.", "下次启动时恢复此索引？将先备份当前索引。": "Restore at next launch after saving the current index?", "正在校验索引…": "Checking the index…", "下次启动时恢复索引。": "Index restore scheduled for next launch.",
		"清晨": "Morning", "入夜": "Evening", "工作日预览": "Weekday preview", "按名称或标签搜索缓存，离线原图不会参与轮换。": "Search cached filenames or tags. Offline originals are excluded from rotation.",
		"此目录没有可用的缓存索引。": "No indexed images in this folder.", "NAS · 输入已映射的目录（如 Z:\\Photos），复制到所选本机目录的 NAS 子目录。": "NAS · Enter a mapped path (e.g. Z:\\Photos) to copy into the local NAS subfolder.",
		"缓存索引 %d 项  ·  第 %d 页  ·  右上角 ↗ 重新定位目录": "%d cached entries  ·  Page %d  ·  Use ↗ to relink folders",
		"不干预原有的选图规则":                            "Keep existing rules", "不改变目录和相册。会议、锁定和暂停规则始终优先。": "Folders and albums stay unchanged. Safety, locks and pause take priority.",
		"工作日清晨与午间偏自然，白天留白，傍晚暖色，周末探索。": "Nature at dawn and lunch, focus during work, warm evenings and weekend discovery.",
		"优先极简、留白和低干扰画面":               "Favor minimalist, uncluttered scenes", "优先森林、湖泊、蓝绿与自然风光": "Favor forests, lakes and cool natural colors", "优先日落、金色和温暖的照片": "Favor sunsets, gold and warm colors", "优先低亮度画面，亮度上限 62%": "Prefer dark images and cap brightness at 62%", "优先尚未展示的照片": "Favor unseen images",
		"进程资源": "Process usage", "显存占用 / 专用容量": "VRAM use / dedicated capacity", "系统签名与清单签名独立校验": "Publisher and inventory signatures verified separately",
		"图库数据库  /  同一 Windows 用户下保存和恢复":                        "Catalog database  /  Save and restore under the same Windows account",
		"恢复先备份当前索引，下次启动生效。照片原件不包含在快照中。":                        "Restore at next launch after backing up the current index. Originals are excluded.",
		"已保存。选图偏好从下一次轮换开始生效。":                                  "Saved. Your selection preference applies on the next rotation.",
		"诊断仅保存到本机，不包含原片、路径和文件名。":                               "Diagnostics stay local. No images, paths or filenames.",
		"请先在隐私中心选择逐次询问，再单独确认 NAS 读取。":                          "Choose Ask every time in Privacy, then authorize the NAS read.",
		"请填写 Windows 已映射的网络驱动器目录。":                             "Enter a Windows mapped network folder.",
		"仅读取此网络目录并复制到本机。使用当前 Windows 网络登录，不上传照片。继续？\n%s\n→ %s": "Read using your Windows login and copy locally, with no uploads. Continue?\n%s\n→ %s",
		"NAS  ·  已复制 %d  ·  跳过 %d  ·  失败 %d":                   "NAS  ·  Copied %d  ·  Skipped %d  ·  Failed %d",
		"正在导入。关闭窗口将停止，已完成的副本保留。":                               "Importing. Closing stops the import and keeps completed copies.",
		"索引快照已校验并保存。":                                          "Snapshot verified and saved.",
		"请先选择当前虚拟桌面。":                                          "Select This desktop first.", "请重新选择当前虚拟桌面。": "Select the current desktop again.",
		"请检查清晨和入夜顺序，间隔应为 0 至 1440 分钟。": "Check the time range and use an interval of 0 to 1440 minutes.",
	} {
		english[zh] = en
	}
}
