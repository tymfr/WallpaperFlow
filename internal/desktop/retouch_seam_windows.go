package desktop

// Filter the adjustment weights only. RGB, pores and the underlying shadows
// stay at source resolution. Zero samples feather the skin boundary.
type rtSkinWeights [7]float32

func (g rtBodyMap) feather(parts []rtMesh) []rtSkinWeights {
	radii := make([]int, len(parts)+1)
	for i, m := range parts {
		radii[i+1] = min(16, max(2, int(rtDist(m[10], m[152])*.033/float64(g.step))))
	}
	out := make([]rtSkinWeights, len(g.pixels))
	for k, r := range g.pixels {
		if r.owner == 0 {
			continue
		}
		v := float32(r.confidence) / 255
		if r.inside {
			v *= float32(r.jaw) / 255
		}
		out[k][r.part] = v
	}
	tmp := make([]rtSkinWeights, len(out))
	for pass := 0; pass < 2; pass++ {
		for _, stride := range []int{1, g.w} {
			for k, r := range g.pixels {
				if r.owner == 0 {
					continue
				}
				radius := radii[r.owner]
				pos, size := k%g.w, g.w
				if stride != 1 {
					pos, size = k/g.w, g.h
				}
				var w rtSkinWeights
				for d := max(-radius, -pos); d <= min(radius, size-pos-1); d++ {
					j := k + d*stride
					if g.pixels[j].owner != r.owner {
						continue
					}
					for c := range w {
						w[c] += out[j][c]
					}
				}
				for c := range w {
					w[c] /= float32(2*radius + 1)
				}
				tmp[k] = w
			}
			out, tmp = tmp, out
		}
	}
	return out
}

// Interpolate from cell centres. Never mix the adjustments of two people.
func (g rtBodyMap) weightsAt(k, x, y int) rtSkinWeights {
	w := g.weights[k]
	if g.step == 1 {
		return w
	}
	dx, dy := float32(2*(x%g.step)+1-g.step)/float32(2*g.step), float32(2*(y%g.step)+1-g.step)/float32(2*g.step)
	sx, sy := 1, g.w
	if dx < 0 {
		sx = -1
		dx = -dx
	}
	if dy < 0 {
		sy = -g.w
		dy = -dy
	}
	if k%g.w+sx < 0 || k%g.w+sx >= g.w {
		sx = 0
	}
	if k+sy < 0 || k+sy >= len(g.pixels) {
		sy = 0
	}
	for c := range w {
		w[c] *= (1 - dx) * (1 - dy)
	}
	for i, j := range [3]int{k + sx, k + sy, k + sx + sy} {
		if g.pixels[j].owner != g.pixels[k].owner {
			continue
		}
		f := [3]float32{dx * (1 - dy), dy * (1 - dx), dx * dy}[i]
		for c := range w {
			w[c] += g.weights[j][c] * f
		}
	}
	return w
}
