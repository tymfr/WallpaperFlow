package desktop

import (
	"os"
	"testing"
)

func TestRetouchContour(t *testing.T) {
	p := rtPhoto{size: renderSize{100, 1}, src: make([]byte, 400)}
	for _, reverse := range []bool{false, true} {
		x, s := 50, 1
		if reverse {
			s = -1
		}
		mask := make([]float32, 100)
		for d := -45; d <= 45; d++ {
			i := x + d*s
			if d < 0 {
				mask[i] = 1
			}
			v := byte(182)
			if d >= 16 || d == 5 {
				v = 22
			}
			for c := range 3 {
				p.src[4*i+c] = v
			}
		}
		p.traceSkin(mask, x, s, x, 0, s, 0, -45, 45, 600)
		if mask[x+10*s] < .8 || mask[x+5*s] != 0 || mask[x+17*s] != 0 {
			t.Fatal("skin, strand or background", reverse)
		}
	}
}

func TestRetouchContourCrop(t *testing.T) {
	path := os.Getenv("WF_CONTOUR")
	if path == "" {
		t.Skip("optional cropped cheek")
	}
	p, err := rtLoad(path, rtEdit{})
	if err != nil {
		t.Fatal(err)
	}
	if p.seg == nil || p.size.w < 680 || p.size.h < 750 {
		t.Fatal(p.size)
	}
	var recovered, lines int
	// The cropped screenshot has no full mesh. Simulate a 22px shortfall
	// on each scanline using the visible dark background as a reference.
	for y := 380; y < 715; y++ {
		edge := 505
		for edge < 650 && p.src[(p.size.w*y+edge)*4+2] > 115 {
			edge++
		}
		if edge >= 650 || edge < 550 {
			continue
		}
		x := edge - 22
		mask := make([]float32, p.size.w)
		for i := 0; i < x; i++ {
			mask[i] = 1
		}
		p.traceSkin(mask, x, 1, x, y, 1, 0, -48, 60, 1000)
		if mask[edge-12] > .2 {
			recovered++
		}
		if mask[edge+8] > 0 {
			t.Fatal("background spill", y)
		}
		lines++
	}
	t.Log("recovered", recovered, lines)
	if lines < 200 || recovered < lines*9/10 {
		t.Fatal("insufficient edge recovery")
	}
}
