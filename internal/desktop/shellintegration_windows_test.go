package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"unsafe"
)

func TestExplorerArguments(t *testing.T) {
	old := shellWallpaperPath
	defer func() { shellWallpaperPath = old }()
	if handled, err := shellWallpaperArgs([]string{"--startup"}); handled || err != nil {
		t.Fatal("intercepted normal mode")
	}
	valid := filepath.Join(photoLibrary(t, 1).Directories[0], "图片0.png")
	if handled, err := shellWallpaperArgs([]string{"--wallpaper", valid}); !handled || err != nil || shellWallpaperPath != valid {
		t.Fatal(shellWallpaperPath, err)
	}
	for _, args := range [][]string{
		{"--wallpaper"}, {"--wallpaper", valid, "--startup"}, {"--wallpaper", "x.jpg"}, {"--wallpaper", "\\\\server\\path\\a.jpg"},
		{"--wallpaper", "\\\\?\\C:\\device.png"}, {"--wallpaper", valid + ":stream.jpg"}, {"--wallpaper", valid + "\x00.jpg"},
		{"--wallpaper", valid + ".exe"}, {"--wallpaper", valid + "\" & calc.exe"},
	} {
		if handled, err := shellWallpaperArgs(args); !handled || err == nil || shellWallpaperPath != "" {
			t.Error(args, handled, err)
		}
	}
}

func TestExplorerMessage(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	paused = true
	dir := current.Directories[0]
	left, right := filepath.Join(dir, "图片1.png"), filepath.Join(dir, "图片2.png")
	wall = &playlist{dirs: current.Directories, shown: photoSet{left, right}, locks: map[int]string{}}
	var applied []string
	applyGroup = func(_ []monitor, p []string) error { applied = slices.Clone(p); return nil }
	const cls = "WallpaperFlowExplorerTest"
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	if err := register(cls, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmShellWallpaper {
			return receiveShellWallpaper(l)
		}
		result, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return result
	}, 0); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0, cls, title, wsPopup, -18000, -18000, 80, 50, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	other := filepath.Join(photoLibrary(t, 1).Directories[0], "图片0.png")
	if err = sendShellWallpaper(h, other); err != nil || !slices.Equal(applied, []string{other, right}) || !slices.Equal(wall.dirs, current.Directories) {
		t.Fatal(err, applied, wall.dirs)
	}
	if err = sendShellWallpaper(h, left); err != nil || !slices.Equal(applied, []string{left, right}) {
		t.Fatal(err, applied)
	}
	applied = nil
	prefs.Safety = true
	if err = sendShellWallpaper(h, other); err == nil {
		t.Fatal("safety bypassed")
	}
	prefs.Safety = false
	wall.locks[0] = left
	if err = sendShellWallpaper(h, other); err == nil {
		t.Fatal("lock bypassed")
	}
	delete(wall.locks, 0)
	bad := filepath.Join(dir, "invalid.png")
	if err = os.WriteFile(bad, []byte("invalid image"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = sendShellWallpaper(h, bad); err == nil {
		t.Fatal("corrupt input accepted")
	}
	units := []uint16{1, 0, 2, 0}
	for _, packet := range []shellCopyData{{shellProtocol, 8, &units[0]}, {0, 8, &units[0]}, {shellProtocol, 9, &units[0]}, {shellProtocol, 0, nil}} {
		if receiveShellWallpaper(uintptr(unsafe.Pointer(&packet))) != 0 {
			t.Fatal("malformed message accepted")
		}
	}
	if len(applied) != 0 {
		t.Fatal("unexpected wallpaper change", applied)
	}
}
