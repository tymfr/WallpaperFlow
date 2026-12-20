package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"photo-rotator/internal/release"
)

// The old binary must never access newer, encrypted databases. Provide
// an independent portable copy instead of downgrading the live schema.
const fallbackSHA = "00a7d5ddd298a507f7455aeeb239a82bf1233a3fb8021f033fe57364dfc2e365"

func fallbackFolder(base string) (string, error) {
	dir := filepath.Join(base, "Fallback", "1.2.3")
	exe := filepath.Join(dir, "PhotoRotator.exe")
	if !privacyLocalPath(dir) || safeFolder(dir) != nil || !privacyLocalPath(exe) || release.VerifyFile(exe, fallbackSHA) != nil {
		return "", errors.New("请先将官方 1.2.3 便携版解压至本机数据目录的 Fallback\\1.2.3，文件需通过 SHA-256 校验。")
	}
	marker := filepath.Join(dir, "portable.flag")
	st, e := os.Lstat(marker)
	if e != nil || !st.Mode().IsRegular() || st.Size() != 0 || !privacyLocalPath(marker) {
		return "", errors.New("缺少旧版便携标志，已阻止旧版读取当前数据。")
	}
	return dir, nil
}
func openFallback() error {
	dir, e := fallbackFolder(appBase)
	if e != nil {
		return e
	}
	if !albumConfirm(productCenterWindow(), "旧版使用独立数据。请先退出当前版本，再运行打开目录中的 PhotoRotator.exe。继续？") {
		return nil
	}
	return openLocal(dir)
}
