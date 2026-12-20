// Package preference measures how a photographer's explicit likes differ
// from their library. No filenames, EXIF identifiers or pixels are persisted.
package preference

import (
	"cmp"
	"math"
	"slices"
	"time"
)

type Count struct{ All, Likes, Recent, Prior int }
type Entry struct {
	Name     string
	N, Total Count
}

type Axis struct {
	Entries []Entry
	// Indexes into Entries. A missing recommendation is -1.
	Favorite, Suggestion int
}

type accumulator struct {
	rows  map[string]Count
	total Count
}

type Survey struct {
	now, recent, prior int64
	groups             []accumulator
}

func New(groups int, now time.Time) *Survey {
	s := &Survey{now.Unix(), now.AddDate(0, 0, -90).Unix(), now.AddDate(0, 0, -180).Unix(), make([]accumulator, groups)}
	for i := range s.groups {
		s.groups[i].rows = map[string]Count{}
	}
	return s
}

// Observe takes one content identity. Only samples with a recorded value
// participate in that axis, and undated samples do not contribute to trends.
func (s *Survey) Observe(axis int, name string, liked bool, added int64) {
	if name == "" {
		return
	}
	a := &s.groups[axis]
	c := a.rows[name]
	c.All++
	a.total.All++
	if liked {
		c.Likes++
		a.total.Likes++
		if added > 0 && added <= s.now {
			switch {
			case added >= s.recent:
				c.Recent++
				a.total.Recent++
			case added >= s.prior:
				c.Prior++
				a.total.Prior++
			}
		}
	}
	a.rows[name] = c
}

func (e Entry) Trend() (float64, bool) {
	if e.Total.Prior < 3 || e.Total.Recent < 3 {
		return 0, false
	}
	return 100 * (float64(e.N.Recent)/float64(e.Total.Recent) - float64(e.N.Prior)/float64(e.Total.Prior)), true
}

// Shrink sparse samples toward their baseline. This is a ranking coefficient,
// not a prediction of the probability of liking a particular photo.
func (e Entry) Lift() float64 {
	if e.Total.Likes < 3 || e.Total.All-e.Total.Likes < 3 || e.Total.All < e.Total.Likes {
		return 0
	}
	diff := float64(e.N.Likes)/float64(e.Total.Likes) - float64(e.N.All)/float64(e.Total.All)
	return diff * float64(e.Total.Likes) / float64(e.Total.Likes+5) * float64(e.N.All) / float64(e.N.All+2)
}

func (s *Survey) Axis(i int) Axis {
	g := s.groups[i]
	a := Axis{Favorite: -1, Suggestion: -1, Entries: make([]Entry, 0, len(g.rows))}
	for name, n := range g.rows {
		a.Entries = append(a.Entries, Entry{name, n, g.total})
	}
	slices.SortFunc(a.Entries, func(x, y Entry) int {
		return cmp.Or(cmp.Compare(y.N.Likes, x.N.Likes), cmp.Compare(y.N.All, x.N.All), cmp.Compare(x.Name, y.Name))
	})
	best, least := 0., 0.
	for j, e := range a.Entries {
		if v := e.Lift(); v > best && e.N.Likes >= 2 {
			best, a.Favorite = v, j
		}
		if v := e.Lift(); v < least && e.N.All >= 2 {
			least, a.Suggestion = v, j
		}
	}
	return a
}

// Signal is the signed affinity adjustment in points. Only visual axes
// contribute. The equipment used by a photographer never drives selection.
func (s *Survey) Signal(values []string, axes []int) int {
	sum, count := 0., 0
	for _, i := range axes {
		if values[i] == "" {
			continue
		}
		g := s.groups[i]
		if g.total.Likes < 3 || g.total.All-g.total.Likes < 3 {
			continue
		}
		e := Entry{values[i], g.rows[values[i]], g.total}
		sum += e.Lift()
		count++
	}
	if count == 0 {
		return 0
	}
	return max(-30, min(30, int(math.Round(100*sum/float64(count)))))
}
