package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func ruleFixture(t *testing.T) (string, jobSpec) {
	t.Helper()
	base, s := pickFixture(t)
	prior := localProtection.Swap(true)
	t.Cleanup(func() { localProtection.Store(prior) })
	old := activeTaste.Swap(nil)
	t.Cleanup(func() { activeTaste.Store(old) })
	s.AI = pickPersonal
	s.Quality.Best = true
	s.Quality.Minimum = 0
	s.Virtual = true
	s.Destination = ""
	s.Pipeline = &pickPipeline{Name: "测试计划", Review: true, Album: "入选集", Include: "蓝色 山川", Watermark: 1}
	return base, s
}
func TestPipelineFloorsAndRisk(t *testing.T) {
	_, s := ruleFixture(t)
	p := s.Pipeline
	p.Short = 1080
	p.Long = 1920
	p.Head = 1
	p.Eyes = 2
	r := jobRecord{Digest: "test", Width: 1080, Height: 1920, AI: &pickDetail{Parts: [7]int{88, 82, 86, 81, 86, 85, 80}, Tags: []string{"蓝色", "山川", "人像"}}}
	r.evaluatePipeline(s)
	if r.Reason != resultCandidate || r.ReviewHint != "" || r.Assessment == nil {
		t.Fatal(r)
	}
	r.Width = 1079
	r.evaluatePipeline(s)
	if r.Reason != resultReject {
		t.Fatal("portrait minimum ignored")
	}
	r.Width = 1080
	p.Exclude = "山川"
	r.evaluatePipeline(s)
	if r.Reason != resultReject {
		t.Fatal("tag exclusion")
	}
	p.Exclude = ""
	p.Technical = 99
	r.evaluatePipeline(s)
	if r.Reason != resultReject {
		t.Fatal("technical floor")
	}
	p.Technical = 0
	p.Personal = 100
	r.evaluatePipeline(s)
	if r.Reason != resultReject {
		t.Fatal("personal floor")
	}
	p.Personal = 0
	r.AI.Tags = append(r.AI.Tags, "头部贴边，请核对原图", "水印")
	r.evaluatePipeline(s)
	if r.Reason != resultCandidate || !strings.Contains(r.ReviewHint, "水印") || !strings.Contains(r.ReviewHint, "头部") {
		t.Fatal(r)
	}
	p.Watermark = 2
	r.evaluatePipeline(s)
	if r.Reason != resultReject {
		t.Fatal("watermark")
	}
}
func TestPipelineScheduledRulesResume(t *testing.T) {
	base, s := ruleFixture(t)
	// No real model or inference. The scheduler only verifies the local package size.
	file := clipPath()
	if !pathUnder(file, []string{base}) {
		t.Fatal("fixture path")
	}
	if e := os.MkdirAll(filepath.Dir(file), 0700); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(file)
	if e != nil {
		t.Fatal(e)
	}
	e = f.Truncate(clipBytes)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	s.Auto, s.Daily = true, true
	now := time.Now().Truncate(time.Minute)
	for _, name := range []string{"规则一", "规则二"} {
		p := *s.Pipeline
		p.Name = name
		s.Pipeline = &p
		rule := pickRule{dailyPickPlan: dailyPickPlan{At: now.Format("15:04"), Spec: s}, Enabled: true}
		if e := jobs.setRule(-1, rule, now); e != nil {
			t.Fatal(e)
		}
	}
	prefs.Safety = true
	jobs.ruleTick(now)
	prefs.Safety = false
	if len(jobs.List) != 0 {
		t.Fatal("private")
	}
	jobs.ruleTick(now)
	if len(jobs.List) != 2 {
		t.Fatal("jobs not queued", jobs.notice, len(jobs.List))
	}
	raw, _ := os.ReadFile(dataPath("jobs.json"))
	if !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte(s.Source)) {
		t.Fatal("plain rules")
	}
	jobs.List[0].State = jobRunning
	if e := jobs.save(); e != nil {
		t.Fatal(e)
	}
	jobsStop()
	jobsStart()
	jobs.ruleTick(now.Add(time.Minute))
	if len(jobs.Rules) != 2 || len(jobs.List) != 2 || jobs.List[0].State != jobQueued {
		t.Fatal("restart", jobs.notice)
	}
}
func TestPipelineReviewPublishAndCache(t *testing.T) {
	base, s := ruleFixture(t)
	a := cachedPick(t, s.Source, "first.png", 1, 92, 0)
	b := cachedPick(t, s.Source, "second.png", 5, 83, 1)
	dup := cachedPick(t, s.Source, "other.png", 1, 92, 0)
	raw := curationBytes(t, a)
	run := func(id string, s jobSpec) *jobWork {
		t.Helper()
		w := jobWork{id: id}
		w.stats, w.err = managedJob(context.Background(), &w, base, s, []renderSize{{320, 180}}, nil)
		if w.err != nil || w.stats.Failed > 0 {
			t.Fatal(w.err, w.stats)
		}
		return &w
	}
	w := run("first", s)
	if w.stats.Review != 2 || len(w.published) != 0 {
		t.Fatal("review bypass", w.stats, len(w.published))
	}
	d, e := openJobData(base)
	if e != nil {
		t.Fatal(e)
	}
	defer d.close()
	record := func(path string) jobRecord {
		r, e := lookupDecision(d, w.id, "", path)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	if record(a).Reason != resultReview {
		a = dup
	}
	j := diskJob{ID: w.id, Spec: s, State: jobDone, Finished: time.Now(), Stats: w.stats}
	jobs.List = []diskJob{j}
	stale := record(b)
	stale.Source.Stamp++
	if reviewDecide(&jobs.List[0], []jobRecord{record(a), stale}, "保留", false) == nil || record(a).Verdict != "" {
		t.Fatal("stale batch committed")
	}
	if e = reviewDecide(&jobs.List[0], []jobRecord{record(a), record(b)}, "保留", false); e != nil {
		t.Fatal(e)
	}
	if e = reviewDecide(&jobs.List[0], []jobRecord{record(b)}, "待定", false); e != nil {
		t.Fatal(e)
	}
	if e = queueApproval(&jobs.List[0], "", true); e != nil {
		t.Fatal(e)
	}
	jobWait(t, jobs.List[1].ID, jobDone)
	book, e := loadAlbums()
	if e != nil {
		t.Fatal(e)
	}
	if !slices.Equal(book.Albums[len(book.Albums)-1].Paths, []string{a}) || record(a).Reason != resultAccepted || record(b).Verdict != "待定" {
		t.Fatal("approval", jobs.notice, record(a), book)
	}
	p := *s.Pipeline
	p.Review = false
	s.Pipeline = &p
	next := run("auto", s)
	if next.stats.Skipped != 3 || len(next.published) != 2 {
		t.Fatal("rerank", next.stats)
	}
	p.Include = "不存在"
	next = run("filter", s)
	if next.stats.Skipped != 3 || len(next.published) != 0 {
		t.Fatal("rules cache", next.stats)
	}
	p.Include = ""
	s.Virtual = false
	s.Destination = t.TempDir()
	next = run("physical", s)
	if next.stats.Copied != 2 {
		t.Fatal(next.stats)
	}
	next = run("repeat", s)
	if next.stats.Copied != 0 || next.stats.Skipped != 3 {
		t.Fatal(next.stats)
	}
	if !bytes.Equal(raw, curationBytes(t, a)) {
		t.Fatal("source changed")
	}
	export := filepath.Join(t.TempDir(), "summary.json")
	if e = manageJobReport(context.Background(), base, "first", export); e != nil {
		t.Fatal(e)
	}
	raw, e = os.ReadFile(export)
	var reports []jobRecord
	if e != nil || json.Unmarshal(raw, &reports) != nil || len(reports) != 3 {
		t.Fatal("report", e)
	}
}
func TestRuleReviewNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, s := ruleFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WFTestPickForms"
	if e := register(cls, pickFormProc, whiteBrush); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	for _, review := range []bool{false, true} {
		h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, pickWidth, pickHeight, 0, 0)
		if e != nil {
			t.Fatal(e)
		}
		setupPickForm(h, review)
		if !review {
			u := rulesForm
			setText(u.name, "测试")
			setText(u.source, s.Source)
			if e := u.ruleAction(pfSave); e != nil {
				t.Fatal(e)
			}
			if !jobs.Rules[0].Spec.Virtual || !jobs.Rules[0].Spec.Pipeline.Review || jobs.Rules[0].Enabled {
				t.Fatal("unsafe defaults")
			}
		}
	}
	jobsPrivate()
	if pickReviewWindow() != 0 || pickRulesWindow() != 0 {
		t.Fatal("windows remained visible")
	}
}
