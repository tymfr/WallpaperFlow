package desktop

import (
	"fmt"
	"strconv"
	"unsafe"
)

const (
	advancedClass = "PhotoRotatorAdvanced"
	advDefault    = 201
	advEnable     = 202
)

var advanced struct {
	registered           bool
	window, enable, note uintptr
	next, prev           keyRow
	extra                [6]keyRow
}

type keyRow struct{ mod, key uintptr }
type option struct {
	value uint32
	text  string
}

var modifiers = []option{
	{10, "Ctrl + Win"}, {3, "Ctrl + Alt"}, {6, "Ctrl + Shift"}, {5, "Alt + Shift"},
	{14, "Ctrl + Win + Shift"}, {11, "Ctrl + Win + Alt"}, {7, "Ctrl + Alt + Shift"},
	{12, "Win + Shift"}, {9, "Win + Alt"}, {13, "Win + Alt + Shift"}, {15, "Ctrl + Win + Alt + Shift"},
	{2, "Ctrl"}, {1, "Alt"}, {8, "Win"},
}
var primaryKeys = func() []option {
	var opts []option
	for _, k := range "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789" {
		opts = append(opts, option{uint32(k), string(k)})
	}
	for k := 0; k < 11; k++ {
		opts = append(opts, option{uint32(0x70 + k), "F" + strconv.Itoa(k+1)})
	}
	return append(opts, option{33, "Page Up"}, option{34, "Page Down"}, option{37, "←"}, option{39, "→"})
}()

func advControl(class, text string, flags uintptr, x, y, w, h int32, id uintptr) uintptr {
	child, err := createWindow(0, class, text, wsChild|wsVisible|flags, x, y, w, h, advanced.window, id)
	if err != nil {
		panic(err)
	}
	send(child, 0x30, font, 1)
	return child
}

func keyCombo(items []option, x, y, w int32) uintptr {
	cb := advControl("COMBOBOX", "", 0x210003, x, y, w, 280, 0)
	for _, item := range items {
		user.NewProc("SendMessageW").Call(cb, 0x143, 0, uintptr(unsafe.Pointer(wide(item.text))))
	}
	return cb
}

func keyChoice(title string, y int32) keyRow {
	sheetLabel(advanced.window, title, 54, y, 210)
	mods := keyCombo(modifiers, 287, y, 264)
	sheetLabel(advanced.window, "+", 570, y, 26)
	primary := keyCombo(primaryKeys, 606, y, 136)
	return keyRow{mods, primary}
}

func (row keyRow) selectKey(k shortcut) {
	for i, opt := range modifiers {
		if opt.value == k.Modifiers {
			send(row.mod, 0x14e, uintptr(i), 0)
		}
	}
	for i, opt := range primaryKeys {
		if opt.value == k.Key {
			send(row.key, 0x14e, uintptr(i), 0)
		}
	}
}

func (row keyRow) read() shortcut {
	m, k := send(row.mod, 0x147, 0, 0), send(row.key, 0x147, 0, 0)
	if m >= uintptr(len(modifiers)) || k >= uintptr(len(primaryKeys)) {
		return shortcut{}
	}
	return shortcut{modifiers[m].value, primaryKeys[k].value}
}

func keyTitles() []string {
	return []string{tr("下一张"), tr("上一张"), iqText("回收左屏", "Bin left"), iqText("回收右屏", "Bin right"), iqText("安全壁纸", "Safe"), iqText("恢复壁纸", "Restore"), iqText("锁定屏幕", "Lock photo"), iqText("快捷保护", "Protect")}
}
func selectedKeys() (shortcuts, shortcut) {
	e := advanced.extra
	return shortcuts{Next: advanced.next.read(), Previous: advanced.prev.read(), Left: e[0].read(), Right: e[1].read(), Safe: e[2].read(), Restore: e[3].read(), Lock: e[4].read(), Disabled: send(advanced.enable, 0xf0, 0, 0) == 0}, e[5].read()
}
func loadKeyChoices(keys shortcuts) {
	keys = keys.full()
	protect := vaultState.cfg.Key
	if !protect.supported() {
		protect = shortcut{3, 'H'}
	}
	for i, k := range append(keys.list()[2:], protect) {
		advanced.extra[i].selectKey(k)
	}
	advanced.next.selectKey(keys.Next)
	advanced.prev.selectKey(keys.Previous)
	state := uintptr(1)
	if keys.Disabled {
		state = 0
	}
	send(advanced.enable, 0xf1, state, 0)
	explainChoices()
}

