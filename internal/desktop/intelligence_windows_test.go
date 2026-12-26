package desktop

import (
	"bytes"
	"encoding/json"
	"image/color"
	"os"
	"path/filepath"
	"photo-rotator/internal/intent"
	"runtime"
	"strings"
	"testing"
	"time"
)

func iqSession(t *testing.T) *catalogRow {
	t.Helper()
	privateTest(t)
	old := adaptive.Swap(nil)
	previous := activeTaste.Swap(nil)
	oldP := activePortrait.Swap(nil)
	t.Cleanup(func() { adaptive.Store(old); activeTaste.Store(previous); activePortrait.Store(oldP) })
	loadAdaptive()
	path := catTestPNG(t, current.Directories[0], "forest.png", 80, 64, color.RGBA{2, 120, 16, 255})
	r := &catalogRow{CatalogItem: CatalogItem{Path: path, Thumb: path, AutoTags: []string{"人像", "汉服", "森林", "白衣"}, Dominant: "#0eaa00", Width: 3000, Height: 1800, Added: time.Now().Unix(), Brightness: .52, Quality: 94}, Digest: strings.Repeat("b", 64), AI: &aiMarks{Version: aiVersion, Aesthetic: 96, Fit: 98, Composition: 89, Technical: 96, Color: 99, Clean: 92}}
	key := catKey(path)
	c := &localCatalog{rows: map[string]*catalogRow{key: r}, paths: []string{key}}
	prior := catalogLive.Swap(c)
	t.Cleanup(func() { catalogLive.Store(prior) })
	return r
}
func TestIntelligenceNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	row := iqSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !iqRegistered {
		if e := register(iqClass, intelligenceProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		iqRegistered = true
	}
	h, e := centered(iqClass, "Test", 912, 622, iqStyle)
	if e != nil {
		t.Fatal(e)
	}
	setupIntelligence(h)
	defer closeIntelligence()
	u := iqView
	dc, _, _ := user.NewProc("GetDC").Call(h)
	draw := func() { u.paint(dc) }
	defer user.NewProc("ReleaseDC").Call(h, dc)
	u.show(0)
	draw()
	if len(u.items) != 1 || u.score == nil || u.score.Composition != 89 {
		t.Fatal(u.rule, len(u.items), u.status, u.score)
	}
	original := u.items
	u.items = make([]CatalogItem, 37)
	for i := range u.items {
		u.items[i] = original[0]
	}
	u.detail()
	first, cells := u.gridPage()
	if first != 0 || len(cells) != 4 {
		t.Fatal("default grid", cells)
	}
	send(h, 0x201, 0, uintptr(cells[3].Left+5)|uintptr(cells[3].Top+5)<<16)
	if u.pos != 3 || u.score == nil {
		t.Fatal("grid selection", u.pos)
	}
	send(h, wmCommand, iqNext, 0)
	if first, _ = u.gridPage(); first != 4 {
		t.Fatal("next page", first)
	}
	send(h, wmSize, 2, 1600|1000<<16)
	if start, large := u.gridPage(); start != 0 || len(large) <= 4 || u.pos != 4 {
		t.Fatal("maximize", start, len(large), u.pos)
	}
	draw()
	send(h, wmSize, 0, 912|622<<16)
	if first, _ = u.gridPage(); first != 4 {
		t.Fatal("restore", first)
	}
	u.items, u.pos = original, 0
	u.detail()
	for _, v := range []struct {
		n  int
		id string
	}{{1, "forest"}, {3, "retro"}} {
		setSelection(u.controls[iqGroup], v.n)
		u.facets()
		for n, f := range intent.Sets[v.n] {
			if f.ID == v.id {
				setSelection(u.controls[iqFacet], n)
			}
		}
		if e = u.action(iqAdd, 0); e != nil {
			t.Fatal(e)
		}
		if !strings.Contains(u.rule, v.id) {
			t.Fatal(u.rule)
		}
	}
	if len(u.items) != 0 {
		t.Fatal("false matches")
	}
	phrase := "帮我找出所有穿白色衣服、背景为森林、适合做桌面的横向人像照片"
	if err := openQuickSearch(); err != nil {
		t.Fatal(err)
	}
	setText(quick.input, phrase)
	send(quick.h, wmCommand, qsPhrase, 0)
	if quick != nil || iqView != u || u.tab != 2 || editText(u.controls[iqPhrase]) != phrase || len(u.items) != 1 {
		t.Fatal("query handoff", u.status, u.rule)
	}
	if e = u.action(iqParse, 0); e != nil || len(u.items) != 1 {
		t.Fatal(e, u.rule)
	}
	setText(u.controls[iqName], "test")
	if e = u.action(iqSave, 0); e != nil {
		t.Fatal(e)
	}
	if e = u.action(iqSave, 0); e == nil {
		t.Fatal("duplicate")
	}
	b, e := loadAlbums()
	if e != nil {
		t.Fatal(e)
	}
	a := b.Albums[len(b.Albums)-1]
	if a.Name != "test" || a.Query != u.rule || len(a.Paths) > 0 || b.Playing != "" {
		t.Fatal(a, b.Playing)
	}
	if len(a.filter(catalogItems())) != 1 {
		t.Fatal(a)
	}
	old := row.AutoTags
	row.AutoTags = nil
	if len(a.filter(catalogItems())) != 0 {
		t.Fatal("static")
	}
	row.AutoTags = old
	setText(u.controls[iqPhrase], "删除所有照片")
	if e = u.action(iqParse, 0); e == nil || u.rule != "" || u.save(false) == nil {
		t.Fatal("accepted invalid operation")
	}
	u.show(1)
	draw()
	if e = u.action(iqPause, 0); e != nil || !adaptiveModel().Paused {
		t.Fatal(e)
	}
	if e = u.action(iqPause, 0); e != nil || adaptiveModel().Paused {
		t.Fatal(e)
	}
	if !adaptivePrefer(row.Path, 8) {
		t.Fatal("manual wallpaper ignored")
	}
	if e = u.action(iqUndo, 0); e != nil || len(adaptiveModel().Events) != 0 {
		t.Fatal(e)
	}
	prefs.Safety = true
	send(h, wmTimer, iqTick, 0)
	if intelligenceWindow() != 0 {
		t.Fatal("private view left open")
	}
}
func TestIntelligenceAdaptive(t *testing.T) {
	row := iqSession(t)
	if !adaptiveDwell(row, false, 5*time.Minute) || len(adaptiveModel().Events) != 0 {
		t.Fatal("timed changes must not train")
	}
	if e := aiPrefer(row.Path, 2); e != nil {
		t.Fatal(e)
	}
	adaptiveDwell(row, true, 4*time.Minute)
	loadAdaptive()
	if s := adaptiveModel().Train(""); s.Samples != 2 || s.Counts[intent.View] != 1 || s.Counts[intent.Pause] != 1 {
		t.Fatal(s)
	}
	if aiProfile()["森林"] <= 50 {
		t.Fatal("rank unchanged")
	}
	prefs.Favorites = []string{row.Path}
	if e := adaptiveRetrain(); e != nil {
		t.Fatal(e)
	}
	if s := adaptiveModel().Train(""); s.Samples != 1 || s.Counts[intent.Favorite] != 1 {
		t.Fatal(s)
	}
	prefs.Safety = true
	adaptiveDwell(row, true, time.Second)
	prefs.Safety = false
	if len(adaptiveModel().Events) != 1 {
		t.Fatal("safety leaked")
	}
	model := adaptiveModel()
	model.Paused = true
	if e := adaptiveSave(model); e != nil {
		t.Fatal(e)
	}
	adaptiveDwell(row, true, time.Second)
	if len(adaptiveModel().Events) != 1 {
		t.Fatal("paused")
	}
	b, e := os.ReadFile(dataPath(adaptiveFile))
	if e != nil || bytes.Contains(b, []byte("forest")) {
		t.Fatal("plaintext", e)
	}
	a, e := collectTaste()
	if e != nil || !validTastePayload(a.Payload) || len(a.Payload.Files[adaptiveFile]) == 0 {
		t.Fatal(e)
	}
	f := filepath.Join(t.TempDir(), "intelligence.wfbak")
	secret := []byte("test-migration-pass")
	if e = exportOffline(f, secret, a); e != nil {
		t.Fatal(e)
	}
	a, e = importOffline(f, secret)
	if e != nil {
		t.Fatal(e)
	}
	files, e := matchingTasteFiles(appBase, a.Payload)
	if e != nil {
		t.Fatal(e)
	}
	var imported intent.Model
	if e = json.Unmarshal(files[adaptiveFile], &imported); e != nil || !imported.Paused || len(imported.Events) != 1 {
		t.Fatal(e, imported)
	}
	if e = adaptiveReset(); e != nil || len(adaptiveModel().Events) != 0 {
		t.Fatal("reset")
	}
}
