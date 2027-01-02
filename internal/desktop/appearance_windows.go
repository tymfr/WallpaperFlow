package desktop

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows/registry"
)

type appearanceSettings struct {
	Layouts105                   [3]workspace105 `json:",omitzero"`
	ExposureMode                 int             `json:",omitempty"`
	HideExposure                 uint8           `json:",omitempty"`
	Home                         homeLayout      `json:",omitzero"`
	Preset                       int             `json:",omitempty"`
	Theme                        int
	Language                     int
	Welcomed                     bool
	NoTint, NoGlow, ReduceMotion bool
	NoBackdrop                   bool
	FixedColor                   int
	Minimal, CompactRail         bool
	PanelRatio                   int
}

var appearance appearanceSettings
var darkUI bool
var nightBrush, nightColor uintptr

func loadAppearance() {
	var a appearanceSettings
	if readJSON("appearance.json", &a) == nil && a.Theme >= 0 && a.Theme <= 3 && a.Language >= 0 && a.Language < 3 {
		if a.Preset < 0 || a.Preset > len(visualPresets) || a.Preset > 0 && a.Theme != visualPresets[a.Preset-1].mode {
			a.Preset = 0
		}
		if a.ExposureMode < 0 || a.ExposureMode > 2 {
			a.ExposureMode = 0
		}
		a.HideExposure &= 15
		appearance = a
	}
	updateTheme()
}
func updateTheme() {
	darkUI = appearance.Theme == 2
	if appearance.Theme == 3 {
		darkUI = immersiveDark()
	}
	if appearance.Theme == 0 {
		key, err := registry.OpenKey(registry.CURRENT_USER, "Software\\Microsoft\\Windows\\CurrentVersion\\Themes\\Personalize", registry.QUERY_VALUE)
		if err == nil {
			n, _, e := key.GetIntegerValue("AppsUseLightTheme")
			key.Close()
			darkUI = e == nil && n == 0
		}
	}
	if color := rgb(white); color != nightColor || nightBrush == 0 {
		if brush, _, _ := gdi.NewProc("CreateSolidBrush").Call(color); brush != 0 {
			if nightBrush != 0 {
				gdi.NewProc("DeleteObject").Call(nightBrush)
			}
			nightBrush, nightColor = brush, color
		}
	}
}

// Labels on an accent fill must remain legible with both bright and dark accents.
func accentText() uintptr { return readable95(0xfefefe, teal) }

func themeColor(c uintptr) uintptr {
	if darkUI || appearance.Preset > 0 {
		switch c {
		case settingsText:
			c = ink
		case settingsHint:
			c = muted
		case settingsLine:
			c = 0xdce6ea
		case settingsSide:
			c = bg
		case settingsActive:
			c = pale
		}
	}
	if c == studyGold {
		if darkUI {
			return 0xffcb87
		}
		return 0x854409
	}
	if c == teal && daylight.Accent && !privateMode() {
		return flowInk()
	}
	if appearance.Preset > 0 {
		p := visualPreset()
		switch c {
		case bg:
			return p.Canvas
		case white:
			return p.Surface
		case ink:
			return p.Ink
		case muted:
			return p.Muted
		case teal:
			return p.Focus
		case pale, 0xd3e7e5:
			return flowMix(p.Surface, p.Focus, 41)
		case 0xcfdde1, 0xdce6ea, 0xc4d4db, 0xe6edef, 0xe2e9eb:
			return p.Border
		}
	}
	if !darkUI {
		return c
	}
	switch c {
	case bg:
		return 0x0e141e
	case ink:
		return 0xf0f5fa
	case muted:
		return 0xb1bed1
	case white:
		return 0x192230
	case pale, 0xd3e7e5:
		return 0x193840
	case teal:
		return 0x63ead9
	case 0xcfdde1, 0xdce6ea, 0xc4d4db, 0xe6edef, 0xe2e9eb:
		return 0x2a3747
	case 0xafdcd3:
		return 0x296960
	case 0xfff2d8:
		return 0x493c26
	case 0xf2d194:
		return 0x896738
	case 0x784716:
		return 0xffde96
	}
	return c
}
func themeFrame(h uintptr) {
	if h == 0 {
		return
	}
	var mode uint32
	if darkUI {
		mode = 1
	}
	fn := syscall.NewLazyDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	fn.Call(h, 20, uintptr(unsafe.Pointer(&mode)), 4)
	rounded := uint32(2)
	fn.Call(h, 33, uintptr(unsafe.Pointer(&rounded)), 4)
}

// Track the lifetime of every application form, including forms created after startup.
var themeWindows sync.Map

