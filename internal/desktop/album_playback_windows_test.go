package desktop

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func albumSession(t *testing.T) (string, string, string) {
	t.Helper()
	isolatedSession(t)
	oldPolicy, was, warning := displayPolicy, playbackAlbum, loadWarning
	t.Cleanup(func() { displayPolicy, playbackAlbum, loadWarning = oldPolicy, was, warning })
	albumPlaybackStop()
	displayPolicy = displayBook{}
	dir := t.TempDir()
	current.Directories = []string{dir}
	os2 := filepath.Join(dir, "专属")
	if err := os.Mkdir(os2, 0700); err != nil {
		t.Fatal(err)
	}
	a := catTestPNG(t, dir, "share.png", 60, 40, color.RGBA{250, 190, 91, 255})
	b := catTestPNG(t, os2, "second.png", 40, 60, color.RGBA{5, 42, 9, 255})
	return dir, a, b
}

func TestAlbumPlaybackPersistentManual(t *testing.T) {
	dir, a, b := albumSession(t)
	book := albumBook{Albums: []album{{Name: "固定", Paths: []string{a}}, {Name: "空相册"}}}
	wall = &playlist{dirs: []string{dir}, shown: photoSet{b}, queue: []string{b, a}, history: []photoSet{{a}}, pending: photoSet{b}, forward: []photoSet{{b}}}
	if err := book.play(0); err != nil {
		t.Fatal(err)
	}
	if albumPlayingName() != "固定" || len(wall.queue) != 0 || len(wall.forward) != 0 || wall.pending != nil || wall.shown[0] != b || len(wall.history) != 1 {
		t.Fatal("incorrect activation", wall)
	}
	if err := book.play(1); err == nil || albumPlayingName() != "固定" {
		t.Fatal("empty album displaced active source")
	}
	p, err := newPlaylist(current)
	if err != nil || !slices.Equal(p.queue, []string{a}) {
		t.Fatal(p, err)
	}
	if err = book.save(0, album{Name: "改名", Paths: []string{a}}); err != nil {
		t.Fatal(err)
	}
	albumPlaybackStop()
	wall.queue = []string{a, b}
	wall.pending = photoSet{b}
	wall.forward = []photoSet{{b}}
	albumPlaybackStart()
	albumReconcile()
	if albumPlayingName() != "改名" || !slices.Equal(wall.queue, []string{a}) || wall.pending != nil || len(wall.forward) != 0 {
		t.Fatal("stale queue restored", wall)
	}
	if err = book.remove(0); err != nil {
		t.Fatal(err)
	}
	albumPlaybackStart()
	if albumPlayingName() != "" || len(albumQueue([]string{a, b})) != 2 {
		t.Fatal("removed album still active")
	}
}

func TestAlbumPlaybackOverrides(t *testing.T) {
	dir, a, b := albumSession(t)
	book := albumBook{Albums: []album{{Name: "A", Paths: []string{a}}}}
	if err := book.play(0); err != nil {
		t.Fatal(err)
	}
	prefs.Safety = true
	if albumPlayingName() != "" || book.play(-1) == nil {
		t.Fatal("private mode leaked selection")
	}
	prefs.Safety = false
	plan.Dirs = []string{filepath.Dir(b)}
	if len(albumQueue([]string{b})) != 1 || !albumSlotAllows(0, b) || albumPlayingName() != "" {
		t.Fatal("scene not overriding")
	}
	plan = AutomationPlan{}
	displayPolicy.Devices = map[string]displayRule{"screenB": {Directory: filepath.Dir(b)}}
	if len(albumQueue([]string{a, b})) != 2 || albumSlotAllows(0, b) || !albumSlotAllows(1, b) {
		t.Fatal("dedicated feed leaked into shared feed")
	}
	p := &playlist{dirs: []string{dir}, queue: []string{b, a}}
	paths, err := p.selectSet(2, nil)
	if err != nil || !slices.Equal(paths, photoSet{a, b}) {
		t.Fatal(paths, err)
	}
	displayPolicy = displayBook{}
	if err = book.play(-1); err != nil {
		t.Fatal(err)
	}
	albumPlaybackStart()
	if albumPlayingName() != "" || len(albumQueue([]string{a, b})) != 2 {
		t.Fatal("use all lost after restart")
	}
}

func TestAlbumPlaybackSmartSync(t *testing.T) {
	dir, a, b := albumSession(t)
	if err := catalogStart(appBase, current.Directories); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catalogReady = true
	catTestWait(t, 8, func(items []CatalogItem) bool { return len(items) == 2 && items[0].Thumb != "" && items[1].Thumb != "" })
	book := albumBook{Albums: []album{{Name: "横屏", Query: "width>=60"}}}
	wall = &playlist{dirs: []string{dir}}
	if err := book.play(0); err != nil {
		t.Fatal(err)
	}
	syncCatalog()
	if !slices.Equal(wall.queue, []string{a}) {
		t.Fatal(wall.queue)
	}
	c := catTestPNG(t, dir, "new.png", 120, 65, color.RGBA{126, 134, 9, 255})
	catalogScan(activeDirs())
	catTestWait(t, 8, func(items []CatalogItem) bool { it, ok := catalogLookup(c); return ok && it.Thumb != "" })
	syncCatalog()
	if len(wall.queue) != 2 || !slices.Contains(wall.queue, c) || slices.Contains(wall.queue, b) {
		t.Fatal("incremental update", wall.queue)
	}
	albumPlaybackStop()
	albumPlaybackStart()
	queue, err := queueFor(activeDirs(), "")
	if err != nil || len(queue) != 2 || slices.Contains(queue, b) {
		t.Fatal("smart album not restored", queue, err)
	}
	prefs.Excluded = []string{a, c}
	queue, err = queueFor(activeDirs(), "")
	if err != nil || !slices.Equal(queue, []string{b}) || !playbackAlbum.fallback {
		t.Fatal("empty album fallback failed", queue, err)
	}
	prefs.Excluded = nil
	if err = catalogTags(b, []string{"测试标签"}); err != nil {
		t.Fatal(err)
	}
	book.Albums[0].Query = "测试标签"
	if err = book.play(0); err != nil {
		t.Fatal(err)
	}
	syncCatalog()
	if !slices.Equal(wall.queue, []string{b}) {
		t.Fatal("tag filter", wall.queue)
	}
	if err = catalogTags(a, []string{"测试标签"}); err != nil {
		t.Fatal(err)
	}
	syncCatalog()
	if !slices.Contains(wall.queue, a) {
		t.Fatal("retagged item wasn't enqueued")
	}
}
