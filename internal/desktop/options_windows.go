package desktop

import (
	"fmt"
	"path/filepath"
	"photo-rotator/internal/rotation"
	"slices"
	"strconv"
)

const (
	optClass = "PhotoRotatorOptions"
	optSave  = 830 + iota
	optPick
	optDefault
)

var opts struct {
	registered                                                                            bool
	window, fit, brightness, theme, size, opacity, favorites, smart, adapt, fade, summary uintptr
	safeImage                                                                             string
}

func init() { english["AI 主体适配"] = "AI auto-frame" }

var fitModes = []string{"native", "smart", "fill", "fit", "center", "blur", "subject", "portrait-blur"}

func setTick(h uintptr, on bool) {
	if on {
		send(h, 0xf1, 1, 0)
	} else {
		send(h, 0xf1, 0, 0)
	}
}
func ticked(h uintptr) bool         { return send(h, 0xf0, 0, 0) == 1 }
func setSelection(h uintptr, n int) { send(h, 0x14e, uintptr(max(0, n)), 0) }
func loadOptions() {
	setSelection(opts.fit, slices.Index(fitModes, prefs.Fit))
	setSelection(opts.theme, 0)
	if prefs.Light {
		setSelection(opts.theme, 1)
	}
	setSelection(opts.size, slices.Index([]int{100, 80, 120}, prefs.PlayerSize))
	setSelection(opts.opacity, slices.Index([]int{100, 90, 80, 70, 60, 50}, prefs.Opacity))
	brightness := prefs.Brightness
	if brightness == 0 {
		brightness = 100
	}
	setText(opts.brightness, fmt.Sprint(brightness))
	setTick(opts.favorites, prefs.FavoritesOnly)
	setTick(opts.smart, prefs.Recommend)
	setTick(opts.adapt, prefs.Adaptive)
	setTick(opts.fade, prefs.Fade)
	opts.safeImage = prefs.SafeImage
	showSafeChoice()
}
func showSafeChoice() {
	title := filepath.Base(opts.safeImage)
	if opts.safeImage == "" {
		title = "Windows 默认风景壁纸"
	}
	setText(opts.summary, title)
}
func openOptions() error {
	if opts.window != 0 {
		displayForm(opts.window)
		return nil
	}
	if !opts.registered {
		if err := register(optClass, optionsProc, whiteBrush); err != nil {
			return err
		}
		opts.registered = true
	}
	h, err := createSettingsForm(0, optClass, "拾景 · 偏好设置", sheetW, sheetH, settingsFrame, 0)
	if err != nil {
		return err
	}
	setupOptions(h)
	displayForm(h)
	return nil
}
func setupOptions(h uintptr) {
	opts.window = h
	check := func(s string, x, y int32) uintptr { return settingCheck(h, 0, tr(s), x, y, 333, 38) }
	opts.favorites = check("只轮换收藏图片", 53, 82)
	opts.smart = check("根据收藏和标签智能推荐", 413, 82)
	opts.adapt = check("优先匹配屏幕比例与分辨率", 53, 143)
	opts.fade = check("渐变切换", 413, 143)
	sheetLabel(h, "显示方式", 53, 210, 104)
	opts.fit = formCombo(h, 161, 210, 226, []string{"沿用系统", "智能构图", "填充裁剪", "完整显示", "居中原图", "模糊填充", "AI 主体适配", "横图随系统，竖图适配"}, 0)
	sheetLabel(h, "亮度  1–100", 414, 210, 163)
	opts.brightness = formControl(h, "EDIT", "100", 0x812081, 642, 210, 102, 28, 0)
	send(sheetLabel(h, "迷你播放器", 34, 276, 384), 0x30, boldFont, 0)
	sheetLabel(h, "主题", 53, 335, 63)
	opts.theme = formCombo(h, 122, 335, 111, []string{"深色", "浅色"}, 0)
	sheetLabel(h, "大小", 278, 335, 68)
	opts.size = formCombo(h, 352, 335, 112, []string{"100%", "80%", "120%"}, 0)
	sheetLabel(h, "不透明度", 501, 335, 119)
	opts.opacity = formCombo(h, 624, 335, 120, []string{"100%", "90%", "80%", "70%", "60%", "50%"}, 0)
	label := tr("一键安全壁纸")
	if safeKeyAvailable {
		label += "   ·   " + keyDesc(current.Hotkeys.full().Safe)
		if restoreKeyAvailable {
			label += "   ·   " + tr("恢复壁纸") + " " + keyDesc(current.Hotkeys.full().Restore)
		}
	}
	send(sheetLabel(h, label, 34, 405, 722), 0x30, boldFont, 0)
	opts.summary = sheetLabel(h, "", 53, 463, 380)
	sheetAction(h, optPick, "选择图片", 452, 459, 142)
	sheetAction(h, optDefault, "系统默认", 605, 459, 139)
	sheetAction(h, hubSettings, "数据与恢复", 32, 552, 162)
	sheetAction(h, 2, "取消", 492, 552, 123)
	sheetAction(h, optSave, "保存设置", 627, 552, 141)
	attachSheet(h, "偏好设置", optSave, sheetGroup{71, 61, 3}, sheetGroup{315, 68, 1}, sheetGroup{443, 69, 1})
	loadOptions()
}
func optionsCommand(id uintptr) error {
	switch id {
	case 2:
		send(opts.window, wmClose, 0, 0)
	case optPick:
		selected, err := chooseLocalFile(opts.window, "image", opts.safeImage)
		if err != nil {
			return err
		}
		if selected != "" {
			opts.safeImage = selected
			showSafeChoice()
		}
	case optDefault:
		opts.safeImage = ""
		showSafeChoice()
	case optSave:
		p := prefs
		p.Fit = fitModes[selected(opts.fit)]
		p.Brightness, _ = strconv.Atoi(editText(opts.brightness))
		if p.Brightness < 1 || p.Brightness > 100 {
			return fmt.Errorf("亮度应为 1 到 100 之间的整数。")
		}
		p.Adaptive = ticked(opts.adapt)
		p.Fade = ticked(opts.fade)
		p.Recommend = ticked(opts.smart)
		if p.Recommend != prefs.Recommend {
			p.Rotation = rotation.Default()
			if p.Recommend {
				p.Rotation = rotation.Config{}
			}
		}
		p.FavoritesOnly = ticked(opts.favorites)
		p.Light = selected(opts.theme) == 1
		p.PlayerSize = []int{100, 80, 120}[selected(opts.size)]
		p.Opacity = []int{100, 90, 80, 70, 60, 50}[selected(opts.opacity)]
		p.SafeImage = opts.safeImage
		if p.SafeImage != "" {
			if pathIndex(p.Excluded, p.SafeImage) >= 0 {
				return fmt.Errorf("已排除的图片不能用作安全壁纸。")
			}
			if err := validateSafeImage(p.SafeImage); err != nil {
				return err
			}
		}
		reset := p.Recommend != prefs.Recommend || p.FavoritesOnly != prefs.FavoritesOnly || p.Adaptive != prefs.Adaptive
		redraw := p.Fit != prefs.Fit || p.Brightness != prefs.Brightness
		if err := saveLibraryChange(p); err != nil {
			return err
		}
		configureMini(p.PlayerSize, p.Opacity, p.Light)
		if reset || redraw {
			applyPreferences(reset)
		}
		send(opts.window, wmClose, 0, 0)
	case hubSettings:
		return command(hubSettings)
	}
	return nil
}

func optionsProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if ok, res := sheetMessage(h, msg, w, l); ok {
		return res
	}
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		if w>>16 == 0 {
			if err := optionsCommand(w & 0xffff); err != nil {
				popupText(h, err.Error())
			}
		}
	case wmDestroy:
		opts.window = 0
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
