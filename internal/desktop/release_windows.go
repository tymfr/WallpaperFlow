package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"photo-rotator/internal/release"
)

const productVersion = "19.10.0"

// Only release builds configured by the publisher have an online endpoint.
var productFeed string
var releaseWindow uintptr
var releaseForm struct {
	registered                             bool
	versions, history                      uintptr
	source, status, browse, check, install uintptr
	pending                                chan releaseResult
	packagePath, digest                    string
}

type releaseResult struct {
	result release.Result
	online bool
	err    error
}

const (
	releaseBrowse = 4391 + iota
	releaseCheck
	releaseInstall
	releaseVersions
	releaseWidth  = 634
	releaseHeight = 482
)

func openRelease() error {
	if releaseWindow == 0 {
		const cls = "WallpaperFlowRelease"
		if !releaseForm.registered {
			if err := register(cls, releaseProc, whiteBrush); err != nil {
				return err
			}
			releaseForm.registered = true
		}
		h, err := centered(cls, "拾景 · 版本与更新", releaseWidth, releaseHeight, 0x02c80000)
		if err != nil {
			return err
		}
		setupRelease(h)
	}
	displayForm(releaseWindow)
	return nil
}
func setupRelease(h uintptr) {
	releaseWindow = h
	txt := func(s string, y, width int32) uintptr {
		return formControl(h, "STATIC", s, 0x80, 24, y, width, 28, 0)
	}
	// Read-only multiline edits wrap long release notes and allow keyboard
	// scrolling and copying. Keep all user and manifest data verbatim.
	body := func(s string, y, height int32) uintptr {
		return formControl(h, "EDIT", s, 0x210844, 24, y, 586, height, 0)
	}
	btn := func(id uintptr, s string, x, y, w int32) uintptr {
		return formControl(h, "BUTTON", s, 0x1000b, x, y, w, 36, id)
	}
	send(txt("WallpaperFlow     "+tr("当前版本")+"  "+productVersion, 20, 586), 0x30, boldFont, 1)
	txt("离线更新历史", 66, 233)
	versions := make([]string, len(releaseHistory))
	for i, entry := range releaseHistory {
		versions[i] = entry.version
	}
	releaseForm.versions = formCombo(h, 281, 62, 329, versions, releaseVersions)
	releaseForm.history = body(releaseHistory[0].notes(), 104, 110)
	txt("更新清单", 232, 586)
	releaseForm.source = formControl(h, "EDIT", productFeed, 0x810880, 24, 264, 441, 30, 0)
	releaseForm.browse = btn(releaseBrowse, "选择清单", 477, 261, 133)
	info := "可选择可信安装包旁的 WallpaperFlow.json，在本机核对版本和完整性。"
	if productFeed != "" {
		info = "点击检查更新会访问上方发布地址。下载后校验文件完整性和数字签名。"
	}
	releaseForm.status = body(tr(info), 315, 88)
	releaseForm.check = btn(releaseCheck, "检查可用更新", 24, 422, 177)
	releaseForm.install = btn(releaseInstall, "打开安装程序", 213, 422, 167)
	btn(2, "关闭", 477, 422, 133)
	user.NewProc("EnableWindow").Call(releaseForm.install, 0)
}
func releaseFile(h uintptr) (string, error) {
	var buf [32768]uint16
	filter := []uint16{}
	for _, s := range []string{tr("拾景更新清单 (*.json)"), "*.json", ""} {
		filter = append(filter, windows.StringToUTF16(s)...)
	}
	dialog := localFileDialog{owner: h, filter: &filter[0], index: 1, file: &buf[0], maxFile: uint32(len(buf)), title: wide(tr("选择拾景更新清单")), flags: 0x0208180c}
	dialog.size = uint32(unsafe.Sizeof(dialog))
	dll := windows.NewLazySystemDLL("comdlg32.dll")
	if v, _, _ := dll.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&dialog))); v == 0 {
		if code, _, _ := dll.NewProc("CommDlgExtendedError").Call(); code != 0 {
			return "", fmt.Errorf(tr("文件选择失败 (0x%X)"), code)
		}
		return "", nil
	}
	return windows.UTF16ToString(buf[:]), nil
}
func releaseAction(h, id uintptr) error {
	if id == 2 {
		send(h, wmClose, 0, 0)
		return nil
	}
	if releaseForm.pending != nil {
		return nil
	}
	source := editText(releaseForm.source)
	if id == releaseBrowse || id == releaseCheck && source == "" {
		path, err := releaseFile(h)
		if err != nil || path == "" || releaseWindow != h {
			return err
		}
		setText(releaseForm.source, path)
		source = path
	}
	if id == releaseInstall {
		path := releaseForm.packagePath
		if path == "" {
			return nil
		}
		msg := releasePrompt(path)
		choice, _, _ := user.NewProc("MessageBoxW").Call(h, uintptr(unsafe.Pointer(wide(msg))), uintptr(unsafe.Pointer(wide(tr("拾景 · 确认更新")))), 0x134)
		if choice != 6 {
			return nil
		}
		if err := release.VerifyFile(path, releaseForm.digest); err != nil {
			releaseForm.packagePath, releaseForm.digest = "", ""
			user.NewProc("EnableWindow").Call(releaseForm.install, 0)
			setText(releaseForm.status, releaseFailure(err))
			return nil
		}
		if err := rememberVersion(); err != nil {
			return err
		}
		sys, err := windows.GetSystemDirectory()
		if err != nil {
			return fmt.Errorf("%s • %w", tr("无法找到 Windows 安装程序"), err)
		}
		if err := exec.Command(filepath.Join(sys, "msiexec.exe"), "/i", path).Start(); err != nil {
			return fmt.Errorf("%s • %w", tr("无法打开 Windows 安装程序"), err)
		}
		return nil
	}
	if id != releaseCheck && id != releaseBrowse {
		return nil
	}
	if source != "" && source == productFeed {
		return errors.New(tr("请在隐私中心授权 GitHub 更新，或选择本地清单。"))
	}
	if err := privateInput(source); err != nil {
		return err
	}
	if ok, _, err := user.NewProc("SetTimer").Call(h, 1, 150, 0); ok == 0 {
		return fmt.Errorf("%s • %w", tr("无法启动更新检查"), err)
	}
	releaseForm.packagePath = ""
	user.NewProc("EnableWindow").Call(releaseForm.install, 0)
	user.NewProc("EnableWindow").Call(releaseForm.check, 0)
	user.NewProc("EnableWindow").Call(releaseForm.browse, 0)
	setText(releaseForm.status, tr("正在检查更新清单和安装包…"))
	ch := make(chan releaseResult, 1)
	releaseForm.pending = ch
	base := dataPath("updates")
	feed := productFeed
	go func() {
		result, err := release.Check(source, feed, base, productVersion)
		ch <- releaseResult{result: result, online: source != "" && source == feed, err: err}
	}()
	return nil
}

