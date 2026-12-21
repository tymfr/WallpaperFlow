package desktop

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"testing"
	"time"
)

func isolatedSession(t *testing.T) {
	t.Helper()
	private := aiPrivate.Swap(false)
	t.Cleanup(func() { aiPrivate.Store(private) })
	oldPrefs, oldPlan, oldCurrent, oldWall, oldPaused, oldBase := prefs, plan, current, wall, paused, appBase
	oldDisplays, oldServices, oldCatalog, oldStatus, oldFolders := displays, services, catalogReady, status, folders
	oldApply, oldSafe, oldMini, oldEngine := applyGroup, applySafetyGroup, mini.last, autoEngine
	oldRestore, oldOnly, oldPause := restoreMini, configOnly, wasPaused
	// A saved theme can start playback even when services were never started.
	// Keep its per-screen filters and counts local to this test session.
	oldPlayback, oldAlbum := playbackAlbum, activeAlbum
	oldCounts, oldShared := sourceCounts, sharedFolderFiles
	albumPlaybackStop()
	activeAlbum, sharedFolderFiles = album{}, 0
	t.Cleanup(func() {
		if services {
			shutdownServices()
		}
		playbackAlbum, activeAlbum = oldPlayback, oldAlbum
		sourceCounts, sharedFolderFiles = oldCounts, oldShared
		prefs, plan, current, wall, paused, appBase = oldPrefs, oldPlan, oldCurrent, oldWall, oldPaused, oldBase
		displays, services, catalogReady, status, folders = oldDisplays, oldServices, oldCatalog, oldStatus, oldFolders
		applyGroup, applySafetyGroup, mini.last, autoEngine = oldApply, oldSafe, oldMini, oldEngine
		restoreMini, configOnly, wasPaused = oldRestore, oldOnly, oldPause
		known = nil
		catalogVersion = 0
		safetyError = nil
	})
	appBase = t.TempDir()
	t.Setenv("LOCALAPPDATA", appBase)
	current = photoLibrary(t, 12)
	folders = current.Directories
	prefs, plan = preferences{}, AutomationPlan{}
	wall = nil
	paused = false
	services = false
	catalogReady = false
	displays.screens = []monitor{{"screenA", rect{0, 0, 480, 300}}, {"screenB", rect{480, 0, 900, 300}}}
	displays.desktop = virtualDesktop{"deskA", 1, 2}
	displays.saved = map[string]*playlist{}
	applyGroup = func(monitors []monitor, paths []string) error { return nil }
	applySafetyGroup = applyGroup
}
func TestLockedDisplayAndSingleChange(t *testing.T) {
	isolatedSession(t)
	p, err := newPlaylist(current)
	if err != nil {
		t.Fatal(err)
	}
	show := func(photoSet) error { return nil }
	step := func(back bool) photoSet {
		paths, err := p.visit(back, false, 3, show)
		if err != nil {
			t.Fatal(err)
		}
		if len(uniquePaths(paths)) != 3 {
			t.Fatal("duplicate after lock", paths)
		}
		return paths
	}
	step(false)
	a := step(false)
	if err = p.lock(1); err != nil {
		t.Fatal(err)
	}
	peek, err := p.visit(false, true, 3, show)
	if err != nil || peek[1] != a[1] {
		t.Fatal(peek, err)
	}
	b := step(false)
	if !slices.Equal(b, peek) || b[1] != a[1] {
		t.Fatal("locked image or preview changed")
	}
	if err = p.single(1, "", show); err == nil {
		t.Fatal("replaced locked display")
	}
	if err = p.single(2, "", show); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.shown[:2], b[:2]) || p.shown[2] == b[2] {
		t.Fatal("other screens changed")
	}
	if !slices.Equal(step(true), b) {
		t.Fatal("single monitor back")
	}
	for range 30 {
		if step(false)[1] != a[1] {
			t.Fatal("forgot lock")
		}
	}
	if err = p.lock(1); err != nil {
		t.Fatal(err)
	}
	if step(false)[1] == a[1] {
		t.Fatal("could not unlock")
	}
	q := playlist{dirs: current.Directories, shown: a, pending: b, queue: []string{a[0]}}
	before := slices.Clone(q.queue)
	if err = q.single(0, "", func(photoSet) error { return os.ErrPermission }); !errors.Is(err, os.ErrPermission) || !slices.Equal(before, q.queue) || !slices.Equal(q.pending, b) {
		t.Fatal("failed switch consumed queue")
	}
}

