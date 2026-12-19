// Add the same icon to Explorer, the taskbar and the notification area.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"golang.org/x/sys/windows"
	"image/png"
	"os"
	"path/filepath"
	"photo-rotator/internal/art"
	"syscall"
	"time"
	"unsafe"
)

func main() {
	if len(os.Args) != 2 {
		panic("expected a build path")
	}
	if err := addIcons(os.Args[1]); err != nil {
		panic(err)
	}
}

func busy(err error) bool {
	return errors.Is(err, windows.ERROR_OPEN_FAILED) || errors.Is(err, windows.ERROR_ACCESS_DENIED) || errors.Is(err, windows.ERROR_SHARING_VIOLATION)
}

// UpdateResource can fail even at commit when the fresh link is still
// being inspected. Always start a retry from the untouched linker output.
func addIcons(target string) error {
	src, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	for i := 0; ; i++ {
		err = stageIcons(target, src, time.Duration(i)*200*time.Millisecond)
		if i >= 5 || !busy(err) {
			return err
		}
		time.Sleep((50 << i) * time.Millisecond)
	}
}
func stageIcons(target string, src []byte, settle time.Duration) error {
	f, err := os.CreateTemp(filepath.Dir(target), ".wf-icon-*.exe")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	_, err = f.Write(src)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	// Give scanners time to release a freshly written build before retrying.
	time.Sleep(settle)
	if err = writeIcons(name); err != nil {
		return err
	}
	for i := 0; ; i++ {
		err = os.Rename(name, target)
		if i >= 5 || !busy(err) {
			return err
		}
		time.Sleep((25 << i) * time.Millisecond)
	}
}
func writeIcons(file string) error {
	path, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	k := syscall.NewLazyDLL("kernel32.dll")
	handle, _, err := k.NewProc("BeginUpdateResourceW").Call(uintptr(unsafe.Pointer(path)), 0)
	if handle == 0 {
		return err
	}
	defer func() {
		if handle != 0 {
			k.NewProc("EndUpdateResourceW").Call(handle, 1)
		}
	}()
	put := func(kind, id uintptr, data []byte) error {
		ok, _, err := k.NewProc("UpdateResourceW").Call(handle, kind, id, 0, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
		if ok == 0 {
			return err
		}
		return nil
	}
	sizes := []int{16, 20, 24, 32, 40, 48, 64, 128, 256}
	group := []byte{0, 0, 1, 0, byte(len(sizes)), 0}
	for i, size := range sizes {
		var buf bytes.Buffer
		if err := png.Encode(&buf, art.Render(size, size)); err != nil {
			return err
		}
		if err := put(3, uintptr(i+1), buf.Bytes()); err != nil {
			return err
		}
		group = append(group, byte(size), byte(size), 0, 0, 1, 0, 32, 0)
		group = binary.LittleEndian.AppendUint32(group, uint32(buf.Len()))
		group = binary.LittleEndian.AppendUint16(group, uint16(i+1))
	}
	if err := put(14, 101, group); err != nil {
		return err
	}
	ok, _, err := k.NewProc("EndUpdateResourceW").Call(handle, 0)
	handle = 0
	if ok == 0 {
		return err
	}
	return nil
}
