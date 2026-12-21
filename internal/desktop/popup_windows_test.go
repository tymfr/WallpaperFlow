package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestPopupPlacement(t *testing.T) {
	for _, tc := range []struct {
		name        string
		panel, work rect
		w, h        int32
		want        rect
	}{
		{"offset main", rect{340, 120, 1300, 770}, rect{0, 0, 1920, 1040}, 600, 420, rect{520, 235, 1120, 655}},
		{"negative coordinates", rect{-1450, -220, -490, 430}, rect{-1920, -360, 0, 680}, 640, 480, rect{-1290, -135, -650, 345}},
		{"bottom right", rect{1510, 805, 1910, 1005}, rect{0, 0, 1920, 1040}, 640, 480, rect{1280, 560, 1920, 1040}},
		{"left taskbar", rect{0, 0, 250, 80}, rect{72, 0, 1920, 1080}, 650, 500, rect{72, 0, 722, 500}},
		{"large", rect{200, 60, 680, 490}, rect{0, 24, 840, 624}, 980, 710, rect{0, 24, 980, 734}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := (popupTarget{tc.panel, tc.work}).place(tc.w, tc.h); got != tc.want {
				t.Fatal(got, tc.want)
			}
		})
	}
}

// Use an isolated desktop for real top-level HWNDs and a modal message box.
// It is never switched onto the user's display.
func TestPopupNative(t *testing.T) {
	if os.Getenv("WF_TEST_POPUP_CHILD") == "1" {
		exercisePopupWindows(t)
		return
	}
	name := fmt.Sprintf("WallpaperFlow-Popups-%d-%d", os.Getpid(), time.Now().UnixNano())
	h, _, e := user.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(wide(name))), 0, 0, 0, 0xc3, 0)
	if h == 0 {
		t.Fatal(e)
	}
	defer user.NewProc("CloseDesktop").Call(h)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	t.Setenv("WF_TEST_POPUP_CHILD", "1")
	t.Setenv("LOCALAPPDATA", dir)
	si := windows.StartupInfo{Desktop: wide(name)}
	si.Cb = uint32(unsafe.Sizeof(si))
	var p windows.ProcessInformation
	args := windows.ComposeCommandLine([]string{exe, "-test.run=^TestPopupNative$", "-test.timeout=22s"})
	if err = windows.CreateProcess(wide(exe), wide(args), nil, nil, false, windows.CREATE_NO_WINDOW, nil, wide(dir), &si, &p); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(p.Process)
	defer windows.CloseHandle(p.Thread)
	result, err := windows.WaitForSingleObject(p.Process, 30000)
	if err != nil || result != 0 {
		t.Fatal(result, err)
	}
	var exit uint32
	log, _ := os.ReadFile(dir + "\\placement.txt")
	t.Log(string(log))
	if err = windows.GetExitCodeProcess(p.Process, &exit); err != nil || exit != 0 || len(log) == 0 {
		t.Fatal("native placement failed", exit, err)
	}
}
func exercisePopupWindows(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	f, err := os.Create("placement.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	deskSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	if err := renderInit(appBase); err != nil {
		t.Fatal(err)
	}
	defer renderStop()
	photos, err := collectPhotos(current.Directories)
	if err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("WF7_FIXTURES"); dir != "" {
		for i := 0; i < 6; i++ {
			photos[i] = filepath.Join(dir, fmt.Sprintf("wf%d.jpg", i))
		}
	}
	wall = &playlist{dirs: current.Directories, shown: photoSet{photos[0], photos[1]}, queue: photos[2:]}
	appearance.Theme = 2
	updateTheme()
	rotationStart = time.Now()
	nextChange = rotationStart.Add(5 * time.Minute)
	initStyle()
	defer freeStyle()
	const cls = "GlassPanelTest"
	if err := register(cls, func(h uintptr, m uint32, w, l uintptr) uintptr {
		if m == wmDestroy {
			return 0
		}
		return panelProc(h, m, w, l)
	}, 0); err != nil {
		t.Fatal(err)
	}
	mainWindow, err = createWindow(0, cls, "test panel", wsPopup|0x02000000, 117, 89, 960, 650, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(mainWindow)
	defer trackNativeDialogs()()
	buildControls()
	syncControls()
	user.NewProc("ShowWindow").Call(mainWindow, 5)
	user.NewProc("ShowWindow").Call(mainWindow, 5)
	redraw := func() { user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x181) }
	deadline := time.Now().Add(6 * time.Second)
	for !glass.visible() || len(flow.queue[4].pixels) == 0 {
		redraw()
		if time.Now().After(deadline) {
			fmt.Fprintln(f, "decode timeout")
			t.Fatal("missing wallpaper")
		}
		time.Sleep(20 * time.Millisecond)
	}
	verify := func(name string, h uintptr) {
		a, b := windowBounds(mainWindow), windowBounds(h)
		dx, dy := a.Left+a.Right-b.Left-b.Right, a.Top+a.Bottom-b.Top-b.Bottom
		fmt.Fprintln(f, name, a, b, dx, dy)
		// A constrained desktop can force the popup away from the exact
		// center. Only permit offsets at the corresponding work-area edge.
		work, ok := workForRect(a)
		if !ok || h == 0 || dx > 1 && b.Right != work.Right || dx < -1 && b.Left != work.Left || dy > 1 && b.Bottom != work.Bottom || dy < -1 && b.Top != work.Top {
			t.Fatal(name, a, b)
		}
	}
	if err = openHub(idWelcome); err != nil {
		t.Fatal(err)
	}
	verify("welcome", hub.window)
	user.NewProc("ShowWindow").Call(hub.window, 0)
	user.NewProc("SetWindowPos").Call(mainWindow, 0, 271, 178, 0, 0, swpNoSize|swpNoActivate|4)
	if err = openHub(idWelcome); err != nil {
		t.Fatal(err)
	}
	verify("reopen", hub.window)
	user.NewProc("DestroyWindow").Call(hub.window)
	if err = openAdvanced(); err != nil {
		t.Fatal(err)
	}
	verify("shortcuts", advanced.window)
	user.NewProc("DestroyWindow").Call(advanced.window)
	if err = openHub(idAppearance); err != nil {
		t.Fatal(err)
	}
	verify("appearance", hub.window)
	// SetForegroundWindow is best effort on a non-interactive desktop.
	// Test the active-popup backdrop with explicit thread-local activation,
	// mirroring the activation of the main window after dismissal below.
	user.NewProc("SetActiveWindow").Call(hub.window)
	deadline = time.Now().Add(2 * time.Second)
	for {
		redraw()
		if len(veil.pixels) == veilW*veilH*4 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	fmt.Fprintln(f, "behind appearance", len(veil.pixels), "active popup", popupInFront())
	if len(veil.pixels) != veilW*veilH*4 || !glass.visible() {
		t.Fatal("missing softened panel")
	}
	if name := os.Getenv("WF_GLASS_CAPTURE"); name != "" {
		capturePlayer(t, name, panelW, panelH, hub.window)
	}
	user.NewProc("DestroyWindow").Call(hub.window)
	user.NewProc("SetActiveWindow").Call(mainWindow)
	redraw()
	if veil.pixels != nil || !glass.visible() {
		fmt.Fprintln(f, "blur stuck")
		t.Fatal("veil survived closing the dialog")
	}
	// Only close the unique test message box on this private desktop.
	var r rect
	cb := syscall.NewCallback(func(hwnd, msg, id, now uintptr) uintptr {
		h, _, _ := user.NewProc("GetActiveWindow").Call()
		if h != 0 && h != mainWindow && editText(h) == "WF-Placement-Test" {
			r = windowBounds(h)
			user.NewProc("KillTimer").Call(0, id)
			user.NewProc("PostMessageW").Call(h, wmClose, 0, 0)
		}
		return 0
	})
	id, _, _ := user.NewProc("SetTimer").Call(0, 0, 100, cb)
	if id == 0 {
		t.Fatal("timer failed")
	}
	defer user.NewProc("KillTimer").Call(0, id)
	user.NewProc("MessageBoxW").Call(mainWindow, uintptr(unsafe.Pointer(wide("placement"))), uintptr(unsafe.Pointer(wide("WF-Placement-Test"))), 0)

	a := windowBounds(mainWindow)
	dx, dy := a.Left+a.Right-r.Left-r.Right, a.Top+a.Bottom-r.Top-r.Bottom
	fmt.Fprintln(f, "message box", a, r, dx, dy)
	if dx > 1 || dx < -1 || dy > 1 || dy < -1 {
		t.Fatal("message box", r, a)
	}
	// Put the owner on another display without moving the cursor.
	home, _ := monitorWork(point{})
	for _, check := range []point{{home.Right + 90, 80}, {home.Left - 90, 80}, {90, home.Bottom + 90}, {90, home.Top - 90}} {
		other, ok := monitorWork(check)
		if !ok || other == home || other.Right-other.Left < 800 || other.Bottom-other.Top < 600 {
			continue
		}
		user.NewProc("SetWindowPos").Call(mainWindow, 0, uintptr(other.Left+40), uintptr(other.Top+40), 720, 520, swpNoActivate|4)
		if err = openHub(idAppearance); err != nil {
			t.Fatal(err)
		}
		verify("secondary display", hub.window)
		user.NewProc("DestroyWindow").Call(hub.window)
		break
	}
	user.NewProc("ShowWindow").Call(mainWindow, 0)
	if loc, ok := popupLocation(); !ok || loc.anchor != loc.work {
		t.Fatal("tray fallback", loc)
	}
	fmt.Fprintln(f, "tray fallback passed")
}
