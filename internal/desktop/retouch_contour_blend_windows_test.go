package desktop

import (
	"math"
	"os"
	"testing"
)

func TestRetouchContourLines(t *testing.T) {
	const w, h = 96, 96
	p := rtPhoto{size: renderSize{w, h}, src: make([]byte, 4*w*h)}
	for _, vertical := range []bool{true, false} {
		mask := make([]float32, w*h)
		proposal := make([]float32, len(mask))
		for i := range mask {
			x, y := i%w, i/w
			if vertical {
				x, y = y, x
			}
			if x < 72 && x != 51 {
				for c := range 3 {
					p.src[4*i+c] = 180
				}
				if y != 48 {
					proposal[i] = .9
				}
			} else {
				for c := range 3 {
					p.src[4*i+c] = 0
				}
			}
		}
		p.blendContour(mask, proposal, 0, 0, w, h, 1400)
		for i, v := range mask {
			x, y := i%w, i/w
			if vertical {
				x, y = y, x
			}
			if x >= 72 || x == 51 {
				if v != 0 {
					t.Fatal("background or hair leakage")
				}
				continue
			}
			if y == 48 && v < .72 {
				t.Fatal("unfilled line", v)
			}
		}
	}
}

func TestRetouchContourRedBox(t *testing.T) {
	path := os.Getenv("WF_RED_BOX")
	if path == "" {
		t.Skip("optional red box")
	}
	p, err := rtLoad(path, rtEdit{})
	if err != nil {
		t.Fatal(err)
	}
	const l, top, w, h = 1320, 370, 230, 330
	if p.size.w < l+w || p.size.h < top+h {
		t.Fatal(p.size)
	}
	mask := make([]float32, w*h)
	proposal := make([]float32, len(mask))
	edges := make([]int, h)
	for y := range h {
		x := 50
		for x < w-1 && p.src[4*((top+y)*p.size.w+l+x)+2] > 120 {
			x++
		}
		if x < 90 || x >= w-10 {
			t.Fatal("edge", x, y)
		}
		edges[y] = x
		seed := x - 34
		for j := 0; j < seed; j++ {
			mask[y*w+j] = 1
		}
		copy(proposal[y*w:(y+1)*w], mask[y*w:(y+1)*w])
		p.traceSkin(proposal, y*w+seed, 1, l+seed, top+y, 1, 0, -45, 45, 1600)
	}
	jump := func(a []float32) float64 {
		var v float64
		for y := 1; y < h; y++ {
			for x := edges[y] - 28; x < edges[y]-8; x++ {
				d := float64(a[y*w+x] - a[(y-1)*w+x])
				v += math.Abs(d)
			}
		}
		return v
	}
	before := jump(proposal)
	p.blendContour(mask, proposal, l, top, w, h, 1600)
	after := jump(mask)
	t.Log("row variation", before, after)
	var n int
	for y, x := range edges {
		if mask[y*w+x+8] > 0 {
			t.Fatal("background", y)
		}
		if mask[y*w+x-16] > .2 {
			n++
		}
	}
	if after >= before*.6 || n < h*8/10 {
		t.Fatal("edge continuity", n)
	}
}
