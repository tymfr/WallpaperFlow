package desktop

import (
	"runtime"
	"testing"
	"time"
)

func TestViewerSequenceSnapshot(t *testing.T) {
	paths := []string{"a", "b", "c"}
	s := photoSequence(paths, 1)
	paths[1] = "reordered"
	if s.paths[1] != "b" || s.at(1) != 2 || s.at(-1) != 0 {
		t.Fatal(s)
	}
	s.index = 2
	if s.at(1) != 0 {
		t.Fatal("end failed to wrap")
	}
	if photoSequence(nil, 0).at(1) != -1 || len(pageSequence(3, 3, nil).paths) != 0 {
		t.Fatal("invalid selection")
	}
}

func viewerFixture(t *testing.T) ([]string, rect) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	t.Cleanup(closePhotoViewer)
	var paths []string
	for _, key := range c.paths[:3] {
		paths = append(paths, c.rows[key].Path)
	}
	return paths, rect{-18000, -18000, -17040, -17360}
}

func waitViewerDecoded(t *testing.T, h uintptr) {
	t.Helper()
	limit := time.Now().Add(10 * time.Second)
	for catViewer.loading != nil && !catViewer.loading.failed && time.Now().Before(limit) {
		send(h, wmTimer, viewerLoadTimer, 0)
		time.Sleep(5 * time.Millisecond)
	}
	if catViewer.window != h || catViewer.loading != nil || catViewer.image == 0 {
		t.Fatal("viewer failed to decode")
	}
}

