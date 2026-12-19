package main

import (
	"encoding/binary"
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsVersionBlock(t *testing.T) {
	for _, v := range []string{"1.0.0-beta.1", "2.3.4"} {
		block, err := versionInfo(v)
		if err != nil || int(binary.LittleEndian.Uint16(block)) != len(block) {
			t.Fatal(v, err)
		}
		for key, want := range map[string]string{"ProductName": "拾景 · WallpaperFlow", "FileDescription": "拾景 · WallpaperFlow", "ProductVersion": v, "FileVersion": v} {
			for _, lang := range []string{"080404b0", "040904b0"} {
				var ptr *uint16
				var length uint32
				err := windows.VerQueryValue(unsafe.Pointer(&block[0]), "\\StringFileInfo\\"+lang+"\\"+key, unsafe.Pointer(&ptr), &length)
				if err != nil || ptr == nil || length == 0 {
					t.Fatal(v, key, lang, err)
				}
				got := windows.UTF16ToString(unsafe.Slice(ptr, length))
				if got != want {
					t.Fatalf("%s = %q, want %q", key, got, want)
				}
			}
		}
		runtime.KeepAlive(block)
	}
	for _, v := range []string{"1", "65536.0.1", "1.0.0-beta.99", "2.2.a"} {
		if _, err := versionInfo(v); err == nil {
			t.Errorf("accepted %s", v)
		}
	}
}
