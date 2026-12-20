package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"syscall"
	"testing"
)

func TestPrivateMixQuotas(t *testing.T) {
	var pools dailyPools
	for k := range 4 {
		for i := range 12 {
			v := fmt.Sprintf("%d-%d", k, i)
			pools[k].insert(journalEntry{path: v, digest: v, style: v, rank: 100 - i})
		}
	}
	for _, q := range []dailyMix{{6, 2, 1, 1}, {4, 3, 2, 1}, {0, 0, 0, 10}} {
		p := pools.selectMix(q)
		var got dailyMix
		for _, path := range p {
			got[path[0]-'0']++
		}
		if got != q {
			t.Fatal(got, p)
		}
	}
	pools[1] = nil
	pools[2] = nil
	pools[3] = nil
	if p := pools.selectMix(dailyMix{}); len(p) != 10 || len(uniquePaths(p)) != 10 {
		t.Fatal("fallback", p)
	}
	if (dailyMix{-1, 5, 5, 1}).normalized() != (dailyMix{6, 2, 1, 1}) {
		t.Fatal("invalid mix")
	}
}
func TestPrivatePairRestore(t *testing.T) {
	deskSession(t)
	paths := journalFixtures(t, 12)
	displays.screens = []monitor{{"a", rect{0, 0, 1280, 720}}, {"b", rect{1280, 0, 2560, 720}}, {"c", rect{2560, 0, 3840, 720}}}
	wall = &playlist{shown: photoSet(paths[:3]), dirs: current.Directories}
	protected := localProtection.Swap(true)
	defer localProtection.Store(protected)
	if err := savePairScene(); err != nil {
		t.Fatal(err)
	}
	if err := savePairScene(); err != nil {
		t.Fatal(err)
	}
	raw, e := os.ReadFile(dataPath(journalArchiveFile))
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) {
		t.Fatal("unprotected", e)
	}
	var b journalBook
	if err := readJSON(journalArchiveFile, &b); err != nil || len(b.Scenes) != 1 {
		t.Fatal(err, len(b.Scenes))
	}
	screens := slices.Clone(displays.screens)
	screens[0], screens[2] = screens[2], screens[0]
	got, e := b.Scenes[0].arrange(screens)
	if e != nil || !slices.Equal(got, photoSet{paths[2], paths[1], paths[0]}) {
		t.Fatal("mapping", e)
	}
	prefs.Excluded = []string{paths[0]}
	if _, e = b.Scenes[0].arrange(screens); e == nil {
		t.Fatal("excluded image")
	}
	prefs.Excluded = nil
	aiRuntimeStart()
	defer aiRuntimeStop()
	if len(dailyPrivateOrder(paths)) != len(paths) {
		t.Fatal("incomplete queue")
	}
	prefs.Safety = true
	if len(dailyPrivateOrder(paths)) != 0 {
		t.Fatal("safety mode")
	}
}
func TestPrivateArea(t *testing.T) {
	got := usableSubjectArea(rect{-1800, 0, 0, 1000}, rect{-1800, 0, 0, 950})
	if got.h != .95 || got.w != 1 {
		t.Fatal(got)
	}
	got = usableSubjectArea(rect{-1800, 0, 0, 1000}, rect{0, 0, 1280, 720})
	if got != (subjectBox{0, 0, 1, 1}) {
		t.Fatal("detached monitor")
	}
}
func TestGalleryCompareNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	saved := gallery
	defer func() { gallery = saved }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "GalleryCompareUITest"
	if e := register(cls, galleryProc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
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
	if len(gallery.tiles) < 4 {
		t.Fatal("gallery", len(gallery.tiles))
	}
	v.sel.paths = map[string]bool{}
	for _, p := range gallery.tiles[:4] {
		v.sel.paths[p.item.Path] = true
	}
	if e = galleryAction(gCompare); e != nil || len(v.compare) != 4 {
		t.Fatal(e)
	}
	user.NewProc("ShowWindow").Call(h, 4)
	user.NewProc("RedrawWindow").Call(h, 0, 0, 0x181)
	a := v.compareBounds(2)
	send(h, 0x201, 1, uintptr(a.Left+5)|uintptr(a.Top+5)<<16)
	if gallery.pick != 2 {
		t.Fatal("compare selection")
	}
	send(h, 0x100, 27, 0)
	if len(v.compare) > 0 {
		t.Fatal("compare stuck")
	}
	p := c.rows[c.paths[0]].Path
	src, ok := ratingSource(p)
	if !ok || savePhotoRating(p, src, 96, false) != nil {
		t.Fatal("rate")
	}
	matches := filterItems(catalogItems(), 2, 11, "match>=95")
	if len(matches) == 0 || matches[0].item.Path != p {
		t.Fatal("personal filter")
	}
}

func TestGallerySeriesStability(t *testing.T) {
	var in []tile
	for i := range 6 {
		in = append(in, tile{item: CatalogItem{Path: fmt.Sprint(i)}})
	}
	in[3].item.SimilarTo = "1"
	in[5].item.DuplicateOf = "3"
	in[1].item.SimilarTo = "5"
	out := gallerySeries(in)
	for i, index := range []int{1, 3, 5, 0, 2, 4} {
		if out[i].item.Path != fmt.Sprint(index) {
			t.Fatal(i, index)
		}
	}
}

func TestPrivateGallerySparseQuery(t *testing.T) {
	isolatedSession(t)
	items := make([]CatalogItem, 4097)
	for i := range items {
		items[i] = CatalogItem{Path: fmt.Sprintf("fixture-%d.png", i), Width: 1920, Height: 1080}
		if i%500 == 0 {
			items[i].Width = 3840
		}
	}
	prefs.Excluded = []string{items[500].Path}
	got := filterItems(items, 2, 0, "width>=3840")
	want := []int{0, 1000, 1500, 2000, 2500, 3000, 3500, 4000}
	if len(got) != len(want) || cap(got) != len(want) {
		t.Fatal(len(got), cap(got))
	}
	for i, index := range want {
		if got[i].item.Path != items[index].Path {
			t.Fatal(i, got[i].item.Path)
		}
	}
	if len(filterItems(items, 2, 0, "width>=4096")) != 0 {
		t.Fatal("empty subset")
	}
}

func TestPrivatePanelFramesReleased(t *testing.T) {
	saved, previews, backdrop, photos := flow, desk.previews, glass, systemPhotos
	defer func() { flow, desk.previews, glass, systemPhotos = saved, previews, backdrop, photos }()
	ready := make(chan photoPreview, 1)
	flow = flowView{pair: true}
	flow.labels[0] = "still-selected"
	desk.previews[0] = deskPreview{pixels: []byte{1}, old: []byte{2}, mist: []byte{3}, blend: []byte{4}, ready: ready}
	flow.queue[0] = desk.previews[0]
	glass.frame = []byte{5}
	flowDropFrames()
	ready <- photoPreview{image: []byte{6}}
	if !flow.pair || flow.labels[0] != "still-selected" || desk.previews[0].ready != nil ||
		len(desk.previews[0].pixels)+len(flow.queue[0].old)+len(glass.frame) != 0 {
		t.Fatal("hidden panel retained frames or lost selection")
	}
}
