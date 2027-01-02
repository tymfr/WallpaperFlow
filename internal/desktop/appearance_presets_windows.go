package desktop

import (
	"math"
	"unsafe"
)

// Zero is the pre-2.8 appearance. Theme remains the compatible light/dark
// policy; Preset supplies palette and material without changing archive IDs.
type visualPalette struct {
	Name                                                           string
	Canvas, Rail, Surface, Ink, Muted, Accent, Focus, Border, Deck uintptr
	mode                                                           int
	frost                                                          int
}

const (
	polarPro95 = 7 + iota
	moonPro95
	aurora95
	adaptive95
	cinema95
)

var visualPresets = [...]visualPalette{
	{"极夜黑", 0x090c12, 0x0c1018, 0x131924, 0xf2f6ff, 0xb0bbce, 0x76d9ff, 0x76d9ff, 0x26303f, 0x0c1421, 2, 206},
	{"月光白", 0xf6f8fc, 0xfdfdff, 0xfefeff, 0x202941, 0x586482, 0x97b7ff, 0x3256b0, 0xdce2ef, 0x172440, 1, 207},
	{"极光玻璃", 0x10162c, 0x0b1225, 0x152539, 0xf2fcff, 0xb8d4e4, 0x7bf2e0, 0x7bf2e0, 0x31526a, 0x0c283e, 2, 92},
	{"墨韵", 0xf4f3ec, 0xfbfaf4, 0xfdfcf6, 0x243831, 0x546861, 0x99dfb5, 0x236249, 0xd1ddd2, 0x152e26, 1, 191},
	{"暮色", 0x241827, 0x201624, 0x302031, 0xfff3ff, 0xe4c1cf, 0xffb38d, 0xffb38d, 0x55394f, 0x361d32, 2, 156},
	{"随景而变", 0x101925, 0x0d1521, 0x182436, 0xf4f7fb, 0xb5c9df, 0x86ecd8, 0x86ecd8, 0x34465e, 0x0a1727, 3, 55},
	{"极夜黑 Pro", 0x07090e, 0x0a0c12, 0x11151e, 0xf3f6ff, 0xb2bcd3, 0xb0bfff, 0xc1ccff, 0x323849, 0x101526, 2, 228},
	{"月光白 Pro", 0xf2f5fa, 0xfafcfe, 0xfffefd, 0x19233d, 0x53647a, 0x84dcd7, 0x006661, 0xd0dce9, 0x102e3d, 1, 225},
	{"极光琉璃", 0x10112b, 0x101125, 0x1a1e39, 0xf2f8ff, 0xc2c9e9, 0x8ff5ed, 0xa5f7f2, 0x46557d, 0x172945, 2, 118},
	{"随景变色", 0x111822, 0x0d131c, 0x172333, 0xf6faff, 0xc0cfe2, 0xa8eddb, 0x9fead7, 0x3d5164, 0x101c2d, 3, 91},
	{"电影模式", 0x12100f, 0x100e0d, 0x201e1b, 0xfff8ed, 0xd3c5af, 0xffc780, 0xffd793, 0x473f37, 0x211c19, 2, 244},
}

func visualPreset() visualPalette {
	n := appearance.Preset
	if n == adaptive95 && appearance.Theme == 3 {
		p := visualPresets[adaptive95-1]
		if !darkUI {
			light := visualPresets[moonPro95-1]
			light.Name, light.frost, light.mode = p.Name, p.frost, 3
			return light
		}
		return p
	}
	if n > 0 && n <= len(visualPresets) && visualPresets[n-1].mode == appearance.Theme && appearance.Theme != 3 {
		return visualPresets[n-1]
	}
	var p visualPalette
	if darkUI {
		p = visualPresets[2]
	} else {
		p = visualPresets[1]
	}
	p.Name = "随景而变"
	p.frost = 72
	return p
}

func (a *appearanceSettings) choosePreset(index int) {
	if index < 0 || index >= len(visualPresets) {
		return
	}
	a.Preset = index + 1
	a.Theme = visualPresets[index].mode
}
func (a appearanceSettings) presetIndex() int {
	if a.Preset > 0 && a.Preset <= len(visualPresets) && visualPresets[a.Preset-1].mode == a.Theme {
		return a.Preset - 1
	}
	switch a.Theme {
	case 1:
		return 1
	case 2:
		return 0
	}
	return 5
}

const (
	presetCombo = 4640 + iota
	presetSystem
	presetCard
)

