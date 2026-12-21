package photolab

import (
	"bytes"
	"math"
	"testing"
)

func TestProofAndExposure(t *testing.T) {
	src := []byte{75, 75, 75, 183, 255, 255, 255, 255}
	g := MatchGrade(Vision{Warmth: .2, Brightness: .8}, Vision{Brightness: .2})
	out := g.Proof(src, 100)
	if g.EV != 1.5 || out[2] <= out[0] || out[1] <= 75 || out[3] != 183 || src[1] != 75 || !bytes.Equal(src, g.Proof(src, 0)) {
		t.Fatal(g, out)
	}
	if g := MatchGrade(Vision{}, Vision{Brightness: math.NaN()}); g.EV != 0 {
		t.Fatal(g)
	}
	a := EXIF{ISO: 100, Shutter: 1.0 / 125, Aperture: 2}
	p := Retake{Speed: 250, Setup: Setup{Aperture: 4}}
	if EquivalentISO(a, p) != 800 || EquivalentISO(EXIF{}, p) != 0 {
		t.Fatal("invalid exposure conversion")
	}
}
