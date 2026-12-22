package desktop

import "math"

const (
	cautionSize uint8 = 1 << iota
	cautionDetection
	cautionPose
)

func smallFace(a [4]float64, w, h int) bool {
	return w > 0 && h > 0 && min(float64(w)*a[2], float64(h)*a[3]) < 64
}

// Store only coarse quality flags. Landmark coordinates are never persisted.
// An off-centre nose can also be an occlusion or an inaccurate detection.
func faceCaution(f facePoints, size renderSize) uint8 {
	var flags uint8
	if smallFace([4]float64{f.x, f.y, f.w, f.h}, size.w, size.h) {
		flags |= cautionSize
	}
	if f.confidence < .90 {
		flags |= cautionDetection
	}
	left, right, nose := f.points[0], f.points[1], f.points[2]
	dx, dy := right[0]-left[0], right[1]-left[1]
	span := dx*dx + dy*dy
	if span < 64 {
		return flags | cautionPose
	}
	// Project onto the eye line so in-plane camera rotation is irrelevant.
	x := ((nose[0]-left[0])*dx + (nose[1]-left[1])*dy) / span
	if math.Abs(x-.5) > .35 || math.Sqrt(span) < f.w*float64(size.w)*.23 {
		flags |= cautionPose
	}
	return flags
}

func faceWarning(flags uint8) string {
	switch {
	case flags&cautionSize != 0:
		return iqText("脸部偏小", "Small face")
	case flags&cautionDetection != 0:
		return iqText("检测较弱", "Weak detection")
	case flags&cautionPose != 0:
		return iqText("角度或遮挡待核", "Check pose")
	}
	return ""
}
