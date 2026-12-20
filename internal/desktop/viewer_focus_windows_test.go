package desktop

import (
	"photo-rotator/internal/photolab"
	"strings"
	"testing"
)

func TestFocusCaptionPerPhoto(t *testing.T) {
	stale, next := make(chan photolab.EXIF, 1), make(chan photolab.EXIF, 1)
	c := viewerCaption{pending: stale}
	c = viewerCaption{pending: next}
	stale <- photolab.EXIF{Camera: "Previous"}
	if c.poll() {
		t.Fatal("stale EXIF")
	}
	next <- photolab.EXIF{Camera: "Body\r\nname", Lens: "Prime", Aperture: 1.8, Focal: 85}
	if !c.poll() || c.camera != "Body name   /   Prime" || !strings.Contains(c.settings, "85 mm") || !strings.Contains(c.settings, "F1.8") || strings.Contains(c.settings, "ISO") || c.poll() {
		t.Fatal(c)
	}
	stale2 := make(chan photolab.EXIF, 1)
	stale2 <- photolab.EXIF{}
	c.pending = stale2
	if !c.poll() || c.camera != "" || c.settings != "" {
		t.Fatal("stale caption on missing EXIF")
	}
}

func TestFocusViewerNative(t *testing.T) {
	paths, area := viewerFixture(t)
	if err := photoSequence(paths, 0).prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	send(h, 0x100, 'M', 0)
	if !catViewer.sequence.focus {
		t.Fatal("focus mode")
	}
	send(h, wmTimer, ratingTimer, 0)
	if !catViewer.rating.hidden {
		t.Fatal("idle tools")
	}
	send(h, 0x200, 0, 1)
	if catViewer.rating.hidden {
		t.Fatal("wake tools")
	}
	send(h, 0x100, 0x27, 0)
	waitViewerDecoded(t, h)
	if !catViewer.sequence.focus || catViewer.rating.path != paths[1] {
		t.Fatal("navigation")
	}
	send(h, 0x100, 'M', 0)
	if catViewer.sequence.focus {
		t.Fatal("full tools")
	}
	plan.Safe = true
	send(h, viewerCaptionReady, 0, 0)
	if catViewer.window != 0 || catViewer.rating.caption.pending != nil {
		t.Fatal("protected caption not cleared")
	}
}
