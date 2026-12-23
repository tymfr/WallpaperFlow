package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func remapImage111(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	d, e := albumFileHash(path)
	if e != nil {
		t.Fatal(e)
	}
	return d
}

func TestRemap111Offline(t *testing.T) {
	privateTest(t)
	ctx := context.Background()
	old, newRoot := filepath.Join(t.TempDir(), "失效目录"), t.TempDir()
	other := current.Directories[0]
	current.Directories = []string{old, other}
	if err := current.save(); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(old, "旧名.png"), filepath.Join(old, "同名.png")
	moved := filepath.Join(newRoot, "新名.png")
	d := remapImage111(t, moved, "image A")
	remapImage111(t, filepath.Join(newRoot, "同名.png"), "image B")
	prefs.Favorites = []string{a}
	prefs.Excluded = []string{b}
	prefs.FavoriteTimes = map[string]int64{rotationPathID(catKey(a)): 211}
	prefs.Opacity = 86
	if e := prefs.save(); e != nil {
		t.Fatal(e)
	}
	alb := albumBook{Albums: []album{{Name: "样片", Paths: []string{a, b}}, {Name: "风景", Query: "风景"}}, Playing: "样片"}
	if e := atomicJSON(dataPath("albums.json"), alb); e != nil {
		t.Fatal(e)
	}
	book := studyBook{Items: map[string]studyEntry{d: {Path: a, Text: "焦距"}, remapImage111(t, filepath.Join(t.TempDir(), "原来的照片.png"), "image C"): {Path: b}}, Projects: []inspirationProject{{Shots: []inspirationShot{{Path: a, Digest: d}}}}}
	if e := book.save(); e != nil {
		t.Fatal(e)
	}
	local, e := remapLocalRead111()
	if e != nil {
		t.Fatal(e)
	}
	req, e := local.request(old, newRoot)
	if e != nil {
		t.Fatal(e)
	}
	p, e := buildRemap111(ctx, req)
	if e != nil || p.path(a) != moved || p.path(b) != b || p.conflicts != 1 || p.count != 2 {
		t.Fatal(e, p)
	}
	if !slices.Equal(prefs.Favorites, []string{a}) {
		t.Fatal("preview changed data")
	}
	remapImage111(t, moved, "image X")
	if p.validate(ctx) == nil {
		t.Fatal("replaced after preview")
	}
	remapImage111(t, moved, "image A")
	if e = p.validate(ctx); e != nil {
		t.Fatal(e)
	}
	if e = applyRemap111(p); e != nil {
		t.Fatal(e)
	}
	actual, e := readSettings()
	if e != nil || !slices.Equal(actual.Directories, []string{newRoot, other}) {
		t.Fatal(actual, e)
	}
	if len(archiveList(appBase)) != 1 {
		t.Fatal("missing backup")
	}
	var saved preferences
	if e = readJSON("preferences.json", &saved); e != nil || !slices.Equal(saved.Favorites, []string{moved}) || !slices.Equal(saved.Excluded, []string{b}) || saved.Opacity != 86 || saved.FavoriteTimes[rotationPathID(catKey(moved))] != 211 {
		t.Fatal(saved, e)
	}
	albums, e := loadAlbums()
	if e != nil || albums.Playing != "样片" || !slices.Equal(albums.Albums[0].Paths, []string{moved, b}) || albums.Albums[1].Query != "风景" {
		t.Fatal(e, albums)
	}
	notes, e := readStudies()
	if e != nil || notes.Items[d].Path != moved || notes.Items[d].Text != "焦距" || notes.Projects[0].Shots[0].Path != moved {
		t.Fatal(e, notes)
	}
	again, e := remapLocalRead111()
	if e != nil || pathIndex(again.roots(), old) < 0 {
		t.Fatal(e, "missing historical folder")
	}
}
func TestRemap111Ambiguous(t *testing.T) {
	privateTest(t)
	ctx := context.Background()
	a, b := t.TempDir(), t.TempDir()
	source := filepath.Join(a, "ref.jpg")
	remapImage111(t, source, "photo")
	photos := []string{filepath.Join(b, "x.jpg"), filepath.Join(b, "y.jpg")}
	for _, x := range photos {
		remapImage111(t, x, "photo")
	}
	s := remapLocal111{cfg: settings{Directories: []string{a}}, pref: preferences{Favorites: []string{source}}}
	if _, e := s.request(a, a); e == nil {
		t.Fatal("same root")
	}
	r, e := s.request(a, b)
	if e != nil {
		t.Fatal(e)
	}
	p, e := buildRemap111(ctx, r)
	if e != nil || p.conflicts != 1 || len(p.paths) != 0 {
		t.Fatal(e, p)
	}
	exact := filepath.Join(b, "ref.jpg")
	remapImage111(t, exact, "photo")
	p, e = buildRemap111(ctx, r)
	if e != nil || p.path(source) != exact {
		t.Fatal(e, p)
	}
	s.pref.Excluded = []string{exact}
	s.filter(&p)
	if p.path(source) != source || len(p.paths) != 0 || p.conflicts != 1 {
		t.Fatal("overwrote destination exclusion")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e = buildRemap111(cancelled, r); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestRemap111Rollback(t *testing.T) {
	privateTest(t)
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	prefs.Opacity = 77
	if e := prefs.save(); e != nil {
		t.Fatal(e)
	}
	backup, e := archiveCollect(appBase, nil)
	if e != nil {
		t.Fatal(e)
	}
	changes := map[string]any{"albums.json": albumBook{}, "preferences.json": preferences{Opacity: 91}, "settings.json": current}
	write := func(name string, b any) error {
		if filepath.Base(name) == "settings.json" {
			return errors.New("injected error")
		}
		return atomicJSON(name, b)
	}
	if remapWrite111(changes, backup, write) == nil {
		t.Fatal("ignored error")
	}
	var got preferences
	if e = readJSON("preferences.json", &got); e != nil || got.Opacity != 77 {
		t.Fatal(e, got)
	}
	if _, e = os.Stat(dataPath("albums.json")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
func TestRemap111Native(t *testing.T) {
	prepJourney110(t)
	initStyle()
	defer freeStyle()
	defer closeRemap111()
	if e := openRemap111(); e != nil {
		t.Fatal(e)
	}
	u := remapUI111
	if u == nil || len(u.roots) == 0 || u.ready != nil {
		t.Fatal("unexpected initial state")
	}
	if dest := os.Getenv("WF_REMAP_CAPTURE"); dest != "" {
		old := mainWindow
		mainWindow = u.h
		defer func() { mainWindow = old }()
		capturePlayer(t, dest, 770, 555)
	}
	prefs.Safety = true
	send(u.h, wmTimer, 1, 0)
	if remapUI111 != nil {
		t.Fatal("privacy did not close remap")
	}
}
