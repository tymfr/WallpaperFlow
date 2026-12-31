package desktop

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
)

type rtSettings struct {
	Body    rtBodySettings
	Match   rtMatch
	Beauty  rtBeauty
	Texture [8]int
	Detail  [8]int // circles, bags, lines, lift, strands, gaps, blending, eye smoothing
	Values  [6]int
	Zone    [6]int
	Feather int
	Protect bool
	Glow    int
	Repair  [3]int // dark spots, freckles and coarse texture
}

var rtNatural = rtSettings{rtBodySettings{}, rtMatch{}, rtBeauty{}, [8]int{}, [8]int{50, 45, 45, 18, 95, 70, 65, 55}, [6]int{45, 85, 40, 30, 55, 25}, [6]int{70, 30, 85, 40, 55, 65}, 70, false, 40, [3]int{85, 70, 50}}
var rtDewy = rtSettings{Texture: [8]int{75, 55, 55, 48, 65, 63, 60, 42}, Detail: [8]int{65, 55, 60, 24, 95, 80, 75, 70}, Values: [6]int{78, 74, 64, 50, 76, 42}, Zone: rtNatural.Zone, Feather: 75, Glow: 72, Repair: [3]int{96, 90, 76}}

type rtStroke struct {
	X, Y, R, Soft float64
	Erase         bool
	Face          int
}
type rtEdit struct {
	Manual  []rtPass
	Options rtOptions
	Regions []rtROI
	Base    rtSettings
	Faces   map[int]rtSettings
	Strokes []rtStroke // manual adjustments of the automatic mask
	Local   []rtPass
}

func (e rtEdit) settings(i int) rtSettings {
	if p, ok := e.Faces[i]; ok {
		return p
	}
	return e.Base
}

type rtXY struct{ x, y float64 }
type rtMesh [478]rtXY
type rtPhoto struct {
	bodyInfo atomic.Pointer[rtBodyMap]
	bodies   func() rtBodyMap
	opts     rtOptions
	seg      *rtSeg
	detail   []*rtSeg
	gpu      bool
	warning  string
	size     renderSize
	src      []byte
	faces    []rtMesh
	missed   int
}

func rtLoad(path string, e rtEdit) (*rtPhoto, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		return nil, err
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	b, err := renderOpen(path, true)
	if err != nil {
		return nil, err
	}
	defer b.close()
	if b.size.w*b.size.h > 80000000 {
		return nil, fmt.Errorf("超过 8000 万像素")
	}
	p := &rtPhoto{size: b.size, opts: e.Options}
	boxes, err := rtDetect(b, p.opts, e.Regions)
	if err != nil {
		p.warning = err.Error()
	}
	for _, f := range boxes {
		_, err = meshObserve(b, []subjectBox{f}, func(a *[478 * 3]float32, x, y, side int) {
			var m rtMesh
			for i := range m {
				u, v := float64(a[i*3])/meshSide, float64(a[i*3+1])/meshSide
				if !(u >= 0 && u <= 1 && v >= 0 && v <= 1) {
					return
				}
				m[i] = rtXY{float64(x) + u*float64(side), float64(y) + v*float64(side)}
			}
			for _, i := range []int{33, 263, 1, 61, 291} {
				if m[i].x < 0 || m[i].x >= float64(b.size.w) || m[i].y < 0 || m[i].y >= float64(b.size.h) {
					return
				}
			}
			if math.Hypot(m[10].x-m[152].x, m[10].y-m[152].y) > 36 {
				p.faces = append(p.faces, m)
			}
		})
		if err != nil {
			p.warning = err.Error()
			break
		}
	}
	if e := p.segment(b); e != nil {
		p.warning = e.Error()
	}
	p.missed = len(boxes) - len(p.faces)
	p.src, err = b.pixels(nil)
	if err == nil && p.seg != nil && len(p.faces) > 0 {
		p.bodies = sync.OnceValue(p.bodyMap)
	}
	return p, err
}
func rtClip(x float64) float64 { return min(1, max(0, x)) }
func rtByte(v float64) byte    { return byte(max(0, min(255, v+.5))) }

