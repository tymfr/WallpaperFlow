package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

var defaultDir = initialDirectory()

const examplePictures = "D:\\Pictures\\Wallpapers"

func TestSettings(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s, err := readSettings()
	if err != nil || !reflect.DeepEqual(s.Directories, []string{initialDirectory()}) || s.Minutes != 5 {
		t.Fatal(s, err)
	}
	for _, minutes := range []int{-1, 0, 1441} {
		s.Minutes = minutes
		if s.save() == nil {
			t.Fatal(minutes)
		}
	}
	for _, minutes := range []int{1, 1440} {
		s.Minutes = minutes
		if err := s.save(); err != nil {
			t.Fatal(err)
		}
		if got, err := readSettings(); err != nil || !reflect.DeepEqual(got, s) {
			t.Fatal(got, err)
		}
	}
}

func TestSaverArgsAndLayout(t *testing.T) {
	if mode, _ := parseMode(nil); mode != "launch" {
		t.Fatal(mode)
	}
	if mode, _ := parseMode([]string{"--startup"}); mode != "startup" {
		t.Fatal(mode)
	}
	for _, arg := range [][]string{{"/p", "1234"}, {"/P:1234"}, {"-p", "0x4d2"}} {
		if mode, parent := parseMode(arg); mode != "preview" || parent != 1234 {
			t.Fatal(mode, parent)
		}
	}
	if mode, _ := parseMode([]string{"/S"}); mode != "screen" {
		t.Fatal(mode)
	}
	if mode, _ := parseMode([]string{"/c:55"}); mode != "settings" {
		t.Fatal(mode)
	}
	if x, y, w, h := fit(1920, 1080, 1000, 2000); x != 690 || y != 0 || w != 540 || h != 1080 {
		t.Fatal(x, y, w, h)
	}
	if x, y, w, h := fit(100, 100, 200, 100); x != 0 || y != 25 || w != 100 || h != 50 {
		t.Fatal(x, y, w, h)
	}
}

