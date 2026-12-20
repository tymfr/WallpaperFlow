package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestScanPhotos(t *testing.T) {
	dir := t.TempDir()
	if _, err := scanPhotos(dir); err == nil {
		t.Fatal("empty directory accepted")
	}
	if err := os.Mkdir(filepath.Join(dir, "子目录"), 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"a.JPG", "b.jpeg", "子目录/风景.Png", "c.bmp", "d.txt"} {
		if err := os.WriteFile(filepath.Join(dir, file), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	photos, err := scanPhotos(dir)
	if err != nil || len(photos) != 4 || !slices.Contains(photos, filepath.Join(dir, "子目录", "风景.Png")) {
		t.Fatalf("unexpected scan: %v, %v", photos, err)
	}
	if _, err := scanPhotos(filepath.Join(dir, "a.JPG")); err == nil {
		t.Fatal("file accepted as directory")
	}
}

func TestShuffle(t *testing.T) {
	files := []string{"a", "b", "c"}
	for range 100 {
		last := files[len(files)-1]
		shuffle(files, last)
		if files[0] == last {
			t.Fatal("repeat at round boundary")
		}
		copyFiles := slices.Clone(files)
		slices.Sort(copyFiles)
		if !slices.Equal(copyFiles, []string{"a", "b", "c"}) {
			t.Fatal(files)
		}
	}
	shuffle(files[:1], files[0])
}

func (p *playlist) moveWallpaper(back bool, show func(string) error) error {
	_, err := p.visit(back, false, 1, func(paths photoSet) error { return show(paths[0]) })
	return err
}
func (p *playlist) previewNext(load func(string) error) (string, error) {
	paths, err := p.visit(false, true, 1, func(paths photoSet) error { return load(paths[0]) })
	if err != nil {
		return "", err
	}
	return paths[0], nil
}

func TestWallpaperHistory(t *testing.T) {
	p := playlist{queue: []string{"A", "B", "C", "D", "E"}}
	show := func(string) error { return nil }
	step := func(back bool, want string) {
		t.Helper()
		if err := p.moveWallpaper(back, show); err != nil || p.last != want {
			t.Fatalf("want %s, got %s (%v)", want, p.last, err)
		}
	}
	for _, s := range []string{"A", "B", "C", "D"} {
		step(false, s)
	}
	step(true, "C")
	step(true, "B")
	step(false, "C")
	step(false, "D")
	if err := p.moveWallpaper(true, func(string) error { return os.ErrPermission }); err == nil || p.last != "D" {
		t.Fatal("failed change moved current photo")
	}
	show = func(path string) error {
		if path == "C" {
			return os.ErrNotExist
		}
		return nil
	}
	step(true, "B")
	step(false, "D")
	step(false, "E")
}

func TestPreviewOrder(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	p := playlist{dirs: []string{dir}, last: filepath.Join(dir, "a.jpg"), shown: photoSet{filepath.Join(dir, "a.jpg")}}
	check := func(path string) error { _, err := os.Stat(path); return err }
	for range 6 {
		previous := p.last
		history := slices.Clone(p.history)
		next, err := p.previewNext(check)
		if err != nil || next == previous {
			t.Fatal(next, previous, err)
		}
		again, err := p.previewNext(check)
		if err != nil || again != next || previous != p.last || !slices.EqualFunc(history, p.history, slices.Equal[photoSet]) {
			t.Fatal("preview advanced the queue")
		}
		if err = p.moveWallpaper(false, check); err != nil || p.last != next {
			t.Fatal(p.last, next, err)
		}
	}
	expected := p.last
	if err := p.moveWallpaper(true, check); err != nil {
		t.Fatal(err)
	}
	if next, err := p.previewNext(check); err != nil || next != expected || len(p.forward) != 1 {
		t.Fatal(next, expected, err)
	}
	p.forward = append(p.forward, photoSet{filepath.Join(dir, "missing.jpg")})
	if next, err := p.previewNext(check); err != nil || next != expected {
		t.Fatal("missing photo not skipped", err)
	}
	if err := p.moveWallpaper(false, check); err != nil || p.last != expected {
		t.Fatal(p.last, err)
	}
}
