package main

import (
	"bytes"
	"crypto/sha256"
	"debug/buildinfo"
	"debug/pe"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func iconsIn(t *testing.T, path string) [10][32]byte {
	t.Helper()
	h, err := windows.LoadLibraryEx(path, 0, windows.LOAD_LIBRARY_AS_DATAFILE|windows.LOAD_LIBRARY_AS_IMAGE_RESOURCE)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.FreeLibrary(h)
	var hashes [10][32]byte
	for i := range hashes {
		kind, id := windows.RT_ICON, windows.ResourceID(i)
		if i == 0 {
			kind, id = windows.RT_GROUP_ICON, 101
		}
		res, err := windows.FindResource(h, id, kind)
		if err != nil {
			t.Fatal(err)
		}
		b, err := windows.LoadResourceData(h, res)
		if err != nil || len(b) == 0 {
			t.Fatal("icon", id, err)
		}
		hashes[i] = sha256.Sum256(b)
	}
	return hashes
}

// Reproduce the real release sequence with a fresh unsigned build. Only
// the resource tools run; the generated application is never launched.
func TestProjectResourcesAndBuildInfo(t *testing.T) {
	path := filepath.Join(t.TempDir(), "PhotoRotator.exe")
	run := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("go", args...)
		cmd.Dir = filepath.Join("..", "..", "..")
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=windows", "GOARCH=amd64")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go %s: %v, %s", args[0], err, out)
		}
		return out
	}
	read := func() []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	run("build", "-trimpath", "-ldflags", "-H=windowsgui -s -w", "-o", path, "./cmd/wallpaperflow")
	before := run("version", "-m", path)
	// The unmodified linker output has no .rsrc and fewer sections. It
	// must remain valid without ever going through offset repair.
	linked := read()
	if err := normalizeProjectCOFF(linked); err != nil || !bytes.Equal(linked, read()) {
		t.Fatal("readable project rejected or changed", err)
	}
	run("run", "./cmd/icon", path)
	iconHashes := iconsIn(t, path)
	input := read()
	normalized := bytes.Clone(input)
	if err := normalizeProjectCOFF(normalized); err != nil {
		t.Fatal(err)
	}
	f, err := pe.NewFile(bytes.NewReader(normalized))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	symbols := f.Section(".symtab")
	if symbols == nil || symbols.Offset != f.PointerToSymbolTable || f.NumberOfSymbols != 0 {
		t.Fatal("COFF table is inconsistent")
	}
	le := binary.LittleEndian
	header := int(le.Uint32(input[0x3c:])) + 4
	pointer := header + 8
	want := bytes.Clone(input)
	le.PutUint32(want[pointer:], symbols.Offset)
	if !bytes.Equal(want, normalized) {
		t.Fatal("normalization changed more than the symbol offset")
	}
	if err = normalizeProjectCOFF(normalized); err != nil || !bytes.Equal(normalized, want) {
		t.Fatal("non-idempotent fix", err)
	}
	if err = writeVersion(path, "1.0.0-beta.2"); err != nil {
		t.Fatal(err)
	}
	if after := run("version", "-m", path); !bytes.Equal(before, after) {
		t.Fatalf("build info changed: %s", after)
	}
	if got := iconsIn(t, path); got != iconHashes {
		t.Fatal("application icons changed")
	}
	if info, err := buildinfo.ReadFile(path); err != nil || info.Path != "photo-rotator/cmd/wallpaperflow" {
		t.Fatal(info, err)
	}
	if err = writeVersion(path, "1.0.0-beta.2"); err != nil {
		t.Fatal("restamp", err)
	}
	if after := run("version", "-m", path); !bytes.Equal(before, after) {
		t.Fatalf("build info after repeat: %s", after)
	}

	// Check validation independently of the Windows resource updater. Each
	// rejected input must remain byte-for-byte intact, including the caller's buffer.
	cases := map[string]func([]byte) []byte{
		"truncated":  func(b []byte) []byte { return b[:len(b)-1] },
		"too-short":  func(b []byte) []byte { return b[:20] },
		"invalid-pe": func(b []byte) []byte { le.PutUint32(b[0x3c:], 0xffffffff); return b },
		"wrong-arch": func(b []byte) []byte { le.PutUint16(b[header:], pe.IMAGE_FILE_MACHINE_ARM64); return b },
		"dll": func(b []byte) []byte {
			le.PutUint16(b[header+18:], pe.IMAGE_FILE_DLL|pe.IMAGE_FILE_EXECUTABLE_IMAGE)
			return b
		},
		"with-symbols":      func(b []byte) []byte { le.PutUint32(b[header+12:], 1); return b },
		"unexpected-offset": func(b []byte) []byte { le.PutUint32(b[pointer:], 0xffffffff); return b },
		"signed": func(b []byte) []byte {
			le.PutUint32(b[header+20+112+8*pe.IMAGE_DIRECTORY_ENTRY_SECURITY:], uint32(len(b)-32))
			return b
		},
		"nonempty-table":  func(b []byte) []byte { le.PutUint32(b[symbols.Offset:], 8); return b },
		"nonzero-padding": func(b []byte) []byte { b[len(b)-1] = 1; return b },
		"overlay":         func(b []byte) []byte { return append(b, 1, 2, 3) },
		"other-project":   func(b []byte) []byte { return bytes.ReplaceAll(b, []byte("photo-rotator"), []byte("other-project")) },
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			malformed := change(bytes.Clone(input))
			copyBefore := bytes.Clone(malformed)
			if err := normalizeProjectCOFF(malformed); err == nil {
				t.Fatal("accepted unsupported image")
			}
			if !bytes.Equal(malformed, copyBefore) {
				t.Fatal("failed validation changed image")
			}
		})
	}
	// Keep the malformed fixture separate: the valid executable may still
	// be open as an image resource when the preceding icon check returns.
	path = filepath.Join(t.TempDir(), "PhotoRotator.exe")
	signed := cases["signed"](bytes.Clone(input))
	if err = os.WriteFile(path, signed, 0600); err != nil {
		t.Fatal(err)
	}
	if err = writeVersion(path, "1.0.0-beta.2"); err == nil || !bytes.Equal(signed, read()) {
		t.Fatal("invalid disk image was touched")
	}
}

func TestPublishVersionReusesVerifiedImage(t *testing.T) {
	attempts := 0
	err := publishVersion("verified", "destination", func(a, b string) error {
		attempts++
		if a != "verified" || b != "destination" {
			t.Fatal("changed target")
		}
		if attempts == 1 {
			return windows.ERROR_SHARING_VIOLATION
		}
		if attempts == 2 {
			return windows.ERROR_ACCESS_DENIED
		}
		return nil
	})
	if err != nil || attempts != 3 {
		t.Fatal(attempts, err)
	}
	attempts = 0
	err = publishVersion("a", "b", func(a, b string) error { attempts++; return windows.ERROR_FILE_NOT_FOUND })
	if err != windows.ERROR_FILE_NOT_FOUND || attempts != 1 {
		t.Fatal("retried permanent error", attempts, err)
	}
}
