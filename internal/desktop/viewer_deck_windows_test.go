package desktop

import (
	"os"
	"slices"
	"testing"
	"time"
)

func TestViewerDeckOrder(t *testing.T) {
	d := viewerDeck{}
	if d.next(1, 0) != -1 || d.next(3, 2) != 0 {
		t.Fatal("loop")
	}
	d.order = deckOnce
	if d.next(3, 1) != 2 || d.next(3, 2) != -1 {
		t.Fatal("end")
	}
	d.order = deckRandom
	for _, n := range []int{2, 3, 101} {
		seen := map[int]bool{1: true}
		at := 1
		for range n - 1 {
			at = d.next(n, at)
			if at < 0 || at >= n || seen[at] {
				t.Fatal("shuffle repeated", at)
			}
			seen[at] = true
		}
	}
}

func TestViewerStripAddressing(t *testing.T) {
	area := rect{44, 200, 916, 285}
	for _, idx := range []int{0, 500, 999999} {
		first, cells, track := stripCells(area, 1000000, idx)
		if first > idx || first+len(cells) <= idx || len(cells) > 11 {
			t.Fatal("out of view")
		}
		for i, c := range cells {
			if got := stripHit(area, point{c.Left + 1, c.Top + 1}, 1000000, idx); got != i+first {
				t.Fatal(got)
			}
		}
		if got := stripHit(area, point{track.Left, track.Top}, 1000000, idx); got != 0 {
			t.Fatal("first")
		}
	}
}

func TestViewerDeckInteraction(t *testing.T) {
	paths, area := viewerFixture(t)
	orig := slices.Clone(paths)
	s := photoSequence(paths, 0)
	s.focus = true
	if err := s.prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	d := &catViewer.deck
	if !d.strip || d.stripBounds().Right == 0 {
		t.Fatal("missing strip")
	}
	key := func(k uintptr) { send(h, 0x100, k, 0) }
	key('L')
	if d.strip {
		t.Fatal("strip toggle")
	}
	key('L')
	_, cells, _ := stripCells(d.stripBounds(), len(paths), 0)
	cell := cells[1]
	send(h, 0x201, 1, uintptr(cell.Left+1)|uintptr(cell.Top+1)<<16)
	waitViewerDecoded(t, h)
	if catViewer.rating.path != paths[1] {
		t.Fatal("strip selection")
	}
	send(h, 0x20a, uintptr(60)<<16, 0)
	if catViewer.sequence.index != 1 {
		t.Fatal("partial wheel")
	}
	send(h, 0x20a, uintptr(60)<<16, 0)
	waitViewerDecoded(t, h)
	if catViewer.sequence.index != 0 {
		t.Fatal("wheel previous")
	}
	send(h, 0x20a, uintptr(120)<<16|8, 0)
	if catViewer.canvas.zoom <= 1 || !d.zoomRecorded || catViewer.sequence.index != 0 {
		t.Fatal("control zoom")
	}
	key('A')
	key('A')
	if d.order != deckOnce {
		t.Fatal("order")
	}
	key(0x74)
	for i := 1; i < 3; i++ {
		send(h, wmTimer, viewerSlideTimer, 0)
		waitViewerDecoded(t, h)
		if !d.playing || !catViewer.rating.hidden || catViewer.rating.path != paths[i] {
			t.Fatal("slide", i)
		}
	}
	send(h, wmTimer, viewerSlideTimer, 0)
	if d.playing || !slices.Equal(orig, catViewer.sequence.paths) {
		t.Fatal("end or sequence")
	}
	key(27)
	if err := s.prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h = catViewer.window
	waitViewerDecoded(t, h)
	key('G')
	waitViewerDecoded(t, h)
	if catViewer.sequence.index != 2 {
		t.Fatal("resume", catViewer.sequence.index, d.resume)
	}
	key(0x74)
	key('I')
	if d.info == nil || d.playing {
		t.Fatal("info did not pause playback")
	}
	before := d.info
	key(0x25)
	waitViewerDecoded(t, h)
	if d.info == nil || d.info == before || d.info.item.Path != paths[1] {
		t.Fatal("stale info")
	}
	select {
	case <-before.cancel:
	default:
		t.Fatal("old panel retained")
	}
	deadline := time.Now().Add(8 * time.Second)
	for d.info.result != nil && time.Now().Before(deadline) {
		send(h, wmTimer, viewerPanelTimer, 0)
		time.Sleep(10 * time.Millisecond)
	}
	if d.info.facts.composition == "" || len(d.info.facts.colors) == 0 {
		t.Fatal("analysis missing")
	}
	key(27)
	if d.info != nil || catViewer.window != h {
		t.Fatal("close drawer")
	}
	key('8')
	key(0x74)
	if d.playing {
		t.Fatal("unsaved rating must prevent autoplay")
	}
	plan.Safe = true
	send(h, wmTimer, viewerSlideTimer, 0)
	if catViewer.window != 0 || d.info != nil || d.thumbs != nil {
		t.Fatal("locked state")
	}
}

