package desktop

import (
	"image"
	"image/color"
	"runtime"
	"testing"
	"time"
)

func TestStudioPhotoTargets(t *testing.T) {
	u := &studioUI{tab: adPicks, cards: make([]aiCard, 20), pick: 11}
	if u.photoAt(point{182, 130}) != 9 || u.photoAt(point{820, 111}) != 11 ||
		u.photoAt(point{730, 300}) != -1 || u.photoAt(point{820, 32}) != -1 {
		t.Fatal("tile, preview or non-image hit")
	}
	u.editing = true
	if u.photoAt(point{182, 130}) != -1 || u.photoAt(point{820, 111}) != 11 {
		t.Fatal("tag editor preview")
	}
	u.editing = false
	u.tab = adTaste
	if u.photoAt(point{820, 111}) != -1 {
		t.Fatal("not a photo tab")
	}
	u.tab = adSearch
	u.cards = u.cards[:5]
	u.pick = 3
	if u.photoAt(point{532, 130}) != 1 || u.photoAt(point{532, 405}) != -1 {
		t.Fatal("two-column layout")
	}
}

func TestStudioPreviewDecode(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	path := catTestPNG(t, t.TempDir(), "preview.png", 640, 360, color.RGBA{215, 49, 26, 255})
	run := func(path string, stop bool) viewerResult {
		t.Helper()
		job := &viewerLoad{stop: make(chan struct{}), result: make(chan viewerResult), initial: catViewport{w: 320, h: 180}}
		done := make(chan struct{})
		go func() { defer close(done); job.decode(path, framingSetting{}) }()
		var result viewerResult
		if stop {
			close(job.stop)
		} else {
			select {
			case result = <-job.result:
			case <-time.After(10 * time.Second):
				close(job.stop)
				t.Fatal("decode stalled")
			}
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("canceled decoder blocked")
		}
		return result
	}
	run(path, true)
	if bad := run(path+".missing", false); bad.err == nil {
		bad.dispose()
		t.Fatal("missing image accepted")
	} else {
		bad.dispose()
	}
	good := run(path, false)
	defer good.dispose()
	if good.err != nil || good.image.h == 0 || good.token == 0 || len(good.raster.pixels) != 320*180*4 || good.raster.pixels[2] < 200 {
		t.Fatal("invalid first screen", good.err)
	}
}

// Exercise a late result without switching desktops or presenting a viewer.
func TestStudioPreviewCancelAndReopen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	area := rect{-18000, -18000, -17360, -17640}
	defer closePhotoViewer()
	makeJob := func(path string) *viewerLoad {
		t.Helper()
		if err := registerCatalogViewer(); err != nil {
			t.Fatal(err)
		}
		j := &viewerLoad{thumb: image.NewRGBA(image.Rect(0, 0, 16, 9)), stop: make(chan struct{}), result: make(chan viewerResult)}
		catViewer.loading = j
		if err := createPhotoWindow(path, area, renderSize{640, 360}); err != nil {
			t.Fatal(err)
		}
		j.initial = catViewer.canvas
		return j
	}
	a, b := c.rows[c.paths[0]].Path, c.rows[c.paths[1]].Path
	first := makeJob(a)
	send(catViewer.window, 0x100, 27, 0)
	select {
	case <-first.stop:
	default:
		t.Fatal("closing the placeholder did not cancel")
	}
	second := makeJob(b)
	done := make(chan struct{})
	go func() { defer close(done); first.decode(a, framingSetting{}) }()
	go second.decode(b, framingSetting{Mode: "fit"})
	deadline := time.Now().Add(15 * time.Second)
	for catViewer.loading != nil && !second.failed && time.Now().Before(deadline) {
		send(catViewer.window, wmTimer, viewerLoadTimer, 0)
		time.Sleep(5 * time.Millisecond)
	}
	if catViewer.loading != nil || catViewer.image == 0 || aiViewed.path != b || catViewer.rating.path != b || len(catViewer.cached.pixels) == 0 {
		t.Fatal("wrong or missing preview")
	}
	send(catViewer.window, 0x100, 27, 0)
	if catViewer.cached.pixels != nil || catViewer.window != 0 || catViewer.token != 0 {
		t.Fatal("viewer resources retained")
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("late decoder blocked")
	}
}
