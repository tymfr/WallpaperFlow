package desktop

import (
	"crypto/sha256"
	"fmt"
	"math"
	"photo-rotator/internal/art"
	"slices"
	"sync"
	"unsafe"
)

// Each face defines a padded upper/full body proposal. Keep only
// poses whose nose projects back onto that face.
type rtFrame struct {
	center         rtXY
	side, cos, sin float64
}

func (f rtFrame) project(x, y float64) rtXY {
	return rtXY{f.center.x + f.side*(x*f.cos-y*f.sin), f.center.y + f.side*(x*f.sin+y*f.cos)}
}
func (f rtFrame) local(x, y float64) (float64, float64) {
	x -= f.center.x
	y -= f.center.y
	return (x*f.cos + y*f.sin) / f.side, (y*f.cos - x*f.sin) / f.side
}
func rtDist(a, b rtXY) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }

type rtSkeleton struct {
	frame   rtFrame
	joint   [33]rtXY
	visible [33]bool
	mask    []float32
}
type rtPalm struct {
	center      rtXY
	size, score float64
	points      [7]rtXY
	tips        [21]rtXY
	refined     bool
}
type rtBodies struct {
	poses   []rtSkeleton
	palms   []rtPalm
	warning string
}

var rtPoseOK = sync.OnceValue(func() bool {
	for _, v := range []struct {
		data []byte
		sum  string
	}{
		{art.Bodypose, "9d89c599319a18fb7d2e28451a883476164543182bafca5f09eb2cf767ed2f3f"},
		{art.Bodypalm, "78ff51c38496b7fc8b8ebdb6cc8c1abb02fa6c38427c6848254cdaba57fcce7c"},
		{art.Bodyhand, "db0898ae717b76b075d9bf563af315b29562e11f8df5027a1ef07b02bef6d81c"}} {
		if fmt.Sprintf("%x", sha256.Sum256(v.data)) != v.sum {
			return false
		}
	}
	return true
})

func (p *rtPhoto) predictBody(s *clipSession, f rtFrame, n int, lengths ...int) ([][]float32, error) {
	in := make([]float32, n*n*3)
	for j := range n {
		for i := range n {
			q := f.project((float64(i)+.5)/float64(n)-.5, (float64(j)+.5)/float64(n)-.5)
			if q.x < 0 || q.y < 0 || q.x >= float64(p.size.w) || q.y >= float64(p.size.h) {
				continue
			}
			k := 4 * (int(q.y)*p.size.w + int(q.x))
			for c := range 3 {
				in[3*(j*n+i)+c] = float32(p.src[k+2-c]) / 255
			}
		}
	}
	out := make([][]float32, len(lengths))
	for i, l := range lengths {
		out[i] = make([]float32, l)
	}
	err := s.runOutputs([]string{"Identity", "Identity_1", "Identity_2"}[:len(out)], out, clipInput{"input_1", unsafe.Pointer(&in[0]), uintptr(len(in) * 4), 1, []int64{1, int64(n), int64(n), 3}})
	return out, err
}
func (p *rtPhoto) pose(s *clipSession, m rtMesh) (rtSkeleton, error) {
	scale := max(20., rtDist(m[10], m[152]))
	for _, ratio := range []float64{8.4, 4.4, 2.6} {
		side := min(scale*ratio, 1.55*float64(max(p.size.w, p.size.h)))
		f := rtFrame{m[1], side, 1, 0}
		f.center = f.project(0, max(0, .41-.53*scale/side))
		out, err := p.predictBody(s, f, 256, 195, 1, 65536)
		if err != nil {
			return rtSkeleton{}, err
		}
		if out[1][0] < .45 {
			continue
		}
		a := rtSkeleton{frame: f, mask: out[2]}
		for i := range a.joint {
			q := out[0][i*5:]
			a.joint[i] = f.project(float64(q[0])/256-.5, float64(q[1])/256-.5)
			a.visible[i] = q[3] > -1.4 && q[4] > -1
		}
		if rtDist(a.joint[0], m[1]) < .46*scale {
			return a, nil
		}
	}
	return rtSkeleton{}, nil
}