func TestMultiFolderUpgrade(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	path, err := configPath()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	sub := filepath.Join(root, "子目录")
	other := t.TempDir()
	if err = os.Mkdir(sub, 0755); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{root, sub, other} {
		if err = os.WriteFile(filepath.Join(dir, "风景.jpg"), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	old := fmt.Sprintf(`{"Directory":%q,"Minutes":7}`, root)
	if err = os.WriteFile(path, []byte(old), 0644); err != nil {
		t.Fatal(err)
	}
	s, err := readSettings()
	if err != nil || !reflect.DeepEqual(s, settings{Directories: []string{root}, Minutes: 7}) {
		t.Fatal(s, err)
	}
	s.Directories = append(s.Directories, sub, other, filepath.Join(root, "离线"))
	if err = s.save(); err != nil {
		t.Fatal(err)
	}
	got, err := readSettings()
	if err != nil || !reflect.DeepEqual(got, s) {
		t.Fatal(got, err)
	}
	p, err := newPlaylist(got)
	if err != nil || len(p.queue) != 3 {
		t.Fatal(p, err)
	}
	if _, err = newPlaylist(settings{Directories: nil, Minutes: 5}); err == nil {
		t.Fatal("accepted no directories")
	}
}

func TestWindowIcons(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	if os.Getenv("PHOTO_ROTATOR_CHECK_ICONS") != "" {
		name := os.Getenv("WALLPAPERFLOW_CHECK_EXE")
		if name == "" {
			name = fixturePath("PhotoRotator.exe")
		}
		path, err := filepath.Abs(name)
		if err != nil {
			t.Fatal(err)
		}
		// Read the finished binary as a resource file without starting a second rotator.
		module, _, err := kernel.NewProc("LoadLibraryExW").Call(uintptr(unsafe.Pointer(wide(path))), 0, 2)
		if module == 0 {
			t.Fatal(err)
		}
		previous := instance
		instance = module
		defer func() {
			instance = previous
			kernel.NewProc("FreeLibrary").Call(module)
		}()
	}
	hwnd, err := createWindow(0, "STATIC", "", wsPopup, 0, 0, 100, 100, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(hwnd)
	small := setWindowIcons(hwnd)
	const wmGetIcon = 0x7f
	if small == 0 || send(hwnd, wmGetIcon, 0, 0) != small || send(hwnd, wmGetIcon, 1, 0) == 0 {
		t.Fatal("missing window or taskbar icon")
	}
	if os.Getenv("PHOTO_ROTATOR_CHECK_ICONS") != "" {
		fallback, _, _ := user.NewProc("LoadIconW").Call(0, 32512)
		big := send(hwnd, wmGetIcon, 1, 0)
		if small == fallback || big == fallback || small == big {
			t.Fatal("expected distinct application icons in both sizes")
		}
	}
}

func TestWallpaperControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	dir := t.TempDir()
	for _, name := range []string{"一.jpg", "二.jpg"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0644); err != nil {
			t.Fatal(err)
		}
	}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	var err error
	mainWindow, err = createWindow(0, "STATIC", "", wsPopup, 0, 0, 550, 320, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { user.NewProc("DestroyWindow").Call(mainWindow); mainWindow = 0 }()
	folders = []string{dir}
	timeEdit = control("EDIT", "5", 0, 0, 0, 80, 25, 0)
	startBtn = control("BUTTON", "", 0, 0, 0, 120, 25, idStart)
	prevBtn = control("BUTTON", "", 0, 0, 0, 120, 25, idPrev)
	nextBtn = control("BUTTON", "", 0, 0, 0, 120, 25, idNext)
	var paths []string
	applyWallpaper = func(path string) error { paths = append(paths, path); return nil }
	defer func() { applyWallpaper = setWallpaper; wall = nil; paused = false }()
	prevEnabled := func() bool {
		enabled, _, _ := user.NewProc("IsWindowEnabled").Call(prevBtn)
		return enabled != 0
	}
	if err := command(idStart); err != nil {
		t.Fatal(err)
	}
	if prevEnabled() {
		t.Fatal("previous enabled on first photo")
	}
	panelProc(mainWindow, wmTimer, 1, 0)
	if len(paths) != 2 || paths[0] == paths[1] || !prevEnabled() {
		t.Fatal(paths)
	}
	if err := command(idPrev); err != nil || len(paths) != 3 || paths[2] != paths[0] || prevEnabled() {
		t.Fatal(paths, err)
	}
	if err := command(idNext); err != nil || len(paths) != 4 || paths[3] != paths[1] {
		t.Fatal(paths, err)
	}
	if err := command(idNext); err != nil || len(paths) != 5 || paths[3] == paths[4] {
		t.Fatal(paths, err)
	}
	if err := command(idStart); err != nil {
		t.Fatal(err)
	}
	panelProc(mainWindow, wmTimer, 1, 0)
	if rotating() || len(paths) != 5 {
		t.Fatal(paths)
	}
	if err := command(idPrev); err != nil || rotating() || len(paths) != 6 || paths[5] != paths[3] {
		t.Fatal(paths, err)
	}
	if err := command(idStart); err != nil || !rotating() || len(paths) != 6 {
		t.Fatal(paths, err)
	}
	panelProc(mainWindow, wmTimer, 1, 0)
	if len(paths) != 7 || paths[6] != paths[4] {
		t.Fatal(paths)
	}
	folders = []string{t.TempDir()}
	if err := os.WriteFile(filepath.Join(folders[0], "新.jpg"), nil, 0644); err != nil {
		t.Fatal(err)
	}
	if err := command(idSave); err != nil || prevEnabled() {
		t.Fatal("history survived folder change", err)
	}
	if err := command(idNext); err != nil || prevEnabled() || filepath.Dir(wall.last) != folders[0] {
		t.Fatal(wall, err)
	}
}

func TestLocalPhotos(t *testing.T) {
	if os.Getenv("PHOTO_ROTATOR_CHECK") == "" {
		t.Skip("opt-in check of local photo folder")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	files, err := scanPhotos(defaultDir)
	if err != nil {
		t.Fatal(err)
	}
	token, err := initGraphics()
	if err != nil {
		t.Fatal(err)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	defer releaseImage()
	dc, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, dc)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, 480, 270)
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	for i, path := range files {
		if err := loadImage(path); err != nil {
			t.Errorf("photo %d: %v", i, err)
			continue
		}
		if i%50 == 0 || i == len(files)-1 {
			if err := drawPhoto(mem, 480, 270); err != nil {
				t.Errorf("render %d: %v", i, err)
			}
		}
	}
	t.Logf("Loaded %d photos; rendered a sample offscreen", len(files))
}

func TestPreviewWindow(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	if os.Getenv("PHOTO_ROTATOR_CHECK") == "" {
		t.Skip("opt-in check of local photo folder")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	parent, err := createWindow(0, "STATIC", "", wsPopup, 0, 0, 320, 200, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(parent)
	tid, _, _ := kernel.NewProc("GetCurrentThreadId").Call()
	result := make(chan error, 1)
	go func() {
		for range 300 {
			time.Sleep(50 * time.Millisecond)
			hwnd, _, _ := user.NewProc("FindWindowExW").Call(parent, 0, uintptr(unsafe.Pointer(wide(saverClass))), 0)
			if hwnd == 0 {
				continue
			}
			user.NewProc("PostMessageW").Call(hwnd, wmTimer, 1, 0)
			user.NewProc("PostMessageW").Call(hwnd, wmClose, 0, 0)
			result <- nil
			return
		}
		user.NewProc("PostThreadMessageW").Call(tid, 0x12, 0, 0)
		result <- fmt.Errorf("preview did not start")
	}()
	_ = syscall.NewCallback(addMonitor)
	// The timer consumes exactly two files from a fixed test folder, even
	// while the live collection is receiving new downloads.
	source := photoLibrary(t, 4)
	runSaver(source, parent)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	files, err := scanPhotos(source.Directories[0])
	if err != nil || saver.photos == nil || len(saver.photos.queue) != len(files)-2 {
		t.Fatal("preview timer failed", err)
	}
}
