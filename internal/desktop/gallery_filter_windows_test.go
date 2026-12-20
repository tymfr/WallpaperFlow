package desktop

import (
	"image/color"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestGallerySearchRanges(t *testing.T) {
	oldPrefs := prefs
	prefs = preferences{}
	defer func() { prefs = oldPrefs }()
	date := time.Date(2026, 12, 18, 0, 0, 0, 0, time.Local)
	items := []CatalogItem{
		{Path: "A.jpg", Category: "风景", Tags: []string{"红叶"}, Width: 1920, Height: 1080, Size: 1572864, Added: date.Unix(), Plays: 2},
		{Path: "B.jpg", Category: "风景", Width: 3840, Height: 2160, Size: 4194304, Added: date.AddDate(0, 0, 1).Unix() - 1, Plays: 0},
		{Path: "C.jpg", Category: "人像", Width: 1024, Height: 768, Size: 2048, Added: date.AddDate(0, 0, 1).Unix(), Plays: 3},
		{Path: "pending.jpg", Category: "待识别"},
	}
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"size>1mb SIZE<=4096KB", []string{"A.jpg", "B.jpg"}},
		{"size>=1.5 size<4MB", []string{"A.jpg"}},
		{"size=2048b", []string{"C.jpg"}},
		{"size=0.00390625GB", []string{"B.jpg"}},
		{"width>=1920 height>=1080 plays=0", []string{"B.jpg"}},
		{"pixels>=2073600 pixels<=8294400", []string{"A.jpg", "B.jpg"}},
		{"width<1920 height<1080", []string{"C.jpg"}},
		{"added=2026-12-18", []string{"A.jpg", "B.jpg"}},
		{"added>=2026-12-18 added<2026-12-19", []string{"A.jpg", "B.jpg"}},
		{"added>2026-12-18", []string{"C.jpg"}},
		{"added<=2026-12-18", []string{"A.jpg", "B.jpg"}},
		{"风景 红叶 added=2026-12-18 plays>=2", []string{"A.jpg"}},
		{"风景 width>=1920 plays<2 size>2MB", []string{"B.jpg"}},
		{"2026-12-19", []string{"C.jpg"}},
	} {
		t.Run(tc.query, func(t *testing.T) {
			var paths []string
			for _, item := range filterItems(items, 2, 0, tc.query) {
				paths = append(paths, item.item.Path)
			}
			if !slices.Equal(paths, tc.want) {
				t.Fatalf("got %v want %v", paths, tc.want)
			}
		})
	}
	if got := filterItems(items, 2, 9, ""); got[0].item.Path != "C.jpg" {
		t.Fatal("date sort", got)
	}
	for _, q := range []string{"size=inf", "width>=NaN", "height=1.5", "plays=-2", "plays=1.2", "added=2026-02-29", "size>2G", "size=", "width=>2"} {
		if _, _, err := galleryQuery(q); err == nil {
			t.Errorf("accepted %s", q)
		}
		if got := filterItems(items, 2, 0, q); len(got) != 0 {
			t.Errorf("invalid search %q returned %d results", q, len(got))
		}
	}
}

func TestGalleryScreenTargetAndTagBinding(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	savedGallery, savedDisplays, savedCurrent, savedPlan, savedWall, savedPrefs, savedReady := gallery, displays, current, plan, wall, prefs, catalogReady
	defer func() {
		gallery, displays, current, plan, wall, prefs, catalogReady = savedGallery, savedDisplays, savedCurrent, savedPlan, savedWall, savedPrefs, savedReady
	}()
	dir := t.TempDir()
	a := catTestPNG(t, dir, "a.png", 40, 25, color.RGBA{234, 32, 42, 255})
	b := catTestPNG(t, dir, "b.png", 25, 40, color.RGBA{10, 153, 124, 255})
	c := catTestPNG(t, dir, "c.png", 50, 100, color.RGBA{23, 47, 214, 255})
	if err := catalogStart(t.TempDir(), []string{dir}); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catTestWait(t, 8, func(items []CatalogItem) bool {
		return len(items) == 3 && items[0].Thumb != "" && items[1].Thumb != "" && items[2].Thumb != ""
	})
	if err := catalogTags(c, []string{"蓝色"}); err != nil {
		t.Fatal(err)
	}
	catalogReady = true
	prefs = preferences{}
	current = settings{Directories: []string{dir}, Minutes: 5}
	plan = AutomationPlan{}
	displays.screens = make([]monitor, 2)
	wall = &playlist{shown: photoSet{a, b}, history: []photoSet{{a, c}, {b, a}}}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const class = "RotatorGalleryBindingTest"
	if err := register(class, galleryProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0x80, class, "", wsPopup, -18000, -18000, galleryWidth, galleryHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupGallery(h)
	if gallery.tagPath != a || selected(gallery.target) != 0 {
		t.Fatal("initial selection")
	}
	send(gallery.target, 0x14e, 1, 0)
	send(h, wmCommand, gTarget|1<<16, gallery.target)
	if selected(gallery.target) != 1 {
		t.Fatal("target was reset on CBN_SELCHANGE")
	}
	wall.locks = map[int]string{1: b}
	galleryReload(false)
	if selected(gallery.target) != 1 || !strings.Contains(gallery.targetNames[1], "锁定") {
		t.Fatal("target/lock label stale", gallery.targetNames)
	}
	draft := strings.Repeat("春", 54) + ", " + strings.Repeat("夏", 54) + ", " + strings.Repeat("秋", 54)
	setText(gallery.tags, draft)
	// A timer changes the current image while a draft is open.
	wall.shown = photoSet{c, b}
	galleryReload(false)
	if gallery.tagPath != c || editText(gallery.tags) != "蓝色" {
		t.Fatal("leaked edit buffer", gallery.tagPath, editText(gallery.tags))
	}
	if err := galleryAction(gTag); err != nil {
		t.Fatal(err)
	}
	if got, _ := catalogLookup(c); !slices.Equal(got.Tags, []string{"蓝色"}) {
		t.Fatal("wrong photo edited", got.Tags)
	}
	wall.shown = photoSet{a, b}
	galleryReload(false)
	if editText(gallery.tags) != draft {
		t.Fatal("lost draft on refresh", editText(gallery.tags))
	}
	if err := galleryAction(gTag); err != nil {
		t.Fatal(err)
	}
	if got, _ := catalogLookup(a); strings.Join(got.Tags, ", ") != draft {
		t.Fatal("truncated saved tags")
	}
	send(gallery.filter, 0x14e, 1, 0)
	galleryReload(true)
	button, _, _ := user.NewProc("GetDlgItem").Call(h, gApply)
	if editText(button) != "恢复整组" || !slices.Equal(gallery.tiles[0].group, photoSet{b, a}) {
		t.Fatal("history did not bind a group")
	}
	wall.history = append(wall.history, photoSet{c, a})
	galleryReload(false)
	if gallery.pick != 1 || gallery.tagPath != b {
		t.Fatal("history selection shifted unexpectedly")
	}
}
