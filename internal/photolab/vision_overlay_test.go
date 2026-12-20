package photolab

import (
	"bytes"
	"math"
	"testing"
)

func TestVisionOverlayIndependentLayers(t *testing.T) {
	v := Analyze(visionFixture())
	v.Light = "下方较亮"
	v.Lines = []Segment{{0, 0, 1, 1, .8}}
	w, h := 209, 107
	original := bytes.Repeat([]byte{10, 28, 65, 95}, w*h)
	for flag := uint32(1); flag <= LayerLight; flag <<= 1 {
		out := bytes.Clone(original)
		Overlay(out, w, h, v, flag, .8)
		if bytes.Equal(out, original) {
			t.Errorf("layer %#x is empty", flag)
		}
		for i := 3; i < len(out); i += 4 {
			if out[i] != original[i] {
				t.Fatalf("layer %#x overwrote alpha", flag)
			}
		}
	}
}

func TestVisionOverlayBGRAAndOrientation(t *testing.T) {
	const w, h = 40, 80
	out := make([]byte, w*h*4)
	v := Vision{Cols: 2, Rows: 2, Depth: []byte{1, 2, 3, 0}}
	Overlay(out, w, h, v, LayerDepth, 1)
	if out[0] <= out[2] || out[(w-1)*4+1] <= out[(w-1)*4+2] || out[(h-1)*w*4+2] <= out[(h-1)*w*4] || out[(h*w-1)*4] != 0 {
		t.Fatal("expected blue at top left, green top right, orange bottom left, no color in unknown cells")
	}
	clear(out)
	v.Palette = []Swatch{{R: 255, Share: 1}}
	Overlay(out, w, h, v, LayerPalette, .5)
	if out[0] != 0 || out[1] != 0 || out[2] < 100 || out[2] > 103 {
		t.Fatalf("incorrect red contribution: %v", out[:4])
	}
}

func TestVisionOverlayNoEvidence(t *testing.T) {
	original := bytes.Repeat([]byte{14, 95, 186, 255}, 100*80)
	out := bytes.Clone(original)
	v := Vision{Light: "亮度均衡", Rows: 40, Cols: 40, Heat: []byte{100}, Depth: []byte{2}, Mask: []byte{255}, Confidence: 1}
	Overlay(out, 100, 80, v, LayerHeat|LayerContour|LayerLight|LayerDepth|LayerPalette|LayerLines, 1)
	Overlay(out, 100, 80, v, LayerThirds, 0)
	Overlay(out, 100, 80, v, LayerGolden, math.NaN())
	Overlay(out, 100, 80, v, 0, 1)
	Overlay(out[:50], 100, 80, v, 511, 1)
	Overlay(out, math.MaxInt, math.MaxInt, v, 511, 1)
	Overlay(out, 0, 1, v, 511, 1)
	if !bytes.Equal(out, original) {
		t.Fatal("invalid or unsupported layer modified pixels")
	}
}

func TestVisionOverlayMultiLayer(t *testing.T) {
	v := Analyze(visionFixture())
	v.Lines = []Segment{{0, 1, 1, 0, 1}, {0, 1, 0, 0, 1}, {math.NaN(), 0, .5, .5, .3}}
	for _, s := range []string{"左侧较亮", "右侧较亮", "上方较亮", "下方较亮"} {
		v.Light = s
		for _, size := range [][2]int{{1, 1}, {1, 71}, {113, 1}, {50, 90}, {400, 190}} {
			w, h := size[0], size[1]
			a, b := make([]byte, w*h*4+8), make([]byte, w*h*4+8)
			Overlay(a, w, h, v, 511, 1)
			Overlay(b, w, h, v, 511, 1)
			if !bytes.Equal(a, b) || !bytes.Equal(a[w*h*4:], make([]byte, 8)) {
				t.Fatal("non-deterministic or out-of-frame drawing")
			}
		}
	}
}

func BenchmarkVisionOverlay(b *testing.B) {
	out := make([]byte, 800*500*4)
	v := Analyze(visionFixture())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		Overlay(out, 800, 500, v, 511, .75)
	}
}
