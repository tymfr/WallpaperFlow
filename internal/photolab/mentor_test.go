package photolab

import (
	"math"
	"testing"
)

func TestRetakeGear(t *testing.T) {
	ex := EXIF{Equivalent: 90, Focal: 90, Aperture: 2.8, Distance: 4}
	kit := []Kit{{Camera: "A", Lens: "Long", Crop: 1, Min: 200, Max: 600, Wide: 4}, {Camera: "B", Lens: "Mid", Crop: 1.5, Min: 30, Max: 70, Wide: 2}}
	p := PlanRetake(ex, Vision{Light: "左侧较亮"}, kit, false)
	if p.Kit != kit[1] || p.Side != -1 || p.Setup.Distance != 4 || p.Setup.Aperture < 2 || p.Setup.Focal != 60 || p.Example {
		t.Fatal(p)
	}
	for _, scenic := range []bool{true, false} {
		p := PlanRetake(EXIF{}, Vision{}, nil, scenic)
		if !p.Example || p.Scenic != scenic || p.Side != 0 || p.Speed <= 0 {
			t.Fatal(p)
		}
		optics, err := Simulate(p.Kit, p.Setup)
		if err != nil || scenic && math.Abs(optics.Hyperfocal-p.Setup.Distance) > .0001 {
			t.Fatal("bad setup", p, optics, err)
		}
	}
}

func TestMentorEvidence(t *testing.T) {
	a := Vision{X: .2, Y: .3, Confidence: .9, Brightness: .6, Contrast: .6, Space: .2, Saturation: .2, Warmth: .3}
	a.Red[62] = 500
	a.Blue[49] = 500
	a.Green[86] = 500
	a.Histogram[49] = 500
	b := a
	b.Green[86] = 4
	if m := CompareStudy(a, b); m.Framing != 100 || m.Color != 100 || m.Light != 100 {
		t.Fatal("sample size", m)
	}
	b.X, b.Warmth, b.Brightness = .7, .8, .9
	b.Red[62], b.Red[220] = 0, 500
	b.Histogram[49], b.Histogram[200] = 0, 500
	m, n := CompareStudy(a, b), CompareStudy(b, a)
	if m.Framing >= 100 || m.Color >= 100 || m.Light >= 100 || m.Light != n.Light || m.Color != n.Color || m.Framing != n.Framing || m.DX != -n.DX {
		t.Fatal(m, n)
	}
	b.Confidence = 0
	if CompareStudy(a, b).Framing != -1 {
		t.Fatal("unreliable center")
	}
}
