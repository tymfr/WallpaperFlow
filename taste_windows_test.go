package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func reviewFixture(t *testing.T) *localCatalog {
	t.Helper()
	deskSession(t)
	root := t.TempDir()
	current.Directories = []string{root}
	old := activeTaste.Swap(nil)
	skip := aiExcluded.Swap(nil)
	aiService.Lock()
	saved, dirty := aiService.conf, aiService.dirty
	aiService.conf = aiSettings{}
	aiService.Unlock()
	c := &localCatalog{rows: map[string]*catalogRow{}, favorites: map[string]bool{}}
	prev := catalogLive.Swap(c)
	t.Cleanup(func() {
		catalogLive.Store(prev)
		aiService.Lock()
		aiService.conf, aiService.dirty = saved, dirty
		aiService.Unlock()
		activeTaste.Store(old)
		aiExcluded.Store(skip)
	})
	d, err := aiDB()
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	for i, name := range []string{"星河入梦", "日照金山", "林深见雾", "暮色来信", "月下潮汐", "琥珀沙丘", "星空副本", "失效的照片"} {
		path := filepath.Join(root, name+".jpg")
		b, e := welcomeArt.ReadFile(fmt.Sprintf("internal/art/welcome/%d.jpg", i%6+1))
		if e != nil {
			t.Fatal(e)
		}
		if i == 7 {
			b = []byte("image decode error")
		}
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
		hash, e := albumFileHash(path)
		if e != nil {
			t.Fatal(e)
		}
		key := catKey(path)
		score := 85 - i
		row := &catalogRow{Digest: hash, DHash: uint64(i) * 0x232331323136c1, AI: &aiMarks{Version: aiVersion, Technical: score, Fit: 95, Composition: 90, Color: 85, Clean: 90, Aesthetic: 80}, CatalogItem: CatalogItem{Path: path, Thumb: path, Width: 1920, Height: 1080, Size: int64(len(b)), Quality: score, AutoTags: []string{[]string{"星空", "雪山", "森林", "日落", "海边", "沙漠"}[i%6]}}}
		if i == 3 {
			row.AutoTags = append(row.AutoTags, "水印")
		}
		if i == 4 {
			row.Width, row.Height = 470, 1020
		}
		if i == 5 {
			row.AI.Technical = 8
		}
		if i == 7 {
			row.AI = nil
			row.Broken = true
			row.Thumb = ""
		}
		c.rows[key] = row
		c.paths = append(c.paths, key)
		if i < 6 {
			v := make([]float32, 512)
			v[i] = 1
			if i == 2 {
				v[0] = .8
			}
			f := aiFeature{Vision: aiPack(v), Beauty: score, Labels: row.AutoTags}
			data, e := json.Marshal(f)
			if e != nil {
				t.Fatal(e)
			}
			if e = d.query("INSERT OR REPLACE INTO features VALUES(?,?)", nil, aiFeatureKey(hash), string(data)); e != nil {
				t.Fatal(e)
			}
		}
	}
	return c
}

