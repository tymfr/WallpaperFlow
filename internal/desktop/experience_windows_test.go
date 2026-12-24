package desktop

import (
	"bytes"
	"image/color"
	"math"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestSavedFrameGeometry(t *testing.T) {
	v := catViewport{imageW: 1920, imageH: 1080}
	v.reset(1024, 768)
	for _, zoom := range []float64{1, v.cover(), 1.74, 5, 32} {
		v.zoom = zoom
		v.x, v.y = -52, -120
		v.keepVisible()
		f := v.framing()
		from, to := f.layout(renderSize{1920, 1080}, renderSize{1024, 768})
		a, b := v.clipped()
		if a != from || b != to {
			t.Fatalf("lost crop: %v %v, expected %v %v", from, to, a, b)
		}
		if from.x < 0 || from.y < 0 || from.x+from.w > 1920 || from.y+from.h > 1080 || to.x < 0 || to.y < 0 || to.x+to.w > 1024 || to.y+to.h > 768 {
			t.Fatal("outside bounds", from, to)
		}
		if math.Abs(float64(from.w*to.h-from.h*to.w)) > float64(max(from.w, from.h, to.w, to.h)) {
			t.Fatal("stretched", from, to)
		}
	}
	if validFrameMemory([]byte("null")) || validFrameMemory([]byte(`{"bad":{"Mode":"zoom","Zoom":100}}`)) {
		t.Fatal("invalid frame accepted")
	}
}

func TestSavedFrameViewerAndRender(t *testing.T) {
	deskSession(t)
	base := renderTestSetup(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	path := renderTestImage(t, base, "synth", 1000, 600, color.RGBA{210, 73, 26, 255})
	before, _ := os.ReadFile(path)
	bounds := rect{-18000, -18000, -17200, -17500}
	displays.screens = []monitor{{"a", bounds}, {"b", rect{-17200, -18000, -16400, -17500}}}
	if e := prepareCatalogViewer(path, bounds); e != nil {
		t.Fatal(e)
	}
	defer closePhotoViewer()
	catViewer.canvas.wheel(point{200, 125}, 360)
	send(catViewer.window, 0x100, 'S', 0)
	saved := renderer.frames.lookup(path, "a")
	if saved.Mode != "zoom" || saved.Zoom != catViewer.canvas.zoom || renderer.frames.lookup(path, "b").Mode != "" {
		t.Fatal(saved, catViewer.frame.notice)
	}
	raw, e := privacyReadFile(renderer.frames.file)
	if e != nil || !validFrameMemory(raw) || bytes.Contains(raw, []byte("synth")) {
		t.Fatal("settings leaked path or did not roundtrip", e)
	}
	closePhotoViewer()
	if e := renderInit(base); e != nil {
		t.Fatal(e)
	}
	if renderer.frames.lookup(path, "a") != saved {
		t.Fatal("lost after restart")
	}
	if e := prepareCatalogViewer(path, bounds); e != nil {
		t.Fatal(e)
	}
	viewerAutoFrame(path)
	if math.Abs(catViewer.canvas.zoom-saved.Zoom) > .001 {
		t.Fatal("preview forgot zoom")
	}
	var rendered string
	for _, mode := range []string{"native", "portrait-blur"} {
		e := renderApply(displays.screens, photoSet{path}, RenderOptions{Mode: mode}, func(_ []monitor, paths []string) error {
			if len(paths) != 2 || paths[0] == path || paths[1] != path {
				t.Fatal("per display isolation failed", paths)
			}
			rendered = paths[0]
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
		if sz := renderRead(t, rendered).Bounds(); sz.Dx() != 800 || sz.Dy() != 500 {
			t.Fatal(sz)
		}
	}
	catViewer.canvas.reset(800, 500)
	send(catViewer.window, 0x100, 'S', 0)
	out, e := renderer.prepare(renderJob{displays.screens, photoSet{path}, normalizedRender(RenderOptions{})}, false)
	if e != nil || out[0] == rendered {
		t.Fatal("stale rendering after frame change", e)
	}
	prefs.Safety = true
	if e := renderer.frames.save(path, "a", framingSetting{}); e == nil {
		t.Fatal("privacy gate")
	}
	prefs.Safety = false
	send(catViewer.window, 0x100, 'D', 0)
	out, e = renderer.prepare(renderJob{displays.screens, photoSet{path}, normalizedRender(RenderOptions{})}, false)
	if e != nil || !slices.Equal(out, photoSet{path}) {
		t.Fatal("reset did not restore native mirroring", e)
	}
	closePhotoViewer()
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("source was modified")
	}
}

func TestPairChoiceAndLayout(t *testing.T) {
	deskSession(t)
	prior, area := flow, hero
	defer func() { flow, hero = prior, area }()
	flow = flowView{pair: true}
	displays.screens = []monitor{{"left", rect{-1080, 0, 0, 1920}}, {"primary", rect{0, 0, 1920, 1080}}, {"right", rect{1920, 0, 3840, 1080}}}
	desk.offset, desk.selected = 0, 1
	portrait := &catalogRow{Digest: "p", CatalogItem: CatalogItem{Path: "p.jpg", Dominant: "#a18582", AutoTags: []string{"人像"}}}
	scene := &catalogRow{Digest: "s", CatalogItem: CatalogItem{Path: "s.jpg", Dominant: "#a28984", AutoTags: []string{"海边"}}}
	prefs.Favorites = []string{"p.jpg"}
	if aiPairScore(pairHarmony, 1, 2, scene, portrait) < 90 || aiPairScore(pairPortrait, 1, 2, scene, portrait) != 100 || aiPairScore(pairPortrait, 0, 2, nil, scene) != 100 || aiPairScore(pairPortrait, 0, 2, nil, portrait) != 0 {
		t.Fatal("wrong primary orientation")
	}
	if aiPairScore(pairExplore, 1, 2, scene, portrait) != 100 || aiPairScore(pairExplore, 0, 2, nil, portrait) != 0 {
		t.Fatal("favorite placement")
	}
	other := *portrait
	other.Digest = "p2"
	for i := range other.Vector {
		other.Vector[i] = 42
	}
	if aiPairScore(pairSeries, 1, 2, portrait, &other) < 80 || aiPairScore(pairScene, 1, 2, portrait, &other) == 0 || aiPairScore(pairSeries, 1, 2, portrait, portrait) != 0 {
		t.Fatal("same series or duplicate handling")
	}
	for _, ratio := range []int{0, 1, 2} {
		appearance.PanelRatio = ratio
		for _, n := range []int{3, 2} {
			displays.screens = displays.screens[:n]
			panes := flowPanels()
			if panes[0].Left != hero.Left || panes[n-1].Right != hero.Right {
				t.Fatal("outer edges", panes)
			}
			if ratio > 0 && panes[1].Right-panes[1].Left <= panes[0].Right-panes[0].Left {
				t.Fatal("ratio ignored", ratio, panes)
			}
			for i, p := range panes {
				badge := overviewScoreBounds(p)
				if badge.Right > p.Right || badge.Right > 836 && badge.Top < 121 || i > 0 && p.Left-panes[i-1].Right != 6 {
					t.Fatal("overlap", panes)
				}
			}
		}
		displays.screens = displays.screens[:3]
	}
}

func TestHomeControlsOffscreen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, prior, area := mainWindow, flow, hero
	defer func() { mainWindow, flow, hero = old, prior, area }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	h, e := createWindow(0x08000080, "STATIC", "", wsPopup|0x02000000, -18000, -18000, panelW, panelH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	initStyle()
	defer freeStyle()
	defer user.NewProc("DestroyWindow").Call(h)
	buildControls()
	if len(navigation) != 4 || navigation[3][0].items[0].id != idCullHub {
		t.Fatal("navigation groups")
	}
	if _, e := deskCommand(idRailToggle); e != nil || hero.Left != 85 {
		t.Fatal("rail", hero, e)
	}
	if _, e := deskCommand(idFlowPair); e != nil || !flow.pair {
		t.Fatal("pair action", e)
	}
	wall = &playlist{}
	flow.lastMove = time.Now().Add(-5 * time.Second)
	desk.previews[0].pixels = []byte{1}
	hideDeckIfIdle()
	if !flow.hidden {
		t.Fatal("player stays visible")
	}
	flowEvent(0x200, 0, 0)
	if flow.hidden {
		t.Fatal("player failed to reappear")
	}
	if _, e := deskCommand(idRailToggle); e != nil || hero.Left != 201 {
		t.Fatal("rail restoration", e)
	}
	appearance.Minimal = true
	if flowMotion() || glass.visible() {
		t.Fatal("minimal mode effects")
	}
}
