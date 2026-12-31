package desktop

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
)

func TestRetouchLab(t *testing.T) {
	for r := 0; r < 256; r += 17 {
		for g := 0; g < 256; g += 17 {
			for b := 0; b < 256; b += 17 {
				p := []byte{byte(b), byte(g), byte(r)}
				l, x, y := rtLab(p)
				var out [3]byte
				rtFromLab(out[:], l, x, y)
				for i, v := range out {
					if math.Abs(float64(v)-float64(p[i])) > 1 {
						t.Fatal("Lab", p, out)
					}
				}
			}
		}
	}
}

func TestRetouchMatchControls(t *testing.T) {
	src := rtProfile{53, 16, 20, 6, 10, 350}
	m := rtMatch{Target: rtProfile{80, 12, 9, 1, 3, 560}, Strength: 85}
	base := rtLook(1).Beauty
	for id := range 4 {
		b := base
		m.Channels = [4]bool{}
		m.Channels[id] = true
		a := m.adapt(src, &b)
		if (b.Knobs[7] != base.Knobs[7]) != (id == 0) || (a.lightMix > 0) != (id == 1) || (b.Knobs[2] != base.Knobs[2]) != (id == 2) || (a.colorMix > 0) != (id == 3) {
			t.Fatal("coupled controls", id, b, a)
		}
	}
	m.Channels = [4]bool{true, true, true, true}
	x, y := base, base
	a, c := m.adapt(src, &x), m.adapt(m.Target, &y)
	if a == c || x == y || a.light > 14 || math.Abs(a.b) > 12 {
		t.Fatal("per face adaptation")
	}
	m.Strength = 0
	z := base
	if m.adapt(src, &z) != (rtAdjust{}) || base != z {
		t.Fatal("disabled match")
	}
}

func TestRetouchMatchBatch(t *testing.T) {
	s := rtLook(1)
	s.Match = rtMatch{rtProfile{65, 18, 9, 4, 6, 700}, 80, [4]bool{true, true, true, true}}
	var u rtUI
	u.items = []rtItem{{Selected: true}, {Selected: false}, {Selected: true, Edit: rtEdit{Local: []rtPass{{Free: true}}, Faces: map[int]rtSettings{1: rtNatural}}}}
	u.applySelected(s, rtOptions{})
	if u.items[0].Edit.Base != s || u.items[1].Edit.Base == s || u.items[2].Edit.settings(1) != s || len(u.items[2].Edit.Local) != 1 {
		t.Fatal("selection")
	}
	raw, err := json.Marshal(s)
	if err != nil || bytes.Contains(raw, []byte("Path")) {
		t.Fatal("non-portable preset")
	}
}

func TestRetouchStyleSeparation(t *testing.T) {
	var sample [3][3]float64
	for i := range 3 {
		s := rtLook(i + 1)
		p := []byte{126, 158, 195}
		s.Beauty.grade(p, 160, 166, .9, rtAdjust{})
		l, a, b := rtLab(p)
		sample[i] = [3]float64{l, a, b}
	}
	t.Log("Lab", sample)
	for i := 0; i < 3; i++ {
		for j := i + 1; j < 3; j++ {
			d := 0.0
			for k := range 3 {
				v := sample[i][k] - sample[j][k]
				d += v * v
			}
			if math.Sqrt(d) < 5 {
				t.Fatal("styles too close", i, j, d)
			}
		}
	}
}
