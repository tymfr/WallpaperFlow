package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	jobQueued     = "排队"
	jobPaused     = "已暂停"
	jobRunning    = "进行中"
	jobDone       = "已完成"
	jobCancelled  = "已取消"
	jobFailed     = "需重试"
	jobCuration   = "图片甄选"
	jobQuality    = "质量分析"
	jobDuplicates = "重复分析"
)

type jobSpec struct {
	QuickPick             int           `json:",omitempty"`
	ScreenW               int           `json:",omitempty"`
	ScreenH               int           `json:",omitempty"`
	Pipeline              *pickPipeline `json:",omitempty"`
	OnlyKept              bool          `json:",omitempty"`
	Daily                 bool          `json:",omitempty"`
	SeriesN               int           `json:",omitempty"`
	Virtual               bool          `json:",omitempty"`
	MaxPicks              int           `json:",omitempty"`
	Selectivity           int           `json:",omitempty"`
	Series                bool          `json:",omitempty"`
	AI                    int           `json:",omitempty"` // Zero retains the classic rules and its cache key.
	Source, Destination   string
	Rule                  int
	SkipFlat, Full        bool
	Quality               qualityRules
	Kind                  string
	Retry, Approval, Only string
	Auto                  bool
}
type jobStats struct {
	Accepted                                                             int           `json:",omitempty"`
	Breakdown                                                            pickBreakdown `json:",omitempty"`
	Scanned, Total, Skipped, Copied, Duplicate, Rejected, Failed, Review int
	Message                                                              string
}
type diskJob struct {
	ID, State         string
	Spec              jobSpec
	Created, Finished time.Time
	Stats             jobStats
}
type jobTemplate struct {
	Name string
	Spec jobSpec
}
type taskBook struct {
	Rules     []pickRule     `json:",omitempty"`
	Daily     *dailyPickPlan `json:",omitempty"`
	List      []diskJob
	Defaults  jobSpec
	Templates []jobTemplate
	Watches   []jobSpec
	Limit     int
}
type jobWork struct {
	outputs   []string
	published []pickOutput
	virtual   []string
	sample    string
	cancel    context.CancelFunc
	done      chan struct{}
	update    chan jobStats
	id        string
	want      string
	start     time.Time
	limit     atomic.Int32
	stats     jobStats
	err       error
}
type jobsState struct {
	taskBook
	base        string
	worker      *jobWork
	maintenance *jobMaintenance
	live        bool
	notice      string
	watches     []catWatches
	dirty       []time.Time
	nextPoll    time.Time
	nextDaily   time.Time
	nextRule    time.Time
	revision    uint64
	waiting     int
}

var jobs jobsState
var jobsUI struct {
	window     uintptr
	registered bool
}

