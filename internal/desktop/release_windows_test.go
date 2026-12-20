package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"photo-rotator/internal/release"
)

func TestReleaseDialog(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const class = "WallpaperFlowTestRelease"
	if err := register(class, releaseProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0x80, class, title, wsPopup|0x02000000, -18000, -18000, 610, 368, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupRelease(h)
	dir := t.TempDir()
	source := filepath.Join(dir, "WallpaperFlow.json")
	payload := []byte("Sample")
	item := release.Manifest{Product: "WallpaperFlow", Version: "254.9.0", File: "WallpaperFlow-254.9.0-x64.msi", SHA256: fmt.Sprintf("%x", sha256.Sum256(payload))}
	data, err := json.Marshal(item)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(source, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, item.File), payload, 0600); err != nil {
		t.Fatal(err)
	}
	setText(releaseForm.source, source)
	send(h, wmCommand, releaseCheck, 0)
	deadline := time.Now().Add(5 * time.Second)
	for releaseForm.pending != nil && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
		send(h, wmTimer, 1, 0)
	}
	if releaseForm.pending != nil || releaseForm.packagePath != filepath.Join(dir, item.File) || !strings.Contains(editText(releaseForm.status), item.Version) {
		t.Fatal(editText(releaseForm.status))
	}
	setText(releaseForm.source, filepath.Join(dir, "missing.json"))
	send(h, wmCommand, releaseCheck, 0)
	if releaseForm.packagePath != "" {
		t.Fatal("stale package enabled after selecting another feed")
	}
}
