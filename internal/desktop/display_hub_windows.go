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
	h := hub.window
	hubLabel("显示器", 53, 93, 191, false)
	hub.device = formCombo(h, 312, 93, 432, names, hubDisplays)
	setSelection(hub.device, max(0, min(desk.selected, len(names)-1)))
	hubLabel("专属目录，留空时使用共享图库", 53, 163, 666, false)
	hub.folder = formControl(h, "EDIT", "", 0x810080, 53, 197, 550, 30, 0)
	hubBtn(hubBrowse, "浏览…", 617, 194, 127)
	hubLabel("独立间隔（分钟）", 53, 268, 218, false)
	hubLabel("0 表示跟随统一轮换", 305, 268, 306, false)
	hub.minutes = formControl(h, "EDIT", "", 0x812081, 634, 268, 110, 30, 0)
	hubLabel("全局选图模式", 53, 346, 240, false)
	hub.mode = formCombo(h, 312, 346, 432, []string{"独立选图", "横竖屏匹配", "主题联动", "色彩联动", "全景跨屏"}, 0)
	setSelection(hub.mode, displayPolicy.Mode)
	hubLabel("切换显示器保留修改，保存时一起生效。场景目录和镜像优先。", 33, 420, 731, false)
	loadDisplayHub()
	for i, item := range displayLinks {
		hubBtn(item.id, item.label, 32+int32(i)*155, 551, 142)
	}
	hubBtn(hubClose, "取消", 499, 551, 122)
	hubBtn(hubApply, "保存设置", 632, 551, 136)
	attachSheet(h, "显示器设置", hubApply, sheetGroup{68, 78, 1}, sheetGroup{153, 83, 3})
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