func repaintTheme() {
	updateTheme()
	refresh := func(h uintptr) {
		if h == 0 {
			return
		}
		themeFrame(h)
		user.NewProc("RedrawWindow").Call(h, 0, 0, 0x85)
	}
	refresh(mainWindow)
	refresh(catViewer.window)
	themeWindows.Range(func(key, value any) bool {
		h := key.(uintptr)
		if h != mainWindow {
			refresh(h)
		}
		return true
	})
}
func themedProc(fn func(uintptr, uint32, uintptr, uintptr) uintptr) func(uintptr, uint32, uintptr, uintptr) uintptr {
	return func(h uintptr, msg uint32, w, l uintptr) uintptr {
		switch msg {
		case 1: // WM_CREATE
			themeWindows.Store(h, struct{}{})
			themeFrame(h)
		case 0x82: // WM_NCDESTROY
			themeWindows.Delete(h)
		}
		if msg == 6 || msg == 0x18 || (msg == 3 && len(veil.pixels) != 0) {
			redrawBehindPopup()
		}
		if (darkUI || appearance.Preset > 0) && nightBrush != 0 {
			switch msg {
			case 0x14:
				if h == peopleWindow() {
					return fn(h, msg, w, l) // People paints its background in the buffered frame.
				}
				var r rect
				user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
				user.NewProc("FillRect").Call(w, uintptr(unsafe.Pointer(&r)), nightBrush)
				return 1
			case 0x133, 0x134, 0x135, 0x138:
				gdi.NewProc("SetBkColor").Call(w, rgb(white))
				gdi.NewProc("SetTextColor").Call(w, rgb(ink))
				return nightBrush
			}
		}
		return fn(h, msg, w, l)
	}
}

var english = map[string]string{
	"壁纸背景": "Backdrop",
	"多屏同览": "Together", "双屏同览": "Both", "接下来": "Up next", "下次切换": "Next change", "锁定此屏": "Lock screen", "解锁此屏": "Unlock screen", "沉浸查看": "Focus view", "退出沉浸": "Exit focus view", "移除收藏": "Unfavorite", "添加照片": "Add folder", "查看图库": "Open library", "无法读取图片": "Unavailable", "选择图片目录开始轮换": "Add a folder to start", "体验设置": "Visual effects", "壁纸跟色": "Match wallpaper", "背景微光": "Glow", "界面动效": "Animation", "固定颜色": "Fixed color", "薄荷青": "Mint", "冰川蓝": "Ice", "落日金": "Amber", "紫藤": "Lilac", "玫瑰": "Rose", "正在索引": "Indexing", "已锁定": "Locked", "切换明暗主题": "Toggle light or dark", "已暂停轮换": "Paused",

	"%d 块屏幕": "%d displays", "   ·   桌面 %d / %d": "   ·   Desktop %d / %d",
	"欢迎使用拾景": "Welcome to WallpaperFlow", "选择本机图片目录，设置你的第一组桌面。": "Choose a local photo folder to begin.", "保留已绑定目录，可稍后在轮换设置中调整。": "Existing folders remain linked. Change them in Rotation.",
	"主题立即生效，语言将在下次启动时应用。":  "Themes change now. Restart to apply the language.",
	"迷你播放器的主题可在偏好设置中独立选择。": "Set the mini player theme separately in Preferences.",
	"数据与恢复": "Data & restore", "使用说明": "Quick start", "反馈": "Feedback", "本地图库、智能甄选和多屏壁纸。": "A local photo library with smart curation for multiple screens.",
	"从轮换设置添加文件夹。选中屏幕可收藏，双击迷你视图返回。": "Add folders in Rotation. Double-click the mini player to go back.",
	"没有换图？检查暂停、场景、屏幕锁定和收藏筛选。":      "No changes? Check pause, scenes, screen locks and favorites.",
	"配置、播放记录与缩略图保存在本机。":            "Settings, playback history and thumbnails are local.",
	"选择共享文件夹，在设备之间手动同步配置，不包含原图。":   "Sync settings in a shared folder. Photos are never included.",
	"发送配置": "Push settings", "接收配置": "Pull settings", "独立选图": "Independent", "横竖屏匹配": "Match aspect ratio", "主题联动": "Match subject", "色彩联动": "Match color", "全景跨屏": "Panorama",
	"动态桌面": "Live desktop", "显示器": "Monitor", "独立间隔（分钟）": "Interval (minutes)", "全局选图模式": "Selection mode", "0 表示跟随统一轮换": "0 uses the shared interval", "专属目录，留空时使用共享图库": "Dedicated folder. Leave blank to share the main library.",
	"切换显示器保留修改，保存时一起生效。场景目录和镜像优先。": "Save all displays together. Scenes and mirroring take priority.",
	"日出日落与壁纸联动": "Daylight & color", "日间目录": "Day folder", "夜间目录": "Night folder", "按日出日落更换图库": "Follow local sunlight", "纬度": "Lat.", "经度": "Lon.", "切换动画": "Transitions", "沿用偏好设置": "From preferences", "淡入淡出": "Fade", "横向滑动": "Slide", "向上揭开": "Reveal",
	"北纬、东经为正。离线计算，场景规则优先。": "North and east are positive. Offline. Scenes take priority.",
	"从壁纸提取强调色":             "Wallpaper accent", "按壁纸亮度联动 Windows 深浅主题": "Match Windows theme to the wallpaper", "关闭系统联动或退出拾景时恢复原系统主题。": "Disable syncing or exit to restore the Windows theme.",
	"桌面总览": "Overview", "我的图库": "Library", "智能相册": "Albums", "我的收藏": "Favorites", "播放历史": "History", "图片甄选": "Curate", "重复管理": "Duplicates", "任务中心": "Tasks", "场景管理": "Scenes", "轮换设置": "Rotation", "帮助与关于": "Help & info",
	"显示器 %d": "Screen %d", "显示器设置": "Displays", "外观与语言": "Appearance", "偏好设置": "Preferences", "快捷键": "Shortcuts", "高级设置": "Shortcuts", "迷你视图": "Mini player", "隐藏到托盘": "Hide to tray",
	"上一张": "Previous", "下一张": "Next", "预览下一张": "Preview", "收藏此屏": "Favorite", "安全壁纸": "Privacy", "恢复壁纸": "Restore", "开始轮换": "Start", "暂停轮换": "Pause", "继续轮换": "Resume", "正在轮换": "Playing", "场景暂停": "On hold", "已暂停": "Paused", "安全模式": "Privacy",
	"图库总数": "Library", "今日播放": "Played today", "已甄选": "Curated", "下次切换  %02d:%02d": "Next in  %02d:%02d", "等待壁纸": "No wallpaper", "正在读取缩略图": "Loading preview", "选择屏幕后可以收藏当前壁纸": "Select a screen to add its wallpaper to your favorites.", "安全模式 · 已暂停轮换并隐藏预览": "Privacy mode · Playback paused and previews hidden",
	"图片文件夹": "Folders", "含子目录，可拖入多个文件夹": "Drop folders here to include subfolders", "＋ 添加文件夹": "+ Add folder", "移除": "Remove", "轮换间隔": "Interval", "分钟": "minutes", "开机自启动": "At sign-in", "每屏不同": "Separate", "虚拟桌面独立": "Per desktop", "屏幕保护": "Screen saver", "预览屏保": "Preview", "安装屏保": "Install", "初始向导": "Quick setup", "保存设置": "Save",
	"简体中文": "简体中文", "繁體中文": "繁體中文", "跟随系统": "System", "浅色": "Light", "深色": "Dark", "主题": "Theme", "语言": "Language", "应用": "Apply", "取消": "Cancel", "确定": "OK", "关闭": "Close", "打开设置": "Open", "退出拾景": "Exit", "检查更新": "Updates", "版本与更新": "Updates", "收藏": "Favorite", "关于": "About", "诊断包": "Diagnostics", "导出诊断": "Export report", "打开目录": "Open folder", "浏览…": "Browse…", "跳过": "Skip", "开始使用": "Get started", "常见问题": "FAQ", "当前屏幕": "Screens", "全部图片": "All", "保存": "Save", "返回": "Back",
	"显示不同壁纸": "Different wallpapers", "虚拟桌面独立轮换": "Separate virtual desktops", "开机时启动": "Launch at sign-in", "每块屏幕使用同一文件夹池": "All screens share a library", "高级快捷键": "Shortcuts", "恢复备份": "Restore backup", "打开帮助": "Open help", "开始甄选": "Start", "后台运行": "Background", "取消甄选": "Cancel", "后台甄选中": "Curating", "甄选完成": "Ready", "查看甄选结果": "Results", "在图片库查看": "View in library", "打开甄选目录": "Open folder", "无等待任务": "No pending tasks",
}

