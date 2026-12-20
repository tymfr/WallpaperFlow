package desktop

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestDNAProfilePrivacyIntegration(t *testing.T) {
	c := ratingFixture(t)
	protected := localProtection.Swap(true)
	defer localProtection.Store(protected)
	dnaStart()
	defer dnaStop()
	d := c.rows[c.paths[0]].Digest
	if contourMissing(d) || dnaMatch(d, nil, 45) != 45 {
		t.Fatal("opt-in required")
	}
	cfg := dnaConfig{Enabled: true}
	cfg.Weights[1] = 2
	if err := dnaConfigure(cfg, false); err != nil {
		t.Fatal(err)
	}
	if dnaMatch(d, []string{"汉服", "旗袍"}, 50) != 54 {
		t.Fatal("duplicate weight")
	}
	shape := contourShape{39, 41, 23, 17}
	dna.Lock()
	dna.cache.Shapes = map[string]contourShape{d: shape, "b": shape, "c": shape, "x": shape, "far": {29, 31, 13, 27}}
	dna.Unlock()
	dnaReferences(map[string]bool{d: true, "b": true, "c": true, "x": true})
	raw, err := os.ReadFile(dataPath("contour.json"))
	if err != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte(d)) || bytes.Contains(raw, []byte("References")) {
		t.Fatal("unencrypted ratios")
	}
	dnaStop()
	dnaStart()
	if dnaMatch(d, nil, 50) <= 50 || dnaMatch("far", nil, 50) >= 50 || dnaMatch("unknown", nil, 50) != 50 {
		t.Fatal("matching or reload")
	}
	f := tasteCurrent()
	f.Ratings = []photoRating{{Digest: d, Score: 10, Original: 80, Portrait: true}}
	if e := tasteStore(f); e != nil || personalizedScore(d, 95) != 10 || dnaMatch(d, nil, 50) != 10 || dnaMatch("b", nil, 50) >= 50 {
		t.Fatal("correction", e)
	}
	if e := undoLearning(3); e != nil || dnaMatch(d, nil, 50) <= 50 {
		t.Fatal(e)
	}
	cfg.Enabled = false
	if e := dnaConfigure(cfg, false); e != nil || dnaMatch(d, nil, 50) != 50 || contourMissing("new") {
		t.Fatal("disabled", e)
	}
	if e := clearContours(); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(dataPath("contour.json")); !os.IsNotExist(e) {
		t.Fatal("not erased")
	}
	dnaStart()
	if dnaOptions().Enabled {
		t.Fatal("enabled after erasure")
	}
}
func TestDNAActiveDaily(t *testing.T) {
	c := ratingFixture(t)
	photos := tasteCandidates()
	if len(photos) < 2 || c == nil {
		t.Fatal("missing fixture")
	}
	for i := range 5 {
		pair := activeCompare(tasteNext(photos, tasteFile{}), photos, tasteFile{})
		if err := dailyChoose(pair, tasteLeft); err != nil {
			t.Fatal(i, err)
		}
	}
	if dailyChoose([2]tastePhoto{photos[0], photos[1]}, tasteRight) == nil {
		t.Fatal("limit")
	}
	if len(dailySlice(tasteCurrent())) != 5 {
		t.Fatal("daily")
	}
	if err := undoLearning(2); err != nil || len(dailySlice(tasteCurrent())) != 4 {
		t.Fatal("undo", err)
	}
	f := tasteCurrent()
	f.Day = time.Now().AddDate(0, 0, -1).Format("2006-01-02")
	if len(dailySlice(f)) != 0 || !strings.Contains(agreement([]int{0, -1, 0, 1}), "50%") {
		t.Fatal("time or ties")
	}
}
func TestDNARealInference(t *testing.T) {
	if !contourVerified() {
		t.Fatal("model")
	}
	if contourRatios([70]float32{}) != (contourShape{}) {
		t.Fatal("invalid geometry")
	}
	path := os.Getenv("WF_CROP_FIXTURE")
	if path == "" {
		return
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
		t.Fatal("fixture", err)
	}
	if shape, err := contourPredict(img, faces); err != nil || shape == (contourShape{}) {
		t.Fatal("model inference", err)
	}
	for _, invalid := range [][]subjectBox{nil, {faces[0], faces[0]}, {{.4, .4, .01, .01}}, {{0, 0, .3, .4}}} {
		if shape, err := contourPredict(img, invalid); err != nil || shape != (contourShape{}) {
			t.Fatal("invalid case")
		}
	}
}
func TestFallbackIntegrity(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "Fallback", "1.2.3")
	if os.MkdirAll(f, 0700) != nil || os.WriteFile(filepath.Join(f, "PhotoRotator.exe"), []byte("changed"), 0600) != nil {
		t.Fatal("fixture")
	}
	if _, err := fallbackFolder(dir); err == nil {
		t.Fatal("unverified")
	}
}

func TestDNANativeOffscreen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if err := register(dnaClass, dnaProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	dnaRegistered = true
	h, err := createWindow(0x08000080, dnaClass, title, wsPopup|0x02000000, -18000, -18000, 868, 568, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	dnaStart()
	defer dnaStop()
	setupDNA(h)
	defer closeDNA()
	send(h, wmCommand, 9001, 0)
	send(h, wmCommand, dnaSave, 0)
	if dnaOptions().Weights[0] != 1 || dnaOptions().Enabled {
		t.Fatal("unexpected setting")
	}
	dc, _, _ := user.NewProc("GetDC").Call(h)
	defer user.NewProc("ReleaseDC").Call(h, dc)
	dnaView.paint(dc)
	closeDNA()
	if dnaWindow() != 0 {
		t.Fatal("window")
	}
}
