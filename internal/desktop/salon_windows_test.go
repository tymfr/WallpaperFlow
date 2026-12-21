package desktop

import (
	"fmt"
	"path/filepath"
	"photo-rotator/internal/intent"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestSalonLearning(t *testing.T) {
	r := iqSession(t)
	clearVisits()
	defer clearVisits()
	if e := adaptiveSave(intent.Model{}); e != nil {
		t.Fatal(e)
	}
	viewerLearning(r.Path, "open", 0)
	viewerLearning(r.Path, "zoom", time.Second)
	viewerLearning(r.Path, "zoom", time.Second)
	viewerLearning(r.Path, "next", time.Second)
	if x := adaptiveModel().Train(""); x.Samples != 1 || x.Counts[intent.Zoom] != 1 {
		t.Fatal(x)
	}
	c := catalogLive.Load()
	other := *r
	other.Path = filepath.Join(current.Directories[0], "other.jpg")
	other.Digest = "other"
	c.rows[catKey(other.Path)] = &other
	viewerLearning(other.Path, "open", 0)
	viewerLearning(other.Path, "next", time.Second)
	viewerLearning(r.Path, "open", 0)
	s := adaptiveModel().Train("")
	if s.Counts[intent.Revisit] != 1 || s.Counts[intent.Skip] != 1 {
		t.Fatal(s)
	}
	plan.Safe = true
	viewerLearning(r.Path, "zoom", 0)
	plan.Safe = false
	if len(salonVisits.recent) > 0 || len(adaptiveModel().Events) != 3 {
		t.Fatal("protected viewing")
	}
	m := adaptiveModel()
	m.Paused = true
	if e := adaptiveSave(m); e != nil {
		t.Fatal(e)
	}
	viewerLearning(r.Path, "open", 0)
	viewerLearning(r.Path, "zoom", 0)
	if len(adaptiveModel().Events) != 3 {
		t.Fatal("paused")
	}
}

func TestSalonDynamicSelection(t *testing.T) {
	r := iqSession(t)
	now := time.Now()
	var items []CatalogItem
	for i := 0; i < 80; i++ {
		it := r.CatalogItem
		it.Path = filepath.Join(current.Directories[0], fmt.Sprintf("%d.jpg", i))
		items = append(items, it)
	}
	items[1].SimilarTo = items[0].Path
	items[2].Broken = true
	prefs.Excluded = []string{items[3].Path}
	a := album{Query: salonPrefix + "jade"}
	got := a.filter(items)
	if len(got) != 30 {
		t.Fatal(len(got))
	}
	again := a.filter(items)
	for n, it := range got {
		if again[n].Path != it.Path || it.Broken || it.Path == items[3].Path {
			t.Fatal("unstable")
		}
	}
	if len(a.filter(items[:4])) != 1 || len(a.filter(items[:5])) != 2 {
		t.Fatal("duplicate or dynamic inclusion")
	}
	if len(curatedAlbum(items, "month", now)) != 30 || len(curatedAlbum(items, "month", now.AddDate(0, 2, 0))) != 0 {
		t.Fatal("month cutoff")
	}
	if _, _, e := galleryQuery(salonPrefix + "unknown"); e == nil {
		t.Fatal("invalid theme")
	}
	if e := saveSalonTheme(salonThemes[3], false); e != nil {
		t.Fatal(e)
	}
	if e := saveSalonTheme(salonThemes[3], true); e != nil {
		t.Fatal(e)
	}
	b, e := loadAlbums()
	if e != nil || b.playingAlbum().Query != a.Query || len(b.playingAlbum().Paths) > 0 || len(b.Albums) != len(albumDefaults().Albums)+1 {
		t.Fatal(b, e)
	}
	prefs.Safety = true
	if len(a.filter(items)) > 0 || saveSalonTheme(salonThemes[3], true) == nil {
		t.Fatal("safety")
	}
}
func TestSalonNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	iqSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !salonRegistered {
		if e := register(salonClass, salonProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		salonRegistered = true
	}
	h, e := centered(salonClass, "Test", 908, 558, 0x02ca0000)
	if e != nil {
		t.Fatal(e)
	}
	setupSalon(h)
	defer closeSalon()
	u := salon
	u.show(0)
	dc, _, _ := user.NewProc("GetDC").Call(h)
	setSelection(u.buttons[slTheme], 3)
	send(h, wmCommand, slTheme|1<<16, 0)
	if len(u.items) != 1 {
		t.Fatal("album selection", u.status)
	}
	u.paint(dc)
	send(h, wmCommand, idSalonTaste, 0)
	u.paint(dc)
	setSelection(u.buttons[slFacet], 0)
	send(h, wmCommand, slLess, 0)
	if adaptiveModel().Train("").Factors["portrait"] != -18 {
		t.Fatal("not corrected", u.status)
	}
	send(h, wmCommand, slUndo, 0)
	if adaptiveModel().Train("").Factors["portrait"] != 0 {
		t.Fatal("undo")
	}
	user.NewProc("ReleaseDC").Call(h, dc)
	prefs.Safety = true
	send(h, wmTimer, slTick, 0)
	if salon != nil {
		t.Fatal("private")
	}
}

func TestHomeOrder(t *testing.T) {
	h := homeLayout{Order: [6]uint8{77, 5}}
	h.promote(4)
	h.promote(3)
	if h.order() != [6]uint8{3, 4, 0, 1, 2, 5} {
		t.Fatal(h)
	}
	h.promote(66)
	if !slices.Contains(h.Order[:], uint8(3)) {
		t.Fatal("unknown shortcut")
	}
}
