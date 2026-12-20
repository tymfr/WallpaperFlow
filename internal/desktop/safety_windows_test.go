package desktop

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func safetyFixture(t *testing.T) (string, string) {
	t.Helper()
	oldBase, oldPrefs, oldDisplay := appBase, prefs, displays
	oldSystem, oldApply := systemSafetyImage, applySafetyGroup
	t.Cleanup(func() {
		appBase, prefs, displays = oldBase, oldPrefs, oldDisplay
		systemSafetyImage, applySafetyGroup = oldSystem, oldApply
	})
	dir := t.TempDir()
	appBase = filepath.Join(dir, "data")
	userPath := filepath.Join(dir, "安全,手选.PNG")
	systemPath := filepath.Join(dir, "系统.png")
	for i, path := range []string{userPath, systemPath} {
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		img := image.NewRGBA(image.Rect(0, 0, 10, 10))
		img.SetRGBA(1, 2, color.RGBA{uint8(i * 50), 10, 128, 255})
		err = png.Encode(f, img)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	systemSafetyImage = func() string { return systemPath }
	prefs = preferences{Safety: true, SafeImage: userPath}
	displays.busy = false
	displays.screens = []monitor{{id: "a"}, {id: "b"}}
	// Tests never fall through to IDesktopWallpaper.
	applySafetyGroup = func([]monitor, []string) error { t.Fatal("unexpected apply"); return nil }
	return userPath, systemPath
}

func TestSafetyValidationAndCache(t *testing.T) {
	userPath, sys := safetyFixture(t)
	for _, path := range []string{"", filepath.Dir(sys), sys + ".txt", sys + "\x00", filepath.Join(appBase, "absent.jpg")} {
		if err := validateSafeImage(path); err == nil {
			t.Fatal("invalid path accepted")
		}
	}
	if err := validateSafeImage(userPath); err != nil {
		t.Fatal(err)
	}
	if path := safePath(); path != userPath {
		t.Fatal("unexpected selected image")
	}
	// Same file length, different content and modification time.
	original, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(userPath, make([]byte, len(original)), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(time.Minute)
	if err = os.Chtimes(userPath, now, now); err != nil {
		t.Fatal(err)
	}
	if err = validateSafeImage(userPath); err == nil {
		t.Fatal("failed to notice corrupt image")
	}
	if path := safePath(); path != sys {
		t.Fatal("corrupt image reached saver")
	}
	if err = os.WriteFile(userPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err = validateSafeImage(userPath); err != nil {
		t.Fatal("failed to notice restored photo", err)
	}
	prefs.Excluded = []string{userPath}
	if path := safePath(); path != sys {
		t.Fatal("excluded image reached saver")
	}
}

func TestSafetyFallbackChain(t *testing.T) {
	userPath, sys := safetyFixture(t)
	neutral := dataPath("safety-neutral.png")
	for success := 1; success <= 4; success++ {
		var calls []string
		rejection := errors.New("desktop rejected file")
		applySafetyGroup = func(screens []monitor, paths []string) error {
			if !displays.busy || len(screens) != 2 || len(paths) != 1 {
				t.Fatal("bad safety application state")
			}
			calls = append(calls, paths[0])
			if len(calls) == success {
				return nil
			}
			return rejection
		}
		err := displaySafety()
		if displays.busy {
			t.Fatal("busy flag leaked")
		}
		if success <= 3 && err != nil {
			t.Fatal(err)
		}
		if success == 4 && !errors.Is(err, rejection) {
			t.Fatal("all attempts failed without error", err)
		}
		if !slices.Equal(calls, []string{userPath, sys, neutral}[:min(success, 3)]) {
			t.Fatal(calls)
		}
	}
	if prefs.SafeImage != userPath {
		t.Fatal("fallback overwrote preference")
	}
	if err := validateSafeImage(neutral); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(userPath); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(sys); err != nil {
		t.Fatal(err)
	}
	if path := safePath(); path != neutral {
		t.Fatal("saver missing fallback")
	}
	f, err := os.Open(neutral)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	want := color.RGBA{19, 51, 64, 255}
	for y := range img.Bounds().Dy() {
		for x := range img.Bounds().Dx() {
			if color.RGBAModel.Convert(img.At(x, y)) != want {
				t.Fatal("non-uniform fallback")
			}
		}
	}
}

func TestSafetyReentryAndMissingFolder(t *testing.T) {
	userPath, sys := safetyFixture(t)
	called := 0
	applySafetyGroup = func(_ []monitor, _ []string) error {
		called++
		if called > 1 {
			t.Fatal("reentered apply")
		}
		if err := displaySafety(); err == nil || !displays.busy {
			t.Fatal("reentry not guarded")
		}
		return nil
	}
	if err := displaySafety(); err != nil || called != 1 || displays.busy {
		t.Fatal("busy state", err)
	}
	prefs.Excluded = []string{userPath, sys}
	appBase = userPath // a regular file blocks neutral output
	if err := displaySafety(); err == nil || called != 1 || displays.busy {
		t.Fatal("expected error when no image could be delivered")
	}
	if path := safePath(); path != "" {
		t.Fatal("unexpected unsafe fallback")
	}
}

func TestSafetyFallbackDoesNotOverwrite(t *testing.T) {
	userPath, sys := safetyFixture(t)
	prefs.Excluded = []string{userPath, sys}
	if err := os.MkdirAll(appBase, 0700); err != nil {
		t.Fatal(err)
	}
	existing := dataPath("safety-neutral.png")
	original, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(existing, original, 0600); err != nil {
		t.Fatal(err)
	}
	got := safePath()
	if got == "" || got == existing || got != safePath() {
		t.Fatal("could not reuse a trusted fallback")
	}
	remaining, err := os.ReadFile(existing)
	if err != nil || !slices.Equal(original, remaining) {
		t.Fatal("unrelated image overwritten")
	}
}
