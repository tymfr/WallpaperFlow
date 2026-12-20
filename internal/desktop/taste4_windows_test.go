package desktop

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"runtime"
	"slices"
	"syscall"
	"testing"
)

func TestTaste4Tiers(t *testing.T) {
	for n, w := range map[int]int{0: -5, 39: -5, 40: -2, 59: -2, 60: 0, 69: 0, 70: 1, 79: 1, 80: 2, 89: 2, 90: 3, 94: 3, 95: 5, 100: 5} {
		if taste4RatingWeight(n) != w {
			t.Fatalf("score %d", n)
		}
	}
	if taste4Vote(photoRating{Original: 98, Score: 95}) != 5 || taste4Vote(photoRating{Original: 1, Score: 39}) != -5 {
		t.Fatal("strong examples must not be reversed by model scores")
	}
	if len(focusNames) != focusCount {
		t.Fatal("missing selector")
	}
	for tag, axis := range map[string]int{"汉服": focusClothes, "低饱和": focusColor, "偏侧构图": focusLayout, "胶片": focusPhotography, "森林": focusScene, "逆光": focusLight, "梦幻": focusMood, "侧脸": focusPose, "盘发": focusHair, "淡妆": focusMakeup} {
		if got := taste4TagFocus(tag); got != axis {
			t.Fatal(tag, got, axis)
		}
	}
}
func TestTaste4Incremental(t *testing.T) {
	loads := 0
	labels := func(d string, _ map[string]taste4Example) []string {
		loads++
		if d == "a" {
			return []string{"暖色", "汉服", "暖色", "未知标签"}
		}
		return []string{"冷色", "旗袍"}
	}
	f := tasteFile{Ratings: []photoRating{{Digest: "a", Score: 95}, {Digest: "b", Score: 39}}}
	m := taste4Learn(f, nil, labels)
	if loads != 2 || m.weights["暖色"] != 5 || m.weights["冷色"] != -5 || m.weights["未知标签"] != 0 || m.evidence[focusColor] != 2 {
		t.Fatal(m.weights)
	}
	f.Ratings[0].Score = 19
	next := taste4Learn(f, m, labels)
	if loads != 3 || m.weights["暖色"] != 5 || next.weights["暖色"] != -5 {
		t.Fatal("incremental update", loads, m.weights, next.weights)
	}
	f.Removed = map[string]bool{"a": true}
	updated := taste4Learn(f, next, labels)
	if updated.weights["暖色"] != 0 || loads != 3 || updated.evidence[focusColor] != 1 {
		t.Fatal("inverse update")
	}
	if rebuilt := taste4Learn(f, nil, labels); !maps.Equal(updated.weights, rebuilt.weights) || updated.evidence != rebuilt.evidence {
		t.Fatal("replay mismatch")
	}
	flags := map[string]bool{"b": true}
	old := auditHold.Swap(&flags)
	defer auditHold.Store(old)
	if held := taste4Learn(f, updated, labels); len(held.examples) != 0 || len(held.weights) != 0 {
		t.Fatal("held sample retained")
	}
}
func TestTaste4Confidence(t *testing.T) {
	item := func(n int, tag string) trainingOption {
		return trainingOption{estimate: preferenceEstimate{score: n, tags: []string{tag}}}
	}
	a, b := item(49, "汉服"), item(51, "旗袍")
	small := comparePriority(a, b, focusClothes)
	if small <= comparePriority(item(88, "汉服"), item(89, "旗袍"), focusClothes) || small <= comparePriority(a, item(20, "旗袍"), focusClothes) || small <= comparePriority(a, a, focusClothes) {
		t.Fatal("ambiguous pair did not win")
	}
	a.used = 1
	if small <= comparePriority(a, b, focusClothes) {
		t.Fatal("duplicate pair")
	}
}
func TestTaste4DailyAndReportIntegration(t *testing.T) {
	c, pair := meshFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	a.AutoTags = []string{"人像", "汉服", "暖色", "森林"}
	b.AutoTags = []string{"人像", "旗袍", "冷色", "海洋"}
	if err := dailyChooseFocus(pair, tasteLeft, focusClothes); err != nil {
		t.Fatal(err)
	}
	if tasteCurrent().Daily[0].Focus != focusClothes || len(activeTaste.Load().votes) != 0 || len(taste4Tags()) != 2 {
		t.Fatal("dimension leak", taste4Tags())
	}
	if meshAxisScore(a.Digest, focusEyes) != 50 || dnaMatch("new", []string{"暖色", "森林"}, 50) != 50 {
		t.Fatal("unrelated dimensions affected")
	}
	if dnaMatch("new", []string{"汉服"}, 50) <= 50 || dnaMatch("new", []string{"旗袍"}, 50) >= 50 {
		t.Fatal("missing preference")
	}
	dims := taste4Dimensions(a.Digest, a.AutoTags)
	dress := dims[focusClothes-1]
	if dress.Score <= 50 || dress.Evidence != 2 || !slices.Equal(dress.Tags, []string{"汉服"}) || dims[focusColor-1].Score != 50 {
		t.Fatal(dims)
	}
	if err := taste4SetTag("汉服", -10); err != nil || dnaMatch("new", []string{"汉服"}, 50) >= 50 {
		t.Fatal("override", err)
	}
	if taste4SetTag("自定义私密标签", 4) == nil || taste4SetTag("汉服", 11) == nil {
		t.Fatal("unvalidated input")
	}
	raw, e := os.ReadFile(dataPath("taste.json"))
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte("汉服")) {
		t.Fatal("taste storage")
	}
	tasteStop()
	tasteStart()
	if taste4Tags()["汉服"] >= 0 || taste4SetTag("汉服", 0) != nil || taste4Tags()["汉服"] <= 0 {
		t.Fatal("reload")
	}
	if top := taste4Summary()[focusClothes-1]; !slices.Equal(top.Tags, []string{"汉服"}) {
		t.Fatal(top)
	}
	if e := undoLearning(2); e != nil || len(taste4Tags()) != 0 {
		t.Fatal("undo", e)
	}
	if e := dailyChooseFocus(pair, tasteRight, focusEyes); e != nil || meshAxisScore(a.Digest, focusEyes) >= 50 || meshAxisScore(b.Digest, focusEyes) <= 50 {
		t.Fatal("eyes", e)
	}
	if e := meshSet(false); e != nil {
		t.Fatal(e)
	}
	if eyes := taste4Dimensions(b.Digest, b.AutoTags)[focusEyes-1]; eyes.Evidence != 0 || eyes.Score != 50 || dailyChooseFocus(pair, tasteLeft, focusEyes) == nil {
		t.Fatal("disabled geometry")
	}
	if taste4SetTag("汉服", 4) != nil || tasteStore(tasteFile{}) != nil || len(taste4Tags()) != 0 {
		t.Fatal("reset")
	}
}
func TestTaste4CachedVectorsAndFloor(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	src, _ := ratingSource(a.Path)
	if err := savePhotoRating(a.Path, src, 95, false); err != nil {
		t.Fatal(err)
	}
	feature := activeTaste.Load().features[a.Digest]
	if feature == nil || taste4Tags()["星空"] != 5 {
		t.Fatal("missing cached example")
	}
	src2, _ := ratingSource(b.Path)
	if err := savePhotoRating(b.Path, src2, 39, false); err != nil {
		t.Fatal(err)
	}
	if activeTaste.Load().features[a.Digest] != feature || taste4Tags()["雪山"] != -5 {
		t.Fatal("unchanged vector reloaded")
	}
	for _, p := range candidatesByFocus(false, 0) {
		if p.digest == b.Digest {
			t.Fatal("vetoed candidate")
		}
	}
	if dailyChoose([2]tastePhoto{{path: a.Path, digest: a.Digest}, {path: b.Path, digest: b.Digest}}, tasteLeft) == nil {
		t.Fatal("stale pair accepted")
	}
}
func TestTaste4NativeDaily(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	c.rows[c.paths[0]].AutoTags = []string{"汉服", "暖色"}
	c.rows[c.paths[1]].AutoTags = []string{"旗袍", "冷色"}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if e := register(tasteClass, tasteProc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
		t.Fatal(e)
	}
	tasteRegistered = true
	h, e := createWindow(0x08000080, tasteClass, title, wsPopup|0x02000000, -18000, -18000, tasteWidth, tasteHeight, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupTaste(h)
	defer closeTaste()
	u := tasteView
	setSelection(u.scope, 2)
	send(h, wmCommand, trainScope+65536, u.scope)
	setSelection(u.focus, focusClothes)
	send(h, wmCommand, trainFocus+65536, u.focus)
	if u.axis() != focusClothes || u.pair[0].digest == "" {
		t.Fatal("selector", u.notice)
	}
	send(h, wmCommand, trainB, 0)
	if f := tasteCurrent(); len(f.Daily) != 1 || f.Daily[0].Focus != focusClothes || len(taste4Tags()) != 2 {
		t.Fatal("choice", u.notice)
	}
	send(h, wmCommand, trainUndo, 0)
	if len(tasteCurrent().Daily) != 0 || len(taste4Tags()) != 0 {
		t.Fatal("undo", u.notice)
	}
}
