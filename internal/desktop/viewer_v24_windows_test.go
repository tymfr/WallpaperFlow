package desktop

import (
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestVisual24NativeSizeAndFace(t *testing.T) {
	for _, src := range []renderSize{{400, 300}, {3900, 1750}, {1100, 2600}} {
		v := catViewport{imageW: int32(src.w), imageH: int32(src.h)}
		v.reset(1200, 700)
		v.actualSize(point{700, 380})
		w, h := v.size()
		if math.Abs(w-float64(src.w)) > .001 || math.Abs(h-float64(src.h)) > .001 {
			t.Fatal(v, w, h)
		}
		v.actualSize(point{300, 400})
		if v.zoom != 1 {
			t.Fatal("fit failed", v)
		}
		face := subjectBox{.7, .35, .10, .16}
		v.inspectFace(face)
		w, h = v.size()
		if v.zoom <= 1 || v.x+w*face.x < 0 || v.x+w*(face.x+face.w) > 1201 || v.y+h*face.y < 0 || v.y+h*(face.y+face.h) > 701 {
			t.Fatal("face clipped", v)
		}
	}
}

func TestVisual24ViewerCompare(t *testing.T) {
	paths, area := viewerFixture(t)
	c := catalogLive.Load()
	paths = append(paths, c.rows[c.paths[3]].Path)
	if err := photoSequence(paths, 3).prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	send(h, wmTimer, ratingTimer, 0)
	if !catViewer.rating.hidden {
		t.Fatal("idle tools")
	}
	send(h, 0x200, 0, 0)
	if catViewer.rating.hidden {
		t.Fatal("wake tools")
	}
	catViewer.faces = []subjectBox{{.5, .4, .12, .12}}
	send(h, 0x100, 'J', 0)
	if catViewer.canvas.zoom <= 1 {
		t.Fatal("face shortcut")
	}
	send(h, 0x100, 'J', 0)
	if catViewer.canvas.zoom != 1 {
		t.Fatal("face reset")
	}
	for _, key := range []uintptr{'C', 'Q'} {
		send(h, 0x100, key, 0)
		cmp := catViewer.comparison
		want := 2
		if key == 'Q' {
			want = 4
		}
		if cmp == nil || len(cmp.paths) != want || cmp.paths[1] != paths[0] {
			t.Fatal("selection wrap", key)
		}
		select {
		case <-cmp.done:
		case <-time.After(time.Second * 10):
			t.Fatal("comparison load timeout")
		}
		send(h, wmTimer, viewerCompareTimer, 0)
		if len(cmp.images) != want {
			t.Fatal("missing results")
		}
		for _, img := range cmp.images {
			if len(img.pixels) == 0 || len(img.pixels) > 1400*1400*4 {
				t.Fatal("comparison image allocation")
			}
		}
		send(h, 0x100, 27, 0)
		if catViewer.window != h || catViewer.comparison != nil {
			t.Fatal("comparison exit")
		}
	}
	send(h, 0x100, 'Q', 0)
	cmp := catViewer.comparison
	closePhotoViewer()
	select {
	case <-cmp.done:
	case <-time.After(time.Second * 6):
		t.Fatal("comparison cancellation")
	}
	if catViewer.faces != nil || catViewer.comparison != nil {
		t.Fatal("retained comparison or faces")
	}
}

func TestVisual24FileOperations(t *testing.T) {
	c := ratingFixture(t)
	item := c.rows[c.paths[0]].CatalogItem
	dest := t.TempDir()
	path := filepath.Join(dest, filepath.Base(item.Path))
	if err := transferOne(item, dest, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(item.Path); err != nil {
		t.Fatal("lost original")
	}
	if err := os.WriteFile(path, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := transferOne(item, dest, true); err == nil {
		t.Fatal("overwrote destination")
	}
	if b, _ := os.ReadFile(path); string(b) != "existing" {
		t.Fatal("destination changed")
	}
	if err := transferOne(item, filepath.Join(dest, "OneDrive"), false); err != errLocalOnly {
		t.Fatal("cloud path accepted", err)
	}
	prefs.Favorites = []string{item.Path}
	dest = t.TempDir()
	if err := transferOne(item, dest, true); err == nil {
		t.Fatal("moved favorite")
	}
	prefs.Favorites = nil
	if err := transferOne(item, dest, true); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(item.Path); !os.IsNotExist(err) {
		t.Fatal("old path retained")
	}
	if _, err := os.Stat(filepath.Join(dest, filepath.Base(item.Path))); err != nil {
		t.Fatal("missing new file")
	}
}

func TestVisual24GalleryTools(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	saved := gallery
	defer func() { gallery = saved }()
	for i, key := range c.paths {
		row := c.rows[key]
		row.Added = time.Date(2025, time.Month(1+i/2), 9, 0, 0, 0, 0, time.Local).Unix()
		row.Dominant = "#4B708F"
	}
	c.rows[c.paths[0]].Width = 900
	c.rows[c.paths[0]].Height = 1800
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WF24GalleryDrag"
	if e := register(cls, galleryProc, whiteBrush); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, galleryWidth, galleryHeight, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupGallery(h)
	setSelection(gallery.filter, 2)
	galleryReload(true)
	v := gallery.view
	send(h, wmCommand, gMode, 0)
	b := v.bounds(0)
	if !v.grid.waterfall || b.Bottom-b.Top-34 != 2*(b.Right-b.Left-6) {
		t.Fatal("waterfall aspect", b)
	}
	months, counts := galleryTimeline(gallery.tiles)
	if !slices.Equal(months, []int{202504, 202503, 202502, 202501}) || counts[202503] != 2 {
		t.Fatal(months, counts)
	}
	v.jumpMonth(202502)
	if galleryMonth(gallery.tiles[gallery.pick].item.Added) != 202502 {
		t.Fatal("timeline jump")
	}
	var cols []int
	for i := range 3 {
		send(h, 0x100, uintptr('1'+i), 0)
		cols = append(cols, v.grid.columns)
		if v.grid.zoom != i-1 {
			t.Fatal("size preset")
		}
	}
	if cols[0] <= cols[1] || cols[1] <= cols[2] {
		t.Fatal("sizes look identical", cols)
	}
	send(h, 0x100, '2', 0)
	send(h, 0x100, 0x24, 0)
	pos := func(x, y int32) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }
	a, b := v.bounds(0), v.bounds(1)
	from, to := pos(a.Left+7, a.Top+12), pos(b.Left+20, b.Top+30)
	send(h, 0x201, 1, from)
	send(h, 0x200, 1, to)
	send(h, 0x202, 0, to)
	if len(galleryBatch()) != 2 || v.drag.active {
		t.Fatal("batch rectangle", len(galleryBatch()))
	}
}
