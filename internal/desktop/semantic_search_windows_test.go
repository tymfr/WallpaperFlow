package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestSearchFavoriteDates(t *testing.T) {
	row := iqSession(t)
	previous := preferences{Favorites: []string{row.Path}}
	dates := favoriteDates(previous, previous.Favorites)
	if dates != nil {
		t.Fatal("legacy date invented")
	}
	next := prefs
	next.Favorites = []string{row.Path}
	if err := saveLibraryChange(next); err != nil {
		t.Fatal(err)
	}
	id := rotationPathID(catKey(row.Path))
	if prefs.FavoriteTimes[id] <= 0 {
		t.Fatal("new favorite missing date")
	}
	var saved preferences
	if err := readJSON("preferences.json", &saved); err != nil || saved.FavoriteTimes[id] != prefs.FavoriteTimes[id] {
		t.Fatal("favorite time not saved", err)
	}
	if v := favoriteDates(prefs, nil); v != nil || prefs.FavoriteTimes[id] <= 0 {
		t.Fatal("unfavorite modifies original")
	}
}
func TestSearchRankingAndPrivacy(t *testing.T) {
	row := iqSession(t)
	ctx := context.Background()
	run := func(q semanticRequest) semanticResults {
		t.Helper()
		got, err := semanticLibrary(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	c := catalogLive.Load()
	c.favorites = map[string]bool{catKey(row.Path): true}
	dates := map[string]int64{}
	for i := range 53 {
		r := *row
		r.Path = filepath.Join(filepath.Dir(row.Path), fmt.Sprintf("test%d.png", i))
		r.Digest = fmt.Sprintf("%064x", i+1)
		r.Quality = 96 - i
		r.AI = nil
		key := catKey(r.Path)
		c.rows[key] = &r
		c.paths = append(c.paths, key)
		c.favorites[key] = true
		dates[rotationPathID(key)] = time.Now().AddDate(0, 0, -i).Unix()
	}
	dates[rotationPathID(c.paths[1])] = time.Now().AddDate(-1, 0, 0).Unix()
	result := run(semanticRequest{text: "近半年收藏，双屏搭配", dates: dates})
	if !result.pairs || len(result.items) != 40 || len(result.scores) != 20 || result.unknown != 1 {
		t.Fatal("pair count", len(result.items), result.unknown)
	}
	used := map[string]bool{}
	for _, it := range result.items {
		if used[it.Path] || it.Path == row.Path || catKey(it.Path) == c.paths[1] {
			t.Fatal("duplicate, old or unknown date")
		}
		used[it.Path] = true
	}
	result = run(semanticRequest{text: "附近树林，评分超过 90 分，横屏", reference: row.Path, level: 1, limit: 3})
	if len(result.items) != 3 || result.items[0].Quality != 96 || result.items[2].Quality != 94 || result.ranked != 0 {
		t.Fatal("fallback ranking", result)
	}
	q := semanticRequest{text: "森林古风", level: 0}
	rules := "quality>=95 @i:wide"
	q.override = &rules
	if got := run(q); len(got.items) != 2 {
		t.Fatal(got)
	}
	rules = "@unknown"
	if _, e := semanticLibrary(ctx, q); e == nil {
		t.Fatal("unknown filter")
	}
	id := c.paths[1]
	hidden := aiExcluded.Swap(&map[string]bool{id: true})
	defer aiExcluded.Store(hidden)
	if _, e := semanticLibrary(ctx, semanticRequest{reference: c.rows[id].Path}); e == nil {
		t.Fatal("excluded reference")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := semanticLibrary(cancelCtx, q); !errors.Is(e, context.Canceled) {
		t.Fatal("not canceled")
	}
	aiPrivate.Store(true)
	if _, e := semanticLibrary(ctx, q); !errors.Is(e, context.Canceled) {
		t.Fatal("private")
	}
}

func TestSearchNativeSnapshot(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	row := iqSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !iqRegistered {
		if err := register(iqClass, intelligenceProc, whiteBrush); err != nil {
			t.Fatal(err)
		}
		iqRegistered = true
	}
	h, e := centered(iqClass, "Test", 912, 574, 0x02ca0000)
	if e != nil {
		t.Fatal(e)
	}
	setupIntelligence(h)
	defer closeIntelligence()
	u := iqView
	u.show(2)
	setSelection(u.controls[iqLevel], 0)
	setText(u.controls[iqPhrase], "请找一张汉服与树林里的故事，评分高于 90 分。")
	if e = u.action(iqParse, 0); e != nil {
		t.Fatal(e)
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(7 * time.Second)
		for u.search.cancel != nil && time.Now().Before(deadline) {
			send(h, wmTimer, iqTick, 0)
			time.Sleep(8 * time.Millisecond)
		}
		if !u.search.active || u.search.cancel != nil {
			t.Fatal("search did not complete", u.status)
		}
	}
	wait()
	if len(u.items) != 1 || u.items[0].Path != row.Path || !strings.Contains(u.rule, "quality>=91") {
		t.Fatal(u.status, u.rule)
	}
	setText(u.controls[iqName], "语义精选")
	if e := u.save(false); e != nil {
		t.Fatal(e)
	}
	b, e := loadAlbums()
	if e != nil || !slices.Equal(b.Albums[len(b.Albums)-1].Paths, []string{row.Path}) {
		t.Fatal("invalid snapshot", e)
	}
	setText(u.controls[iqRule], "quality>=98")
	if u.previewCurrent() {
		t.Fatal("stale snapshot")
	}
	if e = u.action(iqCheck, 0); e != nil {
		t.Fatal(e)
	}
	wait()
	if len(u.items) != 0 {
		t.Fatal("manual criteria ignored")
	}
	if e = u.action(iqSemantic, 0); e != nil {
		t.Fatal(e)
	}
	pending := u.search.pending
	if e = u.action(iqSemantic, 0); e != nil || u.search.pending != nil {
		t.Fatal("cancel failed", e)
	}
	select {
	case <-pending:
	case <-time.After(5 * time.Second):
		t.Fatal("worker stuck")
	}
	if len(u.items) != 0 || u.search.active {
		t.Fatal("stale result after cancellation")
	}
}
