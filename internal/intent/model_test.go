package intent

import (
	"testing"
	"time"
)

func TestBehavior(t *testing.T) {
	for _, c := range []struct {
		d  time.Duration
		m  bool
		k  int
		ok bool
	}{{10, true, Skip, true}, {14, false, 0, false}, {15, true, 0, false}, {120, false, 0, false}, {120, true, Pause, true}, {86400, true, 0, false}} {
		if k, ok := Behavior(c.d*time.Second, c.m); k != c.k || ok != c.ok {
			t.Fatal(c, k, ok)
		}
	}
	var a Model
	pic := Image{Tags: []string{"森林", "汉服"}, W: 1920, H: 1080, Brightness: .4}
	b := a.Record("", Wallpaper, pic).Record("0123456789abcdef", Negative, pic)
	if !b.Valid() || len(a.Events) != 0 || len(b.Events) != 2 {
		t.Fatal(b)
	}
	p := map[string]int{}
	b.Train("").Adjust(p)
	if p["森林"] <= 50 || b.Train("0123456789abcdef").Factors["forest"] >= 0 {
		t.Fatal(p)
	}
	b.Paused = true
	if len(b.Record("", Skip, pic).Events) != 2 {
		t.Fatal(b)
	}
	if s := b.Remove("", false); len(s.Events) != 1 || s.Events[0].Kind != Negative {
		t.Fatal(s)
	}
	b.Paused = false
	for range 400 {
		b = b.Record("", View, pic)
	}
	if !b.Valid() || len(b.Events) != MaxSamples {
		t.Fatal(b)
	}
	b.Events[0].Features = []string{"personal information"}
	if b.Valid() {
		t.Fatal("unsafe model")
	}
}