func TestFavoriteExclusionAndNoDeletion(t *testing.T) {
	isolatedSession(t)
	paths, _ := collectPhotos(current.Directories)
	orig, _ := os.ReadFile(paths[0])
	wall = &playlist{dirs: current.Directories, shown: paths[:2], pending: paths[2:4], history: []photoSet{{paths[0], paths[4]}}, forward: []photoSet{{paths[5], paths[0]}}}
	if err := markFavorite(paths[0]); err != nil {
		t.Fatal(err)
	}
	if err := markFavorite(paths[1]); err != nil {
		t.Fatal(err)
	}
	if err := markFavorite(paths[2]); err != nil {
		t.Fatal(err)
	}
	prefs.FavoritesOnly = true
	selected, err := queueFor(current.Directories, "")
	if err != nil || len(selected) != 3 {
		t.Fatal(selected, err)
	}
	if err := excludePhoto(paths[0]); err != nil {
		t.Fatal(err)
	}
	if wall.shown[0] == paths[0] || wall.shown[1] != paths[1] || len(wall.history) != 0 || len(wall.forward) != 0 {
		t.Fatal("exclusion did not prune queue")
	}
	if canGoBack() {
		t.Fatal("excluded photo in history")
	}
	if err := readJSON("preferences.json", &prefs); err != nil || allowed(paths[0]) {
		t.Fatal(err)
	}
	if err := excludePhoto(paths[0]); err != nil {
		t.Fatal(err)
	}
	prefs.FavoritesOnly = false
	if !allowed(paths[0]) {
		t.Fatal("unexclude")
	}
	after, err := os.ReadFile(paths[0])
	if err != nil || !bytes.Equal(orig, after) {
		t.Fatal("original changed")
	}
}

