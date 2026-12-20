package photolab

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func visionFixture() *image.Gray {
	im := image.NewGray(image.Rect(0, 0, 120, 120))
	draw.Draw(im, image.Rect(28, 68, 52, 92), image.White, image.Point{}, draw.Src)
	return im
}

func TestVisionThirdsAndDepth(t *testing.T) {
	im := visionFixture()
	before := bytes.Clone(im.Pix)
	v := Analyze(im)
	if v.Confidence < .6 || v.Composition != "三分法" || v.Thirds < .9 || math.Abs(v.X-1.0/3) > .02 || math.Abs(v.Y-2.0/3) > .02 {
		t.Fatalf("anchor (%f, %f) evidence %f thirds %f %s", v.X, v.Y, v.Confidence, v.Thirds, v.Composition)
	}
	if v.Left >= v.X || v.Top >= v.Y || v.X >= v.Right || v.Y >= v.Bottom || v.Space < .8 {
		t.Fatalf("unexpected bounds %f %f %f %f space=%f", v.Left, v.Top, v.Right, v.Bottom, v.Space)
	}
	anchor := int(v.Y*float64(v.Rows))*v.Cols + int(v.X*float64(v.Cols))
	if v.Depth[anchor] != 2 || v.Depth[0] != 1 || v.Mask[anchor] != 255 || v.Mask[0] != 0 || v.Heat[anchor] <= v.Heat[0] {
		t.Fatal("expected the white region to stand out from the background")
	}
	if !bytes.Equal(before, im.Pix) {
		t.Fatal("Analyze modified source")
	}
	if !strings.Contains(strings.Join(v.Insights, ""), "估计") {
		t.Fatal("depth must be qualified")
	}
}

func TestVisionMirroredCompetingSubjects(t *testing.T) {
	im := visionFixture()
	draw.Draw(im, image.Rect(68, 68, 92, 92), image.White, image.Point{}, draw.Src)
	v := Analyze(im)
	if v.Symmetry < .99 || v.Composition != "对称构图" || v.Confidence != 0 || bytes.Count(v.Mask, []byte{255}) > 0 {
		t.Fatalf("equally salient shapes cannot imply one anchor: %s %.2f %.2f", v.Composition, v.Symmetry, v.Confidence)
	}
}

func TestVisionPhotometry(t *testing.T) {
	im := image.NewRGBA(image.Rect(13, 31, 113, 91))
	draw.Draw(im, im.Bounds(), image.Black, image.Point{}, draw.Src)
	draw.Draw(im, image.Rect(13, 31, 63, 91), image.White, image.Point{}, draw.Src)
	v := Analyze(im)
	if v.Light != "左侧较亮" || v.Shadows != .5 || v.Highlights != .5 || math.Abs(v.Brightness-.5) > 1e-5 || math.Abs(v.Contrast-1) > 1e-5 {
		t.Fatalf("unexpected light values: %s %.2f %.2f %.2f %.2f", v.Light, v.Shadows, v.Highlights, v.Brightness, v.Contrast)
	}
	for _, h := range [][256]uint32{v.Histogram, v.Red, v.Green, v.Blue} {
		if h[0] != 3000 || h[255] != 3000 {
			t.Fatal("lost pixels in histogram")
		}
	}
	if len(v.Palette) != 2 || v.Palette[0].Share != .5 || v.Palette[1].Share != .5 || v.Saturation != 0 || v.Warmth != .5 {
		t.Fatal("expected even split of neutral tones")
	}
	if len(v.Lines) != 1 || v.Composition != "垂直分割" || math.Abs(v.Lines[0].X1-.5) > .04 {
		t.Fatalf("split %s %v", v.Composition, v.Lines)
	}
}

func TestVisionDiagonal(t *testing.T) {
	im := image.NewGray(image.Rect(0, 0, 120, 120))
	for x := 0; x < 120; x++ {
		for y := 0; y < x; y++ {
			im.SetGray(x, y, color.Gray{255})
		}
	}
	v := Analyze(im)
	if len(v.Lines) == 0 || v.Composition != "对角线" || math.Abs(v.Lines[0].X1-v.Lines[0].Y1) > .07 || math.Abs(v.Lines[0].X2-v.Lines[0].Y2) > .07 {
		t.Fatalf("missed diagonal: %s %v", v.Composition, v.Lines)
	}
}

func TestVisionFlatOrMissing(t *testing.T) {
	raw := image.NewRGBA(image.Rect(0, 0, 2, 1))
	raw.SetRGBA(1, 0, color.RGBA{255, 255, 255, 0})
	if v := Analyze(raw); v.Histogram[127] != 2 {
		t.Fatal("hidden RGB affected alpha composition")
	}
	for _, im := range []image.Image{nil, image.NewGray(image.Rectangle{}), image.NewNRGBA(image.Rect(0, 0, 16, 16)), image.NewGray(image.Rect(0, 0, 1, 1)), image.NewUniform(color.RGBA{250, 15, 3, 255})} {
		v := Analyze(im)
		if v.Composition != "特征不足" || v.Confidence != 0 || v.Symmetry != 0 || len(v.Lines) > 0 || len(v.Insights) == 0 {
			t.Fatal("claimed detail on blank input")
		}
		if im != nil && !im.Bounds().Empty() && (v.Space != 1 || len(v.Palette) != 1) {
			t.Fatal("unexpected flat frame measurements")
		}
	}
	v := Analyze(image.NewUniform(color.RGBA{250, 15, 3, 255}))
	if v.Warmth < .9 || v.Saturation < .9 || v.Palette[0].R != 250 || v.Red[250] != 160*160 {
		t.Fatal("uniform red swatch")
	}
}

