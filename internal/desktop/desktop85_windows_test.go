package desktop

import (
	"slices"
	"syscall"
	"testing"
	"time"

	"photo-rotator/internal/rotation"
	"photo-rotator/internal/spaces"
)

func TestRail85(t *testing.T) {
	r := railLayout{Hidden: 0xffff, Order: [7]uint8{0, 2, 4, 6, 1, 5, 99}}
	if !r.visible(0) || !r.visible(6) || r.visible(2) || r.primary()[6] != 6 {
		t.Fatal(r)
	}
	r.promote(2)
	if !r.visible(2) || r.primary() != [7]uint8{2, 0, 1, 3, 4, 5, 6} {
		t.Fatal(r)
	}
	r.swapTool(2, 4)
	r.swapTool(1, 4)
	if toolAt(r.tools()[1]).id != idPeople || r.tools()[2] != 1 {
		t.Fatal(r)
	}
	for i := range len(extraTools) + 4 {
		for j := 0; j < 4; j++ {
			r.swapTool(j, uint8(i))
			if r.tools()[j] != uint8(i) {
				t.Fatal("duplicate shortcut")
			}
		}
	}
}

func TestRotation85AuditAndScoreChoice(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	old := services
	defer func() { services = old }()
	services = true
	prefs.Recommend = false
	prefs.Rotation = rotation.Default()
	prefs.Rotation.Days = 7
	c := catalogLive.Load()
	extra := c.rows[c.paths[6]].Path
	c.rows[c.paths[1]].LastPlayed = time.Now().Unix()
	c.rows[c.paths[2]].AI = nil
	prefs.Excluded = []string{c.rows[c.paths[4]].Path}
	wall.queue = append(slices.Clone(paths), extra)
	prefs.ScoreGate = scoreGate{Basis: scoreQuality, Minimum: 50, HideUnknown: true}
	out := wall.auditRotation(0, time.Now().Unix())
	for group, path := range map[int]string{auditScore: paths[2], auditReady: paths[0], auditCooling: paths[1], auditDuplicate: extra, auditExcluded: prefs.Excluded[0]} {
		if !slices.Contains(out[group], path) {
			t.Fatal(group, path, out)
		}
	}
	unique := map[string]bool{}
	for _, set := range out {
		for _, p := range set {
			if unique[p] {
				t.Fatal("double counted")
			}
			unique[p] = true
		}
	}
	if len(unique) != len(c.paths) {
		t.Fatal("coverage", len(unique))
	}
	row := c.rows[c.paths[1]]
	if err := rateScoreEntries([]scoreEntry{{item: row.CatalogItem, record: recycleRecord{Path: row.Path, Digest: row.Digest, Size: row.Size}, score: rowScore(row)}}, 2, false); err != nil {
		t.Fatal(err)
	}
	for basis, expect := range map[int]bool{scorePersonalFirst: false, scorePureAI: true, scoreManual: false, scoreQuality: true} {
		prefs.ScoreGate.Basis = basis
		if scoreAllowed(paths[1]) != expect {
			t.Fatal(basis)
		}
	}
	if err := changeRotationGate(rotation.Default(), false, scoreGate{Basis: scoreBasisCount}); err == nil {
		t.Fatal("invalid basis")
	}
	prefs.Safety = true
	for _, set := range wall.auditRotation(0, 0) {
		if len(set) > 0 {
			t.Fatal("private results")
		}
	}
}

func TestDesktop85MultiDisplay(t *testing.T) {
	viewerFixture(t)
	c := catalogLive.Load()
	a, b, d := c.rows[c.paths[0]], c.rows[c.paths[1]], c.rows[c.paths[2]]
	a.Brightness, b.Brightness, d.Brightness = .45, .48, .92
	a.Dominant, b.Dominant, d.Dominant = "#224466", "#254566", "#e08010"
	if exhibitPair(a, b) <= exhibitPair(a, d) || exhibitPair(a, a) != 0 {
		t.Fatal("pairing")
	}
	if pairGroupScore(pairExhibit, 2, photoSet{a.Path, b.Path, ""}, c, a, b) != 0 {
		t.Fatal("duplicate")
	}
	if spaceRank(spaces.Showcase, a) > 1 {
		t.Fatal("showcase")
	}
	prefs.Excluded = []string{b.Path}
	shots := galleryExhibit([]CatalogItem{a.CatalogItem, b.CatalogItem, d.CatalogItem, a.CatalogItem})
	if len(shots) != 2 || shots[0].path != a.Path || shots[1].path != d.Path {
		t.Fatal(shots)
	}
	prefs.Safety = true
	if len(galleryExhibit([]CatalogItem{d.CatalogItem})) != 0 {
		t.Fatal("privacy")
	}
}

func TestGallery85NativeResume(t *testing.T) {
	viewerFixture(t)
	saved, last := gallery, lastGallery
	defer func() { gallery, lastGallery = saved, last }()
	const cls = "WallpaperFlowGallery85Test"
	if e := register(cls, galleryProc, whiteBrush); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, galleryWidth, galleryHeight, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupGallery(h)
	setSelection(gallery.filter, 2)
	galleryReload(true)
	v := gallery.view
	send(h, wmCommand, gMode, 0)
	send(h, wmCommand, gMode, 0)
	if !v.grid.list || v.grid.columns != 1 || len(gallery.tiles) < 3 {
		t.Fatal("list")
	}
	before := v.grid.width
	send(h, wmCommand, gSide85, 0)
	if !v.folded || v.grid.width != before+gallerySide {
		t.Fatal("panel")
	}
	gallery.pick = v.sel.choose(gallery.tiles, 0, 2, false, true)
	v.redraw()
	if v.batchCount != 3 {
		t.Fatal("batch")
	}
	dc, _, _ := user.NewProc("GetDC").Call(h)
	var paths []string
	v.drawTile(dc, 1, &paths)
	user.NewProc("ReleaseDC").Call(h, dc)
	pick := gallery.tiles[gallery.pick].item.Path
	v.remember()
	send(h, wmCommand, gMode, 0)
	galleryReload(true)
	v.resume()
	if !v.grid.list || !v.folded || gallery.tiles[gallery.pick].item.Path != pick || len(v.sel.paths) > 0 {
		t.Fatal("resume", v.grid.list, v.folded, gallery.pick)
	}
}
func TestGallery85ListScale(t *testing.T) {
	items := make([]tile, 100000)
	g := galleryGrid{list: true}
	start := time.Now()
	g.layout(items, 1320, 830, 80000, 0)
	a, b := g.visible()
	if a != 80000 || b-a > 10 || g.hit(point{30, 20}) != a {
		t.Fatal(a, b)
	}
	t.Logf("100k list layout, seek and hit test %v", time.Since(start))
}
