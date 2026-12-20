package desktop

import (
	"slices"
	"testing"
)

func TestRenderLayout(t *testing.T) {
	wide := renderSize{1920, 1080}
	portrait := renderSize{1080, 1920}
	for _, tc := range []struct {
		mode     string
		src, dst renderSize
		from, to renderBox
	}{
		{"fit", wide, portrait, wide.box(), renderBox{0, 656, 1080, 608}},
		{"blur", portrait, wide, portrait.box(), renderBox{656, 0, 608, 1080}},
		{"fill", wide, portrait, renderBox{656, 0, 608, 1080}, portrait.box()},
		{"smart", portrait, wide, renderBox{0, 656, 1080, 608}, wide.box()},
		{"center", renderSize{16, 24}, wide, renderBox{0, 0, 16, 24}, renderBox{952, 528, 16, 24}},
		{"center", wide, portrait, renderBox{420, 0, 1080, 1080}, renderBox{0, 420, 1080, 1080}},
		{"fill", renderSize{3840, 2160}, renderSize{3440, 1440}, renderBox{0, 276, 3840, 1607}, renderBox{0, 0, 3440, 1440}},
	} {
		from, to := renderLayout(tc.src, tc.dst, tc.mode)
		if from != tc.from || to != tc.to {
			t.Errorf("%s got %v->%v want %v->%v", tc.mode, from, to, tc.from, tc.to)
		}
	}
}

func TestRenderSmartCrop(t *testing.T) {
	s := renderSize{96, 96}
	pixels := make([]byte, 96*96*4)
	wide := renderSize{1920, 1080}
	crop := renderBox{640, 0, 640, 1080}
	if got := renderSmartCrop(wide, crop, pixels, s); got != crop {
		t.Errorf("flat scene moved to %v", got)
	}
	// A saturated cluster near the upper right should attract both crops.
	for y := 6; y < 18; y++ {
		for x := 76; x < 88; x++ {
			pixels[(y*s.w+x)*4+2] = 245
		}
	}
	h := renderSmartCrop(wide, crop, pixels, s)
	if h.x < 1050 || h.x+h.w > wide.w {
		t.Fatalf("lost rightmost subject: %v", h)
	}
	v := renderSmartCrop(renderSize{1080, 1920}, renderBox{0, 640, 1080, 640}, pixels, s)
	if v.y > 170 || v.y < 0 {
		t.Fatalf("lost top subject: %v", v)
	}
}

func TestRenderRank(t *testing.T) {
	queue := []string{"low", "other", "wide", "land", "port", "port2", "big", "extra"}
	sizes := map[string]renderSize{
		"low": {640, 360}, "other": {600, 600}, "wide": {3440, 1440}, "land": {1920, 1080},
		"port": {1080, 1920}, "port2": {1080, 1920}, "big": {3840, 2160},
	}
	original := slices.Clone(queue)
	order := renderRank(queue, photoSet{"port"}, []renderSize{{1080, 1920}, {3440, 1440}, {3840, 2160}}, func(s string) renderSize { return sizes[s] })
	if !slices.Equal(queue, original) {
		t.Fatal("source queue mutated")
	}
	expected := []string{"port2", "wide", "big", "low", "other", "land", "port", "extra"}
	if !slices.Equal(order, expected) {
		t.Fatal("unexpected order", order)
	}
}

func TestRenderBlurAndMix(t *testing.T) {
	data := make([]byte, 32*32*4)
	i := (16*32 + 16) * 4
	data[i] = 255
	renderSoften(data, renderSize{32, 32})
	if data[i] >= 10 || data[i-4] == 0 || data[i+3] != 255 {
		t.Fatal("unexpected blur", data[i-4:i+4])
	}
	out := make([]byte, 4)
	renderMix(out, []byte{0, 128, 255, 255}, []byte{200, 100, 0, 255}, 128)
	if !slices.Equal(out, []byte{100, 114, 128, 255}) {
		t.Fatal(out)
	}
}
