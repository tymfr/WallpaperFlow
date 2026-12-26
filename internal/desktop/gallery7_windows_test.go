package desktop

import (
	"fmt"
	"image"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestGallery7VirtualGrid100k(t *testing.T) {
	photos := make([]tile, 100000)
	for i := range photos {
		photos[i].item.Width = 1920
		photos[i].item.Height = 720 + (i*137)%3000
	}
	var g galleryGrid
	for _, mode := range []bool{false, true} {
		g.waterfall = mode
		for _, zoom := range []int{-2, 0, 2} {
			g.zoom = zoom
			g.layout(photos, 1350, 900, 0, 0)
			if g.limit < 1000000 || len(g.boxes) != len(photos) {
				t.Fatal("unexpected layout", g.limit)
			}
			last := map[int32]int32{}
			for i, b := range g.boxes {
				if b.Top < last[b.Left] || i > 0 && g.boxes[i-1].Top > b.Top || b.Right > g.width {
					t.Fatal("overlap/order", i, b)
				}
				last[b.Left] = b.Bottom
			}
			for pos := 0; pos <= 500; pos++ {
				g.scroll(int32(int64(g.limit) * int64(pos) / 500))
				first, end := g.visible()
				if first >= end || end-first > 128 {
					t.Fatal("viewport scan", first, end)
				}
				for j := first; j < end; j++ {
					b := g.boxes[j]
					if b.Bottom <= g.offset {
						continue
					}
					if got := g.hit(point{b.Left, max(0, b.Top-g.offset)}); got != j {
						t.Fatal("hit", got, j)
					}
				}
			}
			g.reveal(51111)
			a, d := g.anchor()
			g.layout(photos, 1100, 900, a, d)
			if g.boxes[a].Top-g.offset != d {
				t.Fatal("lost resize anchor")
			}
			if g.vertical(g.vertical(51111, 1), -1) != 51111 {
				t.Fatal("column navigation")
			}
		}
	}
	g.layout(nil, 500, 300, 0, 0)
	if g.limit != 0 || g.offset != 0 || cap(g.boxes) != 0 || g.hit(point{}) != -1 {
		t.Fatal("empty grid retained storage")
	}
}
func TestGallery7SelectionFavoriteCache(t *testing.T) {
	photos := make([]tile, 5)
	for i, p := range []string{"a", "A", "b", "c", "d"} {
		photos[i].item.Path = p
	}
	var sel gallerySelection
	sel.choose(photos, 0, 1, true, false)
	sel.choose(photos, 1, 4, true, true)
	if len(sel.paths) != 5 {
		t.Fatal(sel.paths)
	}
	if i := sel.choose(photos, 4, 4, true, false); i != 0 || sel.paths["d"] {
		t.Fatal("focus stayed on deselected photo", i)
	}
	sel.choose(photos, 0, 4, true, false)
	first := []string{"B"}
	got := galleryFavorites(first, []string{"C"}, photos, sel.paths)
	if !slices.Equal(got, []string{"B", "a", "d"}) || len(first) != 1 {
		t.Fatal("deduplication", got)
	}
	cache := galleryThumbs{cache: map[string]*image.RGBA{}}
	for i := 0; i < 130; i++ {
		cache.cache[fmt.Sprint(i)] = nil
	}
	cache.update([]string{"0", "1", "1", "new", "new", ""})
	if len(cache.cache) != 2 || !slices.Equal(cache.queue, []string{"new"}) {
		t.Fatal("retained non-visible thumbnails")
	}
}

func TestGallery7WindowNavigationAndBatch(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	saved := gallery
	defer func() { gallery = saved }()
	paths := mustPhotos(t)
	displays.screens = displays.screens[:1]
	wall = &playlist{shown: photoSet{paths[0]}}
	for _, p := range paths {
		wall.history = append(wall.history, photoSet{p})
	}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowGallery7Test"
	if err := register(cls, galleryProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	hwnd, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, galleryWidth, galleryHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if gallery.window != 0 {
			user.NewProc("DestroyWindow").Call(hwnd)
		}
	}()
	setupGallery(hwnd)
	setSelection(gallery.filter, 1)
	galleryReload(true)
	v := gallery.view
	user.NewProc("ShowWindow").Call(hwnd, 4)
	user.NewProc("RedrawWindow").Call(hwnd, 0, 0, 0x181)
	deadline := time.Now().Add(4 * time.Second)
	for v.thumbs.get(paths[len(paths)-1]) == nil {
		if time.Now().After(deadline) {
			t.Fatal("visible image not decoded")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if v.thumbs.get(paths[1]) != nil {
		t.Fatal("decoded off-screen original")
	}
	send(hwnd, wmTimer, gThumbTimer, 0)
	send(hwnd, 0x20a, uintptr(65536-120)<<16, 0)
	offset := v.grid.offset
	if offset <= 0 {
		t.Fatal("wheel failed")
	}
	send(hwnd, wmCommand, gInfo, 0)
	if !gallery.sidebar {
		t.Fatal("details did not open")
	}
	send(hwnd, wmCommand, gBack, 0)
	if v.grid.offset != offset || gallery.sidebar {
		t.Fatal("position not preserved")
	}
	send(hwnd, 0x20a, 120<<16|8, 0)
	send(hwnd, wmCommand, gMode, 0)
	if v.grid.zoom != 1 || !v.grid.waterfall {
		t.Fatal("zoom/layout")
	}
	send(hwnd, 0x100, 0x23, 0)
	if gallery.pick != len(paths)-1 || v.grid.offset == 0 {
		t.Fatal("keyboard navigation")
	}
	send(hwnd, 0x100, 0x24, 0)
	b := v.bounds(1)
	pos := uintptr(b.Left+10) | uintptr(b.Top+50)<<16
	send(hwnd, 0x200, 0, pos)
	if v.hover != 1 {
		t.Fatal("hover")
	}
	send(hwnd, 0x201, 9, pos)
	if len(v.sel.paths) != 2 {
		t.Fatal("ctrl select", v.sel.paths)
	}
	if err := galleryAction(gFavorite); err != nil {
		t.Fatal(err)
	}
	if len(prefs.Favorites) != 2 {
		t.Fatal("batch save", prefs.Favorites)
	}
	if err := v.key(0x27, false, true); err != nil || len(v.sel.paths) != 2 {
		t.Fatal("keyboard range", err, v.sel.paths)
	}
	if err := v.key('A', true, false); err != nil || len(v.sel.paths) != len(paths) {
		t.Fatal("select all", err)
	}
	send(hwnd, 0x100, 27, 0)
	if len(v.sel.paths) != 0 || gallery.window == 0 {
		t.Fatal("escape should only clear selection")
	}
	prev := v.grid.columns
	user.NewProc("SetWindowPos").Call(hwnd, 0, 0, 0, 1550, 850, 0x16)
	if v.grid.columns <= prev {
		t.Fatal("responsive layout", prev, v.grid.columns)
	}
	setSelection(gallery.filter, 3)
	galleryReload(true)
	if got := editText(galleryChild(gTab95)); got != "●  "+tr(galleryFilters[3])+" 2" {
		t.Fatal("favorite count", got)
	}
	if got := editText(galleryChild(gBasket)); got != iqText("临时篮 0 ▾", "Basket 0 ▾") {
		t.Fatal("temporary picks", got)
	}
	user.NewProc("DestroyWindow").Call(hwnd)
	select {
	case <-v.thumbs.done:
	case <-time.After(3 * time.Second):
		t.Fatal("decoder did not stop")
	}
	if gallery.view != nil {
		t.Fatal("view retained")
	}
}
