package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestScoreInspectionFacetsAndAlbum(t *testing.T) {
	paths, _ := viewerFixture(t)
	c := catalogLive.Load()
	target := c.rows[catKey(paths[1])]
	target.Width, target.Height = 3840, 2160
	target.Added = time.Now().Unix()
	target.Tags = []string{"人像"}
	prefs.Favorites = []string{target.Path}
	filter := scoreFilter{mode: byAI, max: 100}
	facets := scoreFavorite | scoreWide | score4K | scoreMonth | scoreUnseen | scorePortrait | scoreFit | scoreUnrated
	var d [7]int
	got := scoreScan(filter, facets, cleanOff, &d)
	if len(got) != 1 || got[0].item.Path != target.Path {
		t.Fatal("combination", len(got))
	}
	total := 0
	for _, n := range d {
		total += n
	}
	if total != 7 {
		t.Fatal("distribution must be independent from filters", d)
	}
	b, e := loadAlbums()
	if e != nil {
		t.Fatal(e)
	}
	if e = b.save(-1, album{Name: "Test", Query: scoreAlbumRule(filter, facets)}); e != nil {
		t.Fatal(e)
	}
	b, e = loadAlbums()
	if e != nil {
		t.Fatal(e)
	}
	a := b.Albums[len(b.Albums)-1]
	items := catalogItems()
	if len(a.filter(items)) != 1 {
		t.Fatal("saved rule", a)
	}
	if e = rateScoreEntries(got, 12, false); e != nil {
		t.Fatal(e)
	}
	if len(a.filter(items)) != 0 {
		t.Fatal("stale dynamic rule")
	}
	for _, mode := range []int{byAI, byEffective, byManual85} {
		f := scoreFilter{mode: mode, max: 59}
		list := scoreScan(f, scoreFavorite, cleanOff, nil)
		a := album{Query: scoreAlbumRule(f, scoreFavorite)}
		matches := a.filter(items)
		if len(matches) != len(list) || mode == byAI && len(matches) != 0 || mode != byAI && len(matches) != 1 {
			t.Fatal("manual override", mode, len(matches), len(list))
		}
	}
	r := rowScore(target)
	if !scoreDisagree.matches(target, r, time.Now()) {
		t.Fatal("divergence")
	}
	target.Feedback[0] = -3
	if !scoreOvervalued.matches(target, reviewScore{85, 10}, time.Now()) || !scoreUndervalued.matches(target, reviewScore{30, -1}, time.Now()) {
		t.Fatal("review presets")
	}
	for _, s := range []string{"", "1:100:0:0", "-1:0:100:0", "8:0:60:4", "0:0:101:0", "0:0:100:73000"} {
		if scoreAlbumMatch(s, target.CatalogItem, time.Now()) {
			t.Fatal(s)
		}
	}
}

func TestScoreInspectionBandsAndRisks(t *testing.T) {
	for i, b := range scoreBands {
		for n := b[0]; n <= b[1]; n++ {
			if scoreBand(n) != i {
				t.Fatal(n)
			}
		}
	}
	r := catalogRow{HealthDetail: 1, HealthMark: true, CatalogItem: CatalogItem{Width: 1024, Height: 600, Brightness: .97, Tags: []string{"海报"}}}
	for _, kind := range []int{cleanExposure, cleanBlur, cleanLow, cleanWatermark, cleanPoster} {
		if !cleanMatches(&r, kind) {
			t.Fatal(kind)
		}
	}
	r.Width = 3840
	r.Height = 2160
	r.HealthDetail = 0
	r.Brightness = .5
	r.HealthMark = false
	r.Tags = nil
	for _, kind := range []int{cleanExposure, cleanBlur, cleanLow, cleanWatermark, cleanPoster, cleanBroken} {
		if cleanMatches(&r, kind) {
			t.Fatal(kind)
		}
	}
}

