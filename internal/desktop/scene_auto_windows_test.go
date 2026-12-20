package desktop

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestScenesSmartProfiles(t *testing.T) {
	const id = "86e6d9f2a6e4b17789984b18c7bc23af"
	p := scenePolicy{Mode: sceneDaily, Desktops: map[string]int{id: scenePrivacy}, Game: true, Battery: true, Meeting: true, Project: true, Sharing: true, Baseline: 2}
	monday := time.Date(2026, 12, 14, 0, 0, 0, 0, time.Local)
	for hour, mode := range map[int]int{0: sceneNight, 7: sceneDefault, 8: sceneDefault, 9: sceneWork, 11: sceneWork, 12: sceneNoon, 13: sceneNoon, 14: sceneWork, 18: sceneDefault, 19: sceneNight, 6*24 + 12: sceneWeekend, 5*24 + 21: sceneNight} {
		at := monday.Add(time.Duration(hour) * time.Hour)
		if got := p.mode(at, ""); got != mode {
			t.Fatalf("%v got %d, want %d", at, got, mode)
		}
		if got := p.apply(AutomationPlan{}, ruleInputs{Now: at}, false, id); !got.plan.Safe || !got.plan.Paused || !got.suspend {
			t.Fatal("desktop protection", got)
		}
	}
	for _, ev := range []ruleInputs{{Projection: true}, {Screens: 3}, {Presenting: true}, {Foreground: "zoom.exe"}, {Foreground: "ms-teams"}} {
		v := p.apply(AutomationPlan{}, ev, false, "")
		if v.protect == "" || !v.plan.Safe || !v.suspend {
			t.Fatal("missed privacy trigger", ev, v)
		}
	}
	if v := p.apply(AutomationPlan{Safe: true}, ruleInputs{Now: monday}, false, ""); !v.plan.Safe || !v.plan.Paused {
		t.Fatal("legacy safety lost")
	}
	if v := p.apply(AutomationPlan{}, ruleInputs{Full: true, Foreground: "game.exe"}, false, ""); !v.game || !v.plan.Paused || !v.suspend || v.plan.Safe {
		t.Fatal("fullscreen", v)
	}
	if v := p.apply(AutomationPlan{}, ruleInputs{Full: true, Foreground: "vlc.exe"}, false, ""); v.game {
		t.Fatal("video classified as game")
	}
	if !shareCaption("Edge is sharing your screen") || !shareCaption("正在共享屏幕 - 会议") || shareCaption("会议纪要.docx") {
		t.Fatal("sharing hints")
	}
	if p.apply(AutomationPlan{}, ruleInputs{Screens: 2}, false, "").plan.Safe {
		t.Fatal("ordinary dual monitors triggered safe mode")
	}
	if !p.valid() {
		t.Fatal("valid preset blocked")
	}
	p.Desktops["invalid"] = sceneWork
	if p.valid() {
		t.Fatal("invalid desktop accepted")
	}
}
func TestScenesSafetyHoldAndEnergy(t *testing.T) {
	deskSession(t)
	old := sceneRuntime
	defer func() { sceneRuntime = old; sceneEco.Store(old.economy); sceneSuspended.Store(old.suspend) }()
	r := defaultRules()
	r.Smart = scenePolicy{Battery: true, Game: true, Sharing: true}
	if p := sceneResolve(r, ruleInputs{Battery: true}, false, ""); !p.Paused || !sceneEconomyActive() || !sceneSuspendAI() || !productLowEffects() {
		t.Fatal("battery policy", p)
	}
	if p := sceneResolve(r, ruleInputs{Full: true}, false, ""); !p.Paused || !sceneSuspendAI() || sceneEconomyActive() {
		t.Fatal("game policy", p)
	}
	if p := sceneResolve(r, ruleInputs{}, false, ""); p.Paused || sceneSuspendAI() {
		t.Fatal("pause leaked", p)
	}
	if p := sceneResolve(r, ruleInputs{}, true, ""); !p.Safe || sceneRuntime.held == "" {
		t.Fatal("sharing protection", p)
	}
	if p := sceneResolve(r, ruleInputs{}, false, "other"); !p.Safe || !p.Paused {
		t.Fatal("switching focus released live meeting", p)
	}
	scenesStop()
	if sceneRuntime.held != "" || sceneEconomyActive() || sceneSuspendAI() {
		t.Fatal("service stop leaked state")
	}
}
func TestScenesEncryptedSettings(t *testing.T) {
	deskSession(t)
	before := localProtection.Swap(true)
	defer localProtection.Store(before)
	if err := automationInit(appBase); err != nil {
		t.Fatal(err)
	}
	r := defaultRules()
	r.Smart = scenePolicy{Mode: sceneDaily, Desktops: map[string]int{strings.Repeat("f", 32): sceneNight}, Meeting: true, Game: true, Sharing: true}
	r.Art = artOptions{Theme: 3, Seconds: 15, Idle: 8, Film: true, Saver: true, Music: filepath.Join(appBase, "音乐.mp3")}
	if err := storeRules(autoEngine.path, r); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(autoEngine.path)
	if err != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte("音乐")) {
		t.Fatal("unprotected settings", err)
	}
	if err := automationInit(appBase); err != nil || !reflect.DeepEqual(r, autoEngine.rules) {
		t.Fatal(err, autoEngine.rules)
	}
	r.Scenes[0].Dirs = []string{"\\\\server\\share"}
	if err := storeRules(autoEngine.path, r); !errors.Is(err, errLocalOnly) {
		t.Fatal("network dir accepted", err)
	}
	for _, bad := range []artOptions{{Theme: 100}, {Seconds: 4}, {Seconds: 601}, {Idle: -1}, {Idle: 241}, {Music: "\\\\server\\audio.mp3"}, {Music: filepath.Join(appBase, "cmd.exe")}, {Music: filepath.Join(appBase, "evil\".wav")}} {
		if bad.valid() {
			t.Fatal("invalid gallery setting", bad)
		}
	}
}
func TestArtGalleryProgram(t *testing.T) {
	deskSession(t)
	paths := journalFixtures(t, 0)
	old := vaultProtected.Load()
	defer vaultProtected.Store(old)
	vaultProtected.Store(&vaultIndex{paths: map[string]bool{catKey(paths[0]): true}})
	prefs.Excluded = []string{paths[1]}
	prefs.Favorites = []string{paths[2]}
	b := newArtBuilder(activeDirs())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if len(b.collect(ctx, catalogLive.Load()).shots) != 0 {
		t.Fatal("cancelled exhibition")
	}
	p := b.collect(context.Background(), catalogLive.Load())
	if len(p.shots) != 4 || p.count[2] != 1 || len(p.selectTheme(2)) != 1 {
		t.Fatal("missing or exposed photos", p)
	}
	for i, shot := range p.shots {
		if i > 0 && shot.theme < p.shots[i-1].theme || !allowed(shot.path) || shot.meta == "" {
			t.Fatal(shot)
		}
	}
	list, err := saverPlaylist(current)
	if err != nil || len(list.queue) != 4 || !slices.Equal(list.seed, list.queue) {
		t.Fatal(list, err)
	}
	saved := newArtBuilder(activeDirs()).saverProgram(appBase, list.queue)
	if len(saved.shots) != 4 {
		t.Fatal("screen saver", saved)
	}
	q := slices.Clone(paths)
	c := catalogLive.Load()
	c.mu.Lock()
	for i, path := range paths {
		row := c.rows[catKey(path)]
		row.Category = "未分类"
		row.AutoTags = nil
		row.Brightness = .45
		row.Plays = 6
		if i >= 2 {
			row.AutoTags = []string{[]string{"极简", "山川", "夜景", "新图"}[i-2]}
		}
		if i == 5 {
			row.Plays = 0
		}
	}
	c.mu.Unlock()
	before := sceneRuntime.mode
	defer func() { sceneRuntime.mode = before }()
	for i, mode := range []int{sceneWork, sceneNoon, sceneNight, sceneWeekend} {
		sceneRuntime.mode = mode
		if got := sceneOrder(q); len(got) != len(paths) || got[0] != paths[i+2] {
			t.Fatal(mode, got)
		}
	}
	for tag, want := range map[string]int{"春季": 7, "黑白": 10, "城市": 4, "夜景": 6, "海洋": 3, "人像": 5, "暖色": 8, "蓝色": 9} {
		if artSubject(&catalogRow{CatalogItem: CatalogItem{Tags: []string{tag}}}) != want {
			t.Fatal(tag)
		}
	}
	var pool []artShot
	for i := 0; i < 500; i++ {
		pool = artInsert(pool, artShot{rank: i})
	}
	if len(pool) != 48 || pool[0].rank != 499 || pool[47].rank != 452 {
		t.Fatal("unbounded or unsorted pool")
	}
}

