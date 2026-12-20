package desktop

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAlbumPersistenceAndQueries(t *testing.T) {
	isolatedSession(t)
	b := albumBook{}
	a, bPath := filepath.Join(appBase, "A.jpg"), filepath.Join(appBase, "b.png")
	if err := b.save(-1, album{Name: "作品"}); err != nil {
		t.Fatal(err)
	}
	if err := b.save(-1, album{Name: "作品"}); err == nil {
		t.Fatal("duplicate album")
	}
	if err := b.save(-1, album{Name: "无效", Query: "width=oops"}); err == nil {
		t.Fatal("invalid query")
	}
	if err := b.toggle(0, a); err != nil {
		t.Fatal(err)
	}
	if err := b.save(-1, album{Name: "精品", Query: "quality>=90 横屏"}); err != nil {
		t.Fatal(err)
	}
	if err := b.toggle(1, a); err == nil {
		t.Fatal("added to dynamic album")
	}
	loaded, err := loadAlbums()
	if err != nil || len(loaded.Albums) != 2 {
		t.Fatal(loaded, err)
	}
	items := []CatalogItem{
		{Path: a, Quality: 92, Width: 3840, Height: 2160, Category: "风景", Tags: []string{"城市", "人像"}, Dominant: "#172e67", Brightness: .18, Added: time.Now().Unix()},
		{Path: bPath, Quality: 78, Width: 1080, Height: 1920, Category: "城市", Tags: []string{"人像"}, Dominant: "#feeeaa", Brightness: .82, Added: time.Now().AddDate(-1, 0, 0).Unix()},
	}
	for _, al := range loaded.Albums {
		out := al.filter(items)
		if len(out) != 1 || out[0].Path != a {
			t.Fatal(al, out)
		}
	}
	prefs.Favorites = []string{bPath}
	for _, tc := range []struct{ q, want string }{
		{"找出适合晚上使用的深色城市壁纸。", a},
		{"找出最近一个月新增的高清横屏人像图片。", a},
		{"给我推荐一些蓝色调、适合双屏使用的风景图片。", a},
		{"最近7天 4K", a}, {"我的收藏", bPath}, {"竖屏 暖色调", bPath},
	} {
		tiles := filterItems(items, 2, 0, tc.q)
		if len(tiles) != 1 || tiles[0].item.Path != tc.want {
			t.Errorf("query %q: %+v", tc.q, tiles)
		}
	}
	if err = loaded.remove(1); err != nil {
		t.Fatal(err)
	}
	if err = loaded.toggle(0, a); err != nil || len(loaded.Albums[0].Paths) > 0 {
		t.Fatal(err)
	}
}
func TestAlbumRecycleRoundtrip(t *testing.T) {
	isolatedSession(t)
	dir := t.TempDir()
	path := catTestPNG(t, dir, "中文.png", 18, 16, color.RGBA{8, 39, 60, 255})
	original := curationBytes(t, path)
	hash, err := albumFileHash(path)
	if err != nil {
		t.Fatal(err)
	}
	b := recycleBook{}
	dirs := []string{dir}
	if err = b.move(path, hash, int64(len(original)), []string{t.TempDir()}); err == nil {
		t.Fatal("out-of-scope move")
	}
	if err = b.move(path, strings.Repeat("f", 64), int64(len(original)), dirs); err == nil {
		t.Fatal("stale hash")
	}
	if err = b.move(path, hash, int64(len(original)), dirs); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("source still present", err)
	}
	if files, _ := scanPhotos(dir); len(files) > 0 {
		t.Fatal("recycle bin indexed")
	}
	book, err := readRecycle()
	if err != nil || !slices.Equal(book.Records, b.Records) {
		t.Fatal(err, book)
	}
	if err = os.WriteFile(path, []byte("must stay"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = book.restore(0, dirs); err == nil || string(curationBytes(t, path)) != "must stay" {
		t.Fatal("conflicting file overwritten")
	}
	if err = os.Rename(path, filepath.Join(dir, "conflict.txt")); err != nil {
		t.Fatal(err)
	}
	saved := book.Records[0].Stored
	book.Records[0].Stored = filepath.Join(dir, "outside.wfitem")
	if err = book.restore(0, dirs); err == nil {
		t.Fatal("forged record")
	}
	book.Records[0].Stored = saved
	if err = book.restore(0, dirs); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(curationBytes(t, path), original) {
		t.Fatal("file changed")
	}
	if err = book.restore(0, dirs); err == nil {
		t.Fatal("restored twice")
	}
	prefs.Favorites = []string{path}
	if !albumProtected(path) {
		t.Fatal("favorite unprotected")
	}
	prefs.Favorites = nil
	wall = &playlist{shown: photoSet{path}}
	if !albumProtected(path) {
		t.Fatal("visible image unprotected")
	}
}
func TestDupeGroupingAndFeedback(t *testing.T) {
	isolatedSession(t)
	items := []CatalogItem{{Path: "one.png", Size: 8, Quality: 40}, {Path: "two.png", Size: 8, Quality: 40, DuplicateOf: "one.png"}, {Path: "big.png", Size: 24, Quality: 89, SimilarTo: "one.png"}}
	prefs.Favorites = []string{"two.png"}
	exact := duplicateGroups(items, 0)
	near := duplicateGroups(items, 1)
	if len(exact) != 1 || len(near) != 1 || exact[0].members[0].Path != "two.png" || near[0].members[0].Path != "big.png" || near[0].size(0) != 8 {
		t.Fatal(exact, near)
	}
	now := time.Date(2026, 12, 18, 9, 30, 0, 0, time.Local)
	r := &catalogRow{CatalogItem: CatalogItem{Score: .5, Quality: 85}}
	before, _ := recommendation(r, now)
	updateFeedback(r, now, time.Second)
	after, reason := recommendation(r, now)
	if after >= before || !strings.Contains(reason, "跳过") {
		t.Fatal(after, reason)
	}
	other, _ := recommendation(r, now.Add(6*time.Hour))
	if other != before {
		t.Fatal("hour band leaked")
	}
	updateFeedback(r, now, 3*time.Minute)
	if positive, _ := recommendation(r, now); positive <= after {
		t.Fatal(positive)
	}
	words, format, err := clipboardData("abc.png", true)
	if err != nil || format != 15 || words[0] != 20 || words[8] != 1 || words[len(words)-1] != 0 || words[len(words)-2] != 0 {
		t.Fatal("invalid DROPFILES")
	}
}
func TestAlbumNativeTools(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	dir := t.TempDir()
	current.Directories = []string{dir}
	a := catTestPNG(t, dir, "山色.png", 128, 88, color.RGBA{66, 120, 135, 255})
	b := catTestPNG(t, dir, "山色 副本.png", 128, 88, color.RGBA{66, 120, 135, 255})
	if err := os.Mkdir(filepath.Join(dir, "甄选"), 0700); err != nil {
		t.Fatal(err)
	}
	catTestPNG(t, filepath.Join(dir, "甄选"), "云.png", 128, 90, color.RGBA{145, 90, 170, 255})
	if err := catalogStart(appBase, current.Directories); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catTestWait(t, 10, func(items []CatalogItem) bool {
		return len(items) == 3 && len(duplicateGroups(items, 0)) == 1 && items[0].Quality > 0
	})
	if total, curated := catalogStats(); total != 3 || curated != 1 {
		t.Fatal(total, curated)
	}
	catalogPause(true)
	if done, total, paused := catalogTaskStatus(); done != 3 || total != 3 || !paused {
		t.Fatal(done, total, paused)
	}
	catalogCancel()
	catalogThrottle(5)
	catalogScan(current.Directories)
	if _, _, paused := catalogTaskStatus(); paused {
		t.Fatal("scan did not resume")
	}
	albumsPlayback(nil, photoSet{a, b})
	albumsPlayback(photoSet{a, b}, photoSet{a})
	if info, ok := catalogLookup(b); !ok || !strings.Contains(info.Recommendation, "快速跳过") {
		t.Fatal(info)
	}
	if err := albumFeedback(b, false); err != nil {
		t.Fatal(err)
	}
	if info, _ := catalogLookup(b); !strings.Contains(info.Recommendation, "暂缓") {
		t.Fatal(info)
	}
	if err := albumFeedback("", true); err != nil {
		t.Fatal(err)
	}
	if info, _ := catalogLookup(b); strings.Contains(info.Recommendation, "暂缓") {
		t.Fatal(info)
	}
	defer albumsPrivate()
	for _, spec := range []struct {
		name string
		proc func(uintptr, uint32, uintptr, uintptr) uintptr
		w, h int32
	}{
		{"albums", albumProc, albumsW, albumsH}, {"duplicates", duplicatesProc, duplicatesW, duplicatesH},
	} {
		cls := "WallpaperFlowTest" + spec.name
		if err := register(cls, spec.proc, whiteBrush); err != nil && err != syscall.Errno(1410) {
			t.Fatal(err)
		}
		h, err := createWindow(0x80, cls, title, wsPopup|0x02000000, -18000, -18000, spec.w, spec.h, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		if spec.name == "albums" {
			albumsUI.data = albumDefaults()
			albumsUI.candidate = a
			setupAlbums(h)
			send(h, wmCommand, alNew, 0)
			setText(albumsUI.name, "晨光")
			if err = albumAction(alSave); err != nil {
				t.Fatal(err)
			}
			if err = albumAction(alToggle); err != nil || len(albumsUI.data.Albums[albumsUI.pick].Paths) != 1 {
				t.Fatal(err)
			}
			oldPlayback := playbackAlbum
			defer func() { playbackAlbum = oldPlayback }()
			if err = albumAction(alPlay); err != nil || albumPlayingName() != "晨光" {
				t.Fatal(err, albumPlayingName())
			}
			if err = albumAction(alAll); err != nil || albumPlayingName() != "" {
				t.Fatal(err, albumPlayingName())
			}
		} else {
			token, err := initGraphics()
			if err != nil {
				t.Fatal(err)
			}
			duplicatesUI.token = token
			setupDuplicates(h)
			if keep, pick := duplicateItems(); keep == nil || pick == nil || keep.Path == pick.Path {
				t.Fatal("no pair")
			}
			send(h, wmCommand, dupKeep, 0)
			if duplicatesUI.keep != duplicatesUI.pick {
				t.Fatal("selection not kept")
			}
			duplicateSelectGroup()
		}
		user.NewProc("ShowWindow").Call(h, 4)
		if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
			old := mainWindow
			mainWindow = h
			if spec.name == "duplicates" {
				setText(duplicatesUI.detail, "保留   山色 副本.png")
				setText(duplicatesUI.detail2, "选中   山色.png")
			}
			capturePlayer(t, spec.name+".png", int(spec.w), int(spec.h))
			mainWindow = old
		}
	}
	albumsPrivate()
	if duplicatesUI.window != 0 || albumsUI.window != 0 {
		t.Fatal("privacy cleanup failed")
	}
}
