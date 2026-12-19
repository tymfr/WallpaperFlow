package main

import (
	"strings"
)

const (
	hubClass  = "WallpaperFlowHub"
	hubWidth  = 616
	hubHeight = 446
	hubBrowse = 4410 + iota
	hubApply
	hubClose
	hubReport
	hubFeedback
	hubUpdates
	hubRestore
	hubFolder
	hubSettings
	hubDisplays
	hubSaveDisplay
	hubPull
	hubPush
)

var hub struct {
	backdrop, tint, glow, motion, fixed                                                            uintptr
	registered                                                                                     bool
	window, page, folder, minutes, auto, split, independent, theme, language, notice, device, mode uintptr
}

func openHub(page uintptr) error {
	if page == idWelcome && mainWindow != 0 {
		if v, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow); v == 0 {
			showPanel()
		}
	}
	if hub.window != 0 {
		if hub.page == page {
			displayForm(hub.window)
			return nil
		}
		user.NewProc("DestroyWindow").Call(hub.window)
	}
	if !hub.registered {
		if err := register(hubClass, hubProc, whiteBrush); err != nil {
			return err
		}
		hub.registered = true
	}
	name := map[uintptr]string{idWelcome: "初始向导", idHelp: "帮助与关于", idAppearance: "外观与语言", idDisplaySettings: "显示器设置", hubSettings: "数据与恢复", hubDaylight: "日出日落与壁纸联动"}[page]
	w, height := int32(hubWidth), int32(hubHeight)
	if page == idWelcome {
		w, height = welcomeW, welcomeH
	}
	h, err := centered(hubClass, "拾景  ·  "+tr(name), w, height, 0x02c80000)
	if err != nil {
		return err
	}
	setupHub(h, page)
	displayForm(h)
	return nil
}
func hubLabel(s string, x, y, w int32, bold bool) uintptr {
	h := formControl(hub.window, "STATIC", tr(s), 0x4080, x, y, w, 28, 0)
	if bold {
		send(h, 0x30, boldFont, 1)
	}
	return h
}
func hubBtn(id uintptr, s string, x, y, w int32) uintptr {
	return formControl(hub.window, "BUTTON", tr(s), 0x1000b, x, y, w, 36, id)
}
func setupHub(h, page uintptr) {
	hub.window, hub.page = h, page
	setWindowIcons(h)
	if page == idWelcome {
		setupWelcome(h)
		return
	}
	hub.notice = hubLabel("", 26, 344, 566, false)
	switch page {
	case idAppearance:
		hubLabel("外观与语言", 26, 24, 550, true)
		hubLabel("主题", 26, 90, 170, false)
		hub.theme = formCombo(h, 218, 85, 353, []string{tr("跟随系统"), tr("浅色"), tr("深色"), tr("沉浸 · 跟随壁纸"), tr("极简")}, 0)
		setSelection(hub.theme, appearance.Theme)
		if appearance.Minimal {
			setSelection(hub.theme, 4)
		}
		hubLabel("语言", 26, 160, 170, false)
		hub.language = formCombo(h, 218, 155, 353, []string{"简体中文", "繁體中文", "English"}, 0)
		setSelection(hub.language, appearance.Language)
		check := func(name string, x, w int32, on bool) uintptr {
			c := formControl(h, "BUTTON", tr(name), 0x10003, x, 199, w, 31, 0)
			setTick(c, on)
			return c
		}
		hub.backdrop = check("壁纸背景", 26, 132, !appearance.NoBackdrop)
		hub.tint = check("壁纸跟色", 166, 165, !appearance.NoTint)
		hub.glow = check("背景微光", 338, 112, !appearance.NoGlow)
		hub.motion = check("界面动效", 465, 134, !appearance.ReduceMotion)
		hubLabel("固定颜色", 26, 245, 170, false)
		hub.fixed = formCombo(h, 218, 241, 353, []string{tr("薄荷青"), tr("冰川蓝"), tr("落日金"), tr("紫藤"), tr("玫瑰")}, 0)
		setSelection(hub.fixed, flowFixedIndex())
		hubLabel("主题立即生效，语言将在下次启动时应用。", 26, 279, 560, false)
		hubBtn(hubDaylight, "日出日落与壁纸联动", 26, 310, 255)
		hubBtn(hubClose, "取消", 310, 387, 124)
		hubBtn(hubApply, "应用", 446, 387, 144)
	case idDisplaySettings:
		setupDisplayHub()
	case idHelp:
		hubLabel("拾景   ·   WallpaperFlow     "+productVersion, 26, 22, 560, true)
		hubLabel("本地图库、智能甄选和多屏壁纸。", 26, 59, 560, false)
		hubLabel("使用说明", 26, 105, 160, true)
		hubLabel("从轮换设置添加文件夹。选中屏幕可收藏，双击迷你视图返回。", 26, 141, 565, false)
		hubLabel("快捷键", 26, 185, 170, true)
		hubLabel(shortcutHelp(), 26, 218, 565, false)
		hubLabel("常见问题", 26, 258, 150, true)
		hubLabel("没有换图？检查暂停、场景、屏幕锁定和收藏筛选。", 26, 292, 565, false)
		hubBtn(hubUpdates, "版本与更新", 26, 387, 133)
		hubBtn(hubReport, "导出诊断", 171, 387, 131)
		hubBtn(hubFeedback, "反馈", 314, 387, 121)
		hubBtn(hubSettings, "数据与恢复", 447, 387, 143)
	case hubSettings:
		setupDataHub()
	case hubDaylight:
		setupDaylightHub()
	}
}
func shortcutHelp() string {
	if current.Hotkeys.Disabled {
		return tr("全局快捷键已关闭")
	}
	keys := current.Hotkeys.effective()
	desc := func(key shortcut) string {
		var mod, name string
		for _, v := range modifiers {
			if v.value == key.Modifiers {
				mod = v.text
			}
		}
		for _, v := range primaryKeys {
			if v.value == key.Key {
				name = v.text
			}
		}
		return strings.ReplaceAll(mod, " ", "") + "+" + name
	}
	return tr("上一张") + "  " + desc(keys.Previous) + "     " + tr("下一张") + "  " + desc(keys.Next)
}
func hubSave() error {
	switch hub.page {
	case idAppearance:
		a := appearance
		a.Theme = selected(hub.theme)
		a.Minimal = a.Theme == 4
		if a.Minimal {
			a.Theme = 1
		}
		a.Language = selected(hub.language)
		a.NoBackdrop = !ticked(hub.backdrop)
		a.NoTint = !ticked(hub.tint)
		a.NoGlow = !ticked(hub.glow)
		a.ReduceMotion = !ticked(hub.motion)
		a.FixedColor = selected(hub.fixed)
		if err := atomicJSON(dataPath("appearance.json"), a); err != nil {
			return err
		}
		a.Language = appearance.Language
		appearance = a
		repaintTheme()
	case idDisplaySettings:
		return saveDisplayHub()
	case hubDaylight:
		return saveDaylightHub()
	}
	return nil
}
func hubAction(id uintptr) error {
	h := hub.window
	if hub.page == idWelcome {
		return welcomeAction(id)
	}
	switch id {
	case hubApply:
		if err := hubSave(); err != nil {
			return err
		}
		if hub.window == h {
			send(h, wmClose, 0, 0)
		}
	case hubClose, 2:
		send(h, wmClose, 0, 0)
	case hubUpdates:
		return openRelease()
	case hubSettings, hubDaylight:
		if !privateMode() {
			return openHub(id)
		}
	case hubDay, hubNight:
		path, err := chooseFolder(h, tr("图片文件夹"))
		if err != nil {
			return err
		}
		if h == hub.window && path != "" {
			if id == hubDay {
				setText(sunControls.day, path)
			} else {
				setText(sunControls.night, path)
			}
		}
	case hubReport, hubFeedback, hubRestore, hubFolder, hubPull, hubPush:
		return dataHubAction(id)
	}
	return nil
}

func finishWelcome() error {
	next := appearance
	if err := readJSON("appearance.json", &next); err != nil {
		return err
	}
	next.Welcomed = true
	if err := atomicJSON(dataPath("appearance.json"), next); err != nil {
		return err
	}
	appearance.Welcomed = true
	return nil
}
func hubProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if h == hub.window && hub.page == idWelcome {
		if v, ok := welcomeEvent(h, msg, w, l); ok {
			return v
		}
	}
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		if w>>16 == 0 {
			if err := hubAction(w & 0xffff); err != nil && h == hub.window {
				setText(hub.notice, err.Error())
			}
		} else if w&0xffff == hubDisplays && w>>16 == 1 {
			loadDisplayHub()
		}
	case wmDestroy:
		hub.window = 0
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
