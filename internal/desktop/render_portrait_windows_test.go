package desktop

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestHeadProtection(t *testing.T) {
	src := renderSize{2049, 1101}
	cases := []struct {
		dst            renderSize
		screens, faces []subjectBox
	}{
		{renderSize{2560, 720}, subjectScreens(rect{}, nil), []subjectBox{{.41, .02, .22, .43}}},
		{renderSize{721, 1281}, subjectScreens(rect{}, nil), []subjectBox{{.01, .03, .16, .27}, {.81, .64, .18, .35}}},
		{renderSize{4000, 1200}, []subjectBox{{0, 0, .48, 1}, {.52, .12, .48, .88}}, []subjectBox{{.38, .23, .24, .34}}},
		{renderSize{3840, 1080}, []subjectBox{{0, 0, .5, 1}, {.5, 0, .5, 1}}, []subjectBox{{.1, .08, .80, .8}}},
	}
	for i, c := range cases {
		f := frameSubjects(src, c.dst, subjectAnalysis{faces: c.faces}, c.screens)
		if !f.keepsHeads(src, c.dst, c.faces, c.screens) || f.to.w < 1 || f.to.h < 1 {
			t.Fatalf("%d: partial head %+v", i, f)
		}
		if i == 0 && f.from.y != 0 {
			t.Fatal("lost hair above forehead")
		}
		if i == 1 && (f.from.x != 0 || f.from.x+f.from.w != src.w) {
			t.Fatal("group edges cropped")
		}
		if i == 3 && f.to.x < 1920 && f.to.x+f.to.w > 1920 {
			t.Fatal("large face crosses seam")
		}
	}
	// This crop contains every face pixel but cuts away the hair.
	bad := subjectFrame{renderBox{0, 150, 1000, 700}, renderBox{0, 0, 1000, 700}}
	if bad.keepsHeads(renderSize{1000, 1000}, renderSize{1000, 700}, []subjectBox{{.4, .2, .2, .25}}, subjectScreens(rect{}, nil)) {
		t.Fatal("accepted hair crop")
	}
}

func TestHeadReviewLabel(t *testing.T) {
	const label = "头部贴边，请核对原图"
	center := subjectBox{.41, .32, .18, .24}
	if slices.Contains(portraitLabels([]subjectBox{center}), label) {
		t.Fatal("false edge warning")
	}
	for _, f := range []subjectBox{{.37, .02, .2, .2}, {.01, .31, .2, .2}, {.88, .32, .12, .16}, {.4, .8, .2, .2}} {
		tags := portraitLabels([]subjectBox{center, f})
		if !slices.Contains(tags, label) || !slices.Contains(tags, "合影") || !slices.Contains(portraitOnly(tags), label) {
			t.Fatal(tags)
		}
	}
}

func TestPortraitFullFrame(t *testing.T) {
	dir := renderTestSetup(t)
	path := filepath.Join(dir, "edge.png")
	im := image.NewRGBA(image.Rect(0, 0, 160, 320))
	draw.Draw(im, im.Bounds(), image.NewUniform(color.RGBA{30, 130, 20, 255}), image.Point{}, draw.Src)
	draw.Draw(im, image.Rect(0, 0, 160, 10), image.NewUniform(color.RGBA{250, 0, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(im, image.Rect(0, 310, 160, 320), image.NewUniform(color.RGBA{0, 0, 250, 255}), image.Point{}, draw.Src)
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(out, im); err != nil {
		t.Fatal(err)
	}
	if err = out.Close(); err != nil {
		t.Fatal(err)
	}
	screens := []monitor{{"wide", rect{-640, 0, 0, 360}}, {"vertical", rect{0, 0, 240, 600}}, {"square", rect{240, 30, 561, 351}}}
	check := func(size renderSize, read func(int, int) (int, int)) {
		from, to := renderLayout(renderSize{160, 320}, size, "portrait-blur")
		if from != (renderBox{0, 0, 160, 320}) || to.y < 1 || to.y+to.h >= size.h {
			t.Fatal("missing margins", from, to)
		}
		x := size.w / 2
		red, _ := read(x, to.y+3)
		_, blue := read(x, to.y+to.h-4)
		if red < 195 || blue < 195 {
			t.Fatalf("edge markers missing %v red=%d blue=%d", size, red, blue)
		}
	}
	for _, mode := range []string{"portrait-blur", "subject", "smart"} {
		e := renderApply(screens, photoSet{path}, RenderOptions{Mode: mode}, func(ms []monitor, paths []string) error {
			if len(paths) != len(ms) {
				t.Fatal(mode, "wrong number of screens")
			}
			for i, p := range paths {
				if p == path {
					t.Fatal("raw portrait passed to Windows")
				}
				img := renderRead(t, p)
				check(renderDisplay(ms[i]), func(x, y int) (int, int) { r, _, b, _ := img.At(x, y).RGBA(); return int(r >> 8), int(b >> 8) })
			}
			return nil
		})
		if e != nil {
			t.Fatal(mode, e)
		}
	}
	size := renderSize{480, 240}
	preview := previewPixels(path, 480, 240, true)
	frame := artDecode(artShot{path: path}, size, artOptions{Zoom: true})
	if !preview.protected || !frame.protected {
		t.Fatal("foreground can be zoomed")
	}
	for _, p := range [][]byte{preview.image, frame.pixels} {
		if len(p) != size.w*size.h*4 {
			t.Fatal("missing frame")
		}
		check(size, func(x, y int) (int, int) { i := (y*size.w + x) * 4; return int(p[i+2]), int(p[i]) })
	}
	if err := renderApply(screens, photoSet{path}, RenderOptions{Mode: "panorama", Subject: true, Portrait: true}, func(ms []monitor, paths []string) error {
		// The vertical monitor accommodates the largest foreground.
		img := renderRead(t, paths[1])
		check(renderDisplay(ms[1]), func(x, y int) (int, int) { r, _, b, _ := img.At(x, y).RGBA(); return int(r >> 8), int(b >> 8) })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
