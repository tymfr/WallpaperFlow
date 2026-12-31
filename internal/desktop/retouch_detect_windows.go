package desktop

import (
	"crypto/sha256"
	"fmt"
	"math"
	"photo-rotator/internal/art"
	"sync"
	"sync/atomic"
	"unsafe"
)

type rtOptions struct {
	Quality                          int // 0 HD, 1 fast, 2 high-resolution tiles
	NoSkin, NoHair, Ears, Neck, Body bool
}
type rtROI struct{ X, Y, W, H int }

var rtSkinOK = sync.OnceValue(func() bool {
	return fmt.Sprintf("%x", sha256.Sum256(art.SkinModel)) == "7b272a04c542982a06d46d6663f04678571298ffbf3774ad4f693a595eadb86b"
})

type rtSeg struct {
	box   renderBox
	rgb   []byte
	probs [][3]float32
}

func rtSegment(b renderBitmap, r renderBox, s *clipSession) (*rtSeg, error) {
	const side = 256
	pix, err := renderSample(b, r, renderSize{side, side})
	if err != nil {
		return nil, err
	}
	x := make([]float32, side*side*3)
	for i := 0; i < side*side; i++ {
		for c := range 3 {
			x[i*3+c] = float32(pix[i*4+2-c])/127.5 - 1
		}
	}
	out := make([]float32, side*side*6)
	err = s.runOutputs([]string{"logits"}, [][]float32{out}, clipInput{"image", unsafe.Pointer(&x[0]), uintptr(4 * len(x)), 1, []int64{1, 256, 256, 3}})
	if err != nil {
		return nil, err
	}
	seg := &rtSeg{r, pix, make([][3]float32, side*side)}
	for i := range seg.probs {
		q := out[i*6 : i*6+6]
		peak := max(q[0], q[1], q[2], q[3], q[4], q[5])
		sum := float32(0)
		for j := range q {
			q[j] = float32(math.Exp(float64(q[j] - peak)))
			sum += q[j]
		}
		if !(sum >= 1) {
			return nil, fmt.Errorf("无效分割结果")
		}
		seg.probs[i] = [3]float32{q[3] / sum, q[2] / sum, q[1] / sum}
	}
	return seg, nil
}

// Joint bilateral upsampling: native RGB guides the boundary between hair,
// clothes and skin. Values are face, body, hair probabilities, respectively.
func (s *rtSeg) sample(x, y int, pix []byte) (float64, float64, float64) {
	if s == nil {
		return 1, 0, 0
	}
	r := s.box
	fx, fy := (float64(x-r.x)+.5)*256/float64(r.w)-.5, (float64(y-r.y)+.5)*256/float64(r.h)-.5
	ix, iy := int(math.Floor(fx)), int(math.Floor(fy))
	var sum, a, b, c float64
	for v := iy; v <= iy+1; v++ {
		for u := ix; u <= ix+1; u++ {
			k := min(255, max(0, v))*256 + min(255, max(0, u))
			q := s.probs[k]
			d := 0
			for channel := range 3 {
				delta := int(pix[channel]) - int(s.rgb[4*k+channel])
				d += delta * delta
			}
			w := (1 - math.Abs(float64(u)-fx)) * (1 - math.Abs(float64(v)-fy)) / (1 + float64(d)/1800)
			sum += w
			a += w * float64(q[0])
			b += w * float64(q[1])
			c += w * float64(q[2])
		}
	}
	return a / sum, b / sum, c / sum
}

var rtGPUDevice atomic.Int32

// Preview and batch export can start together. Keep the skin model's
// DirectML session lifecycle exclusive, including release on error.
var rtSkinSession sync.Mutex

