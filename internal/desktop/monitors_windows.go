package desktop

import (
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// IDesktopWallpaper is apartment-bound. All calls run on the Win32 UI thread.
type desktopWallpaper struct {
	methods *struct {
		query, addRef, release             uintptr
		set, get, monitorID, count, bounds uintptr
	}
}
type monitor struct {
	id     string
	bounds rect
}

func hresult(op string, hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s失败 (0x%08X)", op, uint32(hr))
	}
	return nil
}

func connectWallpaper() (*desktopWallpaper, error) {
	cls, err := windows.GUIDFromString("{C2CF3110-460E-4FC1-B9D0-8A1C0C9CC4BD}")
	if err != nil {
		return nil, err
	}
	iid, err := windows.GUIDFromString("{B92B56A9-8B55-4E14-9A89-0199BBB6F93B}")
	if err != nil {
		return nil, err
	}
	var d *desktopWallpaper
	hr, _, _ := syscall.NewLazyDLL("ole32.dll").NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&cls)), 0, 5, uintptr(unsafe.Pointer(&iid)), uintptr(unsafe.Pointer(&d)))
	return d, hresult("连接 Windows 壁纸服务", hr)
}

func (d *desktopWallpaper) close() { syscall.SyscallN(d.methods.release, uintptr(unsafe.Pointer(d))) }

func (d *desktopWallpaper) monitors() ([]monitor, error) {
	var count uint32
	hr, _, _ := syscall.SyscallN(d.methods.count, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&count)))
	if err := hresult("获取屏幕数量", hr); err != nil {
		return nil, err
	}
	var out []monitor
	for i := uint32(0); i < count; i++ {
		var id *uint16
		hr, _, _ = syscall.SyscallN(d.methods.monitorID, uintptr(unsafe.Pointer(d)), uintptr(i), uintptr(unsafe.Pointer(&id)))
		if err := hresult("读取显示器", hr); err != nil {
			return nil, err
		}
		var r rect
		hr, _, _ = syscall.SyscallN(d.methods.bounds, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(id)), uintptr(unsafe.Pointer(&r)))
		name := windows.UTF16PtrToString(id)
		windows.CoTaskMemFree(unsafe.Pointer(id))
		if hr == 0 && r.Right > r.Left && r.Bottom > r.Top {
			out = append(out, monitor{name, r})
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("未检测到活动显示器")
	}
	slices.SortFunc(out, func(a, b monitor) int {
		if a.bounds.Left != b.bounds.Left {
			return int(a.bounds.Left - b.bounds.Left)
		}
		return int(a.bounds.Top - b.bounds.Top)
	})
	return out, nil
}

func (d *desktopWallpaper) get(id string) (string, error) {
	var path *uint16
	hr, _, _ := syscall.SyscallN(d.methods.get, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(wide(id))), uintptr(unsafe.Pointer(&path)))
	if err := hresult("读取显示器壁纸", hr); err != nil {
		return "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path), nil
}

func (d *desktopWallpaper) set(id, path string) error {
	var target *uint16
	if id != "" {
		target = wide(id)
	}
	hr, _, _ := syscall.SyscallN(d.methods.set, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(target)), uintptr(unsafe.Pointer(wide(path))))
	runtime.KeepAlive(target)
	return hresult("设置显示器壁纸", hr)
}

func detectMonitors() ([]monitor, error) {
	d, err := connectWallpaper()
	if err != nil {
		return nil, err
	}
	defer d.close()
	return d.monitors()
}

var applyGroup = writeGroup

func writeGroup(screens []monitor, paths []string) error {
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			return err
		}
	}
	if len(paths) == 1 && len(screens) == 0 {
		return applyWallpaper(paths[0])
	}
	if len(paths) != 1 && len(paths) != len(screens) {
		return fmt.Errorf("显示器数量已改变")
	}
	d, err := connectWallpaper()
	if err != nil {
		return err
	}
	defer d.close()
	if len(paths) == 1 {
		return d.set("", paths[0])
	}
	old := make([]string, len(paths))
	for i, m := range screens {
		old[i], err = d.get(m.id)
		if err != nil {
			return err
		}
	}
	for i, m := range screens {
		if strings.EqualFold(old[i], paths[i]) {
			continue
		}
		if err = d.set(m.id, paths[i]); err != nil {
			for j := 0; j < i; j++ {
				if old[j] != "" {
					d.set(screens[j].id, old[j])
				}
			}
			return err
		}
	}
	return nil
}
