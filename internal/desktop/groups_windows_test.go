package desktop

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"photo-rotator/internal/art"
)

func photoLibrary(t *testing.T, n int) settings {
	t.Helper()
	dir := t.TempDir()
	for i := 0; i < n; i++ {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("图片%d.png", i)))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, art.Render(64, 36))
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	return settings{Directories: []string{dir}, Minutes: 5}
}

func TestMonitorGroups(t *testing.T) {
	for _, n := range []int{1, 2, 3, 4, 6} {
		for _, photos := range []int{1, 2, 3, 7} {
			p, err := newPlaylist(photoLibrary(t, photos))
			if err != nil {
				t.Fatal(err)
			}
			show := func(paths photoSet) error { return nil }
			for range 16 {
				expected, err := p.visit(false, true, n, show)
				if err != nil || len(expected) != n || len(uniquePaths(expected)) != min(photos, n) {
					t.Fatalf("monitors=%d photos=%d set=%v err=%v", n, photos, expected, err)
				}
				before := p.shown
				actual, err := p.visit(false, false, n, show)
				if err != nil || !slices.Equal(expected, actual) {
					t.Fatal("preview mismatch", err)
				}
				if len(before) > 0 && !slices.Equal(actual, before) {
					if _, err = p.visit(true, false, n, show); err != nil || !slices.Equal(p.shown, before) {
						t.Fatal("back", err)
					}
					if _, err = p.visit(false, false, n, show); err != nil || !slices.Equal(p.shown, actual) {
						t.Fatal("forward", err)
					}
				}
			}
		}
	}
}

func TestVirtualDesktops(t *testing.T) {
	oldState, oldCurrent, oldWall := displays, current, wall
	defer func() { displays, current, wall = oldState, oldCurrent, oldWall }()
	current = photoLibrary(t, 12)
	a, b := virtualDesktop{"desktopA", 1, 2}, virtualDesktop{"desktopB", 2, 2}
	displays.saved = map[string]*playlist{}
	displays.desktop = a
	displays.screens = make([]monitor, 3)
	wall = &playlist{dirs: current.Directories}
	advance := func() photoSet {
		paths, err := wall.visit(false, false, screenCount(), func(paths photoSet) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return paths
	}
	advance()
	shown := advance()
	original := wall
	if !switchDesktop(b) || wall == original || canGoBack() {
		t.Fatal("wrong desktop state")
	}
	other := advance()
	if len(uniquePaths(append(slices.Clone(shown), other...))) != 6 {
		t.Fatal("duplicate wallpaper on first visit")
	}
	if !switchDesktop(a) || wall != original || !canGoBack() || !slices.Equal(wall.shown, shown) {
		t.Fatal("lost first desktop")
	}
	if !switchDesktop(b) || !slices.Equal(wall.shown, other) {
		t.Fatal("lost second desktop")
	}
	current.SharedDesktops = true
	switchDesktop(a)
	if !slices.Equal(wall.shown, other) {
		t.Fatal("expected shared wallpaper")
	}
	current.Mirror = true
	if screenCount() != 1 {
		t.Fatal("mirror mode")
	}
}

func TestGroupPreview(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		t.Fatal(err)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	defer releaseImage()
	p, err := newPlaylist(photoLibrary(t, 6))
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{2, 3, 4} {
		if err := loadPreviewGroup(p.queue[:n]); err != nil {
			t.Fatal(err)
		}
		if saver.width < 1000 || saver.height < 300 {
			t.Fatal("empty preview")
		}
	}
}
