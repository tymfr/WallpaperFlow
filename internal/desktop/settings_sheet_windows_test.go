package desktop

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"unsafe"
)

// Avoid the default monitor tracking limit on small CI desktops. Windows still
// sends WM_SIZE, and tests verify the full client size and native controls.
func resizeSettingsFixture(t *testing.T, h uintptr, size point) {
	t.Helper()
	b := rect{Right: size.X, Bottom: size.Y}
	user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&b)), settingsFrame, 0)
	const swpNoSendChanging = 0x400
	off := int32(-16000)
	if ok, _, err := user.NewProc("SetWindowPos").Call(h, 0, uintptr(off), uintptr(off), uintptr(b.Right-b.Left), uintptr(b.Bottom-b.Top), 4|swpNoActivate|swpNoSendChanging); ok == 0 {
		t.Fatal(err)
	}
}

func TestSettingsSheetNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	initStyle()
	defer freeStyle()
	var e error
	wall, e = newPlaylist(current)
	if e != nil {
		t.Fatal(e)
	}
	check := func(h uintptr, name string) {
		t.Helper()
		if h == 0 || settingsSheets[h] == nil {
			t.Fatal("missing sheet", name)
		}
		defer user.NewProc("DestroyWindow").Call(h)
		p := settingsSheets[h]
		for _, sz := range []point{{1280, 940}, {sheetW, sheetH}} {
			resizeSettingsFixture(t, h, sz)
			if p.w != sz.X || p.h != sz.Y {
				t.Fatalf("%s %d %d", name, p.w, p.h)
			}
			var seen []rect
			for _, item := range p.items {
				r := windowBounds(item.h)
				user.NewProc("MapWindowPoints").Call(0, h, uintptr(unsafe.Pointer(&r)), 2)
				if r.Left < 0 || r.Top < 0 || r.Right > sz.X || r.Bottom > sz.Y || r.Left >= r.Right || r.Top >= r.Bottom {
					t.Fatalf("invalid layout %s %v", name, r)
				}
				for _, b := range seen {
					if r.Left < b.Right && b.Left < r.Right && r.Top < b.Bottom && b.Top < r.Bottom {
						t.Errorf("%s overlapping controls %v and %v", name, b, r)
					}
				}
				seen = append(seen, r)
			}
		}
		if os.Getenv("WF_SETTINGS_CAPTURE") != "" {
			for _, item := range p.items {
				if strings.Contains(editText(item.h), appBase) {
					setText(item.h, "D:\\WallpaperFlow\\Data")
				}
			}
			captureSettings(t, h, name)
		}
	}
	if e = openOptions(); e != nil {
		t.Fatal(e)
	}
	old := ticked(opts.fade)
	send(opts.fade, 0xf5, 0, 0)
	if ticked(opts.fade) == old {
		t.Fatal("switch did not change")
	}
	check(opts.window, "08-偏好设置")
	if e = openAdvanced(); e != nil {
		t.Fatal(e)
	}
	check(advanced.window, "09-快捷键")
	for _, item := range []struct {
		page uintptr
		name string
	}{{idDisplaySettings, "10-显示器设置"}, {idAppearance, "11-外观与语言"}, {hubSettings, "12-数据与恢复"}} {
		if e = openHub(item.page); e != nil {
			t.Fatal(e)
		}
		check(hub.window, item.name)
	}
	if e = openRotationDashboard(0); e != nil {
		t.Fatal(e)
	}
	check(dashboardRotation.h, "13-轮换管理")
	if len(settingsSheets) != 0 {
		t.Fatalf("settings handles left %d", len(settingsSheets))
	}
}
