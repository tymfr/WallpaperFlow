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
	advControl("STATIC", title, 0, 26, y+3, 78, 26, 0)
	mods := keyCombo(modifiers, 110, y, 218)
	advControl("STATIC", "+", 0, 339, y+2, 18, 26, 0)
	primary := keyCombo(primaryKeys, 365, y, 139)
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

func loadKeyChoices(keys shortcuts) {
	keys = keys.effective()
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
	text := "保存后立即生效。退出拾景时释放快捷键。"
	if enabled == 0 {
		text = "保存后停用全局快捷键。仍可使用窗口和托盘按钮。"
	} else if advanced.next.read().reservedDefault() || advanced.prev.read().reservedDefault() {
		text = "Ctrl + Win + N / P 可能已被系统占用。程序运行时，选中的组合优先用于换图，退出后恢复原用途。"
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
	wnd, err := createCentered(1, advancedClass, "高级设置 · 全局快捷键", 530, 304, 0x00c80000, mainWindow)
	if err != nil {
		return err
	}
	initAdvancedControls(wnd)
	user.NewProc("EnableWindow").Call(mainWindow, 0)
	displayForm(wnd)
	user.NewProc("SetFocus").Call(advanced.next.mod)
	return nil
}

func initAdvancedControls(wnd uintptr) {
	advanced.window = wnd
	advanced.enable = advControl("BUTTON", "启用全局快捷键", 0x10003, 24, 16, 240, 30, advEnable)
	send(advanced.enable, 0x30, boldFont, 1)
	advanced.next = keyChoice("下一张", 65)
	advanced.prev = keyChoice("上一张", 113)
	advanced.note = advControl("STATIC", "", 0, 26, 161, 478, 72, 0)
	send(advanced.note, 0x30, smallFont, 1)
	advControl("BUTTON", "恢复默认", 0x1000b, 24, 244, 118, 38, advDefault)
	advControl("BUTTON", "取消", 0x1000b, 288, 244, 100, 38, 2)
	advControl("BUTTON", "保存", 0x1000b, 400, 244, 104, 38, 1)
	loadKeyChoices(current.Hotkeys)
	if keysProblem != nil {
		setText(advanced.note, keysProblem.Error())
	}
}

func advancedProc(h uintptr, msg uint32, w, l uintptr) uintptr {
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
		case advEnable:
			explainChoices()
		case 0:
			if w>>16 == 1 && advanced.note != 0 {
				explainChoices()
			}
		case 1:
			keys := shortcuts{Next: advanced.next.read(), Previous: advanced.prev.read(), Disabled: send(advanced.enable, 0xf0, 0, 0) == 0}
			if err := saveKeys(keys); err != nil {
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
		user.NewProc("EnableWindow").Call(mainWindow, 1)
		user.NewProc("DestroyWindow").Call(h)
		user.NewProc("SetForegroundWindow").Call(mainWindow)
	case wmDestroy:
		advanced.window = 0
		advanced.note = 0
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
