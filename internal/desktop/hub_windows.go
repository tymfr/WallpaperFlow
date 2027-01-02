package desktop

import (
	"strings"
)

const (
	hubClass  = "WallpaperFlowHub"
	hubWidth  = sheetW
	hubHeight = sheetH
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
	hubExport
	hubPortable
	hubPull
	hubPush
)

var hub struct {
	resource, exposure                                                                             uintptr
	exposureFields                                                                                 [4]uintptr
	presets                                                                                        [len(visualPresets)]uintptr
	system, minimal                                                                                uintptr
	operations, questions, topic, article                                                          uintptr
	section                                                                                        int
	backdrop, tint, glow, motion, fixed                                                            uintptr
	registered                                                                                     bool
	window, page, folder, minutes, auto, split, independent, theme, language, notice, device, mode uintptr
}

func openHub(page uintptr) error {
	if desk.settings && !mini.active && pane.opening == 0 && settingsMenuID(page) != 0 {
		return openSettingsPage(page)
	}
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
	w, height, style := int32(hubWidth), int32(hubHeight), uintptr(settingsFrame)
	if page == idWelcome {
		w, height, style = welcomeW, welcomeH, 0x02c80000
	} else if page == idHelp || page == hubDaylight {
		w, height, style = 616, 446, 0x02c80000
	}
	h, err := createSettingsForm(0, hubClass, "拾景  ·  "+tr(name), w, height, style, 0)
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
	if page == idAppearance || page == idDisplaySettings || page == hubSettings {
		settingMove(hub.notice, 33, 505, 733, 36)
		send(hub.notice, 0x30, smallFont, 0)
	}
	switch page {
	case idAppearance:
		setupThemePanel(h)
	case idDisplaySettings:
		setupDisplayHub()
	case idHelp:
		setupOfflineGuide()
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
	return tr("上一张") + "  " + keyDesc(keys.Previous) + "     " + tr("下一张") + "  " + keyDesc(keys.Next)
}
func keyDesc(key shortcut) string {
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
func hubSave() error {
	switch hub.page {
	case idAppearance:
		a := appearance
		n := selected(hub.theme)
		if ticked(hub.system) {
			a.Theme, a.Preset = 0, 0
		} else {
			a.choosePreset(n)
		}
		a.Minimal = ticked(hub.minimal)
		a.Language = selected(hub.language)
		a.NoBackdrop = !ticked(hub.backdrop)
		a.NoTint = !ticked(hub.tint)
		a.NoGlow = !ticked(hub.glow)
		a.ReduceMotion = !ticked(hub.motion)
		a.FixedColor = selected(hub.fixed)
		a.ExposureMode = selected(hub.exposure)
		a.HideExposure = 0
		for i, c := range hub.exposureFields {
			if !ticked(c) {
				a.HideExposure |= 1 << i
			}
		}
		if err := atomicJSON(dataPath("appearance.json"), a); err != nil {
			return err
		}
		a.Language = appearance.Language
		appearance = a
		flow.shots = [3]homeShot{}
		flow.exposureHover = rect{}
		glass.clear()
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
	case guideHow, guideFAQ:
		if hub.page == idHelp {
			showOfflineSection(int(id - guideHow))
		}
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
	case idProfiles95, idDirector105:
		if hub.page == idDisplaySettings && !privateMode() {
			_, err := navCommand(id)
			return err
		}
	case hubBrowse, hubDay, hubNight:
		screen := editingScreen
		if id == hubBrowse && hub.page != idDisplaySettings {
			return nil
		}
		path, err := chooseFolder(h, tr("图片文件夹"))
		if err != nil {
			return err
		}
		if h == hub.window && path != "" {
			if id == hubBrowse {
				if screen == editingScreen && hub.page == idDisplaySettings {
					setText(hub.folder, path)
				}
			} else if id == hubDay {
				setText(sunControls.day, path)
			} else {
				setText(sunControls.night, path)
			}
		}
	case hubExport, hubPortable, hubReport, hubFeedback, hubRestore, hubFolder, hubPull, hubPush:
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
	if h == hub.window && hub.page == idAppearance && themePanelEvent(h, msg, w, l) {
		return 1
	}
	if ok, res := sheetMessage(h, msg, w, l); ok {
		return res
	}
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
		} else if hub.page == idHelp && w&0xffff == guideTopic && w>>16 == 1 {
			updateOfflineArticle()
		} else if w&0xffff == hubDisplays && w>>16 == 1 {
			loadDisplayHub()
		}
	case wmTimer:
		if h == hub.window && hub.page == hubSettings && w == 1 {
			setText(hub.resource, resourceSummary())
		}
	case wmDestroy:
		if hub.page == idDisplaySettings {
			displayDrafts = nil
			editingScreen = -1
		}
		hub.window = 0
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
