package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func privacyResetOnStart(base string) error {
	marker := filepath.Join(base, "reset-next.json")
	var request struct{ Reset bool }
	raw, e := privacyReadFile(marker)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if json.Unmarshal(raw, &request) != nil || !request.Reset {
		return errPrivateData
	}
	// Keep originals, encrypted vault, recovery ledger and manual snapshots.
	// The request is consumed before loading settings under the singleton lock.
	for _, name := range append(append([]string{}, archiveFiles...), viewerPositionFile, "playback.json", "daily.json", "jobs.json", "privacy.json", "maintenance.json", "welcome-draft.json", "pending-restore.json", pendingIndex, ticketFile, "before-import.json", "privacy-audit.json", "sync-preview.json", portraitSeedName, "contour.json", coachData, syncFile110) {
		for _, suffix := range []string{"", ".bak"} {
			if e = removePrivateFile(filepath.Join(base, name+suffix)); e != nil {
				return e
			}
		}
	}
	if err := photoLibraryClear(base); err != nil {
		return err
	}
	if err := pDiscard20(base, pAll20); err != nil {
		return err
	}
	if err := peopleClear(base); err != nil {
		return err
	}
	if err := removePrivateFile(filepath.Join(base, peoplePolicy)); err != nil {
		return err
	}
	return os.Remove(marker)
}
func removePrivateFile(path string) error {
	if !privacyLocalPath(path) {
		return errLocalOnly
	}
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() {
		return errLocalOnly
	}
	return os.Remove(path)
}
func privacyFileSize(name string) int64 {
	path := dataPath(name)
	if !privacyLocalPath(path) {
		return 0
	}
	if st, err := os.Lstat(path); err == nil && st.Mode().IsRegular() {
		return st.Size()
	}
	return 0
}
func privacyPurgeHistory() error {
	if product.saving != nil {
		return errors.New("请等待当前备份完成。")
	}
	forgetViewerHistory()
	for _, list := range allLists() {
		list.history = nil
		list.forward = nil
	}
	albumStarted = nil
	labTimeline = nil
	closeWallLab()
	closeJournal()
	desk.stats.Played = 0
	desk.stats.Date = ""
	checkpoint()
	updateNavigation()
	for _, name := range []string{viewerPositionFile, viewerPositionFile + ".bak", "daily.json", "journal.json", "playback.json.bak"} {
		if e := removePrivateFile(dataPath(name)); e != nil {
			return e
		}
	}
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	if e := c.db.query("BEGIN IMMEDIATE", nil); e != nil {
		return e
	}
	var changed []*catalogRow
	for _, r := range c.rows {
		if r.Plays == 0 && r.LastPlayed == 0 && r.Feedback == [4]int{} && r.Snooze == 0 {
			continue
		}
		next := *r
		next.Plays, next.LastPlayed, next.Feedback, next.Snooze = 0, 0, [4]int{}, 0
		if e := c.db.save(&next); e != nil {
			_ = c.db.query("ROLLBACK", nil)
			return e
		}
		changed = append(changed, r)
	}
	if e := c.db.query("COMMIT", nil); e != nil {
		_ = c.db.query("ROLLBACK", nil)
		return e
	}
	for _, r := range changed {
		r.Plays, r.LastPlayed, r.Feedback, r.Snooze = 0, 0, [4]int{}, 0
	}
	c.revision.Add(1)
	return nil
}
func privacyForget() error {
	if aiStatus().Running || galleryAI.task != nil || jobs.worker != nil {
		return errors.New("请先结束当前分析和甄选任务。")
	}
	if e := privacyPurgeHistory(); e != nil {
		return e
	}
	if e := aiResetProfile(); e != nil {
		return e
	}
	pInvalidate20()
	personalClose20()
	if e := pDiscard20(appBase, 1<<pFeedback20|1<<pRating20); e != nil {
		return e
	}
	if e := privacyClearAudit(); e != nil {
		return e
	}
	logLock.Lock()
	defer logLock.Unlock()
	for _, suffix := range []string{"", ".1", ".2"} {
		if e := removePrivateFile(dataPath("logs/events.log" + suffix)); e != nil {
			return e
		}
	}
	return nil
}
func privacyReview() string {
	findings := 0
	for _, dir := range activeDirs() {
		if !privacyLocalPath(dir) {
			findings++
		}
	}
	if !privacyLocalPath(appBase) {
		findings++
	}
	for _, file := range []string{"settings.json", "preferences.json", "ai-settings.json", "taste.json", "privacy.json", "portrait.json", "playback.json", "contour.json", "dna.json", "frame-memory.json", viewerPositionFile, indexKeyName} {
		f := dataPath(file)
		if !privacyLocalPath(f) {
			findings++
			continue
		}
		b, e := os.Open(f)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			findings++
			continue
		}
		var head [len(privateHeader)]byte
		_, e = b.Read(head[:])
		b.Close()
		if e != nil || string(head[:]) != privateHeader {
			findings++
		}
	}
	if findings > 0 {
		return tr("存在未加密配置或外部路径，请检查目录与迁移状态。")
	}
	return tr("检查通过。已检查图库根目录和现有配置的加密标识。")
}
func privacyLogText() string {
	netGate.Lock()
	defer netGate.Unlock()
	trimAuditLocked()
	lines := []string{}
	for i := len(netGate.events) - 1; i >= 0; i-- {
		event := netGate.events[i]
		what := "下载通用模型"
		if event.Purpose == networkLAN {
			state := "已阻止"
			if event.Allowed {
				state = "已授权"
			}
			lines = append(lines, event.At.Local().Format(time.DateTime)+"     LAN     "+tr("局域网同享")+"     "+tr(state))
			continue
		}
		if event.Purpose == networkSync {
			state := "已阻止"
			if event.Allowed {
				state = "已授权"
			}
			lines = append(lines, event.At.Local().Format(time.DateTime)+"     FTP / SFTP     "+tr("文件同步")+"     "+tr(state))
			continue
		}
		if event.Purpose == networkUpdate {
			what = "版本检查与更新"
		}
		state := "已阻止"
		if event.Allowed {
			state = "已授权"
		}
		if event.Host != "" {
			res := fmt.Sprintf("HTTP %d", event.Status)
			if event.Status == 0 {
				res = tr("连接失败")
			}
			lines = append(lines, event.At.Local().Format(time.DateTime)+"   "+event.Host+"   "+tr(what)+"   "+res)
			continue
		}
		lines = append(lines, event.At.Local().Format(time.DateTime)+"     GitHub     "+tr(what)+"     "+tr(state))
	}
	if len(lines) == 0 {
		return tr("保留期内没有联网授权或拦截记录。")
	}
	return strings.Join(lines, "\r\n")
}
