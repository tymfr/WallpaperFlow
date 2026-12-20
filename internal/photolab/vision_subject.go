package photolab

import "math"

type visionCell struct {
	color          visionColor
	texture, focus float64
}

// locate looks for contrast against the outer frame, adjacent regions and
// the frame as a whole. The grid also bounds analysis time and cache size.
func (v *Vision) locate(f visionFrame) {
	cols := min(f.w, max(12, (f.w+3)/4))
	rows := min(f.h, max(12, (f.h+3)/4))
	v.Cols, v.Rows = cols, rows
	n := cols * rows
	cells := make([]visionCell, n)
	v.Heat, v.Mask, v.Depth = make([]byte, n), make([]byte, n), make([]byte, n)
	var border visionColor
	var edges, mirrored, reflected, deviation float64
	for y := 0; y < rows; y++ {
		for x := 0; x < cols; x++ {
			cell := &cells[y*cols+x]
			x0, x1, y0, y1 := x*f.w/cols, (x+1)*f.w/cols, y*f.h/rows, (y+1)*f.h/rows
			for py := y0; py < y1; py++ {
				for px := x0; px < x1; px++ {
					i := py*f.w + px
					p := f.pix[i]
					cell.color = cell.color.add(p)
					mirrored += p.diff(f.pix[py*f.w+f.w-1-px])
					reflected += p.diff(f.pix[(f.h-1-py)*f.w+px])
					deviation += p.diff(f.mean)
					if px > x0 {
						cell.texture += p.diff(f.pix[i-1])
					}
					if py > y0 {
						cell.texture += p.diff(f.pix[i-f.w])
					}
				}
			}
			size := float64((x1 - x0) * (y1 - y0))
			cell.color = cell.color.scale(1 / size)
			cell.texture /= size
			if x == 0 || y == 0 || x == cols-1 || y == rows-1 {
				border = border.add(cell.color)
				edges++
			}
		}
	}
	border = border.scale(1 / edges)
	if f.w > 1 && deviation > float64(f.w*f.h)*3 {
		v.Symmetry = visionUnit(1 - mirrored/(2*deviation))
		// Require some variation along the vertical axis so vertical
		// stripes do not masquerade as reflections.
		if f.h > 2 && reflected < .35*deviation {
			var span float64
			for x := 0; x < f.w; x++ {
				span += f.pix[x].diff(f.pix[(f.h/2)*f.w+x])
			}
			if span > float64(f.w)*16 {
				v.Insights = append(v.Insights, "上下两半的镜像区域较相似，检查水平中轴两侧是否有倒影般的呼应。")
			}
		}
	}
	var sum, peak float64
	for i := range cells {
		c := &cells[i]
		x, y := i%cols, i/cols
		var near float64
		for _, j := range [4]int{y*cols + max(0, x-1), y*cols + min(cols-1, x+1), max(0, y-1)*cols + x, min(rows-1, y+1)*cols + x} {
			near += c.color.diff(cells[j].color) / 4
		}
		c.focus = .52*c.color.diff(border) + .20*c.color.diff(f.mean) + .5*near + .43*c.texture
		peak = max(peak, c.focus)
		sum += c.focus
	}
	avg := sum / float64(n)
	for i, c := range cells {
		if peak >= 7 {
			v.Heat[i] = byte(255*visionUnit((c.focus-.4*avg)/(peak-.4*avg)) + .5)
		}
		if c.texture < 12 && (peak < 7 || c.focus < max(10, min(.55*peak, .85*avg))) {
			v.Space++
		}
	}
	v.Space /= float64(n)
	if peak < 9 || peak-avg < 6 || min(cols, rows) < 4 {
		return
	}

	// Flood-fill connected regions above a frame-relative threshold. A
	// runner-up of comparable mass suggests competing visual anchors.
	cut := avg + .23*(peak-avg)
	seen := make([]bool, n)
	queue := make([]int, 0, n)
	var best []int
	var first, second, total float64
	for i, c := range cells {
		if seen[i] || c.focus < cut {
			continue
		}
		seen[i] = true
		queue = append(queue[:0], i)
		var mass float64
		for head := 0; head < len(queue); head++ {
			j := queue[head]
			mass += cells[j].focus - avg
			x, y := j%cols, j/cols
			for py := max(0, y-1); py <= min(rows-1, y+1); py++ {
				for px := max(0, x-1); px <= min(cols-1, x+1); px++ {
					k := py*cols + px
					if !seen[k] && cells[k].focus >= cut {
						seen[k] = true
						queue = append(queue, k)
					}
				}
			}
		}
		total += mass
		if mass > first {
			first, second = mass, first
			best = append(best[:0], queue...)
		} else if mass > second {
			second = mass
		}
	}
	if len(best) < 2 || first < total*.24 || second > first*.85 || len(best)*2 > n {
		return
	}
	var cx, cy float64
	minX, minY, maxX, maxY := cols, rows, 0, 0
	for _, j := range best {
		x, y := j%cols, j/cols
		weight := cells[j].focus - avg
		cx += (float64(x) + .5) * weight
		cy += (float64(y) + .5) * weight
		minX, minY = min(minX, x), min(minY, y)
		maxX, maxY = max(maxX, x+1), max(maxY, y+1)
	}
	// A full-width line or diagonal crossing an entire frame may be a
	// horizon or a border. Don't present it as a discrete subject.
	if (maxX-minX == cols && (maxY-minY <= 2 || maxY-minY == rows)) || (maxY-minY == rows && maxX-minX <= 2) {
		return
	}
	v.Confidence = visionUnit(first / total * visionUnit((peak-avg)/45) * visionUnit(float64(len(best))/6))
	if v.Confidence < .18 {
		v.Confidence = 0
		return
	}
	v.X, v.Y = visionUnit(cx/first/float64(cols)), visionUnit(cy/first/float64(rows))
	v.Left, v.Right = float64(minX)/float64(cols), float64(maxX)/float64(cols)
	v.Top, v.Bottom = float64(minY)/float64(rows), float64(maxY)/float64(rows)
	dx, dy := math.Abs(min(v.X, 1-v.X)-1.0/3), math.Abs(min(v.Y, 1-v.Y)-1.0/3)
	v.Thirds = visionUnit(1 - math.Hypot(dx, dy)/.24)
	for _, j := range best {
		v.Mask[j] = 255
	}
	for i, c := range cells {
		switch {
		case v.Mask[i] != 0:
			v.Depth[i] = 2
		case i/cols >= max(maxY, rows*2/3) && c.texture > 12:
			v.Depth[i] = 3
		case c.texture < 12 && c.focus < cut:
			v.Depth[i] = 1
		}
	}
}
