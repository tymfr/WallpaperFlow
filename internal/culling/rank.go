// Package culling groups related exposures and ranks alternatives for human review.
// It has no dependency on Win32, file I/O or the user's photo library.
package culling

import (
	"cmp"
	"math/bits"
	"slices"
)

type Weights [7]int

func Default() Weights { return Weights{15, 20, 15, 10, 15, 10, 15} }
func (w Weights) Valid() bool {
	total := 0
	for _, n := range w {
		if n < 0 || n > 100 {
			return false
		}
		total += n
	}
	return total > 0
}

// Score ignores unavailable evidence (-1). A missing personal score must not
// demote a photo relative to a previously rated one.
func (w Weights) Score(parts [7]int) int {
	sum, total := 0, 0
	for i, n := range w {
		if parts[i] < 0 || parts[i] > 100 {
			continue
		}
		sum += n * parts[i]
		total += n
	}
	if total <= 0 {
		return -1
	}
	return (sum + total/2) / total
}

type Shot struct {
	Path, Digest, Camera, Folder string
	Taken                        int64 // EXIF local clock, zero if missing
	Signature                    uint64
	Grid                         [48]byte
	Parts                        [7]int
	Veto                         bool
}
type Group struct {
	Indices   []int
	Suggested int // -1 when no eligible candidate
}

func similar(a, b *Shot) bool {
	if bits.OnesCount64(a.Signature^b.Signature) > 9 {
		return false
	}
	sum := 0
	for i, v := range a.Grid {
		d := int(v) - int(b.Grid[i])
		sum += d * d
	}
	return sum <= 48*22*22
}

// GroupByScene indexes four bands of each representative's dHash. The short
// lists bound work even for collections dominated by monochrome backgrounds.
// Exact duplicates are never evicted. EXIF burst tests use camera + directory,
// not file modification time (often identical after an import).
func GroupByScene(shots []Shot) []Group {
	type series struct{ camera, folder string }
	order := make([]int, len(shots))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmp.Compare(shots[a].Taken, shots[b].Taken) })
	byDigest := map[string]int{}
	type anchor struct {
		group int
		start int64
	}
	burst := map[series]anchor{}
	bands := map[uint32][]int{}
	var groups []Group
	for _, idx := range order {
		s := &shots[idx]
		g, ok := byDigest[s.Digest]
		ok = ok && s.Digest != ""
		key := series{s.Camera, s.Folder}
		timed := s.Taken > 0 && s.Camera != "" && s.Folder != ""
		if !ok && timed {
			if last, found := burst[key]; found {

				if s.Taken-last.start <= 3 {
					g, ok = last.group, true
				}
			}
		}
		var keys [4]uint32
		for band := range keys {
			k := uint32(band)<<16 | uint32(uint16(s.Signature>>(band*16)))
			keys[band] = k
			if !ok {
				for _, i := range bands[k] {
					if similar(s, &shots[groups[i].Indices[0]]) {
						g, ok = i, true
						break
					}
				}
			}
		}
		if !ok {
			g = len(groups)
			groups = append(groups, Group{Suggested: -1})
			for _, k := range keys {
				list := bands[k]
				if len(list) == 8 {
					list = list[1:]
				}
				bands[k] = append(list, g)
			}
		}
		if timed {
			if last, exists := burst[key]; !exists || last.group != g || s.Taken-last.start > 3 {
				burst[key] = anchor{g, s.Taken}
			}
		}
		if s.Digest != "" {
			byDigest[s.Digest] = g
		}
		groups[g].Indices = append(groups[g].Indices, idx)
	}
	return groups
}

// Rank leaves group membership intact, maintaining stable navigation across
// different sets of weights. A veto prevents automatic suggestions only.
func Rank(shots []Shot, groups []Group, w Weights) {
	scores := make([]int, len(shots))
	for i := range shots {
		scores[i] = w.Score(shots[i].Parts)
	}
	for i := range groups {
		g := &groups[i]
		g.Suggested = -1
		slices.SortFunc(g.Indices, func(a, b int) int {
			if c := cmp.Compare(scores[b], scores[a]); c != 0 {
				return c
			}
			return cmp.Compare(shots[a].Path, shots[b].Path)
		})
		for _, idx := range g.Indices {
			if !shots[idx].Veto && scores[idx] >= 0 {
				g.Suggested = idx
				break
			}
		}
	}
}
