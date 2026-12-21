package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

const (
	runValue  = "PhotoRotator"
	wmTray    = 0x8001
	trayTimer = 2
)

var (
	trayReady, autoStart bool
	taskbarCreated       uintptr
	iconSmall            uintptr
)

// Always point the login item to the executable, even when opened via the .scr settings command.
func startupCommand() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	path = filepath.Join(filepath.Dir(path), "PhotoRotator.exe")
	if _, err = os.Stat(path); err != nil {
		return "", err
	}
	return "\"" + path + "\" --startup", nil
}

func runKey(access uint32) (registry.Key, error) {
	return registry.OpenKey(registry.CURRENT_USER, "Software\\Microsoft\\Windows\\CurrentVersion\\Run", access)
}

func startupEnabled() bool {
	key, err := runKey(registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	val, _, err := key.GetStringValue(runValue)
	cmd, e := startupCommand()
	return err == nil && e == nil && strings.EqualFold(val, cmd)
}

func toggleStartup() error {
	key, err := runKey(registry.SET_VALUE | registry.QUERY_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	cmd, err := startupCommand()
	if err != nil {
		return err
	}
	value, _, err := key.GetStringValue(runValue)
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	if value != "" && !strings.EqualFold(cmd, value) {
		return errors.New("已经存在其他路径的 PhotoRotator 启动项，请先在原程序中关闭。")
	}
	if autoStart {
		err = key.DeleteValue(runValue)
		if errors.Is(err, registry.ErrNotExist) {
			err = nil
		}
	} else {
		err = key.SetStringValue(runValue, cmd)
	}
	if err != nil {
		return fmt.Errorf("修改登录启动项失败：%w", err)
	}
	autoStart = !autoStart
	refreshPanel()
	return nil
}

func appIcon(size uintptr) uintptr {
	h, _, _ := user.NewProc("LoadImageW").Call(instance, 101, 1, size, size, 0x8000)
	if h == 0 {
		h, _, _ = user.NewProc("LoadIconW").Call(0, 32512)
	}
	return h
}

// Set both window icons before the shell creates the taskbar button.
// The caption and notification area use the smaller of the two.
func setWindowIcons(hwnd uintptr) uintptr {
	const (
		wmSetIcon  = 0x80
		smCXIcon   = 11
		smCXSmIcon = 49
	)
	largeSize, _, _ := user.NewProc("GetSystemMetrics").Call(smCXIcon)
	smallSize, _, _ := user.NewProc("GetSystemMetrics").Call(smCXSmIcon)
	small := appIcon(smallSize)
	send(hwnd, wmSetIcon, 1, appIcon(largeSize))
	send(hwnd, wmSetIcon, 0, small)
	return small
}

// Version 1 ends after the first 64 UTF-16 characters of szTip.
type trayIcon struct {
	Size                uint32
	Window              uintptr
	ID, Flags, Callback uint32
	Icon                uintptr
	Tip                 [64]uint16
}

func trayTooltip() [64]uint16 {
	tip := tr("拾景 · 已暂停")
	if rotating() {
		tip = fmt.Sprintf(tr("拾景 · 每 %d 分钟换一张"), interval())
	}
	if curateUI.backgroundState != "" && !privateMode() {
		tip += " · " + tr(curationLabel())
	}
	var out [64]uint16
	n := copy(out[:len(out)-1], syscall.StringToUTF16(tip))
	if n > 0 && out[n-1] >= 0xd800 && out[n-1] <= 0xdbff {
		out[n-1] = 0
	}
	return out
}
func notifyIcon(action uintptr) bool {
	data := trayIcon{Window: mainWindow, ID: 1, Flags: 7, Callback: wmTray, Icon: iconSmall, Tip: trayTooltip()}
	data.Size = uint32(unsafe.Offsetof(data.Tip)) + 128
	ok, _, _ := shell.NewProc("Shell_NotifyIconW").Call(action, uintptr(unsafe.Pointer(&data)))
	return ok != 0
}

func ensureTray() {
	if trayReady {
		return
	}
	// Explorer can start after a login application, or restart later.
	trayReady = notifyIcon(0) || notifyIcon(1)
	if trayReady {
		user.NewProc("KillTimer").Call(mainWindow, trayTimer)
	} else {
		user.NewProc("SetTimer").Call(mainWindow, trayTimer, 2000, 0)
	}
}

func showPanel() {
	if vaultLocked() {
		describeError(vaultPrompt())
		return
	}
	if advanced.window != 0 {
		displayForm(advanced.window)
		return
	}
	dock.detach()
	restoreMini = false
	if mini.active {
		setMiniMode(false)
		checkpoint()
	}
	if !homeMaximized() {
		user.NewProc("ShowWindow").Call(mainWindow, 9)
	}
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow); visible == 0 {
		user.NewProc("ShowWindow").Call(mainWindow, 5)
	}
	user.NewProc("SetForegroundWindow").Call(mainWindow)
}

func hidePanel() error {
	ensureTray()
	if !trayReady {
		return errors.New("系统托盘暂不可用，请稍后重试。")
	}
	dock.detach()
	hideMiniPreview()
	closePeek()
	user.NewProc("ShowWindow").Call(mainWindow, 0)
	if vaultEnabled() && vaultState.cfg.Tray {
		vaultAutoLock()
	}
	return nil
}

func trayMenu() {
	if advanced.window != 0 {
		displayForm(advanced.window)
		return
	}
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	add := func(id uintptr, label string, flags uintptr) {
		label = tr(label)
		user.NewProc("AppendMenuW").Call(menu, flags, id, uintptr(unsafe.Pointer(wide(label))))
	}
	add(idShow, "打开设置", 0)
	if !privateMode() {
		add(vaultMenuID, "应用锁与私密相册", 0)
	}
	add(vaultLockID, "立即保护", 0)
	add(idAdvanced, "高级设置", 0)
	if !privateMode() {
		add(idLibrary, "图片库与历史", 0)
		add(idQuickSearch, "全局搜索    Ctrl+K", 0)
		label := tr("图片甄选")
		if curateUI.backgroundState != "" {
			label += " · " + tr(curationLabel())
		}
		add(idCurate, label, 0)
		add(idJobs, "任务中心", 0)
		add(idAlbums, "相册", 0)
		add(idOptions, "偏好设置", 0)
	}
	add(idRules, "场景规则", 0)
	safeText := tr("一键安全壁纸")
	if privateMode() {
		safeText = tr("恢复壁纸")
	}
	if safeKeyAvailable && !privateMode() {
		safeText += "\tCtrl + Win + B"
	} else if restoreKeyAvailable && privateMode() {
		safeText += "\tCtrl + Win + R"
	}
	add(idSafe, safeText, 0)
	screenMenus(menu)
	if !mini.active {
		add(idMini, "迷你视图", 0)
	} else {
		add(idHide, "隐藏到托盘", 0)
	}
	if !privateMode() {
		if wall != nil {
			var disabled uintptr
			if !canGoBack() {
				disabled = 1
			}
			add(idPrev, "上一张", disabled)
			add(idNext, "下一张", 0)
		}
		add(idPeek, "预览下一张", 0)
		if rotating() {
			add(idStart, "暂停轮换", 0)
		} else if wall != nil {
			add(idStart, "继续轮换", 0)
		} else {
			add(idStart, "开始轮换", 0)
		}
	}
	add(0, "", 0x800)
	var checked uintptr
	if autoStart {
		checked = 8
	}
	add(idAuto, "开机自启动", checked)
	add(idHelp, "帮助与关于", 0)
	add(idQuit, "退出拾景", 0)
	var pos point
	user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pos)))
	user.NewProc("SetForegroundWindow").Call(mainWindow)
	picked, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pos.X), uintptr(pos.Y), 0, mainWindow, 0)
	user.NewProc("PostMessageW").Call(mainWindow, 0, 0, 0)
	if picked != 0 {
		if picked == idQuit {
			queueExitUpdate()
		}
		if err := command(picked); err != nil {
			showPanel()
			alert(err.Error())
		}
	}
}
