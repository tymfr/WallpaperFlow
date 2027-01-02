package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"unsafe"
)

const (
	welcomeW         = 900
	welcomeH         = 510
	coverW           = 350
	welcomeDraftFile = "welcome-draft.json"
	welcomeRemove    = 4900 + iota
	welcomeUp
	welcomeRetry
	welcomeExample
	welcomeTravel
	welcomeMore
	welcomeCustom
	welcomeSplit
	welcomeDesktop
	welcomeAuto
	welcomeStatic
	welcomePreset
)

var presets = []int{1, 5, 15, 30, 60}

type welcomeDraft struct {
	Dirs                              []string
	Minutes                           string
	Second, Split, Independent, Login bool
}
type welcomeUI struct {
	dirs                []string
	second, more, dirty bool
	buttons             map[uintptr]uintptr
	cancel              context.CancelFunc
	updates             <-chan welcomeResult
	result              welcomeResult
	message             string
	screens             int
}

var wizard welcomeUI

func welcomeOpen() bool { return hub.window != 0 && hub.page == idWelcome }

func setupWelcome(h uintptr) {
	d := welcomeDraft{current.Directories, strconv.Itoa(current.Minutes), false, !current.Mirror, !current.SharedDesktops, autoStart}
	if needsSetup {
		saved := d
		if err := readJSON(welcomeDraftFile, &saved); err == nil && len(saved.Minutes) <= 5 {
			d = saved
		}
	}
	wizard = welcomeUI{dirs: uniquePaths(d.Dirs), buttons: map[uintptr]uintptr{}, second: d.Second && len(d.Dirs) > 0}
	btn := func(id uintptr, s string, x, y, w, height int32) {
		wizard.buttons[id] = formControl(h, "BUTTON", tr(s), 0x1000b, x, y, w, height, id)
	}
	btn(hubBrowse, "＋  选择图片文件夹", 384, 166, 482, 54)
	btn(welcomeExample, "风光精选   ＋", 384, 264, 235, 54)
	btn(welcomeTravel, "旅行相册   ＋", 631, 264, 235, 54)
	hub.folder = formCombo(h, 384, 257, 482, nil, 0)
	btn(welcomeUp, "设为首选", 384, 296, 142, 32)
	btn(welcomeRemove, "移除", 536, 296, 110, 32)
	btn(welcomeRetry, "重新检查", 656, 296, 132, 32)
	btn(welcomeStatic, "只设这一张", 532, 438, 150, 46)
	unit := tr("分钟")
	if appearance.Language == 2 {
		unit = "min"
	}
	for i, n := range presets {
		btn(welcomePreset+uintptr(i), fmt.Sprintf("%d %s", n, unit), 384+int32(i)*98, 166, 90, 45)
	}
	hub.minutes = formControl(h, "EDIT", d.Minutes, 0x812081|0x10000, 384, 229, 91, 34, welcomeCustom)
	send(hub.minutes, 0x30, boldFont, 1)
	btn(welcomeMore, "更多设置（可选）", 384, 342, 226, 34)
	check := func(id uintptr, s string, x, w int32, on bool) uintptr {
		b := formControl(h, "BUTTON", tr(s), 0x10003, x, 380, w, 30, id)
		setTick(b, on)
		return b
	}
	hub.split = check(welcomeSplit, "每屏不同", 384, 145, d.Split)
	hub.independent = check(welcomeDesktop, "虚拟桌面独立轮换", 531, 205, d.Independent)
	hub.auto = check(welcomeAuto, "开机启动", 740, 131, d.Login)
	btn(idJourney110, "导入个人档案", 532, 438, 164, 46)
	btn(hubClose, "稍后设置", 384, 438, 132, 46)
	btn(hubApply, "下一步", 716, 438, 150, 46)
	shell.NewProc("DragAcceptFiles").Call(h, 1)
	user.NewProc("SetTimer").Call(h, 1, 120, 0)
	welcomeScan(0)
}

