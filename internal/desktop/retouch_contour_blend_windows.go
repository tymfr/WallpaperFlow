package desktop

// A rejected scanline must not leave a horizontal or vertical stroke.
// Filter the signed correction in two dimensions, never the photo. A compact
// colour kernel stops at contrasting hairs, jewellery and the silhouette.
func (p *rtPhoto) blendContour(mask, proposal []float32, l, t, w, h int, scale float64) {
	r := max(2, min(5, int(scale*.003)))
	type span struct{ lo, hi int }
	tiles := (w + 31) / 32
	active := make([]bool, tiles*h)
	rows := make([]span, h)
	for y := range rows {
		rows[y].lo = w
	}
	for i, v := range proposal {
		proposal[i] = v - mask[i]
		if proposal[i] == 0 {
			continue
		}
		x, y := i%w, i/w
		for b := max(0, y-2*r); b <= min(h-1, y+2*r); b++ {
			for tile := max(0, x-2*r) / 32; tile <= min(w-1, x+2*r)/32; tile++ {
				active[b*tiles+tile] = true
			}
			rows[b].lo = min(rows[b].lo, max(0, x-2*r))
			rows[b].hi = max(rows[b].hi, min(w, x+2*r+1))
		}
	}
	var spatial [11]float32
	for d := -r; d <= r; d++ {
		spatial[5+d] = float32(r + 1 - max(d, -d))
	}
	scratch := make([]float32, len(mask))
	for pass := 0; pass < 2; pass++ {
		for y, row := range rows {
			for x := row.lo; x < row.hi; x++ {
				if !active[y*tiles+x/32] {
					x = x | 31
					continue
				}
				i := y*w + x
				j := 4 * ((y+t)*p.size.w + x + l)
				a := p.src[j : j+3]
				var sum, weight float32
				for dy := max(-r, -y); dy <= min(r, h-1-y); dy++ {
					for dx := max(-r, -x); dx <= min(r, w-1-x); dx++ {
						k := j + 4*(dy*p.size.w+dx)
						b := p.src[k : k+3]
						dr, dg, db := int(a[2])-int(b[2]), int(a[1])-int(b[1]), int(a[0])-int(b[0])
						d := dr*dr + dg*dg + db*db
						if d >= 2700 {
							continue
						}
						f := float32(2700-d) * spatial[5+dx] * spatial[5+dy]
						sum += f * proposal[i+dy*w+dx]
						weight += f
					}
				}
				scratch[i] = sum / weight
			}
		}
		proposal, scratch = scratch, proposal
	}
	for i, delta := range proposal {
		if delta == 0 {
			continue
		}
		if delta > 0 {
			x, y := l+i%w, t+i/w
			_, body, hair := p.seg.sample(x, y, p.src[4*(y*p.size.w+x):])
			delta *= float32(rtClip((.32-hair)/.12) * rtClip((.55-body)/.15))
		}
		mask[i] = min(1, max(0, mask[i]+delta))
	}
}
