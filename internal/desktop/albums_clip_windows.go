package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

func openOriginal(path string) error {
	if !filepath.IsAbs(path) || !photoFile(path) || vaultHidden(path) || privateInput(path) != nil {
		return fmt.Errorf("请选择本地图片。")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("原图已移动或不可用。")
	}
	result, _, _ := shell.NewProc("ShellExecuteW").Call(gallery.window, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(path))), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf("无法打开原图。")
	}
	return nil
}

func clipboardData(path string, file bool) ([]uint16, uintptr, error) {
	words, err := syscall.UTF16FromString(path)
	if err != nil {
		return nil, 0, err
	}
	if !file {
		return words, 13, nil
	} // CF_UNICODETEXT
	// DROPFILES followed by a double-NUL terminated UTF-16 filename list.
	block := make([]uint16, 10)
	block[0], block[8] = 20, 1
	return append(append(block, words...), 0), 15, nil
}
func albumClipboard(h uintptr, path string, file bool) error {
	if vaultHidden(path) || privateInput(path) != nil {
		return errLocalOnly
	}
	return localClipboard(h, path, file)
}

// Do not let private text, including LAN pairing codes, sync to the cloud or history.
func localClipboard(h uintptr, path string, file bool) error {
	words, format, err := clipboardData(path, file)
	if err != nil {
		return err
	}
	handle, _, err := kernel.NewProc("GlobalAlloc").Call(2, uintptr(len(words)*2))
	if handle == 0 {
		return err
	}
	defer func() {
		if handle != 0 {
			kernel.NewProc("GlobalFree").Call(handle)
		}
	}()
	address, _, err := kernel.NewProc("GlobalLock").Call(handle)
	if address == 0 {
		return err
	}
	ptr := *(**uint16)(unsafe.Pointer(&address))
	copy(unsafe.Slice(ptr, len(words)), words)
	kernel.NewProc("GlobalUnlock").Call(handle)
	if ok, _, err := user.NewProc("OpenClipboard").Call(h); ok == 0 {
		return err
	}
	defer user.NewProc("CloseClipboard").Call()
	if ok, _, err := user.NewProc("EmptyClipboard").Call(); ok == 0 {
		return err
	}
	for _, key := range []string{"CanUploadToCloudClipboard", "CanIncludeInClipboardHistory"} {
		tag, _, e := user.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(wide(key))))
		if tag == 0 {
			return e
		}
		data, _, e := kernel.NewProc("GlobalAlloc").Call(0x42, 4)
		if data == 0 {
			return e
		}
		if ok, _, e := user.NewProc("SetClipboardData").Call(tag, data); ok == 0 {
			kernel.NewProc("GlobalFree").Call(data)
			return e
		}
	}
	if ok, _, err := user.NewProc("SetClipboardData").Call(format, handle); ok == 0 {
		return err
	}
	handle = 0
	return nil
}
