package desktop

import (
	"fmt"
	"math"
	"slices"
)

// Only robust aggregate skin statistics travel with a preset. No paths, pixels,
// landmarks or face vectors are retained.
type rtProfile struct {
	L, A, B, Grain, Relief float64
	Count                  int
}
type rtMatch struct {
	Target   rtProfile
	Strength int
	Channels [4]bool
}
type rtAdjust struct{ light, a, b, lightMix, colorMix float64 }
type rtRefResult struct {
	profile rtProfile
	err     error
	path    string
}

var rtLinear = func() (v [256]float64) {
	for i := range v {
		x := float64(i) / 255
		v[i] = x / 12.92
		if x > .04045 {
			v[i] = math.Pow((x+.055)/1.055, 2.4)
		}
	}
	return
}()
var rtDisplay = func() (v [8193]byte) {
	for i := range v {
		x := float64(i) / 8192
		y := 12.92 * x
		if x > .0031308 {
			y = 1.055*math.Pow(x, 1/2.4) - .055
		}
		v[i] = rtByte(255 * y)
	}
	return
}()

func rtGamma(x float64) byte { return rtDisplay[int(rtClip(x)*8192+.5)] }
func rtLabF(x float64) float64 {
	if x > .00885645168 {
		return math.Cbrt(x)
	}
	return 7.787037*x + 16.0/116
}
func rtLabInv(x float64) float64 {
	if x > 6.0/29 {
		return x * x * x
	}
	return (x - 16.0/116) / 7.787037
}
func rtLab(p []byte) (float64, float64, float64) {
	r, g, b := rtLinear[p[2]], rtLinear[p[1]], rtLinear[p[0]]
	x := rtLabF((.4124564*r + .3575761*g + .1804375*b) / .95047)
	y := rtLabF(.2126729*r + .7151522*g + .072175*b)
	z := rtLabF((.0193339*r + .119192*g + .9503041*b) / 1.08883)
	return 116*y - 16, 500 * (x - y), 200 * (y - z)
}
func rtFromLab(p []byte, l, a, b float64) {
	f := (l + 16) / 116
	x, y, z := .95047*rtLabInv(f+a/500), rtLabInv(f), 1.08883*rtLabInv(f-b/200)
	p[2] = rtGamma(3.2404542*x - 1.5371385*y - .4985314*z)
	p[1] = rtGamma(-.969266*x + 1.8760108*y + .041556*z)
	p[0] = rtGamma(.0556434*x - .2040259*y + 1.0572252*z)
}

// Sample at face-relative spacings on the cheeks and forehead. Reject strong
// edges, hair, makeup outliers and clipped highlights before taking quantiles.
func (p *rtPhoto) profile(m rtMesh) rtProfile {
	var sets [5][]float64
	scale := math.Hypot(m[152].x-m[10].x, m[152].y-m[10].y)
	if scale < 36 {
		return rtProfile{}
	}
	step := max(1, int(scale/120))
	r := max(1, int(scale*.003))
	d := max(3, int(scale*.028))
	stride := p.size.w
	for _, id := range []int{205, 425, 116, 345, 151} {
		q := m[id]
		radius := max(5, int(scale*.065))
		for y := max(d, int(q.y)-radius); y < min(p.size.h-d, int(q.y)+radius); y += step {
			for x := max(d, int(q.x)-radius); x < min(stride-d, int(q.x)+radius); x += step {
				j := 4 * (y*stride + x)
				pix := p.src[j : j+3]
				face, _, hair := p.seg.sample(x, y, pix)
				if face < .58 || hair > .12 || max(pix[0], pix[1], pix[2]) >= 250 {
					continue
				}
				l, a, b := rtLab(pix)
				if l < 15 || l > 96 || math.Abs(a) > 39 || math.Abs(b) > 50 {
					continue
				}
				light := func(k int) float64 {
					return .299*float64(p.src[k+2]) + .587*float64(p.src[k+1]) + .114*float64(p.src[k])
				}
				residual := func(h int) float64 {
					u, v := 4*h, 4*h*stride
					return math.Abs(light(j) - .25*(light(j-u)+light(j+u)+light(j-v)+light(j+v)))
				}
				g, t := residual(r), residual(d)
				if g > 22 || t > 35 {
					continue
				}
				for k, val := range [5]float64{l, a, b, g, t} {
					sets[k] = append(sets[k], val)
				}
			}
		}
	}
	n := len(sets[0])
	if n < 50 {
		return rtProfile{}
	}
	for _, v := range sets {
		slices.Sort(v)
	}
	return rtProfile{sets[0][n/2], sets[1][n/2], sets[2][n/2], sets[3][n*3/4], sets[4][n*3/4], n}
}

func rtAnalyzeReference(path string) (rtProfile, error) {
	if err := privateInput(path); err != nil {
		return rtProfile{}, err
	}
	p, err := rtLoad(path, rtEdit{})
	if err != nil {
		return rtProfile{}, err
	}
	if len(p.faces) == 0 || p.seg == nil {
		return rtProfile{}, fmt.Errorf("参考图未识别到有效脸部皮肤，请换一张清晰人像")
	}
	var best rtProfile
	largest := 0.0
	for _, m := range p.faces {
		size := math.Hypot(m[152].x-m[10].x, m[152].y-m[10].y)
		if size > largest {
			if v := p.profile(m); v.Count > 0 {
				best = v
				largest = size
			}
		}
	}
	if best.Count == 0 {
		return best, fmt.Errorf("参考图可用皮肤区域太少，请更换照片")
	}
	return best, nil
}

func (m rtMatch) adapt(src rtProfile, b *rtBeauty) rtAdjust {
	ref := m.Target
	if src.Count == 0 || ref.Count == 0 || m.Strength <= 0 {
		return rtAdjust{}
	}
	w := rtClip(float64(m.Strength) * .01)
	k := &b.Knobs
	tune := func(i int, target float64) { k[i] = int(.5 + float64(k[i])*(1-w) + w*min(100, max(0, target))) }
	var out rtAdjust
	if m.Channels[0] {
		diff := (src.Grain - ref.Grain) / (src.Grain + 1)
		tune(7, 72-89*diff)
		tune(1, 58+74*diff)
	}
	if m.Channels[1] {
		out.lightMix = w
		out.light = min(14, max(-10, ref.L-src.L))
	}
	if m.Channels[2] {
		tune(2, 48+75*(src.Relief-ref.Relief)/(src.Relief+2))
	}
	if m.Channels[3] {
		out.colorMix = w
		out.a = min(9, max(-9, ref.A-src.A))
		out.b = min(12, max(-12, ref.B-src.B))
	}
	return out
}