// Sliding windows keep work linear in the pixel count, independent of face size.
func rtBlur(src []float32, w, h, r int) []float32 {
	tmp := make([]float32, len(src))
	out := make([]float32, len(src))
	for y := range h {
		sum := float64(0)
		for x := -r; x < w; x++ {
			if x+r < w {
				sum += float64(src[y*w+x+r])
			}
			if x > r {
				sum -= float64(src[y*w+x-r-1])
			}
			if x >= 0 {
				tmp[y*w+x] = float32(sum / float64(min(w, x+r+1)-max(0, x-r)))
			}
		}
	}
	sums := make([]float64, w)
	for y := -r; y < h; y++ {
		d := float64(min(h, y+r+1) - max(0, y-r))
		for x := range w {
			if y+r < h {
				sums[x] += float64(tmp[(y+r)*w+x])
			}
			if y > r {
				sums[x] -= float64(tmp[(y-r-1)*w+x])
			}
			if y >= 0 {
				out[y*w+x] = float32(sums[x] / d)
			}
		}
	}
	return out
}

var rtOutline = []int{10, 338, 297, 332, 284, 251, 389, 356, 454, 323, 361, 288, 397, 365, 379, 378, 400, 377, 152, 148, 176, 149, 150, 136, 172, 58, 132, 93, 234, 127, 162, 21, 54, 103, 67, 109}
var rtExclude = [][]int{
	{70, 63, 105, 66, 107, 55, 133, 155, 154, 153, 145, 144, 163, 7, 33, 46},
	{336, 296, 334, 293, 300, 276, 263, 249, 390, 373, 374, 380, 381, 382, 362, 285},
	{61, 185, 40, 39, 37, 0, 267, 269, 270, 409, 291, 375, 321, 405, 314, 17, 84, 181, 91, 146},
	{98, 97, 2, 326, 327, 294, 278, 4, 48, 64},
}

func rtPoly(mask []float32, w, h int, m *rtMesh, ids []int, v float32) {
	var cuts [64]float64
	for y := range h {
		n := 0
		a := m[ids[len(ids)-1]]
		for _, j := range ids {
			b := m[j]
			if (a.y > float64(y)) != (b.y > float64(y)) {
				cuts[n] = a.x + (float64(y)-a.y)*(b.x-a.x)/(b.y-a.y)
				n++
			}
			a = b
		}
		slices.Sort(cuts[:n])
		for i := 1; i < n; i += 2 {
			for x := max(0, int(math.Ceil(cuts[i-1]))); x < min(w, int(math.Ceil(cuts[i]))); x++ {
				mask[y*w+x] = v
			}
		}
	}
}

