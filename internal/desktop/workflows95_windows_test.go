package desktop

import (
	"image/color"
	"os"
	"path/filepath"
	"photo-rotator/internal/rotation"
	"slices"
	"testing"
	"time"
)

func rulesFixture95(t *testing.T) []string {
	paths, _ := wallpaperFixture(t)
	old, root, feeds, vis, k, revision := labConfig, labRoot, labFeeds, labTimeline, known, catalogVersion
	t.Cleanup(func() {
		labConfig, labRoot, labFeeds, labTimeline, known, catalogVersion = old, root, feeds, vis, k, revision
	})
	current.SharedDesktops = false
	loadWallLab()
	prefs.Rotation = rotation.Default()
	return paths
}
func TestDisplayRules95(t *testing.T) {
	paths := rulesFixture95(t)
	c := catalogLive.Load()
	c.rows[c.paths[2]].AI = nil
	now := time.Now().Unix()
	for i := 0; i < 2; i++ {
		c.rows[c.paths[i]].LastPlayed = now
	}
	prefs.ScoreGate = scoreGate{Basis: scoreQuality, Minimum: 50, HideUnknown: true}
	labConfig.Rules = map[string]displayRule95{"screenB": {Unseen: true, Rank: 4}}
	if rotationFeed(0) == rotationFeed(1) {
		t.Fatal("screen feeds shared")
	}
	p := wall.rotationDeck()
	a, b := p.decks[rotationFeed(0)], p.decks[rotationFeed(1)]
	if len(a.Items) != 2 || len(b.Items) != 1 || b.Items[0].Path != paths[2] || p.expires != now+month95 {
		t.Fatal(a.Items, b.Items, p.expires)
	}
	got, e := wall.chooseRotation(make(photoSet, 2), nil)
	if e != nil || got[1] != paths[2] || got[0] == got[1] {
		t.Fatal(got, e)
	}
	wall.pending = photoSet{paths[0], paths[1]}
	wall.scoreReservations()
	if len(wall.pending) > 0 {
		t.Fatal("stale reservation")
	}
	c.rows[c.paths[2]].LastPlayed = now
	c.revision.Add(1)
	if _, e = wall.chooseRotation(make(photoSet, 2), nil); e == nil {
		t.Fatal("empty feed fell back")
	}
	got, e = wall.chooseRotation(photoSet{"", paths[1]}, nil)
	if e != nil || got[1] != paths[1] {
		t.Fatal("lock lost", e)
	}
}
func TestDesktopInheritance95(t *testing.T) {
	paths := rulesFixture95(t)
	r := displayRule95{Gate: scoreGate{Minimum: 67}, Rank: 4}
	if e := saveProfile95("screenA", "", r, false); e != nil {
		t.Fatal(e)
	}
	k := desktopKey95("screenA")
	if e := saveProfile95(k, "", displayRule95{Unseen: true}, false); e != nil {
		t.Fatal(e)
	}
	loadWallLab()
	if a, ok := rule95(0); !ok || !a.Unseen {
		t.Fatal(a)
	}
	labConfig.Bindings = map[string]string{"screenA": "parent", k: "local"}
	if screenAlbum(0) != "local" {
		t.Fatal("desktop album")
	}
	displays.desktop.id = "deskB"
	if a, ok := rule95(0); !ok || a != r || screenAlbum(0) != "parent" {
		t.Fatal(a)
	}
	displays.desktop.id = "deskA"
	if e := saveProfile95(k, "", r, true); e != nil {
		t.Fatal(e)
	}
	if a, ok := rule95(0); !ok || a != r || screenAlbum(0) != "parent" {
		t.Fatal(a)
	}
	if e := saveProfile95(k, "", displayRule95{Rank: 5}, false); e == nil {
		t.Fatal("bad rank")
	}
	if e := saveProfile95(k, "missing", r, false); e == nil {
		t.Fatal("invalid album")
	}
	c := catalogLive.Load()
	c.rows[c.paths[1]].Height = 9000
	c.rows[c.paths[0]].Height = 1
	want := paths[1]
	r.order95(paths)
	if paths[0] != want {
		t.Fatal("portrait preference")
	}
}
func TestInbox95WatchRestart(t *testing.T) {
	deskSession(t)
	base, dir := t.TempDir(), t.TempDir()
	current.Directories = []string{dir}
	p := filepath.Join(dir, "café.png")
	if e := os.WriteFile(p, []byte("partial"), 0600); e != nil {
		t.Fatal(e)
	}
	start := func() {
		if e := catalogStart(base, []string{dir}); e != nil {
			t.Fatal(e)
		}
	}
	start()
	defer catalogStop()
	catTestWait(t, 10, func(v []CatalogItem) bool { return len(v) == 1 && v[0].Broken })
	catTestPNG(t, dir, "café.png", 110, 80, color.RGBA{R: 90, A: 255})
	catTestWait(t, 10, func(v []CatalogItem) bool { return len(v) == 1 && v[0].Width == 110 })
	first := collectInbox95(time.Now(), 0, 0, dir, 0)
	if !slices.Equal(first.paths[0], []string{p}) || len(first.paths[1]) != 1 {
		t.Fatal(first)
	}
	if e := atomicJSON(dataPath(inboxFile95), first.until); e != nil {
		t.Fatal(e)
	}
	catalogStop()
	start()
	catTestWait(t, 10, func(v []CatalogItem) bool { return len(v) == 1 && v[0].Width == 110 })
	var after int64
	if e := readJSON(inboxFile95, &after); e != nil || after != first.until {
		t.Fatal(e)
	}
	if got := collectInbox95(time.Now(), after, 0, "", 0); len(got.paths[0]) != 0 {
		t.Fatal("repeated", got)
	}
	catTestPNG(t, dir, "café.png", 150, 80, color.RGBA{B: 90, A: 255})
	catTestPNG(t, dir, "copy.png", 150, 80, color.RGBA{B: 90, A: 255})
	catTestWait(t, 10, func(v []CatalogItem) bool {
		return len(v) == 2 && v[0].Width == 150 && v[1].Width == 150 && (v[0].DuplicateOf != "" || v[1].DuplicateOf != "")
	})
	got := collectInbox95(time.Now(), after, 0, "", 0)
	if len(got.paths[0]) != 2 || len(got.paths[3]) != 1 {
		t.Fatal("replaced or duplicate", got)
	}
	// Exercise the complete index -> inbox -> album -> per-screen deck flow.
	priorLab, priorRoot, priorFeed, priorAlbum, priorKnown, priorVersion := labConfig, labRoot, labFeeds, playbackAlbum, known, catalogVersion
	defer func() {
		labConfig, labRoot, labFeeds, playbackAlbum, known, catalogVersion = priorLab, priorRoot, priorFeed, priorAlbum, priorKnown, priorVersion
	}()
	prefs.Rotation = rotation.Default()
	if e := aiSaveAlbum("incoming", got.paths[0], false); e != nil {
		t.Fatal(e)
	}
	if e := saveProfile95("screenA", "incoming", displayRule95{}, false); e != nil {
		t.Fatal(e)
	}
	probe := &playlist{dirs: []string{dir}, queue: slices.Clone(got.paths[0])}
	deck := probe.rotationDeck().decks[rotationFeed(0)]
	if screenAlbum(0) != "incoming" || screenAlbum(1) != "" || len(deck.Items) != 1 {
		t.Fatal("album binding or deduplication", screenAlbum(0), len(deck.Items))
	}
	prefs.Safety = true
	if v := collectInbox95(time.Now(), 0, 0, "", 0); len(v.paths[0]) != 0 {
		t.Fatal("private")
	}
}
func TestWorkflow95Native(t *testing.T) {
	rulesFixture95(t)
	initStyle()
	defer freeStyle()
	for _, id := range []uintptr{idProfiles95, idInbox95} {
		if ok, e := navCommand(id); !ok || e != nil {
			t.Fatal(id, e)
		}
	}
	defer profilesAction95(2)
	defer inbox95.action(2)
	if profile95.h == 0 || inbox95.h == 0 {
		t.Fatal("missing windows")
	}
	setSelection(profile95.screen, 0)
	setText(profile95.floor, "72")
	if e := profilesAction95(1); e != nil {
		t.Fatal(e)
	}
	if g, ok := rule95(0); !ok || g.Gate.Minimum != 72 {
		t.Fatal(g)
	}
	setSelection(inbox95.period, 0)
	inbox95.refresh()
	if e := inbox95.action(39); e != nil {
		t.Fatal(e)
	}
	displays.desktop.id = "other"
	if e := profilesAction95(1); e == nil {
		t.Fatal("stale scope accepted")
	}
}
