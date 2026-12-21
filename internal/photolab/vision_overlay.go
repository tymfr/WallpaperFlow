package photolab

import "math"

// Layer flags are independently selectable. Guides always sit above tints.
const (
	LayerThirds uint32 = 1 << iota
	LayerGolden
	LayerHeat
	LayerContour
	LayerPalette
	LayerLuminance
	LayerDepth
	LayerLines
	LayerLight
	LayerSpace
	LayerClipping
)

// Overlay draws on a temporary, tightly packed, top-down BGRA copy of the
// image, preserving its alpha. width and height must exclude letterboxing.
// Pass a fresh copy on each redraw. opacity is in [0,1].
func Overlay(bgra []byte, width, height int, v Vision, layers uint32, opacity float64) {
	if width <= 0 || height <= 0 || height > len(bgra)/4/width || !(opacity > 0) || layers == 0 {
		return
	}
	canvas := visionCanvas{bgra, width, height, visionUnit(opacity)}
	if v.Cols <= 0 || v.Rows <= 0 || v.Cols > 40 || v.Rows > 40 {
		layers &^= LayerHeat | LayerContour | LayerDepth | LayerSpace
	}
	n := v.Cols * v.Rows
	if len(v.Heat) != n {
		layers &^= LayerHeat | LayerSpace
	}
	if len(v.Mask) != n || !(v.Confidence > 0) {
		layers &^= LayerContour
	}
	if len(v.Depth) != n {
		layers &^= LayerDepth
	}
	if len(v.Palette) == 0 {
		layers &^= LayerPalette
	}
	if layers&(LayerPalette|LayerLuminance|LayerHeat|LayerDepth|LayerSpace|LayerClipping) != 0 {
		canvas.tint(&v, layers)
	}
	if layers&LayerThirds != 0 {
		canvas.grid(1.0/3, 0xfaffff, false)
	}
	if layers&LayerGolden != 0 {
		canvas.grid(visionGolden, 0xffd174, true)
	}
	if layers&LayerLines != 0 {
		for _, l := range v.Lines[:min(len(v.Lines), 5)] {
			if !(l.Strength > 0) {
				continue
			}
			canvas.segment(l.X1, l.Y1, l.X2, l.Y2, 0x80e9ff, .48+.5*visionUnit(l.Strength), false)
		}
	}
	if layers&LayerContour != 0 {
		canvas.contour(&v)
	}
	if layers&LayerLight != 0 {
		canvas.light(v.Light)
	}
}

type visionCanvas struct {
	pix     []byte
	w, h    int
	opacity float64
}

func visionBlend(p []byte, rgb, alpha int) {
	p[0] = byte((int(p[0])*(256-alpha) + (rgb&255)*alpha + 128) >> 8)
	p[1] = byte((int(p[1])*(256-alpha) + ((rgb>>8)&255)*alpha + 128) >> 8)
	p[2] = byte((int(p[2])*(256-alpha) + ((rgb>>16)&255)*alpha + 128) >> 8)
}

// Integer interpolation of adjacent heat grid samples, at cell centers.
type heatLerp struct{ a, b, weight int }

func heatAt(p, size, cells int) heatLerp {
	pos := max(0, ((2*p+1)*cells*128)/size-128)
	return heatLerp{pos >> 8, min(cells-1, (pos>>8)+1), pos & 255}
}

func (c visionCanvas) tint(v *Vision, flags uint32) {
	var ramp [256]int
	var columns []heatLerp
	if flags&LayerHeat != 0 {
		columns = make([]heatLerp, c.w)
		for x := range columns {
			columns[x] = heatAt(x, c.w, v.Cols)
		}
		// Transparent at zero; cyan to gold to coral as salience rises.
		stops := [5]int{0x2468ee, 0x28d6e8, 0x68f6a8, 0xffd34e, 0xff424d}
		for i := range ramp {
			a, b := stops[i>>6], stops[(i>>6)+1]
			for shift := 0; shift < 24; shift += 8 {
				u, w := (a>>shift)&255, (b>>shift)&255
				ramp[i] += (u + (w-u)*(i&63)/64) << shift
			}
		}
	}
	alpha := int(c.opacity*256 + .5)
	depthColor := [4]int{0, 0x548aff, 0x29e9bd, 0xffaf52}
	swatches := v.Palette[:min(5, len(v.Palette))]
	for y := 0; y < c.h; y++ {
		var yLerp heatLerp
		if flags&LayerHeat != 0 {
			yLerp = heatAt(y, c.h, v.Rows)
		}
		row := c.pix[y*c.w*4 : (y+1)*c.w*4]
		for x := 0; x < c.w; x++ {
			p := row[4*x : 4*x+4]
			b, g, r := int(p[0]), int(p[1]), int(p[2])
			if flags&LayerSpace != 0 {
				// Only tint regions with little local salience. A quiet area
				// isn't necessarily empty, so this is a composition hint.
				if v.Heat[(y*v.Rows/c.h)*v.Cols+x*v.Cols/c.w] <= 25 {
					visionBlend(p, 0x39dfba, alpha/2)
				}
			}
			if flags&LayerPalette != 0 {
				best, rgb := 1<<30, 0
				for _, s := range swatches {
					dr, dg, db := r-int(s.R), g-int(s.G), b-int(s.B)
					if d := 2*dr*dr + 3*dg*dg + db*db; d < best {
						best, rgb = d, int(s.R)<<16|int(s.G)<<8|int(s.B)
					}
				}
				visionBlend(p, rgb, alpha*4/5)
			}
			if flags&LayerLuminance != 0 {
				lum := (54*r + 183*g + 19*b + 128) >> 8
				rgb := lum * 0x010101
				if lum <= 51 {
					rgb = 0x4062ea
				} else if lum >= 204 {
					rgb = 0xff9d4d
				}
				visionBlend(p, rgb, alpha*3/5)
			}
			if flags&LayerClipping != 0 {
				lum := (54*r + 183*g + 19*b + 128) >> 8
				if lum <= 8 {
					visionBlend(p, 0x3961ff, alpha)
				} else if lum >= 247 {
					visionBlend(p, 0xff4259, alpha)
				}
			}
			if flags&LayerDepth != 0 {
				k := v.Depth[(y*v.Rows/c.h)*v.Cols+x*v.Cols/c.w]
				if k > 0 && k < 4 {
					visionBlend(p, depthColor[k], alpha*2/5)
				}
			}
			if flags&LayerHeat != 0 {
				h := columns[x]
				i, j := yLerp.a*v.Cols, yLerp.b*v.Cols
				u := int(v.Heat[i+h.a])*(256-h.weight) + int(v.Heat[i+h.b])*h.weight
				w := int(v.Heat[j+h.a])*(256-h.weight) + int(v.Heat[j+h.b])*h.weight
				value := (u*(256-yLerp.weight) + w*yLerp.weight) >> 16
				if value > 0 {
					visionBlend(p, ramp[value], alpha*value/360)
				}
			}
		}
	}
}

