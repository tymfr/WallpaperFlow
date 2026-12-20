package main

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"math"
	"sync"
	"unsafe"
)

//go:embed internal/art/sface.bin
var peopleModel []byte
var peopleGraphsOK = sync.OnceValue(func() bool {
	return fmt.Sprintf("%x", sha256.Sum256(peopleModel)) == "2b0e941e6f16cc048c20aee0c8e31f569118f65d702914540f7bfdc14048d78a" && fmt.Sprintf("%x", sha256.Sum256(subjectYuNet)) == "8f2383e4dd3cfbb4553ea8718107fc0423210dc964f9f4280604804ed2552fa4"
})

type peopleGraphs struct{ detect, match *clipSession }

func (m *peopleGraphs) close() {
	if m.detect != nil {
		m.detect.close()
		m.detect = nil
	}
	if m.match != nil {
		m.match.close()
		m.match = nil
	}
}
func (m *peopleGraphs) open() error {
	if m.detect != nil && m.match != nil {
		return nil
	}
	if !peopleGraphsOK() {
		return errPrivateData
	}
	var err error
	m.detect, err = openOrtGraph("", subjectYuNet)
	if err != nil {
		return err
	}
	m.match, err = openOrtGraph("", peopleModel)
	if err != nil {
		m.close()
	}
	return err
}

// Least-squares similarity alignment from the five YuNet landmarks to
// the SFace 112 x 112 reference pose. All coordinates are transient.
func alignedPortrait(src renderBitmap, f facePoints) ([]float32, error) {
	ref := [5][2]float64{{38.2946, 51.6963}, {73.5318, 51.5014}, {56.0252, 71.7366}, {41.5493, 92.3655}, {70.7299, 92.2041}}
	var x, y, u, v, a, b, den float64
	for i, p := range ref {
		x += p[0] / 5
		y += p[1] / 5
		u += f.points[i][0] / 5
		v += f.points[i][1] / 5
	}
	for i, p := range ref {
		dx, dy := p[0]-x, p[1]-y
		du, dv := f.points[i][0]-u, f.points[i][1]-v
		a += dx*du + dy*dv
		b += dx*dv - dy*du
		den += dx*dx + dy*dy
	}
	a /= den
	b /= den
	scale := math.Hypot(a, b)
	if !(scale > .22 && scale < math.Max(float64(src.size.w), float64(src.size.h))/40) {
		return nil, nil
	}
	// Bound native sampling even on a very large photograph.
	radius := 80 * scale
	left, top := max(0, int(u-radius)), max(0, int(v-radius))
	w, h := min(src.size.w, int(u+radius)+1)-left, min(src.size.h, int(v+radius)+1)-top
	if w <= 0 || h <= 0 {
		return nil, nil
	}
	const side = 224
	pixels, e := renderSample(src, renderBox{left, top, w, h}, renderSize{side, side})
	if e != nil {
		return nil, e
	}
	defer clear(pixels)
	input := make([]float32, 3*112*112)
	for j := range 112 {
		for i := range 112 {
			dx, dy := float64(i)-x, float64(j)-y
			sx := (u + a*dx - b*dy - float64(left)) * side / float64(w)
			sy := (v + b*dx + a*dy - float64(top)) * side / float64(h)
			if sx < 0 || sy < 0 || sx >= side-1 || sy >= side-1 {
				continue
			}
			ix, iy := int(sx), int(sy)
			px, py := float32(sx-float64(ix)), float32(sy-float64(iy))
			for c := range 3 {
				at := 4*(iy*side+ix) + 2 - c
				line := func(k int) float32 { return float32(pixels[k])*(1-px) + float32(pixels[k+4])*px }
				input[c*112*112+j*112+i] = line(at)*(1-py) + line(at+4*side)*py
			}
		}
	}
	return input, nil
}
func (m *peopleGraphs) vector(src renderBitmap, f facePoints) ([]byte, error) {
	input, err := alignedPortrait(src, f)
	if err != nil || input == nil {
		return nil, err
	}
	defer clear(input)
	vec := make([]float32, 128)
	defer clear(vec)
	if e := m.match.runInto(vec, "fc1", clipInput{"data", unsafe.Pointer(&input[0]), uintptr(4 * len(input)), 1, []int64{1, 3, 112, 112}}); e != nil {
		return nil, e
	}
	if normalizeModelVector(vec) != nil {
		return nil, nil
	}
	code := make([]byte, len(vec))
	for i, x := range vec {
		code[i] = byte(int8(max(-127, min(127, int(math.Round(float64(x)*255))))))
	}
	return code, nil
}
func personCosine(a, b []byte) float64 {
	if len(a) != 128 || len(b) != 128 {
		return -1
	}
	var xy, xx, yy int
	for i, v := range a {
		x, y := int(int8(v)), int(int8(b[i]))
		xy += x * y
		xx += x * x
		yy += y * y
	}
	if xx == 0 || yy == 0 {
		return -1
	}
	return float64(xy) / math.Sqrt(float64(xx)*float64(yy))
}