// Distances to facial landmarks follow head pose rather than fixed image bands.
func rtZones(m *rtMesh, w, h int, s rtSettings, scale float64, zone int, region []float32) []float32 {
	a := make([]float32, w*h)
	anchors := []int{151, 54, 284, 145, 374, 50, 280, 116, 345, 205, 425, 1, 98, 327, 186, 410, 152, 18}
	zones := []int{0, 0, 0, 1, 1, 2, 2, 2, 2, 2, 2, 3, 3, 3, 4, 4, 5, 5}
	for y := range h {
		for x := range w {
			best := math.MaxFloat64
			z := 0
			for j, k := range anchors {
				p := m[k]
				dx, dy := p.x-float64(x), p.y-float64(y)
				if d := dx*dx + dy*dy; d < best {
					best = d
					z = zones[j]
				}
			}
			a[y*w+x] = float32(s.Zone[z]) / 100
			if region != nil && zone == z {
				region[y*w+x] = 1
			}
		}
	}
	return rtBlur(a, w, h, max(1, int(scale*.036)))
}
func (p *rtPhoto) render(e rtEdit, show bool, focus int, region ...int) ([]byte, []byte) {
	return p.renderLayers(e, show, focus, nil, region...)
}
func (p *rtPhoto) renderLayers(e rtEdit, show bool, focus int, cache **rtSheet, region ...int) ([]byte, []byte) {
	dst := slices.Clone(p.src)
	var overlay []byte
	if show {
		overlay = make([]byte, len(dst)/4)
	}
	zone := -1
	if len(region) > 0 {
		zone = region[0]
	}
	var coverage []byte
	if p.bodies != nil {
		coverage = make([]byte, len(dst)/4)
	}
	for i, m := range p.faces {
		p.face(dst, overlay, m, e, i, focus, zone, false, coverage)
	}
	for id := range p.faces {
		if !slices.ContainsFunc(e.Local, func(pass rtPass) bool { return !pass.Free && pass.Face == id }) && !slices.ContainsFunc(e.Strokes, func(d rtStroke) bool { return d.Face == id }) {
			continue
		}
		layer := p.prepareBrush(id, e.settings(id))
		if layer == nil {
			continue
		}

		var visible []byte
		if focus == id && zone < 0 {
			visible = overlay
		}
		for _, d := range e.Strokes {
			if d.Face == id {
				layer.apply(p, d, dst, visible)
			}
		}
		if slices.ContainsFunc(e.Local, func(pass rtPass) bool { return !pass.Free && pass.Face == id && pass.Fixed }) {
			layer.captureBase(p, dst)
		}
		for _, pass := range e.Local {
			if pass.Free || pass.Face != id {
				continue
			}
			layer.beginLocal()
			for _, d := range pass.Dabs {
				layer.localDab(p, pass, d, dst)
			}
		}
	}
	if zone == -2 {
		clear(overlay)
	}
	if p.bodies != nil {
		p.coordinateSkin(dst, overlay, coverage, e, focus, zone)
	} else if len(p.faces) == 0 && p.opts.Body {
		p.extraSkin(dst, overlay, e)
	}
	brushOverlay := overlay
	if zone == -2 {
		brushOverlay = nil
	}
	sheet := &rtSheet{}
	for _, seq := range [][]rtPass{e.Manual, e.Local} {
		for _, pass := range seq {
			if !pass.Free {
				continue
			}
			sheet.begin()
			for _, dab := range pass.Dabs {
				sheet.dab(p, pass, dab, dst, brushOverlay, false)
			}
		}
	}
	if cache != nil {
		*cache = sheet
	}
	return dst, overlay
}
func (p *rtPhoto) face(dst, overlay []byte, m rtMesh, e rtEdit, id, focus, zone int, full bool, coverage ...[]byte) {
	s := e.settings(id)
	v := s.Values
	beauty := s.Beauty.Kind > 0 && !full
	var match rtAdjust
	mix := 1.0
	if beauty {
		if s.Match.Target.Count > 0 {
			match = s.Match.adapt(p.profile(m), &s.Beauty)
		}
		mix = rtClip(float64(s.Beauty.Knobs[0]) * .01)
		if mix == 0 {
			return
		}
	} else {
		s.Beauty = rtBeauty{}
	}
	l, t, w, h, scale := p.brushBounds(&m)
	if w < 4 || h < 4 {
		return
	}
	n := w * h
	mask := make([]float32, n)
	if p.seg != nil && !full {
		mask = rtAllowed(m, w, h, scale)
	} else {
		rtPoly(mask, w, h, &m, rtOutline, 1)
	}
	rtGuard(mask, w, h, m)
	soft := rtBlur(mask, w, h, max(1, int(scale*(.006+.00025*float64(s.Feather)))))
	var region []float32
	if zone >= 0 && overlay != nil && focus == id {
		region = make([]float32, n)
	}
	zones := rtZones(&m, w, h, s, scale, zone, region)
	if region != nil {
		region = rtBlur(region, w, h, max(1, int(scale*.036)))
	}
	lum := make([]float32, n)
	lids := rtLids(&m, w, h)
	skin := make([]float32, n)
	top, chin := m[10], m[152]
	ax, ay := chin.x-top.x, chin.y-top.y
	axis := max(1, ax*ax+ay*ay)
	// Estimate chroma from both cheeks and forehead to accommodate skin tone and lighting.
	var cr, cb float64
	for _, k := range []int{205, 425, 151, 116, 345} {
		q := m[k]
		off := 4 * ((t+min(h-1, max(0, int(q.y))))*p.size.w + l + min(w-1, max(0, int(q.x))))
		cr += (float64(p.src[off+2]) - float64(p.src[off+1])) / 5
		cb += (float64(p.src[off]) - float64(p.src[off+1])) / 5
	}
	for y := range h {
		for x := range w {
			i := y*w + x
			j := 4 * ((t+y)*p.size.w + l + x)
			a := p.src[j : j+3]
			blue, g, red := float64(a[0]), float64(a[1]), float64(a[2])
			lum[i] = float32(.299*red + .587*g + .114*blue)
			chroma := math.Abs(red-g-cr) + math.Abs(blue-g-cb)
			mask[i] *= float32(rtClip((float64(soft[i]) - .57) * 2.4))
			soft[i] = zones[i] * float32(rtClip((74-chroma)/48)*rtClip((float64(lum[i])-12)/36))
			skin[i] = mask[i]
			if p.seg != nil && !full {
				face, _, hair := p.seg.sample(l+x, t+y, a)
				if id < len(p.detail) && p.detail[id] != nil {
					f, _, h := p.detail[id].sample(l+x, t+y, a)
					face = .35*face + .65*f
					hair = .35*hair + .65*h
				}
				probability := rtClip((face - .08) / .72)
				if !p.opts.NoHair {
					probability *= rtClip(1 - hair*1.6)
					depth := ((float64(x)-top.x)*ax + (float64(y)-top.y)*ay) / axis
					if depth < .36 && hair > .01 {
						// Recover skin-coloured gaps in a mixed model pixel, never opaque hair.
						confidence := rtClip((46-chroma)/30) * rtClip((float64(lum[i])-55)/60)
						gap := confidence * rtClip((.36-depth)*14) * rtClip((.95-hair)*3) * rtClip(face*10) * float64(s.Detail[5]) * .01
						probability += gap * (1 - probability) * rtClip(hair*(2+float64(s.Detail[6])*.04))
					}
				}
				if beauty && !p.opts.NoHair {
					probability *= rtClip((.80 - hair) * 6)
				}
				mask[i] *= float32(probability)
				skin[i] = mask[i]
				soft[i] = .3*soft[i] + .7*zones[i]
			}
		}
	}
	if !full && p.seg != nil {
		p.refineOutline(mask, m, l, t, w, h, scale)
		rtGuard(mask, w, h, m)
		copy(skin, mask)
	}
	if !p.opts.NoHair && !full && s.Detail[4] > 0 {
		rtFringe(&m, w, h, scale, lum, mask, skin, s)
	}
	if beauty {
		rtBeautyEdges(mask, skin, lum, w, h, scale)
	}
	for i, eye := range lids {
		if beauty {
			mask[i] *= float32(mix)
		}
		if eye > 0 && zones[i] > 0 {
			soft[i] *= 1 + eye*float32(s.Detail[7])*.018
			soft[i] = min(1, soft[i])
		}
	}
	var repairMask []float32
	if !s.Protect && (s.Repair[0] > 0 || s.Repair[1] > 0) {
		repairMask = make([]float32, n)
		for i := range repairMask {
			repairMask[i] = mask[i] * zones[i] * (1 - .85*lids[i])
		}
	}
	if full {
		mask = rtAllowed(m, w, h, scale)
		for i := range mask {
			soft[i] = mask[i]
			if repairMask != nil {
				repairMask[i] = mask[i]
			}
		}
	}
	if repairMask != nil {
		p.repairSpots(dst, lum, repairMask, soft, w, h, l, t, scale, s.Repair)
		if focus == id && overlay != nil {
			for i, a := range repairMask {
				if region != nil {
					a *= region[i]
				}
				overlay[(t+i/w)*p.size.w+l+i%w] = rtByte(float64(a) * 255)
			}
		}
	}
	var micro []float32
	if beauty && scale >= 500 {
		micro = rtSkinMean(lum, skin, w, h, max(1, int(scale*.0013)))
	}
	fine := rtSkinMean(lum, skin, w, h, max(1, int(scale*.003)))
	mid := rtSkinMean(fine, skin, w, h, max(2, int(scale*.012)))
	low := rtSkinMean(mid, skin, w, h, max(3, int(scale*.032)))
	var energy []float32
	if s.Texture[rtAdaptive] > 0 {
		energy = rtRoughness(fine, mid, skin, w, h, max(2, int(scale*.013)))
	}
	var tone []float32
	if s.Detail[0] > 0 || beauty {
		tone = rtSkinMean(low, skin, w, h, max(4, int(scale*.085)))
	}
	// Reconstruct by adjusting mid-band unevenness and low-frequency shadows.
	// Fine residual remains intact at 100% retention.
	for i := range mask {
		mask[i] *= soft[i]
		if mask[i] == 0 {
			continue
		}
		x, y := i%w, i/w
		j := 4 * ((t+y)*p.size.w + l + x)
		detail := float64(lum[i] - fine[i])
		uneven := float64(fine[i] - mid[i])
		shadow := float64(mid[i] - low[i])
		edge := 1 / (1 + math.Pow(math.Abs(uneven)/20, 2) + math.Pow(math.Abs(shadow)/22, 2))
		if s.Protect && detail+uneven < -12 {
			edge *= rtClip((32 + detail + uneven) / 20)
		}
		weight := float64(mask[i]) * edge
		if full && !s.Protect {
			weight = 1
		}
		if len(coverage) > 0 && coverage[0] != nil {
			coverage[0][j/4] = max(coverage[0][j/4], rtByte(weight*255))
		}
		if overlay != nil && focus == id {
			a := weight
			if region != nil {
				a *= float64(region[i])
			}
			overlay[j/4] = max(overlay[j/4], rtByte(a*255))
		}
		sample := rtTextureSample{light: float64(low[i])}
		if repairMask != nil {
			sample.repaired = float64(repairMask[i])
		}
		if energy != nil {
			sample.energy = float64(energy[i])
		}
		shift := sample.bands(detail, uneven, shadow, float64(lids[i]), weight, &s)
		if micro != nil && sample.repaired == 0 {
			// Split the pore band from the finest grain. Smooth the pore band only
			// in coherent skin; avoid haloing high-contrast boundaries.
			pore := float64(micro[i] - fine[i])
			grain := float64(lum[i] - micro[i])
			k := s.Beauty.Knobs
			power := float64(k[1]) * .01 * rtClip((18-math.Abs(pore))/12)
			if s.Beauty.Kind == 2 {
				power *= 1.3
			}
			shift += weight * power * (-pore*.20 + grain*.16*float64(k[7])*.01)
		}
		if tone != nil && lids[i] > 0 {
			shift += weight * float64(lids[i]) * float64(s.Detail[0]) * .01 * min(18, max(0, float64(tone[i]-low[i])))
		}
		peak := float64(max(dst[j], dst[j+1], dst[j+2]))
		shift += rtSheen(float64(low[i]), peak, shadow, weight, &s)
		for c := range 3 {
			dst[j+c] = rtByte(float64(dst[j+c]) + shift)
		}
		if beauty {
			s.Beauty.grade(dst[j:j+3], float64(low[i]), float64(tone[i]), weight, match)
		}
		mask[i] = float32(weight)
	}
	if v[2] == 0 && s.Detail[0] == 0 {
		return
	}
	for _, c := range []int{0, 2} {
		for y := range h {
			for x := range w {
				i := y*w + x
				j := 4 * ((t+y)*p.size.w + l + x)
				fine[i] = float32(dst[j+c]) - (.299*float32(dst[j+2]) + .587*float32(dst[j+1]) + .114*float32(dst[j]))
			}
		}
		avg := rtSkinMean(fine, skin, w, h, max(2, int(scale*.018)))
		for i, k := range mask {
			if k > 0 {
				j := 4 * ((t+i/w)*p.size.w + l + i%w)
				diff := float64(avg[i] - fine[i])
				natural := 1 - float64(s.Texture[rtColor])*.009*rtClip((14-math.Abs(diff))/11)
				delta := float64(k) * min(1, natural*float64(v[2])*.01+float64(lids[i])*float64(s.Detail[0])*.007) * diff
				dst[j+c] = rtByte(float64(dst[j+c]) + delta)
				dst[j+1] = rtByte(float64(dst[j+1]) - delta*[]float64{.194, 0, .509}[c])
			}
		}
	}
}
func rtGuard(mask []float32, w, h int, m rtMesh) {
	for k, ids := range rtExclude {
		guard := m
		if k < 2 {
			var center rtXY
			for _, idx := range ids {
				center.x += m[idx].x / float64(len(ids))
				center.y += m[idx].y / float64(len(ids))
			}
			for _, idx := range ids {
				guard[idx].x += (m[idx].x - center.x) * .12
				guard[idx].y += (m[idx].y - center.y) * .14
			}
		}
		rtPoly(mask, w, h, &guard, ids, 0)
	}

}

