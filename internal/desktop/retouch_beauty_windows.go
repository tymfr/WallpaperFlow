package desktop

import "math"

type rtBeauty struct {
	Kind int
	// Overall mix, surface, diffusion, clarity, lift, blush, yellow reduction, fine detail.
	Knobs [8]int
}

var rtLooks = [3]string{"日系奶油肌", "极致无瑕肌", "清透瓷肌"}
var rtKnobs = [8]string{"风格强度", "皮肤平整", "奶油柔光", "通透度", "白皙度", "红润度", "去黄", "原生纹理"}

func rtLook(kind int) rtSettings {
	s := rtDewy
	switch kind {
	case 1:
		s.Beauty = rtBeauty{1, [8]int{94, 91, 90, 80, 62, 68, 32, 35}}
		s.Values = [6]int{85, 60, 76, 58, 85, 64}
		s.Texture = [8]int{48, 46, 48, 70, 46, 86, 65, 50}
		s.Repair = [3]int{96, 92, 82}
		s.Glow = 38
	case 2:
		s.Beauty = rtBeauty{2, [8]int{100, 100, 55, 65, 42, 30, 26, 20}}
		s.Values = [6]int{94, 48, 84, 66, 95, 77}
		s.Texture = [8]int{35, 30, 39, 78, 38, 87, 54, 68}
		s.Repair = [3]int{100, 99, 93}
		s.Glow = 28
	case 3:
		s.Beauty = rtBeauty{3, [8]int{94, 80, 35, 98, 76, 25, 68, 55}}
		s.Values = [6]int{77, 68, 72, 54, 86, 55}
		s.Texture = [8]int{57, 50, 62, 65, 60, 90, 68, 64}
		s.Repair = [3]int{95, 89, 74}
		s.Glow = 26
	default:
		return rtCommercial
	}
	s.Zone = [6]int{91, 55, 96, 60, 76, 83}
	s.Detail = [8]int{68, 58, 59, 26, 100, 74, 80, 68}
	return s
}

// Exclude strong, narrow features even when segmentation mixes strands and skin.
// A sustained derivative along the edge distinguishes a contour from a tiny spot.
func rtBeautyEdges(mask, skin, lum []float32, w, h int, scale float64) {
	r := max(1, min(5, int(scale*.002)))
	for y := r; y < h-r; y++ {
		for x := r; x < w-r; x++ {
			i := y*w + x
			if mask[i] <= 0 {
				continue
			}
			d := float64(max(absRT(lum[i-r]-lum[i+r]), absRT(lum[i-r*w]-lum[i+r*w])))
			strand := rtStrand(lum, w, h, x, y, r)
			keep := float32((1 - rtClip((d-22)/36)) * (1 - strand))
			mask[i] *= keep
			skin[i] *= keep
		}
	}
}
func absRT(v float32) float32 { return max(v, -v) }

// Smooth the intermediate surface, leaving real fine residual and facial shape.
// Corrections consume only the contrast left after the existing band pass.
func (b rtBeauty) surface(detail, uneven, shadow, shift, weight float64) float64 {
	k := b.Knobs
	retain := float64(k[7]) * .01
	// Keep fine grain separate from the broader pore and lighting bands.
	var high, mid, low float64
	switch b.Kind {
	case 1:
		high, mid, low = .86, .96, .68
	case 2:
		high, mid, low = .99, .995, .85
	default:
		high, mid, low = .68, .84, .46
	}
	fineGain := min(.54, high*(1-retain))
	// Preserve modelling at the nose and jaw, and protect large gradients.
	low *= 1 - .72*rtClip((math.Abs(shadow)-6)/15)
	target := -(fineGain*detail + mid*uneven + low*shadow) * weight
	blend := float64(k[1]) * .01 * rtClip((27-math.Abs(uneven))/13) * rtClip((33-math.Abs(shadow))/16)
	return shift + (target-shift)*blend
}

// Diffuse only the broad, skin-normalized light field. Hue adjustments use
// smooth local chroma and roll off in deep shadows and near saturation.
func (b rtBeauty) grade(dst []byte, light, broad, weight float64, match rtAdjust) {
	peak := float64(max(dst[0], dst[1], dst[2]))
	strength := weight * rtClip((light-32)/68) * rtClip((251-peak)/32)
	if strength <= 0 {
		return
	}
	b.paintTone(dst, light, broad, strength, match)
}

func (b rtBeauty) paintTone(dst []byte, light, broad, strength float64, match rtAdjust) {
	k := b.Knobs
	l, a, y := rtLab(dst)
	// D65 Lab separates lightness from blush and the yellow-blue axis.
	lift := float64(k[4]) * .16 * rtClip((98-l)/32)
	clear := float64(k[3]) * .01
	glow := float64(k[2]) * .01
	diffuse := min(10, max(-10, broad-light))
	blush := float64(k[5]) * .09
	yellow := float64(k[6]) * .01 * min(16, max(0, y-2))
	var dl, da, db float64
	switch b.Kind {
	case 1: // Milk: soft shoulder, warm pink mids, broad light diffusion.
		dl = lift + 3*clear + glow*(2+.36*diffuse)
		da = blush - .24*a
		db = 2.5 - .6*yellow
	case 2: // Neutral: locally even value and reduced colour blotches.
		dl = lift*.72 + 1.8*clear + glow*.26*diffuse
		da = .34*(9-a) + blush*.35
		db = .32*(12-y) - .38*yellow
	default: // Porcelain: bright, cool, with steeper midtone contrast.
		dl = lift + clear*(5+min(3, max(-3, (l-63)*.14))) + glow*.12*diffuse
		da = blush*.5 - .26*a
		db = -yellow - 1.2
	}
	// Approximate channel-dependent scattering from the masked radiance field.
	// Broad warm light diffuses farther than blue, especially in cream mode.
	scatter := glow * diffuse
	da += scatter * .14
	db += scatter * .085
	dl += match.lightMix * (match.light - dl)
	da += match.colorMix * (match.a - da)
	db += match.colorMix * (match.b - db)
	dl *= rtClip((97 - l) / 32)
	rtFromLab(dst, l+strength*dl, a+strength*da, y+strength*db)
}