func setupThemePanel(h uintptr) {

	hub.system = settingCheck(h, presetSystem, tr("跟随系统"), 352, 16, 166, 36)
	setTick(hub.system, appearance.Theme == 0)
	names := make([]string, len(visualPresets))
	for i, p := range visualPresets {
		names[i] = p.Name
		r := presetRect95(i)
		hub.presets[i] = formControl(h, "BUTTON", tr(p.Name), 0x1000b, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, presetCard+uintptr(i))
	}
	hub.theme = formCombo(h, 549, 20, 215, names, presetCombo)
	setSelection(hub.theme, appearance.presetIndex())
	hubLabel("语言", 52, 218, 93, false)
	hub.language = formCombo(h, 154, 218, 221, []string{"简体中文", "繁體中文", "English"}, 0)
	setSelection(hub.language, appearance.Language)
	hubLabel("固定颜色", 424, 218, 110, false)
	hub.fixed = formCombo(h, 551, 218, 192, []string{"薄荷青", "冰川蓝", "落日金", "紫藤", "玫瑰"}, 0)
	setSelection(hub.fixed, flowFixedIndex())
	check := func(name string, x, y, w int32, on bool) uintptr {
		ctrl := settingCheck(h, 0, tr(name), x, y, w, 36)
		setTick(ctrl, on)
		return ctrl
	}
	hub.backdrop = check("壁纸背景", 52, 265, 151, !appearance.NoBackdrop)
	hub.tint = check("壁纸跟色", 225, 265, 177, !appearance.NoTint)
	hub.glow = check("背景微光", 427, 265, 137, !appearance.NoGlow)
	hub.motion = check("界面动效", 589, 265, 154, !appearance.ReduceMotion)
	hub.minimal = check("极简", 52, 317, 151, appearance.Minimal)
	for i, name := range []string{"ISO", "光圈", "快门", "焦距"} {
		hub.exposureFields[i] = check(name, 52+int32(i)*176, 452, 161, appearance.HideExposure&(1<<i) == 0)
	}
	hubLabel("拍摄参数", 53, 402, 253, false)
	hub.exposure = formCombo(h, 472, 402, 273, []string{"常驻显示", "悬停显示", "关闭显示"}, 0)
	setSelection(hub.exposure, appearance.ExposureMode)
	setText(hub.notice, iqText("拍摄参数仅用于专业视图。语言更改将在重启后生效。", "EXIF is shown in Pro view. Restart to apply language changes."))
	hubBtn(hubDaylight, "日出日落与壁纸联动", 486, 317, 257)
	hubBtn(hubClose, "取消", 504, 551, 124)
	hubBtn(hubApply, "应用", 640, 551, 128)
	attachSheet(h, "外观与语言", hubApply, sheetGroup{206, 52, 3}, sheetGroup{389, 54, 2})
}
func themePanelEvent(h uintptr, msg uint32, w, l uintptr) bool {
	id := w & 0xffff
	if msg == 0x2b && w >= presetCard && w < presetCard+uintptr(len(visualPresets)) {
		d := *(**drawItem)(unsafe.Pointer(&l))
		if d != nil {
			drawPresetCard(*d, int(w-presetCard))
		}
		return true
	}
	if msg != wmCommand {
		return false
	}
	switch {
	case id >= presetCard && id < presetCard+uintptr(len(visualPresets)) && w>>16 == 0:
		setSelection(hub.theme, int(id-presetCard))
		setTick(hub.system, false)
	case id == presetCombo && w>>16 == 1:
		setTick(hub.system, false)
	case id == presetSystem && w>>16 == 0:
	default:
		return false
	}
	for _, c := range hub.presets {
		user.NewProc("InvalidateRect").Call(c, 0, 0)
	}
	return true
}

func presetRect95(i int) rect {
	x, y, w := int32(32+i*124), int32(119), int32(116)
	if i >= polarPro95-1 {
		x, y, w = int32(32+(i-polarPro95+1)*149), 62, 140
	}
	return rect{x, y, x + w, y + 50}
}

func drawPresetCard(d drawItem, i int) {
	c := d.DC
	p := visualPresets[i]
	active := !ticked(hub.system) && selected(hub.theme) == i
	fg, edge := uintptr(ink), uintptr(0xdce6ea)
	if active {
		edge = teal
		fg = teal
	}
	box(c, d.Bounds, white, white, 0)
	box(c, flowInset(d.Bounds, 1), bg, edge, 12)
	if active {
		box(c, flowInset(d.Bounds, 2), pale, edge, 11)
	}
	r := rect{5, 5, d.Bounds.Right - 5, 24}
	flowRound(c, r, 8, func() {
		box(c, r, p.Canvas, p.Canvas, 0)
		for x := int32(0); x < r.Right-r.Left; x++ {
			y := int32(15 + 5*math.Sin(float64(x)*.08+float64(i)))
			tint := flowMix(p.Accent, p.Surface, uintptr(20+x*2))
			box(c, rect{x + r.Left, y, x + r.Left + 1, r.Bottom}, tint, tint, 0)
		}
		box(c, rect{r.Right - 22, 8, r.Right - 13, 17}, p.Accent, p.Accent, 5)
	})
	label(c, rect{3, 24, d.Bounds.Right - 3, 48}, tr(p.Name), smallFont, fg, 1|0x8000)
	if d.State&0x210 == 0x10 {
		flowFocusRing(c, d.Bounds)
	}
}

func init() {
	for zh, en := range map[string]string{"极夜黑 Pro": "Polar Pro", "月光白 Pro": "Moon Pro", "极光琉璃": "Prism", "随景变色": "Scene", "电影模式": "Cinema"} {
		english[zh] = en
	}
	for zh, en := range map[string]string{"拍摄参数": "Exposure", "常驻显示": "Always", "悬停显示": "On hover", "关闭显示": "Off", "光圈": "Aperture", "快门": "Shutter", "焦距": "Focal length", "极夜黑": "Polar night", "月光白": "Moonlight", "极光玻璃": "Aurora", "墨韵": "Ink", "暮色": "Twilight", "随景而变": "Adaptive", "主题与外观": "Themes"} {
		english[zh] = en
	}
}
