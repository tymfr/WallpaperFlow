package rotation

import (
	"fmt"
	"testing"
)

func TestAestheticMix(t *testing.T) {
	var items []Item
	for i := range 100 {
		p := fmt.Sprintf("known-%d", i)
		items = append(items, Item{ID: p, Path: p, Affinity: 98, Discovery: 15})
		p = fmt.Sprintf("new-%d", i)
		items = append(items, Item{ID: p, Path: p, Affinity: 32, Discovery: 90})
	}
	for _, percent := range []int{0, 20, 50, 87, 100} {
		cfg := Config{Mode: Aesthetic, Ratio: [3]int{100 - percent, percent, 0}}
		if !cfg.Valid() {
			t.Fatal(cfg)
		}
		d := Build(items, cfg, 1)
		n := 0
		seen := map[string]bool{}
		for _, it := range d.Items[:100] {
			if seen[it.ID] {
				t.Fatal("repeated sample", it)
			}
			seen[it.ID] = true
			if it.Discovery == 90 {
				n++
			}
		}
		if n != percent {
			t.Fatal(n, percent)
		}
	}
}
