package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// One local schedule is captured with the queue in jobs.json. Day keys use
// civil time, not 24-hour durations: a repeated clock hour cannot run twice,
// and a skipped hour catches up on the first tick after it.
type dailyPickPlan struct {
	At, First, Last string
	Spec            jobSpec
}

func dailyClock(at string) bool {
	_, err := time.Parse("15:04", at)
	return len(at) == 5 && err == nil
}

func (p dailyPickPlan) valid() bool {
	if !dailyClock(p.At) || !p.Spec.Daily || !p.Spec.Auto || p.Spec.Full || p.Spec.Kind != jobCuration || p.Spec.Retry != "" || p.Spec.Approval != "" || p.Spec.Only != "" || p.Spec.validate() != nil {
		return false
	}
	if _, err := time.Parse(time.DateOnly, p.First); err != nil {
		return false
	}
	if p.Last != "" {
		if _, err := time.Parse(time.DateOnly, p.Last); err != nil {
			return false
		}
	}
	return true
}

func (p dailyPickPlan) due(now time.Time) string {
	if now.Format("15:04") < p.At {
		now = now.AddDate(0, 0, -1)
	}
	day := now.Format(time.DateOnly)
	if day < p.First || day <= p.Last {
		return ""
	}
	return day
}

func (m *jobsState) watchedSource(source string) bool {
	for _, w := range m.Watches {
		if catKey(w.Source) == catKey(source) {
			return true
		}
	}
	return false
}

func (m *jobsState) activeSource(source string) bool {
	for _, j := range m.List {
		if (j.State == jobQueued || j.State == jobRunning || j.State == jobPaused) && catKey(j.Spec.Source) == catKey(source) {
			return true
		}
	}
	return false
}

func dailyLocal(spec jobSpec) bool {
	if vaultHidden(spec.Source) || !privacyLocalPath(spec.Source) || filepath.Base(spec.Source) == "甄选" {
		return false
	}
	info, e := os.Stat(spec.Source)
	if e != nil || !info.IsDir() {
		return false
	}
	if spec.Pipeline != nil {
		return pipelineLocal(spec)
	}
	if spec.Virtual {
		return true
	}
	// A copied plan must not silently write to a different drive after
	// the user changes their first wallpaper directory.
	return len(current.Directories) > 0 && catKey(spec.Destination) == catKey(curatedDir(current.Directories)) &&
		!vaultHidden(spec.Destination) && privacyLocalPath(spec.Destination) && !pathUnder(spec.Source, []string{spec.Destination})
}

func (m *jobsState) replaceDaily(next *dailyPickPlan) error {
	old := m.Daily
	m.Daily = next
	if err := m.save(); err != nil {
		m.Daily = old
		return err
	}
	m.nextDaily = time.Time{}
	return nil
}

func (m *jobsState) scheduleDaily(s jobSpec, at string, now time.Time) error {
	if privateMode() || vaultLocked() {
		return errors.New("请先解锁")
	}
	if !dailyClock(at) {
		return errors.New("请输入 24 小时时间，例如 08:30。")
	}
	s.Source = filepath.Clean(s.Source)
	s.Daily, s.Auto, s.Full = true, true, false
	s.Retry, s.Approval, s.Only = "", "", ""
	if s.Virtual {
		s.Quality.Review = true
		s.Destination = ""
	}
	if s.Kind != jobCuration {
		return errors.New("每日计划只支持图片甄选。")
	}
	if err := s.validate(); err != nil {
		return err
	}
	if m.watchedSource(s.Source) {
		return errors.New("同一来源不能同时监听和定时甄选。")
	}
	if !dailyLocal(s) {
		return errors.New("请检查本机来源目录和甄选目标。")
	}
	if s.aiEnabled() && !aiModelReady("clip") {
		return errors.New(pickModelMissing)
	}
	first := now
	if now.Format("15:04") > at {
		first = now.AddDate(0, 0, 1)
	}
	next := &dailyPickPlan{At: at, First: first.Format(time.DateOnly), Spec: s}
	if old := m.Daily; old != nil && catKey(old.Spec.Source) == catKey(s.Source) {
		next.Last = old.Last
	}
	return m.replaceDaily(next)
}

