package desktop

import "math"

// Search outwards from confirmed skin, only in a narrow strip around the
// cheeks and chin. Geometry proposes the strip, original pixels locate its end.
func (p *rtPhoto) refineOutline(mask []float32, m rtMesh, l, t, w, h int, scale float64) {
	if scale < 80 {
		return
	}
	proposal := make([]float32, len(mask))
	copy(proposal, mask)
	reach := int(scale * .085)
	for i := 8; i < 28; i++ {
		a, b := m[rtOutline[i]], m[rtOutline[i+1]]
		dx, dy := b.x-a.x, b.y-a.y
		vertical := math.Abs(dx) > math.Abs(dy)
		start, end := a.y, b.y
		if vertical {
			start, end = a.x, b.x
		}
		if start == end {
			continue
		}
		for line := int(math.Ceil(min(start, end))); line < int(math.Ceil(max(start, end))); line++ {
			u := (float64(line) - start) / (end - start)
			x, y := int(math.Round(a.x+dx*u)), line
			sx, sy := 1, 0
			if dy < 0 {
				sx = -1
			}
			if vertical {
				x, y = line, int(math.Round(a.y+dy*u))
				sx, sy = 0, 1
				if dx > 0 {
					sy = -1
				}
			}
			if x < 0 || y < 0 || x >= w || y >= h {
				continue
			}
			lo, hi := -reach, reach
			if sx != 0 {
				if sx > 0 {
					lo = max(lo, -x)
					hi = min(hi, w-1-x)
				} else {
					lo = max(lo, x-w+1)
					hi = min(hi, x)
				}
			} else if sy > 0 {
				lo = max(lo, -y)
				hi = min(hi, h-1-y)
			} else {
				lo = max(lo, y-h+1)
				hi = min(hi, y)
			}
			if hi-lo < 8 {
				continue
			}
			p.traceSkin(proposal, x+y*w, sx+sy*w, x+l, y+t, sx, sy, lo, hi, scale)
		}
	}
	p.connectCheek(proposal, m, l, t, w, h, scale)
	p.blendContour(mask, proposal, l, t, w, h, scale)
}

func (p *rtPhoto) traceSkin(mask []float32, k, stride, x, y, sx, sy, lo, hi int, scale float64) {
	pixel := func(d int) []byte { j := 4 * ((y+d*sy)*p.size.w + x + d*sx); return p.src[j : j+3] }
	seed := lo
	for seed < 0 && mask[k+stride*seed] < .70 {
		seed++
	}
	if seed >= 0 {
		return
	}
	// Update the seed along the trusted part of the scanline. This follows
	// slowly changing cheek shading without using background as the reference.
	for seed < -1 && mask[k+(seed+1)*stride] >= .70 && math.Abs(float64(pixel(seed)[1])-float64(pixel(seed + 1)[1])) < 20 {
		seed++
	}
	base := pixel(seed)
	dist := func(a, b []byte) float64 {
		dr := float64(a[2]) - float64(b[2])
		dg := float64(a[1]) - float64(b[1])
		db := float64(a[0]) - float64(b[0])
		return max(math.Abs(dg), math.Abs(dr-dg)*1.4, math.Abs(db-dg)*1.4, math.Abs(dr), math.Abs(db))
	}
	// A persistent contrast step is required. An isolated pore or glitter dot
	// cannot serve as an outer edge.
	r := max(2, min(9, int(scale*.005)))
	edge := 0
	found := false
	for d := max(lo+r, seed-r); d+2*r <= hi; d++ {
		inner, outer := pixel(d-r), pixel(d+r)
		if dist(inner, outer) > 36 && dist(base, outer) > 45 && dist(base, pixel(d+2*r)) > 45 && dist(base, inner) < 38 {
			edge = d
			for edge < d+r && dist(base, pixel(edge)) < 34 {
				edge++
			}
			found = true
			break
		}
	}
	if !found {
		return
	}
	for d := seed + 1; d <= hi; d++ {
		j := k + d*stride
		pix := pixel(d)
		diff := dist(base, pix)
		if d >= edge && diff > 42 {
			mask[j] *= float32(rtClip((68 - diff) / 26))
			continue
		}
		if d >= edge || diff >= 40 {
			continue
		}
		face, body, hair := p.seg.sample(x+sx*d, y+sy*d, pix)
		if hair >= .32 || body > .55 {
			continue
		}
		v := rtClip((40-diff)/22) * rtClip((.32-hair)/.22) * rtClip(float64(edge-d)/float64(r))
		v *= rtClip((face+.24)*2.5) * rtClip(float64(d-seed)/float64(r))
		mask[j] = max(mask[j], float32(v))
	}
}
