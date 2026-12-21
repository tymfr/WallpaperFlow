package intent

import (
	"testing"
	"time"
)

func TestCorrectionsAndPeriods(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	d := now.Unix() / 86400
	m := Model{Events: []Event{
		{Day: d - 29, Kind: Zoom, Features: []string{"forest"}},
		{Day: d - 30, Kind: Skip, Features: []string{"forest"}},
		{Day: d - 59, Kind: Revisit, Features: []string{"portrait"}},
		{Day: d - 60, Kind: View, Features: []string{"sea"}},
		{Kind: Favorite, Features: []string{"forest"}},
	}}
	a, b := m.Recent("", now)
	if a.Samples != 1 || b.Samples != 2 || a.Factors["forest"] <= 0 || b.Factors["forest"] >= 0 {
		t.Fatal(a, b)
	}
	m = m.Correct("", "forest", Avoid)
	if !m.Valid() || m.Train("").Factors["forest"] != -18 || m.Train("123456789abcdef0").Samples != 0 {
		t.Fatal(m)
	}
	n := m.Correct("", "forest", Neutral)
	if n.Train("").Factors["forest"] != 0 || n.Remove("", false).Train("").Factors["forest"] != -18 {
		t.Fatal(n)
	}
	if len(n.Correct("", "bad tag", Prefer).Events) != len(n.Events) {
		t.Fatal("unknown facet")
	}
	f := Model{}.Record("", Saved, Image{Tags: []string{"汉服"}})
	if f.Train("").Factors["costume"] <= 0 || f.Recommendations("").Factors["costume"] != 0 {
		t.Fatal("double weight")
	}
}