func TestVisionBoundedAndCacheable(t *testing.T) {
	rng := rand.New(rand.NewSource(89))
	for _, size := range []image.Point{{1, 900}, {300, 1}, {8, 8}, {31, 9}, {160, 160}, {400, 51}, {600, 1600}} {
		im := image.NewGray(image.Rectangle{Max: size})
		rng.Read(im.Pix)
		v := Analyze(im)
		n := v.Cols * v.Rows
		if n == 0 || n > 1600 || n != len(v.Mask) || n != len(v.Depth) || n != len(v.Heat) || len(v.Palette) > 5 || len(v.Lines) > 5 {
			t.Fatal("unbounded output")
		}
		var sum float64
		for i, s := range v.Palette {
			sum += s.Share
			if i > 0 && s.Share > v.Palette[i-1].Share {
				t.Fatal("palette order")
			}
		}
		if math.Abs(sum-1) > 1e-9 {
			t.Fatalf("palette lost pixels %f", sum)
		}
		for _, x := range []float64{v.X, v.Y, v.Left, v.Top, v.Right, v.Bottom, v.Confidence, v.Thirds, v.Symmetry, v.Space, v.Brightness, v.Contrast, v.Shadows, v.Highlights, v.Saturation, v.Warmth} {
			if !(x >= 0 && x <= 1) {
				t.Fatalf("invalid metric %v", x)
			}
		}
		for _, s := range v.Lines {
			for _, x := range []float64{s.X1, s.Y1, s.X2, s.Y2, s.Strength} {
				if !(x >= 0 && x <= 1) {
					t.Fatalf("invalid line %v", s)
				}
			}
		}
		var cached Vision
		b, err := json.Marshal(v)
		if err != nil || json.Unmarshal(b, &cached) != nil || !reflect.DeepEqual(v, cached) {
			t.Fatalf("cache round trip: %v", err)
		}
	}
}

func TestVisionConcurrent(t *testing.T) {
	im := visionFixture()
	want := Analyze(im)
	for i := 0; i < 5; i++ {
		t.Run("same frame", func(t *testing.T) {
			t.Parallel()
			if got := Analyze(im); !reflect.DeepEqual(got, want) {
				t.Fatal("analysis changed")
			}
		})
	}
}

func BenchmarkVision(b *testing.B) {
	im := visionFixture()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Analyze(im)
	}
}

func TestVisionGeometryEvidence(t *testing.T) {
	s := []Segment{{.05, .05, .95, .05, 1}, {.95, .05, .95, .94, 1}, {.05, .05, .05, .88, 1}}
	if !hasFrame(s) || hasFrame(s[:2]) || hasTriangle(s) {
		t.Fatal("expected open frame only")
	}
	s = []Segment{{.5, .1, .1, .9, .8}, {.5, .12, .9, .9, .8}, {.11, .9, .88, .91, .7}}
	if !hasTriangle(s) || hasFrame(s) {
		t.Fatal("expected near-closed triangle only")
	}
	s[0].X1 = .2
	if hasTriangle(s) {
		t.Fatal("should not extend broken endpoint")
	}
	v := Vision{X: visionGolden, Y: 1 - visionGolden, Confidence: 1, Lines: []Segment{{0, 1, .36, .64, .55}}}
	v.explainGeometry()
	got := strings.Join(v.Insights, " ")
	if !strings.Contains(got, "黄金分割") || !strings.Contains(got, "指向") {
		t.Fatal(got)
	}
	if pointsToAnchor([]Segment{{0, 0, 1, 1, .9}}, .5, .5) {
		t.Fatal("crossing the anchor is not pointing to it")
	}
}

func TestVisionColorEvidence(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 60, 60))
	draw.Draw(im, im.Bounds(), image.NewUniform(color.RGBA{255, 0, 0, 255}), image.Point{}, draw.Src)
	draw.Draw(im, image.Rect(0, 20, 60, 40), image.NewUniform(color.RGBA{0, 255, 255, 255}), image.Point{}, draw.Src)
	v := Analyze(im)
	if got := strings.Join(v.Insights, " "); !strings.Contains(got, "互补色") || !strings.Contains(got, "水平中轴") {
		t.Fatal(got)
	}
	gray := Analyze(visionFixture())
	if got := strings.Join(gray.Insights, " "); strings.Contains(got, "互补色") || !strings.Contains(got, "灰阶") {
		t.Fatal(got)
	}
	if h, ok := swatchHue(Swatch{B: 255}); !ok || h != 240 {
		t.Fatal("blue hue")
	}
	if _, ok := swatchHue(Swatch{R: 128, G: 129, B: 128}); ok {
		t.Fatal("near-gray hue is not reliable")
	}
}