func TestViewerSharedZoom(t *testing.T) {
	paths, area := viewerFixture(t)
	if e := photoSequence(paths, 0).prepare(area, nil); e != nil {
		t.Fatal(e)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	send(h, 0x100, 'C', 0)
	c := catViewer.comparison
	if c == nil {
		t.Fatal("compare")
	}
	send(h, 0x20a, 120<<16, 0)
	if c.zoom != 1.25 {
		t.Fatal(c.zoom)
	}
	for _, b := range c.bounds {
		r := c.enlarge(b)
		if r.Right-r.Left <= b.Right-b.Left || r.Bottom-r.Top <= b.Bottom-b.Top {
			t.Fatal("linked zoom")
		}
	}
	send(h, 0x20a, uintptr(65536-120)<<16, 0)
	if c.zoom != 1 {
		t.Fatal("reset")
	}
	send(h, 0x100, 27, 0)
	if catViewer.comparison != nil || catViewer.window != h {
		t.Fatal("compare quit")
	}
}

// Exercise the custom overlays on a memory DC and move a hidden viewer
// between synthetic monitor bounds without changing the real display setup.
func TestViewerThemeAndDisplay(t *testing.T) {
	paths, area := viewerFixture(t)
	s := photoSequence(paths, 0)
	s.focus = true
	initStyle()
	defer freeStyle()
	if e := s.prepare(area, nil); e != nil {
		t.Fatal(e)
	}
	h := catViewer.window
	defer closePhotoViewer()
	waitViewerDecoded(t, h)
	d := &catViewer.deck
	screen, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, screen)
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(screen)
	defer gdi.NewProc("DeleteDC").Call(dc)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(screen, 960, 640)
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, bmp)
	defer gdi.NewProc("SelectObject").Call(dc, old)
	for i := range visualPresets {
		appearance.choosePreset(i)
		appearance.Language = i % 3
		darkUI = appearance.Theme == 2
		catViewer.rating.paint(dc)
		d.paint(dc)
		if len(d.thumbKeys) != 3 {
			t.Fatal("filmstrip", i)
		}
		tools := d.tools()
		for j, tool := range tools {
			if tool.box.Top < d.stripBounds().Bottom || tool.box.Bottom > catViewer.rating.layout().body.Top || j != 0 && tool.box.Left < tools[j-1].box.Right {
				t.Fatal("overlap", tool.box)
			}
		}
	}
	send(h, 0x100, 'I', 0)
	if d.info == nil {
		t.Fatal("info")
	}
	d.info.from = time.Now().Add(-time.Second)
	for i := range visualPresets {
		appearance.choosePreset(i)
		appearance.Language = i % 3
		d.info.paint(dc)
		b := d.info.bounds()
		if b.Right != 948 || b.Bottom != 628 || b.Left < 0 {
			t.Fatal("drawer", b)
		}
	}
	send(h, 0x100, 'I', 0)
	next := rect{-16000, -18000, -14720, -17280}
	displays.screens = []monitor{{"one", area}, {"two", next}}
	send(h, 0x100, 'N', 0)
	if windowBounds(h) != next || catViewer.canvas.w != 1280 || catViewer.canvas.h != 720 {
		t.Fatal("move", windowBounds(h))
	}
	send(h, 0x100, 'N', 0)
	if windowBounds(h) != area {
		t.Fatal("wrap")
	}
	send(h, 0x100, 'F', 0)
	if catViewer.canvas.zoom < 1 {
		t.Fatal("cover")
	}
	send(h, 0x100, 0x6a, 0)
	if catViewer.canvas.zoom != 1 {
		t.Fatal("fit")
	}
	worker := d.thumbs
	closePhotoViewer()
	select {
	case <-worker.done:
	case <-time.After(8 * time.Second):
		t.Fatal("thumbnails retained")
	}
}

func TestViewerHistoryPurge(t *testing.T) {
	paths, area := viewerFixture(t)
	protected := localProtection.Swap(true)
	defer localProtection.Store(protected)
	marker := dataPath(viewerPositionFile)
	for _, name := range []string{marker, marker + ".bak"} {
		if err := atomicJSON(name, rotationPathID(catKey(paths[1]))); err != nil {
			t.Fatal(err)
		}
	}
	s := photoSequence(paths, 0)
	if err := s.prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	if catViewer.deck.resume == "" || aiViewed.path == "" {
		t.Fatal("missing initial marker")
	}
	send(h, 0x100, 'I', 0)
	if catViewer.deck.info == nil {
		t.Fatal("missing info")
	}
	salonVisits.recent = []salonVisit{{digest: "sample"}}
	if err := privacyPurgeHistory(); err != nil {
		t.Fatal(err)
	}
	if catViewer.deck.resume != "" || aiViewed.path != "" || catViewer.deck.info != nil || len(salonVisits.recent) != 0 {
		t.Fatal("memory retained")
	}
	closePhotoViewer()
	check := func() {
		for _, f := range []string{marker, marker + ".bak"} {
			if _, e := os.Stat(f); !os.IsNotExist(e) {
				t.Fatal("stale position retained", e)
			}
		}
		if _, e := os.Stat(paths[0]); e != nil {
			t.Fatal("original touched", e)
		}
	}
	check()
	if err := atomicJSON(marker, "fixture"); err != nil {
		t.Fatal(err)
	}
	if err := atomicJSON(dataPath("reset-next.json"), map[string]bool{"Reset": true}); err != nil {
		t.Fatal(err)
	}
	if err := privacyResetOnStart(appBase); err != nil {
		t.Fatal(err)
	}
	check()
}