func jobsSummary() string {
	if jobs.worker != nil {
		if j := jobs.find(jobs.worker.id); j != nil {
			return fmt.Sprintf("%s %d / %d", tr(j.Spec.Kind), j.Stats.Scanned, j.Stats.Total)
		}
	}
	if jobs.waiting > 0 {
		return fmt.Sprintf(tr("%d 项待处理"), jobs.waiting)
	}
	if len(jobs.Watches) > 0 {
		return fmt.Sprintf(tr("监听 %d 个目录"), len(jobs.Watches))
	}
	if len(jobs.Rules) > 0 {
		return fmt.Sprintf("甄选规则 · %d", len(jobs.Rules))
	}
	if jobs.Daily != nil {
		return tr("每日甄选") + " · " + jobs.Daily.At
	}
	return tr("无等待任务")
}
func (m *jobsState) find(id string) *diskJob {
	for i := range m.List {
		if m.List[i].ID == id {
			return &m.List[i]
		}
	}
	return nil
}
func (m *jobsState) changed() {
	m.revision++
	m.waiting = 0
	for i := range m.List {
		if state := m.List[i].State; state == jobQueued || state == jobPaused {
			m.waiting++
		}
	}
}
func (m *jobsState) save() error {
	m.changed()
	if !m.live {
		return errors.New("任务中心未启动")
	}
	if e := atomicJSON(filepath.Join(m.base, "jobs.json"), m.taskBook); e != nil {
		m.notice = e.Error()
		return e
	}
	return nil
}
func (s jobSpec) validate() error {
	if (s.ScreenW == 0) != (s.ScreenH == 0) || min(s.ScreenW, s.ScreenH) < 0 || max(s.ScreenW, s.ScreenH) > 65535 {
		return errors.New("请重新选择目标屏幕。")
	}
	if s.SeriesN < 0 || s.SeriesN > 99 {
		return errors.New("每个系列保留 1 至 99 张。")
	}
	if s.MaxPicks < 0 || s.MaxPicks > 1000000 || s.Selectivity < 0 || s.Selectivity >= len(pickLevels) {
		return errors.New("请核对甄选强度和数量上限（0–1000000）。")
	}
	if s.AI < 0 || s.AI >= len(pickModes) || !filepath.IsAbs(s.Source) || s.Rule < 0 || s.Rule >= len(curationRules) || !s.Quality.valid() || strings.ContainsRune(s.Source, 0) {
		return errors.New("请核对来源目录、甄选档位和评分权重。")
	}
	if s.OnlyKept && s.Approval == "" {
		return errors.New("请先选择待审核任务")
	}
	if s.Pipeline != nil {
		return s.validatePipeline()
	}
	switch s.Kind {
	case jobCuration:
		if s.Virtual && (!s.Quality.Review || s.Approval != "") {
			return errors.New("虚拟相册任务仅支持先复核。")
		}
		if !s.Virtual && (!filepath.IsAbs(s.Destination) || filepath.Base(s.Destination) != "甄选") {
			return errors.New("请先保存壁纸目录。")
		}
	case jobDuplicates, jobQuality:
		if s.Virtual {
			return errors.New("仅图片甄选支持虚拟相册。")
		}
	default:
		return errors.New("未知任务类型。")
	}
	return nil
}
func (m *jobsState) enqueue(s jobSpec) (string, error) {
	s.Source = filepath.Clean(s.Source)
	if err := s.validate(); err != nil {
		return "", err
	}
	if s.aiEnabled() && !aiModelReady("clip") {
		return "", errors.New(pickModelMissing)
	}
	id := fmt.Sprint(time.Now().UnixNano())
	for m.find(id) != nil {
		id += "1"
	}
	m.List = append(m.List, diskJob{ID: id, State: jobQueued, Spec: s, Created: time.Now()})
	if err := m.save(); err != nil {
		m.List = m.List[:len(m.List)-1]
		m.changed()
		return "", err
	}
	return id, nil
}
func (m *jobsState) closeWatch() {
	for i := range m.watches {
		m.watches[i].close()
	}
	m.watches = nil
	m.dirty = nil
}
func (m *jobsState) resetWatch() {
	m.closeWatch()
	m.dirty = make([]time.Time, len(m.Watches))
	m.watches = make([]catWatches, len(m.Watches))
	for i, s := range m.Watches {
		m.watches[i].start([]string{s.Source})
	}
	m.nextPoll = time.Now().Add(5 * time.Minute)
}
func (m *jobsState) watchTick(now time.Time) {
	for i, s := range m.Watches {
		if m.watches[i].changed() || len(m.watches[i]) == 0 && !now.Before(m.nextPoll) {
			if m.dirty[i].IsZero() {
				m.dirty[i] = now.Add(3 * time.Second)
			}
		}
		if m.dirty[i].IsZero() || now.Before(m.dirty[i]) {
			continue
		}
		if len(m.watches[i]) == 0 {
			m.watches[i].start([]string{s.Source})
		}
		if dest := curatedDir(current.Directories); dest != "" && dest != s.Destination {
			s.Destination = dest
			m.Watches[i] = s
		}
		if slices.ContainsFunc(m.List, func(j diskJob) bool {
			return j.Spec == s && (j.State == jobRunning || j.State == jobQueued || j.State == jobPaused)
		}) {
			continue
		}
		if _, err := m.enqueue(s); err != nil {
			m.notice = err.Error()
		}
		m.dirty[i] = time.Time{}
	}
	if !now.Before(m.nextPoll) {
		m.nextPoll = now.Add(5 * time.Minute)
	}
}
func jobsStart() {
	if jobs.live || appBase == "" {
		return
	}
	jobs = jobsState{base: appBase}
	jobs.Defaults = jobSpec{Kind: jobCuration, SkipFlat: true, Quality: qualityRules{Weights: qualityDefaults, Minimum: 60}}
	if err := readJSON("jobs.json", &jobs.taskBook); err != nil {
		jobs.notice = "任务记录损坏，已停用自动处理。" + err.Error()
		return
	}
	if jobs.Limit < 0 || jobs.Limit > 2 {
		jobs.Limit = 0
	}
	if !jobs.Defaults.Quality.valid() {
		jobs.Defaults.Quality = qualityRules{Weights: qualityDefaults, Minimum: 60}
	}
	for i := range jobs.List {
		j := &jobs.List[i]
		if err := j.Spec.validate(); err != nil {
			j.State = jobFailed
			j.Stats.Message = err.Error()
			continue
		}
		if j.State == jobRunning {
			j.State = jobQueued
		}
	}
	jobs.Watches = slices.DeleteFunc(jobs.Watches, func(s jobSpec) bool { return s.validate() != nil })
	if jobs.Daily != nil && !jobs.Daily.valid() {
		jobs.Daily = nil
		jobs.notice = "请检查每日计划与监听设置。"
	}
	jobs.live = true
	jobs.changed()
	catalogThrottle([3]int{0, 45, 180}[jobs.Limit])
	jobs.resetWatch()
	for i := range jobs.dirty {
		jobs.dirty[i] = time.Now()
	}
}
func jobsStop() {
	closePickReview()
	closePickRules()
	if !jobs.live {
		return
	}
	jobs.closeWatch()
	if w := jobs.maintenance; w != nil {
		w.cancel()
		<-w.done
		jobs.finishMaintenance()
	}
	if w := jobs.worker; w != nil {
		if w.want == "" {
			w.want = jobQueued
		}
		w.cancel()
		<-w.done
		jobs.finish(w)
	}
	jobs.live = false
}
func jobsPrivate() {
	closePickReview()
	closePickRules()
	if jobs.maintenance != nil {
		jobs.maintenance.cancel()
	}
	if jobsUI.window != 0 {
		user.NewProc("DestroyWindow").Call(jobsUI.window)
	}
	if w := jobs.worker; w != nil && w.want == "" {
		w.want = jobQueued
		w.cancel()
	}
}
func (m *jobsState) finish(w *jobWork) {
	w.cancel()
	m.worker = nil
	j := m.find(w.id)
	if j == nil {
		return
	}
	j.Stats = w.stats
	if w.err != nil && !errors.Is(w.err, context.Canceled) {
		j.Stats.Message = w.err.Error()
	}
	j.State = jobDone
	switch {
	case w.want != "":
		j.State = w.want
	case w.err != nil || w.stats.Failed > 0:
		j.State = jobFailed
	}
	if j.State != jobQueued && j.State != jobPaused {
		j.Finished = time.Now()
	}
	m.notice = fmt.Sprintf("%s%s，新增 %d，待复核 %d，失败 %d", j.Spec.Kind, j.State, j.Stats.Copied, j.Stats.Review, j.Stats.Failed)
	if j.Spec.Pipeline != nil && w.want == "" && w.err == nil {
		m.finishPipeline(j, w)
	} else if j.Spec.Virtual && w.want == "" && w.err == nil && len(w.virtual) > 0 && !(j.Spec.Auto && !j.Spec.Daily && j.Stats.Skipped == j.Stats.Scanned) {
		if err := saveVirtualPicks(j, w.virtual); err != nil {
			m.notice = "名单已保留，可在明细中重试保存相册。" + err.Error()
			j.Stats.Message = m.notice
		} else {
			m.notice = fmt.Sprintf("已保存虚拟相册 · %d 张，未复制文件", len(w.virtual))
		}
	}
	if !j.Spec.Daily && j.Spec.Auto && j.State == jobDone && j.Stats.Skipped == j.Stats.Scanned && j.Stats.Copied == 0 && !j.Spec.Quality.Best {
		m.List = slices.DeleteFunc(m.List, func(item diskJob) bool { return item.ID == w.id })
		m.notice = "自动监听 · 无变化"
	}
	_ = m.save()
}
func (m *jobsState) control(id, action string) error {
	j := m.find(id)
	if j == nil {
		return errors.New("请先选中任务。")
	}
	if w := m.worker; w != nil && w.id == id {
		if action != jobPaused && action != jobCancelled {
			return errors.New("运行中可暂停或取消。")
		}
		w.want = action
		w.cancel()
		return nil
	}
	switch action {
	case jobPaused:
		if j.State != jobQueued {
			return errors.New("只可暂停排队或进行中的任务。")
		}
		j.State = action
	case jobQueued:
		if j.State != jobPaused {
			return errors.New("请选择已暂停任务。")
		}
		j.State = action
	case jobCancelled:
		if j.State != jobQueued && j.State != jobPaused {
			return errors.New("该任务已经结束。")
		}
		j.State = action
		j.Finished = time.Now()
	case "优先":
		if j.State != jobQueued {
			return errors.New("只可提前排队中的任务。")
		}
		item := *j
		m.List = slices.DeleteFunc(m.List, func(e diskJob) bool { return e.ID == id })
		m.List = slices.Insert(m.List, 0, item)
	default:
		return errors.New("未知操作。")
	}
	return m.save()
}
func (m *jobsState) dispatch() {
	if !m.live || m.worker != nil || privateMode() || vaultLocked() {
		return
	}
	for i := range m.List {
		j := &m.List[i]
		if j.State != jobQueued {
			continue
		}
		if (j.Spec.Daily || j.Spec.Pipeline != nil) && !dailyLocal(j.Spec) {
			j.State = jobPaused
			j.Stats.Message = "请检查本机来源目录和甄选目标。"
			m.notice = j.Stats.Message
			_ = m.save()
			continue
		}
		j.State = jobRunning
		if err := m.save(); err != nil {
			j.State = jobPaused
			m.changed()
			return
		}
		ctx, cancel := context.WithCancel(context.Background())
		w := &jobWork{sample: portraitRoot(), id: j.ID, cancel: cancel, start: time.Now(), done: make(chan struct{}), update: make(chan jobStats, 1)}
		for _, rule := range m.Rules {
			if !rule.Spec.Virtual && rule.Spec.Destination != "" {
				w.outputs = append(w.outputs, rule.Spec.Destination)
			}
		}
		w.limit.Store(int32(m.Limit))
		m.worker = w
		spec, base := j.Spec, m.base
		screens := curationScreens(displays.screens)
		excluded := slices.Clone(prefs.Excluded)
		go func() {
			defer close(w.done)
			w.stats, w.err = managedJob(ctx, w, base, spec, screens, excluded)
		}()
		return
	}
}
func jobsTick() {
	if !jobs.live {
		return
	}
	jobs.finishMaintenance()
	if w := jobs.worker; w != nil {
		select {
		case <-w.done:
			jobs.finish(w)
			if j := jobs.find(w.id); j != nil && w.want == "" && !privateMode() && !vaultLocked() && services && trayReady {
				notifyJobResult(j)
			}
			if w.stats.Copied > 0 && services && !privateMode() {
				rescan()
			}
		case progress := <-w.update:
			if j := jobs.find(w.id); j != nil {
				j.Stats = progress
			}
		default:
		}
	}
	if !privateMode() && !vaultLocked() {
		now := time.Now()
		jobs.ruleTick(now)
		jobs.dailyTick(now)
		jobs.watchTick(now)
		if jobs.waiting > 0 {
			jobs.dispatch()
		}
	}
	if jobsUI.window != 0 {
		refreshJobs()
	}
}
func openJobs() error {
	if privateMode() {
		return nil
	}
	if !jobs.live {
		return fmt.Errorf("任务中心不可用。%s", jobs.notice)
	}
	return showJobs()
}
