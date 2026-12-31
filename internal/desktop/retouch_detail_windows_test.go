package desktop

import (
	"math"
	"testing"
)

func TestRetouchStrandAndGaps(t *testing.T) {
	const w = 100
	lum, mask, skin := make([]float32, w*w), make([]float32, w*w), make([]float32, w*w)
	for i := range lum {
		lum[i], mask[i], skin[i] = 165, 1, 1
		if i%w == 48 || i%w == 52 {
			lum[i] = 37
		}
	}
	lum[2020] = 47
	var m rtMesh
	m[10] = rtXY{50, 0}
	m[152] = rtXY{50, 99}
	rtFringe(&m, w, w, w, lum, mask, skin, rtDewy)
	if mask[2048] != 0 || mask[2052] != 0 || mask[2050] != 1 || mask[2020] != 1 {
		t.Fatal("strand isolation", mask[2048], mask[2050], mask[2020])
	}
	avg := rtSkinMean(lum, skin, w, w, 4)
	if math.Abs(float64(avg[2050])-165) > .01 {
		t.Fatal("hair contaminated skin", avg[2050])
	}
}
func TestRetouchEyeFalloff(t *testing.T) {
	var m rtMesh
	m[33] = rtXY{10, 35}
	m[133] = rtXY{70, 35}
	m[145] = rtXY{40, 40}
	a := rtLids(&m, 100, 100)
	if a[3540] != 0 || a[5140] < .98 || a[9040] != 0 {
		t.Fatal("eye placement")
	}
	s := rtDewy
	s.Values[1] = 100
	a1 := (rtTextureSample{}).bands(8, -2, -10, 1, 1, &s)
	a2 := (rtTextureSample{}).bands(-8, -2, -10, 1, 1, &s)
	if a1 != a2 || a1 <= (rtTextureSample{}).bands(8, -2, -10, 0, 1, &s) {
		t.Fatal("texture or shadow", a1, a2)
	}
	for _, k := range []float64{-12, 12} {
		if k*(k+(rtTextureSample{}).bands(0, k, 0, 0, 1, &s)) <= 0 {
			t.Fatal("inverted contrast")
		}
	}
}
