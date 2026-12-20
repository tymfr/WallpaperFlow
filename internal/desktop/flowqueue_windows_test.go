package desktop

import (
	"errors"
	"os"
	"slices"
	"testing"
)

func flowFixture(t *testing.T) []string {
	t.Helper()
	isolatedSession(t)
	selected, policy, albumState := desk.selected, displayPolicy, playbackAlbum
	t.Cleanup(func() { desk.selected, displayPolicy, playbackAlbum = selected, policy, albumState })
	desk.selected, displayPolicy = 0, displayBook{}
	albumPlaybackStop()
	files, err := collectPhotos(current.Directories)
	if err != nil {
		t.Fatal(err)
	}
	wall = &playlist{dirs: current.Directories, shown: files[:2], last: files[0], queue: slices.Clone(files[2:])}
	return files
}

func TestFlowQueuePreviewAndPlayback(t *testing.T) {
	files := flowFixture(t)
	for round := range 3 {
		left := flowUpcoming()
		desk.selected = 1
		right := flowUpcoming()
		if len(left) != 5 || len(right) != 5 || !slices.Equal(right, flowUpcoming()) {
			t.Fatal("unstable queue", left, right)
		}
		for i := range left {
			want := photoSet{left[i], right[i]}
			if left[i] == right[i] || (round == 0 && !slices.Equal(want, files[2+i*2:4+i*2])) {
				t.Fatal("bad reservation", want)
			}
			before := wall.shown
			peek, err := wall.visit(false, true, 2, func(photoSet) error { return nil })
			if err != nil || !slices.Equal(peek, want) || !slices.Equal(wall.shown, before) {
				t.Fatal("preview advanced or differed", peek, want, err)
			}
			if err := navigate(false); err != nil || !slices.Equal(wall.shown, want) {
				t.Fatal("playback disagreed", wall.shown, want, err)
			}
			if !slices.Equal(flowUpcoming()[:4-i], right[i+1:]) {
				t.Fatal("a later thumbnail changed before playback")
			}
		}
		desk.selected = 0
	}
}

func TestFlowJumpHistoryAndFailure(t *testing.T) {
	files := flowFixture(t)
	paused = true
	queue := flowUpcoming()
	applyGroup = func([]monitor, []string) error { return os.ErrPermission }
	if err := flowJump(3); !errors.Is(err, os.ErrPermission) || !slices.Equal(queue, flowUpcoming()) ||
		len(wall.history) != 0 || !slices.Equal(wall.shown, files[:2]) {
		t.Fatal("failed apply consumed a group", err)
	}
	var applied []photoSet
	applyGroup = func(_ []monitor, paths []string) error {
		applied = append(applied, paths)
		return nil
	}
	if flowJump(-1) == nil || flowJump(5) == nil || len(applied) != 0 {
		t.Fatal("invalid jump applied")
	}
	if err := flowJump(3); err != nil || len(applied) != 1 || !slices.Equal(applied[0], files[8:10]) ||
		!paused || len(wall.history) != 1 || flowUpcoming()[0] != queue[4] {
		t.Fatal("jump played intermediate groups or changed pause state", applied, err)
	}
	if err := navigate(true); err != nil || !slices.Equal(wall.shown, files[:2]) || !slices.Equal(flowUpcoming()[:2], queue[3:]) {
		t.Fatal("unexpected forward queue", err, flowUpcoming())
	}
	if err := flowJump(1); err != nil || !slices.Equal(wall.shown, files[10:]) || len(wall.forward) != 0 || len(wall.history) != 1 {
		t.Fatal("jump across forward and reserved groups", err)
	}
}

func TestFlowQueueLocksFiltersAndPrivacy(t *testing.T) {
	files := flowFixture(t)
	flowUpcoming()
	if err := wall.lock(0); err != nil {
		t.Fatal(err)
	}
	if flowUpcoming() != nil || flowJump(0) == nil {
		t.Fatal("locked screen was interactive")
	}
	desk.selected = 1
	queue := flowUpcoming()
	if err := flowJump(2); err != nil || !slices.Equal(wall.shown, photoSet{files[0], queue[2]}) {
		t.Fatal("jump changed pinned screen", wall.shown, err)
	}
	prior := flowUpcoming()
	removed := prior[3]
	prefs.Excluded = []string{removed}
	wall.prune()
	if slices.Contains(flowUpcoming(), removed) || !slices.Equal(flowUpcoming()[:3], prior[:3]) {
		t.Fatal("excluded image retained")
	}
	before := flowUpcoming()
	plan.Safe = true
	if flowUpcoming() != nil || flowJump(0) == nil {
		t.Fatal("private queue exposed")
	}
	plan.Safe = false
	if !slices.Equal(flowUpcoming(), before) {
		t.Fatal("privacy toggle lost queue")
	}
}

func TestFlowQueueSkipsForwardDuplicatesAfterLock(t *testing.T) {
	files := flowFixture(t)
	if err := wall.lock(1); err != nil {
		t.Fatal(err)
	}
	wall.forward = []photoSet{{files[3], files[4]}, {files[0], files[2]}}
	queue := flowUpcoming()
	if len(queue) != 5 || queue[0] != files[3] || queue[1] == queue[0] {
		t.Fatal("locked duplicate appeared in queue", queue)
	}
	if err := flowJump(0); err != nil || len(wall.forward) != 0 ||
		!slices.Equal(wall.shown, photoSet{files[3], files[1]}) || !slices.Equal(flowUpcoming()[:4], queue[1:]) {
		t.Fatal("unexpected group after skipping locked duplicate", wall.shown, err)
	}
}

func TestFlowQueueRestorationAndAlbumChange(t *testing.T) {
	files := flowFixture(t)
	first := flowUpcoming()
	switchDesktop(virtualDesktop{"deskB", 2, 2})
	if err := navigate(false); err != nil {
		t.Fatal(err)
	}
	second := flowUpcoming()
	if err := atomicJSON(dataPath("playback.json"), stateSnapshot()); err != nil {
		t.Fatal(err)
	}
	var state playbackState
	if err := readJSON("playback.json", &state); err != nil {
		t.Fatal(err)
	}
	restoreSession(state)
	if !slices.Equal(flowUpcoming(), second) {
		t.Fatal("active queue lost")
	}
	switchDesktop(virtualDesktop{"deskA", 1, 2})
	if !slices.Equal(flowUpcoming(), first) {
		t.Fatal("saved desktop queue lost")
	}
	if err := albumPlaylistChanged(album{Name: "新相册", Paths: files[:4]}, false); err != nil {
		t.Fatal(err)
	}
	for _, path := range flowUpcoming() {
		if !slices.Contains(files[:4], path) {
			t.Fatal("old album leaked", path)
		}
	}
	plan.Mirror = true
	resetGroups()
	desk.selected = 1
	if err := navigate(false); err != nil {
		t.Fatal(err)
	}
	queue := flowUpcoming()
	if len(queue) != 5 || flowJump(4) != nil || len(wall.shown) != 1 || queue[4] != wall.shown[0] {
		t.Fatal("mirror queue mismatch", queue, wall.shown)
	}
}
