//go:build packaged

package desktop

import (
	"archive/zip"
	"crypto/sha256"
	"image/color"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// Exercise the shipped binaries as child processes. /p confines all output
// to a fixture window. Neither program enters its single-instance UI path.
func TestPackagedPreview(t *testing.T) {
	runPackagedPreview(t, false)
}

func runPackagedPreview(t *testing.T, realTimer bool) {
	dist := os.Getenv("WF_RELEASE_STAGE")
	if dist == "" {
		dist = fixturePath("dist")
	}
	z, err := zip.OpenReader(filepath.Join(dist, "WallpaperFlow-portable.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	folder := filepath.Join(t.TempDir(), "拾景 便携版")
	photos := filepath.Join(folder, "图片")
	for _, dir := range []string{photos, filepath.Join(folder, "Data")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	binaries := []string{"PhotoRotator.exe", "PhotoRotator.scr"}
	for _, name := range append(binaries, "portable.flag") {
		data, err := fs.ReadFile(&z.Reader, name)
		if err != nil {
			t.Fatal(err)
		}
		if name != "portable.flag" {
			released, err := os.ReadFile(filepath.Join(dist, name))
			if err != nil || sha256.Sum256(data) != sha256.Sum256(released) {
				t.Fatalf("release mismatch %s: %v", name, err)
			}
		}
		if err = os.WriteFile(filepath.Join(folder, name), data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	renderTestImage(t, photos, "湖水", 320, 180, color.RGBA{36, 172, 201, 255})
	renderTestImage(t, photos, "夕阳", 320, 180, color.RGBA{228, 88, 45, 255})
	if err := atomicJSON(filepath.Join(folder, "Data", "settings.json"), settings{Directories: []string{photos}, Minutes: 5}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", t.TempDir())
	for _, name := range binaries {
		t.Run(name, func(t *testing.T) { checkPreviewProcess(t, folder, name, realTimer) })
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("LOCALAPPDATA"), "PhotoRotator")); !os.IsNotExist(err) {
		t.Fatalf("unexpected nonportable output: %v", err)
	}
}

func checkPreviewProcess(t *testing.T, folder, name string, realTimer bool) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	previous := instance
	defer func() { instance = previous }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	host, err := createWindow(0x08000080, "STATIC", "", wsPopup|0x02000000, -20000, -20000, 320, 180, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(host)
	user.NewProc("ShowWindow").Call(host, 4)
	src, _, _ := user.NewProc("GetDC").Call(host)
	defer user.NewProc("ReleaseDC").Call(host, src)
	dst, _, _ := gdi.NewProc("CreateCompatibleDC").Call(src)
	defer gdi.NewProc("DeleteDC").Call(dst)
	bitmap, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(src, 320, 180)
	defer gdi.NewProc("DeleteObject").Call(bitmap)
	old, _, _ := gdi.NewProc("SelectObject").Call(dst, bitmap)
	defer gdi.NewProc("SelectObject").Call(dst, old)
	arg := strconv.FormatUint(uint64(host), 10)
	args := []string{"/p", arg}
	if filepath.Ext(name) == ".scr" {
		args = []string{"/p:" + arg}
	}
	cmd := exec.Command(filepath.Join(folder, name), args...)
	cmd.Dir = folder
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	start := time.Now()
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait(); close(exited) }()
	defer func() {
		select {
		case <-exited:
		default:
			_ = cmd.Process.Kill()
			<-exited
		}
	}()
	var child, first, last uintptr
	var closing bool
	var firstAt time.Time
	limit := 12 * time.Second
	const interval = 5 * time.Minute
	class := wide(saverClass)
	defer runtime.KeepAlive(class)
	for time.Since(start) < limit {
		var m message
		for {
			ok, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
			if ok == 0 {
				break
			}
			user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
		}
		select {
		case err := <-exited:
			if !closing || err != nil {
				t.Fatalf("preview closed unexpectedly: %v", err)
			}
			return
		default:
		}
		if realTimer && first != 0 && !closing {
			time.Sleep(250 * time.Millisecond)
		} else {
			time.Sleep(10 * time.Millisecond)
		}
		if closing {
			continue
		}
		if child == 0 {
			child, _, _ = user.NewProc("FindWindowExW").Call(host, 0, uintptr(unsafe.Pointer(class)), 0)
			if child == 0 {
				continue
			}
			var pid uint32
			user.NewProc("GetWindowThreadProcessId").Call(child, uintptr(unsafe.Pointer(&pid)))
			if int(pid) != cmd.Process.Pid {
				t.Fatal("incorrect owner")
			}
			user.NewProc("ShowWindowAsync").Call(child, 4)
		}
		ok, _, _ := user.NewProc("PrintWindow").Call(child, dst, 3)
		if ok == 0 {
			continue
		}
		last, _, _ = gdi.NewProc("GetPixel").Call(dst, 160, 90)
		if last != 0xc9ac24 && last != 0x2d58e4 {
			continue
		}
		if first == 0 {
			first = last
			firstAt = time.Now()
			t.Logf("first frame %#x after %v", first, time.Since(start))
			if realTimer {
				limit += interval
				t.Log("waiting for native five-minute timer without injected messages")
			} else {
				user.NewProc("PostMessageW").Call(child, wmTimer, 1, 0)
			}
		} else if last != first {
			elapsed := time.Since(firstAt)
			if realTimer && (elapsed < interval-time.Second || elapsed > interval+5*time.Second) {
				t.Fatalf("unexpected frame interval %v", elapsed)
			}
			t.Logf("second frame %#x after %v", last, elapsed)
			closing = true
			user.NewProc("PostMessageW").Call(child, wmClose, 0, 0)
		}
	}
	t.Fatalf("timeout child=%x first=%x last=%x closing=%t", child, first, last, closing)
}
