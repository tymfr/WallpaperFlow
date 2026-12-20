package desktop

import (
	"bytes"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestSubjectFraming(t *testing.T) {
	landscape := renderSize{1800, 1000}
	portrait := renderSize{480, 960}
	screen := subjectScreens(rect{}, nil)
	neutral := frameSubjects(landscape, portrait, subjectAnalysis{}, screen)
	if neutral.from != (renderBox{650, 0, 500, 1000}) {
		t.Fatal(neutral)
	}
	var art subjectAnalysis
	art.weights[12*24+20] = 1
	focus := frameSubjects(landscape, portrait, art, screen)
	if focus.from.x < 1100 || focus.from.x > 1300 {
		t.Fatal("missed subject", focus)
	}
	// A pair of distant faces forces a wider view and blurred padding.
	faces := []subjectBox{{.09, .3, .1, .2}, {.8, .34, .1, .2}}
	frame := frameSubjects(landscape, portrait, subjectAnalysis{faces: faces}, screen)
	if frame.from.x > 162 || frame.from.x+frame.from.w < 1620 || frame.to.h >= portrait.h {
		t.Fatal("lost a face", frame)
	}
	// Icon strip along the left should stay clear of the subject.
	f := frameSubjects(landscape, portrait, subjectAnalysis{faces: []subjectBox{{.3, .35, .05, .08}}}, screen)
	if x := (540. - float64(f.from.x)) / float64(f.from.w); x < .16 || x > .8 {
		t.Fatal("icon overlap", f, x)
	}
	// With no aspect ratio mismatch the seam still requires a slight zoom-out.
	span := []subjectBox{{0, 0, .5, 1}, {.5, 0, .5, 1}}
	g := frameSubjects(landscape, landscape, subjectAnalysis{faces: []subjectBox{{.46, .25, .08, .24}}}, span)
	if left, right := float64(g.to.x)+float64(g.to.w)*.46, float64(g.to.x)+float64(g.to.w)*.54; left < 900 && right > 900 {
		t.Fatal("face at seam", g)
	}
}

func TestSubjectNative(t *testing.T) {
	source := os.Getenv("WF_CROP_FIXTURE")
	if source == "" {
		return
	}
	dir := renderTestSetup(t)
	original, e := os.ReadFile(source)
	if e != nil {
		t.Fatal(e)
	}
	photo, e := png.Decode(bytes.NewReader(original))
	if e != nil {
		t.Fatal(e)
	}
	// NASA public-domain astronaut fixture, duplicated at opposite sides.
	pair := image.NewRGBA(image.Rect(0, 0, 1152, 512))
	draw.Draw(pair, image.Rect(0, 0, 512, 512), photo, image.Point{}, draw.Src)
	draw.Draw(pair, image.Rect(640, 0, 1152, 512), photo, image.Point{}, draw.Src)
	path := filepath.Join(dir, "双人合照.png")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = png.Encode(f, pair); e != nil {
		t.Fatal(e)
	}
	f.Close()
	src, e := renderOpen(path, true)
	if e != nil {
		t.Fatal(e)
	}
	faces, e := detectSubjects(src)
	src.close()
	if e != nil || len(faces) != 2 {
		t.Fatal("expected two faces", faces, e)
	}
	t.Logf("YuNet found %d faces", len(faces))
	var current photoSet
	apply := func(_ []monitor, paths []string) error { current = paths; return nil }
	screens := []monitor{{"L", rect{-540, 0, 0, 960}}, {"R", rect{0, 100, 960, 640}}}
	if e = renderApply(screens, photoSet{path}, RenderOptions{Mode: "subject"}, apply); e != nil {
		t.Fatal(e)
	}
	if len(current) != 2 || current[0] == current[1] || renderRead(t, current[0]).Bounds() != image.Rect(0, 0, 540, 960) {
		t.Fatal("wrong screen mapping", current)
	}
	before := current[0]
	if e = renderApply(screens, photoSet{path}, RenderOptions{Mode: "subject"}, apply); e != nil || before != current[0] {
		t.Fatal("cache miss", e)
	}
	if e = renderApply(screens, photoSet{path}, RenderOptions{Mode: "panorama", Subject: true}, apply); e != nil {
		t.Fatal(e)
	}
	for i, p := range current {
		if p == path || p == before {
			t.Fatal("did not apply panorama", p)
		}
		img := renderRead(t, p)
		b := img.Bounds()
		var sum uint64
		for y := 0; y < b.Dy(); y += 20 {
			for x := 0; x < b.Dx(); x += 20 {
				r, g, b, _ := img.At(x, y).RGBA()
				sum += uint64(r + g + b)
			}
		}
		if sum < 500000 {
			t.Fatal("empty monitor", i)
		}
	}
	if check, e := os.ReadFile(source); e != nil || !bytes.Equal(original, check) {
		t.Fatal("source changed", e)
	}
	renderPruneForBudget()
	for _, p := range current {
		if _, e := os.Stat(p); e != nil {
			t.Fatal("active cache file missing", e)
		}
	}
}
