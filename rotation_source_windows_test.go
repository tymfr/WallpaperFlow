package main

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestSourcePriorityAndPrivacy(t *testing.T) {
	dir, a, b := albumSession(t)
	oldCounts, oldVersion := sourceCounts, catalogVersion
	defer func() { sourceCounts, catalogVersion = oldCounts, oldVersion }()
	playback := album{Name: "封面", Paths: []string{a}}
	setPlaybackAlbum(playback)
	catalogReady, catalogVersion = true, 1
	displayPolicy.Devices = map[string]displayRule{"screenB": {Directory: filepath.Dir(b)}}
	items := []playRef{{a, false}, {b, false}}
	countSourceFiles(items, map[string]bool{a: true, b: true})
	first, second := currentSource(0), currentSource(1)
	if !first.album || first.name != playback.Name || !strings.Contains(first.detail, "1") || second.album || !second.override || second.name != filepath.Base(filepath.Dir(b)) || !strings.Contains(second.detail, "1") {
		t.Fatal(first, second)
	}
	plan.Dirs = []string{dir}
	if src := currentSource(1); !src.override || src.album || src.name != filepath.Base(dir) {
		t.Fatal(src)
	}
	plan = AutomationPlan{}
	prefs.FavoritesOnly = true
	prefs.Favorites = []string{b}
	albumMatchItems([]CatalogItem{{Path: a}, {Path: b}})
	countSourceFiles(items, map[string]bool{a: true, b: true})
	if src := currentSource(0); !src.album || !playbackAlbum.fallback || src.name != filepath.Base(dir) || sourceCounts[""] != 1 || !strings.Contains(src.detail, tr("仅收藏")) {
		t.Fatal(src)
	}
	prefs.Safety = true
	if src := currentSource(0); !src.hidden || src.name != "" || src.dirs != nil || strings.Contains(src.caption(), playback.Name) {
		t.Fatal(src)
	}
	if err := sourceCommand(idSourceAction); err != nil || playbackAlbum.source.Name != playback.Name {
		t.Fatal("privacy mode changed playback")
	}
}

func TestSourceResumeAcrossDesktops(t *testing.T) {
	files := flowFixture(t)
	pick := album{Name: "精选", Paths: files[:4]}
	b := albumBook{Albums: []album{pick}}
	if err := b.play(0); err != nil {
		t.Fatal(err)
	}
	previous := slices.Clone(wall.shown)
	wall.seed = files[:4]
	wall.locks = map[int]string{1: wall.shown[1]}
	other := &playlist{dirs: current.Directories, seed: files[:4], queue: files[:4], pending: files[:2], future: []photoSet{files[:2]}, forward: []photoSet{files[:2]}}
	displays.saved["other"] = other
	paused = true
	if e := sourceCommand(idSourceAction); e != nil {
		t.Fatal(e)
	}
	if !paused || !slices.Equal(wall.shown, previous) || wall.locks[1] != previous[1] {
		t.Fatal("changed pause, wallpaper or lock")
	}
	for _, p := range allLists() {
		if len(p.seed)+len(p.future)+len(p.forward)+len(p.pending)+len(p.queue) != 0 {
			t.Fatal("stale reservations")
		}
		if e := p.ensureQueue(); e != nil || len(p.queue) != len(files) {
			t.Fatal(e, p.queue)
		}
	}
	albumPlaybackStart()
	book, e := loadAlbums()
	if e != nil || book.Playing != "" || albumSharedMode() || len(book.Albums) != 1 || !slices.Equal(book.Albums[0].Paths, pick.Paths) {
		t.Fatal("selection not persisted", book, e)
	}
	if e := changeSource(pick.Name); e != nil || !albumSharedMode() {
		t.Fatal(e)
	}
	if e := changeSource("missing"); e == nil || playbackAlbum.source.Name != pick.Name {
		t.Fatal("stale selection was accepted")
	}
}

func TestSourcePreviewRoundBoundary(t *testing.T) {
	files := flowFixture(t)
	setPlaybackAlbum(album{Name: "十张", Paths: files[:10]})
	for range 20 {
		wall.queue = slices.Clone(files[2:10])
		wall.pending, wall.future = nil, nil
		steps := wall.flowSteps(2)
		unique := map[string]bool{}
		for _, step := range steps {
			for _, p := range step.paths {
				unique[p] = true
			}
		}
		if len(unique) != 10 {
			t.Fatalf("preview reused images while ten were available: %v", steps)
		}
	}
}