func tr(s string) string {
	if s == "" || appearance.Language == 0 || s == "简体中文" || s == "繁體中文" {
		return s
	}
	if appearance.Language == 2 {
		if v, ok := english[s]; ok {
			return v
		}
		return s
	}
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= 0x3400 && r <= 0x9fff }) {
		return s
	}
	out := make([]uint16, len(s)+2)
	n, _, _ := kernel.NewProc("LCMapStringW").Call(0x804, 0x04000000, uintptr(unsafe.Pointer(wide(s))), 0xffffffff, uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)))
	if n == 0 {
		return s
	}
	return syscall.UTF16ToString(out)
}

// For a message that may already contain paths, localize only a known fixed
// string. Format translated templates before adding any untrusted arguments.
func fixedMessage(s string) string {
	if _, ok := english[s]; ok {
		return tr(s)
	}
	return s
}
func translatedCaption(s string) string {
	return fixedMessage(strings.Replace(s, "相片轮换 · ", "拾景 · ", 1))
}
func localButton(h uintptr, text string) string {
	if appearance.Language == 0 || h == 0 {
		return text
	}
	var cls [24]uint16
	user.NewProc("GetClassNameW").Call(h, uintptr(unsafe.Pointer(&cls[0])), 24)
	class := syscall.UTF16ToString(cls[:])
	_, known := english[text]
	if strings.EqualFold(class, "button") || known && strings.EqualFold(class, "static") {
		return tr(text)
	}
	return text
}
