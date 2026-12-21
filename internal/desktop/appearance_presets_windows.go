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

var visualPresets = []visualPalette{
	{"极夜黑", 0x090c12, 0x0c1018, 0x131924, 0xf2f6ff, 0xb0bbce, 0x76d9ff, 0x76d9ff, 0x26303f, 0x0c1421, 2, 206},
	{"月光白", 0xf6f8fc, 0xfdfdff, 0xfefeff, 0x202941, 0x586482, 0x97b7ff, 0x3256b0, 0xdce2ef, 0x172440, 1, 207},
	{"极光玻璃", 0x10162c, 0x0b1225, 0x152539, 0xf2fcff, 0xb8d4e4, 0x7bf2e0, 0x7bf2e0, 0x31526a, 0x0c283e, 2, 92},
	{"墨韵", 0xf4f3ec, 0xfbfaf4, 0xfdfcf6, 0x243831, 0x546861, 0x99dfb5, 0x236249, 0xd1ddd2, 0x152e26, 1, 191},
	{"暮色", 0x241827, 0x201624, 0x302031, 0xfff3ff, 0xe4c1cf, 0xffb38d, 0xffb38d, 0x55394f, 0x361d32, 2, 156},
	{"随景而变", 0x101925, 0x0d1521, 0x182436, 0xf4f7fb, 0xb5c9df, 0x86ecd8, 0x86ecd8, 0x34465e, 0x0a1727, 3, 55},
}

func visualPreset() visualPalette {
	n := appearance.Preset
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
	hubLabel("主题与外观", 24, 17, 220, true)
	hub.system = formControl(h, "BUTTON", tr("跟随系统"), 0x10003, 247, 15, 136, 30, presetSystem)
	setTick(hub.system, appearance.Theme == 0)
	names := make([]string, len(visualPresets))
	for i, p := range visualPresets {
		names[i] = p.Name
		hub.presets[i] = formControl(h, "BUTTON", tr(p.Name), 0x1000b, 24+int32(i)*96, 55, 88, 99, presetCard+uintptr(i))
	}
	hub.theme = formCombo(h, 390, 15, 198, names, presetCombo)
	setSelection(hub.theme, appearance.presetIndex())
	hubLabel("语言", 26, 174, 90, false)
	hub.language = formCombo(h, 118, 171, 185, []string{"简体中文", "繁體中文", "English"}, 0)
	setSelection(hub.language, appearance.Language)
	hubLabel("固定颜色", 322, 174, 96, false)
	hub.fixed = formCombo(h, 422, 171, 166, []string{"薄荷青", "冰川蓝", "落日金", "紫藤", "玫瑰"}, 0)
	setSelection(hub.fixed, flowFixedIndex())
	check := func(name string, x, y, w int32, on bool) uintptr {
		c := formControl(h, "BUTTON", tr(name), 0x10003, x, y, w, 31, 0)
		setTick(c, on)
		return c
	}
	hub.backdrop = check("壁纸背景", 26, 218, 133, !appearance.NoBackdrop)
	hub.tint = check("壁纸跟色", 167, 218, 160, !appearance.NoTint)
	hub.glow = check("背景微光", 338, 218, 115, !appearance.NoGlow)
	hub.motion = check("界面动效", 465, 218, 133, !appearance.ReduceMotion)
	hub.minimal = check("极简", 26, 256, 140, appearance.Minimal)
	for i, name := range []string{"ISO", "光圈", "快门", "焦距"} {
		hub.exposureFields[i] = check(name, 167+int32(i)*106, 256, 102, appearance.HideExposure&(1<<i) == 0)
	}
	hubLabel("拍摄参数", 311, 304, 104, false)
	hub.exposure = formCombo(h, 419, 304, 169, []string{"常驻显示", "悬停显示", "关闭显示"}, 0)
	setSelection(hub.exposure, appearance.ExposureMode)
	setText(hub.notice, iqText("拍摄参数仅用于专业视图。语言更改将在重启后生效。", "EXIF is shown in Pro view. Restart to apply language changes."))
	hubBtn(hubDaylight, "日出日落与壁纸联动", 26, 301, 264)
	hubBtn(hubClose, "取消", 310, 387, 124)
	hubBtn(hubApply, "应用", 446, 387, 144)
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
	r := rect{7, 7, 81, 64}
	flowRound(c, r, 8, func() {
		box(c, r, p.Canvas, p.Canvas, 0)
		for x := int32(0); x < 74; x++ {
			y := int32(35 + 8*math.Sin(float64(x)*.09+float64(i)))
			tint := flowMix(p.Accent, p.Surface, uintptr(20+x*2))
			box(c, rect{x + 7, y, x + 8, r.Bottom}, tint, tint, 0)
		}
		box(c, rect{51, 15, 62, 26}, p.Accent, p.Accent, 6)
		box(c, rect{23, 45, 65, 59}, p.Deck, p.Deck, 7)
		box(c, rect{40, 48, 48, 56}, p.Accent, p.Accent, 4)
	})
	label(c, rect{3, 64, 85, 95}, tr(p.Name), smallFont, fg, 1)
	if d.State&0x210 == 0x10 {
		flowFocusRing(c, d.Bounds)
	}
}

func init() {
	for zh, en := range map[string]string{"拍摄参数": "Exposure", "常驻显示": "Always", "悬停显示": "On hover", "关闭显示": "Off", "光圈": "Aperture", "快门": "Shutter", "焦距": "Focal length", "极夜黑": "Polar night", "月光白": "Moonlight", "极光玻璃": "Aurora", "墨韵": "Ink", "暮色": "Twilight", "随景而变": "Adaptive", "主题与外观": "Themes"} {
		english[zh] = en
	}
}
