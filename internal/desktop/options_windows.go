package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"photo-rotator/internal/rotation"
	"slices"
	"strconv"
	"unsafe"
)

const (
	optClass = "PhotoRotatorOptions"
	optSave  = 830 + iota
	optPick
	optDefault
	optExport
	optImport
	optPortable
)

var opts struct {
	registered                                                                                                        bool
	window, fit, brightness, theme, size, opacity, favorites, smart, adapt, fade, summary, location, notice, resource uintptr
	safeImage                                                                                                         string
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
	setText(opts.location, appBase)
	setText(opts.resource, resourceSummary())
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
	h, err := centered(optClass, "相片轮换 · 偏好设置", 638, 580, 0x02c80000)
	if err != nil {
		return err
	}
	setupOptions(h)
	displayForm(h)
	return nil
}
func setupOptions(h uintptr) {
	opts.window = h
	txt := func(s string, x, y, w int32) uintptr { return formControl(h, "STATIC", s, 0x4080, x, y, w, 26, 0) }
	btn := func(id uintptr, s string, x, y, w int32) { formControl(h, "BUTTON", s, 0x1000b, x, y, w, 36, id) }
	check := func(s string, x, y int32) uintptr { return formControl(h, "BUTTON", s, 0x10003, x, y, 266, 30, 0) }
	head := func(s string, y int32) { send(txt(s, 24, y, 582), 0x30, boldFont, 1) }
	head("图片与轮换", 17)
	opts.favorites = check("只轮换收藏图片", 24, 49)
	opts.smart = check("根据收藏和标签智能推荐", 315, 49)
	opts.adapt = check("优先匹配屏幕比例与分辨率", 24, 84)
	opts.fade = check("渐变切换", 315, 84)
	txt("显示方式", 24, 129, 92)
	opts.fit = formCombo(h, 115, 125, 180, []string{"沿用系统", "智能构图", "填充裁剪", "完整显示", "居中原图", "模糊填充", "AI 主体适配", "横图随系统，竖图适配"}, 0)
	txt("亮度  1–100", 315, 129, 124)
	opts.brightness = formControl(h, "EDIT", "100", 0x812081, 449, 125, 72, 28, 0)
	head("迷你播放器", 176)
	txt("主题", 24, 216, 50)
	opts.theme = formCombo(h, 77, 212, 100, []string{"深色", "浅色"}, 0)
	txt("大小", 213, 216, 50)
	opts.size = formCombo(h, 271, 212, 99, []string{"100%", "80%", "120%"}, 0)
	txt("不透明度", 398, 216, 94)
	opts.opacity = formCombo(h, 497, 212, 112, []string{"100%", "90%", "80%", "70%", "60%", "50%"}, 0)
	label := tr("一键安全壁纸")
	if safeKeyAvailable {
		label += "   ·   " + keyDesc(current.Hotkeys.full().Safe)
		if restoreKeyAvailable {
			label += "   ·   " + tr("恢复壁纸") + " " + keyDesc(current.Hotkeys.full().Restore)
		}
	}
	head(label, 264)
	opts.summary = txt("", 24, 310, 293)
	btn(optPick, "选择图片", 326, 300, 134)
	btn(optDefault, "系统默认", 475, 300, 134)
	head("数据和运行状态", 359)
	opts.location = txt("", 24, 396, 586)
	opts.resource = txt("", 24, 424, 587)
	btn(optExport, "导出配置", 24, 459, 130)
	btn(optImport, "导入配置", 166, 459, 130)
	title := "启用便携模式"
	if _, err := os.Stat(portablePath()); err == nil {
		title = "退出便携模式"
	}
	btn(optPortable, title, 309, 459, 160)
	opts.notice = txt("便携模式在下次启动生效。", 24, 530, 338)
	send(opts.notice, 0x30, smallFont, 1)
	btn(2, "取消", 379, 522, 100)
	btn(optSave, "保存设置", 490, 522, 119)
	loadOptions()
	user.NewProc("SetTimer").Call(h, 1, 2000, 0)
}
func confirmOptions(text string) bool {
	result, _, _ := user.NewProc("MessageBoxW").Call(opts.window, uintptr(unsafe.Pointer(wide(tr(text)))), uintptr(unsafe.Pointer(wide(title))), 0x124)
	return result == 6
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
	case optExport:
		target, err := chooseLocalFile(opts.window, "export", "")
		if err != nil || target == "" {
			return err
		}
		if err = atomicJSON(target, makeBackup()); err != nil {
			return err
		}
		setText(opts.notice, "已导出设置、收藏、排除清单和场景。")
	case optImport:
		path, err := chooseLocalFile(opts.window, "import", "")
		if err != nil || path == "" {
			return err
		}
		if !confirmOptions("应用备份中的设置、收藏和场景？当前设置会保存到 before-import.json。") {
			return nil
		}
		if err := importBackup(path); err != nil {
			return err
		}
		loadOptions()
		setText(opts.notice, "已恢复配置。")
	case optPortable:
		if !confirmOptions("将已保存的配置与播放记录复制到目标目录，并在下次启动改用该目录？已有同名配置会被更新。") {
			return nil
		}
		if err := portableToggle(); err != nil {
			return err
		}
		setText(opts.notice, "已切换数据目录，重启程序后生效。")
	}
	return nil
}

func optionsProc(h uintptr, msg uint32, w, l uintptr) uintptr {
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
	case wmTimer:
		setText(opts.resource, resourceSummary())
	case wmDestroy:
		opts.window = 0
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
