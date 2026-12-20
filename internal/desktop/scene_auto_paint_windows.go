package desktop

import (
	"fmt"
	"unsafe"
)

func (u *sceneForm) draw(d drawItem) {
	dc, b, id := d.DC, d.Bounds, uintptr(d.ID)
	back := uintptr(bg)
	if id == aMusic || id == aClear || id == sProtect {
		back = white
	}
	fill, edge, fg := uintptr(white), uintptr(studioLine), uintptr(ink)
	if id == aPlay || id == sSave || id == sProtect {
		fill = flowColors[flowFixedIndex()]
		edge = fill
		fg = 0x0b2738
	}
	if id == sProtect && privateMode() {
		fill = 0xffd293
		edge = fill
	}
	if flowHot(d) {
		edge = teal
	}
	if d.State&1 != 0 {
		fill, edge, fg = pale, teal, teal
	}
	box(dc, b, back, back, 0)
	box(dc, b, fill, edge, 9)
	label(dc, b, editText(d.Window), font, fg, 1)
	if d.State&0x210 == 0x10 {
		b.Left += 4
		b.Top += 4
		b.Right -= 4
		b.Bottom -= 4
		user.NewProc("DrawFocusRect").Call(dc, uintptr(unsafe.Pointer(&b)))
	}
}
func (u *sceneForm) paint() {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	box(dc, rect{0, 0, sceneW, sceneH}, bg, bg, 0)
	title, tag, left, right := "智能场景", "SCENES   /   01", "桌面策略", "会议与共享保护"
	if u.art {
		title, tag, left, right = "艺术画廊", "GALLERY   /   02", "本地摄影展", "播放与画面"
	}
	box(dc, rect{24, 19, 30, 46}, teal, teal, 3)
	label(dc, rect{44, 5, 292, 58}, tr(title), headingFont, ink, 0)
	label(dc, rect{308, 13, 450, 50}, tag, smallFont, muted, 0)
	for i, s := range []string{left, right} {
		x := int32(20 + 408*i)
		box(dc, rect{x, 67, x + 376, 473}, white, studioLine, 14)
		label(dc, rect{x + 19, 77, x + 355, 115}, tr(s), boldFont, ink, 0)
	}
	rightEdge := int32(605)
	if u.art {
		rightEdge = 300
		u.paintArt(dc)
	} else {
		u.paintScenes(dc)
	}
	if u.note != "" {
		studioWrap(dc, rect{28, 484, rightEdge, 545}, u.note, teal)
	}
}
func (u *sceneForm) paintScenes(dc uintptr) {
	left := tr("当前虚拟桌面")
	if u.desktop.number > 0 {
		left += "   /   " + fmt.Sprint(u.desktop.number)
	}
	if u.desktop.id == "" {
		left = tr("未识别当前虚拟桌面")
	}
	label(dc, rect{40, 167, 368, 203}, left, font, muted, 0x8000)
	studioWrap(dc, rect{40, 249, 372, 337}, tr("自动策略在工作日 9–18 点优先极简图片，12–14 点切换自然风光。19–7 点使用深色图片，周末白天探索新图。"), muted)
	box(dc, rect{40, 337, 368, 338}, studioLine, studioLine, 0)
	label(dc, rect{448, 253, 635, 288}, tr("常用屏幕数"), font, muted, 0)
	studioWrap(dc, rect{448, 303, 777, 385}, tr("根据前台应用、窗口标题及投影状态尝试识别，可能误判或漏报。共享前请确认安全壁纸已显示，结束后手动解除。"), muted)
	state := "当前未保护"
	color := uintptr(muted)
	if privateMode() {
		state = "保护中"
		color = teal
	}
	if privateMode() && safetyError != nil {
		state = "保护失败"
		color = 0xb72436
	}
	label(dc, rect{448, 388, 619, 433}, tr(state), boldFont, color, 0)
	if u.note == "" {
		studioWrap(dc, rect{28, 488, 611, 543}, u.status, teal)
	}
}
func (u *sceneForm) paintArt(dc uintptr) {
	for i, p := range u.previews {
		x := int32(40 + i*115)
		r := rect{x, 170, x + 106, 280}
		box(dc, r, bg, studioLine, 9)
		if !privateMode() && vaultGalleryAllowed() && p.file != "" && allowed(p.file) && len(p.pixels) > 0 {
			flowRound(dc, r, 9, func() { flowBlit(dc, x, 170, 106, 110, p.pixels) })
		} else {
			label(dc, r, fmt.Sprintf("%02d", i+1), headingFont, muted, 1)
		}
	}
	label(dc, rect{40, 283, 381, 320}, tr("空闲填 0 关闭自动播放"), smallFont, muted, 0)
	label(dc, rect{40, 332, 219, 367}, tr("每张秒数"), font, ink, 0)
	label(dc, rect{40, 383, 219, 415}, tr("空闲分钟"), font, ink, 0)
	box(dc, rect{448, 282, 772, 283}, studioLine, studioLine, 0)
	label(dc, rect{449, 288, 766, 323}, u.musicName(), font, ink, 0x8000)
	if !flowMotion() || sceneEconomyActive() {
		studioWrap(dc, rect{448, 379, 779, 460}, tr("轻量模式已关闭推进和淡入淡出。多屏仍同步切换。"), muted)
	} else {
		studioWrap(dc, rect{448, 379, 779, 460}, tr("各屏同步切换，默认展示不同照片。保留全图时关闭推进。方向键翻页，空格暂停，I 切换信息，Esc 退出。"), muted)
	}
	if u.note == "" {
		studioWrap(dc, rect{28, 487, 302, 543}, desktopLabel(), teal)
	}
}

