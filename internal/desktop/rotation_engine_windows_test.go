package desktop

import (
	"fmt"
	"path/filepath"
	"photo-rotator/internal/rotation"
	"slices"
	"testing"
)

// Use the real preview, visit, playback.json and restart paths. The wallpaper
// callback deliberately avoids changing the user's actual displays.
func TestRotationTenThousand(t *testing.T) {
	for _, screens := range []int{2, 3} {
		t.Run(fmt.Sprint(screens), func(t *testing.T) {
			dir, _, _ := albumSession(t)
			if screens == 3 {
				displays.screens = append(displays.screens, monitor{"screenC", rect{900, 0, 1800, 300}})
			}
			services = true
			defer func() { services = false }()
			prefs.Rotation = rotation.Default()
			if !rotationEnabled() {
				t.Fatal("rotation disabled")
			}
			wall = &playlist{dirs: activeDirs(), shown: make(photoSet, screens)}
			for i := 0; i < 10000; i++ {
				wall.queue = append(wall.queue, filepath.Join(dir, fmt.Sprintf("%05d.jpg", i)))
			}
			seen := map[string]bool{}
			for step := 0; step < 10000/screens+2; step++ {
				steps := wall.flowSteps(screens)
				if len(steps) != 5 {
					t.Fatalf("step %d: %v", step, steps)
				}
				if step == 1200 {
					checkpoint()
					var s playbackState
					if err := readJSON("playback.json", &s); err != nil {
						t.Fatal(err)
					}
					restoreSession(s)
					if !slices.Equal(wall.pending, steps[0].paths) {
						t.Fatal("preview changed on restart")
					}
				}
				prev := wall.shown
				got, err := wall.visit(false, false, screens, func(photoSet) error { return nil })
				if err != nil || !slices.Equal(steps[0].paths, got) || len(uniquePaths(got)) != screens {
					t.Fatalf("step %d: %v %v", step, err, got)
				}
				wall.commitRotation(prev)
				for _, p := range got {
					if len(seen) == 10000 {
						clear(seen)
					}
					if seen[p] {
						t.Fatalf("repeat before end of cycle after %d: %s", len(seen), p)
					}
					seen[p] = true
				}
			}
		})
	}
}

func TestRotationCommitOnlyOnSuccess(t *testing.T) {
	dir, a, b := albumSession(t)
	services = true
	defer func() { services = false }()
	prefs.Rotation = rotation.Default()
	wall = &playlist{dirs: []string{dir}, queue: []string{a, b}}
	if _, err := wall.visit(false, false, 2, func(photoSet) error { return fmt.Errorf("fail") }); err == nil || len(wall.rounds[0]) != 0 {
		t.Fatal(err, wall.rounds)
	}
	if _, err := wall.visit(false, true, 2, func(photoSet) error { return nil }); err != nil || len(wall.rounds[0]) != 0 {
		t.Fatal(err, wall.rounds)
	}
	setPlaybackAlbum(album{Name: "album", Paths: []string{a}})
	displayPolicy.Devices = map[string]displayRule{"screenB": {Directory: filepath.Dir(b)}}
	wall.deck = nil
	wall.clearPending()
	got, err := wall.visit(false, false, 2, func(photoSet) error { return nil })
	if err != nil || !slices.Equal(got, photoSet{a, b}) {
		t.Fatal(err, got)
	}
	wall.commitRotation(nil)
	if len(wall.rounds[0]) != 1 || len(wall.rounds[2]) != 1 {
		t.Fatal(wall.rounds)
	}
}
