package desktop

import (
	"bytes"
	"context"
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTaste5ProfileIsolation(t *testing.T) {
	c := ratingFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	dnaStart()
	defer dnaStop()
	a := c.rows[c.paths[0]]
	src, _ := ratingSource(a.Path)
	if e := savePhotoRating(a.Path, src, 30, false); e != nil {
		t.Fatal(e)
	}
	if e := taste4SetTag("森林", 5); e != nil {
		t.Fatal(e)
	}
	aiService.Lock()
	aiService.conf.Affinity = map[string]int{"暖色": 10}
	aiService.Unlock()
	if err := taste5Change("工作", true); err != nil {
		t.Fatal(err)
	}
	if taste5Name() != "工作" || len(taste4Tags()) != 0 || len(aiProfile()) != 0 || len(tasteCurrent().Ratings) != 0 {
		t.Fatal("leak", taste5Name(), aiProfile())
	}
	if taste5Change("工作", true) == nil || taste5Delete(taste5Default) == nil {
		t.Fatal("allow duplicate or delete default")
	}
	if err := taste4SetTag("森林", -4); err != nil {
		t.Fatal(err)
	}
	if err := dnaConfigure(dnaConfig{Weights: [8]int{1, 2}}, false); err != nil {
		t.Fatal(err)
	}
	aiService.Lock()
	key := taste5Prefix(tasteCurrent()) + "冷色"
	aiService.conf.Affinity[key] = 7
	aiService.Unlock()
	if aiProfile()["冷色"] != 57 {
		t.Fatal("implicit preference")
	}
	tasteStop()
	tasteStart()
	if taste5Name() != "工作" || taste4Tags()["森林"] != -4 || dnaOptions().Weights[1] != 2 {
		t.Fatal("restart")
	}
	if err := taste5Change(taste5Default, false); err != nil {
		t.Fatal(err)
	}
	if !skipRecommendation(a.Digest) || taste4Tags()["森林"] != 5 || dnaOptions().Weights[1] != 0 || aiProfile()["暖色"] != 60 || aiProfile()["冷色"] != 0 {
		t.Fatal("restore", taste4Tags(), dnaOptions(), aiProfile())
	}
	raw, e := os.ReadFile(dataPath("taste.json"))
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte("工作")) {
		t.Fatal("unencrypted")
	}
	if e = taste5Delete("工作"); e != nil || len(taste5Names()) != 1 || aiService.conf.Affinity[key] != 0 {
		t.Fatal("deletion", e)
	}
}
func TestTaste5ReasonAndSimilarity(t *testing.T) {
	c, pair := meshFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	a.AutoTags = []string{"人像", "暖色", "汉服"}
	b.AutoTags = []string{"人像", "暖色", "旗袍"}
	img, ok := labLookup(a.Path, a.Digest)
	if !ok {
		t.Fatal("no source")
	}
	src, _ := ratingSource(a.Path)
	if err := savePhotoRating(a.Path, src, 22, false); err != nil {
		t.Fatal(err)
	}
	if err := taste5Reason(img, focusClothes); err != nil {
		t.Fatal(err)
	}
	if taste4Tags()["暖色"] != 0 || taste4Tags()["汉服"] >= 0 || !skipRecommendation(a.Digest) || meshAxisScore(a.Digest, focusEyes) != 50 || len(activeTaste.Load().votes) != 0 {
		t.Fatal("targeted leak", taste4Tags())
	}
	if taste5Reason(img, focusScene) == nil {
		t.Fatal("no scene")
	}
	if e := taste5Reason(img, focusEyes); e != nil || meshAxisScore(pair[0].digest, focusEyes) >= 50 || meshAxisScore(a.Digest, focusBalance) != 50 || taste4Tags()["汉服"] != 0 {
		t.Fatal("eye correction", e)
	}
	if err := meshSet(false); err != nil || taste5Reason(img, focusEyes) == nil {
		t.Fatal("consent")
	}
	if e := taste5Reason(img, taste5LocalOnly); e != nil || len(taste4Tags()) != 0 {
		t.Fatal("local only")
	}
	if e := savePhotoRating(a.Path, src, 99, false); e != nil || tasteCurrent().Reasons[a.Digest] != 0 {
		t.Fatal("positive correction", e)
	}
	if list := taste5Similar(context.Background(), img); !slices.ContainsFunc(list, func(x taste5Pick) bool { return x.img.digest == b.Digest }) {
		t.Fatal("missing")
	}
	src, _ = ratingSource(b.Path)
	if e := savePhotoRating(b.Path, src, 59, false); e != nil {
		t.Fatal(e)
	}
	for _, x := range taste5Similar(context.Background(), img) {
		if skipRecommendation(x.img.digest) || x.img.digest == img.digest {
			t.Fatal("invalid similar")
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if len(taste5Similar(ctx, img)) > 0 {
		t.Fatal("cancelled search")
	}
}
func TestTaste5Corrections(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	a.AutoTags = []string{"暖色"}
	b.AutoTags = []string{"暖色"}
	f := tasteFile{Ratings: []photoRating{{Digest: a.Digest, Original: 95, Score: 15}, {Digest: b.Digest, Original: 96, Score: 18}}}
	if err := tasteStore(f); err != nil {
		t.Fatal(err)
	}
	m := activeTaste.Load()
	if taste5Recent([]string{"暖色"}) >= 0 || m.memory.corrections != 2 || taste5Recent([]string{"冷色"}) != 0 {
		t.Fatal("drift", m.memory)
	}
	if taste5Local(m, m.features[a.Digest].vector) >= 0 {
		t.Fatal("nearest negative")
	}
	f.Stable = true
	if e := tasteStore(f); e != nil || taste5Recent([]string{"暖色"}) != 0 || taste4Tags()["暖色"] >= 0 {
		t.Fatal("stable")
	}
	f.Stable = false
	if e := tasteStore(f); e != nil || undoLearning(3) != nil || taste5Recent([]string{"暖色"}) != 0 {
		t.Fatal("forget")
	}
}
func TestTaste5BlindPaired(t *testing.T) {
	ratingFixture(t)
	a, b := labImage{score: 90, baseline: 30}, labImage{score: 70, baseline: 80}
	if e := auditRecord(taste5BlindVote(a, b, tasteLeft)); e != nil {
		t.Fatal(e)
	}
	b.baseline = a.baseline
	if e := auditRecord(taste5BlindVote(a, b, tasteLeft)); e != nil {
		t.Fatal(e)
	}
	if rec := auditSummary(tasteCurrent(), time.Now()); rec.Paired != 1 || rec.ModelHits != 1 || rec.BaseHits != 0 || rec.Correct != 2 || len(tasteCurrent().Feedback) > 0 {
		t.Fatal(rec)
	}
}
func TestTaste5NativeControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if e := register(taste5Class, taste5Proc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
		t.Fatal(e)
	}
	rankRegistered = true
	h, e := createWindow(0x08000080, taste5Class, title, wsPopup|0x02000000, -18000, -18000, 916, 576, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	a := c.rows[c.paths[0]]
	img, _ := labLookup(a.Path, a.Digest)
	setupTaste5(h, img)
	defer closeTaste5()
	u := rankUI
	if len(u.dims) != focusCount-1 || !strings.Contains(u.score, "AI") {
		t.Fatal("explain")
	}
	deadline := time.Now().Add(3 * time.Second)
	for u.result != nil && time.Now().Before(deadline) {
		u.poll()
		time.Sleep(time.Millisecond)
	}
	if len(u.picks) == 0 {
		t.Fatal("no candidates")
	}
	send(h, wmCommand, t5Save, 0)
	if tasteCurrent().Reasons[a.Digest] != taste5LocalOnly {
		t.Fatal("save", u.notice)
	}
	send(h, wmCommand, t5Clear, 0)
	send(h, wmCommand, t5Profiles, 0)
	send(h, wmCommand, t5Toggle, 0)
	if u.explain || !tasteCurrent().Stable || len(tasteCurrent().Reasons) != 0 {
		t.Fatal("toggle", u.notice)
	}
	setText(u.entry, "极简")
	send(h, wmCommand, t5Create, 0)
	if taste5Name() != "极简" {
		t.Fatal("create", u.notice)
	}
	setSelection(u.selector, 1)
	send(h, wmCommand, t5Switch, 0)
	if taste5Name() != taste5Default {
		t.Fatal("switch", u.notice)
	}
}

func TestTaste5RealEvaluationSource(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	a.AutoTags = []string{"暖色"}
	b.AutoTags = []string{"冷色"}
	if e := taste4SetTag("暖色", -10); e != nil {
		t.Fatal(e)
	}
	if e := taste4SetTag("冷色", 10); e != nil {
		t.Fatal(e)
	}
	likes, e := aiQuery(context.Background(), "like", "")
	if e != nil {
		t.Fatal(e)
	}
	batch, e := aiQuery(context.Background(), "audit100", "")
	if e != nil || len(batch) != len(likes) || len(likes) == 0 {
		t.Fatal("wrong cohort", e)
	}
	for i, x := range batch {
		if x.Item.Path != likes[i].Item.Path || x.Personal != likes[i].Personal || x.digest != likes[i].digest {
			t.Fatal("different prediction source")
		}
	}
	// Deliberately give the unpersonalized model the opposite preference.
	a.AI.Technical, b.AI.Technical = 90, 70
	rows := []labImage{}
	for _, r := range []*catalogRow{a, b} {
		it, ok := labLookup(r.Path, r.Digest)
		if !ok {
			t.Fatal("source")
		}
		it.marks = r.AI
		rows = append(rows, it)
	}
	holdBlind(rows)
	defer holdBlind(nil)
	if rows[0].score >= rows[1].score || rows[0].baseline <= rows[1].baseline {
		t.Fatal(rows[0].score, rows[1].score, rows[0].baseline, rows[1].baseline)
	}
	vote := taste5BlindVote(rows[0], rows[1], tasteRight)
	if vote.Paired != 1 || vote.BaseHits != 0 || vote.ModelHits != 1 {
		t.Fatal(vote)
	}
	holdBlind(nil)
	c.rows[c.paths[6]].Plays = 1
	for _, row := range labSamples(0, true) {
		if row.digest == a.Digest {
			t.Fatal("duplicate of previously-played photo counted as unseen")
		}
	}
}

func TestTaste5EvaluationDenominatorsAndHistory(t *testing.T) {
	ratingFixture(t)
	now := time.Now()
	items := []labImage{
		{tastePhoto: tastePhoto{digest: "a"}, hash: 1},
		{tastePhoto: tastePhoto{digest: "b"}, hash: 3},
		{tastePhoto: tastePhoto{digest: "c"}, hash: 0xff00},
		{tastePhoto: tastePhoto{digest: "d"}, hash: 0x77770000},
		{tastePhoto: tastePhoto{digest: "e"}, hash: 0x222222222},
	}
	if auditRate(0, 0) != "未评估" {
		t.Fatal("zero denominator")
	}
	f := tasteFile{Ratings: []photoRating{{Digest: "b", Score: 59}}}
	f.Audit.Low = []auditLow{{Day: now.AddDate(0, 0, -30).Format(time.DateOnly), Digest: "a"}, {Day: now.AddDate(0, 0, -29).Format(time.DateOnly), Digest: "d"}}
	auditPrior(items, f, now)
	if items[0].previousLow || !items[1].previousLow || !items[3].previousLow {
		t.Fatal("low window")
	}
	var answered []labImage
	for i, id := range []uintptr{labLeft, labHigh, labMid, labRight, labSkip} {
		rec, low := auditGrade(items[i], answered, id)
		if id == labSkip {
			if rec.Graded != 0 || rec.Reviewed != 0 || low != "" {
				t.Fatal("skip counted")
			}
			continue
		}
		if err := auditSave(rec, low); err != nil {
			t.Fatal(err)
		}
		answered = append(answered, items[i])
	}
	tasteStop()
	tasteStart()
	result := auditSummary(tasteCurrent(), time.Now())
	if result.Graded != 4 || result.At80 != 2 || result.At90 != 1 || result.Below60 != 1 || result.SimilarAgain != 1 || result.LowAgain != 2 || result.Recommendations != 4 {
		t.Fatal(result)
	}
	if auditRate(result.At80, result.Graded) != "50.0% (2/4)" || len(tasteCurrent().Ratings) > 0 || len(taste4Tags()) > 0 || len(tasteCurrent().Feedback) > 0 {
		t.Fatal("evaluation leakage")
	}
	auditPrior(items, tasteCurrent(), now)
	if !items[3].previousLow || items[0].previousLow || items[1].previousLow {
		t.Fatal("prior cohort")
	}
}

func TestTaste5PurgeAllProfiles(t *testing.T) {
	c := ratingFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	dnaStart()
	defer dnaStop()
	portraitPrefs.Lock()
	config, dirty := portraitPrefs.portraitConfig, portraitPrefs.dirty
	portraitPrefs.Unlock()
	defer func() {
		portraitPrefs.Lock()
		portraitPrefs.portraitConfig, portraitPrefs.dirty = config, dirty
		portraitPrefs.Unlock()
	}()
	sample := c.rows[c.paths[0]]
	for i := range 2 {
		if i != 0 {
			if err := taste5Change("夜景", true); err != nil {
				t.Fatal(err)
			}
		}
		if e := taste4SetTag("星空", 3); e != nil {
			t.Fatal(e)
		}
		source, ok := ratingSource(sample.Path)
		if !ok {
			t.Fatal("no source")
		}
		if e := savePhotoRating(sample.Path, source, 22, false); e != nil {
			t.Fatal(e)
		}
		img, _ := labLookup(sample.Path, sample.Digest)
		if e := taste5Reason(img, focusScene); e != nil {
			t.Fatal(e)
		}
		if e := auditSave(preferenceDay{Graded: 1, Below60: 1}, sample.Digest); e != nil {
			t.Fatal(e)
		}
	}
	if e := clearRatingsAndTrend(); e != nil {
		t.Fatal(e)
	}
	tasteStop()
	tasteStart()
	f := tasteCurrent()
	if len(f.Profiles) != 1 {
		t.Fatal("premature profile removal")
	}
	for _, p := range []tasteFile{f, f.Profiles[taste5Default]} {
		if len(p.Ratings)+len(p.Trend)+len(p.Reasons)+len(p.Audit.Low)+len(p.Audit.Days) != 0 || p.TagBoost["星空"] != 3 {
			t.Fatal("profile purge incomplete")
		}
	}
	if e := aiResetProfile(); e != nil {
		t.Fatal(e)
	}
	tasteStop()
	tasteStart()
	if taste5Name() != taste5Default || len(taste5Names()) != 1 || len(taste4Tags()) != 0 || len(aiProfile()) != 0 {
		t.Fatal("global reset incomplete")
	}
}