func welcomeScan(index int) {
	if wizard.cancel != nil {
		wizard.cancel()
	}
	wizard.result = welcomeResult{}
	wizard.message = ""
	wizard.updates = nil
	setRawChoices(hub.folder, wizard.dirs)
	setSelection(hub.folder, index)
	if len(wizard.dirs) > 0 {
		ctx, cancel := context.WithCancel(context.Background())
		wizard.cancel = cancel
		wizard.updates = scanWelcome(ctx, slices.Clone(wizard.dirs), max(32, len(displays.screens)*2))
	} else {
		wizard.second = false
	}
	welcomeLayout()
}

func welcomeAdd(paths ...string) {
	if len(paths) == 0 {
		wizard.message = tr("请拖入图片文件夹。")
		welcomeRefresh()
		return
	}
	wizard.dirs = uniquePaths(append(wizard.dirs, paths...))
	wizard.second = false
	wizard.dirty = true
	welcomeScan(pathIndex(wizard.dirs, paths[0]))
}

func welcomeLayout() {
	second, empty := wizard.second, len(wizard.dirs) == 0
	for id, b := range wizard.buttons {
		show := false
		switch id {
		case idJourney110:
			show = !second && len(wizard.dirs) == 0
		case hubApply, hubClose:
			show = true
		case hubBrowse:
			show = !second
		case welcomeExample, welcomeTravel:
			show = !second && empty
		case welcomeRemove, welcomeUp, welcomeRetry:
			show = !second && !empty
		case welcomeStatic:
			show = !second && wizard.result.done && len(wizard.result.photos) == 1
		default:
			show = second
		}
		deskShow(b, show)
	}
	deskShow(hub.folder, !second && !empty)
	deskShow(hub.minutes, second)
	for _, c := range []uintptr{hub.split, hub.independent, hub.auto} {
		deskShow(c, second && wizard.more)
	}
	next, back := "下一步", "稍后设置"
	if second {
		next, back = "开始轮换", "上一步"
	}
	setText(wizard.buttons[hubApply], tr(next))
	setText(wizard.buttons[hubClose], tr(back))
	welcomeRefresh()
}

func welcomeReady() bool {
	if len(wizard.result.photos) < 2 || privateMode() {
		return false
	}
	if !wizard.second {
		return true
	}
	n, err := strconv.Atoi(editText(hub.minutes))
	return err == nil && n >= 1 && n <= 1440 && (!ticked(hub.split) || wizard.result.done || len(wizard.result.photos) >= len(displays.screens))
}
func welcomeRefresh() {
	if !welcomeOpen() {
		return
	}
	var on uintptr
	if welcomeReady() {
		on = 1
	}
	user.NewProc("EnableWindow").Call(wizard.buttons[hubApply], on)
	user.NewProc("RedrawWindow").Call(hub.window, 0, 0, 0x81)
}

func saveWelcomeDraft() error {
	if !needsSetup || !wizard.dirty {
		return nil
	}
	d := welcomeDraft{wizard.dirs, editText(hub.minutes), wizard.second, ticked(hub.split), ticked(hub.independent), ticked(hub.auto)}
	if err := atomicJSON(dataPath(welcomeDraftFile), d); err != nil {
		return err
	}
	wizard.dirty = false
	return nil
}
func welcomeTick() {
	if wizard.dirty {
		if e := saveWelcomeDraft(); e != nil {
			wizard.dirty = false
			wizard.message = e.Error()
			welcomeRefresh()
		}
	}
	if wizard.screens != len(displays.screens) {
		wizard.screens = len(displays.screens)
		welcomeRefresh()
	}
	select {
	case res, ok := <-wizard.updates:
		if !ok {
			wizard.updates = nil
			return
		}
		wizard.result = res
		if res.done && len(res.photos) < 2 {
			if wizard.second {
				wizard.dirty = true
			}
			wizard.second = false
		}
		welcomeLayout()
	default:
	}
}