func TestSourceNativeSwitch(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	main, prior, book, counts, oldHero := mainWindow, flow, playbackAlbum, sourceCounts, hero
	defer func() { mainWindow, flow, playbackAlbum, sourceCounts, hero = main, prior, book, counts, oldHero }()
	albumPlaybackStop()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const cls = "WallpaperFlowSourceTest"
	if e := register(cls, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(h, msg, w, l)
	}, 0); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, panelW, panelH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	initStyle()
	defer freeStyle()
	defer user.NewProc("DestroyWindow").Call(h)
	if e := renderInit(appBase); e != nil {
		t.Fatal(e)
	}
	defer renderStop()
	root := filepath.Join(t.TempDir(), "桌面")
	if e := os.Mkdir(root, 0700); e != nil {
		t.Fatal(e)
	}
	current.Directories = []string{root}
	folders = current.Directories
	var files []string
	for i, name := range []string{"星河入梦", "日照金山", "林深见雾", "暮色来信", "月下潮汐", "琥珀沙丘"} {
		data, e := welcomeArt.ReadFile(fmt.Sprintf("internal/art/welcome/%d.jpg", i+1))
		if e != nil {
			t.Fatal(e)
		}
		p := filepath.Join(root, name+".jpg")
		if e = os.WriteFile(p, data, 0600); e != nil {
			t.Fatal(e)
		}
		files = append(files, p)
	}
	for i := 0; i < 6; i++ {
		path := filepath.Join(root, fmt.Sprintf("群山%d.png", i))
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, sampleScenery(540, 320, i))
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, path)
	}
	displays.screens = []monitor{{"L", rect{0, 0, 1920, 1080}}, {"R", rect{1920, 0, 3840, 1080}}}
	if e = catalogStart(appBase, current.Directories); e != nil {
		t.Fatal(e)
	}
	defer catalogStop()
	catTestWait(t, 12, func(items []CatalogItem) bool {
		return len(items) == len(files) && !slices.ContainsFunc(items, func(c CatalogItem) bool { return c.Thumb == "" })
	})
	catalogReady = true
	b := albumBook{Albums: []album{{Name: "今日画报 · 封面", Paths: files[:10]}}}
	if e = b.play(0); e != nil {
		t.Fatal(e)
	}
	wall = &playlist{dirs: current.Directories, shown: photoSet{files[0], files[1]}}
	paused = true
	services = true
	defer func() { services = false }()
	syncCatalog()
	buildControls()
	syncControls()
	user.NewProc("ShowWindow").Call(h, 4)
	send(controlID(idFlowPair), 0xf5, 0, 0)
	capture := func(filename string) {
		t.Helper()
		until := time.Now().Add(10 * time.Second)
		for {
			user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
			if len(desk.previews[0].pixels) > 0 && len(desk.previews[1].pixels) > 0 && !slices.ContainsFunc(flow.queue[:], func(p deskPreview) bool { return len(p.pixels) == 0 }) {
				break
			}
			if time.Now().After(until) {
				t.Fatal("missing previews")
			}
			time.Sleep(20 * time.Millisecond)
		}
		if dir := os.Getenv("WF_SOURCE_CAPTURE"); dir != "" {
			capturePlayer(t, filepath.Join(dir, filename), panelW, panelH)
		}
	}
	user.NewProc("SetFocus").Call(0)
	capture("album.png")
	if sourceCounts[""] != 10 || !strings.Contains(currentSource(0).detail, "12") || !strings.Contains(editText(controlID(idRotationSource)), b.Playing) {
		t.Fatal("album scope", sourceCounts, editText(controlID(idRotationSource)))
	}
	send(controlID(idSourceAction), 0xf5, 0, 0)
	capture("folders.png")
	if !paused || sourceCounts[""] != len(files) || albumSharedMode() || !strings.Contains(editText(controlID(idRotationSource)), "桌面") {
		t.Fatal("directory scope", sourceCounts, status)
	}
	if !slices.ContainsFunc(wall.flowSteps(2), func(step flowStep) bool {
		return slices.ContainsFunc(step.paths, func(p string) bool { return slices.Contains(files[10:], p) })
	}) {
		t.Fatal("still restricted to the album")
	}
	for _, lang := range []int{0, 1, 2} {
		appearance.Language = lang
		for _, compact := range []bool{false, true} {
			appearance.CompactRail = compact
			showDeskPage(false)
			a, b := flowControlRect(controlID(idRotationSource)), flowControlRect(controlID(idSourceAction))
			if a.Bottom >= hero.Top || a.Right >= b.Left || b.Right > panelW || a.Left != hero.Left {
				t.Fatal("source bar overlap", a, b)
			}
		}
	}
	showDeskPage(true)
	if layoutSourceVisible(controlID(idSourceAction)) {
		t.Fatal("shortcut visible over settings")
	}
}
func layoutSourceVisible(h uintptr) bool {
	v, _, _ := user.NewProc("IsWindowVisible").Call(h)
	return v != 0
}
