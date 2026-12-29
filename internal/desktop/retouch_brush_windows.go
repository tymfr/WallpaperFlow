package desktop

// Only the active face needs a live full-strength layer. The immutable original
// is the eraser target. Replaying the same dabs also produces the final PNG.
type rtBrushLayer struct {
	mesh     rtMesh
	base     []byte
	local    []byte
	coverage []byte
	before   []byte
	box      renderBox
	allowed  []float32
	pixels   []byte
	face     int
	settings rtSettings
}

func (p *rtPhoto) prepareBrush(id int, s rtSettings) *rtBrushLayer {
	if id < 0 || id >= len(p.faces) {
		return nil
	}
	m := p.faces[id]
	x, y, w, h, scale := p.brushBounds(&m)
	if w < 4 || h < 4 {
		return nil
	}
	crop := rtPhoto{size: renderSize{w, h}, src: make([]byte, w*h*4)}
	for row := range h {
		src := ((row+y)*p.size.w + x) * 4
		copy(crop.src[row*w*4:(row+1)*w*4], p.src[src:src+w*4])
	}
	layer := &rtBrushLayer{mesh: m, box: renderBox{x, y, w, h}, allowed: rtAllowed(m, w, h, scale), face: id, settings: s}
	layer.pixels = append([]byte(nil), crop.src...)
	crop.face(layer.pixels, nil, m, rtEdit{Base: s}, 0, 0, -1, true)
	return layer
}
func (a *rtBrushLayer) apply(p *rtPhoto, d rtStroke, dst, mask []byte) (hit, changed bool) {
	b := a.box
	d.X -= float64(b.x)
	d.Y -= float64(b.y)
	d.dab(b.w, b.h, func(i int, alpha float32) {
		if a.allowed[i] == 0 {
			return
		}
		hit = true
		k := (b.y+i/b.w)*p.size.w + b.x + i%b.w
		src, offset := a.pixels, i*4
		target := float32(255)
		if d.Erase {
			src, offset = p.src, k*4
			target = 0
		}
		if mask != nil {
			old := mask[k]
			mask[k] = byte(float32(mask[k])*(1-alpha) + target*alpha + .5)
			changed = changed || old != mask[k]
		}
		if dst == nil {
			return
		}
		for c := range 3 {
			v := dst[k*4+c]
			out := byte(float32(v)*(1-alpha) + float32(src[offset+c])*alpha + .5)
			if v != out {
				changed = true
				dst[k*4+c] = out
			}
		}
	})
	return
}

// A pass is one mouse-down to mouse-up gesture. Its opacity is independent
// of the number of move events delivered by Windows.
type rtPass struct {
	Free, Mask bool
	Scope      rtScope
	Face       int
	Restore    bool
	Fixed      bool
	Strength   int
	Dabs       []rtStroke
}

func (a *rtBrushLayer) captureBase(p *rtPhoto, pix []byte) {
	b := a.box
	a.base = make([]byte, b.w*b.h*4)
	for y := range b.h {
		start := 4 * ((b.y+y)*p.size.w + b.x)
		copy(a.base[y*b.w*4:(y+1)*b.w*4], pix[start:start+4*b.w])
	}
}
func (a *rtBrushLayer) beginLocal() {
	if a.local == nil {
		// Use a second, moderate treatment on the full-coverage result. The
		// original remains the source for restoring pixels and protected detail.
		crop := rtPhoto{size: renderSize{a.box.w, a.box.h}, src: a.pixels}
		a.local = append([]byte(nil), a.pixels...)
		s := rtDewy
		s.Values = [6]int{58, 82, 45, 28, 65, 38}
		s.Glow = 14
		s.Repair = [3]int{94, 88, 56}
		s.Protect = a.settings.Protect
		crop.face(a.local, nil, a.mesh, rtEdit{Base: s}, 0, 0, -1, true)
		a.coverage = make([]byte, len(a.allowed))
		a.before = make([]byte, len(a.pixels))
	} else {
		clear(a.coverage)
	}
}
func (a *rtBrushLayer) localDab(p *rtPhoto, pass rtPass, d rtStroke, dst []byte) (hit, changed bool) {
	b := a.box
	d.X -= float64(b.x)
	d.Y -= float64(b.y)
	d.dab(b.w, b.h, func(i int, alpha float32) {
		if a.allowed[i] == 0 {
			return
		}
		hit = true
		k := 4 * ((b.y+i/b.w)*p.size.w + b.x + i%b.w)
		j := 4 * i
		next := byte(alpha*255 + .5)
		if next <= a.coverage[i] {
			return
		}
		if a.coverage[i] == 0 {
			copy(a.before[j:j+3], dst[k:k+3])
		}
		a.coverage[i] = next
		src, off := a.local, j
		mix := float64(next) / 255
		if pass.Restore {
			src, off = p.src, k
		} else {
			mix *= rtClip(float64(pass.Strength) / 100)
		}
		for c := range 3 {
			from := a.before[j+c]
			if pass.Fixed && !pass.Restore {
				from = a.base[j+c]
			}
			v := rtByte(float64(from)*(1-mix) + float64(src[off+c])*mix)
			if v != dst[k+c] {
				dst[k+c] = v
				changed = true
			}
		}
	})
	return
}
