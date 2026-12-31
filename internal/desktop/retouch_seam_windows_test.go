package desktop

import (
	"math"
	"os"
	"testing"
)

func TestRetouchSeamPhoto(t *testing.T) {
	path := os.Getenv("WF_SEAM")
	if path == "" {
		t.Skip("optional portrait")
	}
	p, err := rtLoad(path, rtEdit{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.faces) != 1 || p.seg == nil {
		t.Fatal("portrait detection")
	}
	for _, s := range []rtSettings{rtCommercial, rtLook(1), rtLook(2), rtLook(3)} {
		on, _ := p.render(rtEdit{Base: s}, false, 0)
		s.Body = rtBodyDefaults
		s.Body.Off = true
		off, _ := p.render(rtEdit{Base: s}, false, 0)
		var peak, energy, total float64
		for y := 530; y < 650; y++ {
			for x := 779; x < 937; x++ {
				j := 4 * (y*p.size.w + x)
				for c := range 3 {
					d := func(i int) float64 { return float64(on[i+c]) - float64(off[i+c]) }
					total += math.Abs(d(j))
					for _, k := range []int{4, 4 * p.size.w} {
						v := math.Abs(d(j) - d(j-k))
						peak = max(peak, v)
						energy += v * v
					}
				}
			}
		}
		t.Log(s.Beauty.Kind, peak, energy, total)
		// Bound abrupt changes in the added correction while retaining meaningful coverage.
		if energy > 125000 {
			t.Fatal("excessive neck gradient", energy)
		}
		if total < 200000 {
			t.Fatal("missing coordination")
		}
	}
}

func TestRetouchContinuousBodyWeights(t *testing.T) {
	g := rtBodyMap{w: 80, h: 30, step: 4, pixels: make([]rtRegion, 80*30)}
	for k := range g.pixels {
		r := rtRegion{owner: 1, part: rtNeck, confidence: 255}
		if k%80 >= 40 {
			r.part = rtShoulder
		}
		if k%80 >= 65 {
			r.owner = 2
			r.part = rtHand
		}
		g.pixels[k] = r
	}
	var m rtMesh
	m[152].y = 500
	g.weights = g.feather([]rtMesh{m, m})
	prev := float32(1)
	for x := 120; x < 260; x++ {
		w := g.weightsAt(15*g.w+x/4, x, 60)
		if w[rtHand] != 0 {
			t.Fatal("another person affected weights")
		}
		if x < 200 && (w[rtNeck] > prev+.001 || prev-w[rtNeck] > .04 || w[rtNeck]+w[rtShoulder] < .99) {
			t.Fatal("abrupt boundary", x, w)
		}
		prev = w[rtNeck]
	}
	if prev > .01 {
		t.Fatal("region did not change")
	}
}
