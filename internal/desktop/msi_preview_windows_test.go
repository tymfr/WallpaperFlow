//go:build msipreview

package desktop

import (
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"photo-rotator/internal/release"
)

// A second process keeps even the installer UI helper threads off the input
// desktop. Only read-only database and preview APIs are used. Never switch
// desktops, enter the installer sequence or send an install button click.
func TestInstallerDialogs(t *testing.T) {
	if desktop := os.Getenv("WF_PREVIEW_DESKTOP"); desktop != "" {
		runMSIPreview(t, desktop)
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	manifest, err := filepath.Abs(fixturePath("dist", "WallpaperFlow.json"))
	if err != nil {
		t.Fatal(err)
	}
	r, err := release.Check(manifest, "", dir, "0.0.0")
	if err != nil || r.Version != productVersion || r.Path == "" {
		t.Fatal(r, err)
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	desktop := fmt.Sprintf("WF-MSI-%x", id)
	// Read, create, enumerate and write window objects. No desktop switch access.
	h, _, err := user.NewProc("CreateDesktopW").Call(uintptr(unsafe.Pointer(wide(desktop))), 0, 0, 0, 0xc3, 0)
	if h == 0 {
		t.Fatal(err)
	}
	defer user.NewProc("CloseDesktop").Call(h)
	t.Setenv("WF_PREVIEW_DESKTOP", desktop)
	t.Setenv("WF_PREVIEW_PACKAGE", r.Path)
	si := windows.StartupInfo{Desktop: wide(desktop)}
	si.Cb = uint32(unsafe.Sizeof(si))
	var process windows.ProcessInformation
	args := windows.ComposeCommandLine([]string{exe, "-test.run=^TestInstallerDialogs$", "-test.timeout=30s"})
	if err = windows.CreateProcess(wide(exe), wide(args), nil, nil, false, windows.CREATE_NO_WINDOW, nil, wide(dir), &si, &process); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(process.Process)
	defer windows.CloseHandle(process.Thread)
	event, err := windows.WaitForSingleObject(process.Process, 40000)
	if err != nil || event != 0 {
		t.Fatal("preview did not finish", event, err)
	}
	log, err := os.ReadFile(filepath.Join(dir, "preview.log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Preview of %s, SHA256 %s\n%s", r.File, r.SHA256, log)
	var exit uint32
	if err = windows.GetExitCodeProcess(process.Process, &exit); err != nil || exit != 0 || !strings.HasSuffix(string(log), "PASS\n") {
		t.Fatal("preview failed", exit, err)
	}
	if out := os.Getenv("WF_PREVIEW_OUTPUT"); out != "" {
		if err = os.Mkdir(out, 0700); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"Welcome.png", "Complete.png", "preview.log"} {
			data, e := os.ReadFile(filepath.Join(dir, name))
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(filepath.Join(out, name), data, 0600); e != nil {
				t.Fatal(e)
			}
		}
	}
}

func runMSIPreview(t *testing.T, desktop string) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	h, _, _ := user.NewProc("GetThreadDesktop").Call(uintptr(windows.GetCurrentThreadId()))
	var name [128]uint16
	var size uint32
	ok, _, _ := user.NewProc("GetUserObjectInformationW").Call(h, 2, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), uintptr(unsafe.Pointer(&size)))
	if ok == 0 || !strings.HasPrefix(desktop, "WF-MSI-") || windows.UTF16ToString(name[:]) != desktop {
		t.Fatal("expected isolated desktop")
	}
	log, err := os.OpenFile("preview.log", os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	dll := windows.NewLazySystemDLL("msi.dll")
	check := func(method string, rc uintptr) {
		fmt.Fprintln(log, method, rc)
		if rc != 0 {
			t.Fatal(method, rc)
		}
	}
	var db uint32
	rc, _, _ := dll.NewProc("MsiOpenDatabaseW").Call(uintptr(unsafe.Pointer(wide(os.Getenv("WF_PREVIEW_PACKAGE")))), 0, uintptr(unsafe.Pointer(&db)))
	check("MsiOpenDatabaseW", rc)
	defer dll.NewProc("MsiCloseHandle").Call(uintptr(db))
	render := func(page string) {
		var preview uint32
		rc, _, _ := dll.NewProc("MsiEnableUIPreview").Call(uintptr(db), uintptr(unsafe.Pointer(&preview)))
		check("MsiEnableUIPreview", rc)
		defer func() {
			rc, _, _ = dll.NewProc("MsiCloseHandle").Call(uintptr(preview))
			check("MsiCloseHandle", rc)
		}()
		fmt.Fprintln(log, page)
		rc, _, _ = dll.NewProc("MsiPreviewDialogW").Call(uintptr(preview), uintptr(unsafe.Pointer(wide(page))))
		check("MsiPreviewDialogW", rc)
		until := time.Now().Add(400 * time.Millisecond)
		for time.Now().Before(until) {
			var msg message
			if found, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1); found != 0 {
				user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
				user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
			} else {
				time.Sleep(time.Millisecond * 5)
			}
		}
		checkInstallerPage(t, log, page)
	}
	render("Welcome")
	render("Complete")
	if t.Failed() {
		return
	}
	fmt.Fprintln(log, "PASS")
}

