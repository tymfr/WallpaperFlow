package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"
)

func setupDataHub() {
	hubLabel("数据与恢复", 26, 24, 556, true)
	hubLabel("配置、播放记录与缩略图保存在本机。", 26, 74, 560, false)
	formControl(hub.window, "EDIT", appBase, 0x810880, 26, 112, 565, 30, 0)
	hubBtn(hubFolder, "打开目录", 26, 169, 170)
	hubBtn(hubRestore, "恢复备份", 208, 169, 170)
	hubBtn(hubReport, "导出诊断", 390, 169, 194)
	hubLabel("选择共享文件夹，在设备之间手动同步配置，不包含原图。", 26, 222, 565, false)
	hubBtn(hubPush, "发送配置", 26, 258, 162)
	hubBtn(hubPull, "接收配置", 201, 258, 162)
	hubLabel(resourceSummary(), 26, 306, 550, false)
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
	case hubPull, hubPush:
		dir, err := chooseFolder(hub.window, tr("选择配置同步目录"))
		if err != nil || dir == "" {
			return err
		}
		remote, err := publishedProfile(dir)
		if err != nil && (id == hubPull || !errors.Is(err, os.ErrNotExist)) {
			return err
		}
		msg := "将本机的设置、场景与收藏路径写入所选目录？已有版本将先备份。"
		if id == hubPull {
			msg = "使用共享配置更新本机？包含其他设备的绝对路径。当前配置将先备份。"
		}
		ok, _, _ := user.NewProc("MessageBoxW").Call(hub.window, uintptr(unsafe.Pointer(wide(tr(msg)+"\n"+dir))), uintptr(unsafe.Pointer(wide(title))), 0x124)
		if ok != 6 {
			return nil
		}
		if id == hubPush {
			err = shareProfile(dir, remote.Digest, makeBackup())
		} else {
			file := dataPath("sync-preview.json")
			if err = atomicJSON(file, remote.Details); err == nil {
				err = importBackup(file)
			}
		}
		if err == nil {
			setText(hub.notice, "同步完成。")
		}
		return err
	case hubReport:
		path, err := exportDiagnostics(appBase)
		if err != nil {
			return err
		}
		setText(hub.notice, "已在本机导出诊断，不含原图和路径，未上传。")
		return openLocal(filepath.Dir(path))
	case hubFolder:
		return openLocal(appBase)
	case hubRestore:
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
