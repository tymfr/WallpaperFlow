package desktop

import "math"

// Normalized convolution keeps excluded eyelashes and hair out of skin tones.
// Fall back to the source where too few reliable samples surround the pixel.
func rtSkinMean(src, skin []float32, w, h, r int) []float32 {
	weighted := make([]float32, len(src))
	for i, v := range src {
		weighted[i] = v * skin[i]
	}
	sum := rtBlur(weighted, w, h, r)
	count := rtBlur(skin, w, h, r)
	for i, d := range count {
		if d > .025 {
			sum[i] /= d
		} else {
			sum[i] = src[i]
		}
	}
	return sum
}

// Two oriented patches follow the lower lids even when the head is tilted.
func rtLids(m *rtMesh, w, h int) []float32 {
	out := make([]float32, w*h)
	for _, k := range [][3]int{{33, 133, 145}, {362, 263, 374}} {
		a, b, o := m[k[0]], m[k[1]], m[k[2]]
		dx, dy := b.x-a.x, b.y-a.y
		span := math.Hypot(dx, dy)
		if span < 5 {
			continue
		}
		dx /= span
		dy /= span
		r := int(span) + 1
		for y := max(0, int(o.y)-r); y < min(h, int(o.y)+r); y++ {
			for x := max(0, int(o.x)-r); x < min(w, int(o.x)+r); x++ {
				u, v := float64(x)-o.x, float64(y)-o.y
				along := (u*dx + v*dy) / span
				below := (v*dx - u*dy) / span
				d := along*along*1.55 + (below-.18)*(below-.18)*7
				alpha := rtClip(1-d) * rtClip((below+.05)*12)
				out[y*w+x] = max(out[y*w+x], float32(alpha*alpha*(3-2*alpha)))
			}
		}
	}
	return out
}

// Estimate a strand's opacity from contrast across its normal and continuity
// along its tangent. Isolated freckles should not look like long strands.
func rtStrand(lum []float32, w, h, x, y, r int) float64 {
	if x < r || x >= w-r || y < r || y >= h-r {
		return 0
	}
	i := y*w + x
	best := float32(0)
	for _, d := range [][2]int{{1, w}, {w, 1}, {w + 1, w - 1}, {w - 1, w + 1}} {
		n, t := d[0]*r, d[1]*r
		side := min(lum[i-n], lum[i+n])
		core := max(lum[i], (lum[i-t]+lum[i+t])*.5)
		best = max(best, side-core)
	}
	return rtClip((float64(best) - 8) / 24)
}

func rtFringe(m *rtMesh, w, h int, scale float64, lum, mask, skin []float32, s rtSettings) {
	top, chin := m[10], m[152]
	dx, dy := chin.x-top.x, chin.y-top.y
	size := dx*dx + dy*dy
	if size < 100 {
		return
	}
	r := max(2, int(scale*.004))
	for i, v := range mask {
		if v <= 0 {
			continue
		}
		x, y := i%w, i/w
		depth := ((float64(x)-top.x)*dx + (float64(y)-top.y)*dy) / size
		blend := rtClip((.36 - depth) * 14)
		if blend == 0 {
			continue
		}
		edge := rtStrand(lum, w, h, x, y, r)
		if r > 2 {
			edge = max(edge, rtStrand(lum, w, h, x, y, 2))
		}
		keep := 1 - blend*rtClip(edge*float64(s.Detail[4])*.0125)
		mask[i] *= float32(keep)
		skin[i] *= float32(keep)
	}
}

// Band gains are bounded so simultaneous sliders cannot invert local contrast.
func (a rtTextureSample) bands(detail, uneven, shadow, eye, weight float64, s *rtSettings) float64 {
	v, d := s.Values, s.Detail
	smooth := float64(v[0]) * .01
	retain := float64(v[1]) * .01
	spots := rtClip((-uneven-3)/10) * float64(v[4]) * .0052
	lines := rtClip(-detail/9) * float64(v[5]) * .0042
	coarse := float64(s.Repair[2]) * .01
	hi := min(.68, (1-retain)*(smooth+lines))
	med := min(.95, smooth+spots+coarse*.35+eye*float64(d[2])*.006*rtClip(-uneven/6))
	broad := min(.85, float64(v[3])*.008+coarse*.42)
	// Only lift depressed tones. Leave the bright rim of the lid intact.
	lift := eye * (min(16, max(0, -shadow))*float64(d[1])*.008 + float64(d[3])*.055)
	shift := weight * a.finish(detail, uneven, shadow, hi, med, broad, s)
	if s.Beauty.Kind > 0 {
		shift = s.Beauty.surface(detail, uneven, shadow, shift, weight)
	}
	return shift + weight*lift
}
