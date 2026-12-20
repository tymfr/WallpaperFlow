package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestSelectionTiersAndSeries(t *testing.T) {
	q := qualityResult{Parts: [7]int{96, 86, 90, 80, 86, 77, 61}}
	r := jobRecord{Quality: q, AI: &pickDetail{Parts: [7]int{98, 86}, Tags: []string{"头部贴边，请核对原图"}}}
	if r.rejectQuality(jobSpec{Selectivity: 2}) || !r.rejectQuality(jobSpec{Selectivity: 3}) {
		t.Fatal("manual check threshold")
	}
	r.Quality.Notes = "疑似水印"
	if !r.rejectQuality(jobSpec{Selectivity: 2}) || r.rejectQuality(jobSpec{Selectivity: 1}) {
		t.Fatal("watermark threshold")
	}
	r.Quality.Notes = ""
	r.Quality.Parts[1] = 9
	if !r.rejectQuality(jobSpec{Selectivity: 1}) {
		t.Fatal("blurred")
	}
	var g pickGroups
	r.Source.Path = "shoot_003.png"
	if g.matchSeries(&r) != "" {
		t.Fatal("empty")
	}
	g.keepSeries(r)
	r.Source.Path = "shoot_014.jpg"
	if g.matchSeries(&r) != "shoot_003.png" {
		t.Fatal("matching shoot")
	}
	r.Source.Path = "other_014.jpg"
	if g.matchSeries(&r) != "" {
		t.Fatal("different shoot")
	}
	r.Source.Path = "shoot_015.jpg"
	for i := range r.Vector {
		r.Vector[i] = 220
	}
	if g.matchSeries(&r) != "" {
		t.Fatal("different scene")
	}
}
func TestSelectionQuotaReviewFeedback(t *testing.T) {
	base, s := pickFixture(t)
	oldTaste, oldPortrait := activeTaste.Swap(nil), activePortrait.Swap(nil)
	defer func() { activeTaste.Store(oldTaste); activePortrait.Store(oldPortrait); dnaLearn() }()
	s.AI = pickScore
	s.MaxPicks = 1
	best := cachedPick(t, s.Source, "first.png", 7, 96, 1)
	extra := cachedPick(t, s.Source, "second.png", 8, 85, 2)
	cachedPick(t, s.Source, "third.png", 9, 71, 3)
	first := jobTestRun(t, base, s, "rank")
	if first.Review != 1 || first.Rejected != 2 {
		t.Fatal(first)
	}
	s.MaxPicks = 2
	if next := jobTestRun(t, base, s, "rerank"); next.Review != 2 || next.Skipped != 3 || next.Rejected != 1 {
		t.Fatal(next)
	}
	s.MaxPicks = 1
	jobs.List = []diskJob{{ID: "rank", Spec: s, State: jobDone, Finished: time.Now(), Stats: first}}
	j := &jobs.List[0]
	db, err := openJobData(base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	get := func(path string) jobRecord {
		r, err := lookupDecision(db, "rank", "", path)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if err = revisePick(j, get(best), false); err != nil {
		t.Fatal(err)
	}
	if err = revisePick(j, get(extra), true); err != nil {
		t.Fatal(err)
	}
	if get(best).Reason != resultReject || get(extra).Reason != resultReview || j.Stats.Review != 1 || j.Stats.Rejected != 2 {
		t.Fatal(j.Stats)
	}
	if votes := tasteCurrent().Feedback; len(votes) != 2 || votes[0].Level != -2 || votes[1].Level != 2 {
		t.Fatal(votes)
	}
	f, err := pickAlbumPaths(context.Background(), base, "rank")
	if err != nil || !slices.Equal(f, []string{extra}) {
		t.Fatal(f, err)
	}
	s.Approval = "rank"
	if copied := jobTestRun(t, base, s, "approve"); copied.Copied != 1 || copied.Failed != 0 {
		t.Fatal(copied)
	}
	if _, err = os.Stat(filepath.Join(s.Destination, filepath.Base(extra))); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(s.Destination, filepath.Base(best))); !os.IsNotExist(err) {
		t.Fatal("unselected picture copied")
	}
}
func TestSelectionBasicQuota(t *testing.T) {
	base, s := jobsFixture(t)
	s.MaxPicks = 1
	curationFixture(t, s.Source, "one.png", 2)
	curationFixture(t, s.Source, "two.png", 7)
	if got := jobTestRun(t, base, s, "classic"); got.Copied != 1 || got.Rejected != 1 {
		t.Fatal(got)
	}
	if got := jobTestRun(t, base, s, "again"); got.Copied != 0 || got.Rejected != 1 || got.Duplicate != 1 || got.Skipped != 2 {
		t.Fatal(got)
	}
}
func TestAlbumPersonalSmartRules(t *testing.T) {
	isolatedSession(t)
	now := time.Now()
	a := CatalogItem{Path: filepath.Join(appBase, "first.jpg"), AutoTags: []string{"人像", "单人", "古风"}, Quality: 87, Width: 2400, Height: 1600, LastPlayed: now.AddDate(0, 0, -35).Unix(), Score: .81}
	b := a
	b.Path = filepath.Join(appBase, "next.jpg")
	b.LastPlayed = now.Unix()
	b.Score = .63
	b.Quality = 61
	b.DuplicateOf = a.Path
	c := &localCatalog{rows: map[string]*catalogRow{catKey(a.Path): {CatalogItem: a, Digest: "key1", AI: &aiMarks{Version: aiVersion, Aesthetic: 95, Fit: 98, Color: 99, Composition: 99, Clean: 99, Technical: 91}}, catKey(b.Path): {CatalogItem: b, Digest: "key2"}}}
	prev := catalogLive.Swap(c)
	defer catalogLive.Store(prev)
	old := activeTaste.Swap(&tasteModel{ratings: map[string]photoRating{"key1": {Digest: "key1", AI: true, Original: 94, Score: 81}}})
	defer activeTaste.Store(old)
	for _, q := range []string{"近30天未播放的横屏人像，AI评分90以上", "无水印的古风写真，排除重复", "我的评分80以上", "匹配度至少75分", "评分85分以上的横图"} {
		got := (album{Query: q}).filter([]CatalogItem{a, b})
		if len(got) != 1 || got[0].Path != a.Path {
			t.Fatal(q, albumTerms(q), got)
		}
	}
	if len((album{Query: "我的评分90以上"}).filter([]CatalogItem{a})) != 0 {
		t.Fatal("manual rating ignored")
	}
}
func TestHealthRebindReferences(t *testing.T) {
	isolatedSession(t)
	oldPlayback, oldAlbum := playbackAlbum, activeAlbum
	defer func() { playbackAlbum = oldPlayback; activeAlbum = oldAlbum }()
	from := filepath.Join(appBase, "missing")
	to := t.TempDir()
	a := filepath.Join(from, "group", "one.png")
	b := filepath.Join(from+"-other", "other.png")
	want := filepath.Join(to, "group", "one.png")
	current.Directories = []string{from}
	folders = slices.Clone(current.Directories)
	prefs.Favorites = []string{a, b}
	prefs.Excluded = []string{filepath.Join(from, "skip.png")}
	prefs.SafeImage = a
	book := albumBook{}
	if err := book.save(-1, album{Name: "demo", Paths: []string{a, b}}); err != nil {
		t.Fatal(err)
	}
	if err := healthRebind(from, filepath.Join(to, "missing")); err == nil || current.Directories[0] != from {
		t.Fatal("missing destination accepted")
	}
	if err := healthRebind(from, to); err != nil {
		t.Fatal(err)
	}
	got, err := loadAlbums()
	if err != nil || !slices.Equal(got.Albums[0].Paths, []string{want, b}) || !slices.Equal(prefs.Favorites, []string{want, b}) || prefs.SafeImage != a || prefs.Excluded[0] != filepath.Join(to, "skip.png") {
		t.Fatal(err, got, prefs)
	}
	cfg, err := readSettings()
	if err != nil || cfg.Directories[0] != to {
		t.Fatal(err, cfg)
	}
	if _, err = os.Stat(want); !os.IsNotExist(err) {
		t.Fatal("unexpected copy")
	}
}
