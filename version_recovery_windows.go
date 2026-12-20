package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"photo-rotator/internal/release"
	"strconv"
	"strings"
)

type previousBuild struct{ Version, Digest string }

func previousPath(base string) (string, error) {
	dir := filepath.Join(base, "Fallback", "Previous")
	if !privacyLocalPath(dir) {
		return "", errLocalOnly
	}
	return dir, nil
}

// Cache a byte-for-byte copy of the running image before the MSI update.
// The record never accepts a command line or an executable path.
func rememberVersion() error {
	if !localProtection.Load() || appBase == "" {
		return errLocalOnly
	}
	if _, err := os.Stat(portablePath()); err == nil {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	src, err := os.Open(exe)
	if err != nil {
		return err
	}
	defer src.Close()
	dir, err := previousPath(appBase)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if !privacyLocalPath(dir) || safeFolder(dir) != nil {
		return errLocalOnly
	}
	tmp, err := os.CreateTemp(dir, "version-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(tmp, h), src)
	if ce := tmp.Close(); err == nil {
		err = ce
	}
	if err != nil {
		return err
	}
	item := previousBuild{productVersion, fmt.Sprintf("%x", h.Sum(nil))}
	if err = os.Rename(tmp.Name(), filepath.Join(dir, "PhotoRotator.exe")); err != nil {
		return err
	}
	marker := filepath.Join(dir, "portable.flag")
	if !privacyLocalPath(marker) {
		return errLocalOnly
	}
	if err = os.WriteFile(marker, nil, 0600); err != nil {
		return err
	}
	return atomicJSON(dataPath("previous-build.json"), item)
}
func verifiedPrevious() (string, previousBuild, error) {
	var item previousBuild
	dir, e := previousPath(appBase)
	if e != nil {
		return "", item, e
	}
	exe := filepath.Join(dir, "PhotoRotator.exe")
	marker := filepath.Join(dir, "portable.flag")
	st, err := os.Lstat(marker)
	if err != nil || !st.Mode().IsRegular() || st.Size() != 0 || !privacyLocalPath(exe) || !privacyLocalPath(marker) || safeFolder(dir) != nil {
		return "", item, errors.New("找不到独立的旧版程序。")
	}
	raw, e := os.ReadFile(dataPath("previous-build.json"))
	if e != nil || !strings.HasPrefix(string(raw), privateHeader) || readJSON("previous-build.json", &item) != nil || item.Version == "" || item.Version == productVersion || release.VerifyFile(exe, item.Digest) != nil {
		return "", item, errors.New("旧版校验失败，保留当前版本。")
	}
	return exe, item, nil
}
func rollbackAction() error {
	_, item, err := verifiedPrevious()
	if err != nil {
		return openFallback()
	}
	if privateMode() || !albumConfirm(productCenterWindow(), fmt.Sprintf("关闭拾景并启动 %s？旧版使用独立配置，不覆盖当前图库。下次从原快捷方式启动仍使用本版。", item.Version)) {
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err = exec.Command(exe, "--previous", strconv.Itoa(os.Getpid())).Start(); err != nil {
		return err
	}
	user.NewProc("PostMessageW").Call(mainWindow, wmCommand, idQuit, 0)
	return nil
}
func runPrevious(pid string) error {
	n, err := strconv.ParseUint(pid, 10, 32)
	if err != nil || n == 0 {
		return errors.New("无效的回退请求。")
	}
	base, e := dataDir()
	if e != nil || !privacyLocalPath(base) {
		return errLocalOnly
	}
	appBase = base
	if h, e := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(n)); e == nil {
		defer windows.CloseHandle(h)
		if state, err := windows.WaitForSingleObject(h, 60000); err != nil || state != 0 {
			return errors.New("当前版本仍在运行，已取消回退。")
		}
	}
	exe, _, e := verifiedPrevious()
	if e != nil {
		return e
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	return cmd.Start()
}

// Use an abnormal exit marker only after acquiring the per-user instance
// lock. Leave restart handling to the existing resumable job and AI queues.
func sessionMarker(base string) func() {
	marker := filepath.Join(base, "session-active.dat")
	if !localProtection.Load() || !privacyLocalPath(marker) {
		return func() {}
	}
	if _, err := os.Stat(marker); err == nil {
		logEvent(base, "WARN", "unclean.shutdown")
		if loadWarning == "" {
			loadWarning = "上次会话意外结束，已检查配置。未完成的任务将按保存的状态恢复。"
		}
	}
	if writePrivateBytes(marker, []byte(productVersion), false) != nil {
		return func() {}
	}
	return func() { _ = os.Remove(marker) }
}
