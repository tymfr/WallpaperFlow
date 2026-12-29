package desktop

import (
	"crypto/sha256"
	"fmt"
	"math"
	"photo-rotator/internal/art"
	"sync"
	"unsafe"
)

// MediaPipe Face Landmarker v1. Only the landmark and presence heads.
// See tools/models/mesh.py and NOTICE.md.
var meshModel = art.MeshModel
var meshVerified = sync.OnceValue(func() bool {
	return fmt.Sprintf("%x", sha256.Sum256(meshModel)) == "d7de5cfbe64f77c605c4cdf0b8ec4d086d181b8062c4ab9a9f917f8d6a85c0c2"
})

type meshShape [6][4]uint8

const meshSide = 256

// Crop with the same scale in both directions. Reject clipped faces;
// don't manufacture landmarks by stretching a partial portrait.
func meshPredict(img renderBitmap, faces []subjectBox) (empty meshShape, err error) {
	return meshObserve(img, faces, nil)
}
func meshObserve(img renderBitmap, faces []subjectBox, observe func(*[478 * 3]float32, int, int, int)) (empty meshShape, err error) {
	if len(faces) != 1 {
		return
	}
	f := faces[0]
	w, h := float64(img.size.w), float64(img.size.h)
	if observe == nil && !(min(f.w*w, f.h*h) >= 64 && f.x > 0 && f.y > 0 && f.x+f.w < 1 && f.y+f.h < 1) {
		return
	}
	side := min(int(math.Round(1.40*max(f.w*w, f.h*h))), img.size.w, img.size.h)
	if observe == nil && float64(side) < max(f.w*w, f.h*h)*1.08 {
		return
	}
	left := max(0, min(img.size.w-side, int((f.x+f.w/2)*w)-side/2))
	top := max(0, min(img.size.h-side, int((f.y+f.h/2)*h)-side/2))
	if observe != nil {
		if min(f.w*w, f.h*h) < 48 {
			return
		}
		side = int(math.Round(1.35 * max(f.w*w, f.h*h)))
		left = int((f.x+f.w/2)*w) - side/2
		top = int((f.y+f.h/2)*h) - side/2
	}
	pix, err := renderSample(img, renderBox{left, top, side, side}, renderSize{meshSide, meshSide})
	if err != nil {
		return
	}
	if !meshVerified() {
		return empty, fmt.Errorf("人像模型校验失败")
	}
	session, err := openOrtGraph("", meshModel)
	if err != nil {
		return
	}
	defer session.close()
	const area = meshSide * meshSide
	input := make([]float32, 3*area)
	for i := range area {
		for c := range 3 {
			input[c*area+i] = float32(pix[4*i+2-c]) / 255
		}
	}
	var points [478 * 3]float32
	var presence [1]float32
	err = session.runOutputs([]string{"landmarks", "presence"}, [][]float32{points[:], presence[:]}, clipInput{"image", unsafe.Pointer(&input[0]), uintptr(len(input) * 4), 1, []int64{1, 3, meshSide, meshSide}})
	if err != nil {
		return
	}
	if observe != nil && presence[0] >= 2.2 && presence[0] < 1e4 {
		observe(&points, left, top, side)
	}
	return meshRatios(points, presence[0]), nil
}

