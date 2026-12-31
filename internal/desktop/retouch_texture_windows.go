package desktop

import "math"

const (
	rtReturn = iota
	rtAdaptive
	rtContrast
	rtDB
	rtPores
	rtShape
	rtColor
	rtShine
)

var rtTextureNames = [8]string{"纹理回填", "自适应磨皮", "微反差", "双曲线修复", "毛孔保留", "立体感", "自然肤色", "油光抑制"}

var rtCommercial = rtSettings{
	Values: [6]int{68, 85, 52, 36, 72, 38}, Zone: [6]int{75, 36, 86, 45, 55, 65}, Feather: 75,
	Repair: [3]int{92, 82, 64}, Glow: 38, Detail: [8]int{60, 50, 55, 18, 95, 80, 75, 65},
	Texture: [8]int{85, 90, 80, 60, 75, 85, 85, 50},
}

// Measure spatially coherent middle-band variation. Pores and sensor noise
// are in the finer residual, not evidence that the skin needs smoothing.
func rtRoughness(fine, mid, skin []float32, w, h, r int) []float32 {
	field := make([]float32, len(fine))
	for i, f := range fine {
		d := f - mid[i]
		field[i] = min(144, d*d)
	}
	return rtSkinMean(field, skin, w, h, r)
}

type rtTextureSample struct {
	energy, repaired, light float64
}

// Strength is driven by the neighbourhood, not the brightness of a single pore.
func (a rtTextureSample) amount(s *rtSettings) float64 {
	return 1 - .88*float64(s.Texture[rtAdaptive])*.01*(1-rtClip((a.energy-1)/42))
}

// Signed dodge and burn curves meet at neutral. Protect deep contours and
// near-clipped highlights; neither curve acts on the high-frequency residual.
func rtDodgeBurn(delta, light float64) float64 {
	x := math.Abs(delta)
	gain := .62
	if delta > 0 {
		gain = .48
	}
	return -delta * gain * rtClip(x/2) * rtClip((30-x)/16) * rtClip((light-18)/45) * rtClip((245-light)/45)
}

// Only put back detail actually removed at this location. A repaired pixel
// must never receive the original blemish, even at maximum texture return.
func (a rtTextureSample) finish(detail, uneven, shadow, hi, med, broad float64, s *rtSettings) float64 {
	t := s.Texture
	amount := a.amount(s)
	clean := rtClip((18-math.Abs(detail))/10) * rtClip((16-math.Abs(uneven))/10)
	if a.repaired > 0 {
		clean = 0
	}
	pores := rtClip((10-math.Abs(detail))/6) * clean
	lost := amount * hi * detail * (1 - pores*float64(t[rtPores])*.008)
	back := lost * clean * float64(t[rtReturn]) * .01
	micro := rtClip((11-math.Abs(uneven))/8) * float64(t[rtContrast]) * .008
	medium := amount * med * uneven * (1 - micro)
	structure := float64(t[rtShape]) * .009 * rtClip(math.Abs(shadow)/12)
	base := amount * broad * (1 - structure)
	curve := float64(t[rtDB]) * .01 * (1 - base) * (1 - structure)
	return back - lost - medium - base*shadow + curve*rtDodgeBurn(shadow, a.light)
}

// Roll off isolated bright patches more than the surrounding diffuse light.
func rtSheen(light, peak, delta, weight float64, s *rtSettings) float64 {
	shine := float64(s.Texture[rtShine]) * .01 * rtClip((light-160)/55) * rtClip((delta-2)/9)
	return rtGlow(light, peak, weight, s.Glow)*(1-shine) - weight*shine*min(6, max(0, delta*.32))*rtClip((252-peak)/25)
}