// Format on the UI thread, never in the download worker. Translate templates
// only, before adding external file paths or publisher-provided notes.
func releasePrompt(path string) string {
	return tr("请确认安装包来自可信发布方。继续打开安装程序？") + "\n\n" + path + "\n\n" + tr("安装前请先完成后台任务，再从托盘退出拾景。")
}

func releaseFailure(err error) string {
	if errors.Is(err, os.ErrNotExist) {
		return tr("找不到更新清单或安装包，请确认两个文件位于同一文件夹。")
	}
	if errors.Is(err, os.ErrPermission) {
		return tr("没有权限读取清单或安装包，请检查文件权限。")
	}
	reason := err.Error()
	if strings.HasPrefix(reason, "数字签名验证失败：") {
		reason = tr("数字签名验证失败") + " · " + strings.TrimPrefix(reason, "数字签名验证失败：")
	} else if _, ok := english[reason]; ok {
		reason = tr(reason)
	}
	return tr("更新检查失败") + " · " + reason
}

func (r releaseResult) message() string {
	if r.err != nil {
		return releaseFailure(r.err)
	}
	if !r.result.Newer {
		return tr("当前版本已是清单中的最新可用版本。")
	}
	note := tr("本地清单仅验证文件一致性，请自行确认来源可信。")
	if r.online {
		note = tr("已通过 Windows 数字签名验证。")
	}
	parts := []string{fmt.Sprintf(tr("发现新版本 %s，已通过 SHA-256 校验。"), r.result.Version), note}
	if r.result.Notes != "" {
		parts = append(parts, r.result.Notes)
	}
	return strings.Join(parts, "\r\n")
}

func releaseProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		if w&0xffff == releaseVersions && w>>16 == 1 {
			if i := selected(releaseForm.versions); i < len(releaseHistory) {
				setText(releaseForm.history, releaseHistory[i].notes())
			}
			return 0
		}
		if w>>16 == 0 {
			if err := releaseAction(h, w&0xffff); err != nil {
				popupText(h, err.Error())
			}
		}
	case wmTimer:
		select {
		case r := <-releaseForm.pending:
			user.NewProc("KillTimer").Call(h, 1)
			releaseForm.pending = nil
			setText(releaseForm.status, r.message())
			user.NewProc("EnableWindow").Call(releaseForm.browse, 1)
			user.NewProc("EnableWindow").Call(releaseForm.check, 1)
			if r.err == nil && r.result.Newer && r.result.Path != "" {
				releaseForm.packagePath, releaseForm.digest = r.result.Path, r.result.SHA256
				user.NewProc("EnableWindow").Call(releaseForm.install, 1)
			}
		default:
		}
	case wmDestroy:
		releaseWindow = 0
		releaseForm.pending = nil
		releaseForm.packagePath = ""
		releaseForm.digest = ""
	default:
		r, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return r
	}
	return 0
}
