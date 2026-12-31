package desktop

import "math"

// Close holes in cheek coverage using nearby skin in two dimensions.
// Limit propagation to the cheek arcs. Protect the hairline, chin shadow,
// eyes and lips, and stop at changes of material in the original image.
func (p *rtPhoto) connectCheek(a []float32, m rtMesh, l, t, w, h int, scale float64) {
	r := max(3, int(scale*.014))
	type sample struct {
		i, j  int
		limit float32
	}
	var candidates []sample
	seen := make([]bool, len(a))
	for _, arc := range [][2]int{{8, 15}, {21, 28}} {
		for k := arc[0]; k < arc[1]; k++ {
			u, v := m[rtOutline[k]], m[rtOutline[k+1]]
			span := scale * .092
			for y := max(r, int(min(u.y, v.y)-span)); y < min(h-r, int(max(u.y, v.y)+span)); y++ {
				for x := max(r, int(min(u.x, v.x)-span)); x < min(w-r, int(max(u.x, v.x)+span)); x++ {
					i := y*w + x
					if seen[i] || a[i] > .88 {
						continue
					}
					d := rtLine(rtXY{float64(x), float64(y)}, u, v)
					if d > span {
						continue
					}
					seen[i] = true
					// Adjacent segment bands overlap. Use the nearest arc, never the first hit.
					for z := k + 1; z < arc[1]; z++ {
						d = min(d, rtLine(rtXY{float64(x), float64(y)}, m[rtOutline[z]], m[rtOutline[z+1]]))
					}
					j := 4 * ((t+y)*p.size.w + l + x)
					b, g, red := float64(p.src[j]), float64(p.src[j+1]), float64(p.src[j+2])
					if g < 40 || red < g || math.Abs(g-b) > 60 {
						continue
					}
					face, body, hair := p.seg.sample(l+x, t+y, p.src[j:])
					limit := rtClip((span-d)/(span*.24)) * rtClip((.26-hair)*8) * rtClip((.48-body)*6) * rtClip((face+.08)*4) * rtClip((60-math.Abs(g-b))/24)
					if float32(limit) > a[i] {
						candidates = append(candidates, sample{i, j, float32(limit)})
					}
				}
			}
		}
	}
	next := make([]float32, len(candidates))
	for pass := 0; pass < 5; pass++ {
		for n, q := range candidates {
			best := a[q.i]
			for _, dir := range [8][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {-1, 1}, {1, -1}, {-1, -1}} {
				dx, dy := dir[0]*r, dir[1]*r
				v := a[q.i+dy*w+dx]
				if v <= best || v < .22 {
					continue
				}
				step := 4 * (dy*p.size.w + dx)
				var diff float64
				for c := range 3 {
					base := float64(p.src[q.j+c])
					diff = max(diff, math.Abs(base-float64(p.src[q.j+step+c])), math.Abs(base-float64(p.src[q.j+4*((dy/2)*p.size.w+dx/2)+c])))
				}
				best = max(best, min(q.limit, v*.97*float32(rtClip((34-diff)/16))))
			}
			next[n] = best
		}
		for n, q := range candidates {
			a[q.i] = next[n]
		}
	}
}
