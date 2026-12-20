package desktop

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func renderTestSetup(t *testing.T) string {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	base := t.TempDir()
	if err := renderInit(base); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(renderStop)
	return base
}
func renderTestImage(t *testing.T, dir, name string, w, h int, c color.RGBA) string {
	t.Helper()
	path := filepath.Join(dir, name+".png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	if err = png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}
func renderRead(t *testing.T, path string) image.Image {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	return img
}
func renderReadChannel(img image.Image, x, y int) int {
	red, _, _, _ := img.At(x, y).RGBA()
	return int(red >> 8)
}

func TestRenderModes(t *testing.T) {
	dir := renderTestSetup(t)
	path := renderTestImage(t, dir, "竖图", 80, 120, color.RGBA{240, 80, 10, 255})
	before, _ := os.ReadFile(path)
	displays := []monitor{{"test", rect{0, 0, 240, 160}}}
	for _, tc := range []struct {
		mode                     string
		brightness, edge, center int
	}{
		{"fit", 100, 0, 240}, {"center", 100, 0, 240}, {"blur", 100, 154, 240}, {"portrait-blur", 100, 154, 240}, {"fill", 100, 240, 240}, {"smart", 100, 154, 240}, {"fill", 50, 120, 120}, {"native", 20, 48, 48},
	} {
		calls := 0
		err := renderApply(displays, photoSet{path}, RenderOptions{Mode: tc.mode, Brightness: tc.brightness}, func(_ []monitor, files []string) error {
			calls++
			if len(files) != 1 || files[0] == path || filepath.Dir(files[0]) != renderer.dir {
				t.Fatalf("incorrect destination %q", files)
			}
			img := renderRead(t, files[0])
			if img.Bounds() != image.Rect(0, 0, 240, 160) {
				t.Fatalf("size %v", img.Bounds())
			}
			edge, center := renderReadChannel(img, 8, 80), renderReadChannel(img, 120, 80)
			if edge < tc.edge-5 || edge > tc.edge+5 || center < tc.center-5 || center > tc.center+5 {
				t.Errorf("%s(%d): edge %d want %d, center %d want %d", tc.mode, tc.brightness, edge, tc.edge, center, tc.center)
			}
			if tc.mode == "center" && renderReadChannel(img, 73, 80) > 20 {
				t.Error("center was scaled")
			}
			if tc.mode == "fit" && renderReadChannel(img, 73, 80) < 220 {
				t.Error("fit was not enlarged")
			}
			return nil
		})
		if err != nil || calls != 1 {
			t.Fatalf("mode %s, calls %d: %v", tc.mode, calls, err)
		}
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("original changed")
	}
}

func TestRenderMirrorAndPreload(t *testing.T) {
	dir := renderTestSetup(t)
	input := renderTestImage(t, dir, "横图", 320, 160, color.RGBA{250, 180, 120, 255})
	screens := []monitor{{"L", rect{-100, 0, 0, 160}}, {"R", rect{0, 0, 320, 180}}}
	paths := photoSet{input}
	opt := RenderOptions{Mode: "fit"}
	renderPreload(screens, paths, opt)
	deadline := time.Now().Add(5 * time.Second)
	for {
		files, _ := filepath.Glob(filepath.Join(renderer.dir, "wall-*.jpg"))
		if len(files) == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("preload timed out at %d", len(files))
		}
		time.Sleep(10 * time.Millisecond)
	}
	var names []string
	record := func(s []monitor, files []string) error {
		names = slices.Clone(files)
		if !slices.Equal(s, screens) || len(files) != 2 {
			t.Fatalf("wrong mapping: %q", files)
		}
		for i, f := range files {
			want := renderDisplay(s[i])
			if renderRead(t, f).Bounds() != image.Rect(0, 0, want.w, want.h) {
				t.Fatal("mirror mismatch")
			}
		}
		return nil
	}
	if err := renderApply(screens, paths, opt, record); err != nil {
		t.Fatal(err)
	}
	first := slices.Clone(names)
	if err := renderApply(screens, paths, opt, record); err != nil || !slices.Equal(first, names) {
		t.Fatal("cache miss", err)
	}
	if err := os.Chtimes(input, time.Now(), time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := renderApply(screens, paths, opt, record); err != nil || slices.Equal(first, names) {
		t.Fatal("stale cache", err)
	}
	for range 32 {
		renderPreload(screens, paths, opt)
	}
	renderStop()
	if renderer != nil {
		t.Fatal("preload worker still present")
	}
}

func TestRenderFadeAndRollback(t *testing.T) {
	dir := renderTestSetup(t)
	a := renderTestImage(t, dir, "before", 120, 80, color.RGBA{10, 10, 10, 255})
	b := renderTestImage(t, dir, "after", 120, 80, color.RGBA{240, 240, 240, 255})
	fixed := renderTestImage(t, dir, "locked", 120, 80, color.RGBA{60, 60, 60, 255})
	screens := []monitor{{"L", rect{-120, 0, 0, 80}}, {"R", rect{0, 0, 120, 80}}}
	var levels []int
	var transient []string
	apply := func(_ []monitor, paths []string) error {
		if paths[0] != fixed {
			t.Fatal("unchanged monitor modified")
		}
		if paths[1] != a && paths[1] != b {
			transient = append(transient, paths[1])
		}
		levels = append(levels, renderReadChannel(renderRead(t, paths[1]), 60, 40))
		return nil
	}
	opt := RenderOptions{Mode: "native", Fade: true}
	if err := renderApply(screens, photoSet{fixed, a}, opt, apply); err != nil {
		t.Fatal(err)
	}
	renderPreload(screens, photoSet{fixed, b}, opt)
	var staged string
	deadline := time.Now().Add(5 * time.Second)
	for staged == "" && time.Now().Before(deadline) {
		renderer.fadeMu.Lock()
		if len(renderer.staged.frames) > 0 {
			staged = renderer.staged.frames[0][1]
		}
		renderer.fadeMu.Unlock()
		if staged == "" {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if staged == "" {
		t.Fatal("transition did not preload")
	}
	if err := renderApply(screens, photoSet{fixed, b}, opt, apply); err != nil {
		t.Fatal(err)
	}
	if len(transient) == 0 || transient[0] != staged {
		t.Fatal("transition was recomputed")
	}
	if len(levels) != 6 || !slices.IsSorted(levels) || levels[0] != 10 || levels[len(levels)-1] != 240 {
		t.Fatal("non-monotonic fade", levels)
	}
	for _, f := range transient {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Fatal("frame leaked")
		}
	}
	var last string
	reject := func(_ []monitor, paths []string) error {
		last = paths[1]
		if last == a {
			return os.ErrPermission
		}
		return nil
	}
	err := renderApply(screens, photoSet{fixed, a}, opt, reject)
	if !errors.Is(err, os.ErrPermission) || last != b {
		t.Fatal("failed rollback", err, last)
	}
	for _, f := range []string{a, b, fixed} {
		if _, err := os.Stat(f); err != nil {
			t.Fatal("source removed", err)
		}
	}
}

func TestRenderEXIF(t *testing.T) {
	dir := renderTestSetup(t)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 96, 64)), nil); err != nil {
		t.Fatal(err)
	}
	// Little-endian APP1 with just IFD0 Orientation=6 (rotate clockwise).
	tag := []byte{0xff, 0xe1, 0, 34, 'E', 'x', 'i', 'f', 0, 0, 'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 6, 0, 0, 0, 0, 0, 0, 0}
	data := append([]byte{0xff, 0xd8}, tag...)
	data = append(data, buf.Bytes()[2:]...)
	path := filepath.Join(dir, "rotated.jpg")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	img, err := renderOpen(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer img.close()
	if img.size != (renderSize{64, 96}) {
		t.Fatal("orientation lost", img.size)
	}
	thumb, w, h, err := catThumbnail(path)
	if err != nil || w != 64 || h != 96 || thumb.Bounds().Dy() <= thumb.Bounds().Dx() {
		t.Fatal("thumbnail EXIF orientation", w, h, err)
	}
	q := curationRequest{screens: []renderSize{{64, 96}}, rule: curationRules[1]}
	if pass, err := q.qualifies(path, &curationStats{}); !pass || err != nil {
		t.Fatal("curation ignored EXIF orientation", err)
	}
	other := renderTestImage(t, dir, "horizontal", 96, 64, color.RGBA{128, 128, 128, 255})
	ranked := renderOrder([]string{other, path}, nil, []monitor{{"t", rect{0, 0, 64, 96}}})
	if ranked[0] != path {
		t.Fatal("thumbnail orientation ignored")
	}
}

func TestRenderErrors(t *testing.T) {
	dir := renderTestSetup(t)
	bad := filepath.Join(dir, "unreadable.jpg")
	if err := os.WriteFile(bad, []byte("invalid image"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{bad, filepath.Join(dir, "absent.jpg")} {
		err := renderApply(nil, photoSet{path}, RenderOptions{Mode: "fit"}, func(_ []monitor, _ []string) error { t.Fatal("applied invalid image"); return nil })
		if err == nil {
			t.Fatal("invalid file reported success")
		}
	}
}

func TestRenderPrune(t *testing.T) {
	renderTestSetup(t)
	path := func(i int) string { return filepath.Join(renderer.dir, fmt.Sprintf("wall-%032x.jpg", i)) }
	for i := 0; i < 108; i++ {
		if err := os.WriteFile(path(i), []byte{1}, 0600); err != nil {
			t.Fatal(err)
		}
		stamp := time.Now().Add(-time.Duration(i) * time.Hour)
		if i > 100 {
			stamp = stamp.Add(-31 * 24 * time.Hour)
		}
		if err := os.Chtimes(path(i), stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	foreign := renderTestImage(t, renderer.dir, "wall-not-a-cache-item", 1, 1, color.RGBA{})
	for _, name := range []string{"fade-12345678.jpg", "building-5465728.tmp", "fade-pic.jpg"} {
		path := filepath.Join(renderer.dir, name)
		if err := os.WriteFile(path, []byte{1}, 0600); err != nil {
			t.Fatal(err)
		}
		old := time.Now().Add(-25 * time.Hour)
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	renderer.prune(photoSet{path(107)})
	for _, file := range []string{path(0), path(95), path(107), foreign, filepath.Join(renderer.dir, "fade-pic.jpg")} {
		if _, err := os.Stat(file); err != nil {
			t.Fatal("active, recent or unrelated file was removed", err)
		}
	}
	for _, file := range []string{path(96), path(102), filepath.Join(renderer.dir, "fade-12345678.jpg"), filepath.Join(renderer.dir, "building-5465728.tmp")} {
		if _, err := os.Stat(file); !os.IsNotExist(err) {
			t.Fatal("expired image kept")
		}
	}
}

func TestRenderLocalLibrary(t *testing.T) {
	if os.Getenv("PHOTO_ROTATOR_CHECK") != "1" {
		t.Skip("opt-in isolated rendering check")
	}
	renderTestSetup(t)
	files, err := scanPhotos(defaultDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 3 {
		t.Skip("3 images required")
	}
	screens := []monitor{{"desktop", rect{0, 0, 1920, 1080}}, {"portrait", rect{0, 0, 1080, 1920}}, {"ultrawide", rect{0, 0, 3440, 1440}}}
	start := time.Now()
	ranked := renderOrder(files, nil, screens)
	t.Logf("ranked %d images with bounded metadata reads in %v", len(files), time.Since(start))
	generated := func(monitors []monitor, paths []string) error {
		if len(paths) != 3 {
			t.Fatal("wrong group count")
		}
		for i, path := range paths {
			if filepath.Dir(path) != renderer.dir {
				t.Fatal("unexpected destination")
			}
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			dims, err := jpeg.DecodeConfig(file)
			file.Close()
			if err != nil {
				return err
			}
			if renderDisplay(monitors[i]) != (renderSize{dims.Width, dims.Height}) {
				t.Fatal("wrong dimensions", i)
			}
		}
		return nil
	}
	opts := RenderOptions{Mode: "smart"}
	for _, kind := range []string{"cold", "warm"} {
		start = time.Now()
		if err = renderApply(screens, ranked[:3], opts, generated); err != nil {
			t.Fatal(err)
		}
		t.Logf("three simulated displays (%s) %v", kind, time.Since(start))
	}
}
