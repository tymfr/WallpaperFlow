package photolab

import "math"

// Retake is a proposed exercise. Its settings never fill in the original EXIF.
type Retake struct {
	Kit             Kit
	Setup           Setup
	Example, Scenic bool
	Speed           int // minimum shutter speed, 1/Speed seconds
	Side            int // position relative to photographer, -1 left, +1 right
}

func PlanRetake(ex EXIF, v Vision, kits []Kit, scenic bool) Retake {
	goal := ex
	if !(goal.Focal > 0 || goal.Equivalent > 0) {
		goal.Equivalent = 85
		if scenic {
			goal.Equivalent = 28
		}
	}
	if goal.Aperture <= 0 && scenic {
		goal.Aperture = 8
	}
	p := Retake{Scenic: scenic}
	i := Recommend(kits, goal)
	if i < 0 {
		p.Kit = Kit{Camera: "35 mm", Lens: "24–105 mm", Crop: 1, Min: 24, Max: 105, Wide: 4}
		p.Example = true
	} else {
		p.Kit = kits[i]
	}
	p.Setup = Suggest(p.Kit, goal)
	if scenic && !(ex.Distance > 0 && ex.Equivalent > 0) {
		// Aim at the hyperfocal plane as one starting point for static scenes.
		if optics, err := Simulate(p.Kit, p.Setup); err == nil {
			p.Setup.Distance = min(10000, max(p.Setup.Focal/1000+.01, optics.Hyperfocal))
		}
	}
	p.Speed = 250
	if scenic {
		p.Speed = 60
	}
	for _, step := range []int{60, 125, 250, 500, 1000, 2000, 4000, 8000} {
		if float64(p.Speed) >= p.Setup.Focal*p.Kit.Crop {
			break
		}
		p.Speed = max(p.Speed, step)
	}
	switch v.Light {
	case "左侧较亮":
		p.Side = -1
	case "右侧较亮":
		p.Side = 1
	}
	return p
}

// Match contains distances between measured properties, not aesthetic scores.
// A negative framing value means no single visual center could be measured.
type Match struct {
	Framing, Color, Light                                   int
	DX, DY, Space, Warmth, Saturation, Brightness, Contrast float64 // practice minus reference
}

// Mean shift in intensity needed to align normalized distributions. Works
// for differently sized reference and practice images.
func histogramDistance(a, b *[256]uint32) float64 {
	var na, nb float64
	for i := range a {
		na += float64(a[i])
		nb += float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	var area, diff float64
	for i := 0; i < 255; i++ {
		diff += float64(a[i])/na - float64(b[i])/nb
		area += math.Abs(diff)
	}
	return area / 255
}

func CompareStudy(a, b Vision) Match {
	m := Match{Framing: -1, DX: b.X - a.X, DY: b.Y - a.Y, Space: b.Space - a.Space, Warmth: b.Warmth - a.Warmth, Saturation: b.Saturation - a.Saturation, Brightness: b.Brightness - a.Brightness, Contrast: b.Contrast - a.Contrast}
	similarity := func(d float64) int { return int(math.Round(100 * (1 - visionUnit(d)))) }
	if a.Confidence > 0 && b.Confidence > 0 {
		m.Framing = similarity(.65*math.Min(1, 2*math.Hypot(m.DX, m.DY)) + .2*math.Abs(m.Space) + .15*math.Abs(b.Symmetry-a.Symmetry))
	}
	rgb := (histogramDistance(&a.Red, &b.Red) + histogramDistance(&a.Green, &b.Green) + histogramDistance(&a.Blue, &b.Blue)) / 3
	m.Color = similarity(.5*rgb + .3*math.Abs(m.Saturation) + .2*math.Min(1, math.Abs(m.Warmth)*2))
	m.Light = similarity(.4*histogramDistance(&a.Histogram, &b.Histogram) + .35*math.Abs(m.Brightness) + .25*math.Abs(m.Contrast))
	return m
}
