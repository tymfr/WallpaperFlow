package desktop

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func catTestPNG(t *testing.T, dir, name string, w, h int, c color.RGBA) string {
	t.Helper()
	pic := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			pic.SetRGBA(x, y, c)
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, pic); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, name)
	if err := os.WriteFile(file, data.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return file
}
func catTestWait(t *testing.T, seconds int, ok func([]CatalogItem) bool) {
	t.Helper()
	stop := time.Now().Add(time.Duration(seconds) * time.Second)
	for time.Now().Before(stop) {
		if ok(catalogItems()) {
			return
		}
		time.Sleep(40 * time.Millisecond)
	}
	t.Fatalf("catalog timeout: %s (%d records)", catalogProgress(), len(catalogItems()))
}

func TestCatalogLocalPhotos(t *testing.T) {
	if os.Getenv("PHOTO_ROTATOR_CATALOG_FULL") != "1" {
		t.Skip("opt-in read-only full source check")
	}
	items, err := scanPhotos(defaultDir)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	base := t.TempDir()
	if err = catalogStart(base, []string{defaultDir}); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	// A download can add pictures while indexing. Verify the identities of
	// all original files, not just a total that can change during this test.
	expected := make(map[string]bool, len(items))
	for _, path := range items {
		expected[catKey(path)] = true
	}
	var snapshot []CatalogItem
	wait := func(rows []CatalogItem) bool {
		snapshot = snapshot[:0]
		seen := map[string]bool{}
		for _, r := range rows {
			key := catKey(r.Path)
			if !expected[key] || seen[key] {
				continue
			}
			if r.Thumb == "" && !r.Broken {
				return false
			}
			seen[key] = true
			snapshot = append(snapshot, r)
		}
		return len(seen) == len(expected)
	}
	// Wait on cheap counters first. Copying and ranking every catalog row
	// every 40 ms would compete with the actual decoder on a large library.
	awaitIndex := func(timeout time.Duration) {
		t.Helper()
		deadline, last := time.Now().Add(timeout), time.Now()
		for time.Now().Before(deadline) {
			indexed, total, _ := catalogTaskStatus()
			if indexed >= len(expected) && wait(catalogItems()) {
				return
			}
			if time.Since(last) > time.Minute {
				t.Logf("Indexed %d / %d paths", indexed, total)
				last = time.Now()
			}
			time.Sleep(150 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for the initial %d files", len(expected))
	}
	awaitIndex(time.Duration(max(210, len(items)/5)) * time.Second)
	broken, exact, near := 0, 0, 0
	for _, r := range snapshot {
		if r.Broken {
			broken++
			continue
		}
		if r.Width < 1 || r.Height < 1 || r.Brightness < 0 || r.Brightness > 1 || !strings.HasPrefix(r.Thumb, base) {
			t.Fatal("invalid metadata")
		}
		if r.DuplicateOf != "" {
			exact++
		}
		if r.SimilarTo != "" {
			near++
		}
	}
	t.Logf("Full index %d images %d invalid %d exact %d similar in %s", len(items), broken, exact, near, time.Since(start))
	catalogStop()
	start = time.Now()
	if err = catalogStart(base, []string{defaultDir}); err != nil {
		t.Fatal(err)
	}
	awaitIndex(30 * time.Second)
	t.Log("Warm index", time.Since(start))
}

func TestCatalogRanking(t *testing.T) {
	now := int64(1_000_000)
	rows := make(map[string]*catalogRow)
	for i, key := range []string{"old", "recent", "similar", "unknown", "best", "dupe", "bad"} {
		rows[key] = &catalogRow{CatalogItem: CatalogItem{Path: key}, Digest: fmt.Sprint(i)}
	}
	rows["old"].LastPlayed = now - 86401
	rows["recent"].LastPlayed = now - 40
	rows["similar"].SimilarTo = "old"
	rows["best"].Score = 1
	rows["dupe"].Digest = rows["best"].Digest
	rows["bad"].Broken = true
	order := catRank([]string{"old", "recent", "similar", "unknown", "best", "dupe", "bad"}, rows, true, now)
	want := []string{"best", "old", "unknown", "similar", "recent"}
	if !slices.Equal(order, want) {
		t.Fatal(order)
	}
	if got := catRank([]string{"dupe"}, rows, false, now); len(got) != 1 {
		t.Fatal("subset must retain a representative")
	}
}

func TestCatalogIntegration(t *testing.T) {
	base := filepath.Join(t.TempDir(), "索引 数据")
	dir := filepath.Join(t.TempDir(), "照片")
	if err := os.Mkdir(dir, 0755); err != nil {
		t.Fatal(err)
	}
	red := catTestPNG(t, dir, "1'红.PNG", 480, 240, color.RGBA{220, 32, 33, 255})
	scarlet := catTestPNG(t, dir, "2红.png", 480, 240, color.RGBA{221, 32, 33, 255})
	blue := catTestPNG(t, dir, "3蓝.png", 80, 200, color.RGBA{0, 24, 240, 255})
	duplicate := catTestPNG(t, dir, "4红.png", 480, 240, color.RGBA{220, 32, 33, 255})
	invalid := filepath.Join(dir, "5损坏.jpg")
	if err := os.WriteFile(invalid, []byte("not an image"), 0644); err != nil {
		t.Fatal(err)
	}
	original, _ := os.ReadFile(red)
	start := func() {
		t.Helper()
		if err := catalogStart(base, []string{dir, dir}); err != nil {
			t.Fatal(err)
		}
		catTestWait(t, 10, func(rows []CatalogItem) bool {
			return len(rows) == 5 && rows[3].DuplicateOf != "" && rows[1].SimilarTo != "" && rows[4].Broken
		})
	}
	start()
	defer catalogStop()
	if err := catalogStart(base, nil); err == nil {
		t.Fatal("already started")
	}
	first, ok := catalogLookup(red)
	if first.Added <= 0 || first.Added > time.Now().Unix()+1 {
		t.Fatal("missing creation time", first.Added)
	}
	if !ok || first.Width != 480 || first.Height != 240 || first.Size != int64(len(original)) || first.Dominant != "#DC2021" {
		t.Fatalf("red metadata: %+v", first)
	}
	thumb, err := os.ReadFile(first.Thumb)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(thumb))
	if err != nil || cfg.Width != 352 || cfg.Height != 176 {
		t.Fatal(cfg, err)
	}
	stamp, _ := os.Stat(first.Thumb)
	if got := catalogOrder([]string{red, scarlet, blue, duplicate, invalid}, false); !slices.Equal(got, []string{red, blue, scarlet}) {
		t.Fatal(got)
	}
	if err := catalogTags(red, []string{"  暖阳'S ", "暖阳's", "", "旅途"}); err != nil {
		t.Fatal(err)
	}
	catalogFavorites([]string{red})
	near, _ := catalogLookup(scarlet)
	far, _ := catalogLookup(blue)
	if near.Predicted != "暖阳'S" || far.Predicted != "" || near.Score <= far.Score {
		t.Fatal(near, far)
	}
	if got := catalogOrder([]string{blue, scarlet}, true); got[0] != scarlet {
		t.Fatal(got)
	}
	catalogPlayed([]string{red, red})
	if got := catalogOrder([]string{duplicate, blue}, false); got[0] != blue {
		t.Fatal("duplicate playback event ignored", got)
	}
	snapshot := catalogItems()
	snapshot[0].Tags[0] = "modified"
	catalogStop()
	db, err := os.ReadFile(filepath.Join(base, "catalog.sqlite3"))
	if err != nil || !bytes.HasPrefix(db, []byte("SQLite format 3")) {
		t.Fatal("missing or invalid SQLite file", err)
	}
	start()
	updated, _ := catalogLookup(red)
	if !slices.Equal(updated.Tags, []string{"暖阳'S", "旅途"}) || updated.Plays != 1 || updated.LastPlayed == 0 {
		t.Fatal(updated)
	}
	persisted, _ := os.Stat(updated.Thumb)
	if !stamp.ModTime().Equal(persisted.ModTime()) {
		t.Fatal("cache regenerated unexpectedly")
	}
	data, _ := os.ReadFile(red)
	if sha256.Sum256(data) != sha256.Sum256(original) {
		t.Fatal("source was modified")
	}
	if err := os.Remove(duplicate); err != nil {
		t.Fatal(err)
	}
	inserted := catTestPNG(t, dir, "新增.png", 15, 20, color.RGBA{170, 10, 174, 255})
	catTestWait(t, 8, func(items []CatalogItem) bool {
		return len(items) == 5 && items[4].Path == inserted && items[4].Width == 15
	})
	catTestPNG(t, dir, "新增.png", 36, 48, color.RGBA{255, 255, 255, 255})
	catTestWait(t, 8, func(items []CatalogItem) bool {
		item, ok := catalogLookup(inserted)
		return ok && item.Width == 36 && item.Brightness > .98
	})
	if err := catalogTags(red, nil); err != nil {
		t.Fatal(err)
	}
	if again, _ := catalogLookup(scarlet); again.Predicted != "" {
		t.Fatal("label removal not applied")
	}
}

func TestCatalogConcurrentStop(t *testing.T) {
	dir := t.TempDir()
	file := catTestPNG(t, dir, "图.png", 60, 55, color.RGBA{1, 2, 3, 255})
	if err := catalogStart(t.TempDir(), []string{dir}); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	var wg sync.WaitGroup
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 20 {
				catalogOrder([]string{file}, true)
				catalogProgress()
				catalogItems()
				catalogFavorites([]string{file})
				catalogTags(file, []string{"图"})
				catalogPlayed([]string{file})
				catalogScan([]string{dir})
				if i == 8 {
					catalogScan(nil)
				}
			}
		}()
	}
	time.Sleep(8 * time.Millisecond)
	catalogStop()
	wg.Wait()
	catalogStop()
	if len(catalogItems()) != 0 {
		t.Fatal("retained catalog")
	}
}
