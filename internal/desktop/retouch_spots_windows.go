package desktop

import "math"

// Compare each dark candidate with concentric rings. A crease or hair normally
// crosses the ring on two sides. Keep those structures out of spot replacement.
func (p *rtPhoto) repairSpots(dst []byte, lum, coverage, skin []float32, w, h, l, t int, scale float64, strength [3]int) {
	base := rtBlur(lum, w, h, max(1, int(scale*.002)))
	surround := rtBlur(base, w, h, max(3, int(scale*.021)))
	radii := [3]int{max(3, int(scale*.007)), max(5, int(scale*.015)), max(8, int(scale*.028))}
	for i, amount := range coverage {
		coverage[i] = 0
		if amount <= 0 || surround[i]-lum[i] < 5 {
			continue
		}
		x, y := i%w, i/w
		for _, r := range radii {
			if x < r || y < r || x+r >= w || y+r >= h {
				break
			}
			d := int(float64(r)*.707 + .5)
			offsets := [8]int{-r, r, -r * w, r * w, -d*w - d, d*w + d, -d*w + d, d*w - d}
			var color [3]float64
			sum, sq, texture := 0., 0., 0.
			count := 0
			for _, off := range offsets {
				k := i + off
				if skin[k] < .15 || base[k] < lum[i]+4 || lum[k] < lum[i]+4 || math.Abs(float64(base[k]-lum[k])) > 10 {
					continue
				}
				a := float64(base[k])
				sum += a
				sq += a * a
				j := 4 * ((t+k/w)*p.size.w + l + k%w)
				residual := float64(lum[k]) - a
				if count == 0 || math.Abs(texture) > 6 {
					texture = residual
				}
				for c := range 3 {
					color[c] += float64(p.src[j+c]) - residual
				}
				count++
			}
			// Reject elongated structures crossing opposite arcs, including oblique hairs.
			crossing := false
			for _, axis := range [][2]int{{1, 0}, {0, 1}, {1, 1}, {1, -1}, {2, 1}, {2, -1}, {1, 2}, {1, -2}} {
				dx, dy := axis[0], axis[1]
				step := max(1, r/max(dx, dy, -dy))
				off := step * (dx + dy*w)
				if lum[i-off] <= lum[i]+4 && lum[i+off] <= lum[i]+4 {
					crossing = true
					break
				}
			}
			if crossing || count < 7 {
				continue
			}
			n := float64(count)
			mean := sum / n
			contrast := mean - float64(lum[i])
			sigma := math.Sqrt(max(0, sq/n-mean*mean))
			confidence := rtClip((contrast-5-1.25*sigma)/12) * rtClip((mean-float64(base[i])-2)/7)
			if confidence <= 0 || contrast < 24 && r == radii[0] && (count < 8 || sigma > 5 || contrast < 10) {
				continue
			}
			dark := rtClip((contrast - 31) / 26)
			blend := (float64(strength[0])*dark + float64(strength[1])*(1-dark)) * .01
			a := rtClip(float64(amount)*1.35) * confidence * blend
			j := 4 * ((t+y)*p.size.w + l + x)
			texture = min(6, max(-6, texture))
			for c := range 3 {
				old := float64(p.src[j+c])
				dst[j+c] = rtByte(old + a*(color[c]/n+texture-old))
			}
			coverage[i] = float32(a)
			break
		}
	}
	// Update only after the full scan so earlier repairs cannot bias later ones.
	for i, a := range coverage {
		if a > 0 {
			j := 4 * ((t+i/w)*p.size.w + l + i%w)
			lum[i] = .299*float32(dst[j+2]) + .587*float32(dst[j+1]) + .114*float32(dst[j])
		}
	}
}

// A broad luminance lift follows existing highlights. Roll off both ends
// and use one RGB offset to keep hue and high-frequency texture stable.
func rtGlow(tone, peak, weight float64, amount int) float64 {
	if amount <= 0 {
		return 0
	}
	mid := rtClip((tone - 30) / 140)
	shoulder := rtClip((246 - peak) / 52)
	return float64(amount) * .01 * weight * (5 + 12*mid*mid) * rtClip((tone-12)/55) * shoulder * shoulder
}
