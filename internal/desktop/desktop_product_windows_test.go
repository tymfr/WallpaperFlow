package desktop

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func deskSession(t *testing.T) {
	t.Helper()
	isolatedSession(t)
	policy, due := displayPolicy, displayDue
	before, night := appearance, darkUI
	oldDesk := desk
	priorWarn := loadWarning
	displayPolicy = displayBook{}
	displayDue = map[string]time.Time{}
	appearance = appearanceSettings{Theme: 1}
	darkUI = false
	loadWarning = ""
	t.Cleanup(func() {
		displayPolicy, displayDue = policy, due
		appearance, darkUI = before, night
		desk = oldDesk
		loadWarning = priorWarn
	})
}

func TestProductRecoveryAndReports(t *testing.T) {
	deskSession(t)
	path := dataPath("settings.json")
	if err := current.save(); err != nil {
		t.Fatal(err)
	}
	initial := current.Minutes
	current.Minutes++
	if err := current.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prefs.save(); err != nil {
		t.Fatal(err)
	}
	prefs.Adaptive = true
	if err := prefs.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath("preferences.json"), []byte("oops"), 0600); err != nil {
		t.Fatal(err)
	}
	restored, err := restoreDamaged(appBase)
	if err != nil || len(restored) != 2 {
		t.Fatal(restored, err)
	}
	if cfg, err := readSettings(); err != nil || cfg.Minutes != initial {
		t.Fatal(cfg, err)
	}
	var p preferences
	if err := readJSON("preferences.json", &p); err != nil || !p.Safety {
		t.Fatal(p, err)
	}
	if data, _ := filepath.Glob(path + ".invalid-*"); len(data) != 1 {
		t.Fatal(data)
	}
	logEvent(appBase, "INFO", "session.start")
	logEvent(appBase, "INFO", current.Directories[0])
	if err = os.WriteFile(filepath.Join(appBase, "logs", "events.log"), bytes.Repeat([]byte("z"), logMax+1), 0600); err != nil {
		t.Fatal(err)
	}
	logEvent(appBase, "WARN", "catalog.retry")
	if _, err = os.Stat(filepath.Join(appBase, "logs", "events.log.1")); err != nil {
		t.Fatal(err)
	}
	path, err = exportDiagnostics(appBase)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var report, events bool
	for _, f := range z.File {
		rd, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, e := io.ReadAll(rd)
		rd.Close()
		if e != nil || bytes.Contains(b, []byte(appBase)) || bytes.Contains(b, []byte(current.Directories[0])) || bytes.Contains(b, []byte("zzzzzzzz")) {
			t.Fatal("unexpected sensitive data", e)
		}
		switch f.Name {
		case "summary.json":
			report = json.Valid(b)
		case "events.log":
			events = bytes.Contains(b, []byte("catalog.retry"))
		}
	}
	if !report || !events {
		t.Fatal("missing diagnostics")
	}
}

