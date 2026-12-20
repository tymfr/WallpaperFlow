package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// All state belongs to the UI thread. A slow display driver or process list
// cannot stall rotation: only one background probe per ruleset is in flight.
type ruleProbe struct {
	projection, running, sharing bool
}
type ruleEngine struct {
	path    string
	rules   automationRules
	probe   <-chan ruleProbe
	last    ruleProbe
	probed  bool
	next    time.Time
	screens int
}

var autoEngine ruleEngine

func automationInit(base string) error {
	loadSpaces(base)
	path := filepath.Join(base, "rules.json")
	r := defaultRules()
	data, err := privacyReadFile(path)
	if err == nil {
		r, err = decodeRules(data)
	} else if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	if err != nil {
		if autoEngine.path == "" {
			autoEngine = ruleEngine{path: path, rules: defaultRules()}
		}
		return fmt.Errorf("读取场景和自动规则失败：%w", err)
	}
	autoEngine = ruleEngine{path: path, rules: r}
	if automationWindow() != 0 {
		autoUI.reload(r)
	}
	return nil
}

func automationPoll(screenCount int) AutomationPlan {
	e := &autoEngine
	r := e.rules
	now := time.Now()
	f := ruleInputs{Now: now, Screens: screenCount}
	if r.PauseBattery || r.Smart.Battery || spaceSettings.For(displays.desktop.id).OnBattery {
		var state struct {
			Line, Flags, Percent, Saver byte
			Remaining, Maximum          uint32
		}
		ok, _, _ := kernel.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&state)))
		f.Battery = ok != 0 && state.Line == 0 && state.Flags&128 == 0
	}
	if r.PauseRemote {
		remote, _, _ := user.NewProc("GetSystemMetrics").Call(0x1000)
		f.Remote = remote != 0
	}
	if r.PauseFull || r.PauseVideo || r.PausePPT || r.PauseRemote || r.Mode == 1 || r.SafeMeeting || r.SafeForeground != "" || r.PauseRunning != "" || r.Smart.Game || r.Smart.Meeting || r.Smart.Sharing {
		f.Foreground, f.Full = foregroundRuleApp()
		if r.PauseRemote && appMatches("mstsc,msrdc", f.Foreground) {
			f.Remote = true
		}
		if r.PausePPT || r.Smart.Game || r.Smart.Sharing {
			var notificationState uint32
			hr, _, _ := shell.NewProc("SHQueryUserNotificationState").Call(uintptr(unsafe.Pointer(&notificationState)))
			f.Presenting = hr == 0 && notificationState == 4
			f.Full = f.Full || hr == 0 && notificationState == 3
		}
	}
	if r.SafeProject || r.PauseRunning != "" || r.Smart.Project || r.Smart.Sharing {
		if e.probe != nil {
			select {
			case e.last = <-e.probe:
				e.probe = nil
				e.probed = true
			default:
			}
		}
		if e.probe == nil && (!now.Before(e.next) || e.screens != screenCount) {
			ch := make(chan ruleProbe, 1)
			e.next = now.Add(time.Second)
			e.probe = ch
			go func() {
				ch <- ruleProbe{running: r.PauseRunning != "" && ruleProcessRunning(r.PauseRunning), projection: (r.SafeProject || r.Smart.Project) && projectingDisplay(), sharing: r.Smart.Sharing && sceneSharing()}
			}()
		}
		// Don't publish an ordinary wallpaper while the first projection
		// check is outstanding. Later probes remain fully asynchronous.
		if !e.probed && (r.Smart.Project || r.Smart.Sharing || r.SafeProject) {
			select {
			case e.last = <-e.probe:
				e.probe = nil
				e.probed = true
			case <-time.After(100 * time.Millisecond):
				sceneSuspended.Store(true)
				return AutomationPlan{Name: "正在检查会议保护", Safe: true, Paused: true}
			}
		}
		f.Projection, f.RunningMatch = e.last.projection, e.last.running
	}
	e.screens = screenCount
	return sceneResolve(r, f, e.last.sharing, displays.desktop.id)
}

func ruleProcessRunning(list string) bool {
	requested := make(map[string]bool)
	for _, s := range automationApps(list) {
		if n := appName(s); n != "" {
			requested[n] = true
		}
	}
	if len(requested) == 0 {
		return false
	}
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)
	var proc windows.ProcessEntry32
	proc.Size = uint32(unsafe.Sizeof(proc))
	for err = windows.Process32First(snapshot, &proc); err == nil; err = windows.Process32Next(snapshot, &proc) {
		if requested[appName(windows.UTF16ToString(proc.ExeFile[:]))] {
			return true
		}
	}
	return false
}

// A mirror/duplicate output adds an active display path without adding a
// separate desktop monitor. QueryDisplayConfig supplies actual counts, not
// the (possibly larger) buffer capacities.
func projectingDisplay() bool {
	var paths, modes uint32
	const active = 2
	code, _, _ := user.NewProc("GetDisplayConfigBufferSizes").Call(active, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&modes)))
	if code != 0 || paths < 2 || paths > 256 || modes == 0 || modes > 1024 {
		return false
	}
	// Opaque buffers, over-allocated to 128 bytes per entry for the 72-byte
	// DISPLAYCONFIG_PATH_INFO and 64-byte DISPLAYCONFIG_MODE_INFO structures.
	dst, src := make([][16]uint64, paths), make([][16]uint64, modes)
	code, _, _ = user.NewProc("QueryDisplayConfig").Call(active, uintptr(unsafe.Pointer(&paths)), uintptr(unsafe.Pointer(&dst[0])), uintptr(unsafe.Pointer(&modes)), uintptr(unsafe.Pointer(&src[0])), 0)
	if code != 0 {
		return false
	}
	logical, _, _ := user.NewProc("GetSystemMetrics").Call(80)
	return logical > 0 && uintptr(paths) > logical
}

func foregroundRuleApp() (string, bool) {
	hwnd, _, _ := user.NewProc("GetForegroundWindow").Call()
	if hwnd == 0 {
		return "", false
	}
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) {
		return "", false
	}
	var class [128]uint16
	user.NewProc("GetClassNameW").Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	switch windows.UTF16ToString(class[:]) {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
		return "", false
	}
	var app string
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err == nil {
		defer windows.CloseHandle(h)
		var buf [1024]uint16
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(h, 0, &buf[0], &n) == nil {
			app = appName(windows.UTF16ToString(buf[:n]))
		}
	}
	var info struct {
		Size         uint32
		Screen, Work rect
		Flags        uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	monitor, _, _ := user.NewProc("MonitorFromWindow").Call(hwnd, 2)
	ok, _, _ := user.NewProc("GetMonitorInfoW").Call(monitor, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return app, false
	}
	var client rect
	ok, _, _ = user.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&client)))
	if ok == 0 {
		return app, false
	}
	user.NewProc("MapWindowPoints").Call(hwnd, 0, uintptr(unsafe.Pointer(&client)), 2)
	return app, client.Left <= info.Screen.Left+1 && client.Top <= info.Screen.Top+1 && client.Right >= info.Screen.Right-1 && client.Bottom >= info.Screen.Bottom-1
}