func checkInstallerPage(t *testing.T, log io.Writer, page string) {
	t.Helper()
	mainWindow = 0
	err := windows.EnumWindows(windows.NewCallback(func(h uintptr, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(windows.HWND(h), &pid)
		if pid == uint32(os.Getpid()) {
			text := editText(h)
			visible, _, _ := user.NewProc("IsWindowVisible").Call(h)
			if visible != 0 {
				fmt.Fprintln(log, "dialog", text)
				if strings.Contains(text, "WallpaperFlow") {
					mainWindow = h
				}
			}
		}
		return 1
	}), nil)
	if err != nil || mainWindow == 0 {
		t.Fatal("missing dialog", page, err)
	}
	var area rect
	user.NewProc("GetClientRect").Call(mainWindow, uintptr(unsafe.Pointer(&area)))
	fmt.Fprintln(log, "client", area)
	var controls []string
	const example = "D:\\应用 软件\\拾景\\"
	var occupied []rect
	var action, option uintptr
	actionName := "打开拾景，设置第一张壁纸"
	if page == "Welcome" {
		actionName = "一键安装"
	}
	windows.EnumChildWindows(windows.HWND(mainWindow), windows.NewCallback(func(h uintptr, _ uintptr) uintptr {
		var class [128]uint16
		windows.GetClassName(windows.HWND(h), &class[0], int32(len(class)))
		bounds := windowBounds(h)
		user.NewProc("MapWindowPoints").Call(0, mainWindow, uintptr(unsafe.Pointer(&bounds)), 2)
		controlClass := windows.UTF16ToString(class[:])
		if page == "Welcome" && strings.Contains(strings.ToLower(controlClass), "edit") {
			user.NewProc("SetWindowTextW").Call(h, uintptr(unsafe.Pointer(wide(example))))
		}
		text := editText(h)
		visible, _, _ := user.NewProc("IsWindowVisible").Call(h)
		enabled, _, _ := user.NewProc("IsWindowEnabled").Call(h)
		fmt.Fprintln(log, controlClass, bounds, visible, enabled, text)
		if visible != 0 && enabled != 0 && bounds.Left >= 0 && bounds.Top >= 0 && bounds.Right <= area.Right && bounds.Bottom <= area.Bottom && bounds.Right > bounds.Left && bounds.Bottom > bounds.Top {
			if controlClass == "Button" {
				if text == actionName {
					action = h
				}
				if strings.Contains(text, "用拾景设为壁纸") {
					option = h
				}
			}
			controls = append(controls, text)
			for _, r := range occupied {
				if bounds.Left < r.Right && bounds.Right > r.Left && bounds.Top < r.Bottom && bounds.Bottom > r.Top {
					fmt.Fprintln(log, "Overlapping controls", bounds, r)
					t.Error("overlap", bounds, r)
				}
			}
			occupied = append(occupied, bounds)
		}
		return 1
	}), nil)
	if action == 0 {
		t.Fatalf("missing %s button", actionName)
	}
	// DM_GETDEFID on a native dialog returns DC_HASDEFID plus the default control ID.
	def := send(mainWindow, 0x400, 0, 0)
	id, _, _ := user.NewProc("GetDlgCtrlID").Call(action)
	fmt.Fprintf(log, "default button %s: dialog=%#x control=%#x\n", actionName, def, id)
	if def>>16 != 0x534b || def&0xffff != id {
		t.Error("incorrect default button")
	}
	if page == "Welcome" {
		if option == 0 {
			t.Fatal("missing Explorer option")
		}
		checked := send(option, 0xf0, 0, 0) // BM_GETCHECK
		fmt.Fprintln(log, "Explorer option initial value", checked)
		if checked != 0 {
			t.Error("Explorer option preselected")
		}
	}
	want := []string{"打开拾景，设置第一张壁纸", "稍后打开", "拾景已安装"}
	if page == "Welcome" {
		want = []string{"一键安装", "取消", "安装位置", example, "用拾景设为壁纸", productVersion}
	}
	for _, label := range want {
		if !strings.Contains(strings.Join(controls, "\n"), label) {
			fmt.Fprintln(log, "Missing visible control", label)
			t.Error(label)
		}
	}
	capturePlayer(t, page+".png", int(area.Right), int(area.Bottom))
}