func TestSessionPersistenceAndRecovery(t *testing.T) {
	isolatedSession(t)
	paths, _ := collectPhotos(current.Directories)
	wall = &playlist{dirs: current.Directories, shown: paths[:2], pending: paths[2:4], queue: paths[4:6], history: []photoSet{paths[6:8]}, forward: []photoSet{paths[8:10]}, locks: map[int]string{1: paths[1]}}
	displays.saved["deskB"] = &playlist{dirs: current.Directories, shown: paths[10:12]}
	mini.last = rect{110, 45, 354, 111}
	paused = true
	s := stateSnapshot()
	if err := atomicJSON(dataPath("playback.json"), s); err != nil {
		t.Fatal(err)
	}
	wall = nil
	mini.last = rect{}
	var snap playbackState
	if err := readJSON("playback.json", &snap); err != nil {
		t.Fatal(err)
	}
	restoreSession(snap)
	if !paused || mini.last.Left != 110 || wall.locks[1] != paths[1] || !slices.Equal(wall.pending, paths[2:4]) || !slices.Equal(wall.queue, paths[4:6]) || len(wall.history) != 1 || len(wall.forward) != 1 || !slices.Equal(displays.saved["deskB"].shown, paths[10:12]) {
		t.Fatalf("incomplete restore: %+v", wall)
	}
	prefs.Excluded = []string{paths[1]}
	if m := snap.playlists(current.Directories, 2); len(m["deskA"].shown) > 0 {
		t.Fatal("excluded wallpaper restored")
	}
	displays.screens[0].id = "third"
	if len(snap.playlists(current.Directories, 2)) != 0 {
		t.Fatal("reused stale monitor order")
	}
	if err := os.WriteFile(dataPath("playback.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if readJSON("playback.json", &snap) == nil {
		t.Fatal("corrupt state accepted")
	}
}

func TestBackupRoundTrip(t *testing.T) {
	isolatedSession(t)
	prefs = preferences{Light: true, Fit: "smart", Brightness: 85, Opacity: 70, PlayerSize: 80}
	if err := atomicJSON(dataPath("rules.json"), defaultRules()); err != nil {
		t.Fatal(err)
	}
	b := makeBackup()
	dir := t.TempDir()
	if err := b.write(dir); err != nil {
		t.Fatal(err)
	}
	appBase = dir
	s, err := readSettings()
	if err != nil || !reflect.DeepEqual(s, current) {
		t.Fatal(s, err)
	}
	var got preferences
	if err := readJSON("preferences.json", &got); err != nil || !reflect.DeepEqual(prefs, got) {
		t.Fatal(got, err)
	}
	b.Version = 99
	if err := b.write(dir); err == nil {
		t.Fatal("invalid backup accepted")
	}
}

// Verify real windows, SQLite, image encoding, filters and restart without
// writing to the host desktop, starting a global hook, or sending keystrokes.
func TestProductIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	for i, path := range mustPhotos(t) {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err = png.Encode(f, sampleScenery(260+i*6, 148+i*3, i)); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	var calls []photoSet
	applyGroup = func(_ []monitor, paths []string) error {
		for _, path := range paths {
			if _, err := os.Stat(path); err != nil {
				return err
			}
		}
		calls = append(calls, slices.Clone(paths))
		return nil
	}
	applySafetyGroup = applyGroup
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const testClass = "PhotoRotatorIntegration"
	if err := register(testClass, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(h, msg, w, l)
	}, 0); err != nil {
		t.Fatal(err)
	}
	var err error
	mainWindow, err = createWindow(0x80, testClass, title, wsPopup, -18000, -18000, panelW, panelH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	initStyle()
	defer freeStyle()
	defer func() { shutdownServices(); user.NewProc("DestroyWindow").Call(mainWindow); mainWindow = 0 }()
	buildControls()
	displays.desktop = readDesktop()
	startServices("settings")
	if !catalogReady || renderer == nil {
		t.Fatal(loadWarning)
	}
	if err = command(idStart); err != nil {
		t.Fatal(err)
	}
	if len(calls) == 0 || len(calls[0]) != 2 {
		t.Fatal("expected multi display playback")
	}
	until := time.Now().Add(10 * time.Second)
	for time.Now().Before(until) {
		items := catalogItems()
		if len(items) == 12 && items[11].Thumb != "" {
			break
		}
		time.Sleep(35 * time.Millisecond)
	}
	if len(catalogItems()) != 12 {
		t.Fatal(catalogProgress())
	}
	syncCatalog()
	first := slices.Clone(wall.shown)
	if err = command(screenBase + screenLock); err != nil {
		t.Fatal(err)
	}
	if err = command(screenBase + screenStar); err != nil {
		t.Fatal(err)
	}
	if err = command(screenBase + 10 + screenNext); err != nil {
		t.Fatal(err)
	}
	if wall.shown[0] != first[0] || wall.shown[1] == first[1] {
		t.Fatal("single display switch", first, wall.shown, wall.locks)
	}
	second := slices.Clone(wall.shown)
	if err = preparePeek(); err != nil {
		t.Fatal(err)
	}
	if err = toggleSafety(); err != nil {
		t.Fatal(err)
	}
	if peek.hwnd != 0 || !privateMode() || rotating() || len(calls[len(calls)-1]) != 1 {
		t.Fatal("privacy guard")
	}
	n := len(calls)
	if err = command(idNext); err != nil || len(calls) != n {
		t.Fatal("safety bypass")
	}
	if err = toggleSafety(); err != nil || !slices.Equal(calls[len(calls)-1], second) {
		t.Fatal("restore after safety", err)
	}
	updatePlan(AutomationPlan{Safe: true, Mirror: true, Paused: true, Name: "会议"})
	if !privateMode() || len(wall.shown) != 2 {
		t.Fatal("meeting changed normal queue")
	}
	updatePlan(AutomationPlan{})
	if !slices.Equal(calls[len(calls)-1], second) || wall.locks[0] != first[0] {
		t.Fatal("lost lock after meeting")
	}
	updatePlan(AutomationPlan{Paused: true})
	if rotating() {
		t.Fatal("pause")
	}
	updatePlan(AutomationPlan{})
	if !rotating() {
		t.Fatal("resume")
	}
	testForms(t)
	checkpoint()
	shutdownServices()
	wall = nil
	startServices("startup")
	if err = startPlayback("startup"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(second, wall.shown) || wall.locks[0] != first[0] || !canGoBack() || !slices.Contains(prefs.Favorites, first[0]) {
		t.Fatal("restart lost state")
	}
}

func mustPhotos(t *testing.T) []string {
	t.Helper()
	paths, err := collectPhotos(current.Directories)
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func testForms(t *testing.T) {
	t.Helper()
	for _, spec := range []struct {
		name  string
		w, h  int
		proc  func(uintptr, uint32, uintptr, uintptr) uintptr
		setup func(uintptr)
	}{
		{"gallery", galleryWidth, galleryHeight, galleryProc, setupGallery},
		{"options", 638, 580, optionsProc, setupOptions},
	} {
		class := "PhotoRotatorTest" + spec.name
		if err := register(class, spec.proc, whiteBrush); err != nil {
			t.Fatal(err)
		}
		h, err := createWindow(0x80, class, title, wsPopup|0x02000000, -18000, -18000, int32(spec.w), int32(spec.h), 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		spec.setup(h)
		user.NewProc("ShowWindow").Call(h, 4)
		if spec.name == "gallery" {
			if len(gallery.tiles) != 2 {
				t.Fatal("current picture count", len(gallery.tiles))
			}
			setSelection(gallery.filter, 1)
			galleryReload(true)
			if len(gallery.tiles) == 0 || len(gallery.tiles[0].group) != 2 {
				t.Fatal("history group")
			}
			setSelection(gallery.filter, 2)
			galleryReload(true)
			if len(gallery.tiles) != 12 {
				t.Fatal("catalog count", len(gallery.tiles))
			}
			setText(gallery.tags, "样例, 远山")
			if err := galleryAction(gTag); err != nil {
				t.Fatal(err)
			}
			setText(gallery.query, "远山")
			galleryReload(true)
			if len(gallery.tiles) == 0 {
				t.Fatal("tag search")
			}
			setText(gallery.query, "")
			galleryReload(true)
		}
		if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
			old := mainWindow
			mainWindow = h
			if spec.name == "options" {
				setText(opts.location, "%LOCALAPPDATA%\\PhotoRotator")
			}
			capturePlayer(t, spec.name+".png", spec.w, spec.h)
			mainWindow = old
		}
		user.NewProc("DestroyWindow").Call(h)
	}
}

func TestPathScope(t *testing.T) {
	dir := t.TempDir()
	if pathUnder(filepath.Join(dir, "..", "other.jpg"), []string{dir}) || !pathUnder(filepath.Join(dir, "子目录", "a.jpg"), []string{dir}) {
		t.Fatal("invalid scope")
	}
}

func TestAtomicFailureAndInvalidBackup(t *testing.T) {
	isolatedSession(t)
	if err := current.save(); err != nil {
		t.Fatal(err)
	}
	path, _ := configPath()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if atomicJSON(path, make(chan string)) == nil {
		t.Fatal("accepted nonserializable settings")
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("failed save replaced working config")
	}
	invalid := makeBackup()
	invalid.Settings.Minutes = 0
	file := dataPath("invalid.json")
	if err := atomicJSON(file, invalid); err != nil {
		t.Fatal(err)
	}
	if err = importBackup(file); err == nil {
		t.Fatal("bad backup accepted")
	}
	got, _ := readSettings()
	if !reflect.DeepEqual(got, current) {
		t.Fatal("invalid import affected settings")
	}
}
func TestLockAndSafetyShortcuts(t *testing.T) {
	isolatedSession(t)
	paths := mustPhotos(t)
	current.Mirror = true
	wall = &playlist{shown: paths[:1], dirs: current.Directories}
	displays.saved = nil
	// No global keys are installed. Exercise only the received command handlers.
	if err := safetyCommand(lockKeyID); err != nil || wall.locks[0] != paths[0] {
		t.Fatal(err)
	}
	if err := safetyCommand(safeKeyID); err != nil || !privateMode() {
		t.Fatal(err)
	}
	if err := safetyCommand(safeKeyID); err != nil || !privateMode() {
		t.Fatal("safety is not idempotent")
	}
	if err := safetyCommand(restoreKeyID); err != nil || privateMode() || wall.locks[0] != paths[0] {
		t.Fatal(err)
	}
}
