package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestVisual28ThemeCards(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	prev, old, oldGlass := hub, mainWindow, glass
	defer func() { hub, mainWindow, glass = prev, old, oldGlass }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WF28Appearance"
	if err := register(cls, hubProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, e := createWindow(0x08000080, cls, "", wsPopup|0x02000000, -18000, -18000, hubWidth, hubHeight, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupHub(h, idAppearance)
	names := []string{"极夜黑", "月光白", "极光玻璃", "墨韵", "暮色", "随景而变", "极夜黑 Pro", "月光白 Pro", "极光琉璃", "随景变色", "电影模式"}
	if len(visualPresets) != len(names) {
		t.Fatal("unexpected preset count")
	}
	for i, name := range names {
		setSelection(hub.exposure, i%3)
		for j, h := range hub.exposureFields {
			setTick(h, i&(1<<j) == 0)
		}
		id := presetCard + uintptr(i)
		card := hub.presets[i]
		if name != editText(card) {
			t.Fatal(name)
		}
		send(h, wmCommand, id, card)
		if selected(hub.theme) != i || ticked(hub.system) {
			t.Fatal("not selected", name)
		}
		if err := hubSave(); err != nil {
			t.Fatal(err)
		}
		appearance = appearanceSettings{}
		loadAppearance()
		if appearance.ExposureMode != i%3 || appearance.HideExposure != uint8(i) {
			t.Fatal("EXIF selection not persisted", appearance)
		}
		if appearance.Preset != i+1 || appearance.Theme != visualPresets[i].mode || visualPreset().Name != name {
			t.Fatal("lost preset", name, appearance)
		}
		if flowContrast(themeColor(white), themeColor(ink)) < 4.5 || flowContrast(themeColor(white), themeColor(muted)) < 4.5 || flowContrast(flowAccent(), 0x081825) < 4.5 {
			t.Fatal("contrast", name)
		}
		if dir := os.Getenv("WF28_RENDER_TEST"); dir != "" {
			mainWindow = h
			user.NewProc("ShowWindow").Call(h, 4)
			user.NewProc("RedrawWindow").Call(h, 0, 0, 0x181)
			capturePlayer(t, filepath.Join(dir, fmt.Sprintf("theme%d.png", i)), hubWidth, hubHeight)
			mainWindow = old
		}
	}
	for i := range 4 {
		a := appearanceSettings{Theme: i, Minimal: i == 1, PanelRatio: 2, CompactRail: true, NoGlow: true}
		if err := atomicJSON(dataPath("appearance.json"), a); err != nil {
			t.Fatal(err)
		}
		loadAppearance()
		if appearance != a {
			t.Fatal("legacy theme lost", a)
		}
	}
}

func TestVisual28RatedExhibition(t *testing.T) {
	deskSession(t)
	paths := journalFixtures(t, 0)
	cat := catalogLive.Load()
	m := &tasteModel{ratings: map[string]photoRating{}}
	old := activeTaste.Swap(m)
	defer activeTaste.Store(old)
	for i, score := range []int{59, 60, 89, 90, 100} {
		row := cat.rows[catKey(paths[i])]
		m.ratings[row.Digest] = photoRating{Digest: row.Digest, Score: score, Original: 95}
	}
	prefs.Favorites = []string{paths[0]}
	p := newArtBuilder(activeDirs()).collect(context.Background(), cat)
	if p.count[artRated] != 2 || len(p.selectTheme(2)) != 0 || len(p.shots) != 5 {
		t.Fatal("eligibility", p.count)
	}
	shots := p.selectTheme(artRated)
	if len(shots) != 2 || shots[0].path != paths[4] || shots[1].path != paths[3] {
		t.Fatal("personal threshold", shots)
	}
	// Standalone screen savers do not boot the recommendation engine.
	var f tasteFile
	for _, r := range m.ratings {
		f.Ratings = append(f.Ratings, r)
	}
	if err := atomicJSON(dataPath("taste.json"), f); err != nil {
		t.Fatal(err)
	}
	activeTaste.Store(nil)
	standalone := newArtBuilder(activeDirs()).saverProgram(appBase, paths)
	if len(standalone.selectTheme(artRated)) != 2 || len(standalone.shots) != 5 {
		t.Fatal("standalone ratings", standalone.count)
	}
	activeTaste.Store(&tasteModel{ratings: map[string]photoRating{shots[0].digest: {Score: 40}}})
	if len(p.selectTheme(artRated)) != 0 || artPermitted(shots[0], 0) {
		t.Fatal("veto after build")
	}
}

func TestVisual28ArtClock(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	journalFixtures(t, 0)
	shots := newArtBuilder(activeDirs()).collect(context.Background(), catalogLive.Load()).shots
	area := rect{-18000, -18000, -17360, -17640}
	if err := artLaunch(shots, artOptions{Seconds: 10}, []rect{area}, false, false, false); err != nil {
		t.Fatal(err)
	}
	defer closeArtGallery()
	u := artStage
	h := u.screens[0].hwnd
	send(h, 0x100, 'T', 0)
	send(h, 0x100, 'D', 0)
	now := time.Now()
	if !u.opts.Clock || !u.opts.Date || !u.update(now) || u.clockMinute != now.Unix()/60 {
		t.Fatal("clock")
	}
	if !u.update(now.Add(time.Minute)) || u.clockMinute == now.Unix()/60 {
		t.Fatal("clock did not tick")
	}
}
