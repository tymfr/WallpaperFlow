package desktop

import (
	"encoding/json"
	"math"
	"testing"
)

func TestRetouchReturnNeverRestoresSpot(t *testing.T) {
	s := rtCommercial
	s.Texture = [8]int{100}
	a := rtTextureSample{}
	for _, v := range []float64{-6, 6} {
		if a.finish(v, 0, 0, .6, 0, 0, &s) != 0 {
			t.Fatal("texture not restored", v)
		}
		a.repaired = .01
		if got := a.finish(v, 0, 0, .6, 0, 0, &s); math.Abs(got+.6*v) > .0001 {
			t.Fatal("restored a repaired pixel", got)
		}
		a.repaired = 0
	}
	if a.finish(40, 0, 0, .6, 0, 0, &s) == 0 {
		t.Fatal("restored a strong edge")
	}
}
func TestRetouchSelectiveSmoothing(t *testing.T) {
	const w = 40
	f, m, skin := make([]float32, w*w), make([]float32, w*w), make([]float32, w*w)
	for i := range f {
		skin[i] = 1
		f[i] = 140
		m[i] = 140
		if i%w > 20 {
			f[i] += float32(8 - 16*(i/2%2))
		}
	}
	energy := rtRoughness(f, m, skin, w, w, 4)
	flat := rtTextureSample{energy: float64(energy[810])}
	rough := rtTextureSample{energy: float64(energy[830])}
	if flat.amount(&rtCommercial) > .25 || rough.amount(&rtCommercial) < .95 {
		t.Fatal("adaptive", flat, rough)
	}
	s := rtCommercial
	s.Texture[rtAdaptive] = 0
	if flat.amount(&s) != rough.amount(&s) {
		t.Fatal("off")
	}
}
func TestRetouchNaturalContrast(t *testing.T) {
	s := rtCommercial
	a := rtTextureSample{energy: 60, light: 150}
	for _, d := range []float64{-3, 3} {
		got := d + a.finish(0, d, 0, 0, .92, 0, &s)
		if got/d < .60 || got/d > 1 {
			t.Fatal("micro contrast", got)
		}
	}
	for _, d := range []float64{-38, -12, -3, 0, 3, 12, 38} {
		correction := rtDodgeBurn(d, 150)
		if correction*d > 0 || math.Abs(correction) > math.Abs(d) || math.Abs(d) >= 30 && correction != 0 {
			t.Fatal("curve", d, correction)
		}
	}
	if rtDodgeBurn(-8, 150) <= 0 || rtDodgeBurn(8, 150) >= 0 || rtDodgeBurn(8, 252) != 0 {
		t.Fatal("dodge and burn shoulders")
	}
}
func TestRetouchTexturePresetRoundTrip(t *testing.T) {
	if len(rtNames) != len(rtPresets)+1 || rtPresets[0] != rtCommercial {
		t.Fatal("preset lookup")
	}
	e := rtEdit{Base: rtCommercial, Faces: map[int]rtSettings{2: rtDewy}}
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var got rtEdit
	if err = json.Unmarshal(b, &got); err != nil || got.settings(0) != rtCommercial || got.settings(2) != rtDewy {
		t.Fatal("settings", err)
	}
	var old rtSettings
	if err = json.Unmarshal([]byte(`{"Glow":45}`), &old); err != nil || old.Texture != [8]int{} {
		t.Fatal("legacy", err)
	}
}
