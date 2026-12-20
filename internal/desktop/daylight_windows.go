package desktop

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"time"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

type daylightOptions struct {
	Solar, SyncWindows, Accent bool
	Latitude, Longitude        float64
	Day, Night                 string
	Effect                     int
}

var daylight daylightOptions
var sunControls struct {
	enabled, sync, accent, latitude, longitude, day, night, effect uintptr
}

const (
	hubDaylight = 4560 + iota
	hubDay
	hubNight
)

// Solar elevation and apparent horizon from NOAA GML's General Solar
// Position Calculations. Use UTC throughout, including leap years.
// https://gml.noaa.gov/grad/solcalc/solareqns.PDF
func isDaylight(t time.Time, latitude, longitude float64) bool {
	t = t.UTC()
	days := time.Date(t.Year(), 12, 31, 0, 0, 0, 0, time.UTC).YearDay()
	minutes := float64(t.Hour()*60+t.Minute()) + float64(t.Second())/60
	gamma := 2 * math.Pi / float64(days) * (float64(t.YearDay()-1) + minutes/1440 - .5)
	c, s := math.Cos, math.Sin
	offset := 229.18 * (.000075 + .001868*c(gamma) - .032077*s(gamma) - .014615*c(2*gamma) - .040849*s(2*gamma))
	decl := .006918 - .399912*c(gamma) + .070257*s(gamma) - .006758*c(2*gamma) + .000907*s(2*gamma) - .002697*c(3*gamma) + .00148*s(3*gamma)
	angle := (minutes/4 + offset/4 + longitude - 180) * math.Pi / 180
	lat := latitude * math.Pi / 180
	return s(lat)*s(decl)+c(lat)*c(decl)*c(angle) >= c(90.833*math.Pi/180)
}
func (o daylightOptions) validate() error {
	if o.Effect < 0 || o.Effect > 3 {
		return fmt.Errorf("未知的切换动效。")
	}
	if !o.Solar {
		return nil
	}
	if !(math.Abs(o.Latitude) <= 90 && math.Abs(o.Longitude) <= 180) {
		return fmt.Errorf("纬度范围为 ±90°，经度范围为 ±180°。")
	}
	if !filepath.IsAbs(o.Day) || !filepath.IsAbs(o.Night) {
		return fmt.Errorf("请选择日间和夜间两个图库。")
	}
	return nil
}
func withDaylight(p AutomationPlan, now time.Time) AutomationPlan {
	if !daylight.Solar || p.Safe || p.Name != "" || len(p.Dirs) > 0 {
		return p
	}
	p.Name = "日落后"
	p.Dirs = []string{daylight.Night}
	if isDaylight(now, daylight.Latitude, daylight.Longitude) {
		p.Name = "日出后"
		p.Dirs = []string{daylight.Day}
	}
	return p
}
func setupDaylightHub() {
	hubLabel("日出日落与壁纸联动", 26, 16, 552, true)
	check := func(text string, x, y, w int32, value bool) uintptr {
		c := formControl(hub.window, "BUTTON", tr(text), 0x10003, x, y, w, 28, 0)
		setTick(c, value)
		return c
	}
	sunControls.enabled = check("按日出日落更换图库", 26, 60, 219, daylight.Solar)
	hubLabel("纬度", 264, 62, 56, false)
	hubLabel("经度", 430, 62, 56, false)
	edit := func(value string, x, y, w int32) uintptr {
		return formControl(hub.window, "EDIT", value, 0x810080, x, y, w, 28, 0)
	}
	coord := func(value float64) string { return strconv.FormatFloat(value, 'f', 4, 64) }
	sunControls.latitude = edit(coord(daylight.Latitude), 324, 59, 93)
	sunControls.longitude = edit(coord(daylight.Longitude), 487, 59, 100)
	hubLabel("北纬、东经为正。离线计算，场景规则优先。", 26, 101, 560, false)
	for i, title := range []string{"日间目录", "夜间目录"} {
		y := int32(141 + i*46)
		hubLabel(title, 26, y+2, 102, false)
		e := edit([]string{daylight.Day, daylight.Night}[i], 135, y, 336)
		if i == 0 {
			sunControls.day = e
		} else {
			sunControls.night = e
		}
		hubBtn(hubDay+uintptr(i), "浏览…", 483, y-4, 104)
	}
	sunControls.accent = check("从壁纸提取强调色", 26, 231, 220, daylight.Accent)
	sunControls.sync = check("按壁纸亮度联动 Windows 深浅主题", 254, 231, 345, daylight.SyncWindows)
	hubLabel("切换动画", 26, 290, 152, false)
	sunControls.effect = formCombo(hub.window, 186, 287, 397, []string{tr("沿用偏好设置"), tr("淡入淡出"), tr("横向滑动"), tr("向上揭开")}, 0)
	setSelection(sunControls.effect, daylight.Effect)
	setText(hub.notice, tr("关闭系统联动或退出拾景时恢复原系统主题。"))
	hubBtn(hubClose, "取消", 302, 387, 122)
	hubBtn(hubApply, "应用", 436, 387, 154)
}
func saveDaylightHub() error {
	if privateMode() {
		return fmt.Errorf("请先退出安全模式。")
	}
	v := daylightOptions{Solar: ticked(sunControls.enabled), SyncWindows: ticked(sunControls.sync), Accent: ticked(sunControls.accent), Day: editText(sunControls.day), Night: editText(sunControls.night), Effect: selected(sunControls.effect)}
	var e1, e2 error
	v.Latitude, e1 = strconv.ParseFloat(editText(sunControls.latitude), 64)
	v.Longitude, e2 = strconv.ParseFloat(editText(sunControls.longitude), 64)
	if e1 != nil || e2 != nil {
		return fmt.Errorf("请用十进制度数填写经纬度。")
	}
	if err := v.validate(); err != nil {
		return err
	}
	if v.Solar {
		for _, dir := range []string{v.Day, v.Night} {
			if _, err := scanPhotos(dir); err != nil {
				return err
			}
		}
	}
	if v.SyncWindows && !daylight.SyncWindows {
		ok, _, _ := user.NewProc("MessageBoxW").Call(hub.window, uintptr(unsafe.Pointer(wide("允许拾景根据第一块屏幕的壁纸亮度切换 Windows 和应用的浅色、深色模式？关闭联动或退出时恢复。"))), uintptr(unsafe.Pointer(wide(title))), 0x124)
		if ok != 6 {
			return fmt.Errorf("未更改系统外观。")
		}
	}
	if err := atomicJSON(dataPath("daylight.json"), v); err != nil {
		return err
	}
	daylight = v
	if !daylight.SyncWindows {
		restoreTheme()
	}
	updatePlan(withDaylight(automationPoll(len(displays.screens)), time.Now()))
	updateColor()
	refreshPanel()
	return nil
}

