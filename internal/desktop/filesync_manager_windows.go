package desktop

import (
	"context"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const idFileSync = 28471
const syncSettings = "file-sync.json"

var syncManager syncService
var syncFrequencies = []string{"手动", "每 15 分钟", "每小时", "实时监听"}

type syncSettingsData struct {
	Tasks   []syncTask
	History []string
}
type syncResult struct {
	plan                  syncPreview
	err                   error
	done, skip, identical int
	preview               bool
	index                 int
}
type syncService struct {
	syncSettingsData
	loaded  bool
	due     map[int]time.Time
	watches map[int][]uintptr
	result  chan syncResult
	cancel  context.CancelFunc
	dialog  bool
	meter   *syncMeter
}

func (s *syncService) load() error {
	if s.loaded {
		return nil
	}
	var d syncSettingsData
	if e := readJSON(syncSettings, &d); e != nil {
		return e
	}
	for _, t := range d.Tasks {
		if e := t.validate(); e != nil {
			return e
		}
	}
	s.syncSettingsData = d
	s.loaded = true
	s.due = map[int]time.Time{}
	s.watches = map[int][]uintptr{}
	return nil
}
func (s *syncService) save(d syncSettingsData) error {
	if e := atomicJSON(dataPath(syncSettings), d); e != nil {
		return e
	}
	s.syncSettingsData = d
	return nil
}
func (s *syncService) unwatch(i int) {
	for _, h := range s.watches[i] {
		syscall.NewLazyDLL("kernel32.dll").NewProc("FindCloseChangeNotification").Call(h)
	}
	delete(s.watches, i)
}
func (s *syncService) stop() {
	if syncUI != nil {
		user.NewProc("DestroyWindow").Call(syncUI.h)
	}
	if s.cancel != nil {
		s.cancel()
	}
	for i := range s.watches {
		s.unwatch(i)
	}
}
func (s *syncService) schedule(i int) {
	t := s.Tasks[i]
	s.due[i] = time.Now().Add([]time.Duration{0, 15 * time.Minute, time.Hour, time.Minute}[t.Frequency])
	if t.Frequency != 3 || !privacyLocalPath(t.A) || !privacyLocalPath(t.B) {
		return
	}
	if len(s.watches[i]) != 0 {
		s.due[i] = time.Now().Add(time.Hour)
		return
	}
	for _, path := range []string{t.A, t.B} {
		var subtree uintptr
		if t.Recursive {
			subtree = 1
		}
		h, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("FindFirstChangeNotificationW").Call(uintptr(unsafe.Pointer(wide(path))), subtree, 0x1b)
		if h == ^uintptr(0) {
			s.unwatch(i)
			return
		}
		s.watches[i] = append(s.watches[i], h)
	}
	s.due[i] = time.Now().Add(time.Hour)
}
func (s *syncService) start(i int, preview bool, plan *syncPreview) {
	s.launch(i, preview, plan, true)
}
func (s *syncService) launch(i int, preview bool, plan *syncPreview, manual bool) {
	t := s.Tasks[i]
	var grant networkPermit
	if t.remote() {
		var err error
		grant, err = syncPermission(t, manual)
		if err != nil {
			if syncUI != nil {
				syncUI.notice = err.Error()
				syncUI.refresh()
			}
			return
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan syncResult, 1)
	s.cancel = cancel
	s.result = ch
	if !preview {
		s.schedule(i)
	}
	m := &syncMeter{stats: syncStats{Task: t.Name, Preview: preview, Phase: "比对目录", Started: time.Now()}}
	if plan != nil {
		m.stats.Found = len(plan.Rows) + syncIdenticalCount(plan.Same)
		m.stats.Same = syncIdenticalCount(plan.Same)
	}
	s.meter = m
	ctx = context.WithValue(ctx, syncMeterKey{}, m)
	if u := syncUI; u != nil {
		u.notice = "正在比对目录 · " + t.Name
		u.refresh()
	}
	go func() {
		r := syncResult{preview: preview, index: i}
		if t.remote() {
			r.err = t.runRemote(ctx, grant, plan, &r)
			if ctx.Err() != nil {
				r.err = ctx.Err()
			}
			ch <- r
			return
		}
		if plan == nil && !preview {
			r.plan, r.err = t.compare(ctx, &r)
		} else if plan == nil {
			r.plan, r.err = t.scan(ctx)
		} else {
			r.plan = *plan
			r.identical = syncIdenticalCount(plan.Same)
		}
		if !preview && r.err == nil {
			n, skip, err := r.plan.apply(ctx, t)
			r.done += n
			r.skip, r.err = skip, err
		}
		ch <- r
	}()
}
func (s *syncService) finish(r syncResult) {
	s.cancel()
	s.cancel = nil
	s.result = nil
	var totals syncStats
	if s.meter != nil {
		totals = s.meter.snapshot()
	}
	s.meter = nil
	msg := fmt.Sprintf("完成 %d 项 · 相同 %d · 跳过 %d", r.done, r.identical, r.skip)
	if r.err != nil {
		msg = fmt.Sprintf("已完成 %d 项 · %v", r.done, r.err)
	}
	if r.err == context.Canceled {
		msg = fmt.Sprintf("已取消 · 已完成 %d 项", r.done)
	}
	if !r.preview {
		d := s.syncSettingsData
		d.Tasks = append([]syncTask(nil), s.Tasks...)
		if r.err == nil {
			d.Tasks[r.index].Base = r.plan.Same
		} else if t := &d.Tasks[r.index]; t.remote() && len(r.plan.Same) > 0 {
			// Keep verified matches and completed copies on cancellation. An
			// incomplete scan must never drop the baseline of an unseen file.
			base := maps.Clone(t.Base)
			if base == nil {
				base = map[string]string{}
			}
			for k, v := range r.plan.Same {
				if strings.HasPrefix(k, syncAlias) {
					continue
				}
				base[k] = v
				if alias := r.plan.Same[syncAlias+k]; alias != "" {
					base[syncAlias+k] = alias
				} else {
					delete(base, syncAlias+k)
				}
			}
			t.Base = base
		}
		entry := time.Now().Format("01-02 15:04") + "  " + d.Tasks[r.index].Name + "  " + msg
		if d.Tasks[r.index].remote() {
			entry += fmt.Sprintf(" · 校验读取 %s · 传输 %s", assetSize(totals.Verified), assetSize(totals.Bytes))
		}
		d.History = append([]string{entry}, d.History[:min(99, len(d.History))]...)
		if e := s.save(d); e != nil {
			msg = "记录保存失败：" + e.Error()
		}
	}
	if u := syncUI; u != nil {
		if u.index == r.index {
			u.plan = nil
			u.page = 0
			if r.preview && r.err == nil {
				u.plan = &r.plan
				msg = fmt.Sprintf("已跳过 %d 个相同的文件", syncIdenticalCount(r.plan.Same))
			}
			if !r.preview && r.skip > 0 {
				msg += " · 重新扫描可处理冲突"
			}
		}
		u.notice = msg
		if u.wantDetails {
			u.wantDetails = false
			if u.plan != nil && u.index == r.index && r.preview && r.err == nil {
				u.openDetails()
				return
			}
		}
		u.refresh()
	}
}
func (s *syncService) tick() {
	if privateMode() || !vaultGalleryAllowed() || !localProtection.Load() {
		s.stop()
		return
	}
	if s.dialog || endpointUI != nil || s.load() != nil {
		return
	}
	if s.result != nil {
		select {
		case r := <-s.result:
			s.finish(r)
		default:
		}
		return
	}
	now := time.Now()
	for i, t := range s.Tasks {
		if t.Frequency == 0 || t.remote() && !networkPolicy().allows(networkSync, false) {
			continue
		}
		if u := syncUI; u != nil && u.index == i && (u.plan != nil || u.dirty) {
			continue
		}
		for _, h := range s.watches[i] {
			if status, e := syscall.WaitForSingleObject(syscall.Handle(h), 0); e != nil {
				s.unwatch(i)
				s.due[i] = now
				break
			} else if status == 0 {
				ok, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("FindNextChangeNotification").Call(h)
				if ok == 0 {
					s.unwatch(i)
				}
				s.due[i] = now.Add(2 * time.Second)
			}
		}
		if !now.Before(s.due[i]) {
			s.launch(i, false, nil, false)
			return
		}
	}
}
func syncRelative(t syncTask, c syncChange) string {
	if t.remote() {
		return c.Left.Path
	}
	rel, _ := filepath.Rel(t.A, c.Left.Path)
	return rel
}
