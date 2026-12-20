// Package rotation plans preview and playback from the same content identities.
// Only successful wallpaper changes advance a cycle. Previews are speculative.
package rotation

import (
	"cmp"
	"math/rand/v2"
	"slices"
)

type Mode uint8

const (
	Off Mode = iota
	Once
	Random
	Quality
	Personal
	Explore
	Mix
	Aesthetic
)

type Config struct {
	Mode  Mode
	Days  int
	Ratio [3]int
}

func Default() Config { return Config{Mode: Once, Ratio: [3]int{60, 25, 15}} }
func (c Config) Valid() bool {
	if c.Mode < Once || c.Mode > Aesthetic || !slices.Contains([]int{0, 7, 30, 90}, c.Days) {
		return false
	}
	sum := 0
	for _, n := range c.Ratio {
		if n < 0 || n > 100 {
			return false
		}
		sum += n
	}
	return sum == 100
}

type Item struct {
	ID, Path, Series             string
	Quality, Affinity, Discovery int
	Last, Added                  int64
	AI                           bool
}
type Deck struct {
	Items []Item
	Index map[string]int
	// Cursor skips the committed prefix. Never move it for previews.
	cursor int
}
type Seen map[string]bool

// Build receives a shuffled list, so ties retain their randomized order.
func Build(items []Item, cfg Config, now int64) *Deck {
	d := &Deck{Index: make(map[string]int, len(items))}
	for _, it := range items {
		if it.ID == "" || it.Path == "" {
			continue
		}
		if i, ok := d.Index[it.ID]; ok {
			d.Items[i].Last = max(it.Last, d.Items[i].Last)
			continue
		}
		d.Index[it.ID] = len(d.Items)
		d.Items = append(d.Items, it)
	}
	order := func(a, b Item) int { return 0 }
	switch cfg.Mode {
	case Quality:
		order = func(a, b Item) int { return b.Quality - a.Quality }
	case Personal:
		order = func(a, b Item) int { return b.Affinity - a.Affinity }
	case Explore:
		order = func(a, b Item) int { return cmp.Compare(a.Last, b.Last) }
	case Mix, Aesthetic:
		d.Items = blend(d.Items, cfg.Ratio, cfg.Mode == Aesthetic)
	}
	if cfg.Mode >= Quality && cfg.Mode <= Explore {
		slices.SortStableFunc(d.Items, order)
	}
	if cfg.Days > 0 {
		limit := now - int64(cfg.Days)*86400
		slices.SortStableFunc(d.Items, func(a, b Item) int {
			if a.Last <= limit && b.Last <= limit {
				return 0
			}
			return cmp.Compare(a.Last, b.Last)
		})
	}
	for i, it := range d.Items {
		d.Index[it.ID] = i
	}
	return d
}

// Smooth weighted round robin over three rankings. Overlapping winners consume
// one slot, then the next ranking advances past already scheduled identities.
func blend(items []Item, ratio [3]int, portrait bool) []Item {
	var order [3][]int
	for i := range order {
		for j := range items {
			order[i] = append(order[i], j)
		}
		slices.SortStableFunc(order[i], func(a, b int) int {
			switch i {
			case 0:
				return items[b].Affinity - items[a].Affinity
			case 1:
				if portrait && items[a].Discovery != items[b].Discovery {
					return cmp.Compare(items[b].Discovery, items[a].Discovery)
				}
				return cmp.Compare(items[a].Last, items[b].Last)
			}
			return cmp.Compare(items[b].Added, items[a].Added)
		})
	}
	used := make([]bool, len(items))
	out := make([]Item, 0, len(items))
	var debt [3]int
	for range items {
		best := 0
		for i, w := range ratio {
			debt[i] += w
			if debt[i] > debt[best] {
				best = i
			}
		}
		debt[best] -= 100
		q := order[best]
		for used[q[0]] {
			q = q[1:]
		}
		used[q[0]] = true
		out = append(out, items[q[0]])
		order[best] = q[1:]
	}
	return out
}

func (d *Deck) Prune(seen Seen) {
	for id := range seen {
		if _, ok := d.Index[id]; !ok || !seen[id] {
			delete(seen, id)
		}
	}
	d.cursor = 0
	for d.cursor < len(d.Items) && seen[d.Items[d.cursor].ID] {
		d.cursor++
	}
}
func (d *Deck) Commit(seen Seen, id string) {
	if _, ok := d.Index[id]; !ok {
		return
	}
	if len(seen) >= len(d.Items) {
		clear(seen)
		d.cursor = 0
	}
	seen[id] = true
	for d.cursor < len(d.Items) && seen[d.Items[d.cursor].ID] {
		d.cursor++
	}
}

type Preview struct {
	d              *Deck
	seen, reserved Seen
	size           int
}

func (d *Deck) Preview(seen Seen) *Preview {
	return &Preview{d: d, seen: seen, reserved: Seen{}, size: len(seen)}
}
func (p *Preview) Add(id string) {
	if _, ok := p.d.Index[id]; !ok {
		return
	}
	if p.size >= len(p.d.Items) {
		p.seen = nil
		clear(p.reserved)
		p.size = 0
	}
	if !p.seen[id] && !p.reserved[id] {
		p.reserved[id] = true
		p.size++
	}
}

// Candidates returns one priority band. Within it a display pairing rule may
// still choose a better companion. Reuse the oldest entries only after all
// alternatives have been exhausted. Pinned images are a last resort.
func (p *Preview) Candidates(cfg Config, now int64, occupied, previous, series Seen, limit int) []Item {
	n := len(p.d.Items)
	if n == 0 || limit < 1 {
		return nil
	}
	start := 0
	if p.size < n && p.seen != nil && cfg.Mode != Random {
		start = p.d.cursor
	}
	if cfg.Mode == Random {
		start = rand.IntN(n)
	}
	var out []Item
	best := 100
	var oldest int64
	for j := 0; j < n; j++ {
		i := start + j
		if i >= n && cfg.Mode != Random {
			break
		}
		it := p.d.Items[i%n]
		score := 0
		if occupied[it.ID] {
			score += 32
		}
		if cfg.Mode != Random && p.size < n && (p.seen[it.ID] || p.reserved[it.ID]) {
			continue
		}
		if cfg.Days > 0 && it.Last > now-int64(cfg.Days)*86400 {
			score += 8
		}
		if previous[it.ID] {
			score += 4
		}
		if series[it.Series] && it.Series != "" {
			score += 2
		}
		if p.reserved[it.ID] {
			score++
		}
		if score < best || score == best && score&8 != 0 && it.Last < oldest {
			best, oldest = score, it.Last
			out = out[:0]
		}
		if score == best && (score&8 == 0 || it.Last == oldest) && len(out) < limit {
			out = append(out, it)
		}
		if best == 0 && len(out) == limit {
			break
		}
	}
	return out
}