func TestScoreInspectionNative(t *testing.T) {
	paths, _ := viewerFixture(t)
	c := catalogLive.Load()
	a := c.rows[catKey(paths[0])]
	a.Quality = 100
	for _, k := range c.paths[1:4] {
		c.rows[k].SimilarTo = a.Path
		c.rows[k].Quality = 20
	}
	if !scoresRegistered {
		if e := register(scoreClass, scoreProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		scoresRegistered = true
	}
	h, e := createWindow(0x08000080, scoreClass, "Test", wsPopup|0x02000000, -18000, -18000, 1070, 706, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer closeScoreBrowser()
	setupScoreBrowser(h, 60)
	u := scores
	send(h, wmCommand, sbBand+uintptr(scoreBand(-1)), 0)
	if selected(u.mode) != unscoredOnly {
		t.Fatal("no AI")
	}
	if e = u.useCleanup(cleanNear); e != nil {
		t.Fatal(e)
	}
	if len(u.rows) != 4 || u.rows[0].item.Path != a.Path || !slices.Equal(u.groups, []int{1, 1, 1, 1}) {
		t.Fatal("group ranking", u.groups)
	}
	send(h, wmCommand, sbKeep3, 0)
	if len(u.chosen()) != 1 {
		t.Fatal("top three")
	}
	send(h, wmCommand, sbKeep1, 0)
	if len(u.chosen()) != 3 {
		t.Fatal("best")
	}
	for _, x := range u.chosen() {
		if x.item.Path == a.Path {
			t.Fatal("selected best")
		}
		if _, e := os.Stat(x.item.Path); e != nil {
			t.Fatal("keep must not move files")
		}
	}
	prefs.Favorites = []string{paths[1]}
	send(h, wmCommand, sbKeep1, 0)
	if len(u.chosen()) != 2 {
		t.Fatal("protected")
	}
	old := u.chosen()[0]
	yes := func(string) bool { return true }
	if n, e := recycleReviewed(u.chosen(), yes, "cleanup-1"); n != 2 || e != nil {
		t.Fatal(n, e)
	}
	send(h, wmCommand, sbTrash, 0)
	if !u.bin || len(u.rows) != 2 || u.bytes <= 0 {
		t.Fatal("recycle bin")
	}
	send(h, wmCommand, sbBatch, 0)
	if len(u.chosen()) != 2 {
		t.Fatal("batch")
	}
	u.binMode = 5
	if e = u.reload(false); e != nil || len(u.rows) != 2 {
		t.Fatal(e, len(u.rows))
	}
	for _, it := range u.rows {
		if it.record.Batch == 0 || it.record.Reason != "cleanup-1" || it.item.Path == old.item.Path && old.score != it.score || !strings.Contains(scoreDetails(it, true), it.item.Path) {
			t.Fatal("metadata")
		}
	}
	if n, e := updateScoreBin(u.rows, false, yes); n != 2 || e != nil {
		t.Fatal(n, e)
	}
	send(h, wmCommand, sbTrash, 0)
	if e = u.useCleanup(cleanExact); e != nil || len(u.rows) != 2 {
		t.Fatal("exact", len(u.rows), e)
	}
	if e = u.useCleanup(cleanBroken); e != nil || len(u.rows) != 1 || u.action(sbRemove) == nil {
		t.Fatal("broken", e)
	}
}

func TestScoreInspectionSort100k(t *testing.T) {
	rows := make([]scoreEntry, 100000)
	for i := range rows {
		rows[i].metric = i*97%102 - 1
		rows[i].item.Width = i
	}
	for _, desc := range []bool{false, true} {
		f := scoreFilter{mode: allScores, descending: desc}
		start := time.Now()
		f.sort(rows)
		t.Log("100k in-memory ordering", desc, time.Since(start))
		for i := 1; i < len(rows); i++ {
			a, b := rows[i-1], rows[i]
			if b.metric >= 0 && (a.metric < 0 || !desc && a.metric > b.metric || desc && a.metric < b.metric) || a.metric == b.metric && a.item.Width >= b.item.Width {
				t.Fatal(i)
			}
		}
	}
}

func TestScoreInspection20k(t *testing.T) {
	c := ratingFixture(t)
	sample := *c.rows[c.paths[1]]
	c.paths = nil
	c.rows = map[string]*catalogRow{}
	items := make([]CatalogItem, 20000)
	for i := range items {
		r := sample
		r.Path = filepath.Join(current.Directories[0], fmt.Sprintf("test-%d.jpg", i))
		r.Digest = fmt.Sprintf("%064x", i+1)
		v := i % 101
		r.AI = &aiMarks{Version: aiVersion, Aesthetic: v, Technical: v, Fit: v, Composition: v, Color: v, Clean: v}
		key := catKey(r.Path)
		c.paths = append(c.paths, key)
		c.rows[key] = &r
		items[i] = r.CatalogItem
	}
	for _, f := range []scoreFilter{{mode: allScores}, {mode: byAI, max: 59}, {mode: byEffective, max: 59}, {mode: byManual85, max: 59}, {mode: byQuality85, max: 59}, {mode: byPreference85, max: 59}} {
		var dist [7]int
		start := time.Now()
		rows := scoreScan(f, scoreWide, cleanOff, &dist)
		took := time.Since(start)
		if f.mode == allScores && len(rows) != 20000 || f.mode == byAI && len(rows) == 0 {
			t.Fatal(f, len(rows))
		}
		a := album{Query: scoreAlbumRule(f, scoreWide)}
		found := a.filter(items)
		t.Log("20k metadata, mode", f.mode, "count", len(rows), "browser", took, "album", time.Since(start)-took)
		if len(found) != len(rows) {
			t.Fatal(f, len(rows), len(found))
		}
		seen := map[string]bool{}
		for _, r := range rows {
			seen[r.item.Path] = true
		}
		for _, it := range found {
			if !seen[it.Path] {
				t.Fatal(f, it.Path)
			}
		}
	}
}

func TestRecycleBatchSameTick(t *testing.T) {
	b := recycleBook{Records: []recycleRecord{{Batch: 103}, {Batch: 101, Restored: 1}, {Batch: 102}, {Batch: 0}}}
	for i := range 5 {
		id := b.nextBatch(101)
		if id != int64(104+i) {
			t.Fatalf("collision at %d: %d", i, id)
		}
		b.Records = append(b.Records, recycleRecord{Batch: id})
	}
	if b.nextBatch(0) == 0 || b.nextBatch(99) != 99 {
		t.Fatal("legacy or earlier clock")
	}
}

func TestScoreInspectionBatch50(t *testing.T) {
	c := ratingFixture(t)
	sample := *c.rows[c.paths[1]]
	content, err := os.ReadFile(sample.Path)
	if err != nil {
		t.Fatal(err)
	}
	c.paths = nil
	c.rows = map[string]*catalogRow{}
	for i := range 51 {
		r := sample
		r.Path = filepath.Join(current.Directories[0], fmt.Sprintf("batch-%03d.jpg", i))
		if err = os.WriteFile(r.Path, content, 0600); err != nil {
			t.Fatal(err)
		}
		key := catKey(r.Path)
		c.paths = append(c.paths, key)
		c.rows[key] = &r
	}
	yes := func(string) bool { return true }
	rows := scoreLibrary(scoreFilter{mode: allScores})
	if n, e := recycleReviewed(rows, yes, "review"); n != 0 || e == nil {
		t.Fatal("too many", n, e)
	}
	for _, part := range [][]scoreEntry{rows[:1], rows[1:]} {
		if n, e := recycleReviewed(part, yes, "review"); n != len(part) || e != nil {
			t.Fatal(n, e)
		}
	}
	u := scoreBrowser{}
	u.rows, err = scoreTrash()
	if err != nil || len(u.rows) != 51 {
		t.Fatal(len(u.rows), err)
	}
	if err = u.selectBatch(); err != nil || len(u.chosen()) != 50 {
		t.Fatal(err, len(u.chosen()))
	}
	if n, e := updateScoreBin(u.chosen(), false, yes); e != nil || n != 50 {
		t.Fatal(n, e)
	}
	for _, it := range rows[1:] {
		if err = checkAlbumFile(it.record.Path, it.record.Digest, it.record.Size); err != nil {
			t.Fatal(err)
		}
	}
	remaining, err := scoreTrash()
	if err != nil || len(remaining) != 1 || remaining[0].item.Path != rows[0].item.Path {
		t.Fatal(err, len(remaining))
	}
}