func (p *rtPhoto) palms(s *clipSession) ([]rtPalm, error) {
	f := rtFrame{rtXY{float64(p.size.w) / 2, float64(p.size.h) / 2}, float64(max(p.size.w, p.size.h)), 1, 0}
	out, err := p.predictBody(s, f, 192, 2016*18, 2016)
	if err != nil {
		return nil, err
	}
	var candidates []rtPalm
	for i, score := range out[1] {
		if score < 0 {
			continue
		}
		cell, grid := i/2, 24
		if i >= 1152 {
			cell, grid = (i-1152)/6, 12
		}
		x, y := (float64(cell%grid)+.5)/float64(grid)-.5, (float64(cell/grid)+.5)/float64(grid)-.5
		q := out[0][18*i:]
		pos := func(j int) rtXY { return f.project(x+float64(q[j])/192, y+float64(q[j+1])/192) }
		a := rtPalm{center: pos(0), size: float64(max(q[2], q[3])) * f.side / 192, score: float64(score)}
		if a.size < 6 {
			continue
		}
		for j := range a.points {
			a.points[j] = pos(4 + 2*j)
		}
		candidates = append(candidates, a)
	}
	slices.SortFunc(candidates, func(a, b rtPalm) int {
		if a.score > b.score {
			return -1
		}
		if a.score < b.score {
			return 1
		}
		return 0
	})
	var palms []rtPalm
	for _, a := range candidates {
		if !slices.ContainsFunc(palms, func(b rtPalm) bool { return rtDist(a.center, b.center) < .6*max(a.size, b.size) }) {
			palms = append(palms, a)
		}
		if len(palms) >= 16 {
			break
		}
	}
	return palms, nil
}

func (p *rtPhoto) refinePalm(s *clipSession, a *rtPalm) error {
	base, mid := a.points[0], a.points[2]
	d := rtDist(base, mid)
	if d < 2 {
		return nil
	}
	f := rtFrame{a.center, 1, (base.y - mid.y) / d, (mid.x - base.x) / d}
	l, t, r, b := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, v := range a.points {
		x, y := f.local(v.x, v.y)
		l = min(l, x)
		r = max(r, x)
		t = min(t, y)
		b = max(b, y)
	}
	f.center = f.project((l+r)*.5, (t+b)*.5-.4*(b-t))
	f.side = 3 * max(r-l, b-t)
	out, err := p.predictBody(s, f, 224, 63, 1)
	if err != nil {
		return err
	}
	if out[1][0] > .65 {
		for i := range a.tips {
			a.tips[i] = f.project(float64(out[0][3*i])/224-.5, float64(out[0][3*i+1])/224-.5)
		}
		a.refined = rtDist(a.tips[0], base) < a.size*.65
	}
	return nil
}

func (p *rtPhoto) detectBodies() rtBodies {
	v := rtBodies{poses: make([]rtSkeleton, len(p.faces))}
	if !rtPoseOK() {
		v.warning = "人体模型校验失败"
		return v
	}
	run := func(model []byte, fn func(*clipSession) error) {
		s, err := openOrtDevice("", model, -1)
		if err == nil {
			defer s.close()
			err = fn(s)
		}
		if err != nil {
			v.warning = "人体识别降级，请检查全身蒙版"
		}
	}
	run(art.Bodypose, func(s *clipSession) error {
		for i, m := range p.faces {
			q, err := p.pose(s, m)
			if err != nil {
				return err
			}
			v.poses[i] = q
		}
		return nil
	})
	run(art.Bodypalm, func(s *clipSession) error { var err error; v.palms, err = p.palms(s); return err })
	if len(v.palms) > 0 {
		run(art.Bodyhand, func(s *clipSession) error {
			for i := range v.palms {
				if err := p.refinePalm(s, &v.palms[i]); err != nil {
					return err
				}
			}
			return nil
		})
	}
	return v
}
