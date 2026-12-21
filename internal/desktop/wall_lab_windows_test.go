package desktop

import (
	"photo-rotator/internal/rotation"
	"runtime"
	"slices"
	"testing"
	"time"
)

func labSession(t *testing.T) {
	t.Helper()
	oldRoot, oldFeeds, oldConfig, oldTimeline, oldIcons := labRoot, labFeeds, labConfig, labTimeline, labIcons.Load()
	t.Cleanup(func() {
		labRoot, labFeeds, labConfig, labTimeline = oldRoot, oldFeeds, oldConfig, oldTimeline
		labIcons.Store(oldIcons)
	})
	loadWallLab()
}
func TestWallLabDedicatedFeeds(t *testing.T) {
	dir, a, b := albumSession(t)
	labSession(t)
	book := albumBook{Albums: []album{{Name: "left", Paths: []string{a}}, {Name: "right", Paths: []string{b}}}, Playing: "left"}
	if e := atomicJSON(dataPath("albums.json"), book); e != nil {
		t.Fatal(e)
	}
	setPlaybackAlbum(book.playingAlbum())
	labConfig.Bindings = map[string]string{"screenB": "right"}
	refreshScreenAlbums(nil)
	if !albumQueueAllows(CatalogItem{Path: b}) || albumSlotAllows(1, a) || !albumSlotAllows(1, b) || albumSlotAllows(0, b) || rotationFeed(1) == rotationFeed(0) {
		t.Fatal("cross-feed mix")
	}
	services = true
	defer func() { services = false }()
	prefs.Rotation = rotation.Default()
	wall = &playlist{dirs: []string{dir}, queue: []string{b, a}}
	got, e := wall.visit(false, false, 2, func(photoSet) error { return nil })
	if e != nil || !slices.Equal(got, photoSet{a, b}) {
		t.Fatal(e, got)
	}
	recordWallVisit()
	recordWallVisit()
	if len(stateSnapshot().Visits) != 1 {
		t.Fatal("timeline lost or duplicated")
	}
	swapped := []monitor{displays.screens[1], displays.screens[0]}
	displays.screens = swapped
	restored, e := labTimeline[0].Pair.arrange(swapped)
	if e != nil || !slices.Equal(restored, photoSet{b, a}) {
		t.Fatal(restored, e)
	}
	plan.Dirs = []string{dir}
	if screenAlbum(0) != "" {
		t.Fatal("scene precedence")
	}
	plan.Dirs = nil
	prefs.Safety = true
	if visitRestore(labTimeline[0]) == nil {
		t.Fatal("unsafe restore")
	}
}
func TestWallLabDayColorAndCrop(t *testing.T) {
	dir, a, b := albumSession(t)
	now := time.Date(2024, 2, 29, 12, 0, 0, 0, time.Local)
	if !samePhotoDay("2020:02:29 09:00:00", now) || samePhotoDay("2024:02:29 09:00:00", now) || samePhotoDay("2023-02-29", now) || samePhotoDay("", now) {
		t.Fatal("invalid anniversary")
	}
	if !historyMatches(now.AddDate(0, 0, -1), now, 2) || historyMatches(now.AddDate(0, 0, -1), now, 1) {
		t.Fatal("yesterday")
	}
	red := &catalogRow{CatalogItem: CatalogItem{Path: a, Dominant: "#ff5020", Captured: "2020:02:29 09:00:00"}}
	blue := &catalogRow{CatalogItem: CatalogItem{Path: b, Dominant: "#1150ff"}}
	if smartPairScore(pairPalette+1, 1, red, blue) <= smartPairScore(pairPalette+1, 1, red, red) {
		t.Fatal("color contrast")
	}
	builder := newArtBuilder([]string{dir})
	builder.now = now
	builder.add(red)
	builder.add(blue)
	p := builder.finish()
	if len(p.selectTheme(artToday)) != 1 || p.today[0].path != a || len(p.shots) != 2 || p.count[artToday] != 1 {
		t.Fatal("today pool", p.count)
	}
	screen := subjectBox{.5, 0, .5, 1}
	if iconReserve(screen, 1).x < .9 || iconReserve(screen, 3).w != 0 || iconReserve(screen, 2).w <= iconReserve(screen, 0).w {
		t.Fatal("icon alignment")
	}
}
func TestWallLabNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	labSession(t)
	paths := journalFixtures(t, 0)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	old := playbackAlbum
	defer func() { playbackAlbum = old }()
	albumPlaybackStop()
	wall = &playlist{dirs: current.Directories, shown: photoSet{paths[0], paths[1]}, queue: paths}
	prefs.Rotation = rotation.Default()
	services = true
	defer func() { services = false }()
	recordWallVisit()
	if !wallLabRegistered {
		if e := register(wallLabClass, wallLabProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		wallLabRegistered = true
	}
	h, e := centered(wallLabClass, "lab", 840, 572, 0x02ca0000)
	if e != nil {
		t.Fatal(e)
	}
	setupWallLab(h)
	defer closeWallLab()
	u := wallLab
	dc, _, _ := user.NewProc("GetDC").Call(h)
	defer user.NewProc("ReleaseDC").Call(h, dc)
	u.showTab(0)
	u.paint(dc)
	if len(u.list) != 6 {
		t.Fatal(len(u.list))
	}
	if e := u.act(wlOut, 0); e != nil || len(u.list) != 0 {
		t.Fatal(e, len(u.list))
	}
	u.showTab(1)
	u.paint(dc)
	if len(u.visits) != 1 {
		t.Fatal("timeline")
	}
	if e := atomicJSON(dataPath("albums.json"), albumBook{Albums: []album{{Name: "Shelf", Paths: paths[1:4]}}}); e != nil {
		t.Fatal(e)
	}
	services = false
	if e := bindScreenAlbum(1, "Shelf"); e != nil {
		t.Fatal(e)
	}
	loadWallLab()
	if screenAlbum(1) != "Shelf" || albumSlotAllows(1, paths[0]) || !albumSlotAllows(1, paths[1]) {
		t.Fatal("binding")
	}
	u.showTab(2)
	deadline := time.Now().Add(10 * time.Second)
	for u.task != nil && time.Now().Before(deadline) {
		u.tick()
		time.Sleep(10 * time.Millisecond)
	}
	if u.task != nil {
		t.Fatal("gallery timeout")
	}
	setSelection(u.c[wlTheme], 0)
	u.selectArt()
	u.paint(dc)
	if len(u.show) == 0 {
		t.Fatal("gallery")
	}
	prefs.Safety = true
	u.tick()
	if wallLabWindow() != 0 {
		t.Fatal("privacy close")
	}
}
