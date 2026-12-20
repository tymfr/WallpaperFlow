package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

const (
	autoClass    = "PhotoRotatorRules"
	autoWidth    = 738
	autoHeight   = 594
	autoTab      = 3401
	autoMode     = 3410
	autoEdit     = 3411
	autoChoose   = 3412
	autoFolder   = 3413
	autoSave     = 3414
	autoBaseline = 3415
)

type scheduleWidgets struct {
	active, start, end uintptr
	days               [7]uintptr
}
type autoDialog struct {
	hwnd, mode, selectScene, note                         uintptr
	page, index                                           int
	tabs                                                  [3]uintptr
	groups                                                [3][]uintptr
	draft                                                 automationRules
	name, dirs, interval, brightness, foreground          uintptr
	flags                                                 [5]uintptr
	when, safeWhen                                        scheduleWidgets
	pause                                                 [5]uintptr
	running, meeting, project, extra, baseline, safeFront uintptr
}

var autoUI autoDialog
var autoRegistered bool

func automationWindow() uintptr { return autoUI.hwnd }

func openAutomation() error {
	if autoUI.hwnd != 0 {
		displayForm(autoUI.hwnd)
		return nil
	}
	if autoEngine.path == "" {
		return errors.New("请先加载自动化配置")
	}
	if !autoRegistered {
		if err := register(autoClass, automationProc, whiteBrush); err != nil {
			return err
		}
		autoRegistered = true
	}
	hWnd, err := centered(autoClass, "场景与自动化", autoWidth, autoHeight, 0x02CA0000)
	if err != nil {
		return err
	}
	setWindowIcons(hWnd)
	autoUI.build(hWnd)
	displayForm(hWnd)
	return nil
}

func (u *autoDialog) ctrl(page int, class, text string, flags uintptr, x, y, w, h int32, id uintptr) uintptr {
	if page < 1 {
		flags |= wsVisible
	}
	child, err := createWindow(0, class, text, wsChild|flags, x, y, w, h, u.hwnd, id)
	if err != nil {
		panic(err)
	}
	send(child, 0x30, font, 1)
	if page >= 0 {
		u.groups[page] = append(u.groups[page], child)
	}
	return child
}