type systemLook struct{ Apps, Shell uint32 }

const personalization = "Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize"

func readSystemLook() (systemLook, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalization, registry.QUERY_VALUE)
	if err != nil {
		return systemLook{}, err
	}
	defer k.Close()
	a, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return systemLook{}, err
	}
	b, _, err := k.GetIntegerValue("SystemUsesLightTheme")
	if err != nil {
		return systemLook{}, err
	}
	return systemLook{uint32(a), uint32(b)}, nil
}
func applySystemLook(v systemLook) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, personalization, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	if err = k.SetDWordValue("AppsUseLightTheme", v.Apps); err != nil {
		return err
	}
	if err = k.SetDWordValue("SystemUsesLightTheme", v.Shell); err != nil {
		return err
	}
	user.NewProc("SendMessageTimeoutW").Call(0xffff, 0x1a, 0, uintptr(unsafe.Pointer(wide("ImmersiveColorSet"))), 2, 120, 0)
	return nil
}

var readLook = readSystemLook
var applyLook = applySystemLook
var originalLook *systemLook
var lastLook *systemLook
var accentColor uintptr
var themeError bool

func syncLook(light bool) error {
	target := systemLook{}
	if light {
		target = systemLook{1, 1}
	}
	if lastLook != nil && *lastLook == target {
		return nil
	}
	if originalLook == nil {
		original, err := readLook()
		if err != nil {
			return err
		}
		if err = atomicJSON(dataPath("theme-restore.json"), original); err != nil {
			return err
		}
		originalLook = &original
	}
	if err := applyLook(target); err != nil {
		return err
	}
	lastLook = &target
	return nil
}
func restoreTheme() {
	if originalLook != nil {
		if err := applyLook(*originalLook); err != nil {
			logEvent(appBase, "ERROR", "theme.restore")
			return
		}
		originalLook = nil
		lastLook = nil
		_ = os.Remove(dataPath("theme-restore.json"))
	}
	themeError = false
}
func loadDaylight() {
	daylight = daylightOptions{}
	var v daylightOptions
	if readJSON("daylight.json", &v) == nil && v.validate() == nil {
		daylight = v
	}
	var old *systemLook
	if readJSON("theme-restore.json", &old) == nil && old != nil && old.Apps <= 1 && old.Shell <= 1 {
		originalLook = old
		restoreTheme()
	}
}
func updateColor() {
	if privateMode() || wall == nil || len(wall.shown) == 0 || (!daylight.SyncWindows && !daylight.Accent) {
		accentColor = 0
		return
	}
	item, ok := catalogLookup(wall.shown[0])
	if !ok || item.Dominant == "" {
		return
	}
	if daylight.Accent {
		if n, err := strconv.ParseUint(item.Dominant[1:], 16, 32); err == nil && len(item.Dominant) == 7 {
			var result uintptr
			for i := 0; i < 24; i += 8 {
				channel := uintptr(n >> i & 255)
				if darkUI {
					channel = channel/2 + 125
				} else {
					channel = channel*2/5 + 26
				}
				result |= channel << i
			}
			accentColor = result
		}
	} else {
		accentColor = 0
	}
	if daylight.SyncWindows && !themeError {
		if err := syncLook(item.Brightness >= .50); err != nil {
			restoreTheme()
			themeError = true
			logEvent(appBase, "WARN", "theme.unavailable")
			status = "无法联动 Windows 主题，请检查系统外观设置。"
		}
	}
}