func init() {
	english["时钟 · T"] = "Clock · T"
	english["日期 · D"] = "Date · D"
	english["个人展 · 我的评分 90+"] = "Personal show · My scores 90+"
	for zh, en := range map[string]string{
		"正在检查会议保护": "Checking presentation privacy",
		"智能场景":     "Scenes", "艺术画廊": "Art gallery", "隐私中心": "Privacy", "沿用原有规则": "Existing rules", "按时间自动切换": "Time of day", "专注工作": "Focus", "午休自然": "Nature break", "晚间深色": "After dark", "周末探索": "Weekend discovery", "停止轮换与 AI": "Pause rotation and AI", "商务安全": "Presentation privacy", "外接投影": "Projection", "可能正在共享屏幕": "Possible screen sharing", "视频会议": "Video call", "全屏游戏": "Full-screen game",
		"安全壁纸切换失败，请停止共享并检查设置。": "Privacy wallpaper failed. Stop sharing and check settings.", "保护中 · %s。请确认会议和共享已结束后再解除。": "Protected · %s. Confirm sharing has ended before restoring.", "保护中 · 安全壁纸": "Privacy wallpaper active", "电池节能 · 轮换和 AI 已暂停": "Battery saver · rotation and AI paused", "全屏游戏 · 轮换和 AI 已暂停": "Full screen · rotation and AI paused", "当前未保护": "Unprotected", "拾景 · 会议保护": "WallpaperFlow · Meeting protection",
		"本地音乐文件不可用。": "Local audio unavailable.", "选择本地背景音乐": "Choose background music", "音频文件 (*.mp3, *.wav)": "Audio files (*.mp3, *.wav)", "显示区域不可用。": "Display unavailable.", "计时器启动失败。": "Timer unavailable.", "请先退出安全模式。": "Exit privacy mode first.", "请先加载自动化配置": "Load automation settings first.",
		"摄影主题展 · 自动策展": "Curated exhibition", "本地精选": "Local highlights", "山海之间": "Land and sea", "城市几何": "City geometry", "人物与街头": "People and streets", "暮色与星空": "Night skies", "四季流转": "Seasons", "暖光记忆": "Golden light", "冷调诗篇": "Cool hues", "黑白与极简": "Monochrome and minimalism",
		"重新策展": "Rebuild", "屏保使用本次展览": "Use exhibition as screen saver", "缓慢推进": "Slow zoom", "淡入淡出": "Dissolve", "摄影信息": "Photo info", "胶片质感": "Film grain", "保留全图": "Fit full photo", "各屏同图": "Mirror screens", "选择音乐": "Choose music", "关闭音乐": "Remove music", "设置屏保": "Set saver", "全屏播放": "Play full screen",
		"跟随全局策略": "Use global profile", "游戏或全屏应用时暂停轮换与 AI": "Pause rotation and AI in full screen", "使用电池时进入极致节能": "Save power on battery", "视频会议应用在前台时启用保护": "Protect with a meeting app in focus", "尝试识别屏幕共享与演示": "Detect sharing and presentations", "投影或增加屏幕时启用商务安全": "Protect on projection or extra screens", "立即保护": "Protect now", "确认解除": "Restore", "高级规则": "Advanced rules", "保存并应用": "Save and apply", "已保存": "Saved",
		"会议、投影和屏幕共享都已结束，可以恢复个人壁纸吗？": "Confirm calls, projection and screen sharing have ended. Restore personal wallpapers?", "自动保护仍在生效，请先结束投影、共享或关闭对应规则。": "Protection is active. Stop sharing or projection, or disable the rule.", "常用屏幕数请填 1 到 64": "Enter 1–64 displays.", "间隔 5–600 秒，空闲 0–240 分钟。": "Interval 5–600 s. Idle 0–240 min.", "正在生成展览…": "Preparing exhibition…", "无背景音乐": "No background music",
		"桌面策略": "Desktop profile", "会议与共享保护": "Meetings and sharing", "本地摄影展": "Local exhibition", "播放与画面": "Playback", "当前虚拟桌面": "Current virtual desktop", "未识别当前虚拟桌面": "Desktop ID unavailable", "自动策略在工作日 9–18 点优先极简图片，12–14 点切换自然风光。19–7 点使用深色图片，周末白天探索新图。": "Weekdays 09–18 favor minimal photos, 12–14 nature. Dark images from 19–07. New photos on weekends.", "常用屏幕数": "Usual screens", "根据前台应用、窗口标题及投影状态尝试识别，可能误判或漏报。共享前请确认安全壁纸已显示，结束后手动解除。": "App, title and projection hints may be wrong. Verify privacy before sharing. Restore manually afterwards.", "保护中": "Protected", "保护失败": "Not protected", "空闲填 0 关闭自动播放": "Set idle to 0 to disable autoplay", "每张秒数": "Seconds per photo", "空闲分钟": "Idle minutes", "轻量模式已关闭推进和淡入淡出。多屏仍同步切换。": "Low effects disables zoom and dissolve. Screens stay in sync.", "各屏同步切换，默认展示不同照片。保留全图时关闭推进。方向键翻页，空格暂停，I 切换信息，Esc 退出。": "Screens advance together. Fit disables zoom. Arrows browse, Space pauses, I toggles info and Esc exits.",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
