package sources

import (
	"strings"
	"testing"
)

func TestOffline(t *testing.T) {
	rows := make([]Entry, 1000000)
	for i := range rows {
		rows[i].Path = "MOUNTAIN"
	}
	p := Filter(rows, "mountain", 999999)
	if p.Count != len(rows) || len(p.Items) != 1 {
		t.Fatal(p)
	}
	if p := Filter(rows[:3], "", 4); len(p.Items) != 3 || p.Offset != 0 {
		t.Fatal(p)
	}
	var m Moves
	id := strings.Repeat("a", 64)
	m.Add(id, "a", false)
	m.Add(id, "b", true)
	if m.Resolve()["a"] != "b" {
		t.Fatal(m)
	}
	m.Add(id, "c", true)
	if len(m.Resolve()) != 0 {
		t.Fatal("ambiguous move")
	}
}
