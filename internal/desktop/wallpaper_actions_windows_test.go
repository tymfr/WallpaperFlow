package desktop

import (
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func wallpaperFixture(t *testing.T) ([]string, rect) {
	t.Helper()
	paths, area := viewerFixture(t)
	oldFlow, oldMini, photos := flow, mini.active, systemPhotos
	t.Cleanup(func() { flow, mini.active, systemPhotos = oldFlow, oldMini, photos })
	flow, mini.active, systemPhotos = flowView{pair: true}, false, nil
	current.Mirror = false
	desk.selected, desk.offset, desk.settings = 1, 0, false
	wall = &playlist{dirs: current.Directories, shown: photoSet{paths[0], paths[1]}, last: paths[0], queue: slices.Clone(paths), seed: slices.Clone(paths)}
	for i := range 2 {
		desk.previews[i] = deskPreview{file: wallpaperImage(i), protected: true, w: 1, h: 1, pixels: []byte{1, 2, 3, 4}}
	}
	return paths, area
}

func TestWallpaperHomeRecycleSelected(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	left, right, next := paths[0], paths[1], paths[2]
	wall.pending = photoSet{right, left}
	wall.history = []photoSet{{left, right}}
	wall.forward = []photoSet{{right, next}}
	wall.future = []photoSet{{right, left}}
	var applied photoSet
	applyGroup = func(_ []monitor, set []string) error { applied = slices.Clone(set); return nil }
	if err := homePhotoAction(idFlowDelete, func(_ uintptr, msg string) bool {
		if !strings.Contains(msg, right) || strings.Contains(msg, left) {
			t.Fatal("wrong file in prompt", msg)
		}
		return false
	}); err != nil || applied != nil || wall.pending == nil {
		t.Fatal("cancel", err)
	}
	if err := homePhotoAction(idFlowDelete, func(_ uintptr, msg string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(applied, photoSet{left, next}) || !slices.Equal(wall.shown, applied) {
		t.Fatal("wrong display", applied, wall.shown)
	}
	if pathIndex(wall.queue, right) >= 0 || pathIndex(wall.seed, right) >= 0 || len(wall.pending)+len(wall.future)+len(wall.history)+len(wall.forward) != 0 {
		t.Fatal("stale queue")
	}
	if _, err := os.Stat(right); !os.IsNotExist(err) {
		t.Fatal("source not moved", err)
	}
	if _, err := os.Stat(left); err != nil {
		t.Fatal("other photo touched", err)
	}
	b, err := readRecycle()
	if err != nil || len(b.Records) != 1 || b.Records[0].Path != right {
		t.Fatal(err, b)
	}
	if err = b.restore(0, activeDirs()); err != nil {
		t.Fatal(err)
	}
	if digest, e := albumFileHash(right); e != nil || digest != b.Records[0].Digest {
		t.Fatal("restore mismatch", e)
	}
}

func TestWallpaperViewerRecycleAndCancel(t *testing.T) {
	paths, area := wallpaperFixture(t)
	if err := homeSequence(paths[1], 1).prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	img := catViewer.image
	if err := manageWallpaper(h, paths[1], -1, true, func(uintptr, string) bool { return false }); err != nil || catViewer.window != h || catViewer.image != img {
		t.Fatal("cancel dropped original", err)
	}
	if err := manageWallpaper(h, paths[1], -1, true, func(uintptr, string) bool { return true }); err != nil || catViewer.window != 0 {
		t.Fatal("viewer deletion", err)
	}
	if _, err := os.Stat(paths[1]); !os.IsNotExist(err) || wall.shown[0] != paths[0] || wall.shown[1] != paths[2] {
		t.Fatal("current wallpaper not replaced")
	}
}

func TestWallpaperExcludeThroughViewer(t *testing.T) {
	paths, area := wallpaperFixture(t)
	if err := homeSequence(paths[1], 1).prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	for _, a := range viewerTools(catViewer.canvas.w, catViewer.canvas.h, false) {
		if a.action == viewExclude {
			send(h, 0x201, 0, uintptr(a.box.Left+8)|uintptr(a.box.Top+8)<<16)
			break
		}
	}
	if catViewer.window != 0 || pathIndex(prefs.Excluded, paths[1]) < 0 || wall.shown[0] != paths[0] || wall.shown[1] == paths[1] {
		t.Fatal("exclusion did not update selected screen", catViewer.rating.notice)
	}
	var saved preferences
	if e := readJSON("preferences.json", &saved); e != nil || pathIndex(saved.Excluded, paths[1]) < 0 {
		t.Fatal("exclusion not saved", e)
	}
	if _, err := os.Stat(paths[1]); err != nil {
		t.Fatal("original removed", err)
	}
	if err := excludePhoto(paths[1]); err != nil || !allowed(paths[1]) {
		t.Fatal("gallery restore", err)
	}
}

func TestWallpaperDeleteGuards(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	yes := func(uintptr, string) bool { return true }
	target := paths[1]
	reject := func() {
		t.Helper()
		if err := homePhotoAction(idFlowDelete, yes); err == nil {
			t.Fatal("unsafe operation accepted")
		}
		if _, err := os.Stat(target); err != nil {
			t.Fatal(err)
		}
		if wall.shown[1] != target {
			t.Fatal("wallpaper changed")
		}
	}
	prefs.SafeImage = target
	reject()
	prefs.SafeImage = ""
	prefs.Favorites = []string{target}
	reject()
	prefs.Favorites = nil
	wall.locks = map[int]string{1: target}
	reject()
	wall.locks = nil
	displays.saved["other"] = &playlist{shown: photoSet{target}}
	reject()
	delete(displays.saved, "other")
	desk.previews[1].old = []byte{1}
	reject()
	desk.previews[1].old = nil
	if err := homePhotoAction(idFlowDelete, func(uintptr, string) bool { desk.selected = 0; return true }); err == nil {
		t.Fatal("selection changed during confirmation")
	}
	desk.selected = 1
	applyGroup = func([]monitor, []string) error { return errors.New("display offline") }
	reject()
	applyGroup = func([]monitor, []string) error { return nil }
	if err := homePhotoAction(idFlowDelete, func(uintptr, string) bool {
		data := curationBytes(t, target)
		data[0] ^= 1
		if err := os.WriteFile(target, data, 0600); err != nil {
			t.Fatal(err)
		}
		return true
	}); err == nil {
		t.Fatal("changed file accepted")
	}
	if wall.shown[1] != target {
		t.Fatal("changed file applied")
	}
	if b, err := readRecycle(); err != nil || len(b.Records) != 0 {
		t.Fatal("unexpected recycle record", err)
	}
}

func TestWallpaperViewerControls(t *testing.T) {
	before := catViewer.sequence
	defer func() { catViewer.sequence = before }()
	catViewer.sequence = viewerSequence{}
	for _, width := range []int32{960, 1280, 1920, 3840} {
		for _, tools := range [][]viewerTool{viewerTools(width, 720, false), viewerTools(width, 720, true), focusTools(width, 720)} {
			count := map[uintptr]int{}
			var edge int32
			for _, a := range tools {
				count[a.action]++
				if a.box.Left < edge || a.box.Right > width || a.box.Top < 0 || a.box.Bottom > 720 || a.box.Left >= a.box.Right {
					t.Fatal(width, a)
				}
				edge = a.box.Right
			}
			if count[viewExclude] != 1 || count[viewRecycle] != 1 || count[viewMove] != 0 || count[viewCopy] != 0 {
				t.Fatal(count)
			}
		}
	}
}

func TestWallpaperRecycleRollback(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	yes := func(uintptr, string) bool { return true }
	before := slices.Clone(wall.shown)
	var calls []photoSet
	applyGroup = func(_ []monitor, set []string) error { calls = append(calls, slices.Clone(set)); return nil }
	// A file at the reserved folder path prevents the recycle move.
	if err := os.WriteFile(filepath.Join(filepath.Dir(paths[1]), recycleDir), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := homePhotoAction(idFlowDelete, yes); err == nil || len(calls) != 2 || !slices.Equal(calls[1], before) || !slices.Equal(wall.shown, before) {
		t.Fatal("missing rollback", calls, err)
	}
	if _, err := os.Stat(paths[1]); err != nil {
		t.Fatal(err)
	}
}

func TestWallpaperLastAndProtected(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	target := paths[1]
	yes := func(uintptr, string) bool { return true }
	prefs.Excluded = []string{paths[0], paths[2]}
	wall.queue = []string{target}
	wall.seed = []string{target, paths[2]}
	wall.dirs = []string{t.TempDir()}
	if err := homePhotoAction(idFlowDelete, yes); err == nil {
		t.Fatal("last wallpaper moved")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatal(err)
	}
	prefs.Safety = true
	if err := homePhotoAction(idFlowDelete, func(uintptr, string) bool { t.Fatal("private mode"); return true }); err != nil {
		t.Fatal(err)
	}
}

func TestWallpaperHomeExclude(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	defaultRotation()
	prefs.Favorites = []string{paths[1]}
	if err := homePhotoAction(idFlowExclude, func(uintptr, string) bool { return false }); err != nil || len(prefs.Favorites) != 1 || len(prefs.Excluded) > 0 {
		t.Fatal("favorite not preserved", err)
	}
	prefs.Favorites = nil
	if err := command(idFlowExclude); err != nil {
		t.Fatal(err)
	}
	if len(prefs.Excluded) != 1 || prefs.Excluded[0] != paths[1] || wall.shown[0] != paths[0] || wall.shown[1] == paths[1] {
		t.Fatal("wrong exclusion", prefs.Excluded, wall.shown)
	}
}

func TestWallpaperViewerBrowseBeforeDelete(t *testing.T) {
	paths, area := wallpaperFixture(t)
	defaultRotation()
	s := photoSequence(paths, 1)
	s.focus = true
	if err := s.prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	send(h, 0x100, 0x27, 0)
	waitViewerDecoded(t, h)
	if err := manageWallpaper(h, paths[1], -1, true, func(uintptr, string) bool { t.Fatal("stale viewer"); return true }); err == nil {
		t.Fatal("expected stale image rejection")
	}
	if err := manageWallpaper(h, paths[2], -1, true, func(_ uintptr, msg string) bool { return strings.Contains(msg, paths[2]) }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(paths[2]); !os.IsNotExist(err) || !slices.Equal(wall.shown, paths[:2]) {
		t.Fatal("wrong file after viewer navigation", err)
	}
}

func TestWallpaperReplacementWithRotation(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	defaultRotation()
	services = true
	defer func() { services = false }()
	if !rotationEnabled() {
		t.Fatal("rotation disabled")
	}
	set, err := replacementSet(wall, paths[1])
	if err != nil || !slices.Equal(set, photoSet{paths[0], paths[2]}) {
		t.Fatal("rotation picked wrong replacement", set, err)
	}
	if !slices.Equal(wall.queue, paths) || wall.shown[1] != paths[1] {
		t.Fatal("trial changed live playlist")
	}
	wall.shown = photoSet{paths[1]}
	displays.screens = displays.screens[:1]
	wall.queue = []string{paths[1]}
	wall.seed = []string{paths[1]}
	wall.dirs = []string{t.TempDir()}
	if _, err := replacementSet(wall, paths[1]); err == nil {
		t.Fatal("no alternate wallpaper")
	}
}
func TestWallpaperScreenKeys(t *testing.T) {
	for _, id := range []uintptr{deleteLeftID, deleteRightID} {
		t.Run(map[uintptr]string{deleteLeftID: "left", deleteRightID: "right"}[id], func(t *testing.T) {
			paths, _ := wallpaperFixture(t)
			displays.screens[1].bounds.Left = -1920
			displays.screens[0].bounds.Left = 0
			target := 0
			if id == deleteLeftID {
				target = 1
			}
			desk.selected = 1 - target
			mini.active = true
			applyGroup = func(_ []monitor, set []string) error { return nil }
			current.Mirror = true
			if recycleScreen(id) == nil {
				t.Fatal("mirror")
			}
			current.Mirror = false
			prefs.Favorites = []string{paths[target]}
			if recycleScreen(id) == nil {
				t.Fatal("favorite")
			}
			prefs.Favorites = nil
			if err := recycleScreen(id); err != nil {
				t.Fatal(err)
			}
			b, err := readRecycle()
			if err != nil || len(b.Records) != 1 || b.Records[0].Path != paths[target] || wall.shown[1-target] != paths[1-target] {
				t.Fatal(err, b, wall.shown)
			}
			if _, err := os.Stat(paths[target]); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		})
	}
}

// Opt in only on a local two-display desktop. Only temporary fixture files
// may enter the recycle bin. Restore both real wallpapers before cleanup.
func TestWallpaperLiveReadback(t *testing.T) {
	if os.Getenv("WF_TEST_LIVE_WALLPAPER") != "1" {
		t.Skip("changes desktop temporarily")
	}
	paths, _ := wallpaperFixture(t)
	if err := windows.CoInitializeEx(0, 2); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	d, err := connectWallpaper()
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	ms, err := d.monitors()
	if err != nil || len(ms) != 2 {
		t.Fatal(err)
	}
	displays.screens = ms
	var original photoSet
	for _, m := range ms {
		p, e := d.get(m.id)
		if e != nil || p == "" {
			t.Fatal("missing original")
		}
		original = append(original, p)
	}
	defer func() {
		if err := writeGroup(ms, original); err != nil {
			t.Error(err)
		}
	}()
	if err := writeGroup(ms, wall.shown); err != nil {
		t.Fatal(err)
	}
	b := recycleBook{}
	for _, slot := range []int{0, 1} {
		r, e := recycleCandidate(viewerItem(paths[slot]))
		if e != nil {
			t.Fatal(e)
		}
		applyGroup = func([]monitor, []string) error { return nil }
		if recycleWallpaper(&b, r, slot) == nil || len(b.Records) != 0 {
			t.Fatal("stale display accepted")
		}
		if _, e = os.Stat(paths[slot]); e != nil {
			t.Fatal(e)
		}
		applyGroup = writeGroup
		if e = recycleWallpaper(&b, r, slot); e != nil {
			t.Fatal(e)
		}
		if e = verifyDesktopPhoto(slot, paths[slot]); e != nil {
			t.Fatal(e)
		}
		if e = b.restore(0, activeDirs()); e != nil {
			t.Fatal(e)
		}
		b = recycleBook{}
		wall.shown = slices.Clone(paths[:2])
		wall.queue = slices.Clone(paths)
		if e = writeGroup(ms, wall.shown); e != nil {
			t.Fatal(e)
		}
	}
}

func TestHomeSelectedRating(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	left, right := paths[0], paths[1]
	before := photoReview(left)
	if err := rateSelectedPreview(func(uintptr) uintptr { return 2 }); err != nil || photoReview(right).mine != 85 || photoReview(left) != before {
		t.Fatal("selected screen", err, photoReview(right))
	}
	if err := rateSelectedPreview(func(uintptr) uintptr { desk.selected = 0; return 1 }); err == nil || photoReview(right).mine != 85 || photoReview(left) != before {
		t.Fatal("changed screen was rated", err)
	}
	desk.selected = 1
	if err := rateSelectedPreview(func(uintptr) uintptr { wall.shown[1] = paths[2]; return 3 }); err == nil || photoReview(right).mine != 85 {
		t.Fatal("rotation during rating", err)
	}
	wall.shown[1] = right
	if err := rateSelectedPreview(func(uintptr) uintptr { return 5 }); err != nil || photoReview(right).mine != -1 {
		t.Fatal("reset", err)
	}
	desk.previews[1].old = []byte{1, 2, 3, 4}
	blocked := func(uintptr) uintptr { t.Fatal("rating unavailable"); return 0 }
	if err := rateSelectedPreview(blocked); err == nil {
		t.Fatal("transition")
	}
	desk.previews[1].old = nil
	prefs.Safety = true
	if err := rateSelectedPreview(blocked); err != nil {
		t.Fatal(err)
	}
}
