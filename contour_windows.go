package main

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"math"
	"sync"
	"unsafe"
)

// Intel facial-landmarks-35-adas-0002. See NOTICE.md and tools/models/contour.py.
//
//go:embed internal/art/contour.bin
var contourModel []byte
var contourVerified = sync.OnceValue(func() bool {
	return fmt.Sprintf("%x", sha256.Sum256(contourModel)) == "0bcb5a24f333c5c2f20072628926e5344496bccc3f83cc8ef2cf1c1dc4564753"
})

// 2% bins. Zero means unusable. Discard the 35 points immediately.
type contourShape [4]uint8

func contourRatios(points [70]float32) (empty contourShape) {
	for _, x := range points {
		if !(x >= 0 && x <= 1) {
			return
		}
	}
	x := func(i int) float64 { return float64(points[i*2]) }
	y := func(i int) float64 { return float64(points[i*2+1]) }
	dist := func(a, b int) float64 { return math.Hypot(x(a)-x(b), y(a)-y(b)) }
	width := dist(18, 34)
	// Require bilateral agreement and a visible jaw. Roll is removed by
	// measuring relative to the line between the temples.
	if width < .42 || x(34)-x(18) < .82*width || y(26) < .64 || y(26) > .99 {
		return
	}
	height := func(i int) float64 {
		return ((y(i)-y(18))*(x(34)-x(18)) - (x(i)-x(18))*(y(34)-y(18))) / (width * width)
	}
	for _, i := range []int{4, 26} {
		if math.Abs(dist(i, 18)-dist(i, 34)) > .22*width {
			return
		}
	}
	if height(26) < .48 || height(26) > 1.2 || height(10) < .15 || height(10) >= height(26) {
		return
	}
	var out contourShape
	for i, d := range []float64{height(26), dist(22, 30) / width, dist(24, 28) / width, height(26) - height(10)} {
		if d < .1 || d > 1.3 {
			return
		}
		out[i] = uint8(math.Round(d * 50))
	}
	return out
}
func contourPredict(img renderBitmap, faces []subjectBox) (shape contourShape, err error) {
	if len(faces) != 1 {
		return
	}
	f := faces[0]
	w, h := float64(img.size.w), float64(img.size.h)
	side := int(math.Round(1.18 * max(f.w*w, f.h*h)))
	if min(f.w*w, f.h*h) < 40 || side > min(img.size.w, img.size.h) {
		return
	}
	box := renderBox{int((f.x+.5*f.w)*w) - side/2, int((f.y+.5*f.h)*h) - side/2, side, side}
	if box.x < 0 || box.y < 0 || box.x+side > int(w) || box.y+side > int(h) {
		return
	}
	raw, err := renderSample(img, box, renderSize{60, 60})
	if err != nil {
		return shape, err
	}
	if !contourVerified() {
		return shape, fmt.Errorf("轮廓模型校验失败")
	}
	session, err := openOrtGraph("", contourModel)
	if err != nil {
		return shape, err
	}
	defer session.close()
	var in [10800]float32
	for i := range 3600 {
		for c := range 3 {
			in[c*3600+i] = float32(raw[i*4+c])
		}
	}
	var out [70]float32
	if err = session.runInto(out[:], "align_fc3", clipInput{"data", unsafe.Pointer(&in[0]), uintptr(len(in) * 4), 1, []int64{1, 3, 60, 60}}); err != nil {
		return shape, err
	}
	return contourRatios(out), nil
}
