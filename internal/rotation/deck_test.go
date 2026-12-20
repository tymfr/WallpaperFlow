package rotation

import (
	"fmt"
	"testing"
)

func TestRankings(t *testing.T) {
	items := []Item{{ID: "a", Path: "a", Last: 20, Affinity: 100}, {ID: "b", Path: "b", Last: 10, Quality: 100}, {ID: "c", Path: "c", Added: 10}, {ID: "c", Path: "copy"}}
	for mode, want := range map[Mode]string{Once: "a", Personal: "a", Quality: "b", Explore: "c", Mix: "a"} {
		cfg := Default()
		cfg.Mode = mode
		d := Build(items, cfg, 1)
		if len(d.Items) != 3 || d.Items[0].Path != want {
			t.Fatalf("%v: %v", mode, d.Items)
		}
	}
	cfg := Default()
	cfg.Mode = Mix
	cfg.Ratio = [3]int{0, 0, 100}
	if Build(items, cfg, 1).Items[0].ID != "c" {
		t.Fatal("newest")
	}
	cfg.Ratio[0]++
	if cfg.Valid() {
		t.Fatal("sum > 100")
	}
	cfg = Default()
	cfg.Mode = Random
	if got := Build(items, cfg, 1).Preview(Seen{"a": true, "b": true}).Candidates(cfg, 1, nil, nil, nil, 3); len(got) != 3 {
		t.Fatal("random replacement", got)
	}
}

func TestCooldown(t *testing.T) {
	const now = 100 * 86400
	for _, days := range []int{7, 30, 90} {
		cfg := Default()
		cfg.Days = days
		d := Build([]Item{{ID: "a", Path: "a", Last: now - 100}, {ID: "a", Path: "copy"}, {ID: "b", Path: "b", Last: now - 200}, {ID: "c", Path: "c", Last: now - int64(days)*86400}}, cfg, now)
		committed := Seen{}
		for _, want := range []string{"c", "b", "a"} {
			got := d.Preview(committed).Candidates(cfg, now, nil, nil, nil, 1)
			if len(got) != 1 || got[0].ID != want {
				t.Fatalf("%d: %v", days, got)
			}
			d.Commit(committed, want)
		}
	}
}

func TestBlendShares(t *testing.T) {
	var items []Item
	for i := 0; i < 100; i++ {
		for j := 0; j < 3; j++ {
			k := fmt.Sprintf("%d:%d", j, i)
			it := Item{ID: k, Path: k, Last: 1}
			switch j {
			case 0:
				it.Affinity = 100
			case 1:
				it.Last = 0
			case 2:
				it.Added = 1
			}
			items = append(items, it)
		}
	}
	cfg := Default()
	cfg.Mode = Mix
	d := Build(items, cfg, 1)
	counts := [3]int{}
	for _, it := range d.Items[:100] {
		counts[it.ID[0]-'0']++
	}
	if counts != cfg.Ratio {
		t.Fatal(counts)
	}
}
