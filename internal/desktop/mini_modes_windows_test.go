package desktop

import (
	"runtime"
	"testing"
	"time"
)

func TestMiniLayoutsAndBottomEdge(t *testing.T) {
	before, state, extra := prefs, mini, miniExtra
	defer func() { prefs, mini, miniExtra = before, state, extra }()
	for _, scale := range []int{80, 100, 120} {
		miniExtra.size = scale
		for _, mode := range []int{miniHorizontal, miniVertical, miniFloating} {
			prefs.PlayerLayout = mode
			mini.expanded = true
			w, h := miniDimensions()
			area := rect{0, 0, w, h}
			prior := rect{}
			for _, k := range append(append([]playerButton{}, playerKeys...), miniActions...) {
				b := miniKeyBounds(k)
				if !area.contains(point{b.Left, b.Top}) || !area.contains(point{b.Right - 1, b.Bottom - 1}) || prior.contains(point{b.Left, b.Top}) {
					t.Fatal("key geometry", scale, mode, k, b)
				}
				prior = b
			}
		}
		mini.expanded = false
		if w, h := miniDimensions(); w != h || w != scaled(58) {
			t.Fatal("icon", w, h)
		}
	}
	work := rect{-1920, -140, -120, 900}
	target, side, ok := snapEdge(rect{-1400, 819, -1052, 919}, work, point{-1270, 887})
	if !ok || side != edgeBottom || target.Bottom != work.Bottom || target.Top != work.Bottom-100 {
		t.Fatal(target, side, ok)
	}
	d := edgeDock{side: side, panel: target, tab: 1, folded: true}
	handle := d.tabRect()
	if handle.Bottom != work.Bottom || handle.Top != work.Bottom-edgeWidth || handle.Right-handle.Left != edgeHeight {
		t.Fatal(handle)
	}
	cursor := point{target.Left + 7, work.Bottom - 1}
	now := time.Now()
	if d.shouldToggle(cursor, now) || !d.shouldToggle(cursor, now.Add(edgeHover)) {
		t.Fatal("bottom hover")
	}
	d.folded = false
	d.since = time.Time{}
	if d.shouldToggle(point{}, now) || !d.shouldToggle(point{}, now.Add(edgeLeave)) {
		t.Fatal("leave bottom")
	}
}
func TestMiniModesNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	old, extra, hw, inst, prevDock := mini, miniExtra, mainWindow, instance, dock
	defer func() { mini, miniExtra, mainWindow, instance, dock = old, extra, hw, inst, prevDock }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	dock = edgeDock{}
	h, e := createWindow(0x80, "STATIC", "", wsPopup, -18000, -18000, panelW, panelH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	initStyle()
	defer freeStyle()
	defer user.NewProc("DestroyWindow").Call(h)
	for _, k := range playerKeys {
		formControl(h, "BUTTON", "test", 0x1000b, 10, 10, 48, 48, k.id)
	}
	miniExtra = miniFeatures{size: 100, opacity: 100}
	applyPlayerLayout(true, rect{-18000, -18000, -18000 + miniW, -18000 + miniH})
	defer applyPlayerLayout(false, mini.full)
	if e := miniChangeLayout(miniVertical); e != nil {
		t.Fatal(e)
	}
	configureMini(80, 70, false)
	if miniExtra.opacity != 70 || miniExtra.size != 80 || !miniExtra.layered {
		t.Fatal("opacity or scale")
	}
	for _, k := range mini.actions {
		if k == 0 {
			t.Fatal("missing controls")
		}
	}
	if e := miniChangeLayout(miniFloating); e != nil {
		t.Fatal(e)
	}
	saved := windowBounds(h)
	p := point{saved.Right + 2, saved.Top + 5}
	now := time.Now()
	if miniWatch(p, now) || !miniWatch(p, now.Add(time.Second)) || !mini.expanded {
		t.Fatal("hover expansion")
	}
	miniResize()
	r := windowBounds(h)
	if r.Right-r.Left != scaled(348) {
		t.Fatal(r)
	}
	far := point{r.Right + 100, r.Top + 100}
	if miniWatch(far, now) || !miniWatch(far, now.Add(time.Second)) || mini.expanded {
		t.Fatal("auto hide")
	}
	miniResize()
	if got := windowBounds(h); got != saved {
		t.Fatal("floating icon drift", saved, got)
	}
	var loaded preferences
	if e = readJSON("preferences.json", &loaded); e != nil || loaded.PlayerLayout != miniFloating {
		t.Fatal("persisted layout", e)
	}
	path := c.rows[c.paths[0]].Path
	if score, match := miniScoreText(path); score == "—" || match == "—" {
		t.Fatal("missing score")
	}
	prefs.Safety = true
	if score, match := miniScoreText(path); score != "—" || match != "—" {
		t.Fatal("privacy")
	}
}
