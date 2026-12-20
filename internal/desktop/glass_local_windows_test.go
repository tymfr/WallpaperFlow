//go:build releasecheck

package desktop

import (
	"bytes"
	"os"
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Read-only check. No system wallpaper writes, screenshots or original
// file names in the report. Decode into memory and discard at the end.
func TestGlassConnectedDisplays(t *testing.T) {
	if os.Getenv("WF_CHECK_BACKDROP") != "1" {
		t.Skip("local display check")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, oldPhotos := glass, systemPhotos
	defer func() { glass = old; systemPhotos = oldPhotos }()
	if err := windows.CoInitializeEx(0, 2); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	d, err := connectWallpaper()
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	displays.screens, err = d.monitors()
	if err != nil {
		t.Fatal(err)
	}
	if err = renderInit(appBase); err != nil {
		t.Fatal(err)
	}
	defer renderStop()
	appearance.ReduceMotion = true
	syncSystemPhotos(d.get)
	var last []byte
	for i, m := range displays.screens {
		desk.selected = i
		path, e := d.get(m.id)
		if e != nil || path == "" || wallpaperImage(i) != path {
			t.Fatal("unexpected desktop source on screen", i+1)
		}
		c := deskPreview{}
		deadline := time.Now().Add(10 * time.Second)
		for c.pixels == nil && !c.failed && time.Now().Before(deadline) {
			flowLoad(&c, wallpaperImage(i), hero.Right-hero.Left, hero.Bottom-hero.Top, false)
			time.Sleep(15 * time.Millisecond)
		}
		glass.update(&c, time.Now())
		if c.failed || len(c.pixels) == 0 || !glass.visible() || glass.key.file != path {
			t.Fatal("no background for screen", i+1)
		}
		t.Logf("screen %d: matched Windows wallpaper, sharp preview and frosted layer decoded; differs from previous screen=%t", i+1, i > 0 && !bytes.Equal(last, glass.frame))
		last = glass.frame
	}
	prefs.Safety = true
	glass.update(nil, time.Now())
	if glass.frame != nil || wallpaperImage(0) != "" {
		t.Fatal("private mode")
	}
}
