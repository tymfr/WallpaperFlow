//go:build packaged

package desktop

import (
	"archive/zip"
	"debug/buildinfo"
	"debug/pe"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Check the actual build, after resource insertion and optional signing. The
// Windows APIs loaded dynamically are exercised by their own integration tests.
func TestPackagedBinary(t *testing.T) {
	dir := os.Getenv("WF_RELEASE_STAGE")
	if dir == "" {
		dir = fixturePath("dist")
	}
	file := filepath.Join(dir, "PhotoRotator.exe")
	meta, err := buildinfo.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if meta.Path != "photo-rotator/cmd/wallpaperflow" || meta.Main.Path != "photo-rotator" {
		t.Fatal("unexpected main module", meta.Path)
	}
	f, err := pe.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	hdr, ok := f.OptionalHeader.(*pe.OptionalHeader64)
	if !ok || hdr.Subsystem != pe.IMAGE_SUBSYSTEM_WINDOWS_GUI || f.Machine != pe.IMAGE_FILE_MACHINE_AMD64 {
		t.Fatal("not a Windows x64 GUI binary")
	}
	imports, err := f.ImportedSymbols()
	if err != nil || len(imports) == 0 {
		t.Fatal("missing import table", err)
	}
	for _, sym := range imports {
		_, dll, found := strings.Cut(sym, ":")
		if !found || !strings.EqualFold(dll, "kernel32.dll") {
			t.Fatal("review new static dependency", sym)
		}
	}
	z, err := zip.OpenReader(filepath.Join(dir, "WallpaperFlow-portable.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var programs, docs uint64
	for _, entry := range z.File {
		switch entry.Name {
		case "PhotoRotator.exe", "PhotoRotator.scr":
			programs += entry.UncompressedSize64
		case "portable.flag":
			if entry.UncompressedSize64 != 0 {
				t.Fatal("nonempty portable flag")
			}
		default:
			if filepath.Base(entry.Name) != entry.Name || !(strings.HasSuffix(entry.Name, ".md") || strings.HasSuffix(entry.Name, ".png")) {
				t.Fatal("unexpected bundled file", entry.Name)
			}
			docs += entry.UncompressedSize64
		}
	}
	t.Logf("%s %s, GUI x64, %d static imports all from kernel32.dll", meta.Path, meta.GoVersion, len(imports))
	t.Logf("unpacked file bytes: EXE + SCR %d, documentation and screenshots %d, total %d", programs, docs, programs+docs)
}
