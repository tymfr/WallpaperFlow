package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Re-encode a real test photo on a detached source profile. Only the other
// JPEG is present in the receiving catalog.
func matchFixture111(t *testing.T) (*matchSet111, matchEntry111, string) {
	t.Helper()
	privateTest(t)
	oldTaste, oldPortrait := activeTaste.Load(), activePortrait.Load()
	t.Cleanup(func() { activeTaste.Store(oldTaste); activePortrait.Store(oldPortrait) })
	files := journalFixtures(t, 0)
	r, ok := scoreRow(files[0])
	if !ok {
		t.Fatal("local fixture")
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	im, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "other-computer-original.jpg")
	var buf bytes.Buffer
	if err = jpeg.Encode(&buf, im, &jpeg.Options{Quality: 87}); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	src, err := catBuild(catalogLive.Load().thumbs, catFile{path: path})
	if err != nil || src.Digest == r.Digest {
		t.Fatal("source", err)
	}
	d := src.Digest
	a, err := sealTaste(tasteFile{Ratings: []photoRating{{Digest: d, Score: 89}}}, [8]int{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	payload := archivePayload{Version: portable110, Files: a.Payload.Files, Journey: &journey110{Scope: shareTaste110 | shareNotes110 | shareMarks110, Prints: map[string]print111{d: makePrint111(&src)}, Marks: map[string]uint8{d: like110}, Lessons: map[string]studyEntry{d: {Text: "参考照"}}}}
	sealed, err := archiveSeal(payload)
	if err != nil {
		t.Fatal(err)
	}
	got, err := chooseJourney110(sealed, shareAll110, 0)
	if err != nil {
		t.Fatal(err)
	}
	adjusted, _, err := journeyFiles110(appBase, got.Payload)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(adjusted["preferences.json"], &prefs); err != nil {
		t.Fatal(err)
	}
	var f tasteFile
	if err = json.Unmarshal(adjusted["taste.json"], &f); err != nil {
		t.Fatal(err)
	}
	if err = tasteStore(f); err != nil {
		t.Fatal(err)
	}
	if err = atomicJSON(dataPath(photoNotebookFile), adjusted[photoNotebookFile]); err != nil {
		t.Fatal(err)
	}
	prefs.Favorites = []string{files[1]}
	prefs.Bind110[strings.Repeat("e", 64)] = like110
	s, err := collectMatch111()
	if err != nil || !s.build(context.Background()) {
		t.Fatal(err)
	}
	if len(s.groups[exact111]) != 1 || len(s.groups[missing111]) != 1 || len(s.groups[near111]) != 1 {
		t.Fatalf("groups %d/%d/%d", len(s.groups[0]), len(s.groups[1]), len(s.groups[2]))
	}
	e := s.groups[near111][0]
	if e.key != d || e.rating != 89 || e.near[0].Digest != r.Digest {
		t.Fatal(e)
	}
	if _, exists := personalRating(r.Digest); exists {
		t.Fatal("candidate auto-rated")
	}
	return s, e, r.Digest
}
func TestMatch111ExplicitAcceptance(t *testing.T) {
	s, e, d := matchFixture111(t)
	if err := s.confirm(e, d); err != nil {
		t.Fatal(err)
	}
	if r, ok := personalRating(d); !ok || r.Score != 89 || prefs.Links111[e.key] != d || pathIndex(prefs.Favorites, s.paths[d]) < 0 {
		t.Fatal("missing association", r)
	}
	if b, err := readStudies(); err != nil || b.Items[d].Path != s.paths[d] || b.Items[d].Text != "参考照" {
		t.Fatal("study", err)
	}
	after, err := collectMatch111()
	if err != nil || !after.build(context.Background()) || len(after.groups[near111]) != 0 || !after.groups[exact111][0].confirmed {
		t.Fatal(err)
	}
	exported, _, err := collectJourney110(shareAll110)
	if err != nil || !exported.Payload.Journey.Prints[d].valid() {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(exported)
	if bytes.Contains(raw, []byte(filepath.Base(s.paths[d]))) {
		t.Fatal("export leaked local name")
	}
	limited, err := chooseJourney110(exported, shareRules110, 0)
	if err != nil || len(limited.Payload.Journey.Prints) != 0 {
		t.Fatal("scope leak", err)
	}
	exported.Payload.Journey.Prints[d] = print111{}
	if validJourney110(exported.Payload) {
		t.Fatal("bad descriptor")
	}
}
func TestMatch111SkipAndProtectLocal(t *testing.T) {
	s, e, d := matchFixture111(t)
	if err := rejectMatch111(e, d); err != nil {
		t.Fatal(err)
	}
	result, err := collectMatch111()
	if err != nil || !result.build(context.Background()) || len(result.groups[near111]) != 0 || len(prefs.Excluded) != 0 {
		t.Fatal(err)
	}
	prefs.Rejected111 = nil
	r, ok := ratingSource(s.paths[d])
	if !ok {
		t.Fatal("local")
	}
	if err := savePhotoRating(s.paths[d], r, 54, false); err != nil {
		t.Fatal(err)
	}
	if err := s.confirm(e, d); err != nil {
		t.Fatal(err)
	}
	if r, ok := personalRating(d); !ok || r.Score != 54 {
		t.Fatal("local score overwritten")
	}
}
func TestMatch111ChangedFile(t *testing.T) {
	s, e, d := matchFixture111(t)
	if err := os.WriteFile(s.paths[d], []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.confirm(e, d); err == nil {
		t.Fatal("changed file accepted")
	}
	if _, ok := personalRating(d); ok || prefs.Links111[e.key] != "" {
		t.Fatal("stale binding")
	}
}
func TestMatch111Native(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	matchFixture111(t)
	initStyle()
	defer freeStyle()
	defer closeMatch111()
	if ok, err := navCommand(idMatch111); !ok || err != nil {
		t.Fatal(ok, err)
	}
	u := matchUI111
	waitPhotoLibrary(t, func() bool { u.poll(); u.tick(); return u.data != nil })
	if u.group != near111 {
		t.Fatal("wrong tab", u.group)
	}
	_, d, p := u.current()
	it, ok := (galleryRef95{p, d}).item()
	if !ok || it.Thumb == "" {
		t.Fatal("missing preview")
	}
	waitPhotoLibrary(t, func() bool { u.tick(); return u.thumbs.get(it.Thumb) != nil })
	if dest := os.Getenv("WF_MATCH_CAPTURE"); dest != "" {
		old := mainWindow
		mainWindow = u.h
		defer func() { mainWindow = old }()
		capturePlayer(t, dest, matchW111, matchH111)
	}
	for _, id := range []uintptr{20, 22, 21} {
		send(u.h, wmCommand, id, 0)
		if u.group != int(id)-20 {
			t.Fatal("group")
		}
	}
	prefs.Safety = true
	send(u.h, wmTimer, 2, 0)
	if matchUI111 != nil {
		t.Fatal("private panel still open")
	}
}
