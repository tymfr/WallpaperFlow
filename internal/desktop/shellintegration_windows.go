package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const wmShellWallpaper = 0x4a // WM_COPYDATA
const shellProtocol = 0x57465031

var shellWallpaperPath string

type shellCopyData struct {
	protocol uintptr
	size     uint32
	ptr      *uint16
}

// Restrict Explorer IPC to one absolute local file. Reject device names,
// network paths and alternate streams before asking an image codec to read it.
func shellImagePath(path string) (string, error) {
	bad := errors.New("请选择本地 JPG、JPEG、PNG 或 BMP 图片")
	if len(path) < 4 || len(path) > 32766 || !filepath.IsAbs(path) || len(filepath.VolumeName(path)) != 2 || path[1] != ':' || strings.ContainsAny(path[2:], ":\"|\x00\r\n") || !photoFile(path) {
		return "", bad
	}
	path = filepath.Clean(path)
	if privateInput(path) != nil || vaultHidden(path) {
		return "", errLocalOnly
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(real) || len(filepath.VolumeName(real)) != 2 || !photoFile(real) || strings.Contains(real[2:], ":") {
		return "", bad
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", bad
	}
	return real, nil
}
func shellWallpaperArgs(args []string) (bool, error) {
	if len(args) == 0 || args[0] != "--wallpaper" {
		return false, nil
	}
	shellWallpaperPath = ""
	if len(args) != 2 {
		return true, errors.New("--wallpaper 仅接受一个图片路径。")
	}
	path, err := shellImagePath(args[1])
	if err == nil {
		shellWallpaperPath = path
	}
	return true, err
}
func sendShellWallpaper(hwnd uintptr, path string) error {
	data, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	packet := shellCopyData{shellProtocol, uint32(len(data) * 2), &data[0]}
	var accepted uintptr
	ok, _, err := user.NewProc("SendMessageTimeoutW").Call(hwnd, wmShellWallpaper, 0, uintptr(unsafe.Pointer(&packet)), 0x22, 10000, uintptr(unsafe.Pointer(&accepted)))
	runtime.KeepAlive(data)
	if ok == 0 {
		return fmt.Errorf("未收到拾景响应：%w", err)
	}
	if accepted != 1 {
		return errors.New("当前实例无法切换壁纸。请检查图片、锁定和安全模式，或退出旧版。")
	}
	return nil
}
func forwardShellWallpaper() error {
	for range 50 {
		h, _, _ := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(wide(panelClass))), 0)
		if h != 0 {
			return sendShellWallpaper(h, shellWallpaperPath)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return errors.New("拾景仍在启动，请稍后再试。")
}

// WM_COPYDATA's pointers belong to Windows, valid only until this returns.
func receiveShellWallpaper(l uintptr) uintptr {
	if l == 0 || privateMode() || displays.busy || wall == nil {
		return 0
	}
	p := *(**shellCopyData)(unsafe.Pointer(&l))
	if p.protocol != shellProtocol || p.ptr == nil || p.size < 4 || p.size > 65534 || p.size%2 != 0 {
		return 0
	}
	units := unsafe.Slice(p.ptr, int(p.size/2))
	if units[len(units)-1] != 0 || slices.Contains(units[:len(units)-1], 0) {
		return 0
	}
	if err := applyShellWallpaper(windows.UTF16ToString(units)); err != nil {
		describeError(err)
		return 0
	}
	return 1
}

func applyShellWallpaper(path string) error {
	if privateMode() || wall == nil || displays.busy {
		return errors.New("请先退出安全模式或等待屏幕就绪。")
	}
	if wall.locks[0] != "" {
		return errors.New("请先解锁第一块屏幕。")
	}
	file, err := shellImagePath(path)
	if err != nil {
		return err
	}
	if !allowed(file) {
		return errors.New("此图片不符合当前轮换筛选条件。")
	}
	if err = decodeSafetyImage(file); err != nil {
		return err
	}
	if len(wall.shown) > 0 && strings.EqualFold(wall.shown[0], file) {
		return nil
	}
	if len(wall.shown) > 0 && pathUnder(file, wall.dirs) {
		return singleScreen(0, file)
	}
	// Explicit one-shot picks outside the library must not import their folder.
	group := slices.Clone(wall.shown)
	if len(group) == 0 {
		for range screenCount() {
			group = append(group, file)
		}
	}
	if len(group) == 0 {
		return errors.New("未检测到显示器。")
	}
	group[0] = file
	return restoreSet(group)
}