func TestTasteRoundsRankingAndReset(t *testing.T) {
	c := reviewFixture(t)
	candidates := tasteCandidates()
	if len(candidates) != 6 {
		t.Fatal("duplicate or broken candidates", len(candidates))
	}
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	pair := [2]tastePhoto{{digest: a.Digest}, {digest: b.Digest}}
	for i := 0; i < tasteRounds; i++ {
		if err := tasteChoose(pair, 1+i%5); err != nil {
			t.Fatal(err)
		}
		if i == 10 {
			tasteStop()
			tasteStart()
			if len(tasteCurrent().Answers) != 11 {
				t.Fatal("restart lost progress")
			}
		}
	}
	if tasteChoose(pair, tasteBoth) == nil || tasteNext(candidates, tasteCurrent())[0].digest != "" {
		t.Fatal("accepted 21st round")
	}
	if err := tasteStore(tasteFile{}); err != nil {
		t.Fatal(err)
	}
	query := func(mode string) []aiCard {
		r, e := aiQuery(context.Background(), mode, "")
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	prior := query("like")
	if len(prior) != 7 {
		t.Fatal(len(prior))
	}
	if e := tasteChoose(pair, tasteLeft); e != nil {
		t.Fatal(e)
	}
	got := query("like")
	if got[0].Personal <= 50 || got[0].Rank != 1 || got[0].Selection != "S+" || got[0].Total != 7 || got[0].Reason == "" {
		t.Fatal(got[0])
	}
	for _, v := range got {
		old := slices.IndexFunc(prior, func(x aiCard) bool { return x.Item.Path == v.Item.Path })
		if old < 0 || prior[old].Absolute != v.Absolute {
			t.Fatal("absolute score changed")
		}
		if v.Item.Path == c.rows[c.paths[2]].Path && v.Personal <= 50 {
			t.Fatal("cached vector learning missing")
		}
	}
	for _, level := range []int{-2, -1, 0, 2} {
		if err := tasteFeedback(b.Path, level); err != nil {
			t.Fatal(err)
		}
		if len(tasteCurrent().Feedback) != 1 || tasteCurrent().Feedback[0].Level != level {
			t.Fatal(level)
		}
	}
	if got = query("like"); len(got) == 0 {
		t.Fatal("empty recommendations")
	}
	for _, mode := range []string{"elite", "best5", "best20"} {
		if len(query(mode)) == 0 {
			t.Fatal(mode)
		}
	}
	if err := aiResetProfile(); err != nil {
		t.Fatal(err)
	}
	tasteStop()
	tasteStart()
	if activeTaste.Load() != nil || len(aiProfile()) != 0 {
		t.Fatal("reset failed")
	}
	for i, want := range []string{"S+", "S", "A", "B", "C", "D"} {
		if grade := tasteGrade([]int{1, 5, 20, 49, 80, 99}[i], 100); grade != want {
			t.Fatal(grade)
		}
	}
}
func TestHealthFindingsAndRecovery(t *testing.T) {
	c := reviewFixture(t)
	for i, x := range healthPresets {
		if !x.valid() || x.Mode != i {
			t.Fatal(x)
		}
	}
	if (healthPlan{3, 50, 60, 55, 17}).valid() {
		t.Fatal("invalid distance")
	}
	report := healthInspect(context.Background(), c, healthPresets[1], []renderSize{{1920, 1080}}, nil, new(atomic.Int64))
	if report.err != nil || report.checked != 8 || report.counts[0] != 1 || report.counts[2] < 1 || report.counts[3] < 1 || report.counts[4] < 1 || report.counts[5] != 1 || report.counts[6] < 1 {
		t.Fatal(report)
	}
	var duplicate, damaged healthEntry
	for _, x := range report.entries {
		if x.issues&healthExact != 0 {
			duplicate = x
		}
		if x.issues&healthBroken != 0 {
			damaged = x
		}
	}
	if report.exact != duplicate.size || report.possible < report.exact || duplicate.keep == "" {
		t.Fatal("space or duplicate reference")
	}
	denied := func(uintptr, string) bool { return false }
	allowed := func(uintptr, string) bool { return true }
	if ids, err := healthMove(0, []healthEntry{duplicate}, denied); len(ids) != 0 || err != nil {
		t.Fatal("cancel", ids, err)
	}
	prefs.Favorites = []string{duplicate.path}
	if _, err := healthMove(0, []healthEntry{duplicate}, allowed); err == nil {
		t.Fatal("moved protected file")
	}
	prefs.Favorites = nil
	if _, err := healthMove(0, []healthEntry{duplicate, {path: duplicate.keep}}, allowed); err == nil {
		t.Fatal("moved reference")
	}
	ids, err := healthMove(0, []healthEntry{duplicate, damaged}, allowed)
	if err != nil || len(ids) != 2 {
		t.Fatal(ids, err)
	}
	if _, err = os.Stat(duplicate.path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err = os.WriteFile(damaged.path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = healthRestore(ids); err == nil {
		t.Fatal("restore must not overwrite")
	}
	if b, _ := os.ReadFile(damaged.path); string(b) != "existing" {
		t.Fatal("overwrite")
	}
	if err = os.Remove(damaged.path); err != nil {
		t.Fatal(err)
	}
	if n, e := healthRestore(ids); e != nil || n != 2 {
		t.Fatal(n, e)
	}
	for _, x := range []healthEntry{duplicate, damaged} {
		if err = checkAlbumFile(x.path, x.digest, x.size); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(duplicate.path, []byte("replaced"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = healthMove(0, []healthEntry{duplicate}, allowed); err == nil {
		t.Fatal("moved changed file")
	}
	a := healthInput{healthEntry: healthEntry{path: "A", digest: "a", size: 12}, quality: 100, hash: 3}
	b := healthInput{healthEntry: healthEntry{path: "B", digest: "b", size: 10}, quality: 88, hash: 7}
	group, counts, possible, exact, e := healthGroup(context.Background(), []healthInput{b, a}, 4)
	if e != nil || len(group) != 1 || group[0].keep != "A" || counts[1] != 1 || possible != 10 || exact != 0 {
		t.Fatal(group, counts, e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if out := healthInspect(ctx, c, healthPresets[1], nil, nil, new(atomic.Int64)); !errors.Is(out.err, context.Canceled) {
		t.Fatal(out.err)
	}
}

func TestTasteHealthNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := reviewFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	old := mainWindow
	defer func() { mainWindow = old }()
	defer closeTaste()
	defer closeHealth()
	open := func(cls string, w, h int32, fn func(uintptr, uint32, uintptr, uintptr) uintptr) {
		if err := register(cls, fn, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
			t.Fatal(err)
		}
		hnd, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, w, h, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		mainWindow = hnd
	}
	dest := os.Getenv("WF_REVIEW_CAPTURE")
	capture := func(name string, w, h int, v *reviewWindow) {
		t.Helper()
		deadline := time.Now().Add(time.Second * 7)
		for {
			v.tick()
			v.thumbs.mu.Lock()
			ready := v.thumbs.loading == "" && len(v.thumbs.queue) == 0
			v.thumbs.mu.Unlock()
			if ready {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("thumbnail timeout")
			}
			time.Sleep(time.Millisecond * 5)
		}
		if dest != "" {
			if err := os.MkdirAll(dest, 0700); err != nil {
				t.Fatal(err)
			}
			capturePlayer(t, filepath.Join(dest, name+".png"), w, h)
		}
	}
	for _, lang := range []int{0, 2, 1} {
		appearance.Language = lang
		appearance.Theme = 2
		if lang == 2 {
			appearance.Theme = 1
		}
		updateTheme()
		open("TestWFComparisons", tasteWidth, tasteHeight, tasteProc)
		setupTaste(mainWindow)
		user.NewProc("ShowWindow").Call(mainWindow, 4)
		for _, id := range []uintptr{trainA, trainB, trainBoth, trainNeither, trainSkip} {
			send(mainWindow, wmCommand, id, 0)
		}
		if len(tasteCurrent().Answers) != 5 {
			t.Fatal(tasteCurrent())
		}
		tasteView.pair = [2]tastePhoto{}
		for i := range 2 {
			r := c.rows[c.paths[i]]
			tasteView.pair[i] = tastePhoto{r.Path, r.Thumb, r.Digest}
		}
		tasteView.preview(tasteView.pair[0].thumb, tasteView.pair[1].thumb)
		capture(fmt.Sprintf("taste-%d", lang), tasteWidth, tasteHeight, &tasteView.reviewWindow)
		closeTaste()
		if err := tasteStore(tasteFile{}); err != nil {
			t.Fatal(err)
		}
		open("TestWFHealth", healthWidth, healthHeight, healthProc)
		setupHealth(mainWindow)
		user.NewProc("ShowWindow").Call(mainWindow, 4)
		u := healthView
		setSelection(u.mode, 3)
		send(mainWindow, wmCommand, checkMode|1<<16, u.mode)
		setText(u.inputs[0], "101")
		if u.scan() == nil {
			t.Fatal("invalid thresholds")
		}
		setSelection(u.mode, 1)
		send(mainWindow, wmCommand, checkMode|1<<16, u.mode)
		send(mainWindow, wmCommand, checkRun, 0)
		until := time.Now().Add(8 * time.Second)
		for u.done != nil && time.Now().Before(until) {
			u.poll()
			time.Sleep(time.Millisecond * 8)
		}
		if len(u.report.entries) == 0 || u.done != nil || len(u.marked) != 0 {
			t.Fatal(u.notice)
		}
		send(mainWindow, wmCommand, checkAll+1, 0)
		if len(u.filtered) != 1 {
			t.Fatal("exact group", u.filtered)
		}
		send(mainWindow, wmCommand, checkMark, 0)
		if len(u.marked) != 1 || !strings.Contains(editText(u.buttons[checkMark]), tr("取消勾选")) {
			t.Fatal(u.marked)
		}
		send(mainWindow, wmCommand, checkAll, 0)
		capture(fmt.Sprintf("health-%d", lang), healthWidth, healthHeight, &u.reviewWindow)
		closeHealth()
		if tasteWindow() != 0 || healthWindow() != 0 {
			t.Fatal("orphan window")
		}
	}
}
