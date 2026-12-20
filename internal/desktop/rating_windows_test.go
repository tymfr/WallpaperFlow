package desktop

import (
	"bytes"
	"context"
	"image/color"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"
)

func ratingFixture(t *testing.T) *localCatalog {
	t.Helper()
	c := reviewFixture(t)
	prior := activePortrait.Swap(nil)
	t.Cleanup(func() { activePortrait.Store(prior) })
	return c
}

func TestRatingLearning(t *testing.T) {
	c := ratingFixture(t)
	protected := localProtection.Swap(true)
	defer localProtection.Store(protected)
	a, b, d := c.rows[c.paths[0]], c.rows[c.paths[1]], c.rows[c.paths[2]]
	a.AutoTags = append(a.AutoTags, "人像")
	d.AutoTags = append(d.AutoTags, "人像")
	src, ok := ratingSource(a.Path)
	if !ok || !src.AI || src.Original < 50 {
		t.Fatal(src)
	}
	initial := *a.AI
	get := func(r *catalogRow) aiCard {
		cards, e := aiQuery(context.Background(), "score", "")
		if e != nil {
			t.Fatal(e)
		}
		for _, x := range cards {
			if x.Item.Path == r.Path {
				return x
			}
		}
		t.Fatal("no result")
		return aiCard{}
	}
	prior := get(d)
	if e := savePhotoRating(a.Path, src, 100, false); e != nil {
		t.Fatal(e)
	}
	if x := get(a); x.Score != 100 || x.Personal != 100 || !x.Rated || *a.AI != initial {
		t.Fatal("lost override or original")
	}
	if x := get(d); x.Personal <= prior.Personal || x.Personal <= get(b).Personal {
		t.Fatal("similar photo did not benefit", prior.Personal, x.Personal)
	}
	raw, e := os.ReadFile(dataPath("taste.json"))
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte(a.Digest)) {
		t.Fatal("plaintext rating")
	}
	tasteStop()
	tasteStart()
	src2, ok := ratingSource(a.Path)
	if !ok || src2.Original != src.Original || src2.Score != 100 {
		t.Fatal("restart", src2)
	}
	if e = savePhotoRating(a.Path, src2, 0, false); e != nil {
		t.Fatal(e)
	}
	if len(tasteCurrent().Ratings) != 1 || get(a).Score != 0 || get(d).Personal >= prior.Personal {
		t.Fatal("replacement feedback did not reverse direction")
	}
	if r, ok := ratingSource(c.rows[c.paths[6]].Path); !ok || r.Score != 0 {
		t.Fatal("same digest missed")
	}
	if e = savePhotoRating(a.Path, src2, 22, true); e != nil {
		t.Fatal(e)
	}
	if get(a).Rated || get(d).Personal != prior.Personal || len(tasteCurrent().Ratings) != 0 {
		t.Fatal("undo")
	}
	if savePhotoRating(b.Path, src, 88, false) == nil || savePhotoRating(a.Path, src, 101, false) == nil {
		t.Fatal("wrong photo or invalid score accepted")
	}
	prefs.Safety = true
	if savePhotoRating(a.Path, src, 77, false) == nil {
		t.Fatal("private mode")
	}
}

func TestRatingWithoutAI(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[2]]
	a.AI, b.AI = nil, nil
	a.Vector[0] = 45
	b.Vector = a.Vector
	b.DHash = a.DHash
	src, ok := ratingSource(a.Path)
	if !ok || src.AI {
		t.Fatal("missing quality score")
	}
	before := albumRank(b, time.Now())
	if err := savePhotoRating(a.Path, src, 100, false); err != nil {
		t.Fatal(err)
	}
	if albumRank(b, time.Now()) <= before {
		t.Fatal("missing visual feedback")
	}
	if err := aiResetProfile(); err != nil {
		t.Fatal(err)
	}
	if _, ok := personalRating(a.Digest); ok || albumRank(b, time.Now()) != before {
		t.Fatal("forgotten score still active")
	}
}