// Permit small corrections at the hairline and jaw without including other faces.
func rtAllowed(m rtMesh, w, h int, scale float64) []float32 {
	a := make([]float32, w*h)
	outer := m
	for _, i := range rtOutline {
		q := m[i]
		dx, dy := q.x-m[1].x, q.y-m[1].y
		k := .052 * scale / max(1, math.Hypot(dx, dy))
		outer[i] = rtXY{q.x + dx*k, q.y + dy*k}
	}
	rtPoly(a, w, h, &outer, rtOutline, 1)
	rtGuard(a, w, h, m)
	return a
}
func (d rtStroke) dab(w, h int, visit func(int, float32)) {
	if d.R <= 0 {
		return
	}
	for y := max(0, int(d.Y-d.R)); y < min(h, int(d.Y+d.R)+1); y++ {
		for x := max(0, int(d.X-d.R)); x < min(w, int(d.X+d.R)+1); x++ {
			dist := math.Hypot(float64(x)-d.X, float64(y)-d.Y)
			if dist >= d.R {
				continue
			}
			a := 1.0
			if d.Soft > 0 {
				a = rtClip((1 - dist/d.R) / d.Soft)
			}
			if a > 0 {
				visit(y*w+x, float32(a))
			}
		}
	}
}
func (p *rtPhoto) brushBounds(m *rtMesh) (int, int, int, int, float64) {
	l, t, r, b := p.size.w, p.size.h, 0, 0
	for _, i := range rtOutline {
		q := m[i]
		l = min(l, int(q.x))
		t = min(t, int(q.y))
		r = max(r, int(q.x)+1)
		b = max(b, int(q.y)+1)
	}
	scale := float64(max(r-l, b-t))
	pad := int(scale*.06) + 2
	l = max(0, l-pad)
	t = max(0, t-pad)
	w, h := min(p.size.w, r+pad)-l, min(p.size.h, b+pad)-t

	for i := range m {
		m[i].x -= float64(l)
		m[i].y -= float64(t)
	}

	return l, t, w, h, scale
}
