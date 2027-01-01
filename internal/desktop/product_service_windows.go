package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

type productResult struct {
	cache   cacheTotals
	version githubVersion
	err     error
}
type productState struct {
	conf                             productPolicy
	nextInspect                      time.Time
	autoInspect                      bool
	inspecting                       chan databaseReport
	stopInspect                      context.CancelFunc
	report                           databaseReport
	ctx                              context.Context
	cancel                           context.CancelFunc
	stopCheck                        context.CancelFunc
	checking, saving, sizing         chan productResult
	nextCheck, nextSave, nextCache   time.Time
	version                          githubVersion
	disk                             cacheTotals
	updateNote, backupNote, diskNote string
}

var product productState

func productStart() {
	productPressureReset()
	privacyStart(appBase)
	loadSync110()
	peopleStart(appBase)
	startLessonWall()
	p := defaultPolicy
	if readJSON("resources.json", &p) != nil || !p.valid() {
		p = defaultPolicy
	}
	now := time.Now()
	product = productState{conf: p, nextSave: now.Add(time.Minute), nextCache: now.Add(45 * time.Second), nextCheck: now.Add(30 * time.Second)}
	product.nextInspect = now.Add(90 * time.Second)
	if readJSON("database-check.json", &product.report) == nil && !product.report.When.After(now) {
		product.nextInspect = maxDate(product.nextInspect, product.report.When.Add(7*24*time.Hour))
	}
	if databaseRecoveryPending {
		product.nextInspect = now.Add(10 * time.Second)
	}
	var last struct{ Check, Save time.Time }
	if readJSON("maintenance.json", &last) == nil {
		if !last.Check.After(now) {
			product.nextCheck = maxDate(product.nextCheck, last.Check.Add(24*time.Hour))
		}
		if !last.Save.After(now) {
			product.nextSave = maxDate(product.nextSave, last.Save.Add(time.Duration(p.BackupHours)*time.Hour))
		}
	}
	product.updateNote = tr("可手动检查新版本，自动检查默认关闭。")
	product.ctx, product.cancel = context.WithCancel(context.Background())
	performance.Store(&p)
}
func maxDate(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
func productCheckpoint(check bool) {
	var last struct{ Check, Save time.Time }
	_ = readJSON("maintenance.json", &last)
	if check {
		last.Check = time.Now()
	} else {
		last.Save = time.Now()
	}
	_ = atomicJSON(dataPath("maintenance.json"), last)
}
func productPrivate() {
	closeV4Windows()
	if product.stopInspect != nil {
		product.stopInspect()
	}
	clearGallery95()
	closeReport105()
	closeJourney110()
	closeMatch111()
	syncManager.stop()
	if rtWindow != nil {
		user.NewProc("DestroyWindow").Call(rtWindow.h)
	}
	closeRemap111()
	closeShoot110()
	closeAssistant95()
	for _, h := range []uintptr{dirUI105.h, profile95.h, inbox95.h, brief20.h, assetsWindow95()} {
		if h != 0 {
			user.NewProc("DestroyWindow").Call(h)
		}
	}
	closeScoreBrowser()
	clearPickBasket()
	peoplePrivate()
	photoStudioPrivate()
	closePrivacyCenter()
	closeArtGallery()
	closeSensitive()
	closeVault()
	closeJournal()
	closeSpot()
	closeOrganizer()
	closeTaste()
	closeHealth()
	if h := productCenterWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
	if product.stopCheck != nil {
		product.stopCheck()
	}
}
func productStop() {
	if photoStudio != nil {
		_ = photoStudio.flush()
	}
	peopleStop()
	privacyStop()
	productPrivate()
	if product.cancel != nil {
		product.cancel()
	}
	if product.inspecting != nil {
		<-product.inspecting
	}
	for _, ch := range []chan productResult{product.sizing, product.saving, product.checking} {
		if ch != nil {
			<-ch
		}
	}
	product = productState{}
	performance.Store(nil)
	productPressureReset()
}
func productApply(p productPolicy) error {
	if !p.valid() {
		return errors.New(tr("配置数值超出范围。"))
	}
	if !p.Download || !p.Check {
		p.Silent = false
	}
	old := product.conf
	if p == old {
		return nil
	}
	if err := atomicJSON(dataPath("resources.json"), p); err != nil {
		return err
	}
	if old.Mode != p.Mode {
		s := aiStatus()
		s.Economy = p.Mode <= 1
		if p.Mode == 0 {
			s.Auto = false
		}
		if e := aiOptions(s); e != nil {
			_ = atomicJSON(dataPath("resources.json"), old)
			return e
		}
		if p.Mode == 0 && s.Running && s.Total > 0 {
			aiPause(true)
		}
		if p.Mode != 0 {
			aiNewPhotos.Store(true)
		}
	}
	product.conf = p
	performance.Store(&p)
	now := time.Now()
	if p.Check != old.Check || p.Download != old.Download {
		if product.stopCheck != nil {
			product.stopCheck()
		}
		product.nextCheck = now
	}
	if p.CacheMiB != old.CacheMiB {
		product.nextCache = now
	}
	if p.BackupHours != old.BackupHours {
		product.nextSave = now.Add(5 * time.Second)
	}
	return nil
}
func productMeasure(clear bool) {
	if product.sizing != nil || product.ctx == nil {
		return
	}
	ctx, base, c := product.ctx, appBase, catalogLive.Load()
	budget := int64(product.conf.CacheMiB) << 20
	if clear {
		budget = 0
	}
	if safeFolder(filepath.Join(base, "render")) == nil {
		renderPruneForBudget()
	}
	ch := make(chan productResult, 1)
	product.sizing = ch
	product.nextCache = time.Now().Add(10 * time.Minute)
	product.diskNote = tr("正在统计缓存…")
	go func() {
		d, e := measureCaches(ctx, base, budget, c)
		ch <- productResult{cache: d, err: e}
	}()
}
func productSave(manual bool) {
	if product.saving != nil || product.ctx == nil {
		return
	}
	base, c, p := appBase, catalogLive.Load(), product.conf
	product.backupNote = tr("正在备份…")
	ch := make(chan productResult, 1)
	product.saving = ch
	product.nextSave = time.Now().Add(time.Duration(max(1, p.BackupHours)) * time.Hour)
	go func() {
		_, e := archiveWrite(base, c, p.Keep, manual)
		ch <- productResult{err: e}
	}()
}
func productCheck(download, scheduled bool) {
	if product.checking != nil || product.ctx == nil {
		return
	}
	var permit networkPermit
	var e error
	if scheduled {
		permit, e = issuePermit(networkUpdate, false, nil)
	} else {
		permit, e = manualPermit(productCenterWindow(), networkUpdate)
	}
	if e != nil {
		product.updateNote = tr(e.Error())
		return
	}
	ctx, cancel := context.WithTimeout(permit.bind(product.ctx), 30*time.Minute)
	product.stopCheck = cancel
	ch := make(chan productResult, 1)
	product.checking = ch
	product.nextCheck = time.Now().Add(24 * time.Hour)
	product.updateNote = tr("正在查询 GitHub Releases…")
	if download {
		product.updateNote = tr("正在检查版本并下载可用更新…")
	}
	dir := dataPath("updates")
	go func() {
		defer cancel()
		client := githubHTTPClient()
		defer client.CloseIdleConnections()
		v, e := checkGithub(ctx, client, dir, productVersion, download)
		ch <- productResult{version: v, err: e}
	}()
}
func productTick() {
	if product.ctx == nil {
		return
	}
	now := time.Now()
	productPressureTick(now)
	peopleTick(now)
	tickLessonWall(now)
	select {
	case r := <-product.sizing:
		product.sizing = nil
		product.disk = r.cache
		if u := privacyView; u != nil && u.page == pvData {
			u.refresh()
		}
		product.diskNote = ""
		if r.cache.Removed > 0 {
			product.diskNote = fmt.Sprintf(tr("已释放 %s"), mib(r.cache.Removed))
		}
		if r.err != nil {
			product.diskNote = tr("部分缓存暂时不可用。")
		}
	default:
	}
	select {
	case r := <-product.saving:
		product.saving = nil
		if r.err == nil {
			product.backupNote = tr("本地备份已校验。")
			productCheckpoint(false)
			productArchives()
		} else {
			product.backupNote = r.err.Error()
			product.nextSave = now.Add(10 * time.Minute)
			logEvent(appBase, "WARN", "archive.failed")
		}
	default:
	}
	select {
	case r := <-product.checking:
		product.checking = nil
		product.stopCheck = nil
		product.version = r.version
		product.updateNote = tr("当前已是最新正式版。")
		if r.err != nil {
			product.updateNote = tr(r.err.Error())
			product.nextCheck = now.Add(time.Hour)
		} else {
			productCheckpoint(true)
			if r.version.Newer {
				product.updateNote = fmt.Sprintf(tr("发现新版本 %s，可下载更新。"), r.version.Version)
				if r.version.Path != "" {
					product.updateNote = fmt.Sprintf(tr("发现新版本 %s，已通过 SHA-256 校验。"), r.version.Version)
					if r.version.incremental {
						product.updateNote = fmt.Sprintf("已增量更新至安装包 %s，完整校验通过。", r.version.Version)
					}
				}
				if !privateMode() {
					trayNotice("WallpaperFlow", product.updateNote)
				}
			}
		}
	default:
	}
	select {
	case report := <-product.inspecting:
		product.stopInspect()
		product.stopInspect = nil
		product.inspecting = nil
		if !report.When.IsZero() {
			product.report = report
			product.nextInspect = now.Add(7 * 24 * time.Hour)
			_ = atomicJSON(dataPath("database-check.json"), report)
			if len(report.Warnings) > 0 {
				logEvent(appBase, "WARN", "index.check.failed")
			}
			if report.Repaired > 0 {
				aiNewPhotos.Store(true)
				logEvent(appBase, "INFO", "index.repaired")
			}
		} else {
			product.nextInspect = now.Add(time.Minute)
		}
	default:
	}
	if privateMode() || needsSetup {
		return
	}
	if productBusy() {
		if product.autoInspect && product.stopInspect != nil {
			product.stopInspect()
		}
		productRefresh(now)
		return
	}
	tickSync110(now)
	if now.After(product.nextInspect) && product.inspecting == nil && jobs.worker == nil && product.saving == nil && !aiStatus().Running && !vaultLocked() && productMode() != 0 {
		if done, total, _ := catalogTaskStatus(); done >= total {
			productInspect()
			product.autoInspect = product.inspecting != nil
		}
	}
	p := product.conf
	if p.Check && now.After(product.nextCheck) && networkPolicy().allows(networkUpdate, false) {
		productCheck(p.Download, true)
	}
	if p.BackupHours > 0 && now.After(product.nextSave) && catalogLive.Load() != nil {
		if _, err := os.Stat(dataPath("settings.json")); err == nil {
			productSave(false)
		} else {
			product.nextSave = now.Add(time.Minute)
		}
	}
	if now.After(product.nextCache) {
		if done, total, _ := catalogTaskStatus(); done >= total {
			productMeasure(false)
		}
	}
	productRefresh(now)
}

func productInspect() {
	if product.ctx == nil || product.inspecting != nil || !localProtection.Load() || privateMode() || vaultLocked() {
		return
	}
	ctx, cancel := context.WithCancel(product.ctx)
	ch := make(chan databaseReport, 1)
	base := appBase
	product.autoInspect = false
	product.stopInspect, product.inspecting = cancel, ch
	go func() { defer cancel(); ch <- databaseCheck(ctx, base) }()
}
