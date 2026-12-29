package desktop

import "math"

// Freehand coordinates stay in source pixels, independent of face detection.
// Compute only touched tiles and sample beyond tile boundaries for the filters.
const rtTileSide = 192

type rtScope struct{ FaceOnly, SkinOnly, Guard bool }
type rtTile struct {
	box                            renderBox
	target, base, before, coverage []byte
	face                           []int
	guard                          []float32
	serial                         int
}
type rtSheet struct {
	tiles  map[[2]int]*rtTile
	serial int
}

func (s *rtSheet) begin() { s.serial++ }
func (p *rtPhoto) tile(x, y int, pixels []byte) *rtTile {
	b := renderBox{x, y, min(rtTileSide, p.size.w-x), min(rtTileSide, p.size.h-y)}
	n := b.w * b.h
	t := &rtTile{box: b, target: make([]byte, 4*n), base: make([]byte, 4*n), before: make([]byte, 4*n), coverage: make([]byte, n), face: make([]int, n), guard: make([]float32, n)}
	for i := range t.guard {
		t.guard[i] = 1
	}
	for id, m := range p.faces {
		for j := range m {
			m[j].x -= float64(x)
			m[j].y -= float64(y)
		}
		inside := make([]float32, n)
		rtPoly(inside, b.w, b.h, &m, rtOutline, 1)
		for j, a := range inside {
			if a > 0 {
				t.face[j] = id + 1
			}
		}
		rtGuard(t.guard, b.w, b.h, m)
	}
	scale := min(1600, max(220, max(p.size.w, p.size.h)/3))
	r := max(2, scale/80)
	pad := r*3 + 6
	l, top := max(0, x-pad), max(0, y-pad)
	w, h := min(p.size.w, x+b.w+pad)-l, min(p.size.h, y+b.h+pad)-top
	lum := make([]float32, w*h)
	for j := range h {
		for i := range w {
			k := 4 * ((top+j)*p.size.w + l + i)
			lum[j*w+i] = .299*float32(p.src[k+2]) + .587*float32(p.src[k+1]) + .114*float32(p.src[k])
		}
	}
	fine := rtBlur(lum, w, h, max(1, r/5))
	mid := rtBlur(fine, w, h, r)
	low := rtBlur(mid, w, h, r)
	for j := range b.h {
		for i := range b.w {
			k := 4 * ((y+j)*p.size.w + x + i)
			v := (y+j-top)*w + x + i - l
			off := 4 * (j*b.w + i)
			copy(t.base[off:off+4], pixels[k:k+4])
			detail := float64(lum[v] - fine[v])
			diff := float64(mid[v] - fine[v])
			tone := float64(low[v] - mid[v])
			// Retain fine pores while suppressing compact local dark spots.
			spot := rtClip((diff - 5) / 20)
			shift := diff*.94 + tone*.62 - detail*(.24+.63*spot) + rtGlow(float64(low[v]), float64(max(p.src[k], p.src[k+1], p.src[k+2])), 1, 46)
			for c := range 3 {
				t.target[off+c] = rtByte(float64(p.src[k+c]) + shift)
			}
		}
	}
	return t
}
func (s *rtSheet) dab(p *rtPhoto, pass rtPass, d rtStroke, dst, mask []byte, maskOnly bool) (hit, changed bool) {
	if s.tiles == nil {
		s.tiles = map[[2]int]*rtTile{}
	}
	d.dab(p.size.w, p.size.h, func(k int, a float32) {
		x, y := k%p.size.w, k/p.size.w
		key := [2]int{x / rtTileSide, y / rtTileSide}
		t := s.tiles[key]
		if t == nil {
			t = p.tile(key[0]*rtTileSide, key[1]*rtTileSide, dst)
			s.tiles[key] = t
		}
		i := (y-t.box.y)*t.box.w + x - t.box.x
		if (pass.Scope.Guard && t.guard[i] == 0) || (pass.Scope.FaceOnly && t.face[i] != pass.Face+1) {
			return
		}
		if pass.Scope.SkinOnly {
			if p.seg == nil {
				return
			}
			face, body, hair := p.seg.sample(x, y, p.src[4*k:])
			if face+body < .5 || hair > .4 {
				return
			}
		}
		hit = true
		if t.serial != s.serial {
			clear(t.coverage)
			t.serial = s.serial
		}
		next := byte(a*255 + .5)
		if next <= t.coverage[i] {
			return
		}
		if t.coverage[i] == 0 {
			copy(t.before[4*i:4*i+4], dst[4*k:4*k+4])
		}
		prev := t.coverage[i]
		t.coverage[i] = next
		if pass.Mask && mask != nil {
			target := float64(255)
			if pass.Restore {
				target = 0
			}
			mix := float64(next-prev) / float64(255-prev)
			old := mask[k]
			mask[k] = rtByte(float64(old)*(1-mix) + target*mix)
			changed = changed || mask[k] != old
		}
		if maskOnly {
			return
		}
		mix := float64(next) / 255
		if !pass.Restore {
			mix *= rtClip(float64(pass.Strength) / 100)
		}
		for c := range 3 {
			target := t.target[4*i+c]
			if pass.Restore {
				target = p.src[4*k+c]
			}
			from := t.before[4*i+c]
			if pass.Fixed && !pass.Restore {
				from = t.base[4*i+c]
			}
			out := rtByte(float64(from)*(1-mix) + float64(target)*mix)
			if out != dst[4*k+c] {
				changed = true
				dst[4*k+c] = out
			}
		}
	})
	return
}

func (p *rtPhoto) extraSkin(dst, mask []byte, e rtEdit) {
	o := p.opts
	if p.seg == nil || !(o.Body || o.Neck || o.Ears) {
		return
	}
	var boxes []renderBox
	for _, m := range p.faces {
		x, y, w, h, _ := p.brushBounds(&m)
		boxes = append(boxes, renderBox{x, y, w, h})
	}
	for y := 0; y < p.size.h; y += rtTileSide {
		for x := 0; x < p.size.w; x += rtTileSide {
			var tile *rtTile
			for j := y; j < min(y+rtTileSide, p.size.h); j++ {
				for i := x; i < min(x+rtTileSide, p.size.w); i++ {
					k := j*p.size.w + i
					ear, neck := false, false
					for _, b := range boxes {
						xx, yy := math.Abs(float64(i-b.x)/float64(b.w)-.5), float64(j-b.y)/float64(b.h)
						ear = ear || xx > .39 && xx < .64 && yy > .32 && yy < .76
						neck = neck || xx < .37 && yy > .81 && yy < 1.50
					}
					if !o.Body && !(o.Neck && neck || o.Ears && ear) {
						continue
					}
					f, b, hair := p.seg.sample(i, j, p.src[k*4:])
					if ear && o.Ears {
						b += f
					}
					if b < .35 || hair > .32 {
						continue
					}
					if tile == nil {
						tile = p.tile(x, y, dst)
					}
					idx := (j-y)*tile.box.w + i - x
					if tile.face[idx] != 0 || tile.guard[idx] == 0 {
						continue
					}
					a := rtClip((b-.35)/.55) * float64(e.Base.Values[0]) / 100
					for c := range 3 {
						dst[4*k+c] = rtByte(float64(dst[4*k+c])*(1-a) + float64(tile.target[4*idx+c])*a)
					}
					if mask != nil {
						mask[k] = rtByte(255 * a)
					}
				}
			}
		}
	}
}
