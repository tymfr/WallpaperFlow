//go:build releasecheck

package desktop

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Measure process creation through a responsive Win32 message handler. This
// uses the release test executable, not the user's live wallpaper process.
// Each pair starts two distinct processes against the same disposable data.
func TestReleaseProcessStartup(t *testing.T) {
	if phase := os.Getenv("WF_STARTUP_FIXTURE"); phase != "" {
		startupChild(t, phase)
		return
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var first, repeat []int64
	for n := 1; n <= 5; n++ {
		root := t.TempDir()
		pics := filepath.Join(root, "合成 图库")
		for i := 0; i < 12; i++ {
			curationFixture(t, pics, fmt.Sprintf("样本%02d.png", i), byte(10+i))
		}
		profile := filepath.Join(root, "Data")
		cfg := settings{Directories: []string{pics}, Minutes: 5, Hotkeys: shortcuts{Disabled: true}}
		if err = atomicJSON(filepath.Join(profile, "settings.json"), cfg); err != nil {
			t.Fatal(err)
		}
		for _, phase := range []string{"first", "reopen"} {
			elapsed := measureStartupProcess(t, executable, root, phase)
			if phase == "first" {
				first = append(first, elapsed)
			} else {
				repeat = append(repeat, elapsed)
			}
			t.Logf("sample %d %s %.2f ms", n, phase, float64(elapsed)/1000)
		}
	}
	releaseReport(t, map[string]any{"kind": "isolated-process-startup", "firstUs": first, "reopenUs": repeat, "screens": 2, "images": 12})
	for name, v := range map[string][]int64{"first": first, "reopen": repeat} {
		slices.Sort(v)
		t.Logf("%s: n=%d min=%.2f median=%.2f max=%.2f ms", name, len(v), float64(v[0])/1000, float64(v[len(v)/2])/1000, float64(v[len(v)-1])/1000)
		if v[len(v)-1] > 2000000 {
			t.Errorf("%s: exceeded the 2s target", name)
		}
	}
}

func measureStartupProcess(t *testing.T, executable, root, phase string) int64 {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable, "-test.run=^TestReleaseProcessStartup$", "-test.timeout=25s")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "LOCALAPPDATA="+root, "WF_STARTUP_FIXTURE="+phase)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr, output bytes.Buffer
	cmd.Stderr = &stderr
	begin := time.Now()
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var elapsed int64
	input := bufio.NewScanner(pipe)
	for input.Scan() {
		if input.Text() == "WF_READY" && elapsed == 0 {
			elapsed = time.Since(begin).Microseconds()
		}
		fmt.Fprintln(&output, input.Text())
	}
	if err = cmd.Wait(); err != nil || input.Err() != nil || elapsed == 0 {
		t.Fatalf("startup child %s: %v %v\n%s\n%s", phase, err, input.Err(), output.String(), stderr.String())
	}
	return elapsed
}

func startupChild(t *testing.T, phase string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	root, err := os.Getwd()
	if err != nil || !strings.EqualFold(root, os.Getenv("LOCALAPPDATA")) || !pathUnder(root, []string{os.TempDir()}) {
		t.Fatal("unexpected test directory")
	}
	appBase = filepath.Join(root, "Data")
	pics := filepath.Join(root, "合成 图库")
	if phase != "first" && phase != "reopen" {
		t.Fatal("unknown startup phase")
	}
	for _, name := range []string{"playback.json", "catalog.sqlite3", "snapshot-version.json"} {
		st, e := os.Stat(dataPath(name))
		if phase == "first" && !os.IsNotExist(e) || phase == "reopen" && (e != nil || st.Size() == 0) {
			t.Fatal("unexpected profile state", phase, name, e)
		}
	}
	if err = prepareProfile(appBase); err != nil {
		t.Fatal(err)
	}
	current, err = readSettings()
	if err != nil || !slices.Equal(current.Directories, []string{pics}) || !current.Hotkeys.Disabled {
		t.Fatal("unexpected test settings", err)
	}
	folders = slices.Clone(current.Directories)
	displays.screens = []monitor{{"primary", rect{0, 0, 1920, 1080}}, {"right", rect{1920, -356, 4480, 1084}}}
	displays.desktop = virtualDesktop{"fixture", 1, 1}
	displays.saved = make(map[string]*playlist)
	writes := 0
	applyGroup = func(screens []monitor, paths []string) error {
		if len(screens) != 2 || len(paths) != 2 || paths[0] == paths[1] {
			return fmt.Errorf("invalid output count or repeated group")
		}
		for _, p := range paths {
			if !pathUnder(p, []string{pics, appBase}) {
				return fmt.Errorf("external output")
			}
			if st, e := os.Stat(p); e != nil || st.Size() == 0 {
				return fmt.Errorf("missing preview image")
			}
		}
		writes++
		return nil
	}
	applySafetyGroup = func([]monitor, []string) error { return fmt.Errorf("unplanned privacy output") }
	applyWallpaper = func(string) error { return fmt.Errorf("unexpected legacy output") }
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const name = "WallpaperFlowStartupFixtureWindow"
	err = register(name, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmCommand && w == idNext {
			if e := command(idNext); e == nil {
				return 1
			}
			return 0
		}
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	loadAppearance()
	mainWindow, err = createWindow(0x08000080, name, title, wsPopup|0x02000000, -18000, -18000, panelW, panelH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(mainWindow)
	initStyle()
	defer freeStyle()
	buildControls()
	startServices("startup")
	defer shutdownServices()
	if err = startPlayback("startup"); err != nil {
		t.Fatal(err)
	}
	if !rotating() || !catalogReady || renderer == nil || writes < 1 || editText(startBtn) == "" || loadWarning != "" {
		t.Fatal("startup incomplete", writes, loadWarning)
	}
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow); visible != 0 {
		t.Fatal("unexpected visible window")
	}
	if enabled, _, _ := user.NewProc("IsWindowEnabled").Call(nextBtn); enabled == 0 {
		t.Fatal("Next is disabled")
	}
	original := slices.Clone(wall.shown)
	before := writes
	if send(mainWindow, wmCommand, idNext, 0) != 1 || writes <= before || slices.Equal(original, wall.shown) {
		t.Fatal("Next did not change the group")
	}
	fmt.Println("WF_READY")
	// Ensure the next process really has a populated, closed database.
	catTestWait(t, 15, func(items []CatalogItem) bool {
		if len(items) != 12 {
			return false
		}
		for _, r := range items {
			if r.Broken || r.Thumb == "" {
				return false
			}
		}
		return true
	})
}