func TestProfileSyncConflict(t *testing.T) {
	deskSession(t)
	dir := t.TempDir()
	b := makeBackup()
	if err := shareProfile(dir, "", b); err != nil {
		t.Fatal(err)
	}
	v, err := publishedProfile(dir)
	if err != nil || len(v.Digest) != 64 {
		t.Fatal(v, err)
	}
	b.Settings.Minutes++
	if err := shareProfile(dir, "", b); err == nil {
		t.Fatal("accepted stale writer")
	}
	if err := shareProfile(dir, v.Digest, b); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "WallpaperFlow-profile.previous.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(profilePath(dir), []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := publishedProfile(dir); err == nil {
		t.Fatal("invalid profile")
	}
}
func TestDeviceLibrariesAndPeriods(t *testing.T) {
	deskSession(t)
	a, b := t.TempDir(), t.TempDir()
	a1 := curationFixture(t, a, "a1.png", 1)
	a2 := curationFixture(t, a, "a2.png", 2)
	b1 := curationFixture(t, b, "b1.png", 3)
	b2 := curationFixture(t, b, "b2.png", 4)
	displayPolicy = displayBook{Devices: map[string]displayRule{"screenA": {a, 2}, "screenB": {b, 7}}}
	if len(activeDirs()) != len(current.Directories)+2 {
		t.Fatal(activeDirs())
	}
	p := &playlist{dirs: activeDirs(), queue: []string{b1, a1, b2, a2}}
	set, err := p.selectSet(2, nil)
	if err != nil || !slices.Equal(set, photoSet{a1, b1}) {
		t.Fatal(set, err)
	}
	p.shown = set
	wall = p
	if periods := perScreenPeriods(); periods["screenA"] != 2*time.Minute || periods["screenB"] != 7*time.Minute {
		t.Fatal(periods)
	}
	displays.screens[0], displays.screens[1] = displays.screens[1], displays.screens[0]
	if !slices.Equal(slotDirectory(0), []string{b}) {
		t.Fatal("device identity lost on reordering")
	}
	displays.screens[0], displays.screens[1] = displays.screens[1], displays.screens[0]
	plan.Dirs = []string{a}
	if !slices.Equal(activeDirs(), plan.Dirs) || perScreenPeriods() != nil {
		t.Fatal("scene override lost")
	}
	plan = AutomationPlan{}
	first := CatalogItem{Dominant: "#294548", Tags: []string{"山川"}}
	same := CatalogItem{Dominant: "#294549", Tags: []string{"山川"}, Width: 1600, Height: 1000}
	other := CatalogItem{Dominant: "#FFFFFF", Tags: []string{"建筑"}, Width: 900, Height: 1600}
	for _, mode := range []int{1, 2, 3} {
		if linkScore(mode, displays.screens[0], first, same) <= linkScore(mode, displays.screens[0], first, other) {
			t.Fatal(mode)
		}
	}
}
func TestPanoramaPhysicalLayout(t *testing.T) {
	dir := renderTestSetup(t)
	screens := []monitor{{"a", rect{-160, 0, 0, 90}}, {"b", rect{0, -10, 160, 80}}}
	all, err := monitorUnion(screens)
	if err != nil || all != (rect{-160, -10, 160, 90}) {
		t.Fatal(all, err)
	}
	crop := renderBox{5, 10, 640, 200}
	a := panoramaBox(all, screens[0].bounds, crop)
	b := panoramaBox(all, screens[1].bounds, crop)
	if a.x+a.w != b.x || a.y != b.y+20 {
		t.Fatal(a, b)
	}
	file := curationFixture(t, dir, "panorama.png", 1)
	var parts []string
	err = renderApply(screens, photoSet{file}, RenderOptions{Mode: "panorama"}, func(_ []monitor, files []string) error { parts = slices.Clone(files); return nil })
	if err != nil || len(parts) != 2 || parts[0] == parts[1] {
		t.Fatal(parts, err)
	}
	left, right := renderRead(t, parts[0]), renderRead(t, parts[1])
	if left.Bounds().Dx() != 160 || right.Bounds().Dy() != 90 {
		t.Fatal("wrong panorama size")
	}
	l, _, _, _ := left.At(159, 15).RGBA()
	r, _, _, _ := right.At(0, 25).RGBA()
	if max(l, r)-min(l, r) > 8*257 {
		t.Fatal("discontinuity at seam", l, r)
	}
}

func TestOverviewScoreLayout(t *testing.T) {
	deskSession(t)
	old := flow
	defer func() { flow = old }()
	flow = flowView{pair: true}
	displays.screens = make([]monitor, 6)
	for _, n := range []int{2, 3, 5, 6} {
		displays.screens = displays.screens[:n]
		desk.offset = (n - 1) / 3 * 3
		desk.selected = n - 1
		for i, r := range flowPanels() {
			b := overviewScoreBounds(r)
			if flowPanelIndex(i) != desk.offset+i || b.Left < r.Left || b.Right > r.Right || b.Top < r.Top || b.Bottom > r.Bottom ||
				(b.Left < r.Left+119 && b.Top < r.Top+46) || (b.Right > 836 && b.Top < 121) {
				t.Fatal("score overlaps controls", n, i, b)
			}
		}
	}
}

func TestDeskNativeIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const class = "WallpaperFlowDeskTest"
	if err := register(class, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(h, msg, w, l)
	}, 0); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	old := mainWindow
	var err error
	mainWindow, err = createWindow(0x08000080, class, title, wsPopup|0x02000000, -18000, -18000, panelW, panelH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	initStyle()
	defer func() { user.NewProc("DestroyWindow").Call(mainWindow); mainWindow = old; freeStyle() }()
	root := filepath.Join(t.TempDir(), "风光精选")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	current.Directories = []string{root}
	folders = current.Directories
	if err := renderInit(appBase); err != nil {
		t.Fatal(err)
	}
	defer renderStop()
	var paths photoSet
	for n, name := range []string{"星河入梦", "日照金山", "林深见雾", "暮色来信", "月下潮汐", "琥珀沙丘"} {
		if dir := os.Getenv("WF7_FIXTURES"); dir != "" {
			data, e := os.ReadFile(filepath.Join(dir, "wf"+strconv.Itoa(n)+".jpg"))
			if e != nil {
				t.Fatal(e)
			}
			file := filepath.Join(root, name+".jpg")
			if e = os.WriteFile(file, data, 0600); e != nil {
				t.Fatal(e)
			}
			paths = append(paths, file)
			continue
		}
		file := filepath.Join(root, name+".png")
		im := sampleScenery(704, 396, n)
		f, e := os.Create(file)
		if e != nil {
			t.Fatal(e)
		}
		if err = png.Encode(f, im); err != nil {
			t.Fatal(err)
		}
		if err = f.Close(); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, file)
	}
	if err = catalogStart(appBase, current.Directories); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catTestWait(t, 12, func(items []CatalogItem) bool {
		return len(items) == len(paths) && !slices.ContainsFunc(items, func(c CatalogItem) bool { return c.Thumb == "" })
	})
	catalogReady = true
	displays.screens = []monitor{{"left", rect{0, 0, 1920, 1080}}, {"right", rect{1920, -360, 4480, 1080}}}
	wall = &playlist{dirs: current.Directories, shown: photoSet{paths[0], paths[1]}, last: paths[0], history: []photoSet{{paths[5], paths[0]}}}
	for i := 1; i <= 5; i++ {
		step := photoSet{paths[i], paths[(i+1)%6]}
		if i == 1 {
			wall.pending = step
		} else {
			wall.future = append(wall.future, step)
		}
	}
	prefs.Favorites = []string{paths[4]}
	status = desktopLabel() + "    ·    " + tr("正在轮换")
	now := time.Now()
	start, end := rotationStart, nextChange
	defer func() { rotationStart, nextChange = start, end }()
	rotationStart, nextChange = now.Add(-time.Minute), now.Add(4*time.Minute)
	buildControls()
	syncControls()
	user.NewProc("ShowWindow").Call(mainWindow, 4)
	visible := func(h uintptr) bool { x, _, _ := user.NewProc("IsWindowVisible").Call(h); return x != 0 }
	capture := func(name string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for {
			user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x181)
			ready := func(p deskPreview) bool { return p.file != "" && len(p.pixels) > 0 && len(p.old) == 0 }
			if glass.visible() && glass.from == nil && ready(desk.previews[0]) && (!flow.pair || ready(desk.previews[1])) && !slices.ContainsFunc(flow.queue[:], func(p deskPreview) bool { return !ready(p) }) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("incomplete photo cache %v %v %v", desk.previews[0].file, flow.labels, flow.queue[0].failed)
			}
			time.Sleep(20 * time.Millisecond)
		}

		if name != "" && os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
			user.NewProc("SetFocus").Call(0)
			capturePlayer(t, name, panelW, panelH)
		}
	}
	if !visible(desk.cards[0]) || !visible(desk.cards[1]) || visible(desk.cards[2]) || visible(folderList) {
		t.Fatal("wrong overview controls")
	}
	click := func(id uintptr) { send(controlID(id), 0xf5, 0, 0) }
	click(idFlowTheme)
	if !darkUI {
		t.Fatal("dark theme button")
	}
	capture("overview-dark.png")
	if glass.key.file != paths[0] {
		t.Fatal("wrong backdrop on first display")
	}
	night := bytes.Clone(glass.frame)
	if flow.labels[0] != paths[1] || flow.labels[4] != paths[5] {
		t.Fatal("wrong preview order", flow.labels)
	}
	click(idFlowPair)
	if len(flowPanels()) != 2 {
		t.Fatal("multi monitor overview")
	}
	// Simulate two different indexed AI results and verify the actual
	// offscreen window, including the unselected display.
	cat := catalogLive.Load()
	cat.mu.Lock()
	for i, v := range []int{98, 80} {
		cat.rows[catKey(paths[i])].AI = &aiMarks{Version: aiVersion, Aesthetic: v, Technical: v, Fit: v, Composition: v, Color: v, Clean: v}
	}
	cat.mu.Unlock()
	capture("overview-pair.png")
	assertPair := func() {
		t.Helper()
		var sample func(x, y int32) (uint32, uint32, uint32)
		// Server sessions may provide an empty PrintWindow surface. Inspect
		// the real GDI painter in a memory DC on these workers.
		if os.Getenv("GITHUB_ACTIONS") == "true" {
			screen, _, _ := user.NewProc("GetDC").Call(0)
			defer user.NewProc("ReleaseDC").Call(0, screen)
			mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(screen)
			defer gdi.NewProc("DeleteDC").Call(mem)
			bitmap, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(screen, panelW, panelH)
			defer gdi.NewProc("DeleteObject").Call(bitmap)
			old, _, _ := gdi.NewProc("SelectObject").Call(mem, bitmap)
			defer gdi.NewProc("SelectObject").Call(mem, old)
			paintOverview(mem)
			get := gdi.NewProc("GetPixel")
			sample = func(x, y int32) (uint32, uint32, uint32) {
				c, _, _ := get.Call(mem, uintptr(x), uintptr(y))
				if uint32(c) == 0xffffffff {
					t.Fatal("GDI readback failed")
				}
				return uint32(c&255) * 257, uint32(c>>8&255) * 257, uint32(c>>16&255) * 257
			}
		} else {
			name := filepath.Join(t.TempDir(), "pair.png")
			capturePlayer(t, name, panelW, panelH)
			img := renderRead(t, name)
			sample = func(x, y int32) (uint32, uint32, uint32) { r, g, b, _ := img.At(int(x), int(y)).RGBA(); return r, g, b }
		}
		for i, r := range flowPanels() {
			b := overviewScoreBounds(r)
			gold, teal := 0, 0
			for y := b.Top + 4; y < b.Bottom-4; y++ {
				for x := b.Left + 16; x < b.Right-16; x++ {
					red, green, blue := sample(x, y)
					if green > 150*257 && red > blue+40*257 {
						gold++
					}
					if green > 150*257 && blue > red+40*257 {
						teal++
					}
				}
			}
			if i == 0 && gold < 10 || i == 1 && teal < 10 {
				t.Fatalf("panel %d missing score, gold=%d teal=%d", i, gold, teal)
			}
		}
	}
	assertPair()
	send(mainWindow, 0x201, 1, 750|200<<16)
	if desk.selected != 1 || !flow.pair {
		t.Fatal("click the second monitor while comparing")
	}
	capture("")
	assertPair()
	if glass.key.file != paths[1] || bytes.Equal(night, glass.frame) {
		t.Fatal("pair mode ignored the selected monitor")
	}
	func() {
		defer photoStudioPrivate()
		click(idHomeExif)
		if photoStudio == nil || photoStudio.tab != idPhotoData || photoStudio.shot.path != paths[1] {
			t.Fatal("EXIF opened for wrong screen")
		}
	}()
	send(mainWindow, 0x201, 1, 350|200<<16)
	if desk.selected != 0 {
		t.Fatal("comparison lost its target")
	}
	click(idFlowFocus)
	if !flow.focus || visible(startBtn) || !visible(controlID(idFlowFocus)) {
		t.Fatal("invalid focus view")
	}
	send(mainWindow, wmCommand, 2, 0)
	if flow.focus || !visible(startBtn) {
		t.Fatal("Esc did not restore controls")
	}
	for _, id := range []uintptr{idHomeRate, idHomeExif, idPickStar, idFlowFocus} {
		if !visible(controlID(id)) || flowControlRect(controlID(id)).Right > flowPanels()[0].Right {
			t.Fatal("tool misplaced after Esc", id)
		}
	}
	click(idFlowTheme)
	click(idDeskScreen + 1)
	if flow.pair || darkUI {
		t.Fatal("screen tab failed to exit side-by-side")
	}
	capture("overview.png")
	if glass.key.file != paths[1] || glass.key.dark {
		t.Fatal("stale theme or screen")
	}
	appearance.NoBackdrop = true
	user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x181)
	if glass.frame != nil || len(desk.previews[0].pixels) == 0 {
		t.Fatal("disable wallpaper background should preserve preview")
	}
	appearance.NoBackdrop = false
	capture("")
	if flow.labels[0] != paths[2] {
		t.Fatal("queue did not follow screen")
	}
	click(idFlowLock)
	if !flowLocked() || flowUpcoming() != nil {
		t.Fatal("lock did not follow screen")
	}
	click(idFlowLock)
	if flowLocked() {
		t.Fatal("screen did not unlock")
	}
	click(idDeskScreen)
	capture("")
	expected := flow.labels[3]
	paused = true
	click(idFlowTile + 3)
	if wall.shown[0] != expected || !paused {
		t.Fatal("thumbnail click did not play the indicated picture")
	}
	click(idDeskScreen + 1)
	click(idDeskScreen)
	capture("")
	if desk.previews[0].file != expected {
		t.Fatal("stale hero after quick navigation")
	}

	send(controlID(idLayout), 0xf5, 0, 0)
	if !visible(folderList) || visible(startBtn) {
		t.Fatal("settings navigation")
	}
	for i, item := range settingsButtons {
		h := controlID(settingsButton + uintptr(i))
		if !visible(h) || editText(h) != tr(item.label) {
			t.Fatal("settings link", item)
		}
		if item.id == idLANShare {
			send(h, 0xf5, 0, 0)
			if lanForm.h == 0 || lanForm.auto == 0 {
				t.Fatal("LAN sharing unavailable from Settings")
			}
			send(lanForm.h, wmClose, 0, 0)
		}
		if item.id == hubSettings {
			send(h, 0xf5, 0, 0)
			if hub.window == 0 || hub.page != hubSettings {
				t.Fatal("data settings")
			}
			for _, id := range []uintptr{hubExport, hubRestore, hubPortable, hubReport} {
				b, _, _ := user.NewProc("GetDlgItem").Call(hub.window, id)
				if b == 0 {
					t.Fatal("data command missing", id)
				}
			}
			send(hub.window, wmClose, 0, 0)
		}
	}
	if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
		// Use only public illustrative paths for the documentation.
		folders = []string{`D:\照片\风光精选`, `D:\照片\自然光影`}
		refillFolders(0)
		status = "选择图片目录后，保存设置即可开始。"
		user.NewProc("SetFocus").Call(0)
		capturePlayer(t, "panel.png", panelW, panelH)
		folders = current.Directories
		refillFolders(0)
	}
	if s, e := welcomeSettings([]string{root}, "7", true, false); e != nil || s.Minutes != 7 || s.Mirror || !s.SharedDesktops {
		t.Fatal(s, e)
	}
	if _, e := welcomeSettings([]string{root}, "0", true, false); e == nil {
		t.Fatal("accepted invalid interval")
	}
	send(controlID(idOverview), 0xf5, 0, 0)
	send(desk.cards[1], 0xf5, 0, 0)
	if desk.selected != 1 {
		t.Fatal("monitor selection failed")
	}
	appearance.Theme = 2
	repaintTheme()
	if !darkUI || themeColor(white) == white {
		t.Fatal("dark mode")
	}
	appearance.Language = 2
	if tr("桌面总览") != "Overview" {
		t.Fatal("English")
	}
	appearance.Language = 1
	if !strings.Contains(tr("图片甄选"), "圖") {
		t.Fatal("Traditional Chinese")
	}
	appearance.Language = 0
	// A missing image should settle into an error state, not a perpetual timer.
	wall.shown[1] = filepath.Join(root, "missing.jpg")
	deadline := time.Now().Add(4 * time.Second)
	for !desk.previews[0].failed {
		user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x181)
		if time.Now().After(deadline) {
			t.Fatal("missing photo did not settle")
		}
		time.Sleep(15 * time.Millisecond)
	}
	if glass.frame != nil || flowFrame(&desk.previews[0]) != nil {
		t.Fatal("stale photo visible on failure")
	}
	wall.shown[1] = paths[3]
	click(idFlowFocus)
	user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x181)
	prefs.Safety = true
	closePrivateViews()
	syncControls()
	if glass.frame != nil || glass.from != nil || glass.source != nil || veil.pixels != nil || flowAccent() != flowColors[0] || flow.focus {
		t.Fatal("privacy tint")
	}
	for i, p := range flow.queue {
		if p.file != "" || p.pixels != nil || p.old != nil || p.ready != nil || flow.labels[i] != "" || editText(controlID(idFlowTile+uintptr(i))) != tr("等待壁纸") {
			t.Fatal("queue leaked", i)
		}
	}
	for _, p := range desk.previews {
		if len(p.pixels) > 0 || len(p.mist) > 0 {
			t.Fatal("preview remains after safety mode")
		}
	}
}
