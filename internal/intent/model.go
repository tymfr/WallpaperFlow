package intent

import (
	"encoding/hex"
	"slices"
	"time"
)

const MaxSamples = 256

type Event struct {
	Profile  string `json:",omitempty"`
	Kind     int
	Features []string
}

const (
	View = iota
	Pause
	Skip
	Favorite
	Wallpaper
	HighRating
	Negative
)

var weights = []int{2, 1, -2, 6, 5, 8, -8}

func Behavior(elapsed time.Duration, manual bool) (int, bool) {
	if !manual || elapsed < 0 || elapsed >= 24*time.Hour {
		return 0, false
	}
	if elapsed < 15*time.Second {
		return Skip, true
	}
	if elapsed >= 2*time.Minute {
		return Pause, true
	}
	return 0, false
}

type Model struct {
	Paused bool
	Events []Event
}

func (m Model) Valid() bool {
	if len(m.Events) > MaxSamples {
		return false
	}
	for _, e := range m.Events {
		if len(e.Profile) > 0 {
			if _, err := hex.DecodeString(e.Profile); err != nil || len(e.Profile) != 16 {
				return false
			}
		}
		if e.Kind < 0 || e.Kind >= len(weights) || len(e.Features) == 0 || len(e.Features) > 8 {
			return false
		}
		for n, k := range e.Features {
			if _, ok := Lookup[k]; !ok || slices.Contains(e.Features[:n], k) {
				return false
			}
		}
	}
	return true
}
func (m Model) Record(key string, kind int, i Image) Model {
	if m.Paused {
		return m
	}
	ev := Event{Profile: key, Kind: kind}
	for _, set := range Sets[:7] {
		for _, f := range set {
			if i.Has(f) {
				ev.Features = append(ev.Features, f.ID)
				break
			}
		}
	}
	if len(ev.Features) == 0 {
		return m
	}
	m.Events = append(slices.Clone(m.Events[max(0, len(m.Events)-MaxSamples+1):]), ev)
	return m
}
func (m Model) Remove(key string, all bool) Model {
	m.Events = slices.Clone(m.Events)
	for n := len(m.Events) - 1; n >= 0; n-- {
		if m.Events[n].Profile == key {
			m.Events = slices.Delete(m.Events, n, n+1)
			if !all {
				break
			}
		}
	}
	return m
}

type Scores struct {
	Counts  [7]int
	Factors map[string]int
	Samples int
}

func (m Model) Train(key string) Scores {
	s := Scores{Factors: map[string]int{}}
	for n := len(m.Events) - 1; n >= 0; n-- {
		e := m.Events[n]
		if e.Profile != key {
			continue
		}
		// Newer samples carry greater weight, with two groups of older evidence.
		w := weights[e.Kind] * (4 - min(3, s.Samples/32))
		for _, k := range e.Features {
			s.Factors[k] += w
		}
		s.Samples++
		s.Counts[e.Kind]++
	}
	for k, w := range s.Factors {
		s.Factors[k] = w * 20 / (64 + max(w, -w))
	}
	return s
}
func (s Scores) Adjust(p map[string]int) {
	for _, set := range Sets[:7] {
		for _, f := range set {
			w := s.Factors[f.ID]
			if w == 0 {
				continue
			}
			for _, tag := range f.Tags {
				base, ok := p[tag]
				if !ok {
					base = 50
				}
				p[tag] = max(0, min(100, base+w))
			}
		}
	}
}
