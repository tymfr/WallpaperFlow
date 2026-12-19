// Command version adds a Win32 VERSIONINFO resource before code signing.
// It is a build tool. The installed app does not include it.
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

func text16(s string) []byte {
	encoded := utf16.Encode([]rune(s))
	b := make([]byte, 2*(len(encoded)+1))
	for i, v := range encoded {
		binary.LittleEndian.PutUint16(b[i*2:], v)
	}
	return b
}
func align(b []byte) []byte {
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}
func block(name string, kind uint16, value []byte, children ...[]byte) []byte {
	b := make([]byte, 6)
	n := len(value)
	if kind == 1 {
		n /= 2
	}
	binary.LittleEndian.PutUint16(b[2:], uint16(n))
	binary.LittleEndian.PutUint16(b[4:], kind)
	b = append(align(append(b, text16(name)...)), value...)
	for _, child := range children {
		b = append(align(b), child...)
	}
	if len(b) > 65535 {
		panic("VERSIONINFO block too large")
	}
	binary.LittleEndian.PutUint16(b, uint16(len(b)))
	return b
}
func versionInfo(version string) ([]byte, error) {
	plain, beta, preview := strings.Cut(version, "-beta.")
	fields := strings.Split(plain, ".")
	if len(fields) != 3 {
		return nil, fmt.Errorf("invalid version %q", version)
	}
	if preview {
		fields = append(fields, beta)
	}
	v := [4]uint32{0, 0, 0, 99}
	for i, f := range fields {
		x, err := strconv.ParseUint(f, 10, 16)
		if err != nil || i == 3 && x >= 99 {
			return nil, fmt.Errorf("invalid version %q", version)
		}
		v[i] = uint32(x)
	}
	flags := uint32(0)
	if preview {
		flags = 2
	}
	a, b := v[0]<<16|v[1], v[2]<<16|v[3]
	fixed := []uint32{0xFEEF04BD, 0x00010000, a, b, a, b, 0x3f, flags, 0x00040004, 1, 0, 0, 0}
	words := make([]byte, len(fixed)*4)
	for i, value := range fixed {
		binary.LittleEndian.PutUint32(words[4*i:], value)
	}
	var values [][]byte
	for _, kv := range [][2]string{
		{"CompanyName", "WallpaperFlow"}, {"ProductName", "拾景 · WallpaperFlow"},
		{"FileDescription", "拾景 · WallpaperFlow"}, {"InternalName", "WallpaperFlow"},
		{"OriginalFilename", "PhotoRotator.exe"}, {"ProductVersion", version}, {"FileVersion", version},
	} {
		values = append(values, block(kv[0], 1, text16(kv[1])))
	}
	stringsInfo := block("StringFileInfo", 1, nil, block("080404b0", 1, nil, values...), block("040904b0", 1, nil, values...))
	translations := block("VarFileInfo", 1, nil, block("Translation", 0, []byte{4, 8, 0xb0, 4, 9, 4, 0xb0, 4}))
	return block("VS_VERSION_INFO", 0, words, stringsInfo, translations), nil
}
func addVersionResource(path, version string) error {
	resource, err := versionInfo(version)
	if err != nil {
		return err
	}
	filename, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	kernel := windows.NewLazySystemDLL("kernel32.dll")
	h, _, err := kernel.NewProc("BeginUpdateResourceW").Call(uintptr(unsafe.Pointer(filename)), 0)
	if h == 0 {
		return err
	}
	end := kernel.NewProc("EndUpdateResourceW")
	ok, _, err := kernel.NewProc("UpdateResourceW").Call(h, 16, 1, 0, uintptr(unsafe.Pointer(&resource[0])), uintptr(len(resource)))
	if ok == 0 {
		end.Call(h, 1)
		return err
	}
	ok, _, err = end.Call(h, 0)
	runtime.KeepAlive(resource)
	if ok == 0 {
		return err
	}
	return nil
}
func verifyIcons(path string) error {
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_AS_DATAFILE|windows.LOAD_LIBRARY_AS_IMAGE_RESOURCE)
	if err != nil {
		return err
	}
	defer windows.FreeLibrary(h)
	user := windows.NewLazySystemDLL("user32.dll")
	for _, size := range []uintptr{16, 20, 24, 32, 40, 48, 64, 128, 256} {
		icon, _, e := user.NewProc("LoadImageW").Call(uintptr(h), 101, 1, size, size, 0)
		if icon == 0 {
			return fmt.Errorf("missing %dpx icon: %w", size, e)
		}
		user.NewProc("DestroyIcon").Call(icon)
	}
	return nil
}

func main() {
	if len(os.Args) != 3 {
		panic("usage: version EXE VERSION")
	}
	if err := writeVersion(os.Args[1], os.Args[2]); err != nil {
		panic(err)
	}
}
