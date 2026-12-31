package desktop

import "math"

func rtResidual(p []byte, k, stride int) float64 {
	y := func(j int) float64 { return .299*float64(p[j+2]) + .587*float64(p[j+1]) + .114*float64(p[j]) }
	return y(k) - .25*(y(k-4)+y(k+4)+y(k-stride)+y(k+stride))
}

// The overlay exists only for the visible viewport. It never enters the edit
// history, output pixels or the batch queue.
func (u *rtUI) drawInspection(dc uintptr, c rect) {
	v := u.view
	x, y := max(v.Left, c.Left), max(v.Top, c.Top)
	w, h := min(v.Right, c.Right)-x, min(v.Bottom, c.Bottom)-y
	if w <= 0 || h <= 0 {
		return
	}
	buf := make([]byte, 4*w*h)
	size := u.photo.size
	for j := range h {
		sy := min(size.h-1, int(float64(y+j-v.Top)/u.factor))
		for i := range w {
			sx := min(size.w-1, int(float64(x+i-v.Left)/u.factor))
			k := 4 * (sy*size.w + sx)
			out := buf[4*(j*w+i):][:4]
			out[3] = 255
			if u.inspect == 2 {
				for b := range 3 {
					out[b] = rtByte(8 * math.Abs(float64(u.pixels[k+b])-float64(u.photo.src[k+b])))
				}
				continue
			}
			var before, after float64
			if sx > 0 && sy > 0 && sx < size.w-1 && sy < size.h-1 {
				after = rtResidual(u.pixels, k, 4*size.w)
				if u.inspect == 3 {
					before = rtResidual(u.photo.src, k, 4*size.w)
				}
			}
			if u.inspect == 1 {
				t := rtByte(128 + 6*after)
				out[0], out[1], out[2] = t, t, t
			} else if math.Abs(before) >= 4 && math.Abs(after) < math.Abs(before)*.55 {
				out[0], out[1], out[2] = 24, 136, 255
			} else {
				copy(out[:3], u.pixels[k:k+3])
			}
		}
	}
	flowBlit(dc, x, y, w, h, buf)
}
