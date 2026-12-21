package desktop

import (
	"os"
	"slices"
	"testing"
	"time"

	"photo-rotator/internal/assets"
)

func TestGalleryBasketBatchExclusion(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	var records []recycleRecord
	for _, i := range []int{2, 0} {
		rec, e := recycleCandidate(viewerItem(paths[i]))
		if e != nil {
			t.Fatal(e)
		}
		records = append(records, rec)
	}
	if err := excludeBasket(records); err == nil || pathIndex(prefs.Excluded, paths[2]) >= 0 {
		t.Fatal("active wallpaper should cancel batch")
	}
	if err := excludeBasket(records[:1]); err != nil || pathIndex(prefs.Excluded, paths[2]) < 0 || missingPick(paths[2]) {
		t.Fatal("safe exclusion failed", err)
	}
}

func TestGalleryWorkbench100K(t *testing.T) {
	// Keep paths relative and synthetic. Layout does not read the filesystem.
	items := make([]tile, 100000)
	for i := range items {
		items[i].item.Width = 800 + i%300
		items[i].item.Height = 500 + i%420
	}
	for _, wf := range []bool{false, true} {
		g := galleryGrid{waterfall: wf}
		g.layout(items, 1260, 790, 0, 0)
		for _, i := range []int{0, 50000, 99999} {
			g.reveal(i)
			a, b := g.visible()
			if a > i || b <= i || b-a > 100 {
				t.Fatal("virtualization", i, wf, a, b)
			}
			r := g.boxes[i]
			if hit := g.hit(point{r.Left + 1, r.Top + 1 - g.offset}); hit != i {
				t.Fatal("hit", i, hit)
			}
		}
	}
}

func TestGalleryWorkbenchSourcesAndCapture(t *testing.T) {
	root := "C:\\Fixture"
	date := time.Date(2025, 4, 2, 10, 0, 0, 0, time.Local)
	a := CatalogItem{Path: root + "\\A\\1.jpg", Captured: "2024:02:29 11:23:00", Added: date.Unix()}
	b := CatalogItem{Path: root + "\\A\\B\\2.jpg", Captured: "2024-02-07", SimilarTo: a.Path}
	c := CatalogItem{Path: root + "\\AB\\3.jpg", Captured: "2024:02:31", Broken: true, DuplicateOf: a.Path}
	data := summarizeLibrary([]CatalogItem{a, b, c}, date)
	if data.today != 1 || data.broken != 1 || data.similar != 1 || data.duplicates != 1 || data.months[202402] != 2 || data.months[-1] != 1 {
		t.Fatalf("%+v", data)
	}
	names, _ := childFolders(data.dirs, root)
	if !slices.Equal(names, []string{"A", "AB"}) {
		t.Fatal(names)
	}
	scope := galleryScope{folder: root + "\\a", month: 202402}
	tiles := scope.apply([]tile{{item: a}, {item: b}, {item: c}})
	if len(tiles) != 2 || tiles[1].item.Path != b.Path {
		t.Fatal("folder or EXIF date leaked")
	}
}
func TestViewerQuickStarsBasketUndo(t *testing.T) {
	paths, area := viewerFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	oldBasket := pickBasket
	clearPickBasket()
	defer func() { pickBasket = oldBasket }()
	if e := photoSequence(paths, 0).prepare(area, nil); e != nil {
		t.Fatal(e)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	key := func(k uintptr) { send(h, 0x100, k, 0) }
	key('K')
	if !catViewer.sequence.quick {
		t.Fatal("failed to enable picks")
	}
	digest := catViewer.rating.source.Digest
	initial := assets.Mark{Stars: 2, Color: 3}
	if err := commitStars(map[string]assets.Mark{digest: initial}); err != nil {
		t.Fatal(err)
	}
	key('5')
	waitViewerDecoded(t, h)
	marks, err := starRatings()
	if err != nil || marks[digest].Stars != 5 || marks[digest].Color != 3 || catViewer.rating.path != paths[1] {
		t.Fatal("stars", err, catViewer.rating.notice)
	}
	if err := undoPick(h); err != nil {
		t.Fatal(err)
	}
	if marks, err = starRatings(); err != nil || marks[digest] != initial {
		t.Fatal("undo", err)
	}
	key('B')
	waitViewerDecoded(t, h)
	if catViewer.rating.path != paths[2] || len(pickBasket) != 1 || len(basketItems(pickBasket)) != 1 {
		t.Fatal("basket", catViewer.rating.notice)
	}
	if err := undoPick(h); err != nil || len(pickBasket) != 0 {
		t.Fatal("undo basket", err)
	}
	key('K')
	if catViewer.sequence.quick {
		t.Fatal("picks still enabled")
	}
	key('5')
	if catViewer.rating.value != 5 || !catViewer.rating.changed() {
		t.Fatal("normal rating intercepted")
	}
}
func TestViewerQuickRecycleRestore(t *testing.T) {
	paths, area := wallpaperFixture(t)
	seq := photoSequence(paths, 0)
	seq.quick = true
	if err := seq.prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	if err := quickPick(h, viewRecycle, func(uintptr, string) bool { return false }); err != nil || catViewer.rating.path != paths[0] || missingPick(paths[0]) {
		t.Fatal("cancel", err)
	}
	if err := quickPick(h, viewRecycle, func(uintptr, string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	waitViewerDecoded(t, h)
	if catViewer.rating.path != paths[1] || !missingPick(paths[0]) || !slices.Equal(catViewer.sequence.paths, paths[1:]) {
		t.Fatal("did not advance after recycle")
	}
	if e := undoPick(h); e != nil || missingPick(paths[0]) {
		t.Fatal("restore", e)
	}
	send(h, 0x100, 'X', 0)
	waitViewerDecoded(t, h)
	if pathIndex(prefs.Excluded, paths[1]) < 0 || catViewer.rating.path != paths[2] {
		t.Fatal("exclude failed", catViewer.rating.notice)
	}
	if e := undoPick(h); e != nil || pathIndex(prefs.Excluded, paths[1]) >= 0 {
		t.Fatal("restore exclusion", e)
	}
}
func TestGalleryBasketStaleBatchAndAlbum(t *testing.T) {
	paths, _ := viewerFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	var records []recycleRecord
	for _, p := range paths {
		r, e := recycleCandidate(viewerItem(p))
		if e != nil {
			t.Fatal(e)
		}
		records = mergeBasket(records, []recycleRecord{r, r})
	}
	if len(records) != len(paths) {
		t.Fatal("duplicate")
	}
	if e := aiSaveAlbum("Example", paths[:1], false); e != nil {
		t.Fatal(e)
	}
	if e := appendBasketAlbum("Example", paths); e != nil {
		t.Fatal(e)
	}
	book, e := loadAlbums()
	if e != nil || !slices.Equal(book.Albums[len(book.Albums)-1].Paths, paths) || book.Playing != "" {
		t.Fatal("album", e)
	}
	if err := os.WriteFile(paths[2], []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ratePicks(records, 5); err == nil {
		t.Fatal("accepted stale")
	}
	if marks, err := starRatings(); err != nil || len(marks) != 0 {
		t.Fatal("partial write", err)
	}
}
