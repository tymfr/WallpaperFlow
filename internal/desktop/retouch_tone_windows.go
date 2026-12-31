package desktop

import "math"

// Tone, smoothing, brightness, shadow protection, feather, texture match,
// jaw transition, neck lines, hands, texture retention, translucency.
var rtBodyModes = [3][11]int{
	{68, 55, 60, 100, 90, 52, 76, 35, 58, 94, 45},
	{95, 85, 85, 95, 85, 95, 98, 70, 85, 80, 85},
	{100, 100, 95, 88, 95, 100, 100, 92, 100, 68, 96},
}

func rtJawBand(q rtXY, m *rtMesh, span float64) uint8 {
	width := max(2., span*.085)
	d := width
	for i := 11; i < 25; i++ {
		d = min(d, rtLine(q, m[rtOutline[i]], m[rtOutline[i+1]]))
	}
	t := 1 - d/width
	return rtByte(255 * t * t * (3 - 2*t))
}

type rtRegionMean struct{ l, u, v, grain, n float64 }

func (s *rtRegionMean) add(l, u, v, g float64) {
	s.n++
	s.l += (l - s.l) / s.n
	s.u += (u - s.u) / s.n
	s.v += (v - s.v) / s.n
	s.grain += (min(12., g) - s.grain) / s.n
}

func (p *rtPhoto) measureRegions(grid rtBodyMap, tx []rtTransfer) {
	for i := range tx {
		if !tx[i].settings.Off && !tx[i].settings.Separate {
			tx[i].regions = new([7]rtRegionMean)
		}
	}
	for k, r := range grid.pixels {
		if r.owner == 0 || r.confidence < 170 || r.jaw > 80 {
			continue
		}
		stats := tx[r.owner-1].regions
		if stats == nil {
			continue
		}
		x, y := k%grid.w*grid.step+grid.step/2, k/grid.w*grid.step+grid.step/2
		if x <= 0 || y <= 0 || x >= p.size.w-1 || y >= p.size.h-1 {
			continue
		}
		j := 4 * (y*p.size.w + x)
		l, u, v := rtLab(p.src[j:])
		g := math.Abs(rtResidual(p.src, j, p.size.w*4))
		if l > 15 && l < 94 && g < 20 {
			stats[r.part].add(l, u, v, g)
		}
	}
}

// Correct the regional mean, never flatten individual pixels to the target.
// Limit the change in shaded areas and roll off extreme colour differences.
func (a *rtTransfer) match(part int, l float64) (dl, da, db, texture float64) {
	dl, da, db, texture = a.dl, a.da, a.db, a.texture
	if a.regions == nil || a.target.n < 10 {
		return
	}
	s := a.regions[part]
	if s.n < 12 {
		return
	}
	c := a.settings.Controls
	strength := a.mix * rtClip(s.n/60)
	if part == rtFinger || part == rtHand {
		strength *= float64(c[8]) * .01
	}
	shadow := float64(c[3]) * .01 * rtClip((s.l-l)/20)
	light := a.target.l - s.l - dl
	dl += strength * (1 - shadow) * max(-5., min(10., light)) * (.36 + .39*float64(c[10])*.01)
	da += strength * max(-9., min(9., a.target.u-s.u-da))
	db += strength * max(-11., min(11., a.target.v-s.v-db))
	rough := rtClip((s.grain - a.target.grain) / (s.grain + .2))
	texture += strength * float64(c[5]) * .01 * rough * (1 - texture)
	return
}
