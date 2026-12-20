package desktop

import (
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"os/exec"
	"path/filepath"
	"photo-rotator/internal/release"
	"strings"
)

// Only an explicit Quit can arm the installer. Startup recovery, shutdown,
// offline imports and an update wizard closing the app must not do so.
var onExitUpdate githubVersion

func exitUpdateReady(v githubVersion, p productPolicy) bool {
	return p.Check && p.Download && p.Silent && v.Newer && v.Product == "WallpaperFlow" &&
		release.Older(productVersion, v.Version) && !strings.Contains(v.Version, "-") &&
		v.File == "WallpaperFlow-"+v.Version+"-x64.msi" && v.Path != "" &&
		v.Path == dataPath(filepath.Join("updates", v.File))
}
func queueExitUpdate() {
	v := product.version
	if !exitUpdateReady(v, product.conf) || !release.Pinned() || !networkPolicy().allows(networkUpdate, false) ||
		privateMode() || vaultLocked() || productBusy() || product.checking != nil || product.saving != nil || product.inspecting != nil ||
		jobs.worker != nil || aiStatus().Running || catViewer.window != 0 {
		return
	}
	if _, e := os.Stat(portablePath()); !os.IsNotExist(e) {
		return
	}
	if !privacyLocalPath(v.Path) || release.VerifyFile(v.Path, v.SHA256) != nil || release.VerifyPublisher(v.Path) != nil {
		logEvent(appBase, "WARN", "update.unsigned")
		return
	}
	if e := rememberVersion(); e != nil {
		logEvent(appBase, "WARN", "update.rollback.failed")
		return
	}
	onExitUpdate = v
}
func installOnQuit(v githubVersion) error {
	if !v.Newer {
		return nil
	}
	exe, e := os.Executable()
	if e != nil {
		return e
	}
	k, e := registry.OpenKey(registry.CURRENT_USER, `Software\WallpaperFlow`, registry.QUERY_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	dir, _, e := k.GetStringValue("InstallDir")
	if e != nil || !strings.EqualFold(filepath.Clean(dir), filepath.Dir(exe)) || !privacyLocalPath(dir) {
		return errLocalOnly
	}
	sys, e := windows.GetSystemDirectory()
	if e != nil {
		return e
	}
	// Keep the package read-locked through Windows Installer's verification.
	p, e := windows.UTF16PtrFromString(v.Path)
	if e != nil {
		return e
	}
	h, e := windows.CreateFile(p, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, 0, 0)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	if !privacyLocalPath(v.Path) || release.VerifyFile(v.Path, v.SHA256) != nil || release.VerifyPublisher(v.Path) != nil {
		return errors.New("自动更新包验证失败")
	}
	args := []string{"/i", v.Path, "INSTALLDIR=" + filepath.Clean(dir), "/passive", "/norestart", "REBOOT=ReallySuppress"}
	if val, _, _ := k.GetStringValue("ExplorerMenu"); val == "1" {
		args = append(args, "WFEXPLORER=1")
	}
	return exec.Command(filepath.Join(sys, "msiexec.exe"), args...).Start()
}
func init() {
	english["退出时安装同一发行者签名的更新"] = "Install same-signer updates on quit"
	english["此版本未签名，安装时需手动确认。"] = "Unsigned build. Manual installation required."
	english["重置所有审美档案？将清除档案、评分、训练、偏好、评测和人像参考数据。原图与收藏保留。"] = "Reset all profiles, ratings, training, preferences, evaluations and portrait references? Photos and favorites stay."
	english["重置所有审美档案、评分、训练、反馈、评测和人像参考数据？照片、收藏与已有备份保留。"] = "Reset all taste profiles, ratings, training, feedback, evaluations and portrait references? Photos, favorites and backups stay."
}