func TestArtGalleryThreeScreens(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	paths := journalFixtures(t, 0)
	shots := newArtBuilder(activeDirs()).collect(context.Background(), catalogLive.Load()).shots
	if len(shots) != len(paths) {
		t.Fatal(shots)
	}
	boxes := []rect{{-18000, -18000, -17360, -17640}, {-17360, -18000, -17160, -17700}, {-17160, -18000, -16760, -17700}}
	opts := artOptions{Seconds: 8, Info: true, Dissolve: true, Zoom: true, Film: true}
	if err := artLaunch(shots, opts, boxes, false, false, false); err != nil {
		t.Fatal(err)
	}
	defer closeArtGallery()
	u := artStage
	wait := func() {
		until := time.Now().Add(9 * time.Second)
		for u.task != nil && time.Now().Before(until) {
			if !u.update(time.Now()) {
				t.Fatal("player closed early")
			}
			time.Sleep(time.Millisecond * 5)
		}
		if u.task != nil {
			t.Fatal("round timeout")
		}
	}
	wait()
	if len(u.screens) != 3 {
		t.Fatal("screen count")
	}
	for i, f := range u.screens {
		if f.shot.path != shots[i].path || len(f.pixels) != f.size.w*f.size.h*4 {
			t.Fatal("screen mismatch", i, f.shot)
		}
	}
	h := u.screens[0].hwnd
	// Render only the isolated test window, never the real desktop.
	if dir := os.Getenv("WF_SCENE_CAPTURE"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		before := mainWindow
		defer func() { mainWindow = before }()
		mainWindow = h
		user.NewProc("ShowWindow").Call(h, 4)
		capturePlayer(t, filepath.Join(dir, "exhibit.png"), 640, 360)
		mainWindow = before
	}
	send(h, 0x100, 32, 0)
	if u.pause.IsZero() {
		t.Fatal("pause ignored")
	}
	send(h, 0x100, 39, 0)
	wait()
	if u.screens[0].shot.path != shots[3].path || u.screens[0].previous != nil {
		t.Fatal("asynchronous next")
	}
	send(h, 0x100, 37, 0)
	wait()
	if u.screens[0].shot.path != shots[0].path {
		t.Fatal("previous")
	}
	send(h, 0x100, 'I', 0)
	if u.opts.Info {
		t.Fatal("info toggle")
	}
	send(h, 0x100, 32, 0)
	if !u.pause.IsZero() {
		t.Fatal("resume")
	}
	plan.Safe = true
	send(h, wmTimer, artTimer, 0)
	if artStage != nil || artGalleryWindow() != 0 {
		t.Fatal("privacy did not close player")
	}
	if artLaunch(shots, opts, boxes, false, false, false) == nil {
		t.Fatal("safety bypass")
	}
	plan.Safe = false
	opts.Mirror = true
	if err := artLaunch(shots, opts, boxes, true, false, false); err != nil {
		t.Fatal(err)
	}
	u = artStage
	wait()
	for _, f := range u.screens {
		if f.shot.path != shots[0].path {
			t.Fatal("mirror")
		}
	}
	send(u.screens[0].hwnd, 0x100, 13, 0)
	if artStage != nil {
		t.Fatal("idle dismissal")
	}
	low := artBudget(rect{0, 0, 3840, 2160}, 3, true)
	if low.w != 960 || low.h != 540 {
		t.Fatal("display budget", low)
	}
}

