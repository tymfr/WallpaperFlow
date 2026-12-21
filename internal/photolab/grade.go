package photolab

import "math"

// Grade describes a bounded preview in display RGB. It is never written to EXIF.
type Grade struct{ EV, Contrast, Warmth, Saturation float64 }

func clampGrade(x, limit float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return 0
	}
	return min(limit, max(-limit, x))
}

// MatchGrade uses the brightness ratio with a small black floor. It estimates
// a starting point for editing, not the physical exposure of either scene.
func MatchGrade(ref, shot Vision) Grade {
	return Grade{
		EV:         clampGrade(2.2*math.Log2((ref.Brightness+.04)/(shot.Brightness+.04)), 1.5),
		Contrast:   clampGrade(1.6*(ref.Contrast-shot.Contrast), .35),
		Warmth:     clampGrade(ref.Warmth-shot.Warmth, .23),
		Saturation: clampGrade(ref.Saturation-shot.Saturation, .45),
	}
}

// Proof returns a fresh BGRA buffer. Apply contrast around middle gray, protect
// highlights with a shoulder and preserve alpha for the native preview.
func (g Grade) Proof(src []byte, percent int) []byte {
	dst := append([]byte(nil), src...)
	if percent <= 0 || g == (Grade{}) {
		return dst
	}
	p := float64(min(percent, 100)) / 100
	gain := math.Exp2(clampGrade(g.EV, 1.5) * p / 2.2)
	contrast := 1 + clampGrade(g.Contrast, .35)*p
	temp := clampGrade(g.Warmth, .23) * p * 125
	sat := 1 + clampGrade(g.Saturation, .45)*p
	for i := 0; i+3 < len(dst); i += 4 {
		b, y, r := float64(src[i]), float64(src[i+1]), float64(src[i+2])
		l := b*.0722 + y*.7152 + r*.2126
		for c, v := range [3]float64{b, y, r} {
			x := ((l+(v-l)*sat)*gain-128)*contrast + 128 + float64(c-1)*temp
			if x > 235 && gain > 1 {
				x = 235 + 20*(x-235)/(x-215)
			}
			dst[i+c] = byte(math.Round(min(255, max(0, x))))
		}
	}
	return dst
}

// EquivalentISO holds metered scene brightness constant for the new settings.
// Zero means that the exposure triangle is incomplete.
func EquivalentISO(ex EXIF, p Retake) int {
	if ex.ISO <= 0 || !(ex.Shutter > 0 && ex.Aperture > 0 && p.Speed > 0 && p.Setup.Aperture > 0) {
		return 0
	}
	v := float64(ex.ISO) * ex.Shutter * float64(p.Speed) * math.Pow(p.Setup.Aperture/ex.Aperture, 2)
	if !(v >= 1 && v <= 409600) {
		return 0
	}
	return int(math.Round(v))
}
