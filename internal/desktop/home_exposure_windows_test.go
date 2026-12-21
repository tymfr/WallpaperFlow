package desktop

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"photo-rotator/internal/photolab"
)

// Attach a tiny EXIF packet to a copy of a bundled sample. No user photos.
func exposureFixture(t *testing.T, jpg []byte, iso, aperture, denominator, mm uint32) []byte {
	t.Helper()
	if len(jpg) < 2 || jpg[0] != 255 || jpg[1] != 216 {
		t.Fatal("JPEG required")
	}
	data := make([]byte, 8+2+4*12+4+24)
	copy(data, "II")
	le := binary.LittleEndian
	le.PutUint16(data[2:], 42)
	le.PutUint32(data[4:], 8)
	le.PutUint16(data[8:], 4)
	for i, tag := range []uint16{0x829a, 0x829d, 0x8827, 0x920a} {
		entry := data[10+i*12:]
		le.PutUint16(entry, tag)
		le.PutUint32(entry[4:], 1)
		if tag == 0x8827 {
			le.PutUint16(entry[2:], 3)
			le.PutUint16(entry[8:], uint16(iso))
			continue
		}
		le.PutUint16(entry[2:], 5)
		at := []uint32{62, 70, 0, 78}[i]
		le.PutUint32(entry[8:], at)
		le.PutUint32(data[at:], []uint32{1, aperture, 0, mm}[i])
		le.PutUint32(data[at+4:], []uint32{denominator, 10, 0, 1}[i])
	}
	header := append([]byte{255, 216, 255, 225, 0, byte(len(data) + 8)}, []byte("Exif\x00\x00")...)
	return append(append(header, data...), jpg[2:]...)
}

func TestHomeExposureText(t *testing.T) {
	for _, tc := range []struct {
		e    photolab.EXIF
		want string
	}{
		{photolab.EXIF{ISO: 400, Aperture: 2.8, Shutter: 1. / 500, Focal: 85, Equivalent: 127}, "ISO 400  ·  f/2.8  ·  1/500 s  ·  85 mm"},
		{photolab.EXIF{Aperture: 8, Shutter: 2.5, Focal: 24.5}, "f/8  ·  2.5 s  ·  24.5 mm"},
		{photolab.EXIF{ISO: 100}, "ISO 100"},
		{photolab.EXIF{Equivalent: 50, Camera: "Camera"}, ""},
	} {
		if got := exposureText(tc.e); got != tc.want {
			t.Fatalf("got %q, want %q", got, tc.want)
		}
	}
}

func TestHomeExposurePanels(t *testing.T) {
	deskSession(t)
	prior, handle := flow, mainWindow
	defer func() { flow, mainWindow = prior, handle }()
	mainWindow = 0
	flow = flowView{}
	sample, err := welcomeArt.ReadFile("welcome/1.jpg")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	save := func(name string, data []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a := save("a.jpg", exposureFixture(t, sample, 400, 28, 500, 85))
	b := save("b.jpg", exposureFixture(t, sample, 100, 80, 125, 35))
	empty := save("no-data.jpg", []byte{255, 216, 255, 217, 0, 0, 0, 0})
	wait := func(s *homeShot) {
		deadline := time.Now().Add(3 * time.Second)
		for !s.done && time.Now().Before(deadline) {
			s.poll()
			time.Sleep(time.Millisecond)
		}
		if !s.done {
			t.Fatal("pending EXIF")
		}
	}
	left, right := &flow.shots[0], &flow.shots[1]
	left.load(a, 1)
	right.load(b, 1)
	wait(left)
	wait(right)
	if left.text != "ISO 400  ·  f/2.8  ·  1/500 s  ·  85 mm" || right.text != "ISO 100  ·  f/8  ·  1/125 s  ·  35 mm" {
		t.Fatal(left.text, right.text)
	}
	left.load(a, 1)
	if !left.done || left.pending != nil || left.poll() {
		t.Fatal("idle repaint or reload")
	}
	left.load(empty, 1)
	if left.text != "" || left.done {
		t.Fatal("stale caption")
	}
	wait(left)
	if left.text != "" || !strings.Contains(right.text, "35 mm") {
		t.Fatal("cross-panel contamination")
	}
	save("b.jpg", exposureFixture(t, sample, 800, 20, 1000, 50))
	right.load(b, 2)
	wait(right)
	if !strings.Contains(right.text, "ISO 800") {
		t.Fatal("same path updated", right.text)
	}
	stale := make(chan string, 1)
	stale <- "old"
	*left = homeShot{path: a, modified: 1, pending: stale}
	left.load(b, 2)
	wait(left)
	if left.text != right.text {
		t.Fatal("late result replaced new caption")
	}
	prefs.Safety = true
	drawHomeMetadata(0, rect{}, b, right)
	if *right != (homeShot{}) {
		t.Fatal("exposed private metadata")
	}
}

func TestHomeExposureLayout(t *testing.T) {
	for _, width := range []int32{224, 365, 465, 466, 590, 738, 846, 1920} {
		panel := rect{17, 5, 17 + width, 480}
		row := overviewScoreBounds(panel)
		after := row.Right
		if width >= 466 {
			after = min(panel.Right-100, row.Right+267)
		}
		for _, size := range []int32{110, 216, 288} {
			b := exposureBounds(panel, after, size)
			area := homeExposureArea(panel)
			if b.Left < area.Left || b.Top < area.Top || b.Right > area.Right || b.Bottom > area.Bottom || b.Left >= b.Right {
				t.Fatal(width, size, b)
			}
			if b.Bottom > row.Top && (b.Left <= after || b.Right > panel.Right-82) {
				t.Fatal("overlap", width, b)
			}
			// Reserve the screen-number badge on the right. A long exposure
			// can need its own row even at the default single-panel width.
			fits := panel.Right-after >= size+9+82
			if fits != (b.Bottom > row.Top) {
				t.Fatal("wrong row", width, size, b)
			}
		}
	}
}

func TestHomeExposureChoices(t *testing.T) {
	deskSession(t)
	prior, screen, oldRenderer := flow, mainWindow, renderer
	defer func() { flow, mainWindow, renderer = prior, screen, oldRenderer }()
	flow, mainWindow, renderer = flowView{}, 0, nil
	e := photolab.EXIF{ISO: 400, Aperture: 2.8, Shutter: .002, Focal: 85}
	for hidden, want := range map[uint8]string{15: "", 14: "ISO 400", 13: "f/2.8", 11: "1/500 s", 7: "85 mm", 5: "f/2.8  ·  85 mm"} {
		if got := exposureSelection(e, hidden); got != want {
			t.Fatal(hidden, got)
		}
	}
	appearance.ExposureMode = 1
	p := rect{30, 40, 330, 460}
	drawHomeMetadata(0, p, "example.jpg", &flow.shots[0])
	if flow.shots[0] != (homeShot{}) {
		t.Fatal("off-hover EXIF read")
	}
	appearance.ExposureMode = 2
	flow.shots[0] = homeShot{path: "example.jpg", text: "old"}
	drawHomeMetadata(0, p, "example.jpg", &flow.shots[0])
	if flow.shots[0] != (homeShot{}) {
		t.Fatal("disabled EXIF retained")
	}

	appearance.ReduceMotion = true
	for _, protected := range []bool{false, true} {
		c := deskPreview{file: "old.jpg", w: 1, h: 1, pixels: []byte{1, 2, 3, 4}, protected: protected}
		flowLoad(&c, "new.jpg", 1, 1, false)
		if (len(flowFrame(&c)) != 0) == protected {
			t.Fatal("unsafe transition", protected)
		}
	}
}
