package desktop

import (
	"slices"
	"strings"
)

// Sorted by top even for a waterfall. A binary search skips everything
// above the viewport except the tallest possible overlapping row.
type galleryGrid struct {
	boxes                                 []rect
	width, height, offset, limit, tallest int32
	zoom, columns                         int
	waterfall, list                       bool
}

func (g *galleryGrid) visible() (int, int) {
	start, _ := slices.BinarySearchFunc(g.boxes, g.offset-g.tallest+1, func(b rect, v int32) int { return int(b.Top - v) })
	end, _ := slices.BinarySearchFunc(g.boxes, g.offset+g.height, func(b rect, v int32) int { return int(b.Top - v) })
	return start, end
}

func (g *galleryGrid) anchor() (int, int32) {
	start, end := g.visible()
	for i := start; i < end; i++ {
		if g.boxes[i].Bottom > g.offset {
			return i, g.boxes[i].Top - g.offset
		}
	}
	return 0, 0
}
func (g *galleryGrid) layout(items []tile, width, height int32, anchor int, delta int32) {
	g.layoutCount(len(items), items, width, height, anchor, delta)
}

// A detached window has a fixed grid and only needs a count, never a
// second full-size slice of catalog metadata.
func (g *galleryGrid) layoutCount(count int, items []tile, width, height int32, anchor int, delta int32) {
	g.width, g.height = max(1, width), max(1, height)
	g.zoom = min(2, max(-2, g.zoom))
	const gap = 12
	// A size step always changes the column count, including the
	// minimum-width window where two pixel-width presets can round alike.
	n := max(1, (g.width+gap)/(206+gap)-int32(g.zoom))
	if g.list {
		n = 1
	}
	g.columns = int(n)
	w := (g.width+gap)/n - gap
	bottoms := make([]int32, n)
	g.tallest = 0
	if cap(g.boxes) < count || cap(g.boxes) > 2*count+128 {
		g.boxes = make([]rect, count)
	}
	g.boxes = g.boxes[:count]
	for i := range count {
		col := 0
		for j, y := range bottoms {
			if y < bottoms[col] {
				col = j
			}
		}
		x, y := int32(col)*(w+gap), bottoms[col]
		h := w * 9 / 16
		if g.waterfall && i < len(items) && len(items[i].group) == 0 && items[i].item.Width > 0 && items[i].item.Height > 0 {
			t := &items[i]
			// Normal photos keep the exact source ratio. Extreme panoramas
			// fit inside a bounded card so one malformed image cannot invalidate virtualization.
			h = 2 + int32(min(2048., max(76., float64(w-6)*float64(t.item.Height)/float64(t.item.Width)+.5)))
		}
		h += 32
		if g.list {
			h = int32(104 + g.zoom*14)
		}
		g.boxes[i] = rect{x, y, x + w, y + h}
		g.tallest = max(g.tallest, h)
		bottoms[col] = y + h + gap
	}
	g.limit = max(0, slices.Max(bottoms)-gap-g.height)
	g.offset = 0
	if anchor >= 0 && anchor < count {
		g.scroll(g.boxes[anchor].Top - delta)
	}
}
func (g *galleryGrid) scroll(y int32) { g.offset = min(g.limit, max(0, y)) }
func (g *galleryGrid) reveal(i int) {
	b := g.boxes[i]
	if b.Top < g.offset || b.Bottom-b.Top > g.height {
		g.scroll(b.Top)
	} else if b.Bottom > g.offset+g.height {
		g.scroll(b.Bottom - g.height)
	}
}
func (g *galleryGrid) hit(p point) int {
	if p.Y < 0 || p.Y >= g.height {
		return -1
	}
	a, b := g.visible()
	p.Y += g.offset
	for i := a; i < b; i++ {
		if g.boxes[i].contains(p) {
			return i
		}
	}
	return -1
}

// Follow the same physical column in a waterfall.
func (g *galleryGrid) vertical(i, step int) int {
	for j := i + step; j >= 0 && j < len(g.boxes); j += step {
		if g.boxes[i].Left == g.boxes[j].Left {
			return j
		}
	}
	return i
}

type gallerySelection struct {
	anchor int
	paths  map[string]bool
}

func (s *gallerySelection) choose(tiles []tile, old, next int, ctrl, shift bool) int {
	if !ctrl && !shift {
		*s = gallerySelection{anchor: next}
		return next
	}
	if s.paths == nil {
		s.paths = map[string]bool{tiles[old].item.Path: true}
		s.anchor = old
	}
	if shift {
		if !ctrl {
			clear(s.paths)
		}
		for i := min(next, s.anchor); i <= max(next, s.anchor); i++ {
			s.paths[tiles[i].item.Path] = true
		}
	} else {
		path := tiles[next].item.Path
		if s.paths[path] && len(s.paths) > 1 {
			delete(s.paths, path)
			// Keep single-photo commands bound to one of the remaining
			// selections, never to the photo that was just unchecked.
			if s.paths[tiles[old].item.Path] {
				next = old
			} else {
				for i := range tiles {
					if s.paths[tiles[i].item.Path] {
						next = i
						break
					}
				}
			}
		} else {
			s.paths[path] = true
		}
		s.anchor = next
	}
	return next
}

func galleryFavorites(existing, excluded []string, tiles []tile, selection map[string]bool) []string {
	blocked := make(map[string]bool, len(existing)+len(excluded))
	for _, paths := range [][]string{existing, excluded} {
		for _, path := range paths {
			blocked[strings.ToLower(path)] = true
		}
	}
	result := slices.Clone(existing)
	for i := range tiles {
		path := tiles[i].item.Path
		if path == "" || !selection[path] {
			continue
		}
		k := strings.ToLower(path)
		if !blocked[k] {
			result = append(result, path)
			blocked[k] = true
		}
	}
	return result
}