func (c visionCanvas) grid(k float64, rgb int, dashed bool) {
	for _, t := range []float64{k, 1 - k} {
		c.segment(t, 0, t, 1, rgb, .82, dashed)
		c.segment(0, t, 1, t, rgb, .82, dashed)
	}
}

// segment draws a one-pixel colored core with a dark antialiased halo.
func (c visionCanvas) segment(x0, y0, x1, y1 float64, rgb int, strength float64, dash bool) {
	if math.IsNaN(x0 + y0 + x1 + y1) {
		return
	}
	x0, x1 = visionUnit(x0)*float64(c.w-1), visionUnit(x1)*float64(c.w-1)
	y0, y1 = visionUnit(y0)*float64(c.h-1), visionUnit(y1)*float64(c.h-1)
	vertical := math.Abs(y1-y0) > math.Abs(x1-x0)
	if vertical {
		x0, y0, x1, y1 = y0, x0, y1, x1
	}
	if x0 > x1 {
		x0, x1, y0, y1 = x1, x0, y1, y0
	}
	alpha := c.opacity * strength * 256
	slope := (y1 - y0) / max(x1-x0, .00001)
	for x := int(math.Round(x0)); x <= int(math.Round(x1)); x++ {
		if dash && x%12 >= 7 {
			continue
		}
		y := y0 + (float64(x)-x0)*slope
		for j := int(math.Floor(y)) - 1; j <= int(math.Floor(y))+2; j++ {
			xx, yy := x, j
			if vertical {
				xx, yy = yy, xx
			}
			if xx < 0 || yy < 0 || xx >= c.w || yy >= c.h {
				continue
			}
			p := c.pix[(yy*c.w+xx)*4:]
			d := math.Abs(y - float64(j))
			if d < 2 {
				visionBlend(p, 0x061628, int(alpha*.62*min(1, 2-d)))
			}
			if d < 1.15 {
				visionBlend(p, rgb, int(alpha*min(1, 1.15-d)))
			}
		}
	}
}

// March the mask at half-cell resolution, joining edge midpoints and
// keeping diagonally touching islands separate.
func (c visionCanvas) contour(v *Vision) {
	for y := 0; y < v.Rows-1; y++ {
		for x := 0; x < v.Cols-1; x++ {
			i := y*v.Cols + x
			a, b := v.Mask[i] > 127, v.Mask[i+1] > 127
			d, e := v.Mask[i+v.Cols] > 127, v.Mask[i+v.Cols+1] > 127
			if a == b && b == d && d == e {
				continue
			}
			link := func(ax, ay, bx, by float64) {
				c.segment((float64(x)+ax)/float64(v.Cols), (float64(y)+ay)/float64(v.Rows), (float64(x)+bx)/float64(v.Cols), (float64(y)+by)/float64(v.Rows), 0x4effcb, 1, false)
			}
			switch {
			case a == b && d == e:
				link(.5, 1, 1.5, 1)
			case a == d && b == e:
				link(1, .5, 1, 1.5)
			case a == e && b == d:
				if a {
					link(.5, 1, 1, .5)
					link(1.5, 1, 1, 1.5)
				} else {
					link(1, .5, 1.5, 1)
					link(.5, 1, 1, 1.5)
				}
			default:
				if a != b && a != d {
					link(.5, 1, 1, .5)
				}
				if b != a && b != e {
					link(1, .5, 1.5, 1)
				}
				if d != a && d != e {
					link(.5, 1, 1, 1.5)
				}
				if e != b && e != d {
					link(1.5, 1, 1, 1.5)
				}
			}
		}
	}
}

// A short arrow entering from the brighter edge. The light field describes
// an observed gradient, never the physical location of a lamp.
func (c visionCanvas) light(s string) {
	var dx, dy float64
	switch s {
	case "左侧较亮":
		dx = 1
	case "右侧较亮":
		dx = -1
	case "上方较亮":
		dy = 1
	case "下方较亮":
		dy = -1
	default:
		return
	}
	x, y := .5-.29*dx, .5-.29*dy
	tip := float64(min(c.w, c.h)) * .045
	c.segment(.5-.45*dx, .5-.45*dy, x, y, 0xffdf80, 1, false)
	for _, side := range []float64{-1, 1} {
		c.segment(x, y, x-tip*(dx+side*.6*dy)/float64(c.w), y-tip*(dy+side*.6*dx)/float64(c.h), 0xffdf80, 1, false)
	}
}
