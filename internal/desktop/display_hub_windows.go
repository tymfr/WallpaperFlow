package desktop

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type displayRule struct {
	Directory string
	Minutes   int
}
type displayBook struct {
	Mode    int
	Devices map[string]displayRule
}

var displayPolicy displayBook
var displayDue = map[string]time.Time{}
var displayIDs []string

func setupDisplayHub() {
	displayIDs = nil
	var names []string
	for i, m := range displays.screens {
		displayIDs = append(displayIDs, m.id)
		names = append(names, fmt.Sprintf(tr("显示器 %d"), i+1)+fmt.Sprintf("     %d × %d", m.bounds.Right-m.bounds.Left, m.bounds.Bottom-m.bounds.Top))
	}
	hubLabel("显示器设置", 26, 19, 540, true)
	hubLabel("显示器", 26, 65, 172, false)
	hub.device = formCombo(hub.window, 210, 62, 378, names, hubDisplays)
	setSelection(hub.device, desk.selected)
	hubLabel("专属目录，留空时使用共享图库", 26, 111, 520, false)
	hub.folder = formControl(hub.window, "EDIT", "", 0x810080, 26, 147, 448, 30, 0)
	hubBtn(hubBrowse, "浏览…", 486, 144, 104)
	hubLabel("独立间隔（分钟）", 26, 204, 180, false)
	hub.minutes = formControl(hub.window, "EDIT", "", 0x812081, 210, 198, 88, 30, 0)
	hubLabel("0 表示跟随统一轮换", 312, 204, 270, false)
	hubLabel("全局选图模式", 26, 258, 176, false)
	hub.mode = formCombo(hub.window, 210, 254, 378, []string{tr("独立选图"), tr("横竖屏匹配"), tr("主题联动"), tr("色彩联动"), tr("全景跨屏")}, 0)
	setSelection(hub.mode, displayPolicy.Mode)
	hubLabel("每次保存当前显示器的设置。场景目录和镜像模式优先。", 26, 302, 560, false)
	loadDisplayHub()
	hubBtn(hubClose, "取消", 301, 387, 124)
	hubBtn(hubApply, "保存设置", 437, 387, 153)
}
func loadDisplayHub() {
	n := selected(hub.device)
	if n >= len(displayIDs) {
		return
	}
	v := displayPolicy.Devices[displayIDs[n]]
	setText(hub.minutes, strconv.Itoa(v.Minutes))
	setText(hub.folder, v.Directory)
}
func saveDisplayHub() error {
	n := selected(hub.device)
	if n >= len(displayIDs) || n >= len(displays.screens) || displays.screens[n].id != displayIDs[n] {
		return fmt.Errorf("显示器已更改，请重新打开设置。")
	}
	minutes, err := strconv.Atoi(editText(hub.minutes))
	if err != nil || minutes < 0 || minutes > 1440 {
		return fmt.Errorf("独立间隔应为 0 到 1440 分钟。")
	}
	dir := strings.Trim(editText(hub.folder), "\"")
	if dir != "" {
		if !filepath.IsAbs(dir) {
			return fmt.Errorf("请选择完整目录。")
		}
		dir = filepath.Clean(dir)
		if _, err = scanPhotos(dir); err != nil {
			return err
		}
	}
	next := displayBook{Mode: selected(hub.mode), Devices: map[string]displayRule{}}
	for id, r := range displayPolicy.Devices {
		next.Devices[id] = r
	}
	if minutes == 0 && dir == "" {
		delete(next.Devices, displayIDs[n])
	} else {
		next.Devices[displayIDs[n]] = displayRule{dir, minutes}
	}
	if err = atomicJSON(dataPath("displays.json"), next); err != nil {
		return err
	}
	displayPolicy = next
	clear(displayDue)
	applyPreferences(true)
	return nil
}
