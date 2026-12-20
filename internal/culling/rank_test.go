package culling

import "testing"

func TestWeights(t *testing.T) {
	w := Default()
	if !w.Valid() || (Weights{}).Valid() || (Weights{101}).Valid() || (Weights{-1, 2}).Valid() {
		t.Fatal("invalid weight validation")
	}
	if v := w.Score([7]int{70, 70, 70, 70, 70, -1, -1}); v != 70 {
		t.Fatalf("missing evidence changed score %d", v)
	}
	if v := (Weights{0, 0, 0, 0, 0, 0, 1}).Score([7]int{1, 1, 1, 1, 1, -1, -1}); v != -1 {
		t.Fatal(v)
	}
}
func TestRankGroups(t *testing.T) {
	shots := []Shot{
		{Digest: "A", Camera: "camera", Folder: "set", Taken: 101, Parts: [7]int{45, 90}},
		{Digest: "B", Camera: "camera", Folder: "set", Taken: 103, Signature: ^uint64(0), Parts: [7]int{96, 15}},
		{Digest: "C", Camera: "camera", Folder: "set", Taken: 107, Signature: 0xcccccccccccccccc, Parts: [7]int{55, 84}},
		{Digest: "D", Signature: 3, Parts: [7]int{100, 100}, Veto: true},
		{Digest: "C", Taken: 123, Signature: 0xcccccccccccccccc, Parts: [7]int{55, 84}},
	}
	g := GroupByScene(shots)
	if len(g) != 2 {
		t.Fatalf("groups %v", g)
	}
	Rank(shots, g, Weights{1})
	if g[0].Suggested != 1 || len(g[0].Indices) != 3 || len(g[1].Indices) != 2 {
		t.Fatal(g)
	}
	Rank(shots, g, Weights{0, 1})
	if g[0].Suggested != 0 {
		t.Fatal(g)
	}
}
func TestGridAvoidsMergingDifferentFlatColors(t *testing.T) {
	shots := []Shot{{Digest: "a"}, {Digest: "b"}}
	for i := range shots[1].Grid {
		shots[1].Grid[i] = 255
	}
	if len(GroupByScene(shots)) != 2 {
		t.Fatal("different color scenes merged")
	}
}
