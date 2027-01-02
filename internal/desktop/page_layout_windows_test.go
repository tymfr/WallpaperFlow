package desktop

import "testing"

func TestPageGrid(t *testing.T) {
	for _, test := range []struct {
		route uintptr
		base  point
	}{
		{idQuickSearch, point{634, 458}}, {idAssets, point{950, 612}}, {idSeries105, point{786, 508}}, {idFileSync, point{syncWidth, syncHeight}}, {idFileSync, point{578, 470}}, {idPickReview6, point{936, 612}}, {idMyTaste, point{934, 584}}, {idJobs, point{778, 594}}, {idWelcome, point{welcomeW, welcomeH}},
	} {
		for _, size := range []point{test.base, {1640, 941}, {2340, 1280}, {3440, 1880}} {
			a := pageGrid{test.route, test.base, size}
			if a.area(rect{0, 0, test.base.X, test.base.Y}) != (rect{0, 0, size.X, size.Y}) {
				t.Fatal(a)
			}
			for v := int32(1); v <= test.base.X; v++ {
				if a.x(v) <= a.x(v-1) {
					t.Fatal("columns overlap", a, v)
				}
			}
			for v := int32(1); v <= test.base.Y; v++ {
				if a.y(v) <= a.y(v-1) {
					t.Fatal("rows overlap", a, v)
				}
			}
			r := rect{22, 113, test.base.X - 22, 147}
			if b := a.control(pageControl{b: r}); b.Bottom-b.Top != 34 || b.Right-b.Left < r.Right-r.Left {
				t.Fatal("editor", a, b)
			}
		}
	}
}
func TestCompactSyncLayout(t *testing.T) {
	for w := int32(panelW); w <= syncWidth; w++ {
		for h := int32(panelH - 38); h <= syncHeight; h++ {
			g := pageGrid{idFileSync, point{syncWidth, syncHeight}, point{w, h}}
			m := detailGeometry(g)
			if g.x(syncWidth) != w || g.y(syncHeight) != h || m.right-m.left < 700 || m.bottom-48-215-123 < 3*detailStep || g.y(587)+40 > h {
				t.Fatal(g, m)
			}
		}
	}
}
func TestSyncRowLayout(t *testing.T) {
	for h := int32(panelH - 38); h <= 2300; h++ {
		grid := pageGrid{idFileSync, point{syncWidth, syncHeight}, point{1640, h}}
		n := grid.syncRows()
		if n < 4 || n > syncRowLimit || grid.y(384)+7+int32(n-1)*44+30 >= grid.y(575) {
			t.Fatal(h, n)
		}
		u := syncWindow{capacity: n, plan: &syncPreview{Rows: make([]syncChange, n+1)}}
		if u.pages() != 2 {
			t.Fatal("pagination", n)
		}
	}
}
