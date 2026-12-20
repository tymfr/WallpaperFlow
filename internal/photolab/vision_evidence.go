package photolab

import (
	"fmt"
	"math"
)

const visionGolden = .3819660112501051

func (v *Vision) explainGeometry() {
	if v.Confidence > 0 {
		gx, gy := min(v.X, 1-v.X), min(v.Y, 1-v.Y)
		if math.Hypot(gx-visionGolden, gy-visionGolden) < .045 {
			v.Insights = append(v.Insights, "重心靠近黄金分割交点。切换三分线，比较主体向内移动少许对留白的影响。")
		}
		if pointsToAnchor(v.Lines, v.X, v.Y) {
			v.Insights = append(v.Insights, "一条长边缘指向估计的视觉重心。沿线观察视线是否自然停在主体附近。")
		}
	}
	if hasFrame(v.Lines) {
		v.Insights = append(v.Insights, "画面外围有三边以上的长线段围合，可能形成框架式构图。试比较去掉外围后的空间感。")
	}
	if hasTriangle(v.Lines) {
		v.Insights = append(v.Insights, "三条边缘近似围成三角形。观察三个顶点是否对应重要元素，并比较它们的视觉分量。")
	}
}

// Require an endpoint near the anchor, with the other endpoint well away.
// A segment merely crossing through the anchor is not treated as a lead-in.
func pointsToAnchor(lines []Segment, x, y float64) bool {
	for _, l := range lines {
		d1, d2 := math.Hypot(l.X1-x, l.Y1-y), math.Hypot(l.X2-x, l.Y2-y)
		if l.Strength < .33 || min(d1, d2) > .20 || max(d1, d2) < .42 {
			continue
		}
		dx, dy := l.X2-l.X1, l.Y2-l.Y1
		if math.Abs(dx*(y-l.Y1)-dy*(x-l.X1)) < .065*math.Hypot(dx, dy) {
			return true
		}
	}
	return false
}

func hasFrame(lines []Segment) bool {
	var sides [4]bool
	for _, l := range lines {
		x, y := (l.X1+l.X2)*.5, (l.Y1+l.Y2)*.5
		dx, dy := math.Abs(l.X2-l.X1), math.Abs(l.Y2-l.Y1)
		switch {
		case dx < .06 && dy > .55 && x < .25:
			sides[0] = true
		case dx < .06 && dy > .55 && x > .75:
			sides[1] = true
		case dy < .06 && dx > .55 && y < .25:
			sides[2] = true
		case dy < .06 && dx > .55 && y > .75:
			sides[3] = true
		}
	}
	count := 0
	for _, ok := range sides {
		if ok {
			count++
		}
	}
	return count >= 3
}

// Match all six endpoints in three distinct corners. This avoids inferring
// a triangle from infinite lines that would meet far outside the picture.
func hasTriangle(lines []Segment) bool {
	type pt struct{ x, y float64 }
	ends := func(s Segment) [2]pt { return [2]pt{{s.X1, s.Y1}, {s.X2, s.Y2}} }
	near := func(p, q pt) bool { return math.Hypot(p.x-q.x, p.y-q.y) < .075 }
	for i, a := range lines {
		p := ends(a)
		for j := i + 1; j < len(lines); j++ {
			q := ends(lines[j])
			for k := j + 1; k < len(lines); k++ {
				r := ends(lines[k])
				for end, vertex := range p {
					other := p[1-end]
					for next, b := range q {
						if !near(vertex, b) {
							continue
						}
						last := q[1-next]
						area2 := math.Abs((other.x-vertex.x)*(last.y-vertex.y) - (other.y-vertex.y)*(last.x-vertex.x))
						if area2 > .075 && ((near(last, r[0]) && near(other, r[1])) || (near(last, r[1]) && near(other, r[0]))) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

func swatchHue(s Swatch) (float64, bool) {
	r, g, b := float64(s.R), float64(s.G), float64(s.B)
	hi, lo := max(r, g, b), min(r, g, b)
	d := hi - lo
	if hi < 36 || d < 18 || d/hi < .17 {
		return 0, false
	}
	switch hi {
	case r:
		return math.Mod(60*(g-b)/d+360, 360), true
	case g:
		return 60*(b-r)/d + 120, true
	default:
		return 60*(r-g)/d + 240, true
	}
}

func (v *Vision) explainPalette() {
	if v.Saturation < .09 {
		v.Insights = append(v.Insights, "画面整体接近灰阶，试用明暗分布图观察主体和背景的反差。")
		return
	}
	// Use hue only for chromatic swatches covering enough of the frame.
	// This avoids interpreting an almost gray pair as complementary hues.
	var main float64
	found := false
	for _, s := range v.Palette {
		if s.Share < .05 {
			break
		}
		h, ok := swatchHue(s)
		if !ok {
			continue
		}
		if !found {
			main, found = h, true
			continue
		}
		gap := math.Abs(h - main)
		gap = min(gap, 360-gap)
		if gap < 10 {
			continue
		}
		note := "观察色块面积如何影响视觉平衡。"
		switch {
		case gap >= 150:
			note = "接近互补色，观察小面积色块会不会抢走视线。"
		case gap <= 45:
			note = "属于邻近色，观察相似色相之间如何靠明暗区分层次。"
		}
		v.Insights = append(v.Insights, fmt.Sprintf("两处主要颜色的色相相差约 %.0f°，%s", gap, note))
		return
	}
}
