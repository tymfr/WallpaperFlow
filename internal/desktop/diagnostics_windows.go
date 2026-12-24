package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

func portableLabel() string {
	if _, err := os.Stat(portablePath()); err == nil {
		return "退出便携模式"
	}
	return "启用便携模式"
}
func setupDataHub() {
	hubLabel("数据与恢复", 26, 24, 556, true)
	hubLabel("配置、播放记录与缩略图保存在本机。", 26, 74, 560, false)
	formControl(hub.window, "EDIT", appBase, 0x810880, 26, 112, 565, 30, 0)
	hubBtn(hubFolder, "打开目录", 26, 169, 170)
	hubBtn(hubRestore, "恢复备份", 208, 169, 170)
	hubBtn(hubExport, "导出配置", 390, 169, 194)
	hubLabel("仅在本机保存，跨设备配置发送已禁用。", 26, 222, 565, false)
	hubBtn(hubPush, "隐私中心", 26, 258, 162)

	hubBtn(hubReport, "导出诊断", 208, 258, 170)
	hubBtn(hubPortable, portableLabel(), 390, 258, 194)
	hub.resource = hubLabel(resourceSummary(), 26, 306, 550, false)
	user.NewProc("SetTimer").Call(hub.window, 1, 2000, 0)
	hubBtn(hubClose, "关闭", 446, 387, 144)
}
func openLocal(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	result, _, _ := shell.NewProc("ShellExecuteW").Call(hub.window, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(path))), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf("打开失败：%s", path)
	}
	return nil
}
func dataHubAction(id uintptr) error {
	if privateMode() {
		return errors.New("请先退出安全模式。")
	}
	switch id {
	case hubPush, hubPull:
		return openPrivacyCenter()
	case hubReport:
		path, err := exportDiagnostics(appBase)
		if err != nil {
			return err
		}
		setText(hub.notice, "已在本机导出诊断，不含原图和路径，未上传。")
		return openLocal(filepath.Dir(path))
	case hubFolder:
		return openLocal(appBase)
	case hubExport:
		h := hub.window
		target, err := chooseLocalFile(h, "export", "")
		if err != nil || target == "" || h != hub.window || privateMode() {
			return err
		}
		if err = atomicJSON(target, makeBackup()); err != nil {
			return err
		}
		setText(hub.notice, tr("已导出设置、收藏、排除清单和场景。"))
	case hubPortable:
		h := hub.window
		msg := tr("将已保存的配置与播放记录复制到目标目录，并在下次启动改用该目录？已有同名配置会被更新。")
		result, _, _ := user.NewProc("MessageBoxW").Call(h, uintptr(unsafe.Pointer(wide(msg))), uintptr(unsafe.Pointer(wide(title))), 0x124)
		if result != 6 || h != hub.window || privateMode() {
			return nil
		}
		if err := portableToggle(); err != nil {
			return err
		}
		btn, _, _ := user.NewProc("GetDlgItem").Call(h, hubPortable)
		setText(btn, tr(portableLabel()))
		setText(hub.notice, tr("已切换数据目录，重启程序后生效。"))
	case hubRestore:
		if opts.window != 0 {
			return errors.New(iqText("请先保存或取消偏好设置，再恢复备份。", "Save or cancel Preferences before restoring a backup."))
		}
		path, err := chooseLocalFile(hub.window, "import", latestProfileBackup(appBase))
		if err != nil || path == "" {
			return err
		}
		msg := tr("恢复所选备份中的设置、收藏、排除清单与场景？当前配置将先备份。") + "\n" + path
		result, _, _ := user.NewProc("MessageBoxW").Call(hub.window, uintptr(unsafe.Pointer(wide(msg))), uintptr(unsafe.Pointer(wide(title))), 0x124)
		if result == 6 {
			if err := importBackup(path); err != nil {
				return err
			}
			setText(hub.notice, tr("已恢复配置。"))
		}
		return nil
	case hubFeedback:
		path := filepath.Join(appBase, "反馈.txt")
		if _, err := os.Stat(path); os.IsNotExist(err) {
			text := fmt.Sprintf(tr("拾景 · WallpaperFlow %s\r\n问题描述\r\n\r\n复现步骤\r\n\r\n预期效果\r\n\r\n实际效果\r\n"), productVersion)
			if err = os.WriteFile(path, []byte(text), 0600); err != nil {
				return err
			}
		}
		return openLocal(path)
	}
	return nil
}
