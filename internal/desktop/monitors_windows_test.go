package desktop

import (
	"golang.org/x/sys/windows"
	"os"
	"runtime"
	"testing"
)

func TestConnectedMonitors(t *testing.T) {
	if os.Getenv("PHOTO_ROTATOR_CHECK") == "" {
		t.Skip("local display check")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, 2); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	d, err := connectWallpaper()
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	monitors, err := d.monitors()
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for i, m := range monitors {
		path, err := d.get(m.id)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("screen %d %+v, has wallpaper %v", i+1, m.bounds, path != "")
		paths[path] = true
	}
	t.Logf("%d active screens, %d distinct wallpapers", len(monitors), len(paths))
	if os.Getenv("PHOTO_ROTATOR_EXPECT_DISTINCT") == "1" && len(paths) != len(monitors) {
		t.Fatal("expected distinct wallpapers")
	}
}
