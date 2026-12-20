package spaces

import (
	"strings"
	"testing"
	"time"
)

func TestOverrides(t *testing.T) {
	id := strings.Repeat("a", 32)
	p := Profile{Circadian, 7, 20, 10, true}
	s := Settings{Default: p, Overrides: map[string]Profile{id: {}}}
	if !s.Valid() || s.For(id).Mood != Off || s.For("").Mood != Circadian {
		t.Fatal(s)
	}
	for h, want := range map[int]int{6: AfterDark, 7: Fresh, 10: Quiet, 12: Fresh, 18: Warm, 19: Warm, 20: AfterDark} {
		at := time.Date(2026, 2, 2, h, 0, 0, 0, time.UTC)
		if p.Resolve(at, false) != want || p.Resolve(at, true) != Quiet {
			t.Fatal(h)
		}
	}
	if p.Resolve(time.Date(2026, 2, 1, 11, 0, 0, 0, time.UTC), false) != Discover {
		t.Fatal("weekend")
	}
	p.Evening = 7
	if p.Valid() {
		t.Fatal("empty range")
	}
	s.Overrides["invalid"] = Profile{}
	if s.Valid() {
		t.Fatal("untrusted desktop ID")
	}
}