func TestArtGalleryIdleAndAudio(t *testing.T) {
	deskSession(t)
	oldSession, oldMusic := artSessionLocked, artMCI
	defer func() { artSessionLocked = oldSession; artMCI = oldMusic; services = false }()
	services, catalogReady = true, true
	o := artOptions{Idle: 2, Seconds: 10}
	if !artIdleAllowed(o) || artIdleAllowed(artOptions{}) {
		t.Fatal("idle defaults")
	}
	artSessionLocked = true
	if artIdleAllowed(o) {
		t.Fatal("started on locked screen")
	}
	artSessionLocked = false
	plan.Paused = true
	if artIdleAllowed(o) {
		t.Fatal("ignored pause")
	}
	plan = AutomationPlan{Safe: true}
	if artIdleAllowed(o) {
		t.Fatal("ignored safe mode")
	}
	plan = AutomationPlan{}
	path := filepath.Join(appBase, "静 心.mp3")
	if err := os.WriteFile(path, []byte("stub"), 0600); err != nil {
		t.Fatal(err)
	}
	var commands []string
	artMCI = func(s string) bool { commands = append(commands, s); return true }
	if err := artMusicStart(path); err != nil {
		t.Fatal(err)
	}
	u := &artPlayer{music: true}
	u.togglePause(time.Now())
	u.togglePause(time.Now())
	artStage = u
	artStop()
	want := []string{"open \"" + path + "\" type mpegvideo alias wfart", "play wfart repeat", "pause wfart", "resume wfart", "close wfart"}
	if !slices.Equal(commands, want) {
		t.Fatal(commands)
	}
	commands = nil
	artMCI = func(s string) bool { commands = append(commands, s); return !strings.HasPrefix(s, "play") }
	if artMusicStart(path) == nil || commands[len(commands)-1] != "close wfart" {
		t.Fatal("failed playback leaked audio", commands)
	}
	if err := artMusicStart("https://example.com/music.mp3"); !errors.Is(err, errLocalOnly) {
		t.Fatal("external audio", err)
	}
}

func TestScenesNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	journalFixtures(t, 0)
	if err := automationInit(appBase); err != nil {
		t.Fatal(err)
	}
	displays.desktop = virtualDesktop{strings.Repeat("a", 32), 2, 3}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WFSceneNativeTest"
	if e := register(cls, sceneProc, whiteBrush); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	before := mainWindow
	defer func() { mainWindow = before }()
	for lang := 0; lang < 3; lang++ {
		appearance.Language = lang
		for _, art := range []bool{false, true} {
			h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, sceneW, sceneH, 0, 0)
			if e != nil {
				t.Fatal(e)
			}
			mainWindow = h
			defer user.NewProc("DestroyWindow").Call(h)
			u := setupSceneForm(h, art)
			user.NewProc("ShowWindow").Call(h, 4)
			if !art {
				setSelection(u.controls[sMode], sceneDaily)
				setSelection(u.controls[sDesktop], sceneWork+1)
				for _, id := range []uintptr{sGame, sBattery, sMeeting, sShare, sProject} {
					setTick(u.controls[id], true)
				}
				if e := u.save(); e != nil || autoEngine.rules.Smart.Desktops[u.desktop.id] != sceneWork || deskDialog(u.controls[sMode]) != h {
					t.Fatal("scene controls", e)
				}
			} else {
				until := time.Now().Add(8 * time.Second)
				for time.Now().Before(until) {
					u.poll()
					if u.task == nil && len(u.previews[0].pixels) > 0 && len(u.previews[2].pixels) > 0 {
						break
					}
					time.Sleep(time.Millisecond * 10)
				}
				if len(u.program.shots) != 6 || len(u.previews[2].pixels) == 0 || deskDialog(u.controls[aTheme]) != h {
					t.Fatal("gallery preview", u.note)
				}
				setText(u.controls[aIdle], "7")
				setTick(u.controls[aFilm], true)
				if e := u.save(); e != nil || autoEngine.rules.Art.Idle != 7 || !autoEngine.rules.Art.Film || autoEngine.rules.Smart.Mode != sceneDaily {
					t.Fatal("settings merge", e)
				}
			}
			if dir := os.Getenv("WF_SCENE_CAPTURE"); dir != "" {
				if e = os.MkdirAll(dir, 0700); e != nil {
					t.Fatal(e)
				}
				name := "scenes"
				if art {
					name = "gallery"
				}
				capturePlayer(t, filepath.Join(dir, name+string(rune('0'+lang))+".png"), sceneW, sceneH)
			}
			user.NewProc("DestroyWindow").Call(h)
			if sceneDialogWindow() != 0 || artGalleryWindow() != 0 {
				t.Fatal("window leaked")
			}
		}
	}
}