func TestRatingFullscreen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	a := c.rows[c.paths[0]]
	b := c.rows[c.paths[1]]
	prior, sys := flow, systemPhotos
	defer func() { flow = prior; systemPhotos = sys }()
	systemPhotos = nil
	wall = &playlist{shown: photoSet{a.Path, b.Path}}
	desk.selected = 0
	desk.offset = 0
	desk.settings = false
	flow = flowView{pair: true}
	if overviewPhotoAt(point{760, 180}) != b.Path || desk.selected != 1 || overviewPhotoAt(point{110, 80}) != "" {
		t.Fatal("wrong panel")
	}
	if overviewPhotoAt(point{270, 190}) != a.Path {
		t.Fatal("left")
	}
	if e := prepareCatalogViewer(a.Path, rect{-18000, -18000, -17040, -17360}); e != nil {
		t.Fatal(e)
	}
	defer closePhotoViewer()
	h := catViewer.window
	v := &catViewer.rating
	viewerAutoFrame(a.Path)
	if !v.ready || v.source.Digest != a.Digest {
		t.Fatal("viewer rating target")
	}
	wall.shown[0] = b.Path
	key := func(k uintptr) { send(h, 0x100, k, 0) }
	key('9')
	key('6')
	key(13)
	x, ok := personalRating(a.Digest)
	if !ok || x.Score != 96 || v.changed() {
		t.Fatal("rating not saved", x)
	}
	if _, ok = personalRating(b.Digest); ok {
		t.Fatal("rotation changed target")
	}
	if name := os.Getenv("WF_RATING_PREVIEW"); name != "" {
		prior := mainWindow
		mainWindow = h
		defer func() { mainWindow = prior }()
		user.NewProc("ShowWindow").Call(h, 4)
		capturePlayer(t, name, 960, 640)
		mainWindow = prior
	}
	track := v.layout().track
	pack := func(x, y int32) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }
	mid := (track.Bottom + track.Top) / 2
	send(h, 0x201, 1, pack(track.Left, mid))
	send(h, 0x200, 1, pack(track.Right, mid))
	send(h, 0x202, 0, pack(track.Right, mid))
	if v.value != 100 || v.sliding || catViewer.dragging {
		t.Fatal("slider or drag")
	}
	key(0x25)
	if v.value != 99 {
		t.Fatal("step")
	}
	key('R')
	if _, ok = personalRating(a.Digest); ok || v.value != v.source.Original {
		t.Fatal("reset did not restore score")
	}
	key('H')
	if !v.hidden {
		t.Fatal("hide")
	}
	key('H')
	zoom := catViewer.canvas.zoom
	key(32)
	if zoom != catViewer.canvas.zoom {
		t.Fatal("favorite changed zoom")
	}
	if pathIndex(prefs.Favorites, a.Path) < 0 {
		t.Fatal("space did not favorite viewer target")
	}
	catViewer.canvas.reset(catViewer.canvas.w, catViewer.canvas.h)
	key('F')
	if catViewer.canvas.zoom <= 1 {
		t.Fatal("fill toggle")
	}
	key('F')
	if catViewer.canvas.zoom != 1 {
		t.Fatal("fit toggle")
	}
	key('1')
	key('0')
	key('0')
	if v.value != 100 {
		t.Fatal("typing 100")
	}
	confirm := confirmRatingDiscard
	defer func() { confirmRatingDiscard = confirm }()
	calls := 0
	confirmRatingDiscard = func(owner uintptr, prompt string) bool {
		if owner != h || prompt == "" {
			t.Fatal("wrong prompt")
		}
		calls++
		return calls == 4
	}
	key(27)
	send(h, wmClose, 0, 0)
	send(h, 0x203, 1, pack(320, 200))
	if calls != 2 || !v.changed() {
		t.Fatal("double click discarded edits")
	}
	key(27)
	if calls != 3 || catViewer.window != h || !v.changed() {
		t.Fatal("cancel should retain unsaved input", calls)
	}
	exit := v.layout().exit
	send(h, 0x201, 1, pack(exit.Left+4, exit.Top+4))
	if _, ok = personalRating(a.Digest); ok || catViewer.window != 0 {
		t.Fatal("escape saved an edit")
	}
}

