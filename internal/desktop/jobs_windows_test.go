package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func jobsFixture(t *testing.T) (string, jobSpec) {
	t.Helper()
	isolatedSession(t)
	prev := jobs
	oldHandlers := jobsUI
	t.Cleanup(func() { jobsPrivate(); jobsStop(); jobs = prev; jobsUI = oldHandlers })
	jobs = jobsState{}
	jobsStart()
	src := t.TempDir()
	current.Directories = []string{t.TempDir()}
	displays.screens = []monitor{{"panel", rect{0, 0, 320, 180}}}
	return appBase, jobSpec{Source: src, Destination: curatedDir(current.Directories), Kind: jobCuration, Quality: qualityRules{Weights: qualityDefaults}}
}
func jobTestRun(t *testing.T, base string, s jobSpec, id string) jobStats {
	t.Helper()
	stats, err := managedJob(context.Background(), &jobWork{id: id}, base, s, []renderSize{{320, 180}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return stats
}
func TestJobQualityRules(t *testing.T) {
	if (qualityRules{}).valid() || (qualityRules{Minimum: 110, Weights: qualityDefaults}).valid() {
		t.Fatal("invalid weights accepted")
	}
	img := image.NewRGBA(image.Rect(0, 0, 128, 72))
	flat := qualityScore(img, 320, 180)
	for y := range 72 {
		for x := range 128 {
			img.SetRGBA(x, y, color.RGBA{byte(x * 11), byte(y * 15), byte(4*x + y), 255})
		}
	}
	if score := qualityScore(img, 1920, 1080); score < 60 || score <= flat {
		t.Fatal(score, flat)
	}
	r := qualityAnalyze(img, renderSize{960, 540}, []renderSize{{1920, 1080}}, [7]int{100})
	if r.Score != 50 || r.Parts[2] != 100 {
		t.Fatal(r)
	}
	for i, g := range []string{"S", "A", "B", "C", "D"} {
		if qualityGrade(90-i*10) != g {
			t.Fatal(i)
		}
	}
}
func TestJobIncrementalRestoreApproval(t *testing.T) {
	base, s := jobsFixture(t)
	src := curationFixture(t, s.Source, "示例.png", 8)
	curationFixture(t, filepath.Join(s.Source, ".WallpaperFlow-Recycle"), "隐私.png", 9)
	a := jobTestRun(t, base, s, "1")
	if a.Scanned != 1 || a.Copied != 1 {
		t.Fatal(a)
	}
	b := jobTestRun(t, base, s, "2")
	if b.Skipped != 1 || b.Copied != 0 {
		t.Fatal(b)
	}
	target := filepath.Join(s.Destination, "示例.png")
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	c := jobTestRun(t, base, s, "3")
	if c.Copied != 1 || c.Skipped != 0 {
		t.Fatal(c)
	}
	s.Full = true
	d := jobTestRun(t, base, s, "4")
	if d.Skipped != 0 || d.Duplicate != 1 {
		t.Fatal(d)
	}
	s.Full = false
	s.Quality.Review = true
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	e := jobTestRun(t, base, s, "5")
	if e.Review != 1 || e.Copied != 0 {
		t.Fatal(e)
	}
	s.Approval = "5"
	s.Only = src
	curationFixture(t, s.Source, "示例.png", 10)
	f := jobTestRun(t, base, s, "6")
	if f.Failed != 1 || f.Copied != 0 {
		t.Fatal(f)
	}
	curationFixture(t, s.Source, "示例.png", 8)
	g := jobTestRun(t, base, s, "7")
	if g.Copied != 1 {
		t.Fatal(g)
	}
}
func TestJobFailedOnlyAndBest(t *testing.T) {
	base, s := jobsFixture(t)
	curationFixture(t, s.Source, "a.png", 8)
	curationFixture(t, s.Source, "b.png", 9)
	s.Quality.Best = true
	bad := filepath.Join(s.Source, "bad.png")
	if err := os.WriteFile(bad, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	a := jobTestRun(t, base, s, "1")
	if a.Failed != 1 || a.Rejected != 1 || a.Copied != 1 {
		t.Fatal(a)
	}
	curationFixture(t, s.Source, "bad.png", 200)
	s.Retry = "1"
	b := jobTestRun(t, base, s, "2")
	if b.Copied != 1 || b.Failed != 0 || b.Scanned != 2 {
		t.Fatal(b)
	}
	s.Kind = jobQuality
	s.Retry = ""
	s.Quality.Best = false
	c := jobTestRun(t, base, s, "3")
	if c.Scanned != 3 || c.Copied != 0 || c.Failed != 0 {
		t.Fatal(c)
	}
	s.Kind = jobDuplicates
	d := jobTestRun(t, base, s, "4")
	if d.Copied != 0 || d.Rejected < 1 || d.Failed != 0 {
		t.Fatal(d)
	}
}
func jobWait(t *testing.T, id string, state string) {
	t.Helper()
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		jobsTick()
		if j := jobs.find(id); j != nil && j.State == state {
			return
		}
		time.Sleep(8 * time.Millisecond)
	}
	t.Fatalf("task %s did not enter %s: %+v", id, state, jobs.find(id))
}
func TestJobQueueRestartAndWatcher(t *testing.T) {
	_, s := jobsFixture(t)
	for i := range 12 {
		curationFixture(t, s.Source, string(rune('a'+i))+".png", byte(i))
	}
	id, e := jobs.enqueue(s)
	if e != nil {
		t.Fatal(e)
	}
	second, e := jobs.enqueue(s)
	if e != nil {
		t.Fatal(e)
	}
	if e = jobs.control(second, "优先"); e != nil {
		t.Fatal(e)
	}
	jobsTick()
	if jobs.worker == nil || jobs.worker.id != second {
		t.Fatal("priority")
	}
	if e = jobs.control(second, jobPaused); e != nil {
		t.Fatal(e)
	}
	jobWait(t, second, jobPaused)
	jobsStop()
	jobsStart()
	if jobs.find(id).State != jobQueued || jobs.find(second).State != jobPaused {
		t.Fatal(jobs.List)
	}
	if e = jobs.control(second, jobCancelled); e != nil {
		t.Fatal(e)
	}
	jobWait(t, id, jobDone)
	if files, err := os.ReadDir(s.Destination); err != nil || len(files) != 12 {
		t.Fatal(files, err)
	}
	jobs.Watches = []jobSpec{s}
	jobs.resetWatch()
	curationFixture(t, s.Source, "new.png", 99)
	deadline := time.Now().Add(2 * time.Second)
	for jobs.dirty[0].IsZero() && time.Now().Before(deadline) {
		jobs.watchTick(time.Now())
		time.Sleep(10 * time.Millisecond)
	}
	if jobs.dirty[0].IsZero() {
		t.Fatal("missed directory change")
	}
	jobs.watchTick(time.Now().Add(4 * time.Second))
	if len(jobs.List) != 3 {
		t.Fatal("watch not enqueued", jobs.List)
	}
	jobWait(t, jobs.List[2].ID, jobDone)
	if j := jobs.List[2]; j.Stats.Copied != 1 || j.Stats.Skipped != 12 {
		t.Fatal(j)
	}
}
func TestJobCenterWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, s := jobsFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const class = "TestJobsCenter"
	if err := register(class, jobsProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	h, err := createWindow(0x80, class, title, wsPopup|0x02000000, -18000, -18000, jobsWidth, jobsHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupJobs(h)
	user.NewProc("ShowWindow").Call(h, 4)
	capture := func(name string) {
		if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
			old := mainWindow
			mainWindow = h
			defer func() { mainWindow = old }()
			capturePlayer(t, name, jobsWidth, jobsHeight)
		}
	}
	send(h, wmCommand, jNew, 0)
	if jobView.page != 1 {
		t.Fatal("page")
	}
	setText(jobView.src, examplePictures)
	capture("jobs-new.png")
	curationFixture(t, s.Source, "测试.png", 7)
	loadJobSpec(s)
	setText(jobView.name, "样例模板")
	send(h, wmCommand, jTemplateSave, 0)
	if len(jobs.Templates) != 1 {
		t.Fatal("template not saved")
	}
	setTick(jobView.review, true)
	send(h, wmCommand, jRun, 0)
	if jobView.page != 0 || len(jobs.List) != 1 {
		t.Fatal("task not added")
	}
	id := jobs.List[0].ID
	jobWait(t, id, jobDone)
	if jobs.List[0].Stats.Review != 1 {
		t.Fatal(jobs.List[0])
	}
	jobs.List[0].Spec.Source = examplePictures
	jobView.items = nil
	refreshJobs()
	capture("jobs.png")
	jobs.List[0].Spec.Source = s.Source
	if err = jobsAction(jDetails); err != nil {
		t.Fatal(err)
	}
	if len(jobView.records) != 1 || !strings.Contains(editText(jobView.detail), "测试.png") {
		t.Fatal("no report")
	}
	if err = jobsAction(jApprove); err != nil {
		t.Fatal(err)
	}
	jobWait(t, jobs.List[1].ID, jobDone)
	if jobs.List[1].Stats.Copied != 1 {
		t.Fatal(jobs.List[1])
	}
}

func TestManagedCurationWindowAndRestart(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, s := jobsFixture(t)
	saved := curateUI
	defer func() { curateUI = saved }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const class = "TestManagedCuration"
	if err := register(class, curationProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	h, err := createWindow(0x80, class, title, wsPopup|0x02000000, -18000, -18000, curateW, curateH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupCuration(h)
	user.NewProc("ShowWindow").Call(h, 4)
	setText(curateUI.source, s.Source)
	for i := range 18 {
		curationFixture(t, s.Source, string(rune('a'+i))+".png", byte(i))
	}
	jobs.Limit = 2
	// Restart coverage needs every fixture copied, including near-identical images.
	if err := startManagedPick(s); err != nil {
		t.Fatal(err)
	}
	id := curateUI.managedID
	if id == "" || jobs.worker == nil {
		t.Fatal("not managed")
	}
	send(h, wmClose, 0, 0)
	if v, _, _ := user.NewProc("IsWindowVisible").Call(h); v != 0 || curateUI.window == 0 || jobs.worker == nil {
		t.Fatal("background lifecycle")
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(s.Destination)
		if len(entries) > 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	jobsStop()
	jobsStart()
	if j := jobs.find(id); j == nil || j.State != jobQueued {
		t.Fatal(j)
	}
	jobWait(t, id, jobDone)
	managedCurationTick()
	if j := jobs.find(id); j.Stats.Skipped < 1 || j.Stats.Failed > 0 || curateUI.managedID != "" {
		t.Fatal(j)
	}
	if files, err := os.ReadDir(s.Destination); err != nil || len(files) != 18 {
		t.Fatal(files, err)
	}
	setSelection(curateUI.mode, 1)
	setText(curateUI.count, "2")
	if err := beginCuration(); err != nil {
		t.Fatal(err)
	}
	id = curateUI.managedID
	if j := jobs.find(id); j == nil || j.Spec.QuickPick != quickShoot || j.Spec.MaxPicks != 2 || j.Spec.Destination == s.Destination {
		t.Fatal(j)
	}
	jobWait(t, id, jobDone)
	managedCurationTick()
}

func TestJobReportPagingExportAndCleanup(t *testing.T) {
	base, s := jobsFixture(t)
	id, err := jobs.enqueue(s)
	if err != nil {
		t.Fatal(err)
	}
	j := jobs.find(id)
	j.State = jobDone
	j.Finished = time.Now()
	db, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	if err = db.query("BEGIN", nil); err != nil {
		t.Fatal(err)
	}
	for i := range 601 {
		r := jobRecord{Source: jobFile{Path: filepath.Join(s.Source, fmt.Sprintf("序号%04d.jpg", i))}, Reason: resultReject}
		if err = saveDecision(db, id, r); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.query("COMMIT", nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "任务报告.json")
	do := func(target string) {
		if err := jobs.startMaintenance(id, target); err != nil {
			t.Fatal(err)
		}
		select {
		case <-jobs.maintenance.done:
		case <-time.After(10 * time.Second):
			t.Fatal("report stalled")
		}
		jobs.finishMaintenance()
	}
	do(path)
	var rows []jobRecord
	if err := json.Unmarshal(curationBytes(t, path), &rows); err != nil || len(rows) != 601 {
		t.Fatal(err, len(rows))
	}
	do("")
	if jobs.find(id) != nil {
		t.Fatal("not cleaned")
	}
	check, err := lookupDecision(db, id, "", rows[0].Source.Path)
	if err != nil || check.Reason != "" {
		t.Fatal(check, err)
	}
}
