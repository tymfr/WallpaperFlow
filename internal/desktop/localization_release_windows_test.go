package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"photo-rotator/internal/release"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"
)

func TestOfflineReleaseHistory(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	old := appearance
	defer func() { appearance = old }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowTestOfflineReleaseHistory"
	if err := register(cls, releaseProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	if len(releaseHistory) < 2 || releaseHistory[0].version != productVersion {
		t.Fatal("missing current release notes")
	}
	for lang, tag := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Run(tag, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			appearance.Language = lang
			h, err := createWindow(0x80, cls, "拾景 · 版本与更新", wsPopup|0x02000000, -18000, -18000, releaseWidth, releaseHeight, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer user.NewProc("DestroyWindow").Call(h)
			setupRelease(h)
			if editText(releaseForm.versions) != productVersion || releaseForm.pending != nil {
				t.Fatal("opening history should not start an update check")
			}
			if got := editText(releaseForm.history); !strings.Contains(got, []string{"离线查看", "離線查看", "offline"}[lang]) {
				t.Fatalf("history localization: %q", got)
			}
			for i, entry := range releaseHistory {
				setSelection(releaseForm.versions, i)
				send(h, wmCommand, releaseVersions|1<<16, releaseForm.versions)
				got := editText(releaseForm.history)
				if got != entry.notes() || editText(releaseForm.versions) != entry.version || releaseForm.pending != nil {
					t.Fatalf("selected version %d: %q", i, got)
				}
				if lang == 2 && strings.IndexFunc(got, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
					t.Fatalf("untranslated notes %s", got)
				}
			}
			if lang == 2 {
				for _, c := range []uintptr{h, releaseForm.browse, releaseForm.check, releaseForm.install, releaseForm.status} {
					got := editText(c)
					if got == "" || strings.IndexFunc(got, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
						t.Fatalf("untranslated caption %s", got)
					}
				}
			}
			dir := filepath.Join(t.TempDir(), "选择清单 & 语言")
			if err = os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(dir, "WallpaperFlow.json")
			setText(releaseForm.source, source)
			run := func() string {
				t.Helper()
				send(h, wmCommand, releaseCheck, 0)
				if releaseForm.pending == nil || editText(releaseForm.status) != tr("正在检查更新清单和安装包…") || releaseForm.packagePath != "" {
					t.Fatal("check did not reset previous result")
				}
				deadline := time.Now().Add(5 * time.Second)
				for releaseForm.pending != nil && time.Now().Before(deadline) {
					time.Sleep(time.Millisecond)
					send(h, wmTimer, 1, 0)
				}
				if releaseForm.pending != nil || editText(releaseForm.source) != source {
					t.Fatal("check timed out or changed path")
				}
				return editText(releaseForm.status)
			}
			if got := run(); got != tr("找不到更新清单或安装包，请确认两个文件位于同一文件夹。") {
				t.Fatal(got)
			}
			payload := []byte("test")
			var major int
			if _, err := fmt.Sscanf(productVersion, "%d.", &major); err != nil {
				t.Fatal(err)
			}
			future := fmt.Sprintf("%d.0.0", major+1)
			m := release.Manifest{Product: "WallpaperFlow", Version: future, File: "WallpaperFlow-" + future + "-x64.msi", SHA256: fmt.Sprintf("%x", sha256.Sum256(payload)), Notes: "选择清单 & 发布说明 %s"}
			b, _ := json.Marshal(m)
			if err = os.WriteFile(source, b, 0600); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, m.File)
			if err = os.WriteFile(file, payload, 0600); err != nil {
				t.Fatal(err)
			}
			if got := run(); !strings.Contains(got, m.Notes) || !strings.Contains(got, "SHA-256") || releaseForm.packagePath != file || !strings.Contains(releasePrompt(file), file) {
				t.Fatalf("lost path or notes: %s", got)
			}
			// A scanner can briefly hold the new MSI without write sharing.
			deadline := time.Now().Add(2 * time.Second)
			for {
				err = os.WriteFile(file, []byte("changed"), 0600)
				if err == nil {
					break
				}
				if !errors.Is(err, syscall.Errno(32)) || time.Now().After(deadline) {
					t.Fatal(err)
				}
				time.Sleep(25 * time.Millisecond)
			}
			if got := run(); !strings.Contains(got, []string{"拒绝更新", "拒絕更新", "Update blocked"}[lang]) || releaseForm.packagePath != "" {
				t.Fatal(got)
			}
			if ok, _, _ := user.NewProc("IsWindowEnabled").Call(releaseForm.install); ok != 0 {
				t.Fatal("tampered package enabled")
			}
		})
	}
}

func TestReleaseErrorText(t *testing.T) {
	old := appearance
	defer func() { appearance = old }()
	appearance.Language = 2
	for _, reason := range []string{"无效的拾景更新清单", "不支持的版本格式", "无效的安装包文件", "请使用本机安装包", "安装包名称与版本不符", "清单中的 SHA-256 无效", "请选择本机更新清单", "只允许 HTTPS 发布源", "更新文件过大", "数字签名验证失败：0x123", "更新目录不可用"} {
		got := releaseFailure(errors.New(reason))
		if strings.Contains(got, reason) || !strings.Contains(got, "Update check failed") {
			t.Fatal(got)
		}
	}
	if got := (releaseResult{}).message(); !strings.Contains(got, "latest") {
		t.Fatal(got)
	}
	r := releaseResult{online: true, result: release.Result{Newer: true, Manifest: release.Manifest{Version: "9.0.0"}}}
	if got := r.message(); !strings.Contains(got, "signature verified") {
		t.Fatal(got)
	}
}
