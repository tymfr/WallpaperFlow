package desktop

import (
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// Opt-in release artwork uses a real catalog over procedurally generated
// landscapes. Keep the fixture independent from the user's gallery.
func TestGallery7ReleaseCapture(t *testing.T) {
	dest := os.Getenv("PHOTO_ROTATOR_GALLERY7_ART")
	if dest == "" {
		t.Skip("release screenshot")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	old, oldApp, oldDark, oldMain := gallery, appearance, darkUI, mainWindow
	defer func() { gallery, appearance, darkUI, mainWindow = old, oldApp, oldDark, oldMain }()
	dir := t.TempDir()
	names := []string{"碧湖晨光", "霞映群山", "云间", "月落山谷", "山色入春", "暮色渐浓", "湖边日出", "晚霞", "北境", "星河", "一抹新绿", "远山如黛", "晨雾", "夕照", "蓝调时刻", "清宵"}
	var paths []string
	for i, name := range names {
		p := filepath.Join(dir, name+".png")
		paths = append(paths, p)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		w, h := 640, []int{360, 530, 420, 360, 470, 350, 390, 540}[i%8]
		err = png.Encode(f, sampleScenery(w, h, i))
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	current.Directories = []string{dir}
	if err := catalogStart(t.TempDir(), current.Directories); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catTestWait(t, 10, func(items []CatalogItem) bool {
		if len(items) != len(paths) {
			return false
		}
		for _, item := range items {
			if item.Thumb == "" {
				return false
			}
		}
		return true
	})
	catalogReady = true
	prefs.Favorites = []string{paths[0], paths[1], paths[4], paths[8]}
	wall = &playlist{shown: photoSet{paths[0], paths[1]}}
	appearance = appearanceSettings{Theme: 2}
	updateTheme()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowGallery7Art"
	if err := register(cls, galleryProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	const w, h = 1250, 775
	hwnd, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, w, h, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(hwnd)
	setupGallery(hwnd)
	setSelection(gallery.filter, 2)
	galleryReload(true)
	if err := catalogTags(gallery.tiles[0].item.Path, []string{"风景", "群山", "插画"}); err != nil {
		t.Fatal(err)
	}
	galleryReload(false)
	gallery.view.zoom(0)
	user.NewProc("ShowWindow").Call(hwnd, 4)
	user.NewProc("RedrawWindow").Call(hwnd, 0, 0, 0x181)
	cache := gallery.view.thumbs
	deadline := time.Now().Add(5 * time.Second)
	for {
		cache.mu.Lock()
		complete := len(cache.cache) > 0 && len(cache.queue) == 0 && cache.loading == ""
		cache.mu.Unlock()
		if complete {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("gallery previews unavailable")
		}
		time.Sleep(12 * time.Millisecond)
	}
	send(hwnd, wmTimer, gThumbTimer, 0)
	mainWindow = hwnd
	capturePlayer(t, dest, w, h)
}
