package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"
)

func init() {
	for zh, en := range map[string]string{
		"画质  %d": "Quality  %d",
		"今日画报":   "Journal", "今日已欣赏": "Today", "资源中心": "Resources", "图库": "Library", "跟随壁纸": "Wallpaper", "移动鼠标显示工具  ·  Esc 退出沉浸": "Move to reveal controls  ·  Esc to exit",
		"封面": "Cover", "每日十佳": "Daily top 10", "猜你喜欢": "For you", "遗忘的风景": "Rediscover", "新发现": "Discover", "风格探索": "Styles", "双屏推荐": "Pairs",
		"换一组": "New set", "往期画报": "Past issues", "应用双屏": "Use pair", "一键轮换": "Play issue", "本栏暂无可用图片。": "No available photos in this section.",
		"已保存为虚拟相册。": "Saved as a virtual album.", "当前场景限制播放。": "The current scene restricts playback.",
		"请连接双屏，开启每屏不同并解锁屏幕。": "Use two unlocked screens with separate wallpapers.",
		"暂无可用图片，请先完成图库索引。":   "No photos available. Let the library finish indexing.",
		"正在挑选本期图片…":          "Selecting photos…", "本月没有久未回看的照片": "No previously played photos older than one month",
		"试试其他栏目，或添加更多图片":                         "Try another section or add more photos.",
		"原图暂时无法打开，请选择其他图片。":                      "This photo is unavailable. Choose another.",
		"滚轮或方向键翻页    ·    F 收藏    ·    点击画面欣赏原图": "Scroll or use arrow keys to browse   ·   F to favorite   ·   Click for full image",
		"点击左右画面选中图片，应用双屏可同步设置这一对壁纸。":             "Select either image to favorite it. Use pair sets both wallpapers.",
		"今日已欣赏 %d 张": "%d viewed today", "本期精选": "Edition", "正在准备画报": "Preparing journal",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
func journalFrame(i, n int) rect {
	if n == 2 {
		x := int32(23 + 444*i)
		return rect{x, 117, x + 434, 421}
	}
	return rect{23, 117, 901, 421}
}
func journalThumb(i, count int) rect {
	w := min(int32(150), int32((888/max(1, count))-9))
	x := int32(23) + int32(i)*(w+9)
	return rect{x, 435, x + w, 505}
}
func (u *journalUI) accent() uintptr {
	i := 0
	if u.section == jPair {
		i = u.index % 2
	}
	tone := u.covers[i].tone
	if tone == 0 || appearance.NoTint || privateMode() {
		return flowColors[flowFixedIndex()]
	}
	return tone
}
func (u *journalUI) draw(d drawItem) {
	b, id, dc := d.Bounds, uintptr(d.ID), d.DC
	name := editText(d.Window)
	accent := u.accent()
	active := id == jTab+uintptr(u.section)
	fill, fg, edge := uintptr(white), uintptr(ink), uintptr(studioLine)
	face := font
	if id >= jTab {
		fill, edge, fg = bg, bg, muted
	}
	if id == jLeft || id == jRight {
		face = desk.title
	}
	if active || id == jStart {
		fill, fg, edge = accent, 0x0a2334, accent
	}
	if id == jFavorite && len(u.paths) > 0 && !privateMode() && pathIndex(prefs.Favorites, u.paths[u.index]) >= 0 {
		fill, fg, edge = 0xffc6d3, 0x4c172c, 0xffc6d3
	}
	if d.State&1 != 0 {
		fill, fg, edge = pale, teal, teal
	}
	if d.State&4 != 0 {
		fill, edge, fg = bg, studioLine, muted
	}
	if d.State&0x210 == 0x10 {
		edge = teal
	}
	box(dc, b, bg, bg, 0)
	box(dc, b, fill, edge, 12)
	label(dc, b, name, face, fg, 1)
}
func (u *journalUI) paint() {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, journalW, journalH)
	if bmp == 0 {
		return
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	box(mem, rect{0, 0, journalW, journalH}, bg, bg, 0)
	if !privateMode() {
		u.compose(mem)
	}
	gdi.NewProc("BitBlt").Call(dc, 0, 0, journalW, journalH, mem, 0, 0, 0xcc0020)
}
func (u *journalUI) compose(dc uintptr) {
	drawBrand(dc, 22, 14)
	label(dc, rect{74, 8, 215, 55}, tr("今日画报"), desk.title, ink, 0)
	label(dc, rect{430, 9, 543, 57}, tr("往期画报"), smallFont, muted, 2)
	note := u.info
	if len(u.paths) == 0 {
		headline := "本栏暂无可用图片。"
		if u.section == jRediscover {
			headline = "本月没有久未回看的照片"
		}
		body := "试试其他栏目，或添加更多图片"
		if u.build != nil {
			headline = "正在挑选本期图片…"
			body = ""
		}
		box(dc, rect{23, 117, 901, 505}, white, studioLine, 16)
		label(dc, rect{53, 242, 871, 305}, tr(headline), desk.title, ink, 1)
		label(dc, rect{53, 308, 871, 342}, tr(body), font, muted, 1)
	} else {
		n := 1
		if u.section == jPair {
			n = 2
		}
		for i := 0; i < n; i++ {
			u.paintPhoto(dc, i, n)
		}
		for i, path := range u.paths {
			b := journalThumb(i, len(u.paths))
			edge := uintptr(studioLine)
			if i == u.index {
				edge = teal
			}
			box(dc, b, edge, edge, 11)
			r := flowInset(b, 2)
			flowRound(dc, r, 9, func() {
				if item, ok := catalogLookup(path); ok {
					if img := u.thumbs.get(item.Thumb); img != nil {
						drawGalleryImage(dc, img, r)
					}
				}
			})
			if i == u.index {
				marker := rect{b.Left + 6, b.Top + 5, b.Left + 27, b.Top + 26}
				box(dc, marker, u.accent(), u.accent(), 11)
				label(dc, marker, "\ue73e", desk.symbol, studioNavy, 1)
			}
		}
		if note == "" {
			note = tr("滚轮或方向键翻页    ·    F 收藏    ·    点击画面欣赏原图")
			if u.section == jTen {
				note = "每日 10 张   ·   偏好 / 未看 / 旧藏 / 探索   ·   名额不足时由高匹配图片补齐"
			}
			if u.section == jPair {
				note = tr("点击左右画面选中图片，应用双屏可同步设置这一对壁纸。")
			}
		}
	}
	label(dc, rect{24, 558, 896, 593}, note, smallFont, muted, 0x8000)
}

func (u *journalUI) paintPhoto(dc uintptr, i, n int) {
	c := &u.covers[i]
	r := journalFrame(i, n)
	frame := c.pixels
	if c.old != nil {
		frame = c.old
		if len(c.blend) > 0 {
			frame = c.blend
		}
	}
	box(dc, r, 0x112638, 0x254455, 16)
	if len(frame) > 0 {
		flowRound(dc, r, 16, func() { flowBlit(dc, r.Left, r.Top, c.w, c.h, frame) })
	}
	if c.failed {
		label(dc, r, tr("原图暂时无法打开，请选择其他图片。"), font, white, 1|0x8000)
	} else if len(c.pixels) == 0 {
		label(dc, r, tr("正在准备画报"), font, white, 1)
	}
	if len(c.pixels) == 0 {
		return
	}
	info, ai := journalPhoto(c.file)
	index := u.index
	if n == 2 {
		index = u.index/2*2 + i
	}
	counter := fmt.Sprintf("%02d   /   %02d", index+1, len(u.paths))
	left := r.Left + 21
	badge := rect{left, r.Top + 19, left + 95, r.Top + 50}
	fg := uintptr(white)
	if n == 2 && u.index == index {
		fg = u.accent()
	}
	box(dc, badge, 0x0d2130, 0x385368, 16)
	label(dc, badge, counter, smallFont, fg, 1)
	if info.Score > 0 || info.Rated {
		mark := rect{r.Right - 128, r.Top + 19, r.Right - 19, r.Top + 50}
		text := journalScore(info.Score, ai)
		if info.Rated {
			text = fmt.Sprintf(tr("我  %d"), info.Score)
		}
		box(dc, mark, 0x0d2130, 0x385368, 16)
		label(dc, mark, text, boldFont, u.accent(), 1)
	}
	caption := strings.TrimSuffix(filepath.Base(c.file), filepath.Ext(c.file))
	size := headingFont
	if n == 2 {
		size = desk.title
	}
	label(dc, rect{left, r.Bottom - 94, r.Right - 13, r.Bottom - 49}, caption, size, white, 0x8000)
	tags := studioTags(info.Tags[:min(len(info.Tags), 4)])
	if tags == "" {
		tags = filepath.Base(filepath.Dir(c.file))
	}
	text := fmt.Sprintf("%d × %d    /    %s", info.Item.Width, info.Item.Height, tags)
	label(dc, rect{left + 1, r.Bottom - 50, r.Right - 12, r.Bottom - 14}, text, smallFont, 0xe7f3ff, 0x8000)
}
