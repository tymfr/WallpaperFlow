package desktop

import (
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestGallery95History(t *testing.T) {
	start := time.Now()
	old := galleryPosition{filter: 2, anchor: "a", pick: "selected", delta: -32}
	tab := tab95{page: old}
	for i, q := range []string{"q", "qu", "query"} {
		tab.visit(galleryPosition{filter: 2, query: q}, start.Add(time.Duration(i)*time.Millisecond))
	}
	if len(tab.back) != 1 || !tab.navigate(false) || tab.page != old || !tab.navigate(true) || tab.page.query != "query" {
		t.Fatal(tab)
	}
	tab.navigate(false)
	tab.visit(galleryPosition{filter: albumFilter, album: "new"}, start)
	if tab.navigate(true) {
		t.Fatal("a new branch retained forward history")
	}
	for i := range 100 {
		tab.visit(galleryPosition{filter: 2, scope: galleryScope{month: i}}, start)
	}
	if len(tab.back) != historyLimit95 {
		t.Fatal(len(tab.back))
	}
}

func TestGallery95Sources(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	refs := galleryRefs95([]string{a.Path, strings.ToUpper(a.Path), "unknown", b.Path})
	src := &gallerySource95{refs: refs}
	if len(refs) != 2 || len(src.items()) != 2 || refs[1].path != b.Path {
		t.Fatal(refs)
	}
	old := sensitiveFlags.Swap(&map[string]int{a.Digest: 1})
	defer sensitiveFlags.Store(old)
	if got := src.items(); len(got) != 1 || got[0].Path != b.Path {
		t.Fatal("sensitive item restored")
	}
	c.mu.Lock()
	b.Digest = "replaced"
	c.mu.Unlock()
	if len(src.items()) != 0 {
		t.Fatal("same path replacement followed")
	}
	prior := prefs.Safety
	defer func() { prefs.Safety = prior }()
	prefs.Safety = true
	if len(galleryRefs95([]string{b.Path})) != 0 {
		t.Fatal("private mode retained photos")
	}
}

func galleryWindow95(t *testing.T, cls string, fn func(uintptr, uint32, uintptr, uintptr) uintptr) uintptr {
	t.Helper()
	if err := register(cls, fn, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, galleryWidth, galleryHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestGallery95NativeTabsCompareAndPrivacy(t *testing.T) {
	paths, _ := viewerFixture(t)
	saved, position, priorAlbum := gallery, lastGallery, activeAlbum
	defer func() { gallery, lastGallery, activeAlbum = saved, position, priorAlbum }()
	initStyle()
	defer freeStyle()
	h := galleryWindow95(t, "WF95LibraryTest", galleryProc)
	defer user.NewProc("DestroyWindow").Call(h)
	setupGallery(h)
	v := gallery.view
	setSelection(gallery.filter, 2)
	galleryReload(true)
	v.zoom(1)
	v.scrollTo(134)
	offset := v.grid.offset
	if offset <= 0 {
		t.Fatal("fixture not scrollable")
	}
	if err := v.key('A', true, false); err != nil {
		t.Fatal(err)
	}
	if err := v.openResults95("收件箱", galleryRefs95(paths[:2])); err != nil {
		t.Fatal(err)
	}
	if len(v.sel.paths) > 0 || len(gallery.tiles) != 2 || v.browser.active != 1 || v.grid.zoom != 0 {
		t.Fatal("cross-tab state leak")
	}
	if err := v.openResults95(" 收件箱 ", galleryRefs95(paths[:2])); err != nil || len(v.browser.tabs) != 2 {
		t.Fatal("duplicate result tab", err)
	}
	setText(gallery.tags, "draft")
	send(h, wmCommand, gPin95, 0)
	if err := v.openResults95("相册", galleryRefs95(paths[2:])); err != nil {
		t.Fatal(err)
	}
	if editText(gallery.tags) == "draft" {
		t.Fatal("draft leaked")
	}
	send(h, wmCommand, gPin95, 0)
	if len(v.browser.pins) != 2 {
		t.Fatal("expected two pins", v.browser.pins)
	}
	if err := v.comparePins95(); err != nil {
		t.Fatal(err)
	}
	if len(v.compare) != 2 || gallery.tiles[1].item.Path != paths[2] {
		t.Fatal("compare did not preserve order")
	}
	send(h, wmCommand, gClose95, 0)
	if len(v.compare) != 0 || len(v.sel.paths) != 0 || len(gallery.tiles) != 1 {
		t.Fatal("compare close")
	}
	v.switchTab95(1)
	if editText(gallery.tags) != "draft" {
		t.Fatal("draft lost", editText(gallery.tags))
	}
	setText(gallery.query, "missing")
	if len(gallery.tiles) != 0 {
		t.Fatal("filter failed")
	}
	send(h, wmCommand, gPrev95, 0)
	if len(gallery.tiles) != 2 || editText(gallery.query) != "" {
		t.Fatal("back")
	}
	send(h, wmCommand, gNext95, 0)
	if len(gallery.tiles) != 0 || editText(gallery.query) != "missing" {
		t.Fatal("forward")
	}
	v.switchTab95(0)
	if v.grid.offset != offset || v.grid.zoom != 1 || len(v.sel.paths) > 0 {
		t.Fatal(v.grid.offset, offset, v.grid.zoom)
	}
	if n := send(gallery.filter, 0x146, 0, 0); n != resultsFilter95 {
		t.Fatal("source filter leaked", n)
	}
	activeAlbum = album{Name: "similar preview", Paths: []string{paths[0], paths[2]}}
	setSelection(gallery.filter, albumFilter)
	galleryReload(true)
	v.switchTab95(1)
	v.switchTab95(0)
	if len(gallery.tiles) != 2 || activeAlbum.Name != "similar preview" {
		t.Fatal("transient album lost")
	}
	for _, size := range []int32{galleryWidth, 1240, 1730, 2420} {
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, uintptr(size), 850, 0x16)
		manage, filter, timeline := windowBounds(galleryChild(gManageLibrary)), windowBounds(galleryChild(gWorkBench)), windowBounds(galleryChild(gTimeline))
		if manage.Right <= manage.Left || manage.Right > filter.Left || filter.Right > timeline.Left {
			t.Fatal("gallery toolbar overlap", size, manage, filter, timeline)
		}
		right := windowBounds(h).Left + v.width - v.sideWidth()
		if r := windowBounds(galleryChild(gCompare95)); r.Right > right || r.Left < windowBounds(galleryChild(gDetach95)).Right {
			t.Fatal("browser toolbar overflow", size, r)
		}
	}
	b := galleryWindow95(t, "WF95BoardTest", boardProc95)
	u := setupBoard95(b, gallerySource95{"相册", galleryRefs95(paths)}, paths[1])
	defer closeBoards95()
	user.NewProc("ShowWindow").Call(b, 4)
	user.NewProc("RedrawWindow").Call(b, 0, 0, 0x181)
	send(b, 0x100, 0x27, 0)
	send(b, 0x20a, 120<<16|8, 0)
	if u.pick != 2 || u.grid.zoom != 1 || v.browser.active != 0 {
		t.Fatal("board state")
	}
	if err := v.newTab95(tab95{page: galleryPosition{filter: resultsFilter95, pick: paths[2]}, source: &u.source}); err != nil {
		t.Fatal(err)
	}
	if len(gallery.tiles) != 3 || gallery.pick != 2 {
		t.Fatal("board did not reopen focused item")
	}
	clearGallery95()
	if len(v.browser.tabs) > 0 || len(v.browser.pins) > 0 || len(boards95) > 0 || u.h != 0 {
		t.Fatal("private sessions survived")
	}
}

func TestGalleryAlbumTabReuse(t *testing.T) {
	paths, _ := viewerFixture(t)
	saved, position, prior := gallery, lastGallery, activeAlbum
	defer func() { gallery, lastGallery, activeAlbum = saved, position, prior }()
	initStyle()
	defer freeStyle()
	h := galleryWindow95(t, "WFAlbumTabsTest", galleryProc)
	defer user.NewProc("DestroyWindow").Call(h)
	setupGallery(h)
	v := gallery.view
	setSelection(gallery.filter, 2)
	galleryReload(true)
	v.zoom(1)
	v.scrollTo(100)
	offset := v.grid.offset
	gallery.pick = 2
	pick := gallery.tiles[2].item.Path
	a := album{Name: "albums test", Paths: []string{paths[0], paths[1]}}
	book := albumDefaults()
	if err := book.save(-1, a); err != nil {
		t.Fatal(err)
	}
	open := func(data album, count int) {
		t.Helper()
		if err := v.openAlbumTab(data); err != nil || len(v.browser.tabs) != count || len(gallery.tiles) != len(data.Paths) {
			t.Fatal(err, len(v.browser.tabs), len(gallery.tiles))
		}
	}
	open(a, 2)
	if v.browser.current().page.transient != nil {
		t.Fatal("saved album treated as preview")
	}
	preview := album{Name: a.Name, Paths: []string{paths[2]}}
	open(preview, 3)
	open(a, 3)
	if v.browser.active != 1 {
		t.Fatal("wrong album")
	}
	open(preview, 3)
	preview.Paths[0] = paths[1]
	v.switchTab95(0)
	if v.grid.offset != offset || gallery.tiles[gallery.pick].item.Path != pick || v.grid.zoom != 1 {
		t.Fatal("lost library position")
	}
	v.switchTab95(2)
	if len(gallery.tiles) != 1 || gallery.tiles[0].item.Path != paths[2] {
		t.Fatal("preview snapshot changed")
	}
}

func TestLibraryManagementCommands(t *testing.T) {
	seen := map[uintptr]bool{}
	for _, item := range libraryManagementItems() {
		if item.id == 0 {
			continue
		}
		if item.label == "" || seen[item.id] {
			t.Fatal("invalid library command", item)
		}
		seen[item.id] = true
	}
	for _, id := range []uintptr{gImport, idLayout, idAlbums, idPeople, idOrganizer, idDedup, idClean85, idArchiveDesk, idRecycle85} {
		if !seen[id] {
			t.Fatal("missing library command", id)
		}
	}
}
