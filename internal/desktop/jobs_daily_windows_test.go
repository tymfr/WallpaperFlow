package desktop

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestDailyPickCivilClock(t *testing.T) {
	for _, at := range []string{"", "9:09", "09:7", "25:00", "24:00", "11:60", "12:30:00"} {
		if dailyClock(at) {
			t.Fatal("invalid clock accepted", at)
		}
	}
	p := dailyPickPlan{At: "08:30", First: "2026-01-08"}
	now := time.Date(2026, 1, 8, 8, 29, 59, 0, time.Local)
	if p.due(now) != "" || p.due(now.Add(time.Second)) != "2026-01-08" {
		t.Fatal("boundary")
	}
	p.Last = "2026-01-08"
	if p.due(now.Add(time.Hour)) != "" || p.due(now.AddDate(0, 0, 4)) != "2026-01-11" {
		t.Fatal("missed days must collapse")
	}
	if p.due(now.AddDate(0, 0, -1)) != "" {
		t.Fatal("clock went backwards")
	}
}

func TestDailyPickPersistenceAndConflicts(t *testing.T) {
	base, s := jobsFixture(t)
	protected := localProtection.Swap(true)
	defer localProtection.Store(protected)
	s.Virtual, s.Full = true, true
	now := time.Now().Truncate(time.Minute)
	at := now.Format("15:04")
	jobs.Watches = []jobSpec{s}
	if jobs.scheduleDaily(s, at, now) == nil {
		t.Fatal("watch conflict")
	}
	jobs.Watches = nil
	if err := jobs.scheduleDaily(s, at, now); err != nil {
		t.Fatal(err)
	}
	if !jobs.Daily.Spec.Virtual || jobs.Daily.Spec.Full || !jobs.Daily.Spec.Quality.Review || jobs.Daily.Spec.Destination != "" {
		t.Fatal("not virtual incremental")
	}
	raw, err := os.ReadFile(filepath.Join(base, "jobs.json"))
	if err != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte(s.Source)) {
		t.Fatal("unprotected plan", err)
	}
	jobsStop()
	jobsStart()
	if jobs.Daily == nil || jobs.Daily.At != at {
		t.Fatal("plan lost on restart")
	}
	locked := vaultState.locked
	defer func() { vaultState.locked = locked }()
	vaultState.locked = true
	jobs.dailyTick(now)
	vaultState.locked = false
	prefs.Safety = true
	jobs.dailyTick(now)
	prefs.Safety = false
	if len(jobs.List) != 0 || jobs.Daily.Last != "" {
		t.Fatal("consumed during lock")
	}
	jobs.List = []diskJob{{ID: "paused", Spec: s, State: jobPaused}}
	jobs.dailyTick(now)
	if len(jobs.List) != 1 || jobs.Daily.Last != "" {
		t.Fatal("conflict")
	}
	jobs.List = nil
	jobs.dailyTick(now.Add(2 * time.Minute))
	if len(jobs.List) != 1 || jobs.Daily.Last != now.Format(time.DateOnly) {
		t.Fatal("missing scheduled task", jobs.notice)
	}
	jobsStop()
	jobsStart()
	jobs.dailyTick(now.Add(3 * time.Minute))
	if len(jobs.List) != 1 {
		t.Fatal("duplicated on restart")
	}
	if err := jobs.replaceDaily(nil); err != nil {
		t.Fatal(err)
	}
	jobsStop()
	jobsStart()
	jobs.dailyTick(now.AddDate(0, 0, 1))
	if jobs.Daily != nil || len(jobs.List) != 1 {
		t.Fatal("clear should keep existing queue only")
	}
}

func TestDailyPickVirtualIntegration(t *testing.T) {
	_, s := jobsFixture(t)
	a := curationFixture(t, s.Source, "a.png", 18)
	curationFixture(t, filepath.Join(s.Source, "甄选"), "ignore.png", 102)
	s.Virtual = true
	now := time.Now().Truncate(time.Minute)
	if err := jobs.scheduleDaily(s, now.Format("15:04"), now); err != nil {
		t.Fatal(err)
	}
	run := func(when time.Time) *diskJob {
		t.Helper()
		before := len(jobs.List)
		jobs.dailyTick(when)
		if len(jobs.List) != before+1 {
			t.Fatal("missing run", jobs.notice)
		}
		j := jobs.List[before]
		jobWait(t, j.ID, jobDone)
		return jobs.find(j.ID)
	}
	if j := run(now); j.Stats.Review != 1 || j.Stats.Copied != 0 {
		t.Fatal(j.Stats)
	}
	if _, e := os.Stat(s.Destination); !os.IsNotExist(e) {
		t.Fatal("created a copy directory")
	}
	first, err := loadAlbums()
	if err != nil || !slices.Equal(first.Albums[len(first.Albums)-1].Paths, []string{a}) {
		t.Fatal("missing album", err)
	}
	if j := run(now.AddDate(0, 0, 2)); j.Stats.Skipped != 1 {
		t.Fatal("cache missed", j.Stats)
	}
	second, _ := loadAlbums()
	if len(first.Albums) != len(second.Albums) {
		t.Fatal("identical album duplicated")
	}
	curationFixture(t, s.Source, "b.png", 108)
	if j := run(now.AddDate(0, 0, 3)); j.Stats.Review != 2 || j.Stats.Skipped != 1 || j.Stats.Copied != 0 {
		t.Fatal("incremental update", j.Stats)
	}
}