func TestCoverWithHeadProtection(t *testing.T) {
	dir := renderTestSetup(t)
	path := renderTestImage(t, dir, "landscape", 360, 240, color.RGBA{200, 90, 130, 255})
	dst := renderSize{480, 270}
	var paths photoSet
	err := renderApply([]monitor{{"wide", rect{0, 0, 480, 270}}}, photoSet{path}, RenderOptions{Mode: "portrait-blur"}, func(_ []monitor, p []string) error { paths = slices.Clone(p); return nil })
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != path {
		t.Fatal("landscape must be passed directly to Windows")
	}
	vertical := renderTestImage(t, dir, "standing", 240, 360, color.RGBA{200, 90, 130, 255})
	err = renderApply([]monitor{{"one", rect{0, 0, 480, 270}}, {"two", rect{480, 0, 960, 270}}}, photoSet{path, vertical}, RenderOptions{Mode: "portrait-blur"}, func(_ []monitor, p []string) error { paths = slices.Clone(p); return nil })
	if err != nil || len(paths) != 2 || paths[0] != path || paths[1] == vertical {
		t.Fatal("incorrect mixed display handling", err)
	}
	if x := renderReadChannel(renderRead(t, paths[1]), 4, 125); x < 100 || x > 165 {
		t.Fatal("no portrait backdrop", x)
	}
	preview := previewPixels(paths[0], 520, 240, true)
	if len(preview.image) == 0 || preview.image[4*(520*120+4)+2] < 185 {
		t.Fatal("second crop added padding")
	}
	faces := []subjectBox{{.3, .01, .13, .25}}
	src := renderSize{360, 240}
	f := frameSubjects(src, dst, subjectAnalysis{faces: faces}, subjectScreens(rect{}, nil))
	if f.from.y != 0 || f.to != dst.box() {
		t.Fatal("did not choose safe cover", f)
	}
	v := catViewport{imageW: 360, imageH: 240}
	v.reset(480, 270)
	v.setFrame(f)
	w, h := v.size()
	if w < 479.99 || h < 269.99 || v.y < -.5 {
		t.Fatal("viewer framing", v)
	}
}

func TestPersonalRatingRecommendationFloor(t *testing.T) {
	c := ratingFixture(t)
	a, copyOfA := c.rows[c.paths[0]], c.rows[c.paths[6]]
	src, ok := ratingSource(a.Path)
	if !ok || src.Digest != copyOfA.Digest {
		t.Fatal("fixture")
	}
	src.Original = 88
	src.Score = 88
	prefs.Recommend = true
	other := c.rows[c.paths[1]].Path
	wall = &playlist{queue: []string{copyOfA.Path, other}, pending: photoSet{a.Path}, future: []photoSet{{other}}, shown: photoSet{other}}
	for _, n := range []int{40, 0, 59, 60, 95} {
		if e := savePhotoRating(a.Path, src, n, false); e != nil {
			t.Fatal(e)
		}
		tasteStop()
		tasteStart()
		want := n >= 60
		for _, mode := range []string{"daily", "like", "explore", "top100", "search", "score"} {
			cards, e := aiQuery(context.Background(), mode, "")
			if e != nil {
				t.Fatal(e)
			}
			got := 0
			for _, card := range cards {
				if card.Item.Path != a.Path && card.Item.Path != copyOfA.Path {
					continue
				}
				got++
				if !card.Rated || card.Score != n || card.Original != 88 || card.Personal != n {
					t.Fatal("personal score mismatch", mode, n, card.Score, card.Original)
				}
			}
			if (got != 0) != (want || mode == "score" || mode == "search") {
				t.Fatal("eligibility", mode, n, got)
			}
		}
		paths := []string{a.Path, copyOfA.Path, other}
		if dailyVisible(a.Path) != want || slices.Contains(aiOrder(paths), a.Path) != want || slices.Contains(dailyPrivateOrder(paths), a.Path) != want {
			t.Fatal("stale recommendation", n)
		}
		if !want && (len(wall.pending) > 0 || len(wall.future) > 0 || slices.Contains(wall.queue, copyOfA.Path) || !allowed(a.Path)) {
			t.Fatal("queue or explicit access")
		}
	}
	if e := savePhotoRating(a.Path, src, 0, true); e != nil || !dailyVisible(a.Path) {
		t.Fatal("reset", e)
	}
}
