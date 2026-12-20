package desktop

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAIPickModes(t *testing.T) {
	for _, tc := range []struct{ mode, limit, minimum int }{
		{pickA, 101, 80}, {pickS, 101, 90}, {pickSPlus, 101, 95}, {pickHundred, 100, 0}, {pickPercent, 2, 0},
	} {
		if pickLimit(tc.mode, 101) != tc.limit || pickMinimum(tc.mode, 0) != tc.minimum || pickMinimum(tc.mode, 97) != 97 {
			t.Fatal(tc)
		}
	}
	if pickLimit(pickPercent, 0) != 0 || pickLimit(pickPercent, 1) != 1 || pickLimit(pickHundred, 3) != 3 {
		t.Fatal("small library")
	}
	s := jobSpec{AI: pickSPlus, Quality: qualityRules{Weights: pickWeights}}
	a := aiResult{Score: 90, Aesthetic: 98, Technical: 75, Tags: []string{"山川", "蓝色"}, HasNima: true}
	r := jobRecord{Reason: resultCandidate}
	r.setPickResult(a, s)
	if r.Reason != resultReject || r.Error != pickBelow {
		t.Fatal("expected S+ cutoff")
	}
	s.Quality.Weights = [7]int{100}
	r = jobRecord{Reason: resultCandidate}
	r.setPickResult(a, s)
	if r.score() != 98 || r.Reason != resultCandidate || !strings.Contains(strings.Join(r.AI.explanation(), " "), "NIMA") {
		t.Fatal(r)
	}
	payload, _ := json.Marshal(r.AI)
	if strings.Contains(string(payload), "Vector") || len(payload) > 220 {
		t.Fatal("embeddings must not be copied into decisions")
	}
	s.AI = 0
	if jobRulesKey(s, nil) == jobRulesKey(jobSpec{AI: pickS, Quality: s.Quality}, nil) {
		t.Fatal("cache key collision")
	}
}

func pickFixture(t *testing.T) (string, jobSpec) {
	t.Helper()
	base, s := jobsFixture(t)
	s.AI = pickPercent
	s.Quality.Weights = [7]int{100}
	s.Quality.Review = true
	return base, s
}

