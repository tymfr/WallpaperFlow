// Package spaces selects an optional desktop mood. It never changes safety,
// user pause, albums, folders or the Windows display configuration.
package spaces

import (
	"encoding/hex"
	"time"
)

const (
	Off = iota
	Circadian
	Quiet
	Fresh
	Warm
	AfterDark
	Discover
	Showcase
)

type Profile struct {
	Mood             int
	Morning, Evening int
	Minutes          int
	OnBattery        bool
}
type Settings struct {
	Default   Profile
	Overrides map[string]Profile
}

func (p Profile) Valid() bool {
	return p.Mood >= Off && p.Mood <= Showcase && p.Minutes >= 0 && p.Minutes <= 1440 && ((p.Morning == 0 && p.Evening == 0 && p.Mood != Circadian) || (p.Morning >= 0 && p.Morning < p.Evening && p.Evening <= 23))
}
func (s Settings) Valid() bool {
	if !s.Default.Valid() || len(s.Overrides) > 512 {
		return false
	}
	for id, p := range s.Overrides {
		if _, e := hex.DecodeString(id); e != nil || len(id) != 32 || !p.Valid() {
			return false
		}
	}
	return true
}
func (s Settings) For(id string) Profile {
	if p, ok := s.Overrides[id]; ok {
		return p
	}
	return s.Default
}
func (p Profile) Resolve(at time.Time, battery bool) int {
	if p.Mood == Off || !p.Valid() {
		return Off
	}
	if battery && p.OnBattery {
		return Quiet
	}
	if p.Mood != Circadian {
		return p.Mood
	}
	h := at.Hour()
	switch {
	case h < p.Morning || h >= p.Evening:
		return AfterDark
	case h >= p.Evening-2:
		return Warm
	case at.Weekday() == time.Sunday || at.Weekday() == time.Saturday:
		return Discover
	case h < p.Morning+2 || h == 12 || h == 13:
		return Fresh
	default:
		return Quiet
	}
}
