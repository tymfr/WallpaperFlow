package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"photo-rotator/internal/release"
	"slices"
	"strings"
	"time"
	"unsafe"
)

const (
	idProductCenter = 4780
	centerW         = 760
	centerH         = 532
	centerClass     = "WallpaperFlowResourceCenter"
)
const (
	pcSystem = 5700 + iota
	pcBackup
	pcUpdate
	pcTaste
	pcHealth
	pcJournal
	pcMode
	pcCap
	pcLow
	pcClean
	pcDatabase
	pcInterval
	pcKeep
	pcFiles
	pcSave
	pcRestore
	pcFolder
	pcCheck
	pcDownload
	pcNow
	pcFetch
	pcInstall
	pcHistory
	pcFallback
	pcSilent
)

type productUI struct {
	h, tab   uintptr
	controls map[uintptr]uintptr
	sample   usageSample
	monitor  resourceMonitor
	next     time.Time
	names    []string
}

var center *productUI
var centerRegistered bool

func productCenterWindow() uintptr {
	if center != nil {
		return center.h
	}
	return 0
}
func openProductCenter() error {
	if privateMode() {
		return nil
	}
	if center == nil {
		if !centerRegistered {
			if e := register(centerClass, productProc, whiteBrush); e != nil {
				return e
			}
			centerRegistered = true
		}
		h, e := centered(centerClass, "拾景  ·  "+tr("资源中心"), centerW, centerH, 0x02ca0000)
		if e != nil {
			return e
		}
		setupProduct(h)
	}
	displayForm(center.h)
	return nil
}
func setupProduct(h uintptr) {
	u := &productUI{h: h, tab: pcSystem, controls: map[uintptr]uintptr{}, sample: sampleUsage(usageSample{})}
	center = u
	setWindowIcons(h)
	themeFrame(h)
	p := product.conf
	btn := func(id uintptr, s string, x, y, w int32) {
		u.controls[id] = formControl(h, "BUTTON", tr(s), 0x1000b, x, y, w, 35, id)
	}
	combo := func(id uintptr, list []string, sel int, x, y, w int32) {
		u.controls[id] = formCombo(h, x, y, w, list, id)
		setSelection(u.controls[id], sel)
	}
	check := func(id uintptr, s string, tick bool, x, y, w int32) {
		u.controls[id] = formControl(h, "BUTTON", tr(s), 0x10003, x, y, w, 30, id)
		setTick(u.controls[id], tick)
	}
	for i, s := range []string{"性能与缓存", "自动备份", "GitHub 更新"} {
		btn(pcSystem+uintptr(i), s, 295+int32(i)*148, 18, 139)
	}
	for i, s := range []string{"审美训练", "图库健康中心", "今日画报"} {
		btn(pcTaste+uintptr(i), s, 22+int32(i)*163, 477, 154)
	}
	btn(2, "关闭", 611, 477, 126)
	combo(pcMode, []string{"极致节能", "智能节能", "均衡模式", "高性能模式"}, p.Mode, 45, 256, 193)
	combo(pcCap, []string{"128 MiB", "256 MiB", "512 MiB", "1 GiB", "2 GiB", "4 GiB"}, slices.Index(cacheSizes, p.CacheMiB), 232, 327, 172)
	check(pcLow, "关闭动画与额外特效", p.LowEffects, 468, 255, 244)
	btn(pcClean, "清理缩略图", 537, 322, 176)
	btn(pcDatabase, "检查并修复", 537, 412, 176)
	combo(pcInterval, []string{"关闭", "每小时", "每 6 小时", "每天", "每周"}, slices.Index(backupIntervals, p.BackupHours), 44, 194, 200)
	combo(pcKeep, []string{"7", "14", "30"}, slices.Index(backupRetention, p.Keep), 272, 194, 130)
	btn(pcSave, "立即备份", 499, 188, 210)
	combo(pcFiles, nil, 0, 44, 309, 422)
	btn(pcRestore, "恢复选定版本", 499, 304, 210)
	btn(pcFolder, "打开备份目录", 499, 355, 210)
	check(pcCheck, "每天检查 GitHub 正式版", p.Check, 43, 157, 319)
	check(pcDownload, "自动下载并校验更新包", p.Download, 379, 157, 325)
	check(pcSilent, "退出时安装同一发行者签名的更新", p.Silent && release.Pinned(), 43, 195, 561)
	btn(pcNow, "检查更新", 44, 311, 180)
	btn(pcFetch, "下载并校验", 235, 311, 201)
	btn(pcInstall, "打开安装程序", 447, 311, 256)
	btn(pcHistory, "离线更新与版本记录", 44, 371, 275)
	btn(pcFallback, "一键回退 · 隔离运行上一版", 334, 371, 369)
	productArchives()
	u.layout()
	productMeasure(false)
}
func productArchives() {
	if center == nil {
		return
	}
	center.names = archiveList(appBase)
	var labels []string
	for _, file := range center.names {
		t, _ := time.Parse("20060102-150405.000000000", strings.TrimSuffix(file, ".json"))
		labels = append(labels, t.Local().Format("2006-01-02   15:04:05.000"))
	}
	if len(labels) == 0 {
		labels = []string{tr("暂无本地备份")}
	}
	setRawChoices(center.controls[pcFiles], labels)
}
func (u *productUI) layout() {
	for id, h := range u.controls {
		show := id <= pcJournal || id >= pcMode && id < pcInterval && u.tab == pcSystem || id >= pcInterval && id < pcCheck && u.tab == pcBackup || id >= pcCheck && u.tab == pcUpdate
		deskShow(h, show)
		if id >= pcSystem && id <= pcUpdate {
			user.NewProc("InvalidateRect").Call(h, 0, 0)
		}
	}
	productRefresh(time.Now().Add(time.Second))
}
func productRefresh(now time.Time) {
	u := center
	if u == nil || now.Before(u.next) {
		return
	}
	u.next = time.Now().Add(time.Second)
	if u.tab == pcSystem {
		if u.sample.at.IsZero() || time.Since(u.sample.at) >= 800*time.Millisecond {
			u.sample = sampleUsage(u.sample)
		}
		if u.monitor.count == 0 || u.sample.at != u.monitor.history[len(u.monitor.history)-1].at {
			u.monitor.update(u.sample.at, u.sample)
		}
	}
	enable := func(id uintptr, on bool) {
		v := uintptr(0)
		if on {
			v = 1
		}
		user.NewProc("EnableWindow").Call(u.controls[id], v)
	}
	enable(pcClean, product.sizing == nil)
	enable(pcDatabase, product.inspecting == nil)
	enable(pcRestore, len(u.names) > 0 && product.saving == nil)
	enable(pcSave, product.saving == nil)
	enable(pcCheck, networkPolicy().allows(networkUpdate, false))
	enable(pcDownload, product.conf.Check && networkPolicy().allows(networkUpdate, false))
	enable(pcSilent, release.Pinned() && product.conf.Download && networkPolicy().allows(networkUpdate, false))
	enable(pcNow, product.checking == nil)
	enable(pcFetch, product.checking == nil)
	enable(pcInstall, product.checking == nil && product.version.Path != "")
	user.NewProc("InvalidateRect").Call(u.h, 0, 0)
}
func (u *productUI) action(id uintptr) error {
	if privateMode() {
		return nil
	}
	p := product.conf
	switch id {
	case 2:
		user.NewProc("DestroyWindow").Call(u.h)
	case pcSystem, pcBackup, pcUpdate:
		u.tab = id
		u.layout()
	case pcTaste:
		return openTaste()
	case pcJournal:
		return openJournal()
	case pcHealth:
		return openHealth()
	case pcMode, pcCap, pcInterval, pcKeep, pcCheck, pcDownload, pcLow, pcSilent:
		p.Mode = selected(u.controls[pcMode])
		p.CacheMiB = cacheSizes[selected(u.controls[pcCap])]
		p.LowEffects = ticked(u.controls[pcLow])
		p.BackupHours = backupIntervals[selected(u.controls[pcInterval])]
		p.Keep = backupRetention[selected(u.controls[pcKeep])]
		p.Check = ticked(u.controls[pcCheck])
		p.Download = p.Check && ticked(u.controls[pcDownload])
		p.Silent = p.Download && release.Pinned() && ticked(u.controls[pcSilent])
		setTick(u.controls[pcSilent], p.Silent)
		setTick(u.controls[pcDownload], p.Download)
		if err := productApply(p); err != nil {
			return err
		}
	case pcDatabase:
		if product.inspecting == nil && albumConfirm(u.h, tr("检查图库、AI 特征和甄选数据库？仅修复可重建的缓存和索引，先备份到本机 IndexRecovery。原图、评分和偏好保持不变。")) && center == u && !privateMode() {
			productInspect()
		}
	case pcClean:
		if albumConfirm(u.h, tr("清理本机缩略图？预览会按需读取原图。收藏、模型、评分与原图都会保留。")) && center == u && !privateMode() {
			productMeasure(true)
		}
	case pcSave:
		productSave(true)
	case pcFolder:
		dir, e := archiveFolder(appBase, true)
		if e != nil {
			return e
		}
		return openLocal(dir)
	case pcRestore:
		i := selected(u.controls[pcFiles])
		if i >= len(u.names) || product.saving != nil {
			return nil
		}
		e := scheduleRestore(appBase, u.names[i], catalogLive.Load(), p.Keep, func(favs, tags int) bool {
			return albumConfirm(u.h, fmt.Sprintf(tr("此备份有 %d 张收藏、%d 条图片记录。先保存当前配置，在下次启动时恢复所选版本？"), favs, tags)) && center == u && !privateMode()
		})
		productArchives()
		if e != nil {
			return e
		}
		if _, e = os.Stat(filepath.Join(appBase, "pending-restore.json")); e == nil {
			product.backupNote = tr("已安排在下次启动时恢复。")
		}
	case pcNow:
		productCheck(false, false)
	case pcFetch:
		productCheck(true, false)
	case pcInstall:
		return launchGithubUpdate(u.h, product.version)
	case pcFallback:
		return rollbackAction()
	case pcHistory:
		return openRelease()
	}
	if center == u {
		u.next = time.Time{}
		productRefresh(time.Now())
	}
	return nil
}
func (u *productUI) paint(dc uintptr) {
	box(dc, rect{0, 0, centerW, centerH}, bg, bg, 0)
	if privateMode() {
		return
	}
	text := func(s string, x, y, w int32, f, c uintptr) { label(dc, rect{x, y, x + w, y + 29}, tr(s), f, c, 0x8000) }
	text("资源中心", 24, 20, 241, desk.title, ink)
	card := func(y, y2 int32) { box(dc, rect{22, y, 737, y2}, white, studioLine, 15) }
	switch u.tab {
	case pcSystem:
		u.monitor.draw(dc, text)
		card(179, 302)
		text("性能模式", 44, 188, 200, boldFont, ink)
		text([]string{"仅手动分析，限制后台速度并关闭特效", "后台分析等待空闲，手动任务按设置运行", "适度限速，保留电池与全屏保护", "解除额外限速，后台任务仍遵守暂停设置"}[productMode()], 44, 218, 655, smallFont, muted)
		noteBusy := product.diskNote
		if productBusy() {
			noteBusy = tr(productBusyReason())
		}
		text(noteBusy, 261, 255, 202, smallFont, teal)
		card(314, 459)
		d := product.disk
		text("图片缓存上限", 44, 324, 187, boldFont, ink)
		text(fmt.Sprintf(tr("缩略图 %s   ·   渲染 %s"), mib(d.Thumbs), mib(d.Wall)), 44, 355, 659, smallFont, muted)
		text(fmt.Sprintf(tr("模型 %s   ·   AI 索引 %s   ·   独立存储，不计入图片缓存"), mib(d.Models), mib(d.Features)), 44, 379, 661, smallFont, muted)
		note := product.report.summary()
		if product.inspecting != nil {
			note = tr("正在检查数据库…")
		} else if !product.report.When.IsZero() {
			note = product.report.When.Local().Format("01/02 15:04") + "  ·  " + note
		}
		text(note, 44, 416, 488, smallFont, teal)
	case pcBackup:
		card(72, 242)
		text("本机定时备份", 44, 88, 662, boldFont, ink)
		text("包含图片路径、配置、收藏、标签、相册与审美偏好，原图及模型不会复制。", 44, 119, 661, smallFont, muted)
		text("备份频率", 44, 157, 206, font, teal)
		text("保留份数", 272, 157, 176, font, teal)
		card(256, 459)
		text("选择恢复时间", 44, 268, 430, boldFont, ink)
		text("恢复前会额外保存当前配置。", 44, 354, 441, smallFont, muted)
		text(product.backupNote, 44, 409, 666, smallFont, teal)
	case pcUpdate:
		card(72, 242)
		text("WallpaperFlow   ·   "+productVersion, 44, 89, 648, boldFont, ink)
		if release.Pinned() {
			text("GitHub Releases  ·  SHA-256", 44, 123, 650, smallFont, muted)
		} else {
			text("GitHub · ECDSA + SHA-256  /  Windows · "+tr("此版本未签名，安装时需手动确认。"), 44, 123, 650, smallFont, muted)
		}
		card(256, 459)
		text(product.updateNote, 44, 267, 658, font, teal)
		text("安装前再次核验 SHA-256。便携版将打开下载目录。", 44, 416, 659, smallFont, muted)
	}
}
func productProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := center
	if u != nil && h == u.h {
		switch msg {
		case wmDestroy:
			center = nil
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
			fill, fg, edge := uintptr(white), uintptr(ink), uintptr(studioLine)
			if uintptr(d.ID) == u.tab || d.State&1 != 0 {
				fill, fg, edge = 0x087968, white, 0x087968
			}
			if d.State&4 != 0 {
				fg = muted
			}
			if d.State&16 != 0 {
				edge = teal
			}
			back := uintptr(bg)
			if d.ID > pcJournal {
				back = white
			}
			box(d.DC, d.Bounds, back, back, 0)
			box(d.DC, d.Bounds, fill, edge, 10)
			label(d.DC, d.Bounds, editText(d.Window), font, fg, 1)
			return 1
		case wmCommand:
			if w>>16 <= 1 {
				if err := u.action(w & 0xffff); err != nil && center == u {
					popupText(h, err.Error())
				}
			}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
