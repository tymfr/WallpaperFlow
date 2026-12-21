package desktop

import (
	"fmt"
	"strings"
	"testing"
)

func TestPhotoGrowthCohorts(t *testing.T) {
	privateTest(t)
	p := inspirationProject{}
	for i := range 6 {
		s := inspirationShot{Digest: fmt.Sprint(i), Path: fmt.Sprintf("x%d.jpg", i), Focal: 85}
		if i > 2 {
			s.Own = true
			s.Focal = 35
			s.Captured = "2025-02-21"
		}
		p.Shots = append(p.Shots, s)
	}
	b := studyBook{Projects: []inspirationProject{p, p}}
	r := buildGrowth(b, photoReport{Liked: 4, Stats: []photoStat{{Group: "构图", Name: "居中", Liked: 2, Count: 7}}})
	if r.favorites.totals[0] != 2 || r.own.count != 3 || r.refs.count != 3 || r.captures != 3 || !strings.Contains(r.advice(), "85 mm") || !strings.Contains(r.advice(), "35 mm") {
		t.Fatal(r)
	}
	p.Shots[0].Own = true
	r = buildGrowth(b, photoReport{})
	if r.refs.count != 2 || r.own.count != 4 {
		t.Fatal("role collision")
	}
	if _, _, strong := r.refs.top(3); strong {
		t.Fatal("small sample")
	}
	var g growthSet
	g.add(1, "暖", 3)
	g.add(1, "冷", 3)
	if _, _, strong := g.top(1); strong {
		t.Fatal("tie")
	}
	if g.summary(4) != "—" {
		t.Fatal("fabricated exif")
	}
}
