package desktop

import "math"

type rtTransfer struct {
	mix                 float64
	settings            rtBodySettings
	target              rtRegionMean
	regions             *[7]rtRegionMean
	dl, da, db, texture float64
}

// Measure paired samples in the original and the rendered face at identical
// coordinates. The paired change is also the fallback for sparse regions.
func (p *rtPhoto) transfer(m rtMesh, dst []byte, s rtSettings) rtTransfer {
	a := rtTransfer{settings: s.bodySettings()}
	if a.settings.Off || s.Beauty.Kind != 0 && s.Beauty.Knobs[0] == 0 {
		a.settings.Off = true
		return a
	}
	var weight float64
	span := rtDist(m[10], m[152])
	radius := max(3, int(span*.07))
	for _, key := range []int{205, 425, 116, 345, 151} {
		q := m[key]
		for y := max(1, int(q.y)-radius); y < min(p.size.h-1, int(q.y)+radius); y += max(1, radius/12) {
			for x := max(1, int(q.x)-radius); x < min(p.size.w-1, int(q.x)+radius); x += max(1, radius/12) {
				j := 4 * (y*p.size.w + x)
				face, _, hair := p.seg.sample(x, y, p.src[j:])
				if face < .48 || hair > .15 {
					continue
				}
				l, u, v := rtLab(p.src[j:])
				if l < 12 || l > 95 {
					continue
				}
				ll, uu, vv := rtLab(dst[j:])
				if math.Abs(ll-l) > 22 || math.Abs(uu-u) > 18 || math.Abs(vv-v) > 18 {
					continue
				}
				a.target.add(ll, uu, vv, math.Abs(rtResidual(dst, j, 4*p.size.w)))
				a.dl += ll - l
				a.da += uu - u
				a.db += vv - v
				weight++
			}
		}
	}
	if weight < 10 {
		return rtTransfer{settings: rtBodySettings{Off: true}}
	}
	a.dl /= weight
	a.da /= weight
	a.db /= weight
	a.mix = 1
	a.texture = float64(s.Values[0]) * .01
	if s.Beauty.Kind != 0 {
		a.texture *= float64(s.Beauty.Knobs[0]) * .01
		a.mix = rtClip(float64(s.Beauty.Knobs[0]) * .0125)
	}
	return a
}

func (a *rtTransfer) adjust(pix, dst []byte, part int, alpha, mid, detail float64) {
	ctrl := a.settings.Controls
	power := alpha * float64(a.settings.Regions[part]) * .01
	if power <= 0 {
		return
	}
	l, u, v := rtLab(pix)
	shadow := float64(ctrl[3]) * .01
	guard := 1 - shadow*(1-rtClip((l-8)/30)*rtClip((98-l)/20))
	color := power * float64(ctrl[0]) * .01 * guard
	if part == rtEar {
		color *= .8
	}
	// Do not transfer facial smoothing into knuckles, fingertips, nails or
	// hard clavicle shadows. Keep the high-frequency residual of the body.
	dl0, da, db, texture := a.match(part, l)
	grain := rtClip((15 - math.Abs(detail)) / 10)
	smooth := power * float64(ctrl[1]) * .01 * texture * grain
	if part == rtFinger {
		smooth *= .48
	} else if part == rtHand || part == rtShoulder {
		smooth *= .82
	}
	edge := rtClip((20 - math.Abs(mid)) / 14)
	dl := power * guard * dl0 * float64(ctrl[2]) * .01
	if part == rtNeck && mid < 0 {
		smooth *= 1 + .55*float64(ctrl[7])*.01
	}
	if part == rtHand || part == rtFinger {
		smooth *= float64(ctrl[8]) * .012
	}
	dl -= smooth * (.57*mid*edge + .23*(1-float64(ctrl[9])*.01)*detail)
	if math.Abs(dl)+math.Abs(color*da)+math.Abs(color*db) < .04 {
		return
	}
	rtFromLab(dst, l+dl, u+color*da, v+color*db)
}