func (p *rtPhoto) segment(b renderBitmap) error {
	if !rtSkinOK() {
		return fmt.Errorf("皮肤模型校验失败")
	}
	if p.opts.NoSkin {
		return nil
	}
	rtSkinSession.Lock()
	defer rtSkinSession.Unlock()
	var last error
	devices := []int{0, 1, 2, -1}
	if known := rtGPUDevice.Load(); known < 0 {
		devices = []int{-1}
	} else if known > 0 {
		devices = []int{int(known - 1), -1}
	}
	for _, device := range devices {
		gpu := device >= 0
		s, err := openOrtDevice("", art.SkinModel, device)
		if err != nil {
			last = err
			continue
		}
		seg, err := rtSegment(b, b.size.box(), s)
		if err == nil {
			p.seg = seg
			p.gpu = gpu
			if gpu {
				rtGPUDevice.Store(int32(device + 1))
			} else {
				rtGPUDevice.Store(-1)
			}
			if p.opts.Quality == 2 {
				p.detail = make([]*rtSeg, len(p.faces))
				for i, m := range p.faces {
					x, y, w, h, _ := p.brushBounds(&m)
					if w > 0 && h > 0 {
						margin := max(w, h) / 3
						l, t := max(0, x-margin), max(0, y-margin)
						p.detail[i], _ = rtSegment(b, renderBox{l, t, min(b.size.w, x+w+margin) - l, min(b.size.h, y+h+margin) - t}, s)
					}
				}
			}
			s.close()
			return nil
		}

		last = err
		s.close()
	}
	return last
}
func rtDetect(b renderBitmap, o rtOptions, rois []rtROI) ([]subjectBox, error) {
	w, h := b.size.w, b.size.h
	if fmt.Sprintf("%x", sha256.Sum256(subjectYuNet)) != "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4" {
		return nil, fmt.Errorf("人脸模型校验失败")
	}
	s, err := openOrtGraph("", subjectYuNet)
	if err != nil {
		return nil, err
	}
	defer s.close()
	var boxes []subjectBox
	add := func(f subjectBox) {
		for _, other := range boxes {
			area := f.intersection(other)
			if area > .42*min(f.w*f.h, other.w*other.h) {
				return
			}
		}
		boxes = append(boxes, f)
	}
	scan := func(r renderBox, threshold float64) error {
		faces, e := detectSubjectRegion(b, r, s, false, threshold)
		if e != nil {
			return e
		}
		for _, f := range faces {
			if (r.x > 0 && f.x < .008) || (r.y > 0 && f.y < .008) || (r.x+r.w < w && f.x+f.w > .992) || (r.y+r.h < h && f.y+f.h > .992) {
				continue
			}
			add(subjectBox{(float64(r.x) + f.x*float64(r.w)) / float64(w), (float64(r.y) + f.y*float64(r.h)) / float64(h), f.w * float64(r.w) / float64(w), f.h * float64(r.h) / float64(h)})
		}
		return nil
	}
	if err = scan(b.size.box(), .78); err != nil {
		return nil, err
	}
	if o.Quality != 1 && (o.Quality == 2 || len(boxes) == 0 || max(w, h) > 1800) {
		grid := 2
		if o.Quality == 2 {
			grid = 3
		}
		tw, th := min(w, max(320, w*3/(grid*2))), min(h, max(320, h*3/(grid*2)))
		for j := range grid {
			for i := range grid {
				if (tw == w && i > 0) || (th == h && j > 0) {
					continue
				}
				if err = scan(renderBox{i * (w - tw) / (grid - 1), j * (h - th) / (grid - 1), tw, th}, .68); err != nil {
					return nil, err
				}
			}
		}
	}
	for _, r := range rois {
		if r.W >= 48 && r.H >= 48 && r.X >= 0 && r.Y >= 0 && r.X <= w-r.W && r.Y <= h-r.H {
			f := subjectBox{float64(r.X) / float64(w), float64(r.Y) / float64(h), float64(r.W) / float64(w), float64(r.H) / float64(h)}
			replaced := false
			for i, old := range boxes {
				if old.intersection(f) > .5*min(old.w*old.h, f.w*f.h) {
					boxes[i] = f
					replaced = true
					break
				}
			}
			if !replaced {
				add(f)
			}
		}
	}
	return boxes, nil
}