func (u *autoDialog) text(page int, s string, x, y, w int32, face uintptr) uintptr {
	child := u.ctrl(page, "STATIC", s, 0x80, x, y, w, 25, 0)
	if face != 0 {
		send(child, 0x30, face, 1)
	}
	return child
}
func (u *autoDialog) button(page int, s string, id uintptr, x, y, w int32) uintptr {
	return u.ctrl(page, "BUTTON", s, 0x1000b, x, y, w, 35, id)
}
func (u *autoDialog) check(page int, s string, x, y, w int32) uintptr {
	return u.ctrl(page, "BUTTON", s, 0x10003, x, y, w, 27, 0)
}
func (u *autoDialog) field(page int, x, y, w int32) uintptr {
	return u.ctrl(page, "EDIT", "", 0x810080, x, y, w, 27, 0)
}
func (u *autoDialog) schedule(page int, title string, y int32) scheduleWidgets {
	s := scheduleWidgets{active: u.check(page, title, 26, y, 170), start: u.field(page, 205, y, 76), end: u.field(page, 330, y, 76)}
	u.text(page, "至", 293, y+3, 32, font)
	u.text(page, "跨午夜按开始日计算，起止相同为全天", 428, y+4, 293, smallFont)
	for i, d := range []string{"周一", "周二", "周三", "周四", "周五", "周六", "周日"} {
		s.days[i] = u.check(page, d, 26+int32(i)*100, y+41, 83)
	}
	return s
}
func (u *autoDialog) build(hwnd uintptr) {
	*u = autoDialog{hwnd: hwnd}
	u.mode = u.ctrl(-1, "COMBOBOX", "", 0x210003, 444, 20, 268, 300, autoMode)
	for i, name := range []string{"播放场景", "智能暂停", "隐私保护"} {
		u.tabs[i] = u.button(-1, name, uintptr(autoTab+i), 26+int32(i)*232, 83, 222)
	}
	u.text(0, "编辑场景", 26, 147, 90, boldFont)
	u.selectScene = u.ctrl(0, "COMBOBOX", "", 0x210003, 118, 144, 148, 260, autoEdit)
	u.text(0, "名称", 290, 147, 55, font)
	u.name = u.field(0, 346, 144, 207)
	u.button(0, "选用此场景", autoChoose, 569, 140, 143)
	u.text(0, "图片目录", 26, 193, 90, font)
	u.dirs = u.field(0, 118, 190, 486)
	u.button(0, "添加目录", autoFolder, 615, 186, 97)
	u.text(0, "可填写多个完整路径，用分号分隔。留空时沿用主窗口目录。", 118, 224, 590, smallFont)
	u.text(0, "换图间隔", 26, 259, 90, font)
	u.interval = u.field(0, 118, 256, 73)
	u.text(0, "分钟", 202, 259, 50, font)
	u.text(0, "壁纸亮度", 278, 259, 90, font)
	u.brightness = u.field(0, 370, 256, 70)
	u.text(0, "%     两项都可填 0 沿用主设置", 449, 259, 261, smallFont)
	for i, label := range []string{"暂停轮换", "安全壁纸", "仅收藏", "全屏同图", "渐变切换"} {
		u.flags[i] = u.check(0, label, 26+int32(i)*140, 299, 129)
	}
	u.when = u.schedule(0, "按时段触发", 344)
	u.text(0, "前台程序", 26, 433, 90, font)
	u.foreground = u.field(0, 118, 430, 594)
	u.text(0, "填程序名，例如 game.exe, player.exe。留空时不按程序触发。", 118, 467, 590, smallFont)
	u.text(0, "仅自动模式使用触发条件。前台程序优先于时段，同类冲突按场景列表顺序匹配。", 26, 499, 688, smallFont)

	u.text(1, "满足任一条件时暂停，条件全部解除时恢复原播放状态", 26, 147, 680, boldFont)
	labels := []string{"全屏应用或游戏", "全屏视频播放器", "演示文稿放映", "远程桌面会话", "正在使用电池"}
	hints := []string{"覆盖显示器的前台窗口，包括浏览器全屏视频。", "适用于 VLC、PotPlayer、MPV、系统播放器等。", "识别全屏 PowerPoint、WPS 演示和系统演示模式。", "识别当前远程会话或前台的微软远程桌面客户端。", "接通交流电源后解除此条件。"}
	for i, label := range labels {
		y := int32(192 + i*44)
		u.pause[i] = u.check(1, label, 26, y, 191)
		u.text(1, hints[i], 226, y+5, 490, smallFont)
	}
	u.text(1, "指定程序正在运行", 26, 427, 180, font)
	u.running = u.field(1, 221, 423, 491)
	u.text(1, "可填写多个进程名，例如 game.exe, editor.exe。包括后台进程，留空则关闭此项。", 26, 463, 686, smallFont)
	u.text(1, "本页对所有运行模式生效，不会解除你手动设置的暂停。", 26, 499, 680, smallFont)

	u.text(2, "满足任一条件时切换到安全壁纸，并暂停轮换", 26, 147, 680, boldFont)
	u.project = u.check(2, "复制投影", 26, 189, 160)
	u.text(2, "检测到同一桌面被复制到其他屏幕时启用。", 205, 193, 505, smallFont)
	u.extra = u.check(2, "新增扩展屏幕", 26, 234, 168)
	u.text(2, "活动屏幕数超过", 205, 238, 124, font)
	u.baseline = u.field(2, 336, 234, 55)
	u.text(2, "块时启用", 400, 238, 92, font)
	u.button(2, "使用当前屏幕数", autoBaseline, 522, 230, 190)
	u.meeting = u.check(2, "会议应用在前台", 26, 279, 176)
	u.text(2, "适用于 Teams、Zoom、腾讯会议、Webex 等。", 205, 283, 502, smallFont)
	u.text(2, "其他前台程序", 26, 328, 166, font)
	u.safeFront = u.field(2, 205, 324, 507)
	u.text(2, "填写程序名，以逗号分隔。清空后不再按指定程序触发。", 205, 361, 506, smallFont)
	u.safeWhen = u.schedule(2, "安全时段", 399)
	u.text(2, "规则有检测延迟。开始投影或共享前，请先手动开启安全壁纸并确认。", 26, 499, 682, smallFont)

	u.note = u.ctrl(-1, "STATIC", "", 0, 26, 539, 448, 48, 0)
	send(u.note, 0x30, smallFont, 1)
	u.button(-1, "取消", 2, 488, 541, 100)
	u.button(-1, "保存并应用", autoSave, 598, 541, 114)
	u.reload(autoEngine.rules)
}