func (p *rtPhoto) coordinateSkin(dst, overlay, coverage []byte, e rtEdit, focus, zone int) {
	if p.seg == nil || p.bodies == nil {
		return
	}
	tx := make([]rtTransfer, len(p.faces))
	active := false
	for i, m := range p.faces {
		tx[i] = p.transfer(m, dst, e.settings(i))
		if !tx[i].settings.Off {
			active = true
		}
	}
	if !active {
		return
	}
	grid := p.bodies()
	if len(grid.pixels) == 0 {
		return
	}
	p.measureRegions(grid, tx)
	step := grid.step
	stride := 4 * p.size.w
	// Recheck skin at source resolution. The cached grid only proposes a
	// person and region; jewellery, clothing and hair must pass this gate too.
	for k, r := range grid.pixels {
		if r.owner == 0 || r.confidence == 0 {
			continue
		}
		id, part := int(r.owner)-1, int(r.part)
		a := &tx[id]
		if a.settings.Off || a.settings.Regions[part] == 0 {
			continue
		}
		gx, gy := k%grid.w, k/grid.w

		x0, y0 := gx*step, gy*step
		for y := y0; y < min(p.size.h, y0+step); y++ {
			for x := x0; x < min(p.size.w, x0+step); x++ {
				j := 4 * (y*p.size.w + x)
				src := p.src[j : j+3]
				f, b, h := p.seg.sample(x, y, src)
				if b+f <= .40 || h >= .22 {
					continue
				}
				weights := grid.weightsAt(k, x, y)
				face := float64(coverage[j/4]) / 255
				confidence := rtClip((.22-h)*7) * (1 - face)
				// Fade the jaw control to neutral on the neck side of the outline.
				jaw := float64(r.jaw) / 255
				if r.inside {
					jaw = 1
				}
				confidence *= 1 - jaw*(1-float64(a.settings.Controls[6])*.01)
				var detail, mid float64
				if x > 0 && y > 0 && x+1 < p.size.w && y+1 < p.size.h {
					detail = rtResidual(p.src, j, stride)
					confidence *= rtClip((38 - math.Abs(detail)) / 24)
					radius := min(max(2, step*2), x, y, p.size.w-1-x, p.size.h-1-y)
					lum := func(i int) float64 {
						return .299*float64(p.src[i+2]) + .587*float64(p.src[i+1]) + .114*float64(p.src[i])
					}
					center := lum(j)
					for _, off := range []int{radius * 4, -radius * 4, stride * radius, -stride * radius} {
						diff := center - lum(j+off)
						if math.Abs(diff) < 26 {
							mid += .25 * diff
						}
					}
					mid -= detail * .6
					wide := min(radius*3, x, y, p.size.w-1-x, p.size.h-1-y)
					var low float64
					for _, off := range []int{wide * 4, -wide * 4, wide * stride, -wide * stride} {
						diff := center - lum(j+off)
						low += .25 * diff * rtClip((32-math.Abs(diff))/16)
					}
					mid += .40 * (low - mid - detail*.6)
				}
				if confidence <= 0 {
					continue
				}
				var delta [3]float64
				var sum float64
				for region, v := range weights {
					if v <= 0 || a.settings.Regions[region] == 0 {
						continue
					}
					skin := b
					if region == rtEar || region == rtNeck {
						skin += f
					}
					w := float64(v) * rtClip((skin-.40)/.34)
					if w <= 0 {
						continue
					}
					var out [3]byte
					copy(out[:], src)
					a.adjust(src, out[:], region, 1, mid, detail)
					sum += w
					for c := range out {
						delta[c] += w * (float64(out[c]) - float64(src[c]))
					}
				}
				if sum <= 0 {
					continue
				}
				fade := rtClip(sum * (1.65 - .006*float64(a.settings.Controls[4])))
				confidence *= fade * fade * (3 - 2*fade)
				for c := range delta {
					dst[j+c] = rtByte(float64(dst[j+c]) + confidence*delta[c]/sum)
				}
				if overlay != nil && zone < 0 && (zone != -2 || id == focus) {
					overlay[j/4] = max(overlay[j/4], rtByte(confidence*float64(a.settings.Regions[part])*2.55))
				}
			}
		}
	}
}
