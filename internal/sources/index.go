// Package sources provides bounded, sorted pages and conservative move detection.
package sources

import (
	"cmp"
	"slices"
	"strings"
)

type Entry struct {
	Path, Thumb, Tags string
	W, H              int
}

const PageSize = 8

type Page struct {
	Items         []Entry
	Offset, Count int
}

func Filter(entries []Entry, q string, offset int) Page {
	q = strings.ToLower(strings.TrimSpace(q))
	p := Page{Offset: max(0, offset)}
	for _, it := range entries {
		if q != "" && !strings.Contains(strings.ToLower(it.Path+" "+it.Tags), q) {
			continue
		}
		if p.Count >= p.Offset && len(p.Items) < PageSize {
			p.Items = append(p.Items, it)
		}
		p.Count++
	}
	if len(p.Items) == 0 && p.Offset > 0 {
		return Filter(entries, q, max(0, (p.Count-1)/PageSize*PageSize))
	}
	return p
}
func Sort(rows []Entry) {
	slices.SortFunc(rows, func(a, b Entry) int { return cmp.Compare(a.Path, b.Path) })
}

// A digest must identify exactly one missing path and one current file.
// Duplicate originals or ambiguous destinations never inherit private labels.
type Moves struct{ old, active map[string]string }

func (m *Moves) Add(hash, path string, live bool) {
	if len(hash) != 64 || path == "" {
		return
	}
	if m.old == nil {
		m.old = map[string]string{}
		m.active = map[string]string{}
	}
	rows := m.old
	if live {
		rows = m.active
	}
	if _, ok := rows[hash]; ok {
		rows[hash] = ""
	} else {
		rows[hash] = path
	}
}
func (m Moves) Resolve() map[string]string {
	pairs := map[string]string{}
	for hash, from := range m.old {
		if to := m.active[hash]; from != "" && to != "" && from != to {
			pairs[from] = to
		}
	}
	return pairs
}
