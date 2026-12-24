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
var displayLinks = []navItem{{idProfiles95, "分屏规则"}, {idDirector105, "桌面导演"}}

type displayDraft struct {
	id, folder, minutes string
	original            displayRule
}

var displayDrafts []displayDraft
var editingScreen int

func setupDisplayHub() {
	displayDrafts, editingScreen = nil, -1
	var names []string
	for i, m := range displays.screens {
		r := displayPolicy.Devices[m.id]
		displayDrafts = append(displayDrafts, displayDraft{m.id, r.Directory, strconv.Itoa(r.Minutes), r})
		names = append(names, fmt.Sprintf(tr("显示器 %d"), i+1)+fmt.Sprintf("     %d × %d", m.bounds.Right-m.bounds.Left, m.bounds.Bottom-m.bounds.Top))
	}
	hubLabel("显示器设置", 26, 19, 540, true)
	hubLabel("显示器", 26, 65, 172, false)
	hub.device = formCombo(hub.window, 210, 62, 378, names, hubDisplays)
	setSelection(hub.device, max(0, min(desk.selected, len(names)-1)))
	hubLabel("专属目录，留空时使用共享图库", 26, 111, 520, false)
	hub.folder = formControl(hub.window, "EDIT", "", 0x810080, 26, 147, 448, 30, 0)
	hubBtn(hubBrowse, "浏览…", 486, 144, 104)
	hubLabel("独立间隔（分钟）", 26, 204, 180, false)
	hub.minutes = formControl(hub.window, "EDIT", "", 0x812081, 210, 198, 88, 30, 0)
	hubLabel("0 表示跟随统一轮换", 312, 204, 270, false)
	hubLabel("全局选图模式", 26, 258, 176, false)
	hub.mode = formCombo(hub.window, 210, 254, 378, []string{tr("独立选图"), tr("横竖屏匹配"), tr("主题联动"), tr("色彩联动"), tr("全景跨屏")}, 0)
	setSelection(hub.mode, displayPolicy.Mode)
	hubLabel("切换显示器保留修改，保存时一起生效。场景目录和镜像优先。", 26, 302, 560, false)
	loadDisplayHub()
	for i, item := range displayLinks {
		hubBtn(item.id, item.label, 26+int32(i)*134, 387, 126)
	}
	hubBtn(hubClose, "取消", 301, 387, 124)
	hubBtn(hubApply, "保存设置", 437, 387, 153)
}
func captureDisplayDraft() {
	if editingScreen >= 0 && editingScreen < len(displayDrafts) {
		d := &displayDrafts[editingScreen]
		d.folder, d.minutes = editText(hub.folder), editText(hub.minutes)
	}
}
func loadDisplayHub() {
	n := selected(hub.device)
	if n < 0 || n >= len(displayDrafts) {
		return
	}
	captureDisplayDraft()
	editingScreen = n
	d := displayDrafts[n]
	setText(hub.minutes, d.minutes)
	setText(hub.folder, d.folder)
	setText(hub.notice, "")
}
func (d displayDraft) rule() (displayRule, error) {
	minutes, err := strconv.Atoi(d.minutes)
	if err != nil || minutes < 0 || minutes > 1440 {
		return displayRule{}, fmt.Errorf("独立间隔应为 0 到 1440 分钟。")
	}
	dir := strings.Trim(d.folder, "\"")
	if dir != "" && dir != d.original.Directory {
		if !filepath.IsAbs(dir) {
			return displayRule{}, fmt.Errorf("请选择完整目录。")
		}
		dir = filepath.Clean(dir)
		if _, err = scanPhotos(dir); err != nil {
			return displayRule{}, err
		}
	}
	return displayRule{dir, minutes}, nil
}
func saveDisplayHub() error {
	captureDisplayDraft()
	changed := fmt.Errorf("显示器已更改，请重新打开设置。")
	if len(displayDrafts) == 0 || len(displayDrafts) != len(displays.screens) {
		return changed
	}
	for i, d := range displayDrafts {
		if displays.screens[i].id != d.id {
			return changed
		}
	}
	next := displayBook{Mode: selected(hub.mode), Devices: map[string]displayRule{}}
	for id, r := range displayPolicy.Devices {
		next.Devices[id] = r
	}
	for i, d := range displayDrafts {
		if d.folder == d.original.Directory && d.minutes == strconv.Itoa(d.original.Minutes) {
			continue
		}
		if next.Devices[d.id] != d.original {
			return changed
		}
		r, err := d.rule()
		if err != nil {
			setSelection(hub.device, i)
			loadDisplayHub()
			return fmt.Errorf(tr("显示器 %d")+" · %w", i+1, err)
		}
		if r == (displayRule{}) {
			delete(next.Devices, d.id)
		} else {
			next.Devices[d.id] = r
		}
	}
	if err := atomicJSON(dataPath("displays.json"), next); err != nil {
		return err
	}
	displayPolicy = next
	clear(displayDue)
	applyPreferences(true)
	return nil
}
