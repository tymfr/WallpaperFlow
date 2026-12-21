package intent

import (
	"encoding/hex"
	"slices"
	"time"
)

const MaxSamples = 256

type Event struct {
	Profile  string `json:",omitempty"`
	Day      int64  `json:",omitempty"` // UTC day, zero means an undated legacy signal.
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
	Zoom
	Revisit
	Saved // Already applied by the explicit tag model.
	Rated // Non-extreme scores are retained by the personal rating model.
	Prefer
	Avoid
	Neutral
)

var weights = [...]int{2, 1, -2, 6, 5, 8, -8, 1, 3, 0, 0, 0, 0, 0}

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
		if e.Day < 0 || e.Day > 2932896 || e.Kind >= Prefer && len(e.Features) != 1 || e.Kind < 0 || e.Kind >= len(weights) || len(e.Features) == 0 || len(e.Features) > 8 {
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
	ev := Event{Profile: key, Kind: kind, Day: time.Now().Unix() / 86400}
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
	Counts  [len(weights)]int
	Factors map[string]int
	Samples int
}

func (m Model) Train(key string) Scores { return m.train(key, false) }

// Signals already reflected in the explicit rating model must not raise the
// same tags twice. Keep them in the report, including its historical trends.
func (m Model) Recommendations(key string) Scores { return m.train(key, true) }
func (m Model) train(key string, implicit bool) Scores {
	s := Scores{Factors: map[string]int{}}
	fixed := map[string]int{}
	for n := len(m.Events) - 1; n >= 0; n-- {
		e := m.Events[n]
		if e.Profile != key {
			continue
		}
		if e.Kind >= Prefer {
			for _, k := range e.Features {
				if _, ok := fixed[k]; !ok {
					fixed[k] = map[int]int{Prefer: 18, Avoid: -18, Neutral: 0}[e.Kind]
				}
			}
		}
		// Newer samples carry greater weight, with two groups of older evidence.
		w := weights[e.Kind] * (4 - min(3, s.Samples/32))
		if e.Kind == Saved && !implicit {
			w = weights[Favorite] * (4 - min(3, s.Samples/32))
		}
		for _, k := range e.Features {
			s.Factors[k] += w
		}
		s.Samples++
		s.Counts[e.Kind]++
	}
	for k, w := range s.Factors {
		s.Factors[k] = w * 20 / (64 + max(w, -w))
	}
	for k, v := range fixed {
		s.Factors[k] = v
	}
	return s
}

// Correct adjusts one facet and keeps the change reversible with Remove.
func (m Model) Correct(profile, facet string, kind int) Model {
	if _, ok := Lookup[facet]; !ok || kind < Prefer || kind > Neutral {
		return m
	}
	m.Events = append(slices.Clone(m.Events[max(0, len(m.Events)-MaxSamples+1):]), Event{Profile: profile, Day: time.Now().Unix() / 86400, Kind: kind, Features: []string{facet}})
	return m
}

// Recent compares adjacent 30-day windows without guessing dates for older profiles.
func (m Model) Recent(profile string, now time.Time) (Scores, Scores) {
	var period [2]Model
	for _, e := range m.Events {
		age := now.Unix()/86400 - e.Day
		if e.Profile == profile && e.Day > 0 && age >= 0 && age < 60 {
			p := &period[age/30]
			p.Events = append(p.Events, e)
		}
	}
	return period[0].Train(profile), period[1].Train(profile)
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
