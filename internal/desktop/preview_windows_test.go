package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"photo-rotator/internal/art"
)

func TestNextWallpaperPreview(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	dir := t.TempDir()
	for _, name := range []string{"山.png", "海.png", "云.png"} {
		file, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(file, art.Render(160, 90))
		file.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	oldFolders, oldCurrent := folders, current
	oldWall, oldPaused, oldApply := wall, paused, applyWallpaper
	defer func() {
		closePeek()
		wall, paused, applyWallpaper = oldWall, oldPaused, oldApply
		folders, current = oldFolders, oldCurrent
	}()
	current = settings{Directories: []string{dir}, Minutes: 5}
	folders = current.Directories
	wall = nil
	var changes []string
	applyWallpaper = func(path string) error { changes = append(changes, path); return nil }
	if err := preparePeek(); err != nil {
		t.Fatal(err)
	}
	first := peek.path
	if first == "" || peek.hwnd == 0 || rotating() || wall.last != "" || len(changes) != 0 {
		t.Fatal("preview changed playback")
	}
	if err := preparePeek(); err != nil || peek.path != first {
		t.Fatal("repeated preview changed", err)
	}
	if err := navigate(false); err != nil || wall.last != first || peek.path == first || len(changes) != 1 {
		t.Fatal("preview out of sync", err)
	}
	second := peek.path
	paused = false
	panelProc(0, wmTimer, 1, 0)
	if wall.last != second || peek.path == second || len(changes) != 2 {
		t.Fatal("timer ignored preview")
	}
	paused = true
	if err := navigate(true); err != nil || peek.path != second || wall.last != first {
		t.Fatal("forward preview mismatch", err)
	}
	send(peek.hwnd, 0x100, 27, 0)
	if peek.hwnd != 0 || peek.token != 0 || saver.image != 0 {
		t.Fatal("Escape did not release preview")
	}
	if err := preparePeek(); err != nil || peek.path != second {
		t.Fatal("closing lost preview", err)
	}
}