// Exercise real file, cache, report and copy paths with controlled embeddings.
func cachedPick(t *testing.T, dir, name string, value byte, score, axis int) string {
	t.Helper()
	path := curationFixture(t, dir, name, value)
	digest, err := curationHash(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	d, err := aiDB()
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	v := make([]float32, 512)
	v[axis] = 1
	f := aiFeature{Vision: aiPack(v), Beauty: score, Labels: []string{"山川", "蓝色"}}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if err = d.query("INSERT OR REPLACE INTO features(hash,data) VALUES(?,?)", nil, aiFeatureKey(hex.EncodeToString([]byte(digest))), string(b)); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestAIPickIncrementalRanking(t *testing.T) {
	base, s := pickFixture(t)
	a := cachedPick(t, s.Source, "普通.png", 11, 62, 0)
	b := cachedPick(t, s.Source, "佳作.png", 12, 98, 1)
	cachedPick(t, s.Source, "精选.png", 13, 91, 2)
	first := jobTestRun(t, base, s, "first")
	if first.Failed != 0 || first.Review != 1 || first.Rejected != 2 || first.Copied != 0 {
		t.Fatal(first)
	}
	d, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	r, err := lookupDecision(d, "first", "", a)
	if err != nil || r.Error != pickQuota || r.score() != 62 {
		t.Fatal(r, err)
	}
	r, err = lookupDecision(d, "first", "", b)
	if err != nil || r.Reason != resultReview || r.score() != 98 || !slices.Contains(r.AI.Tags, "山川") {
		t.Fatal(r, err)
	}
	paths, err := pickAlbumPaths(context.Background(), base, "first")
	if err != nil || !slices.Equal(paths, []string{b}) {
		t.Fatal(paths, err)
	}
	again := jobTestRun(t, base, s, "again")
	if again.Review != 1 || again.Skipped != 3 || again.Rejected != 2 {
		t.Fatal(again)
	}
	// Approvals must preserve the original AI score, never run inference again.
	approval := s
	approval.Approval = "first"
	approved := jobTestRun(t, base, approval, "approved")
	if approved.Copied != 1 || approved.Failed != 0 {
		t.Fatal(approved)
	}
	copied, err := lookupDecision(d, "approved", "", b)
	if err != nil || copied.AI == nil || copied.AI.Score != 98 || copied.Target.Path != filepath.Join(s.Destination, "佳作.png") {
		t.Fatal(copied, err)
	}
	// Repeated top-N runs should not drain the entire folder into the destination.
	s.Quality.Review = false
	for i := 0; i < 2; i++ {
		other := jobTestRun(t, base, s, fmt.Sprint(i))
		if other.Copied != 0 || other.Duplicate != 1 || other.Rejected != 2 {
			t.Fatal(other)
		}
	}
	cachedPick(t, s.Source, "更佳.png", 16, 99, 3)
	if more := jobTestRun(t, base, s, "more"); more.Skipped != 3 || more.Copied != 1 || more.Rejected != 3 {
		t.Fatal(more)
	}
	curationFixture(t, s.Source, "佳作.png", 40)
	if changed := jobTestRun(t, base, approval, "changed"); changed.Failed != 1 || changed.Copied != 0 {
		t.Fatal(changed)
	}
}
func TestAIPickSameStyleDoesNotMeanDuplicate(t *testing.T) {
	base, s := pickFixture(t)
	s.AI = pickA
	s.Quality.Best = true
	similar := cachedPick(t, s.Source, "次选.png", 2, 86, 0)
	winner := cachedPick(t, s.Source, "最佳.png", 3, 97, 0)
	distinct := cachedPick(t, s.Source, "另一张.png", 4, 91, 1)
	cachedPick(t, s.Source, "不达标.png", 5, 76, 2)
	got := jobTestRun(t, base, s, "best")
	if got.Review != 2 || got.Rejected != 2 || got.Failed != 0 {
		t.Fatal(got)
	}
	d, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	r, err := lookupDecision(d, "best", "", similar)
	if err != nil || r.Reason != resultWeak || r.Similar != winner {
		t.Fatal(r, err)
	}
	paths, err := pickAlbumPaths(context.Background(), base, "best")
	if err != nil || !slices.Equal(paths, []string{winner, distinct}) {
		t.Fatal(paths, err)
	}
}
func TestAIPickResourceWait(t *testing.T) {
	base, s := pickFixture(t)
	private := aiPrivate.Swap(true)
	defer aiPrivate.Store(private)
	ctx, cancel := context.WithTimeout(context.Background(), 70*time.Millisecond)
	defer cancel()
	w := &jobWork{id: "idle", update: make(chan jobStats, 1)}
	_, err := managedJob(ctx, w, base, s, []renderSize{{320, 180}}, nil)
	if !errors.Is(err, context.DeadlineExceeded) || len(w.update) == 0 {
		t.Fatal(err)
	}
	if _, err = os.Stat(s.Destination); !os.IsNotExist(err) {
		t.Fatal("output created while suspended")
	}
}
func TestAIPickControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, spec := pickFixture(t)
	old := jobView
	defer func() { jobView = old }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowPickTest"
	if err := register(cls, jobsProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	h, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, jobsWidth, jobsHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupJobs(h)
	user.NewProc("ShowWindow").Call(h, 4)
	jobPage(1)
	setText(jobView.src, spec.Source)
	setSelection(jobView.ai, pickHundred)
	send(h, wmCommand, jAIPick|1<<16, jobView.ai)
	setTick(jobView.best, true)
	setTick(jobView.review, true)
	s, err := readJobSpec()
	if err != nil || s.AI != pickHundred || s.Quality.Weights != pickWeights || !s.Quality.Best || !s.Quality.Review {
		t.Fatal(s, err)
	}
	if _, err = jobs.enqueue(s); err == nil || err.Error() != pickModelMissing {
		t.Fatal("missing model should not queue")
	}
	if dir := os.Getenv("WALLPAPERFLOW_PICK_CAPTURE"); dir != "" {
		old := mainWindow
		mainWindow = h
		defer func() { mainWindow = old }()
		setText(jobView.src, examplePictures)
		capturePlayer(t, filepath.Join(dir, "ai-pick.png"), jobsWidth, jobsHeight)
	}
	setSelection(jobView.ai, pickOff)
	send(h, wmCommand, jAIPick|1<<16, jobView.ai)
	s, err = readJobSpec()
	if err != nil || s.AI != 0 || s.Quality.Weights != qualityDefaults {
		t.Fatal(s, err)
	}
}
func TestAIPickLocalModel(t *testing.T) {
	source := os.Getenv("WALLPAPERFLOW_CLIP_TEST")
	if source == "" {
		return
	}
	base, s := pickFixture(t)
	s.Quality.Weights = pickWeights
	if err := installClip(context.Background(), clipPath(), source, false, func(string) {}); err != nil {
		t.Fatal(err)
	}
	kit := os.Getenv("WALLPAPERFLOW_PICK_KIT")
	if kit != "" {
		if err := installAIKit(context.Background(), "nima", kit, func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("%d.jpg", i)
		b, err := os.ReadFile(fixturePath("internal", "art", "welcome", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(s.Source, name), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	stats := jobTestRun(t, base, s, "actual")
	if stats.Failed != 0 || stats.Review != 1 || stats.Rejected != 2 || stats.Copied != 0 {
		t.Fatal(stats)
	}
	paths, err := pickAlbumPaths(context.Background(), base, "actual")
	if err != nil || len(paths) != 1 {
		t.Fatal(paths, err)
	}
	d, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	r, err := lookupDecision(d, "actual", "", paths[0])
	if err != nil || r.AI == nil || len(r.AI.Tags) == 0 || r.AI.Score <= 0 || r.AI.Score > 100 {
		t.Fatal(err, r)
	}
	if r.AI.HasNima != (kit != "") {
		t.Fatal("incorrect technical score source")
	}
	if len(aiSlot) != 0 {
		t.Fatal("model session still held after completion")
	}
	t.Logf("Winner %s, %v", filepath.Base(paths[0]), r.AI.explanation())
	if next := jobTestRun(t, base, s, "reused"); next.Skipped != 3 || next.Review != 1 || next.Failed != 0 {
		t.Fatal(next)
	}
	for _, kind := range []string{jobQuality, jobDuplicates} {
		s.Kind = kind
		s.AI = pickScore
		if stats = jobTestRun(t, base, s, kind); stats.Failed != 0 || stats.Copied != 0 || stats.Review != 0 {
			t.Fatal(kind, stats)
		}
		only, err := lookupDecision(d, kind, "", paths[0])
		if err != nil || only.AI == nil || r.score() != only.score() || !slices.Equal(only.AI.Tags, r.AI.Tags) {
			t.Fatal(kind, err, only)
		}
	}
}

func TestAIPickReportOnlyAndPreference(t *testing.T) {
	base, s := pickFixture(t)
	s.Kind = jobQuality
	s.AI = pickScore
	s.Quality.Weights = [7]int{0, 0, 0, 0, 0, 0, 100}
	s.Quality.Minimum = 64
	path := cachedPick(t, s.Source, "图片.png", 14, 99, 1)
	aiService.Lock()
	orig, dirty := aiService.conf, aiService.dirty
	aiService.conf.Affinity = nil
	aiService.Unlock()
	defer func() { aiService.Lock(); aiService.conf, aiService.dirty = orig, dirty; aiService.Unlock() }()
	if st := jobTestRun(t, base, s, "neutral"); st.Failed != 0 || st.Rejected != 1 || st.Copied != 0 {
		t.Fatal(st)
	}
	before := jobRulesKey(s, nil)
	aiLearn([]string{"山川"}, 20)
	if before != jobRulesKey(s, nil) {
		t.Fatal("preference created a duplicate cache key")
	}
	if st := jobTestRun(t, base, s, "liked"); st.Rejected != 0 || st.Copied != 0 || st.Failed != 0 {
		t.Fatal(st)
	}
	if _, err := os.Stat(s.Destination); !os.IsNotExist(err) {
		t.Fatal("analysis must not create output")
	}
	d, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	rec, err := lookupDecision(d, "liked", "", path)
	if err != nil || rec.score() != 70 || rec.Reason != "已分析" {
		t.Fatal(err, rec)
	}
	j := &diskJob{ID: "liked", State: jobDone, Spec: s, Created: time.Now(), Finished: time.Now()}
	if err = jobs.startAlbum(j); err != nil {
		t.Fatal(err)
	}
	select {
	case <-jobs.maintenance.done:
	case <-time.After(5 * time.Second):
		t.Fatal("album timeout")
	}
	jobs.finishMaintenance()
	book, e := loadAlbums()
	if e != nil || len(book.Albums) == 0 || !slices.Equal(book.Albums[len(book.Albums)-1].Paths, []string{path}) {
		t.Fatal(e, book, jobs.notice)
	}
}