func welcomeAction(id uintptr) error {
	if privateMode() {
		return errors.New(tr("请先退出安全模式。"))
	}
	h := hub.window
	wizard.message = ""
	index := selected(hub.folder)
	switch id {
	case idJourney110:
		return openJourney110()
	case hubClose, 2:
		if wizard.second && id == hubClose {
			wizard.second = false
			wizard.dirty = true
			welcomeLayout()
			return nil
		}
		if err := saveWelcomeDraft(); err != nil {
			return err
		}
		send(h, wmClose, 0, 0)
		return nil
	case hubApply, 1:
		if !welcomeReady() {
			return nil
		}
		if wizard.second {
			return startWelcome()
		}
		wizard.second = true
		wizard.dirty = true
		welcomeLayout()
		user.NewProc("SetFocus").Call(wizard.buttons[hubApply])
	case hubBrowse:
		dir, err := chooseFolder(h, tr("图片文件夹"))
		if err != nil {
			return err
		}
		if h == hub.window && dir != "" {
			welcomeAdd(dir)
		}
	case welcomeExample, welcomeTravel:
		path, err := exampleFolder(int(id - welcomeExample))
		if err != nil {
			return err
		}
		welcomeAdd(path)
	case welcomeRemove, welcomeUp:
		if index >= len(wizard.dirs) {
			return nil
		}
		if id == welcomeRemove {
			wizard.dirs = slices.Delete(wizard.dirs, index, index+1)
		} else {
			first := wizard.dirs[index]
			copy(wizard.dirs[1:], wizard.dirs[:index])
			wizard.dirs[0] = first
		}
		wizard.dirty = true
		welcomeScan(0)
	case welcomeRetry:
		welcomeScan(index)
	case welcomeMore:
		wizard.more = !wizard.more
		welcomeLayout()
	case welcomeSplit, welcomeDesktop, welcomeAuto:
		wizard.dirty = true
		welcomeRefresh()
	case welcomeStatic:
		if plan.Paused || displays.busy {
			return errors.New(tr("场景已暂停或屏幕忙，请稍后重试。"))
		}
		if len(wizard.result.photos) != 1 || !wizard.result.done {
			return nil
		}
		file := wizard.result.photos[0]
		if !allowed(file) {
			return errors.New(tr("此图片不符合当前轮换筛选条件。"))
		}
		if err := applyCurrentGroup(photoSet{file}); err != nil {
			return err
		}
		if rotating() {
			stopWall()
		}
		status = tr("已设置静态壁纸，未开启轮换。")
		send(h, wmClose, 0, 0)
		refreshPanel()
	default:
		if id >= welcomePreset && id < welcomePreset+uintptr(len(presets)) {
			setText(hub.minutes, strconv.Itoa(presets[id-welcomePreset]))
		}
	}
	return nil
}

func welcomeEvent(h uintptr, msg uint32, w, l uintptr) (uintptr, bool) {
	switch msg {
	case wmPaint:
		var ps paintStruct
		dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
		paintWelcome(dc)
		user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	case 0x2b:
		d := *(**drawItem)(unsafe.Pointer(&l))
		if d.Type != 4 {
			return 0, false
		}
		drawWelcomeButton(d)
		return 1, true
	case 0x233:
		dropFolders(w)
	case wmCommand:
		if w>>16 == 0 {
			if err := welcomeAction(w & 0xffff); err != nil && hub.window == h {
				wizard.message = err.Error()
				welcomeRefresh()
			}
		} else if w&0xffff == welcomeCustom && w>>16 == 0x300 && hub.minutes == l {
			wizard.message = ""
			wizard.dirty = true
			welcomeRefresh()
		}
	case wmTimer:
		if w != 1 {
			return 0, false
		}
		welcomeTick()
	case wmClose:
		if err := saveWelcomeDraft(); err != nil {
			wizard.message = err.Error()
			welcomeRefresh()
			return 0, true
		}
		return 0, false
	case wmDestroy:
		_ = saveWelcomeDraft()
		if wizard.cancel != nil {
			wizard.cancel()
		}
		user.NewProc("KillTimer").Call(h, 1)
		wizard = welcomeUI{}
		return 0, false
	default:
		return 0, false
	}
	return 0, true
}

