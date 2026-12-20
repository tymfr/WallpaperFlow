package main

import (
	"bytes"
	"debug/buildinfo"
	"debug/pe"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
)

// EndUpdateResourceW inserts .rsrc before .reloc, moving the final .symtab,
// but leaves the COFF file offset at the original pre-resource location.
// Leave other readable project layouts unchanged. Only repair the known
// stripped section layout when a stale symbol pointer is detected.
func normalizeProjectCOFF(image []byte) (err error) {
	invalid := errors.New("unsupported WallpaperFlow build layout")
	le := binary.LittleEndian
	if len(image) < 96 || string(image[:2]) != "MZ" {
		return invalid
	}
	peStart := int64(le.Uint32(image[0x3c:]))
	if peStart < 64 || peStart+24+240 > int64(len(image)) || string(image[peStart:peStart+4]) != "PE\x00\x00" {
		return invalid
	}
	coff := image[peStart+4 : peStart+24]
	count := int(le.Uint16(coff[2:]))
	if le.Uint16(coff) != pe.IMAGE_FILE_MACHINE_AMD64 || count < 1 || count > 96 ||
		le.Uint16(coff[16:]) != 240 ||
		le.Uint16(coff[18:])&(pe.IMAGE_FILE_EXECUTABLE_IMAGE|pe.IMAGE_FILE_DLL) != pe.IMAGE_FILE_EXECUTABLE_IMAGE {
		return invalid
	}
	opt := image[peStart+24 : peStart+24+240]
	if le.Uint16(opt) != 0x20b || le.Uint16(opt[68:]) != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI ||
		le.Uint32(opt[108:]) != 16 || le.Uint64(opt[112+8*pe.IMAGE_DIRECTORY_ENTRY_SECURITY:]) != 0 {
		return invalid
	}

	old := le.Uint32(coff[8:])
	sections := int(peStart) + 24 + 240
	if sections+count*40 > len(image) {
		return invalid
	}
	stale := false
	for i := range count {
		sh := image[sections+i*40:][:40]
		if string(sh[:8]) == ".symtab\x00" && old != 0 && old != le.Uint32(sh[20:]) {
			stale = true
		}
	}
	if !stale {
		return verifyProject(image)
	}
	if count != 9 || le.Uint32(coff[12:]) != 0 {
		return invalid
	}
	// Never let debug/pe read an arbitrary length at the old offset.
	defer func() {
		if err != nil {
			le.PutUint32(coff[8:], old)
		}
	}()
	le.PutUint32(coff[8:], 0)
	file, err := pe.NewFile(bytes.NewReader(image))
	if err != nil {
		return err
	}
	defer file.Close()
	hdr, ok := file.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || hdr.FileAlignment != 512 || hdr.SizeOfHeaders < uint32(peStart)+24+240+9*40 {
		return invalid
	}
	next := uint64(hdr.SizeOfHeaders)
	for i, name := range []string{".text", ".rdata", ".data", ".pdata", ".xdata", ".idata", ".rsrc", ".reloc", ".symtab"} {
		section := file.Sections[i]
		if section.Name != name || uint64(section.Offset) != next || section.Size == 0 || section.Size%512 != 0 || section.NumberOfRelocations != 0 {
			return invalid
		}
		next += uint64(section.Size)
		if next > uint64(len(image)) {
			return invalid
		}
	}
	sym := file.Section(".symtab")
	rsrc := file.Section(".rsrc")
	if next != uint64(len(image)) || sym.VirtualSize != 4 || sym.Size != 512 ||
		old != sym.Offset-rsrc.Size ||
		le.Uint32(image[sym.Offset:]) != 4 || !bytes.Equal(image[sym.Offset+4:], make([]byte, 508)) {
		return invalid
	}
	le.PutUint32(coff[8:], sym.Offset)
	return verifyProject(image)
}

func verifyProject(image []byte) error {
	// This is also the reader used by go version -m. Reject unrelated modules
	// even if they happen to use the same PE layout and section order.
	info, err := buildinfo.Read(bytes.NewReader(image))
	if err != nil {
		return fmt.Errorf("unreadable Go build information: %w", err)
	}
	if info.Path != "photo-rotator/cmd/wallpaperflow" || info.Main.Path != "photo-rotator" {
		return errors.New("unexpected Go module")
	}
	required := map[string]string{"GOOS": "windows", "GOARCH": "amd64", "-compiler": "gc", "-buildmode": "exe"}
	for _, setting := range info.Settings {
		if want, ok := required[setting.Key]; ok && want == setting.Value {
			delete(required, setting.Key)
		}
	}
	if len(required) != 0 {
		return errors.New("unexpected Go build settings")
	}
	return nil
}

// Validate before and after resource insertion. Publish atomically only after
// Go metadata and the existing application icon both pass verification.
func writeVersion(path, version string) error {
	if !strings.EqualFold(filepath.Base(path), "PhotoRotator.exe") {
		return errors.New("expected PhotoRotator.exe")
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Size() > 128<<20 {
		return errors.New("expected a regular build file")
	}
	original, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err = normalizeProjectCOFF(bytes.Clone(original)); err != nil {
		return err
	}
	// Windows can briefly lock a new image during the resource update as well
	// as at final rename. Retry from an untouched copy, never a partial edit.
	for i := 0; i < 5; i++ {
		err = stampCopy(path, version, original, st.Mode())
		if !errors.Is(err, windows.ERROR_OPEN_FAILED) && !errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			return err
		}
		if i < 4 {
			time.Sleep(time.Duration(i+1) * 100 * time.Millisecond)
		}
	}
	return fmt.Errorf("could not publish version resource: %w", err)
}

func stampCopy(path, version string, original []byte, mode os.FileMode) error {
	stage, err := os.CreateTemp(filepath.Dir(path), ".wf-version-*.exe")
	if err != nil {
		return err
	}
	name := stage.Name()
	defer os.Remove(name)
	_, err = stage.Write(original)
	if closeErr := stage.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = addVersionResource(name, version); err != nil {
		return err
	}
	updated, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	if err = normalizeProjectCOFF(updated); err != nil {
		return err
	}
	if err = os.WriteFile(name, updated, mode); err != nil {
		return err
	}
	if err = verifyIcons(name); err != nil {
		return err
	}
	// Keep the verified image while a scanner or the shell briefly holds it.
	// Regenerating it on each rename attempt can trigger another scan.
	return publishVersion(name, path, os.Rename)
}

func publishVersion(src, dst string, rename func(string, string) error) error {
	for attempt := 0; ; attempt++ {
		err := rename(src, dst)
		if attempt >= 6 || !(errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
			return err
		}
		time.Sleep((25 << attempt) * time.Millisecond)
	}
}