func explainChoices() {
	enabled := send(advanced.enable, 0xf0, 0, 0)
	for _, h := range []uintptr{advanced.next.key, advanced.next.mod, advanced.prev.key, advanced.prev.mod} {
		user.NewProc("EnableWindow").Call(h, enabled)
	}
	for _, row := range advanced.extra {
		for _, h := range []uintptr{row.key, row.mod} {
			user.NewProc("EnableWindow").Call(h, enabled)
		}
	}
	keys, p := selectedKeys()
	text := iqText("回收操作无需确认。锁定屏幕会固定鼠标所在屏幕的照片。", "Recycling skips confirmation. Lock pins the photo under the pointer.")
	if enabled == 0 {
		text = tr("保存后停用全局快捷键。仍可使用窗口和托盘按钮。")
	} else if err := validateBindings(append(keys.list(), p)); err != nil {
		text = err.Error()
	}
	setText(advanced.note, text)
}

func openAdvanced() error {
	if advanced.window != 0 {
		displayForm(advanced.window)
		return nil
	}
	if !advanced.registered {
		if err := register(advancedClass, advancedProc, whiteBrush); err != nil {
			return err
		}
		advanced.registered = true
	}
	wnd, err := createSettingsForm(1, advancedClass, "拾景 · 快捷键", sheetW, sheetH, settingsFrame, mainWindow)
	if err != nil {
		return err
	}
	initAdvancedControls(wnd)
	if !embeddedSettings(wnd) {
		user.NewProc("EnableWindow").Call(mainWindow, 0)
	}
	displayForm(wnd)
	user.NewProc("SetFocus").Call(advanced.next.mod)
	return nil
}

func initAdvancedControls(wnd uintptr) {
	advanced.window = wnd
	advanced.enable = settingCheck(wnd, advEnable, tr("启用全局快捷键"), 504, 16, 264, 36)
	advanced.next = keyChoice(tr("下一张"), 81)
	advanced.prev = keyChoice(tr("上一张"), 133)
	for i, title := range keyTitles()[2:] {
		advanced.extra[i] = keyChoice(title, 185+int32(i)*52)
	}
	advanced.note = advControl("STATIC", "", 0, 35, 496, 730, 48, 0)
	send(advanced.note, 0x30, smallFont, 1)
	sheetAction(wnd, advDefault, "恢复默认", 32, 553, 138)
	sheetAction(wnd, 2, "取消", 524, 553, 110)
	sheetAction(wnd, 1, "保存", 645, 553, 123)
	attachSheet(wnd, "快捷键", 1, sheetGroup{69, 52, 8})
	loadKeyChoices(current.Hotkeys)
	if keysProblem != nil {
		setText(advanced.note, keysProblem.Error())
	}
}

func advancedProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if ok, res := sheetMessage(h, msg, w, l); ok {
		return res
	}
	switch msg {
	case 0x2b:
		return drawControl(l)
	case 0x135, 0x138:
		gdi.NewProc("SetTextColor").Call(w, rgb(ink))
		gdi.NewProc("SetBkColor").Call(w, rgb(white))
		return whiteBrush
	case wmCommand:
		switch w & 0xffff {
		case advDefault:
			loadKeyChoices(shortcuts{})
			advanced.extra[5].selectKey(shortcut{3, 'H'})
			explainChoices()
		case advEnable:
			explainChoices()
		case 0:
			if w>>16 == 1 && advanced.note != 0 {
				explainChoices()
			}
		case 1:
			keys, p := selectedKeys()
			if err := saveBindings(keys, p); err != nil {
				setText(advanced.note, fmt.Sprintf(tr("保存失败。%v"), fixedMessage(err.Error())))
				return 0
			}
			status = "已保存全局快捷键设置。"
			if keys.Disabled {
				status = "全局快捷键已停用。"
			} else if keysRunning.compat {
				status = "已启用快捷键。程序运行时优先使用系统占用的组合。"
			}
			refreshPanel()
			send(h, wmClose, 0, 0)
		case 2:
			send(h, wmClose, 0, 0)
		}
	case wmClose:
		embedded := embeddedSettings(h)
		if !embedded {
			user.NewProc("EnableWindow").Call(mainWindow, 1)
		}
		user.NewProc("DestroyWindow").Call(h)
		if !embedded {
			user.NewProc("SetForegroundWindow").Call(mainWindow)
		}
	case wmDestroy:
		advanced.window = 0
		advanced.note = 0
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