func ruleChecked(h uintptr) bool { return send(h, 0xf0, 0, 0) == 1 }
func ruleCheck(h uintptr, v bool) {
	var n uintptr
	if v {
		n = 1
	}
	send(h, 0xf1, n, 0)
}
func ruleText(h uintptr) string {
	buf := make([]uint16, 32768)
	user.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}
func ruleCombo(h uintptr, index int, items []string) {
	setRawChoices(h, items)
	send(h, 0x14e, uintptr(index), 0)
}
func (sw scheduleWidgets) load(v ruleTime) {
	ruleCheck(sw.active, v.Enabled)
	setText(sw.start, v.Start)
	setText(sw.end, v.End)
	for i, h := range sw.days {
		ruleCheck(h, v.Week&(1<<i) != 0)
	}
}
func (sw scheduleWidgets) read() ruleTime {
	v := ruleTime{Enabled: ruleChecked(sw.active), Start: ruleText(sw.start), End: ruleText(sw.end)}
	for i, h := range sw.days {
		if ruleChecked(h) {
			v.Week |= 1 << i
		}
	}
	return v
}

func (u *autoDialog) combos() {
	modes := []string{tr("沿用主设置"), tr("自动切换场景")}
	names := []string{}
	for _, s := range u.draft.Scenes {
		names = append(names, s.Name)
		modes = append(modes, tr("手动 · ")+s.Name)
	}
	ruleCombo(u.mode, u.draft.Mode, modes)
	ruleCombo(u.selectScene, u.index, names)
}
func (u *autoDialog) reload(r automationRules) {
	u.draft = r
	u.index = max(0, r.Mode-2)
	u.combos()
	u.showScene()
	for i, state := range []bool{r.PauseFull, r.PauseVideo, r.PausePPT, r.PauseRemote, r.PauseBattery} {
		ruleCheck(u.pause[i], state)
	}
	setText(u.running, r.PauseRunning)
	ruleCheck(u.project, r.SafeProject)
	ruleCheck(u.extra, r.SafeExtra)
	ruleCheck(u.meeting, r.SafeMeeting)
	setText(u.safeFront, r.SafeForeground)
	setText(u.baseline, strconv.Itoa(r.Baseline))
	u.safeWhen.load(r.SafeWhen)
	setText(u.note, "保存后自动应用。取消会放弃本窗口的所有未保存修改。")
}
func (u *autoDialog) showScene() {
	s := u.draft.Scenes[u.index]
	setText(u.name, s.Name)
	setText(u.dirs, strings.Join(s.Dirs, "; "))
	setText(u.interval, strconv.Itoa(s.Minutes))
	setText(u.brightness, strconv.Itoa(s.Brightness))
	setText(u.foreground, s.Foreground)
	for i, state := range []bool{s.Paused, s.Safe, s.Favorites, s.Mirror, s.Fade} {
		ruleCheck(u.flags[i], state)
	}
	u.when.load(s.When)
}
func (u *autoDialog) switchPage(page int) {
	if page == u.page {
		return
	}
	for _, h := range u.groups[u.page] {
		user.NewProc("ShowWindow").Call(h, 0)
	}
	u.page = page
	for _, h := range u.groups[page] {
		user.NewProc("ShowWindow").Call(h, 4)
	}
	for _, tab := range u.tabs {
		user.NewProc("InvalidateRect").Call(tab, 0, 0)
	}
}