// Coordinates and depth exist only during inference. The four groups
// are contour, brows/eyes, proportions and visible expression cues.
// Presence is a raw logit. A zero vector means no usable observation.
func meshRatios(p [478 * 3]float32, presence float32) (empty meshShape) {
	if !(presence >= 2.2 && presence < 1e4) {
		return
	}
	x := func(i int) float64 { return float64(p[i*3]) }
	y := func(i int) float64 { return float64(p[i*3+1]) }
	for _, i := range []int{10, 152, 234, 454, 1, 33, 263, 133, 362, 61, 291, 13, 14, 168, 172, 397, 132, 361, 148, 377, 159, 145, 386, 374, 105, 334, 98, 327, 2, 0, 17} {
		if !(x(i) > 1 && x(i) < meshSide-1 && y(i) > 1 && y(i) < meshSide-1) {
			return
		}
	}
	dist := func(a, b int) float64 { return math.Hypot(x(a)-x(b), y(a)-y(b)) }
	width := dist(234, 454)
	eyes := dist(33, 263)
	if width < 72 || eyes < .46*width || eyes > .86*width || x(263)-x(33) < .86*eyes {
		return
	}
	// Project onto a roll-corrected vertical axis.
	height := func(i int) float64 { return ((y(i)-y(33))*(x(263)-x(33)) - (x(i)-x(33))*(y(263)-y(33))) / eyes }
	if math.Abs(dist(1, 234)-dist(1, 454)) > .23*width || math.Abs(dist(33, 133)-dist(263, 362)) > .07*width ||
		height(10) > -.21*width || height(152) < .54*width || height(152) > 1.08*width || height(2) < .12*width || height(2) > .51*width || height(13) <= height(2) || height(13) >= height(152) {
		return
	}
	eye := (dist(33, 133) + dist(263, 362)) / 2
	mouth := dist(61, 291)
	// Left and right landmarks must remain ordered after roll correction.
	along := func(i int) float64 { return ((x(i)-x(33))*(x(263)-x(33)) + (y(i)-y(33))*(y(263)-y(33))) / eyes }
	if along(61) >= along(13) || along(13) >= along(291) || along(133) >= along(362) || along(98) >= along(327) ||
		math.Abs((along(61)+along(291)-eyes)/2) > .18*width {
		return
	}
	if eye < .115*width || eye > .31*width || mouth < .18*width || mouth > .63*width {
		return
	}
	// Scale small distances by the local eye or mouth width. Preserve
	// signed slopes by offsetting them before 2% quantization.
	raw := [4][4]float64{
		{height(152) / width, dist(132, 361) / width, dist(172, 397) / width, dist(148, 377) / width},
		{eye / width, dist(133, 362) / width, (dist(105, 159) + dist(334, 386)) / (2 * eye), .5 + (height(133)+height(362))/(2*eye)},
		{height(2) / width, dist(98, 327) / width, (height(152) - height(13)) / width, mouth / width},
		{(dist(159, 145) + dist(386, 374)) / (2 * eye), dist(13, 14) / mouth, .5 + (height(13)+height(14)-height(61)-height(291))/(2*mouth), dist(0, 17) / mouth},
	}
	var shape meshShape
	for i, group := range raw {
		for j, a := range group {
			if !(a >= 0 && a <= 1.5) {
				return
			}
			shape[i][j] = uint8(math.Round(a * 50))
		}
	}
	// Eyes and jaw are optional: obscured irises must not invalidate
	// geometry elsewhere. Project iris centers into a roll-aligned frame.
	put := func(axis int, v [4]float64) {
		var bins [4]uint8
		for j, x := range v {
			if !(x >= 0 && x <= 1.5) {
				return
			}
			bins[j] = uint8(math.Round(x * 50))
		}
		shape[axis] = bins
	}
	iris := func(center, outer, inner, upper, lower int) (float64, float64) {
		span := along(inner) - along(outer)
		aperture := height(lower) - height(upper)
		if span <= 0 || aperture < eye*.12 {
			return -1, -1
		}
		return (along(center) - along(outer)) / span, (height(center) - height(upper)) / aperture
	}
	lx, ly := iris(468, 33, 133, 159, 145)
	rx, ry := iris(473, 362, 263, 386, 374)
	if math.Abs(lx-rx) < .36 && math.Abs(ly-ry) < .38 && max(lx, rx, ly, ry) <= 1 {
		put(4, [4]float64{lx, ly, rx, ry})
	}
	put(5, [4]float64{dist(150, 379) / width, dist(149, 378) / width, dist(176, 400) / width, (dist(172, 152) + dist(397, 152)) / (2 * width)})
	return shape
}