func welcomeHint() string {
	if wizard.message != "" {
		return wizard.message
	}
	count := len(wizard.result.photos)
	if len(wizard.dirs) == 0 {
		return tr("至少需要两张可用图片。")
	}
	if count < 2 {
		if !wizard.result.done {
			return tr("正在检查图片…")
		}
		if count == 1 {
			return tr("只有一张可用图片，可以继续添加文件夹。")
		}
		if wizard.result.unreadable {
			return tr("无法读取图片，请检查文件权限或换个文件夹。")
		}
		return tr("没有找到 JPG、JPEG、PNG 或 BMP 图片。")
	}
	n := strconv.Itoa(count)
	if wizard.result.limited {
		n += "+"
	}
	if !wizard.second {
		return fmt.Sprintf(tr("已验证 %s 张图片，开始轮换后继续建立索引。"), n)
	}
	if !welcomeReady() {
		if m, e := strconv.Atoi(editText(hub.minutes)); e != nil || m < 1 || m > 1440 {
			return tr("请输入 1 至 1440 之间的整数。")
		}
		return tr("正在检查更多图片…")
	}
	screens := max(1, len(displays.screens))
	note := tr("同图")
	if screens == 1 {
		note = tr("单屏轮换")
	} else if ticked(hub.split) {
		note = tr("每屏不同")
		if count < screens {
			note = tr("图片不足，将使用同图")
		}
	}
	return fmt.Sprintf(tr("%s 张图片  ·  %d 块屏幕  ·  %s"), n, screens, note)
}

func drawWelcomeCover(dc uintptr, w, h int32, p []byte) {
	if len(p) != coverW*welcomeH*4 {
		return
	}
	if w == coverW && h == welcomeH {
		flowBlit(dc, 0, 0, w, h, p)
		return
	}
	// Crop only the decorative preview, keeping the original aspect ratio.
	sw, sh := min(int32(coverW), welcomeH*w/h), min(int32(welcomeH), coverW*h/w)
	info := [10]int32{40, coverW, -welcomeH, 1 | 32<<16}
	old, _, _ := gdi.NewProc("SetStretchBltMode").Call(dc, 4)
	gdi.NewProc("StretchDIBits").Call(dc, 0, 0, uintptr(w), uintptr(h), uintptr((coverW-sw)/2), uintptr((welcomeH-sh)/2), uintptr(sw), uintptr(sh), uintptr(unsafe.Pointer(&p[0])), uintptr(unsafe.Pointer(&info)), 0, 0xcc0020)
	gdi.NewProc("SetStretchBltMode").Call(dc, old)
}
func paintWelcome(dc uintptr) {
	grid := editorGrid(hub.window)
	box(dc, grid.area(rect{0, 0, welcomeW, welcomeH}), white, white, 0)
	preview := wizard.result.cover
	name, desc := tr("星河入梦"), tr("示例壁纸  ·  星河系列")
	if len(preview) == 0 {
		preview = welcomeCover()
	} else {
		name = filepath.Base(wizard.result.photos[0])
		desc = filepath.Base(filepath.Dir(wizard.result.photos[0]))
		if pathUnder(wizard.result.photos[0], []string{dataPath("Samples")}) {
			if name == "1.jpg" {
				name = tr("星河入梦")
			} else if name == "4.jpg" {
				name = tr("暮色来信")
			}
			desc = fmt.Sprintf(tr("已选 %d 张  ·  %d 块屏幕"), len(wizard.result.photos), max(1, len(displays.screens)))
		}
	}
	drawWelcomeCover(dc, grid.x(coverW), grid.y(welcomeH), preview)
	box(dc, grid.area(rect{22, 23, 155, 56}), 0x0b283e, 0x234457, 16)
	label(dc, grid.area(rect{22, 23, 155, 56}), tr("壁纸预览"), smallFont, 0x78e5d8, 1)
	offline := grid.area(rect{162, 23, 331, 56})
	box(dc, offline, 0x0b283e, 0x234457, 16)
	label(dc, offline, tr("本机处理 · 离线可用"), smallFont, 0x78e5d8, 1|0x8000)
	label(dc, grid.area(rect{28, 395, 330, 444}), name, desk.title, white, 0x8000)
	label(dc, grid.area(rect{28, 442, 330, 475}), desc, smallFont, white, 0x8000)
	text := func(y int32, s string, f, color uintptr) {
		label(dc, grid.area(rect{384, y, 866, y + 34}), s, f, color, 0x8000)
	}
	step1, step2 := tr("1  选择图片目录"), tr("2  设置轮换间隔")
	c := uintptr(muted)
	if wizard.second {
		step1 = "✓  " + tr("选择图片目录")
		c = teal
	}
	text(18, step1, boldFont, teal)
	box(dc, grid.area(rect{574, 35, 665, 36}), 0xcfdde1, 0xcfdde1, 0)
	label(dc, grid.area(rect{665, 18, 866, 52}), step2, boldFont, c, 2)
	box(dc, grid.area(rect{384, 68, 866, 69}), 0xdce6ea, 0xdce6ea, 0)
	hintY := int32(348)
	if !wizard.second {
		text(87, tr("桌面图片放在哪个文件夹？"), desk.title, ink)
		text(122, tr("选择或拖入一个或多个文件夹，自动包含子目录。"), smallFont, muted)
		if len(wizard.dirs) == 0 {
			text(226, tr("也可以用示例文件夹体验"), smallFont, muted)
		} else {
			text(222, fmt.Sprintf(tr("已选 %d 个文件夹，展开查看或调整顺序"), len(wizard.dirs)), smallFont, muted)
		}
	} else {
		text(87, tr("多久换一次壁纸？"), desk.title, ink)
		text(122, tr("默认每 5 分钟换一次，以后可以随时调整。"), smallFont, muted)
		label(dc, grid.area(rect{489, 228, 866, 264}), tr("分钟    ·    可输入 1 至 1440 之间的整数"), smallFont, muted, 0)
		hintY = 283
	}
	fill, fg := uintptr(pale), uintptr(teal)
	if wizard.message != "" || (wizard.result.done || wizard.second) && !welcomeReady() {
		fill, fg = 0xfff2d8, 0x784716
	}
	box(dc, grid.area(rect{384, hintY, 866, hintY + 46}), fill, fill, 10)
	label(dc, grid.area(rect{397, hintY, 856, hintY + 46}), welcomeHint(), smallFont, fg, 0x8000)
	if tip := welcomeFirstTip(); tip != "" {
		y := int32(395)
		if wizard.second {
			y = 383
		}
		label(dc, grid.area(rect{384, y, 866, 420}), tip, smallFont, muted, 0x8000)
	}
	box(dc, grid.area(rect{384, 421, 866, 422}), 0xdce6ea, 0xdce6ea, 0)
}

