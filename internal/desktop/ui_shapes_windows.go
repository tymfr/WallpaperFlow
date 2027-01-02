package desktop

import "unsafe"

// Match GDI's exclusive right/bottom coordinates. The same DC already holds
// the real background (including photographs and translucent theme surfaces).
var (
	shapeSmoothing   = gdip.NewProc("GdipSetSmoothingMode")
	shapePixelOffset = gdip.NewProc("GdipSetPixelOffsetMode")
	shapeCreate      = gdip.NewProc("GdipCreatePath2")
	shapeDelete      = gdip.NewProc("GdipDeletePath")
	shapeFill        = gdip.NewProc("GdipFillPath")
)

// Four cubic quarter circles separated by straight lines. Using floats keeps
// circles and pills centered even when the diameter is an odd pixel count.
func roundVertices(b rect, radius float32) [17][2]float32 {
	left, top, right, bottom := float32(b.Left), float32(b.Top), float32(b.Right), float32(b.Bottom)
	r := min(radius, (right-left)*0.5, (bottom-top)*0.5)
	const k = 0.55228475
	d := r * (1 - k)
	return [17][2]float32{
		{left + r, top}, {right - r, top},
		{right - d, top}, {right, top + d}, {right, top + r},
		{right, bottom - r}, {right, bottom - d}, {right - d, bottom}, {right - r, bottom},
		{left + r, bottom}, {left + d, bottom}, {left, bottom - d}, {left, bottom - r},
		{left, top + r}, {left, top + d}, {left + d, top}, {left + r, top},
	}
}

func fillRoundPath(g uintptr, b rect, radius float32, color uintptr, outline bool) bool {
	vertices := roundVertices(b, radius)
	points := vertices[:]
	types := []byte{0, 1, 3, 3, 3, 1, 3, 3, 3, 1, 3, 3, 3, 1, 3, 3, 3 | 0x80}
	// Alternate fill leaves the center untouched for focus outlines.
	if outline {
		inner := roundVertices(flowInset(b, 1), max(0, radius-1))
		points = append(points, inner[:]...)
		types = append(types, types...)
	}
	return fillUIPath(g, points, types, color)
}

func fillUIPath(g uintptr, points [][2]float32, types []byte, color uintptr) bool {
	var path uintptr
	if rc, _, _ := shapeCreate.Call(uintptr(unsafe.Pointer(&points[0])), uintptr(unsafe.Pointer(&types[0])), uintptr(len(types)), 0, uintptr(unsafe.Pointer(&path))); rc != 0 {
		return false
	}
	defer shapeDelete.Call(path)
	if rc, _, _ := uiTextColor.Call(appType.brush, 0xff000000|color); rc != 0 {
		return false
	}
	rc, _, _ := shapeFill.Call(g, appType.brush, path)
	return rc == 0
}

func drawSmooth(dc uintptr, draw func(uintptr) bool) bool {
	// These operations run on the same UI thread as label(). The shared solid
	// brush is recolored for every fill and is released by freeStyle().
	if dc == 0 || appType.brush == 0 {
		return false
	}
	var g uintptr
	if rc, _, _ := uiGraphicsFromDC.Call(dc, uintptr(unsafe.Pointer(&g))); rc != 0 {
		return false
	}
	defer uiDeleteGraphics.Call(g)
	const smooth8x8, antiAlias, halfPixel = 6, 4, 4
	if rc, _, _ := shapeSmoothing.Call(g, smooth8x8); rc != 0 {
		if rc, _, _ := shapeSmoothing.Call(g, antiAlias); rc != 0 {
			return false
		}
	}
	if rc, _, _ := shapePixelOffset.Call(g, halfPixel); rc != 0 {
		return false
	}
	return draw(g)
}

func smoothBox(dc uintptr, b rect, fill, edge uintptr, radius int32) bool {
	return drawSmooth(dc, func(g uintptr) bool {
		w, h := b.Right-b.Left, b.Bottom-b.Top
		r := min(float32(radius), float32(min(w, h))/2)
		fill, edge = themeColor(fill), themeColor(edge)
		// Two inset fills keep the one-pixel outline inside the hit rectangle.
		if !fillRoundPath(g, b, r, edge, false) {
			return false
		}
		if edge == fill || min(w, h) <= 2 {
			return true
		}
		return fillRoundPath(g, flowInset(b, 1), r-1, fill, false)
	})
}
