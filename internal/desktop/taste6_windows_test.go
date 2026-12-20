package desktop

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func model6Rows() []taste6Example {
	var rows []taste6Example
	for i := 0; i < 160; i++ {
		tag, score := "暖色", 90
		if i%2 != 0 {
			tag, score = "冷色", 25
		}
		rows = append(rows, taste6Example{photo: tastePhoto{digest: fmt.Sprintf("test-%03d", i)}, score: score, tags: []string{tag}, marks: aiMarks{Version: aiVersion, Aesthetic: 72, Technical: 80, Fit: 81, Color: 66, Clean: 82, Composition: 80}})
	}
	return rows
}
func TestTaste6HoldoutAndRegression(t *testing.T) {
	list := model6Rows()
	m, e := taste6Fit(list, nil)
	if e != nil {
		t.Fatal(e)
	}
	if m.Validation.Count < 10 || m.Count+m.Validation.Count != len(list) || m.Validation.mae() >= 10 || m.Validation.Within10 != m.Validation.Count || m.Baseline.mae() <= m.Validation.mae() {
		t.Fatal(m)
	}
	positive, confidence, why := m.predict(list[0].marks, list[0].tags)
	if positive < 75 || confidence <= 0 || confidence > 100 || !strings.Contains(why, "暖色") {
		t.Fatal(positive, confidence, why)
	}
	for i, r := range list {
		if taste6Held(r.photo.digest) {
			list[i].score = 100 - r.score
		}
	}
	next, e := taste6Fit(append(list, list...), m)
	if e != nil || m.Intercept != next.Intercept || m.Factors != next.Factors || !maps.Equal(m.Tags, next.Tags) || next.Validation.mae() <= 30 || next.Prior != next.Validation {
		t.Fatal("leakage or incomparable validation", e)
	}
	for i := range list {
		list[i].reference = taste6Held(list[i].photo.digest)
	}
	empty, e := taste6Fit(list, nil)
	if e != nil || empty.Validation.Count != 0 || empty.Validation.report() != "未评估" {
		t.Fatal(e)
	}
	if _, err := taste6Fit(list[:4], nil); err == nil {
		t.Fatal("fitted with too few rows")
	}
}
func TestTaste6LocalModelIntegration(t *testing.T) {
	c := ratingFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	rows := model6Rows()
	f := tasteFile{}
	for i, x := range rows {
		r := *c.rows[c.paths[i%3]]
		r.Path = filepath.Join(filepath.Dir(r.Path), x.photo.digest+".jpg")
		r.Digest = x.photo.digest
		r.AutoTags = x.tags
		r.AI = &x.marks
		c.paths = append(c.paths, catKey(r.Path))
		c.rows[catKey(r.Path)] = &r
		f.Ratings = append(f.Ratings, photoRating{Digest: r.Digest, Score: x.score, Original: 58})
	}
	if e := tasteStore(f); e != nil {
		t.Fatal(e)
	}
	if err := taste6Train(); err != nil {
		t.Fatal(err)
	}
	if taste6CurrentVersion() != 1 {
		t.Fatal("version")
	}
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	a.AutoTags = []string{"暖色"}
	b.AutoTags = []string{"冷色"}
	s := taste6Score(a.Digest, a.AutoTags, *a.AI, 50)
	if !s.Trained || s.Rated || s.Predicted < 80 || s.Confidence == 0 || s.Technical != a.AI.Technical || s.Fit != a.AI.Fit {
		t.Fatal(s)
	}
	v := taste6Score(rows[1].photo.digest, a.AutoTags, *a.AI, 90)
	if !v.Rated || v.Total != 25 || v.Personal != 25 || !skipRecommendation(rows[1].photo.digest) {
		t.Fatal("lost override", v)
	}
	cards, e := aiQuery(context.Background(), "like", "")
	if e != nil || !slices.ContainsFunc(cards, func(card aiCard) bool {
		return card.Item.Path == a.Path && card.Score == s.Total && card.Personal == s.Predicted
	}) {
		t.Fatal("query didn't use model", e)
	}
	p := taste6Options(tasteCurrent())
	p.Weights = [5]int{0, 0, 0, 100, 0}
	if taste6Save(p) != nil || taste6Score(a.Digest, a.AutoTags, *a.AI, 50).Total != a.AI.Technical {
		t.Fatal("weights")
	}
	p.Weights = [5]int{0, 100, 0, 0, 0}
	if taste6Save(p) == nil {
		t.Fatal("invalid weights")
	}
	if taste6Train() != nil || taste6CurrentVersion() != 2 || taste6Options(tasteCurrent()).Current.Prior.Count == 0 {
		t.Fatal("retrain")
	}
	tasteStop()
	tasteStart()
	if e = taste6Restore(); e != nil || taste6CurrentVersion() != 1 {
		t.Fatal("rollback", e)
	}
	if e = taste5Change("另一套", true); e != nil || taste6CurrentVersion() != 0 {
		t.Fatal(e)
	}
	if e := clearRatingsAndTrend(); e != nil {
		t.Fatal(e)
	}
	if e = taste5Change(taste5Default, false); e != nil || taste6CurrentVersion() != 0 || taste6Restore() == nil {
		t.Fatal("persisted model after purge", e)
	}
}
func TestTaste6SamplesAndActiveLearning(t *testing.T) {
	c := ratingFixture(t)
	portraitPrefs.Lock()
	prev := portraitPrefs.Folder
	portraitPrefs.Folder = filepath.Dir(c.rows[c.paths[0]].Path)
	portraitPrefs.Unlock()
	defer func() { portraitPrefs.Lock(); portraitPrefs.Folder = prev; portraitPrefs.Unlock() }()
	r := *c.rows[c.paths[0]]
	r.Path = filepath.Join(filepath.Dir(r.Path), "甄选", "nested", "hidden.jpg")
	r.Digest = "excluded"
	c.rows[catKey(r.Path)] = &r
	c.paths = append(c.paths, catKey(r.Path))
	items := taste6Collect(sixRoot, "")
	if len(items) == 0 || slices.ContainsFunc(items, func(x taste6Example) bool { return x.photo.digest == r.Digest }) {
		t.Fatal("included nested output")
	}
	if e := taste6Examples(items[:1], false); e != nil || len(taste6Collect(sixAdded, "")) != 1 {
		t.Fatal(e)
	}
	if e := taste6Examples(items[:1], true); e != nil || len(taste6Collect(sixAdded, "")) != 0 || len(taste6Collect(sixExcluded, "")) != 1 {
		t.Fatal(e)
	}
	p := taste6Options(tasteCurrent())
	p.Limit = 10
	if e := taste6Save(p); e != nil {
		t.Fatal(e)
	}
	daily := taste6Uncertain(10)
	if len(daily) == 0 || len(daily) > 10 {
		t.Fatal("size")
	}
	d := daily[0].photo.digest
	if taste6DailyDone(d) != nil || taste6DailyDone(d) == nil || slices.ContainsFunc(taste6Uncertain(10), func(x taste6Example) bool { return x.photo.digest == d }) {
		t.Fatal("daily repetition")
	}
	prefs.Safety = true
	if len(taste6Uncertain(10)) != 0 || taste6Train() == nil || taste6Save(p) == nil {
		t.Fatal("private mode")
	}
}
func TestTaste6Native(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if e := register(taste6Class, taste6Proc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
		t.Fatal(e)
	}
	modelRegistered = true
	h, e := createWindow(0x08000080, taste6Class, title, wsPopup|0x02000000, -18000, -18000, 920, 572, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupTaste6(h)
	defer closeTaste6()
	u := modelUI
	send(h, wmCommand, t6Adjust, 0)
	if !taste6Options(tasteCurrent()).Configured {
		t.Fatal(u.notice)
	}
	send(h, wmCommand, t6Daily, 0)
	if len(u.rows) == 0 {
		t.Fatal("no daily items")
	}
	d := u.rows[0].photo.digest
	setText(u.rate, "95")
	send(h, wmCommand, t6DailySave, 0)
	if r, ok := personalRating(d); !ok || r.Score != 95 || len(taste6Options(tasteCurrent()).Done) != 1 {
		t.Fatal(u.notice)
	}
	send(h, wmCommand, t6Samples, 0)
	setSelection(u.scope, sixRatings)
	send(h, wmCommand, t6Scope+65536, u.scope)
	if len(u.rows) != 1 || u.rows[0].photo.digest != d {
		t.Fatal("sample edit")
	}
	closeTaste()
	if taste6Window() != 0 {
		t.Fatal("window leak")
	}
}