func splitRuleFolders(raw string) []string {
	var dirs []string
	for _, s := range strings.FieldsFunc(raw, func(r rune) bool { return strings.ContainsRune(";；\n\r", r) }) {
		if dir := strings.Trim(strings.TrimSpace(s), "\""); dir != "" {
			dirs = append(dirs, filepath.Clean(dir))
		}
	}
	return uniquePaths(dirs)
}

func (u *autoDialog) commitScene() error {
	s := u.draft.Scenes[u.index]
	s.Name = ruleText(u.name)
	s.Dirs = splitRuleFolders(ruleText(u.dirs))
	var err error
	if s.Minutes, err = strconv.Atoi(ruleText(u.interval)); err != nil {
		return errors.New("请填写整数换图间隔")
	}
	if s.Brightness, err = strconv.Atoi(ruleText(u.brightness)); err != nil {
		return errors.New("请填写整数壁纸亮度")
	}
	s.Paused, s.Safe, s.Favorites, s.Mirror, s.Fade = ruleChecked(u.flags[0]), ruleChecked(u.flags[1]), ruleChecked(u.flags[2]), ruleChecked(u.flags[3]), ruleChecked(u.flags[4])
	s.When = u.when.read()
	s.Foreground = ruleText(u.foreground)
	if err = s.valid(); err != nil {
		return err
	}
	u.draft.Scenes[u.index] = s
	return nil
}
func (u *autoDialog) selectItem(mode, scene int) {
	err := u.commitScene()
	if err == nil && mode >= 0 && mode <= len(u.draft.Scenes)+1 && scene >= 0 && scene < len(u.draft.Scenes) {
		u.index, u.draft.Mode = scene, mode
		u.showScene()
	} else if err != nil {
		u.switchPage(0)
		setText(u.note, err.Error())
	}
	u.combos()
}
func (u *autoDialog) save() error {
	if err := u.commitScene(); err != nil {
		u.switchPage(0)
		return err
	}
	r := u.draft
	r.Smart, r.Art = autoEngine.rules.Smart, autoEngine.rules.Art
	r.PauseFull, r.PauseVideo, r.PausePPT, r.PauseRemote, r.PauseBattery = ruleChecked(u.pause[0]), ruleChecked(u.pause[1]), ruleChecked(u.pause[2]), ruleChecked(u.pause[3]), ruleChecked(u.pause[4])
	r.PauseRunning = ruleText(u.running)
	r.SafeProject, r.SafeExtra, r.SafeMeeting = ruleChecked(u.project), ruleChecked(u.extra), ruleChecked(u.meeting)
	r.SafeForeground = ruleText(u.safeFront)
	r.SafeWhen = u.safeWhen.read()
	if err := r.SafeWhen.valid(); err != nil {
		u.switchPage(2)
		return err
	}
	n, err := strconv.Atoi(ruleText(u.baseline))
	if err != nil || n < 1 || n > 64 {
		u.switchPage(2)
		return errors.New("常用屏幕数请填 1 到 64")
	}
	r.Baseline = n
	if err := storeRules(autoEngine.path, r); err != nil {
		return err
	}
	autoEngine = ruleEngine{path: autoEngine.path, rules: r, screens: autoEngine.screens}
	return nil
}

func (u *autoDialog) chooseFolder() {
	if err := windowsInitFolderDialog(); err != nil {
		setText(u.note, "无法打开选择器，也可以直接输入完整路径。")
		return
	}
	defer syscall.NewLazyDLL("ole32.dll").NewProc("CoUninitialize").Call()
	var display, path [260]uint16
	info := struct {
		owner, root        uintptr
		displayName, title *uint16
		flags              uint32
		callback, param    uintptr
		image              int32
	}{owner: u.hwnd, displayName: &display[0], title: wide("添加此场景使用的图片目录"), flags: 0x51}
	pidl, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return
	}
	defer syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree").Call(pidl)
	ok, _, _ := shell.NewProc("SHGetPathFromIDListW").Call(pidl, uintptr(unsafe.Pointer(&path[0])))
	if ok == 0 {
		setText(u.note, "请直接填写完整路径。")
		return
	}
	dirs := splitRuleFolders(ruleText(u.dirs) + ";" + syscall.UTF16ToString(path[:]))
	setText(u.dirs, strings.Join(dirs, "; "))
}
func windowsInitFolderDialog() error {
	result, _, _ := syscall.NewLazyDLL("ole32.dll").NewProc("CoInitializeEx").Call(0, 2)
	if int32(result) < 0 {
		return fmt.Errorf("COM 初始化失败 (%x)", result)
	}
	return nil
}

func automationProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	u := &autoUI
	switch msg {
	case wmPaint:
		var ps paintStruct
		dc, _, _ := user.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		box(dc, rect{0, 0, autoWidth, autoHeight}, white, white, 0)
		box(dc, rect{0, 0, autoWidth, 67}, 0x103e4c, 0x103e4c, 0)
		label(dc, rect{26, 5, 294, 61}, "场景与自动化", headingFont, white, 0)
		label(dc, rect{336, 14, 436, 52}, "运行模式", font, 0xcbf5ed, 2)
		box(dc, rect{26, 528, autoWidth - 26, 529}, 0xe2e9eb, 0xe2e9eb, 0)
		user.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	case 0x2b:
		d := *(**drawItem)(unsafe.Pointer(&l))
		if d == nil {
			return 0
		}
		selected := int(d.ID) == autoTab+u.page || d.ID == autoSave
		fill, border, fg := uintptr(white), uintptr(0xcfdde1), uintptr(ink)
		if selected {
			fill, border, fg = teal, teal, white
		}
		if d.State&1 != 0 {
			fill, border, fg = 0x10483f, 0x10483f, white
		}
		saved, _, _ := gdi.NewProc("SaveDC").Call(d.DC)
		box(d.DC, d.Bounds, white, white, 0)
		box(d.DC, d.Bounds, fill, border, 8)
		label(d.DC, d.Bounds, editText(d.Window), font, fg, 1)
		if d.State&0x10 != 0 && d.State&0x200 == 0 {
			r := d.Bounds
			r.Left += 4
			r.Right -= 4
			r.Top += 4
			r.Bottom -= 4
			user.NewProc("DrawFocusRect").Call(d.DC, uintptr(unsafe.Pointer(&r)))
		}
		gdi.NewProc("RestoreDC").Call(d.DC, saved)
		return 1
	case 0x135, 0x138:
		color := uintptr(ink)
		if l == u.note {
			color = teal
		}
		gdi.NewProc("SetTextColor").Call(w, rgb(color))
		gdi.NewProc("SetBkColor").Call(w, rgb(white))
		return whiteBrush
	case wmCommand:
		switch w & 0xffff {
		case autoTab, autoTab + 1, autoTab + 2:
			u.switchPage(int(w&0xffff) - autoTab)
		case autoMode:
			if w>>16 == 1 {
				m := int(send(u.mode, 0x147, 0, 0))
				i := u.index
				if m >= 2 {
					i = m - 2
				}
				u.selectItem(m, i)
			}
		case autoEdit:
			if w>>16 == 1 {
				u.selectItem(u.draft.Mode, int(send(u.selectScene, 0x147, 0, 0)))
			}
		case autoChoose:
			u.selectItem(u.index+2, u.index)
		case autoFolder:
			u.chooseFolder()
		case autoBaseline:
			n := autoEngine.screens
			if n == 0 {
				raw, _, _ := user.NewProc("GetSystemMetrics").Call(80)
				n = int(raw)
			}
			setText(u.baseline, strconv.Itoa(max(1, n)))
		case autoSave:
			if err := u.save(); err != nil {
				setText(u.note, err.Error())
				return 0
			}
			user.NewProc("DestroyWindow").Call(hwnd)
		case 2:
			user.NewProc("DestroyWindow").Call(hwnd)
		}
	case wmDestroy:
		*u = autoDialog{}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return v
	}
	return 0
}