func welcomeFirstTip() string {
	if wizard.second {
		if wizard.more {
			return ""
		}
		return tr("首次使用可先用默认值，开始后按 Ctrl+K 查找功能。")
	}
	if len(wizard.dirs) == 0 {
		return tr("首次使用可先试用示例，随时能添加自己的图片。")
	}
	return tr("在「设置 → 帮助与关于」查看离线说明。")
}

func drawWelcomeButton(d *drawItem) {
	id, dc, r := uintptr(d.ID), d.DC, d.Bounds
	s := editText(d.Window)
	fill, edge, fg := uintptr(bg), uintptr(0xdce6ea), uintptr(ink)
	f, align := font, uintptr(1)
	switch id {
	case hubApply:
		fill, fg = teal, accentText()
		if d.State&4 != 0 {
			fill, fg = 0xdce6ea, muted
		}
		edge = fill
		f = boldFont
	case welcomeMore, hubClose:
		fill, edge, fg = white, white, muted
		if id == welcomeMore {
			if wizard.more {
				s = "▾  " + s
			} else {
				s = "▸  " + s
			}
		}
		align = 0
	case hubBrowse:
		fill, edge, fg, f = pale, teal, teal, boldFont
	default:
		if id >= welcomePreset && id < welcomePreset+uintptr(len(presets)) && editText(hub.minutes) == strconv.Itoa(presets[id-welcomePreset]) {
			fill, edge, fg = pale, teal, teal
		}
	}
	if d.State&1 != 0 {
		fill = 0xafdcd3
		fg = ink
	}
	if d.State&0x210 == 0x10 {
		edge = teal
	}
	box(dc, r, white, white, 0)
	box(dc, r, fill, edge, 10)
	if id == welcomeExample || id == welcomeTravel {
		thumb := landscapeIcon
		if id == welcomeTravel {
			thumb = travelIcon
		}
		flowRound(dc, rect{11, 8, 61, 46}, 6, func() { flowBlit(dc, 11, 8, 50, 38, thumb()) })
		r.Left += 52
	}
	label(dc, r, s, f, fg, align)
}
