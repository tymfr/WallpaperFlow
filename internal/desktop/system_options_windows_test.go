package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func TestResourceSummary(t *testing.T) {
	if n := cpuPercent(2*time.Second, 20000000, 4); n != 25 {
		t.Fatal("unexpected CPU", n)
	}
	if n := cpuPercent(0, 10, 4); n != 0 {
		t.Fatal(n)
	}
	before := resourceSummary()
	if !strings.Contains(before, "MB") || !strings.Contains(before, "CPU") {
		t.Fatal(before)
	}
	time.Sleep(1100 * time.Millisecond)
	after := resourceSummary()
	if !strings.Contains(after, "%") || !strings.Contains(after, "MB") {
		t.Fatal(after)
	}
	t.Log(after)
}

func TestLocalFileChoice(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "晨雾,山林 图片.jpg")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		kind, initial, name string
		save                bool
	}{
		{"image", path, filepath.Base(path), false},
		{"import", dir, "", false},
		{"export", dir, "相片轮换设置.json", true},
		{"export", filepath.Join(dir, "设置,备份.JSON"), "设置,备份.JSON", true},
	} {
		opt, err := makeFileChoice(tc.kind, tc.initial)
		if err != nil || opt.save != tc.save || opt.dir != dir || opt.name != tc.name || !strings.HasSuffix(opt.filter, "\x00\x00") {
			t.Fatal(tc, opt, err)
		}
	}
	if n := unsafe.Sizeof(localFileDialog{}); (unsafe.Sizeof(uintptr(0)) == 8 && n != 152) || (unsafe.Sizeof(uintptr(0)) == 4 && n != 88) {
		t.Fatalf("OPENFILENAMEW size %d", n)
	}
	if _, err := chooseLocalFile(0, "unknown", dir); err == nil {
		t.Fatal("unknown kind accepted")
	}
	if _, err := makeFileChoice("image", "bad\x00path"); err == nil {
		t.Fatal("NUL accepted")
	}
	if err := revealPhoto(filepath.Join(dir, "missing.jpg")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := revealPhoto(dir); err == nil {
		t.Fatal("directory accepted")
	}
}
