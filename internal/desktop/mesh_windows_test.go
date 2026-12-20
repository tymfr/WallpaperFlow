package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func mockMesh() (p [478 * 3]float32) {
	for i := range 478 {
		p[3*i] = 128
		p[3*i+1] = 120
	}
	for i, xy := range map[int][2]float32{
		10: {128, 30}, 152: {128, 213}, 234: {54, 105}, 454: {202, 105}, 1: {128, 139},
		33: {80, 100}, 263: {176, 100}, 133: {108, 103}, 362: {148, 103}, 61: {99, 164}, 291: {157, 164},
		13: {128, 168}, 14: {128, 172}, 172: {72, 170}, 397: {184, 170}, 132: {60, 142}, 361: {196, 142}, 148: {105, 207}, 377: {151, 207},
		159: {94, 96}, 145: {94, 106}, 386: {162, 96}, 374: {162, 106}, 105: {94, 79}, 334: {162, 79}, 98: {111, 140}, 327: {145, 140}, 2: {128, 146}, 0: {128, 160}, 17: {128, 179},
	} {
		p[i*3] = xy[0]
		p[i*3+1] = xy[1]
	}
	return
}
func TestMeshGeometry(t *testing.T) {
	if !meshVerified() {
		t.Fatal("unexpected embedded model")
	}
	p := mockMesh()
	shape := meshRatios(p, 6)
	if shape == (meshShape{}) || shape[0][0] != 38 || shape[1][0] != 10 || shape[2][0] != 16 {
		t.Fatal(shape)
	}
	rotated := p
	for i := range 478 {
		x, y := float64(p[i*3]-128), float64(p[i*3+1]-128)
		rotated[i*3] = float32(128 + .8*(x*math.Cos(.2)-y*math.Sin(.2)))
		rotated[i*3+1] = float32(128 + .8*(x*math.Sin(.2)+y*math.Cos(.2)))
	}
	if got := meshRatios(rotated, 6); got != shape {
		t.Fatal("scale or roll changed proportions", got)
	}
	if meshRatios(p, -2) != (meshShape{}) {
		t.Fatal("low confidence")
	}
	for _, c := range []struct {
		i int
		x float32
	}{{1, 179}, {33, 0}, {13, float32(math.NaN())}, {61, 250}, {105, float32(math.Inf(1))}} {
		bad := p
		bad[c.i*3] = c.x
		if meshRatios(bad, 6) != (meshShape{}) {
			t.Fatal("accepted invalid geometry", c.i)
		}
	}
}
func TestMeshMultiplePreferences(t *testing.T) {
	a := meshRatios(mockMesh(), 7)
	b := a
	mid := a
	for i := range a[0] {
		b[0][i] += 16
		mid[0][i] += 8
	}
	cache := contourCache{Advanced: true, Details: map[string]meshShape{"a": a, "b": b, "c": a, "d": b}, References: map[string]bool{"a": true, "b": true, "c": true, "d": true}}
	var p meshProfile
	p.train(cache, tasteFile{})
	score := func(v meshShape) int { n, _ := p.adjust(v, focusContour); return n }
	if p.samples != 4 || len(p.references[0]) != 2 || score(a) <= score(mid) || score(b) <= score(mid) {
		t.Fatal("preference groups collapsed")
	}
	cache.References = nil
	for _, choice := range []int{tasteLeft, tasteRight, tasteBoth, tasteNeither, tasteSkip} {
		p.train(cache, tasteFile{Portraits: []tasteAnswer{{Left: "a", Right: "b", Choice: choice, Focus: focusContour}}})
		l, r := score(a), score(b)
		if choice == tasteLeft && l <= r || choice == tasteRight && l >= r || choice == tasteBoth && min(l, r) <= 0 || choice == tasteNeither && max(l, r) >= 0 || choice == tasteSkip && (l != 0 || r != 0) {
			t.Fatal(choice, l, r)
		}
		if n, _ := p.adjust(a, focusEyes); n != 0 {
			t.Fatal("shape polluted eye training")
		}
	}
	p.train(cache, tasteFile{Portraits: []tasteAnswer{{Left: "a", Right: "b", Choice: tasteLeft, Focus: focusMood}}})
	if score(a) != 0 {
		t.Fatal("mood should only train the image model")
	}
	p.train(cache, tasteFile{Ratings: []photoRating{{Digest: "a", Score: 67, Original: 93}, {Digest: "b", Score: 90, Original: 61}}})
	if score(a) >= 0 || score(b) <= 0 {
		t.Fatal("relative rating correction")
	}
}
func meshFixture(t *testing.T) (*localCatalog, [2]tastePhoto) {
	t.Helper()
	c := ratingFixture(t)
	old := localProtection.Swap(true)
	t.Cleanup(func() { dnaStop(); localProtection.Store(old) })
	dnaStart()
	if err := dnaConfigure(dnaConfig{Enabled: true}, false); err != nil {
		t.Fatal(err)
	}
	if err := meshSet(true); err != nil {
		t.Fatal(err)
	}
	var pair [2]tastePhoto
	shape := meshRatios(mockMesh(), 6)
	dna.Lock()
	dna.cache.Details = map[string]meshShape{}
	for i := range 3 {
		r := c.rows[c.paths[i]]
		r.AutoTags = append(r.AutoTags, "人像")
		if i == 2 {
			continue
		}
		pair[i] = tastePhoto{r.Path, r.Thumb, r.Digest}
		v := shape
		if i == 1 {
			v[1] = [4]uint8{15, 24, 28, 14}
		}
		dna.cache.Details[r.Digest] = v
	}
	dna.usable = 2
	dna.dirty++
	dna.Unlock()
	dnaFlush()
	return c, pair
}
func TestMeshLearningIntegration(t *testing.T) {
	c, pair := meshFixture(t)
	a, b := pair[0].digest, pair[1].digest
	if len(candidatesByFocus(true, focusEyes)) != 2 {
		t.Fatal("eligible pair")
	}
	bad := pair
	bad[0].digest = "missing"
	if tasteChooseFocus(bad, tasteLeft, true, focusEyes) == nil {
		t.Fatal("accepted missing detail")
	}
	if err := tasteChooseFocus(pair, tasteLeft, true, focusEyes); err != nil {
		t.Fatal(err)
	}
	if meshAxisScore(a, focusEyes) <= meshAxisScore(b, focusEyes) || meshAxisScore(a, focusExpression) != 50 || len(activePortrait.Load().votes) != 0 {
		t.Fatal("focus was not isolated")
	}
	if delta, why := dnaAdjustment(a, nil); delta <= 0 || !strings.Contains(why, "眉眼") {
		t.Fatal("explanation", delta, why)
	}
	original := *c.rows[c.paths[0]].AI
	hits, e := aiQuery(context.Background(), "portrait", "")
	if e != nil || len(hits) < 2 || hits[0].Item.Path != pair[0].path || *c.rows[c.paths[0]].AI != original {
		t.Fatal("ranking or original changed", e)
	}
	var rec jobRecord
	rec.Digest = a
	rec.setPickResult(aiResult{Tags: []string{"人像"}, Preference: 50}, jobSpec{AI: pickPortrait})
	rec.rescorePick(jobSpec{AI: pickPortrait}, nil, nil)
	if rec.AI.Parts[6] <= 50 {
		t.Fatal("missing pick preference")
	}
	if !slices.Equal(prioritizedAnalysis([]string{c.paths[2], c.paths[0], c.paths[1]}, c.rows), []string{c.paths[0], c.paths[1], c.paths[2]}) {
		t.Fatal("upgrade priority")
	}
	raw, e := os.ReadFile(dataPath("contour.json"))
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte(a)) || bytes.Contains(raw, []byte("Details")) {
		t.Fatal("unprotected cache", e)
	}
	dnaStop()
	tasteStop()
	tasteStart()
	dnaStart()
	if !meshAvailable(a) || dnaMatch(a, nil, 50) <= dnaMatch(b, nil, 50) || tasteCurrent().Portraits[0].Focus != focusEyes {
		t.Fatal("restart")
	}
	if e := meshSet(false); e != nil || meshAvailable(a) || dnaMatch(a, nil, 50) != 50 {
		t.Fatal("disabled still used", e)
	}
	if e := meshSet(true); e != nil || !meshAvailable(a) {
		t.Fatal("resume", e)
	}
	if e := undoLearning(1); e != nil || dnaMatch(a, nil, 50) != 50 {
		t.Fatal("undo", e)
	}
	if e := clearContours(); e != nil {
		t.Fatal(e)
	}
	dnaStart()
	if _, e := os.Stat(dataPath("contour.json")); !os.IsNotExist(e) || meshAvailable(a) || dnaOptions().Enabled {
		t.Fatal("erasure")
	}
}
func TestMeshLegacyUpgrade(t *testing.T) {
	ratingFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	defer dnaStop()
	if e := atomicJSON(dataPath("dna.json"), dnaConfig{Enabled: true}); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(dataPath("contour.json"), map[string]any{"Shapes": map[string]contourShape{"a": {41, 42, 24, 16}}, "References": map[string]bool{"a": true}}); e != nil {
		t.Fatal(e)
	}
	dnaStart()
	if on, _, _ := meshStatus(); on || contourMissing("a") {
		t.Fatal("legacy data should not enable detailed learning")
	}
	if e := meshSet(true); e != nil || !contourMissing("a") {
		t.Fatal("legacy needs detailed analysis", e)
	}
	if e := dnaConfigure(dnaConfig{}, false); e != nil {
		t.Fatal(e)
	}
	if e := dnaConfigure(dnaConfig{Enabled: true}, false); e != nil || contourMissing("a") {
		t.Fatal("old shape lost or detailed consent restored")
	}
}
func TestMeshRealInference(t *testing.T) {
	path := os.Getenv("WF_CROP_FIXTURE")
	if path == "" {
		t.Skip("optional public astronaut image")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		t.Fatal(err)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	img, err := renderOpen(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer img.close()
	faces, err := detectSubjects(img)
	if err != nil || len(faces) != 1 {
		t.Fatal(err)
	}
	s, e := meshPredict(img, faces)
	if e != nil || s == (meshShape{}) {
		t.Fatal("no landmarks", e)
	}
	for _, invalid := range [][]subjectBox{nil, {faces[0], faces[0]}, {{.2, .3, .01, .02}}, {{0, .3, .3, .2}}} {
		if v, e := meshPredict(img, invalid); e != nil || v != (meshShape{}) {
			t.Fatal("unexpected partial face")
		}
	}
	_, pair := meshFixture(t)
	digest := pair[0].digest
	dna.Lock()
	delete(dna.cache.Details, digest)
	dna.usable--
	dna.Unlock()
	dnaAnalyze(digest, img, faces)
	if !meshAvailable(digest) || contourMissing(digest) {
		t.Fatal("inference not cached")
	}
	// Simulate a v1 catalog entry where the expensive CLIP vector and
	// single-person detection already exist. No CLIP download is needed.
	a, err := newAIAnalyzer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	a.people = true
	a.needNima = false
	hash, err := albumFileHash(path)
	if err != nil {
		t.Fatal(err)
	}
	feat := aiFeature{Vision: aiPack(append([]float32{1}, make([]float32, 511)...)), Beauty: 83, Labels: []string{"人像", "单人"}, People: 2, HeadChecked: true}
	data, _ := json.Marshal(feat)
	if err = a.db.query("INSERT OR REPLACE INTO features(hash,data) VALUES(?,?)", nil, aiFeatureKey(hash), string(data)); err != nil {
		t.Fatal(err)
	}
	aiExclusions([]string{path})
	if _, err = a.analyze(path, hash, qualityResult{}); err != nil || meshAvailable(hash) {
		t.Fatal("exclusion", err)
	}
	aiExclusions(nil)
	a.skipContour = true
	if _, err = a.analyze(path, hash, qualityResult{}); err != nil || meshAvailable(hash) {
		t.Fatal("health review", err)
	}
	a.skipContour = false
	if _, err = a.analyze(path, hash, qualityResult{}); err != nil || !meshAvailable(hash) {
		t.Fatal("upgrade", err)
	}
	got, err := aiRead(a.db, hash)
	if err != nil || got.Beauty != 83 || got.Vision != feat.Vision || a.clip != nil {
		t.Fatal("unexpected re-encoding", err)
	}
	dnaReferences(map[string]bool{hash: true})
	if _, n, _ := meshStatus(); n != 1 {
		t.Fatal("sample not learned")
	}
	a.release()
	if _, err = a.analyze(path, hash, qualityResult{}); err != nil || a.held {
		t.Fatal("cache hit repeated inference", err)
	}
}
func TestMeshNativePortraitControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	meshFixture(t)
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
	setSelection(u.scope, 1)
	send(h, wmCommand, trainScope+65536, u.scope)
	setSelection(u.focus, focusEyes)
	send(h, wmCommand, trainFocus+65536, u.focus)
	if u.pair[0].digest == "" || u.axis() != focusEyes {
		t.Fatal("no focused pair")
	}
	send(h, wmCommand, trainA, 0)
	if f := tasteCurrent(); len(f.Portraits) != 1 || f.Portraits[0].Focus != focusEyes {
		t.Fatal("choice missing", u.notice)
	}
	setSelection(u.scope, 0)
	send(h, wmCommand, trainScope+65536, u.scope)
	if u.axis() != 0 {
		t.Fatal("focus leaked to general training")
	}
}
