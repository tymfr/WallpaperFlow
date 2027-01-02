package desktop

import (
	"fmt"
	"slices"
	"unsafe"
)

const (
	idPrivacyCenter = 4781
	privacyClass    = "WallpaperFlowPrivacy"
	privacyW        = 766
	privacyH        = 553
)
const (
	pvOverview = 7500 + iota
	pvNetwork
	pvData
	pvOffline
	pvCheck
	pvVault
	pvSensitive
	pvLock
	pvMode
	pvModels
	pvUpdates
	pvAuto
	pvSync
	pvDays
	pvLog
	pvForgetLog
	pvResources
	pvThumbs
	pvHistory
	pvTaste
	pvAI
	pvBackups
	pvErase
	pvReset
	pvFolder
	pvContour
	pvTransfer
	pvPassword
	pvRepeat
	pvExport
	pvImport
	pvBack
	pvPin
	pvSamples
	pvRatings
	pvOnlyTaste
	pvPeople
)

type privacyUI struct {
	h, page  uintptr
	controls map[uintptr]uintptr
	status   string
}

var privacyView *privacyUI
var privacyRegistered bool

func privacyCenterWindow() uintptr {
	if privacyView == nil {
		return 0
	}
	return privacyView.h
}
func closePrivacyCenter() {
	if h := privacyCenterWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openPrivacyCenter() error {
	if vaultLocked() {
		return vaultPrompt()
	}
	if privateMode() {
		return nil
	}
	if privacyView == nil {
		if !privacyRegistered {
			if err := register(privacyClass, privacyProc, whiteBrush); err != nil {
				return err
			}
			privacyRegistered = true
		}
		h, e := centered(privacyClass, "拾景  ·  "+tr("隐私中心"), privacyW, privacyH, 0x02ca0000)
		if e != nil {
			return e
		}
		setupPrivacy(h)
	}
	displayForm(privacyView.h)
	return nil
}

var privacyModes = []string{"完全离线", "标准 · 每次询问", "自定义权限"}

func setupPrivacy(h uintptr) {
	u := &privacyUI{h: h, page: pvOverview, controls: map[uintptr]uintptr{}}
	privacyView = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, s string, x, y, w int32) {
		u.controls[id] = formControl(h, "BUTTON", tr(s), 0x1000b, x, y, w, 36, id)
	}
	for i, s := range []string{"隐私概览", "网络与记录", "本机数据"} {
		btn(pvOverview+uintptr(i), s, 293+int32(i)*151, 18, 143)
	}
	btn(2, "关闭", 619, 497, 121)
	btn(pvOffline, "一键离线", 542, 127, 164)
	btn(pvCheck, "隐私检查", 39, 371, 113)
	btn(pvPeople, "人物相册", 158, 371, 129)
	btn(pvVault, "应用锁与私人空间", 293, 371, 166)
	btn(pvSensitive, "敏感图片检查", 465, 371, 133)
	btn(pvLock, "立即保护", 604, 371, 118)
	u.controls[pvMode] = formCombo(h, 46, 128, 238, privacyModes, pvMode)
	u.controls[pvDays] = formCombo(h, 417, 245, 159, []string{"1 天", "7 天", "30 天"}, pvDays)
	for i, s := range []string{"模型下载", "版本检查与更新", "允许后台检查", "文件同步与局域网"} {
		id := pvModels + uintptr(i)
		u.controls[id] = formControl(h, "BUTTON", tr(s), 0x10003, 46+int32(i)*169, 174, 168, 29, id)
	}
	u.controls[pvLog] = formControl(h, "EDIT", "", 0x210844, 46, 290, 674, 137, pvLog)
	btn(pvForgetLog, "清空记录", 589, 241, 132)
	btn(pvResources, "更新设置", 566, 111, 148)
	for i, s := range []string{"清理缩略图", "清除播放历史", "重置审美", "清理 AI 索引", "管理备份", "清除使用记录", "重置设置", "本机目录"} {
		btn(pvThumbs+uintptr(i), s, 46+int32(i%4)*171, 293+int32(i/4)*43, 160)
	}
	btn(pvContour, "清除脸型数据", 46, 379, 160)
	btn(pvTransfer, "密码备份与恢复", 217, 379, 205)
	for i, id := range []uintptr{pvPassword, pvRepeat} {
		u.controls[id] = formControl(h, "EDIT", "", 0x8100a0, 220, 203+int32(i)*55, 460, 36, id)
		send(u.controls[id], 0xc5, 128, 0)
	}
	u.controls[pvOnlyTaste] = formControl(h, "BUTTON", tr("仅迁移审美"), 0x10003, 462, 100, 217, 32, pvOnlyTaste)
	btn(pvExport, "保存密码备份", 64, 353, 218)
	btn(pvImport, "从备份恢复", 292, 353, 218)
	btn(pvBack, "返回", 520, 353, 160)
	btn(pvPin, "锁定离线", 387, 111, 165)
	btn(pvSamples, "学习样本", 433, 379, 135)
	btn(pvRatings, "清除评分", 579, 379, 140)
	u.refresh()
}
func (u *privacyUI) refresh() {
	if privacyView != u {
		return
	}
	p := networkPolicy()
	for id, h := range u.controls {
		show := id == pvPeople && u.page == pvOverview || id <= pvData || u.page == pvOverview && id >= pvOffline && id <= pvLock || u.page == pvNetwork && id >= pvMode && id <= pvResources || u.page == pvData && id >= pvThumbs && id <= pvTransfer || u.page == pvTransfer && (id > pvTransfer && id <= pvBack || id == pvOnlyTaste) || u.page == pvNetwork && id == pvPin || u.page == pvData && (id == pvSamples || id == pvRatings)
		deskShow(h, show)
		if id >= pvOverview && id <= pvData {
			user.NewProc("InvalidateRect").Call(h, 0, 0)
		}
	}
	setSelection(u.controls[pvMode], p.Mode)
	state := uintptr(1)
	title := "锁定离线"
	if p.Pinned {
		state = 0
		title = "解除离线锁"
	}
	user.NewProc("EnableWindow").Call(u.controls[pvMode], state)
	setText(u.controls[pvPin], tr(title))
	setSelection(u.controls[pvDays], slices.Index([]int{1, 7, 30}, p.Days))
	for i, b := range []bool{p.Models, p.Updates, p.Automatic, p.FileSync} {
		id := pvModels + uintptr(i)
		enabled := uintptr(0)
		if p.Mode == 2 && (id != pvAuto || p.Updates) {
			enabled = 1
		}
		setTick(u.controls[id], b)
		user.NewProc("EnableWindow").Call(u.controls[id], enabled)
	}
	if u.page == pvNetwork {
		setText(u.controls[pvLog], privacyLogText())
	}
	user.NewProc("InvalidateRect").Call(u.h, 0, 0)
}
func (u *privacyUI) action(id uintptr) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	confirm := func(msg string) bool {
		return albumConfirm(u.h, tr(msg)) && privacyView == u && !privateMode() && !vaultLocked()
	}
	p := networkPolicy()
	u.status = ""
	if u.page == pvTransfer && id != pvExport && id != pvImport && id != pvOnlyTaste {
		clear(vaultEntry(u.controls[pvPassword]))
		clear(vaultEntry(u.controls[pvRepeat]))
	}
	switch id {
	case pvPeople:
		return openPeople(true)
	case pvSamples:
		return openTasteLab()
	case pvRatings:
		if confirm("清除所有审美档案的手动评分、分项负反馈、评测统计和趋势？保留原始 AI 分、对比训练和收藏。") {
			if err := clearRatingsAndTrend(); err != nil {
				return err
			}
			closeTaste()
			closeAIDesk()
			if c := catalogLive.Load(); c != nil {
				c.revision.Add(1)
			}
			refreshPanel()
			u.status = tr("所有档案的评分和评测已清除。")
		}
	case pvContour:
		if confirm("清除本机加密的脸型轮廓比例？照片、评分和其他偏好将保留。") {
			if e := clearContours(); e != nil {
				return e
			}
			u.status = tr("已清除本机脸型数据。")
		}
	case pvOnlyTaste:
	case pvTransfer:
		setTick(u.controls[pvOnlyTaste], false)
		u.page = pvTransfer
	case pvBack:
		u.page = pvData
	case pvExport, pvImport:
		return u.offline(id == pvImport)
	case 2:
		closePrivacyCenter()
	case pvOverview, pvNetwork, pvData:
		u.page = id
		if id == pvData && product.sizing == nil {
			productMeasure(false)
		}
	case pvPin, pvOffline, pvMode, pvModels, pvUpdates, pvAuto, pvSync, pvDays:
		unlock := false
		if id == pvPin {
			if p.Pinned {
				if !confirm("解除离线锁？仍保持完全离线，直到你另外选择联网权限。") {
					return nil
				}
				unlock = true
			}
			p.Pinned = !p.Pinned
		}
		p.Mode = selected(u.controls[pvMode])
		if id == pvOffline || id == pvPin || p.Pinned {
			p.Mode = 0
		}
		p.Models = ticked(u.controls[pvModels])
		p.Updates = ticked(u.controls[pvUpdates])
		p.Automatic = ticked(u.controls[pvAuto])
		p.FileSync = ticked(u.controls[pvSync])
		p.Days = []int{1, 7, 30}[selected(u.controls[pvDays])]
		if e := saveNetworkPolicy(p, unlock); e != nil {
			return e
		}
		if !networkPolicy().allows(networkUpdate, false) && product.conf.Check {
			pc := product.conf
			pc.Check = false
			pc.Download = false
			if e := productApply(pc); e != nil {
				return e
			}
			if center != nil {
				setTick(center.controls[pcCheck], false)
				setTick(center.controls[pcDownload], false)
				setTick(center.controls[pcSilent], false)
			}
		}
		u.status = tr("已应用网络权限，旧授权已撤销。")
	case pvForgetLog:
		if confirm("清空本机联网授权记录？") {
			return privacyClearAudit()
		}
	case pvCheck:
		u.status = privacyReview()
	case pvVault:
		return openVault()
	case pvLock:
		return privacyLockNow()
	case pvSensitive:
		return openSensitive()
	case pvFolder:
		return openLocal(appBase)
	case pvResources, pvBackups:
		if e := openProductCenter(); e != nil {
			return e
		}
		if center != nil {
			center.tab = pcUpdate
			if id == pvBackups {
				center.tab = pcBackup
			}
			center.layout()
		}
	case pvThumbs:
		if product.sizing != nil {
			u.status = tr("缓存任务进行中，请稍后重试。")
			return nil
		}
		if confirm("清理本机缩略图？预览会按需读取原图。收藏、模型、评分与原图都会保留。") {
			productMeasure(true)
			u.status = tr("后台清理中，可在资源中心查看。")
		}
	case pvAI:
		if confirm("清除本地 AI 标签、评分和特征，并关闭自动分析？原图和手动标签会保留。") {
			return aiClearCache()
		}
	case pvTaste:
		if confirm("重置所有审美档案、评分、训练、反馈、评测和人像参考数据？照片、收藏与已有备份保留。") {
			closeTaste()
			return aiResetProfile()
		}
	case pvHistory, pvErase, pvReset:
		msg := "清除播放记录、播放统计与画报记录？已有备份和收藏保留。"
		if id == pvErase {
			msg = "清除播放统计、历史、画报、审美学习及本机日志？已有备份、收藏和照片保留。"
		}
		if id == pvReset {
			msg = "下次启动重置配置、目录、相册、任务与收藏？原图、私人空间、回收记录、模型、索引和已有备份保留。"
		}
		if !confirm(msg) {
			return nil
		}
		if id == pvReset {
			if e := atomicJSON(dataPath("reset-next.json"), struct{ Reset bool }{true}); e != nil {
				return e
			}
			u.status = tr("下次启动时重置。")
			return nil
		}
		if id == pvErase {
			if e := privacyForget(); e != nil {
				return e
			}
		} else if e := privacyPurgeHistory(); e != nil {
			return e
		}
		u.status = tr("已清除选定记录。")
	}
	return nil
}
func (u *privacyUI) paint(dc uintptr) {
	grid := editorGrid(u.h)
	box(dc, grid.area(rect{0, 0, privacyW, privacyH}), bg, bg, 0)
	if privateMode() || vaultLocked() {
		return
	}
	text := func(s string, x, y, w int32, f, c uintptr) {
		label(dc, grid.area(rect{x, y, x + w, y + 30}), tr(s), f, c, 0x8000)
	}
	text("隐私中心", 25, 21, 252, desk.title, ink)
	p := networkPolicy()
	box(dc, grid.area(rect{24, 74, 740, 457}), white, studioLine, 17)
	switch u.page {
	case pvOverview:
		box(dc, grid.area(rect{24, 74, 740, 217}), white, studioLine, 17)
		label(dc, grid.area(rect{45, 95, 103, 151}), "\ue72e", desk.symbol, teal, 1)
		label(dc, grid.area(rect{108, 90, 531, 138}), tr(privacyModes[p.Mode]), desk.title, teal, 0x8000)
		label(dc, grid.area(rect{108, 138, 531, 174}), tr("个性化分析保留在本机"), boldFont, ink, 0x8000)
		label(dc, grid.area(rect{108, 171, 699, 201}), tr("远程同步仅向你授权的服务器传输任务所选文件。"), smallFont, muted, 0x8000)
		syncStatus := "已阻止"
		if p.Mode == 1 {
			syncStatus = "每次询问"
		} else if p.allows(networkSync, true) {
			syncStatus = "已授权"
		}
		for i, txt := range []string{"AI 推理", "配置与定时备份", "文件同步与局域网"} {
			x := int32(46 + i*227)
			text(txt, x, 246, 213, smallFont, muted)
			text([]string{"本地执行", "Windows 账户加密", syncStatus}[i], x, 278, 215, boldFont, teal)
		}
		text("系统壁纸缓存和第三方云盘由相应服务管理，请检查同步设置。", 46, 322, 663, smallFont, muted)
		text("立即保护会切换安全壁纸并隐藏窗口。可在私人空间设置应用锁。", 46, 414, 674, smallFont, muted)
	case pvNetwork:
		text("联网权限", 46, 88, 490, boldFont, ink)
		box(dc, grid.area(rect{46, 222, 719, 223}), studioLine, studioLine, 0)
		text("本机授权记录", 46, 246, 228, boldFont, ink)
		text("保留时间", 305, 246, 105, smallFont, muted)
		text("记录请求域名和 HTTP 状态，不保存网址参数或个人路径。", 46, 425, 672, smallFont, muted)
	case pvTransfer:
		text("密码备份与恢复", 62, 103, 606, boldFont, ink)
		if ticked(u.controls[pvOnlyTaste]) {
			text("仅包含审美档案、评分与训练。不会覆盖新电脑的目录、收藏或权限。", 62, 149, 638, smallFont, muted)
		} else {
			text("包含设置、收藏、偏好及图片记录，不含照片、私人空间或脸型轮廓。", 62, 149, 638, smallFont, muted)
		}
		text("备份密码", 62, 205, 150, font, ink)
		text("再次输入", 62, 260, 150, font, ink)
		text("至少 8 个字符，忘记密码无法恢复。恢复时只需填写第一行。", 62, 305, 633, smallFont, muted)
		text("仅选择可信的本地磁盘。密码备份不受 Windows 账户限制。", 62, 402, 636, smallFont, muted)
	case pvData:
		text("仅管理本机数据", 46, 92, 642, boldFont, ink)
		d := product.disk
		for i, s := range []string{"图库索引", "AI 特征", "模型文件", "图片缓存", "收藏", "定时备份"} {
			x, y := int32(46+i%3*222), int32(126+i/3*61)
			text(s, x, y, 210, smallFont, muted)
			data := ""
			switch i {
			case 0:
				data = mib(privacyFileSize("catalog.sqlite3") + privacyFileSize("catalog.sqlite3-wal"))
			case 1:
				data = mib(d.Features + privacyFileSize(portraitSeedName) + privacyFileSize("contour.json") + privacyFileSize("taste.json"))
			case 2:
				data = mib(d.Models)
			case 3:
				data = mib(d.Thumbs + d.Wall)
			case 4:
				data = fmt.Sprint(len(prefs.Favorites))
			case 5:
				data = fmt.Sprint(len(archiveList(appBase)))
			}
			text(data, x, y+26, 211, boldFont, teal)
		}
		text(indexStatus(), 46, 252, 670, smallFont, muted)
		text("清理不删除原图。旧版备份或已导出副本需另行管理。", 46, 419, 670, smallFont, muted)
	}
	status := u.status
	if status == "" {
		status = tr("完全离线会撤销下载授权，已安装的模型可继续使用。")
		if p.Pinned {
			status = tr("离线已锁定，后台检查与模型下载已阻止。")
		}
	}
	studioWrap(dc, grid.area(rect{26, 488, 600, 540}), status, teal)
}
func privacyProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := privacyView
	if u != nil && h == u.h {
		switch msg {
		case wmDestroy:
			privacyView = nil
			if peopleView != nil {
				peopleView.permissions(false)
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
			fill, fg, edge, base := uintptr(white), uintptr(ink), uintptr(studioLine), uintptr(white)
			id := uintptr(d.ID)
			if id <= pvData {
				base = bg
			}
			if id == pvOffline {
				base = white
			}
			if id == u.page || id == pvLock || d.State&1 != 0 {
				fill, fg, edge = teal, accentText(), teal
			}
			if id == pvReset || id == pvErase {
				fg = 0xcd5b52
			}
			if d.State&16 != 0 {
				edge = teal
			}
			box(d.DC, d.Bounds, base, base, 0)
			box(d.DC, d.Bounds, fill, edge, 10)
			label(d.DC, d.Bounds, editText(d.Window), font, fg, 1)
			return 1
		case wmCommand:
			if w>>16 <= 1 && w&0xffff != pvLog && w&0xffff != pvPassword && w&0xffff != pvRepeat {
				if e := u.action(w & 0xffff); e != nil {
					u.status = tr(e.Error())
				}
				u.refresh()
			}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}

func init() {
	english["个性化分析保留在本机"] = "Analysis stays on this device"
	english["远程同步仅向你授权的服务器传输任务所选文件。"] = "File sync sends selected files to servers you approve."
	english["文件同步与局域网"] = "File sync & LAN"
	english["局域网同享"] = "LAN wallpaper sharing"
	english["锁定离线"] = "Lock offline"
	english["解除离线锁"] = "Unlock offline"
	english["学习样本"] = "Samples"
	english["清除评分"] = "Clear ratings"
	english["所有档案的评分和评测已清除。"] = "Manual ratings removed."
	english["连接失败"] = "Connection failed"
	english["解除离线锁？仍保持完全离线，直到你另外选择联网权限。"] = "Unlock offline mode? You will remain offline until you change network permissions."
	english["清除所有审美档案的手动评分、分项负反馈、评测统计和趋势？保留原始 AI 分、对比训练和收藏。"] = "Delete ratings, reasons, evaluations and trends in all profiles? Original AI scores, comparisons and favorites will be kept."
	english["离线已锁定，后台检查与模型下载已阻止。"] = "Offline lock is on. Background checks and model downloads are blocked."
	english["记录请求域名和 HTTP 状态，不保存网址参数或个人路径。"] = "Only host names and HTTP results are recorded. No URL parameters or private paths."
	english["启用 Hello"] = "Enable Hello"
	english["停用 Hello"] = "Disable Hello"
	english["私密相册可在密码验证后另行启用 Hello。"] = "You can enable Hello separately after entering your private password."
}
