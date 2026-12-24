package desktop

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestImmersiveTheme(t *testing.T) {
	deskSession(t)
	old := flow
	defer func() { flow = old }()
	flow = flowView{}
	desk.selected = 0
	desk.previews[0].mist = []byte{7, 10, 22, 255}
	appearance.Theme = 3
	updateTheme()
	if !darkUI {
		t.Fatal("night palette")
	}
	desk.previews[0].mist = []byte{211, 236, 225, 255}
	updateTheme()
	if darkUI {
		t.Fatal("day palette")
	}
	if !validConfig("appearance.json", []byte("{\"Theme\":3}")) || validConfig("appearance.json", []byte("{\"Theme\":4}")) {
		t.Fatal("wallpaper theme migration")
	}
	if err := atomicJSON(dataPath("appearance.json"), appearance); err != nil {
		t.Fatal(err)
	}
	appearance.Theme = 0
	loadAppearance()
	if appearance.Theme != 3 {
		t.Fatal("lost wallpaper theme")
	}
	original := performance.Load()
	defer performance.Store(original)
	p := defaultPolicy
	p.LowEffects = true
	performance.Store(&p)
	if flowMotion() {
		t.Fatal("low effects ignored")
	}
}

func journalFixtures(t *testing.T, extra int) []string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "风光精选")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	var photos []string
	for i, name := range []string{"星河入梦", "日照金山", "林深见雾", "暮色来信", "月下潮汐", "琥珀沙丘"} {
		b, e := welcomeArt.ReadFile(fmt.Sprintf("welcome/%d.jpg", i+1))
		if e != nil {
			t.Fatal(e)
		}
		path := filepath.Join(root, name+".jpg")
		if e = os.WriteFile(path, b, 0600); e != nil {
			t.Fatal(e)
		}
		photos = append(photos, path)
	}
	for n := range extra {
		photos = append(photos, catTestPNG(t, root, fmt.Sprintf("extra%03d.png", n), 150, 95, color.RGBA{uint8(n + 18), 140, 170, 255}))
	}
	current.Directories = []string{root}
	if err := catalogStart(appBase, current.Directories); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(catalogStop)
	catalogReady = true
	catTestWait(t, 15, func(items []CatalogItem) bool {
		return len(items) == len(photos) && !slices.ContainsFunc(items, func(c CatalogItem) bool { return c.Thumb == "" })
	})
	return photos
}
func TestJournalIssueHistory(t *testing.T) {
	deskSession(t)
	aiRuntimeStart()
	defer aiRuntimeStop()
	paths := journalFixtures(t, 32)
	at := time.Now()
	c := catalogLive.Load()
	c.mu.Lock()
	row := c.rows[catKey(paths[1])]
	row.Plays = 1
	row.LastPlayed = at.AddDate(0, -2, 0).Unix()
	c.mu.Unlock()
	prefs.Excluded = []string{paths[0]}
	req := journalMakeRequest(at, journalIssue{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := journalCollect(ctx, req); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	issue, err := journalCollect(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range issue.Pages {
		if len(p) == 0 || len(p) > journalLimit || slices.Contains(p, paths[0]) || len(uniquePaths(p)) != len(p) {
			t.Fatal(i, p)
		}
	}
	if len(issue.Pages[jTen]) != 10 || !slices.Equal(issue.Pages[jRediscover], []string{paths[1]}) || slices.Contains(issue.Pages[jDiscover], paths[1]) {
		t.Fatal(issue.Pages)
	}
	fresh, e := journalCollect(context.Background(), journalMakeRequest(at, issue))
	if e != nil || fresh.Edition != 2 || fresh.Pages[0][0] == issue.Pages[0][0] {
		t.Fatal(fresh, e)
	}
	var b journalBook
	for i := 31; i > 0; i-- {
		b.add(journalIssue{Date: at.AddDate(0, 0, -i).Format(time.DateOnly)})
	}
	b.add(issue)
	b.add(fresh)
	if len(b.Issues) != 30 || b.Issues[0].Edition != 2 || b.Issues[1].Date == fresh.Date {
		t.Fatal("history retention")
	}
	prefs.Excluded = append(prefs.Excluded, issue.Pages[jPair][0])
	if n := len(journalPage(issue, jPair)); n != len(issue.Pages[jPair])-2 {
		t.Fatal("split a pair", n)
	}
	prefs.Safety = true
	if journalPage(issue, jTen) != nil {
		t.Fatal("sensitive paths")
	}
}

func TestJournalNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	oldPlayback := playbackAlbum
	defer func() { playbackAlbum = oldPlayback }()
	albumPlaybackStop()
	before, prior, start, end := mainWindow, journal, rotationStart, nextChange
	defer func() { mainWindow, journal, rotationStart, nextChange = before, prior, start, end }()
	aiRuntimeStart()
	defer aiRuntimeStop()
	paths := journalFixtures(t, 0)
	displays.screens = []monitor{{"left", rect{0, 0, 1920, 1080}}, {"right", rect{1920, 0, 3840, 1080}}}
	wall = &playlist{dirs: current.Directories, shown: photoSet{paths[0], paths[1]}, last: paths[0]}
	wall.queue = slices.Clone(paths[1:])
	for i := 1; i <= 5; i++ {
		group := photoSet{paths[i], paths[(i+1)%len(paths)]}
		if i == 1 {
			wall.pending = group
		} else {
			wall.future = append(wall.future, group)
		}
	}
	dest := os.Getenv("WF_JOURNAL_CAPTURE")
	if dest != "" {
		if e := os.MkdirAll(dest, 0700); e != nil {
			t.Fatal(e)
		}
		// Interactive demo uses a disposable profile and never waits for host
		// fullscreen or battery state. Keep real low-power throttling enabled.
		if e := aiOptions(aiState{Economy: true}); e != nil {
			t.Fatal(e)
		}
		clip, kit := os.Getenv("WALLPAPERFLOW_CLIP_TEST"), os.Getenv("WF_AI_KIT_TEST")
		if !filepath.IsAbs(clip) || !filepath.IsAbs(kit) {
			t.Fatal("requires local clip and nima paths")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if e := installClip(ctx, clipPath(), clip, false, func(string) {}); e != nil {
			t.Fatal(e)
		}
		if e := installAIKit(ctx, "nima", kit, func(string) {}); e != nil {
			t.Fatal(e)
		}
		if _, e := aiAnalyzeCatalog(ctx, clipPath(), nil, []renderSize{{1920, 1080}}, true, func(string) {}, clipScanFormat, clipResultFormat); e != nil || aiStatus().Indexed != 6 {
			t.Fatal("local AI", e, aiStatus())
		}
	}
	if err := renderInit(appBase); err != nil {
		t.Fatal(err)
	}
	defer renderStop()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	appearance.Theme = 3
	updateTheme()
	initStyle()
	defer freeStyle()
	const jClass = "WallpaperFlowJournalTest"
	const pClass = "WallpaperFlowImmersiveTest"
	if err := register(jClass, journalProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	if err := register(pClass, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(h, msg, w, l)
	}, 0); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	var err error
	mainWindow, err = createWindow(0x08000080, pClass, title, 0x02ca0000, -18000, -18000, panelW+16, panelH+39, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(mainWindow)
	buildControls()
	user.NewProc("ShowWindow").Call(mainWindow, 4)
	last := int32(0)
	for i, link := range deskLinks {
		h := controlID(link.id)
		visible, _, _ := user.NewProc("IsWindowVisible").Call(h)
		if i < len(homeGroups) && !primarySlot(i) {
			if visible != 0 {
				t.Fatal("retired entry still visible", link)
			}
			continue
		}
		if visible == 0 {
			t.Fatal("missing visible entry", link)
		}
		b := flowControlRect(h)
		if h == 0 || b.Top < last || b.Bottom > 596 || b.Bottom-b.Top < 30 || editText(h) == "" {
			t.Fatal("unreachable navigation", link, b)
		}
		last = b.Bottom
	}
	if controlID(idJournal) == 0 || controlID(idProductCenter) == 0 {
		t.Fatal("missing entry")
	}
	rotationStart = time.Now().Add(-1 * time.Minute)
	nextChange = rotationStart.Add(5 * time.Minute)
	syncControls()
	capture := func(name string, w, h int) {
		if dest != "" {
			capturePlayer(t, filepath.Join(dest, name+".png"), w, h)
		}
	}
	ready := func() {
		until := time.Now().Add(10 * time.Second)
		for time.Now().Before(until) {
			user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x181)
			if len(desk.previews[0].pixels) > 0 && len(desk.previews[0].old) == 0 && (flow.focus || !slices.ContainsFunc(flow.queue[:], func(v deskPreview) bool { return len(v.pixels) == 0 })) {
				send(mainWindow, immersiveTheme, 0, 0)
				return
			}
			time.Sleep(15 * time.Millisecond)
		}
		t.Fatal("wallpaper not ready")
	}
	ready()
	capture("home", panelW, panelH)
	bounds := windowBounds(mainWindow)
	flowFocus(true)
	ready()
	if ok, _, _ := user.NewProc("GetWindowLongW").Call(mainWindow, ^uintptr(15)); ok&0xc00000 != 0 {
		t.Fatal("focus left title bar")
	}
	flow.lastMove = time.Now()
	capture("immersive", panelW, panelH)
	flowFocus(false)
	if windowBounds(mainWindow) != bounds {
		t.Fatal("did not restore window bounds")
	}
	oldIssue, e := journalCollect(context.Background(), journalMakeRequest(time.Now().AddDate(0, 0, -1), journalIssue{}))
	if e != nil {
		t.Fatal(e)
	}
	if e = atomicJSON(dataPath(journalArchiveFile), journalBook{Issues: []journalIssue{oldIssue}}); e != nil {
		t.Fatal(e)
	}
	h, e := createWindow(0x08000080, jClass, title, wsPopup|0x02000000, -18000, -18000, journalW, journalH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupJournal(h)
	u := journal
	defer func() { closeJournal(); <-u.thumbs.done }()
	user.NewProc("ShowWindow").Call(h, 4)
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for u.polling && time.Now().Before(deadline) {
			u.tick()
			time.Sleep(20 * time.Millisecond)
		}
		if u.polling || u.build != nil || len(u.paths) == 0 || u.covers[0].failed {
			t.Fatal("journal results", u.info, u.section, u.polling, len(u.paths))
		}
	}
	press := func(id uintptr) { send(u.controls[id], 0xf5, 0, 0) }
	shot := func(name string) {
		wait()
		panel := mainWindow
		defer func() { mainWindow = panel }()
		mainWindow = h
		capture(name, journalW, journalH)
	}
	shot("journal")
	if len(u.book.Issues) != 2 || deskDialog(u.controls[jStart]) != h {
		t.Fatal("history")
	}
	press(jFavorite)
	if !slices.Contains(prefs.Favorites, u.paths[0]) {
		t.Fatal("favorite", u.info)
	}
	press(jCollect)
	press(jCollect)
	if len(prefs.Favorites) != len(u.paths) {
		t.Fatal("favorite all", u.info, len(prefs.Favorites), len(u.paths))
	}
	press(jRight)
	wait()
	if u.index != 1 {
		t.Fatal("next")
	}
	press(jTab + jPair)
	shot("journal-pair")
	press(jUse)
	if u.info != "" || !slices.Equal(wall.shown, u.paths[:2]) {
		t.Fatal("pair", u.info)
	}
	press(jTab + jTen)
	wait()
	press(jSave)
	b, e := loadAlbums()
	if e != nil || !slices.Equal(b.Albums[len(b.Albums)-1].Paths, u.paths) {
		t.Fatal("virtual album", u.info)
	}
	press(jStart)
	b, e = loadAlbums()
	if e != nil || b.Playing != journalAlbumName(u.book.Issues[0], jTen) {
		t.Fatal("play album", e, u.info)
	}
	setSelection(u.controls[jDate], 1)
	send(h, wmCommand, jDate|1<<16, u.controls[jDate])
	wait()
	if u.date != 1 {
		t.Fatal("earlier issue")
	}
	press(jSwitch)
	wait()
	if u.date != 0 || u.book.Issues[0].Edition != 2 {
		t.Fatal("new issue")
	}
	prefs.Safety = true
	u.tick()
	if journal != nil {
		t.Fatal("private mode")
	}
}
