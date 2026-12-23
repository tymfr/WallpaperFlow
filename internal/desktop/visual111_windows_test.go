package desktop

import (
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestVisual111Reencoded(t *testing.T) {
	dir := renderTestSetup(t)
	scene := image.NewRGBA(image.Rect(0, 0, 720, 480))
	for y := range 480 {
		for x := range 720 {
			c := color.RGBA{byte(35 + x/5), byte(182 - y/4 + x/15), byte(204 - x/6), 255}
			if (x-410)*(x-410)+(y-180)*(y-180) < 108*108 {
				c = color.RGBA{byte(120 + x/6), byte(55 + y/5), 25, 255}
			}
			if y > 310+x/6 {
				c = color.RGBA{byte(60 + x/12), byte(y/4 + x/8), 35, 255}
			}
			scene.SetRGBA(x, y, c)
		}
	}
	index := func(img image.Image, name string, quality int) catalogRow {
		t.Helper()
		path := filepath.Join(dir, name)
		file, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if quality == 0 {
			err = png.Encode(file, img)
		} else {
			err = jpeg.Encode(file, img, &jpeg.Options{Quality: quality})
		}
		if e := file.Close(); e != nil || err != nil {
			t.Fatal(e, err)
		}
		row, e := catBuild(dir, catFile{path: path})
		if e != nil || row.Broken {
			t.Fatal(e, row.Broken)
		}
		return row
	}
	origin := index(scene, "origin.png", 0)
	scaled := image.NewRGBA(image.Rect(0, 0, 360, 240))
	for y := range 240 {
		for x := range 360 {
			c := scene.RGBAAt(2*x, 2*y)
			c.R += 9
			c.G += 6
			scaled.SetRGBA(x, y, c)
		}
	}
	copies := []catalogRow{index(scene, "compressed.jpg", 48), index(scaled, "smaller.jpg", 77)}
	target := makePrint111(&origin)
	others := map[string]print111{origin.Digest: target}
	for _, r := range copies {
		if r.Digest == origin.Digest {
			t.Fatal("expected a new content digest")
		}
		others[r.Digest] = makePrint111(&r)
	}
	hits := newVisual111(others).candidates(origin.Digest, target, 3)
	if len(hits) != 2 || hits[0].Digest == hits[1].Digest {
		t.Fatalf("re-encoded or scaled candidate missing: %v", hits)
	}
	for _, h := range hits {
		if h.Digest == origin.Digest || h.Score <= 0 || h.Score > 100 {
			t.Fatal(h)
		}
	}
	t.Logf("JPEG and resized with exposure edit: %d / %d", hits[0].Score, hits[1].Score)
}

func testPrint111() print111 {
	p := print111{Width: 1500, Height: 1000, Hash: 0x149e1ab2191530fa}
	for i := range p.Vector {
		p.Vector[i] = byte(i * 4)
	}
	return p
}

func TestVisual111Boundaries(t *testing.T) {
	src := testPrint111()
	if makePrint111(nil).valid() || makePrint111(&catalogRow{CatalogItem: CatalogItem{Broken: true, Width: 800, Height: 600}}).valid() {
		t.Fatal("missing photo")
	}
	for _, q := range []print111{{}, {Width: 1, Height: -3}, {Width: 1 << 29, Height: 1}, {Width: 20000, Height: 20000}} {
		if q.valid() {
			t.Fatal(q)
		}
	}
	seven, eight, wrongShape, recoloured, flat, patch := src, src, src, src, src, src
	seven.Hash ^= 0x0003000300030001
	eight.Hash ^= 0x0003000300030003
	wrongShape.Height = 2000
	for i := range src.Vector {
		recoloured.Vector[i] += 22
		flat.Vector[i] = 100
	}
	patch.Vector[0] = 123
	photos := map[string]print111{"self": src, "b": src, "a": src, "seven": seven, "eight": eight, "portrait": wrongShape, "wrong-colour": recoloured, "flat": flat, "patch": patch, "invalid": {}}
	v := newVisual111(photos)
	if hits := v.candidates("self", src, 20); len(hits) != 3 || hits[0] != (similar111{"a", 100}) || hits[1].Digest != "b" || hits[2].Digest != "seven" || hits[2].Score >= 100 {
		t.Fatal(hits)
	}
	if hits := v.candidates("self", src, 1); len(hits) != 1 || hits[0].Digest != "a" {
		t.Fatal(hits)
	}
	if len(v.candidates("", src, 0))+len(v.candidates("", src, -1))+len(v.candidates("", flat, 1))+len(v.candidates("", print111{}, 1)) > 0 {
		t.Fatal("invalid query")
	}
}

func TestVisual111Scale(t *testing.T) {
	photos := make(map[string]print111)
	rng := rand.New(rand.NewPCG(15, 23))
	p := testPrint111()
	for i := range 20000 {
		item := p
		item.Hash = rng.Uint64()
		photos[fmt.Sprintf("id%05d", i)] = item
	}
	v := newVisual111(photos)
	for i := range 1000 {
		key := fmt.Sprintf("id%05d", i)
		q := photos[key]
		q.Hash ^= 0x0100080000300040
		hits := v.candidates("other", q, 3)
		if len(hits) == 0 || hits[0].Digest != key {
			t.Fatal(i, hits)
		}
	}
	for k := range photos {
		photos[k] = p
	}
	v = newVisual111(photos)
	hits := v.candidates("id00000", p, 20000)
	if len(hits) != bucketLimit111-1 || !slices.Equal(hits, newVisual111(photos).candidates("id00000", p, 20000)) {
		t.Fatal("unbounded or nondeterministic hot bands", len(hits))
	}
}