func (m *jobsState) dailyTick(now time.Time) {
	p := m.Daily
	if p == nil || !m.live || privateMode() || vaultLocked() || m.maintenance != nil || now.Before(m.nextDaily) {
		return
	}
	day := p.due(now)
	if day == "" {
		m.nextDaily = now.Truncate(time.Minute).Add(time.Minute)
		return
	}
	m.nextDaily = now.Add(time.Minute)
	s := p.Spec
	if !p.valid() || m.watchedSource(s.Source) {
		m.notice = "请检查每日计划与监听设置。"
		return
	}
	if m.activeSource(s.Source) {
		return
	}
	if !dailyLocal(s) {
		m.notice = "每日甄选等待本机目录可用"
		return
	}
	// The marker and queued job are committed together in enqueue. A
	// failed save rolls both back, so startup recovery can retry safely.
	old := p.Last
	p.Last = day
	if _, err := m.enqueue(s); err != nil {
		p.Last = old
		m.notice = err.Error()
		return
	}
	m.notice = "每日甄选已排队"
}

func (s jobSpec) seriesLimit() int { return max(1, s.SeriesN) }

func (s jobSpec) rejudge() jobSpec {
	s.Pipeline = nil
	s.OnlyKept = false
	s.Retry, s.Only, s.Approval = "", "", ""
	s.Auto, s.Daily, s.Full = false, false, false
	s.Kind, s.Virtual, s.Destination = jobCuration, true, ""
	s.Quality.Review = true
	if s.AI != pickPortrait && s.AI != pickPersonal && s.AI != pickStudio {
		s.AI = pickPersonal
		s.Quality.Weights = personalWeights
	}
	return s
}

func showDailyPlan() {
	at := "08:30"
	virtual := true
	title := tr("无每日计划")
	if p := jobs.Daily; p != nil {
		at, virtual = p.At, p.Spec.Virtual
		title = fmt.Sprintf("%s · %s", p.At, filepath.Base(p.Spec.Source))
	}
	setText(jobView.clock, at)
	setTick(jobView.dailyVirtual, virtual)
	setText(jobView.dailyInfo, title)
}

func init() {
	for zh, en := range map[string]string{
		"每日计划":   "Daily",
		"默认仅建相册": "Album only",
		"保存计划":   "Save plan",
		"读取计划":   "Load plan",
		"清除计划":   "Clear plan",
		"每日甄选":   "Daily picks",
		"无每日计划":  "No daily plan",
		"计划按本机时间增量甄选，错过后启动补跑一次。": "Local daily scan. On restart, catch up once.",
		"按审美重评":  "Re-evaluate",
		"同系列保留前": "Top per series",
		"张":      "photos",
		"请输入 24 小时时间，例如 08:30。": "Enter a 24-hour time, e.g. 08:30.",
		"每个系列保留 1 至 99 张。":      "Keep 1–99 photos per series.",
		"请检查本机来源目录和甄选目标。":       "Check the local source and destination.",
		"每日计划只支持图片甄选。":          "Daily plans require a curation task.",
		"同一来源不能同时监听和定时甄选。":      "Choose either a folder watch or a daily plan for this source.",
		"请检查每日计划与监听设置。":         "Check daily plan and folder watches.",
		"每日甄选等待本机目录可用":          "Waiting for a local folder",
		"每日甄选已排队":               "Daily picks queued",
		"已保存每日增量甄选计划":           "Daily plan saved",
		"已清除每日计划，现有任务保留":        "Plan cleared. Existing jobs kept.",
		"请先保存每日计划。":             "Save a daily plan first.",
		"该来源已有未结束任务。":           "An unfinished job already uses this folder.",
		"按最新个人评分与本机模型重新甄选整个来源目录？仅生成虚拟相册，原文件和旧报告保留。": "Re-evaluate the source folder with current ratings and local models? Only a new virtual album will be created.",
		"保存每日增量计划？将替换已有计划，按当前设置复制入选文件。":             "Replace the daily plan and copy selected files using these settings?",
		"替换已有每日甄选计划？": "Replace the existing daily plan?",
	} {
		english[zh] = en
	}
}
