package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"photo-rotator/internal/release"
)

type previousBuild struct {
	Version, Digest string
	Staged          bool `json:",omitempty"`
}

// Two fixed slots keep the previous executable usable if an upgrade stops
// between staging the new image and publishing its protected descriptor.
// Descriptors without Staged use the original installer-compatible path.
func previousRecord() (previousBuild, error) {
	var item previousBuild
	path := dataPath("previous-build.json")
	if !privacyLocalPath(path) {
		return item, errLocalOnly
	}
	st, e := os.Lstat(path)
	if e != nil {
		return item, e
	}
	if !st.Mode().IsRegular() || st.Size() > 65536 {
		return item, errPrivateData
	}
	raw, e := os.ReadFile(path)
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) {
		return item, errPrivateData
	}
	plain, e := unprotectLocal(raw[len(privateHeader):])
	if e != nil {
		return item, e
	}
	defer clear(plain)
	if json.Unmarshal(plain, &item) != nil {
		return previousBuild{}, errPrivateData
	}
	return item, nil
}
func previousSlot(staged bool) (string, error) {
	dir, err := previousPath(appBase)
	if err != nil {
		return "", err
	}
	if staged {
		dir = filepath.Join(dir, "Staged")
	}
	if !privacyLocalPath(dir) {
		return "", errLocalOnly
	}
	return dir, nil
}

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
	prior, _ := previousRecord()
	staged := !prior.Staged
	dir, err := previousSlot(staged)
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
	if err == nil {
		err = tmp.Sync()
	}
	if ce := tmp.Close(); err == nil {
		err = ce
	}
	if err != nil {
		return err
	}
	item := previousBuild{Version: productVersion, Digest: fmt.Sprintf("%x", h.Sum(nil)), Staged: staged}
	marker := filepath.Join(dir, "portable.flag")
	candidate := filepath.Join(dir, "PhotoRotator.exe")
	if !privacyLocalPath(marker) || !privacyLocalPath(candidate) {
		return errLocalOnly
	}
	f, e := os.OpenFile(marker, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e == nil {
		if err = f.Close(); err != nil {
			return err
		}
	} else if !os.IsExist(e) {
		return e
	}
	st, e := os.Lstat(marker)
	if e != nil || !st.Mode().IsRegular() || st.Size() != 0 {
		return errLocalOnly
	}
	if err = os.Rename(tmp.Name(), candidate); err != nil {
		return err
	}
	if err = release.VerifyFile(candidate, item.Digest); err != nil {
		return err
	}
	return atomicJSON(dataPath("previous-build.json"), item)
}
func verifiedPrevious() (string, previousBuild, error) {
	item, e := previousRecord()
	if e != nil || !release.Older(item.Version, productVersion) {
		return "", item, errors.New("旧版校验失败，保留当前版本。")
	}
	dir, e := previousSlot(item.Staged)
	if e != nil {
		return "", item, e
	}
	exe := filepath.Join(dir, "PhotoRotator.exe")
	marker := filepath.Join(dir, "portable.flag")
	st, err := os.Lstat(marker)
	if err != nil || !st.Mode().IsRegular() || st.Size() != 0 || !privacyLocalPath(exe) || !privacyLocalPath(marker) || safeFolder(dir) != nil {
		return "", item, errors.New("找不到独立的旧版程序。")
	}
	if release.VerifyFile(exe, item.Digest) != nil {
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
	if err != nil || n == 0 || n == uint64(os.Getpid()) {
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
	} else if !errors.Is(e, windows.ERROR_INVALID_PARAMETER) {
		return errors.New("无法确认当前版本已退出，已取消回退。")
	}
	exe, _, e := verifiedPrevious()
	if e != nil {
		return e
	}
	cmd := exec.Command(exe)
	cmd.Dir = filepath.Dir(exe)
	return cmd.Start()
}

var databaseRecoveryPending bool
var repeatedFailure bool

func failedSessions(marker string, now time.Time) int {
	info, e := os.Lstat(marker)
	if e != nil || !info.Mode().IsRegular() || info.Size() > 4096 || now.Before(info.ModTime()) || now.Sub(info.ModTime()) > 10*time.Minute {
		return 0
	}
	raw, e := privacyReadFile(marker)
	if e != nil {
		return 0
	}
	version, n, _ := strings.Cut(string(raw), "/")
	if version != productVersion {
		return 0
	}
	count, _ := strconv.Atoi(n)
	return max(1, min(2, count))
}

// A previous binary must never open newer databases or bypass an app lock.
func offerRecovery(base string) (bool, error) {
	if !repeatedFailure || vaultLocked() || vaultEnabled() {
		return false, nil
	}
	appBase = base
	_, old, e := verifiedPrevious()
	if e != nil {
		return false, nil
	}
	if !albumConfirm(0, fmt.Sprintf(tr("当前版本连续两次异常退出。临时运行已验证的 %s 版？旧版使用独立数据。选择否继续本版。"), old.Version)) {
		return false, nil
	}
	exe, e := os.Executable()
	if e != nil {
		return false, e
	}
	e = exec.Command(exe, "--previous", strconv.Itoa(os.Getpid())).Start()
	return e == nil, e
}

// Use an abnormal exit marker only after acquiring the per-user instance
// lock. Leave restart handling to the existing resumable job and AI queues.
func sessionMarker(base string) func() {
	databaseRecoveryPending = false
	repeatedFailure = false
	marker := filepath.Join(base, "session-active.dat")
	if !localProtection.Load() || !privacyLocalPath(marker) {
		return func() {}
	}
	if _, err := os.Stat(marker); err == nil {
		databaseRecoveryPending = true
		logEvent(base, "WARN", "unclean.shutdown")
		if loadWarning == "" {
			loadWarning = "上次会话意外结束，已检查配置。未完成的任务将按保存的状态恢复。"
		}
	}
	count := failedSessions(marker, time.Now())
	repeatedFailure = count >= 2
	if repeatedFailure {
		logEvent(base, "WARN", "recovery.repeated")
	}
	if writePrivateBytes(marker, []byte(productVersion+"/"+strconv.Itoa(count+1)), false) != nil {
		return func() {}
	}
	return func() { _ = os.Remove(marker) }
}