// Hidden HWND, app-private synthetic fixtures, no keyboard injection,
// desktop changes, real user profile or foreground activation.
func TestViewerBrowseAndUndo(t *testing.T) {
	paths, area := viewerFixture(t)
	s := photoSequence(paths, 0)
	if e := s.prepare(area, nil); e != nil {
		t.Fatal(e)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	n := catViewer.sequence.neighbor
	if n == nil || len(n.images) != 2 {
		t.Fatal("neighbor budget")
	}
	select {
	case <-n.done:
	case <-time.After(8 * time.Second):
		t.Fatal("neighbors stalled")
	}
	for _, path := range paths[1:] {
		if len(n.images[path]) != 1 {
			t.Fatal("neighbor missing")
		}
	}
	key := func(k uintptr) { send(h, 0x100, k, 0) }
	v := &catViewer.rating
	saved := v.source
	key('9')
	key('7')
	if !v.changed() {
		t.Fatal("typing did not stage rating")
	}
	if _, ok := personalRating(saved.Digest); ok {
		t.Fatal("typing committed")
	}
	old := confirmRatingDiscard
	defer func() { confirmRatingDiscard = old }()
	prompts := 0
	confirmRatingDiscard = func(owner uintptr, prompt string) bool {
		if owner != h || prompt == "" {
			t.Fatal("bad owner")
		}
		prompts++
		return prompts > 1
	}
	key(0x27)
	if prompts != 1 || v.path != paths[0] || v.value != 97 {
		t.Fatal("discarded on cancel")
	}
	key(13)
	if got, ok := personalRating(saved.Digest); !ok || got.Score != 97 || got.Original != saved.Original {
		t.Fatal("explicit rating", got)
	}
	key(0x27)
	if v.path != paths[1] || catViewer.loading == nil || catViewer.loading.thumb == nil || len(catViewer.loading.thumb.Pix) > 352*264*4 || windowBounds(h) != area {
		t.Fatal("wrong adjacent preview or monitor")
	}
	waitViewerDecoded(t, h)
	undo := v.undoButton()
	if undo.Right == 0 {
		t.Fatal("no undo")
	}
	send(h, 0x201, 1, uintptr(undo.Left+4)|uintptr(undo.Top+4)<<16)
	if _, ok := personalRating(saved.Digest); ok || catViewer.sequence.undo != nil || v.path != paths[1] {
		t.Fatal("cross-photo undo failed")
	}
	key('8')
	key('8')
	key(13)
	first := v.source
	key('7')
	key('1')
	key(13)
	v.undo(h)
	if got, ok := personalRating(first.Digest); !ok || got != first || v.value != 88 {
		t.Fatal("prior rating not restored", got)
	}
	key('3')
	key(0x25)
	if prompts != 2 || v.path != paths[0] {
		t.Fatal("explicit discard failed")
	}
	key(0x25)
	if v.path != paths[2] {
		t.Fatal("wrap failed")
	}
	waitViewerDecoded(t, h)
	latest := catViewer.sequence.neighbor
	key(27)
	if catViewer.window != 0 || catViewer.image != 0 || catViewer.token != 0 || len(catViewer.cached.pixels) > 0 || catViewer.sequence.paths != nil || catViewer.sequence.neighbor != nil {
		t.Fatal("retained viewer state")
	}
	select {
	case <-latest.done:
	case <-time.After(5 * time.Second):
		t.Fatal("preloading survived close")
	}
}

func TestViewerPrivacyAndReview(t *testing.T) {
	paths, area := viewerFixture(t)
	s := photoSequence(paths, 0)
	s.review = map[string]string{paths[0]: "changed"}
	if e := s.prepare(area, nil); e != nil {
		t.Fatal(e)
	}
	h := catViewer.window
	deadline := time.Now().Add(5 * time.Second)
	for catViewer.loading != nil && !catViewer.loading.failed && time.Now().Before(deadline) {
		send(h, wmTimer, viewerLoadTimer, 0)
		time.Sleep(5 * time.Millisecond)
	}
	if catViewer.image != 0 || catViewer.loading == nil || !catViewer.loading.failed || catViewer.loading.thumb != nil || catViewer.sequence.neighbor != nil {
		t.Fatal("unverified review image exposed")
	}
	closePhotoViewer()
	s.review = nil
	if e := s.prepare(area, nil); e != nil {
		t.Fatal(e)
	}
	stop := catViewer.loading.stop
	h = catViewer.window
	send(h, 0x100, '8', 0)
	old := vaultState.locked
	defer func() { vaultState.locked = old }()
	vaultState.locked = true
	send(h, wmTimer, viewerLoadTimer, 0)
	if catViewer.window != 0 || len(catViewer.sequence.paths) != 0 || s.prepare(area, nil) == nil {
		t.Fatal("locked viewer")
	}
	select {
	case <-stop:
	default:
		t.Fatal("decoder still active after lock")
	}
}

func TestViewerStaleUndo(t *testing.T) {
	paths, area := viewerFixture(t)
	if e := photoSequence(paths, 0).prepare(area, nil); e != nil {
		t.Fatal(e)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	v := &catViewer.rating
	v.set(h, 93)
	v.save(h, false)
	if e := savePhotoRating(v.path, v.source, 77, false); e != nil {
		t.Fatal(e)
	}
	v.undo(h)
	if got, ok := personalRating(v.source.Digest); !ok || got.Score != 77 {
		t.Fatal("overwrote newer correction")
	}
}

func TestViewerRapidNavigation(t *testing.T) {
	paths, area := viewerFixture(t)
	if e := photoSequence(paths, 1).prepare(area, nil); e != nil {
		t.Fatal(e)
	}
	h := catViewer.window
	for range 14 {
		stale := catViewer.loading
		send(h, 0x100, 0x27, 0)
		if stale != nil {
			select {
			case <-stale.stop:
			default:
				t.Fatal("previous request still active")
			}
		}
	}
	waitViewerDecoded(t, h)
	if catViewer.rating.path != paths[0] || aiViewed.path != paths[0] {
		t.Fatal("stale decoder published")
	}
	_, next, _ := catViewer.sequence.controls(catViewer.canvas.w, catViewer.canvas.h)
	send(h, 0x201, 1, uintptr(next.Left+4)|uintptr(next.Top+4)<<16)
	if catViewer.rating.path != paths[1] {
		t.Fatal("navigation button missed")
	}
	waitViewerDecoded(t, h)
	send(h, 0x100, '9', 0)
	previous := confirmRatingDiscard
	defer func() { confirmRatingDiscard = previous }()
	confirmRatingDiscard = func(uintptr, string) bool { closePhotoViewer(); return true }
	send(h, 0x100, 0x25, 0)
	if catViewer.window != 0 || catViewer.sequence.paths != nil {
		t.Fatal("lock reopened viewer")
	}
}
