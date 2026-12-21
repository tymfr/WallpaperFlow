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
	"slices"
	"strings"
	"syscall"
	"testing"
)

func studioJobFixture(t *testing.T) (string, jobSpec) {
	t.Helper()
	base, s := pickFixture(t)
	s.AI = pickStudio
	s.Virtual = true
	s.ScreenW, s.ScreenH = 320, 180
	s.MaxPicks = 1
	s.Quality = qualityRules{Review: true, Weights: studioWeights}
	return base, s
}

func TestStudioPickEvidence(t *testing.T) {
	_, s := studioJobFixture(t)
	r := jobRecord{Reason: resultCandidate, Quality: qualityResult{Parts: [7]int{100, 90, 80, 75, 70, 60, 72}}}
	r.setPickResult(aiResult{Composition: 75, Color: 65, Technical: 60, Preference: 80, Tags: []string{"山川"}}, s)
	v := r.AI.Studio
	if v == nil || v.Values != [7]int{80, 75, 80, 60, 70, 83, 50} || v.score() != 75 || r.score() != 75 {
		t.Fatalf("weighted signals %+v", v)
	}
	for _, lang := range []int{0, 1, 2} {
		before := appearance.Language
		appearance.Language = lang
		v.Rank, v.Pool, v.Frequency = 1, 10, 3
		detail := strings.Join(r.AI.explanation(), "\n")
		appearance.Language = before
		if strings.Contains(detail, "%!") || strings.Count(detail, " × ") != 8 || !strings.Contains(detail, "1 / 10") {
			t.Fatal(detail)
		}
	}
	s.Selectivity = 2
	for _, p := range []struct{ file, flag string }{{"Screenshot 01.png", pickShot}, {"相片拼接.png", pickSeam}} {
		r.Source.Path = p.file
		r.Reason = resultCandidate
		r.scorePick(s)
		if r.Reason != resultReject || r.Error != p.flag {
			t.Fatal(r)
		}
	}
	pic := image.NewRGBA(image.Rect(0, 0, 148, 110))
	for x := 0; x < 148; x++ {
		for y := 30; y < 110; y++ {
			pic.SetRGBA(x, y, color.RGBA{230, 230, 230, 255})
		}
	}
	if pickCollage(pic) {
		t.Fatal("single horizon marked as collage")
	}
	for x := 0; x < 148; x++ {
		for y := 70; y < 110; y++ {
			pic.SetRGBA(x, y, color.RGBA{2, 2, 2, 255})
		}
	}
	if !pickCollage(pic) {
		t.Fatal("missed pair of seams")
	}
}
func TestStudioPickRankAndRarity(t *testing.T) {
	base, s := studioJobFixture(t)
	s.Quality.Weights = [7]int{0, 0, 0, 0, 0, 0, 100}
	d, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	e := jobEngine{ctx: context.Background(), data: d, w: &jobWork{id: "batch"}, spec: s}
	for i, v := range []struct {
		topic, id string
		w         int
	}{{"山川", "a", 320}, {"山川", "a", 320}, {"山川", "b", 640}, {"湖泊", "c", 320}} {
		r := jobRecord{Digest: v.id, Source: jobFile{Path: filepath.Join(s.Source, fmt.Sprintf("%d.jpg", i))}, Reason: resultCandidate, Width: v.w, Height: 180}
		r.setPickResult(aiResult{Tags: []string{v.topic}}, s)
		if err := saveDecision(d, e.w.id, r); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := e.rankCandidates()
	if err != nil || len(rows) != 4 || rows[0].topic != "湖泊" || rows[0].score != 100 || rows[1].score != 50 || rows[1].frequency != 2 || rows[1].pixels != 640*180 {
		t.Fatal(rows, err)
	}
	ctx, cancel := context.WithCancel(e.ctx)
	cancel()
	e.ctx = ctx
	if _, err = e.rankCandidates(); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestStudioPickBatch(t *testing.T) {
	base, s := studioJobFixture(t)
	a := cachedPick(t, s.Source, "a.png", 11, 85, 1)
	b := cachedPick(t, s.Source, "b.png", 13, 91, 2)
	raw, err := os.ReadFile(a)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(s.Source, "copy.png"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(id string, opts jobSpec) *jobWork {
		w := &jobWork{id: id}
		w.stats, err = managedJob(context.Background(), w, base, opts, []renderSize{{1920, 1080}}, nil)
		if err != nil || w.stats.Failed != 0 {
			t.Fatal(err, w.stats)
		}
		return w
	}
	first := run("one", s)
	if first.stats.Review != 1 || len(first.virtual) != 1 || first.stats.Copied != 0 {
		t.Fatal(first.stats)
	}
	if _, err := os.Stat(s.Destination); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	s.MaxPicks = 10
	s.Quality.Weights = [7]int{0, 0, 0, 0, 0, 100}
	next := run("rerank", s)
	if next.stats.Skipped != 3 || next.stats.Review != 2 || len(next.virtual) != 2 || !slices.Contains(next.virtual, b) {
		t.Fatal(next.stats, next.virtual)
	}
	d, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	r, err := lookupDecision(d, next.id, "", a)
	if err != nil || r.AI == nil || r.AI.Studio == nil || r.AI.Studio.Rank == 0 || r.score() != r.AI.Studio.Values[5] {
		t.Fatal(err, r)
	}
	s.Quality.Weights = [7]int{0, 0, 0, 0, 0, 0, 100}
	s.Quality.Minimum = 100
	if higher := run("high", s); higher.stats.Skipped != 3 || higher.stats.Review != 0 {
		t.Fatal(higher.stats)
	}
	s.Quality.Minimum = 0
	s.ScreenW, s.ScreenH = 1920, 1080
	if wide := run("bigger", s); wide.stats.Review != 0 || wide.stats.Breakdown.Size != 3 {
		t.Fatal(wide.stats)
	}
	s.ScreenW, s.ScreenH = 320, 180
	s.Virtual = false
	s.Approval = "rerank"
	if copyJob := run("copy", s); copyJob.stats.Copied != 2 {
		t.Fatal(copyJob.stats)
	}
	res, err := os.ReadFile(a)
	if err != nil || !slices.Equal(raw, res) {
		t.Fatal("source file changed")
	}
}
func TestStudioPickControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, s := studioJobFixture(t)
	old := jobView
	defer func() { jobView = old }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowStudioPickTest"
	if err := register(cls, jobsProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	h, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, jobsWidth, jobsHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupJobs(h)
	jobPage(1)
	setText(jobView.src, s.Source)
	setSelection(jobView.ai, pickStudio)
	send(h, wmCommand, jAIPick|1<<16, jobView.ai)
	setSelection(jobView.target, 1)
	spec, err := readJobSpec()
	if err != nil || spec.AI != pickStudio || spec.Quality.Weights != studioWeights || !spec.Quality.Best || !spec.Series || !spec.Virtual || spec.MaxPicks != 100 || spec.ScreenW != 320 || spec.ScreenH != 180 {
		t.Fatal(spec, err)
	}
	displays.screens = nil
	loadJobSpec(spec)
	saved, err := readJobSpec()
	if err != nil || spec != saved {
		t.Fatal(saved, err)
	}
	for i, p := range pickPurposes {
		if i == 0 {
			continue
		}
		setSelection(jobView.purpose, i)
		send(h, wmCommand, jPurpose|1<<16, jobView.purpose)
		actual, e := readJobSpec()
		if e != nil || actual.Quality.Weights != p.weights || actual.AI != p.mode || actual.seriesLimit() != p.keep || !actual.Virtual || actual.Source != spec.Source {
			t.Fatal(i, e, actual)
		}
	}
	spec.ScreenH = 0
	if err := spec.validate(); err == nil {
		t.Fatal("missing height accepted")
	}
}
func TestStudioPickLocalModel(t *testing.T) {
	model := os.Getenv("WALLPAPERFLOW_CLIP_TEST")
	if model == "" {
		return
	}
	base, s := studioJobFixture(t)
	if err := installClip(context.Background(), clipPath(), model, false, func(string) {}); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("%d.jpg", i)
		data, err := os.ReadFile(fixturePath("internal", "art", "welcome", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(s.Source, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	s.Quality.Best = true
	s.Series = true
	st := jobTestRun(t, base, s, "actual64")
	if st.Failed != 0 || st.Review != 1 {
		t.Fatal(st)
	}
	paths, err := pickAlbumPaths(context.Background(), base, "actual64")
	if err != nil || len(paths) != 1 {
		t.Fatal(paths, err)
	}
	d, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	r, err := lookupDecision(d, "actual64", "", paths[0])
	if err != nil || r.AI == nil || r.AI.Studio == nil || len(r.AI.Tags) == 0 || r.score() != r.AI.Studio.score() {
		t.Fatal(err, r)
	}
	t.Log(r.AI.explanation())
	s.Quality.Minimum = r.score()
	if same := jobTestRun(t, base, s, "exact64"); same.Review != 1 || same.Skipped != 3 || same.Failed != 0 {
		t.Fatalf("exact cutoff %d must be inclusive: %+v", s.Quality.Minimum, same)
	}
	if s.Quality.Minimum < 100 {
		s.Quality.Minimum++
		if above := jobTestRun(t, base, s, "above64"); above.Review != 0 || above.Skipped != 3 || above.Failed != 0 {
			t.Fatalf("cutoff %d: %+v", s.Quality.Minimum, above)
		}
	}
}

func TestStudioPickInterruptedAndLegacy(t *testing.T) {
	base, s := studioJobFixture(t)
	cachedPick(t, s.Source, "resume.png", 11, 85, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w := &jobWork{id: "resume64"}
	if _, err := managedJob(ctx, w, base, s, []renderSize{{320, 180}}, nil); !errors.Is(err, context.Canceled) || len(w.virtual) != 0 {
		t.Fatalf("cancelled task: %v, published %d", err, len(w.virtual))
	}
	// Old files had no target, and stored the personal model as mode 8.
	old := fmt.Sprintf(`{"ID":"old","State":"已暂停","Spec":{"AI":8,"Kind":"图片甄选","Source":%q,"Destination":%q,"Quality":{"Weights":[15,10,5,10,5,5,50],"Minimum":55,"Review":true,"Best":true}}}`, s.Source, s.Destination)
	var previous diskJob
	if err := json.Unmarshal([]byte(old), &previous); err != nil {
		t.Fatal(err)
	}
	jobs.List = []diskJob{previous, {ID: w.id, State: jobRunning, Spec: s}}
	if err := jobs.save(); err != nil {
		t.Fatal(err)
	}
	jobsStop()
	jobsStart()
	legacy := jobs.find("old")
	if legacy == nil || legacy.State != jobPaused || legacy.Spec.AI != pickPersonal || legacy.Spec.Quality.Weights != personalWeights || legacy.Spec.ScreenW != 0 || legacy.Spec.ScreenH != 0 {
		t.Fatal("legacy job changed", legacy, jobs.notice)
	}
	encoded, err := json.Marshal(legacy.Spec)
	if err != nil || strings.Contains(string(encoded), "ScreenW") || strings.Contains(string(encoded), "ScreenH") {
		t.Fatal(string(encoded), err)
	}
	restored := jobs.find(w.id)
	if restored == nil || restored.State != jobQueued || restored.Spec != s {
		t.Fatal("restart", restored, jobs.notice)
	}
	if st := jobTestRun(t, base, restored.Spec, restored.ID); st.Review != 1 || st.Copied != 0 || st.Failed != 0 {
		t.Fatal(st)
	}
}
