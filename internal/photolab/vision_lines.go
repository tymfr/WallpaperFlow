package photolab

import (
	"math"
	"sort"
)

// lines uses a small Hough accumulator with gradient-directed voting and
// verifies continuous edge support before drawing a finite segment.
func (f visionFrame) lines() []Segment {
	if min(f.w, f.h) < 8 {
		return nil
	}
	const angles = 90
	type edge struct{ x, y, dx, dy float64 }
	type normal struct{ x, y float64 }
	var normals [angles]normal
	for i := range normals {
		theta := math.Pi * float64(i) / angles
		normals[i] = normal{math.Cos(theta), math.Sin(theta)}
	}
	diagonal := int(math.Ceil(math.Hypot(float64(f.w), float64(f.h))))
	nrho := diagonal + 1
	votes := make([]int, nrho*angles)
	var edges []edge
	for y := 1; y < f.h-1; y++ {
		for x := 1; x < f.w-1; x++ {
			i := y*f.w + x
			gx := 2*(f.y[i+1]-f.y[i-1]) + f.y[i+1+f.w] - f.y[i-1+f.w] + f.y[i+1-f.w] - f.y[i-1-f.w]
			gy := 2*(f.y[i+f.w]-f.y[i-f.w]) + f.y[i+f.w+1] - f.y[i-f.w+1] + f.y[i+f.w-1] - f.y[i-f.w-1]
			mag := math.Sqrt(gx*gx + gy*gy)
			if mag < 135 {
				continue
			}
			e := edge{float64(x) + .5, float64(y) + .5, gx / mag, gy / mag}
			edges = append(edges, e)
			a := int(math.Round(math.Atan2(gy, gx) * angles / math.Pi))
			for offset := -6; offset <= 6; offset++ {
				k := (a + offset + angles*2) % angles
				u := normals[k]
				r := int(math.Round((u.x*e.x+u.y*e.y)/2)) + diagonal/2
				votes[k*nrho+r]++
			}
		}
	}
	if len(edges) == 0 {
		return nil
	}
	var peaks []int
	for i, n := range votes {
		if n >= max(6, diagonal/6) {
			peaks = append(peaks, i)
		}
	}
	sort.SliceStable(peaks, func(i, j int) bool { return votes[peaks[i]] > votes[peaks[j]] })
	var lines []Segment
	var used []int
	support := make([]bool, diagonal*2+1)
	for _, idx := range peaks[:min(len(peaks), 24)] {
		u := normals[idx/nrho]
		rho := float64(2 * (idx%nrho - diagonal/2))
		duplicate := false
		for _, p := range used {
			z := normals[p/nrho]
			dot := u.x*z.x + u.y*z.y
			r := float64(2 * (p%nrho - diagonal/2))
			// Compare signed distances from frame center, including the
			// angle wrap at 180 degrees.
			a := rho - (u.x*float64(f.w)+u.y*float64(f.h))*.5
			b := r - (z.x*float64(f.w)+z.y*float64(f.h))*.5
			if math.Abs(dot) > .98 && math.Abs(a-dot*b) < max(4, .05*float64(diagonal)) {
				duplicate = true
				break
			}
		}
		if duplicate {
			continue
		}
		clear(support)
		for _, e := range edges {
			if math.Abs(e.dx*u.x+e.dy*u.y) < .87 || math.Abs(e.x*u.x+e.y*u.y-rho) > 1.8 {
				continue
			}
			t := int(math.Round(e.y*u.x-e.x*u.y)) + diagonal
			support[t] = true
		}
		start, last, count, lo, hi, best := 0, -5, 0, 0, 0, 0
		for j, ok := range support {
			if !ok {
				continue
			}
			if j-last > 3 {
				start, count = j, 0
			}
			count++
			last = j
			if count > best {
				lo, hi, best = start, j, count
			}
		}
		if best < max(6, diagonal/7) || best*2 < hi-lo {
			continue
		}
		point := func(k int) (float64, float64) {
			t := float64(k - diagonal)
			return visionUnit((rho*u.x - t*u.y) / float64(f.w)), visionUnit((rho*u.y + t*u.x) / float64(f.h))
		}
		x1, y1 := point(lo)
		x2, y2 := point(hi)
		length := math.Hypot(x2-x1, y2-y1)
		if length < .32 {
			continue
		}
		lines = append(lines, Segment{x1, y1, x2, y2, visionUnit(length * float64(best) / float64(hi-lo+1))})
		used = append(used, idx)
		if len(lines) == 5 {
			break
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].Strength > lines[j].Strength })
	return lines
}