func TestDailyPickSeriesAndRejudge(t *testing.T) {
	base, s := pickFixture(t)
	oldTaste, oldPortrait := activeTaste.Swap(nil), activePortrait.Swap(nil)
	defer func() { activeTaste.Store(oldTaste); activePortrait.Store(oldPortrait); dnaLearn() }()
	s.Series = true
	s.SeriesN = 2
	s.AI = pickPersonal
	s = s.rejudge()
	a := cachedPick(t, s.Source, "set_01.png", 9, 98, 1)
	b := cachedPick(t, s.Source, "set_02.png", 10, 89, 1)
	c := cachedPick(t, s.Source, "set_03.png", 11, 82, 1)
	cachedPick(t, s.Source, "set_04.png", 9, 98, 1)
	db, e := openJobData(base)
	if e != nil {
		t.Fatal(e)
	}
	defer db.close()
	run := func(id string) []string {
		t.Helper()
		result := jobTestRun(t, base, s, id)
		if result.Failed != 0 || result.Copied != 0 {
			t.Fatal(result)
		}
		paths, err := virtualPickPaths(context.Background(), db, id)
		if err != nil {
			t.Fatal(err)
		}
		return paths
	}
	if got := run("top2"); !slices.Equal(got, []string{a, b}) {
		t.Fatal("top two", got)
	}
	before := jobRulesKey(s, nil)
	s.SeriesN = 0
	if before != jobRulesKey(s, nil) {
		t.Fatal("quota invalidates visual cache")
	}
	if got := run("top1"); !slices.Equal(got, []string{a}) {
		t.Fatal("legacy top one", got)
	}
	rec, _ := lookupDecision(db, "top1", "", a)
	third, _ := lookupDecision(db, "top1", "", c)
	if err := tasteStore(tasteFile{Ratings: []photoRating{{Digest: rec.Digest, Original: 98, Score: 59}, {Digest: third.Digest, Original: 82, Score: 100}}}); err != nil {
		t.Fatal(err)
	}
	if got := run("rejudged"); !slices.Equal(got, []string{c}) {
		t.Fatal("personal rating ignored", got)
	}
	prev, _ := lookupDecision(db, "top1", "", a)
	next, _ := lookupDecision(db, "rejudged", "", a)
	if prev.score() != 98 || next.score() != 59 || next.Reason != resultReject {
		t.Fatal("old report changed or low rating retained")
	}
}

func TestDailyPickNativeControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, s := jobsFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WFPrivateDailyControlTest"
	if err := register(cls, jobsProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	h, err := createWindow(0x80, cls, title, wsPopup|0x02000000, -18000, -18000, jobsWidth, jobsHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupJobs(h)
	jobPage(1)
	loadJobSpec(s)
	if !ticked(jobView.dailyVirtual) {
		t.Fatal("default should be album-only")
	}
	setText(jobView.clock, "09:45")
	setTick(jobView.series, true)
	setText(jobView.seriesN, "0")
	if jobsAction(jDailySave) == nil {
		t.Fatal("invalid series count")
	}
	setText(jobView.seriesN, "3")
	if err := jobsAction(jDailySave); err != nil {
		t.Fatal(err)
	}
	if jobs.Daily == nil || jobs.Daily.At != "09:45" || !jobs.Daily.Spec.Virtual || jobs.Daily.Spec.SeriesN != 3 {
		t.Fatal("incorrect snapshot")
	}
	setText(jobView.src, "")
	if err := jobsAction(jDailyLoad); err != nil || editText(jobView.src) != s.Source {
		t.Fatal("load", err)
	}
	if err := jobsAction(jWatch); err == nil {
		t.Fatal("watch conflict not rejected")
	}
	if err := jobsAction(jDailyClear); err != nil || jobs.Daily != nil {
		t.Fatal("clear", err)
	}
}

func TestDailyPickLiftRatingVeto(t *testing.T) {
	base, s := jobsFixture(t)
	old := activeTaste.Swap(nil)
	defer activeTaste.Store(old)
	s.Virtual, s.Quality.Review = true, true
	path := curationFixture(t, s.Source, "rated.png", 8)
	digest, e := albumFileHash(path)
	if e != nil {
		t.Fatal(e)
	}
	activeTaste.Store(&tasteModel{ratings: map[string]photoRating{digest: {Digest: digest, Score: 59, Original: 93}}})
	if st := jobTestRun(t, base, s, "veto"); st.Review != 0 || st.Rejected != 1 {
		t.Fatal(st)
	}
	activeTaste.Store(&tasteModel{ratings: map[string]photoRating{digest: {Digest: digest, Score: 60, Original: 93}}})
	if st := jobTestRun(t, base, s, "released"); st.Skipped != 1 || st.Review != 1 {
		t.Fatal(st)
	}
}

func TestDailyPickQueueSaveFailure(t *testing.T) {
	base, s := jobsFixture(t)
	s.Virtual = true
	now := time.Now().Truncate(time.Minute)
	if e := jobs.scheduleDaily(s, now.Format("15:04"), now); e != nil {
		t.Fatal(e)
	}
	jobs.base = filepath.Join(base, "not-a-directory")
	if e := os.WriteFile(jobs.base, []byte("fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	jobs.dailyTick(now)
	if jobs.Daily.Last != "" || len(jobs.List) > 0 {
		t.Fatal("consumed day after persistence failure")
	}
	jobs.base = base
	jobs.dailyTick(now.Add(time.Minute))
	if len(jobs.List) != 1 || jobs.Daily.Last == "" {
		t.Fatal("retry missing")
	}
}
