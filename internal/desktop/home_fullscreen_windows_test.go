package desktop

import (
	"slices"
	"testing"
)

func TestHomeFullscreenSource(t *testing.T) {
	paths, _ := viewerFixture(t)
	a, b, c := paths[0], paths[1], paths[2]
	oldRoot, oldConfig, oldFeeds := labRoot, labConfig, labFeeds
	defer func() { labRoot, labConfig, labFeeds = oldRoot, oldConfig, oldFeeds }()
	displays.screens = []monitor{{id: "left"}, {id: "right"}}
	current.Mirror = false
	labRoot = appBase
	labConfig = wallLabSettings{Bindings: map[string]string{"right": "selected"}}
	labFeeds = map[string]map[string]bool{"selected": {catKey(a): true, catKey(c): true}}
	wall = &playlist{shown: photoSet{b, a}, pending: photoSet{a, c}, queue: []string{b, c, a, c}}
	if got := homeSequence(a, 1); !slices.Equal(got.paths, []string{a, c}) {
		t.Fatalf("unexpected album %v", got.paths)
	}
	if got := homeSequence(b, 0); !slices.Equal(got.paths, []string{b, a, c}) {
		t.Fatalf("unexpected directory %v", got.paths)
	}
	prefs.Excluded = []string{c}
	if got := homeSequence(a, 1); !slices.Equal(got.paths, []string{a}) {
		t.Fatal("excluded photo")
	}
	prefs.Excluded = nil
	prefs.FavoritesOnly = true
	prefs.Favorites = []string{c}
	if got := homeSequence(a, 0); !slices.Equal(got.paths, []string{a, c}) {
		t.Fatal("favorites")
	}
	plan.Safe = true
	if len(homeSequence(a, 1).paths) > 0 {
		t.Fatal("protected")
	}
}

func TestHomeFullscreenNavigation(t *testing.T) {
	paths, area := viewerFixture(t)
	a, b, c := paths[0], paths[1], paths[2]
	wall = &playlist{shown: photoSet{a}, pending: photoSet{b}, queue: []string{c, a, b}}
	initial := slices.Clone(wall.queue)
	s := homeSequence(a, 0)
	s.focus = true
	if err := s.prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	h := catViewer.window
	waitViewerDecoded(t, h)
	for _, step := range []struct {
		key  uintptr
		want string
	}{{0x27, b}, {0x22, c}, {0x27, a}, {0x25, c}} {
		send(h, 0x100, step.key, 0)
		waitViewerDecoded(t, h)
		if !catViewer.sequence.focus || catViewer.rating.path != step.want {
			t.Fatal("wrong photo", step.key)
		}
	}
	send(h, 0x100, vkFullscreen, 1<<30)
	if catViewer.window != h {
		t.Fatal("repeat closed viewer")
	}
	send(h, 0x100, vkFullscreen, 0)
	if catViewer.window != 0 {
		t.Fatal("F11 did not return")
	}
	if !slices.Equal(initial, wall.queue) || wall.shown[0] != a || wall.pending[0] != b || len(wall.history) != 0 {
		t.Fatal("changed playback")
	}
	if err := homeSequence(a, 0).prepare(area, nil); err != nil {
		t.Fatal(err)
	}
	send(catViewer.window, 0x100, 27, 0)
	if catViewer.window != 0 {
		t.Fatal("Esc did not return")
	}
}

func TestHomeFullscreenBeyondPreview(t *testing.T) {
	deskSession(t)
	source := photoLibrary(t, flowQueueSize+20)
	paths, err := scanPhotos(source.Directories[0])
	if err != nil || len(paths) <= flowQueueSize {
		t.Fatal(err)
	}
	wall = &playlist{shown: photoSet{paths[0]}, queue: slices.Clone(paths)}
	s := homeSequence(paths[0], 0)
	clear(wall.queue)
	if !slices.Equal(s.paths, paths) {
		t.Fatal("limited to preview strip or aliased playlist", len(s.paths))
	}
}
