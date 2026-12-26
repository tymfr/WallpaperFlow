package desktop

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"
)

const (
	studioNavy = 0x101f31
	studioTeal = 0x73ead5
	studioSoft = 0x9aafc4
	studioLine = 0xdce6ea
)

func (u *studioUI) drawButton(d drawItem) {
	id, dc, b := uintptr(d.ID), d.DC, d.Bounds
	name := editText(d.Window)
	focus := d.State&0x210 == 0x10
	if id == adFullscreen {
		box(dc, b, flowRail(), flowRail(), 0)
		label(dc, b, name, smallFont, teal, 1)
		return
	}
	if id >= adPicks && id <= adScoring {
		box(dc, b, flowRail(), flowRail(), 0)
		fill, edge, color := flowRail(), flowRail(), uintptr(ink)
		if u.tab == id {
			fill, edge, color = pale, studioLine, readable95(teal, pale)
		}
		if d.State&1 != 0 {
			fill, color = pale, ink
		}
		if focus {
			edge = teal
		}
		box(dc, b, fill, edge, 10)
		label(dc, rect{6, 0, 34, b.Bottom}, studioIcons[id-adPicks], desk.symbol, color, 1)
		label(dc, rect{39, 0, b.Right - 3, b.Bottom}, name, font, color, 0x8000)
		return
	}
	base := uintptr(bg)
	if id >= adSimilar && id != adStandard && id != adGetStandard && id != adDynamic {
		base = white
	}
	box(dc, b, base, base, 0)
	fill, edge, color := uintptr(white), uintptr(studioLine), uintptr(ink)
	face := font
	if id >= adDaily && id <= adExplore && u.mode == studioModes[id-adDaily] || id == adMore || id == adSimilar || id == adCLIP {
		fill, edge, color = pale, 0xafdcd3, teal
	}
	if id == adPersonalTaste || id == adGetStandard || id == adSetup || id == adSavePlay || id == adApply || id == adStart || id == adTasteBrowse || id == adFind {
		fill, color = teal, accentText()
		edge = fill
	}
	if id == adLess || id == adDislike {
		face = smallFont
	}
	if id == adPrev || id == adNext {
		face = desk.title
	}
	if focus {
		edge = teal
	}
	if d.State&1 != 0 {
		fill, color = 0xafdcd3, ink
	}
	if d.State&4 != 0 {
		fill, edge, color = base, studioLine, muted
	}
	box(dc, b, fill, edge, 10)
	label(dc, b, name, face, color, 1)
}

func (u *studioUI) paint() {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	if u.offset == (point{}) && ps.Paint.Left >= 10 && ps.Paint.Right <= 150 && ps.Paint.Top >= 450 && ps.Paint.Bottom <= 595 && !privateMode() {
		u.paintRail(dc)
		return
	}
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(studioW+u.dx), uintptr(studioH+u.dy))
	if bmp == 0 {
		return
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	box(mem, rect{0, 0, studioW + u.dx, studioH + u.dy}, bg, bg, 0)
	if !privateMode() {
		u.paintRail(mem)

		label(mem, rect{178, 8, 373, 58}, tr(studioNav[u.tab-adPicks]), desk.title, ink, 0)
		switch u.tab {
		case adCurate, adScoring, adAssistant:
		// Native child fills this area.
		case adTaste:
			u.paintTaste(mem)
		case adPlay:
			u.paintPlay(mem)
		case adModels:
			u.paintModels(mem)
		default:
			u.paintGrid(mem)
		}
		studioOrigin(mem, 0, 0)
		s := u.notice
		color := uintptr(teal)
		if s == "" {
			color = muted
			switch u.tab {
			case adModels:
				s = tr("图片在本机分析，关闭窗口后可继续后台运行。")
			case adPlay:
				s = tr("智能搭配需要多块显示器，并开启每屏不同。")
			case adTaste:
				s = tr("可以在图片详情中调整推荐偏好。")
			default:
				if u.editing {
					s = tr("每个输入框单独保存。点击返回可查看更新后的标签。")
					break
				}
				s = tr("滚轮翻页  ·  双击预览  ·  保存本次全部结果为虚拟相册")
				if u.tab == adSearch && (!u.ready[2] || visionMode() != 0) {
					s = tr("当前按条件与标签检索。启用自动模式和中文模型可叠加语义排序。")
				}
			}
		}
		label(mem, rect{178, 578 + u.dy, 966 + u.dx, 611 + u.dy}, s, smallFont, color, 0x8000)
	}
	gdi.NewProc("BitBlt").Call(dc, 0, 0, uintptr(studioW+u.dx), uintptr(studioH+u.dy), mem, uintptr(u.offset.X), uintptr(u.offset.Y), 0x00cc0020)
}

func (u *studioUI) paintRail(dc uintptr) {
	box(dc, rect{0, 0, 160, studioH + u.dy}, flowRail(), flowRail(), 0)
	drawBrand(dc, 11, 13)
	label(dc, rect{56, 9, 157, 37}, tr("智能分析"), boldFont, ink, 0x8000)
	box(dc, rect{16, 65, 144, 66}, studioLine, studioLine, 0)
	s := u.status
	state := "本地分析"
	if s.Running {
		state = "正在分析"
	}
	if s.Paused {
		state = "已暂停"
	}
	box(dc, rect{10, 450, 150, 595}, white, studioLine, 15)
	label(dc, rect{21, 458, 145, 489}, tr(state), font, teal, 0x8000)
	label(dc, rect{21, 489, 144, 525}, fmt.Sprint(s.Indexed), desk.number, ink, 0x8000)
	label(dc, rect{21, 524, 145, 549}, tr("已索引图片"), smallFont, muted, 0x8000)
	if (s.Running || s.Paused) && s.Total > 0 {
		studioBar(dc, rect{21, 565, 138, 571}, s.Done, s.Total, studioLine, teal)
	} else {
		policy := "标准模式"
		if s.Economy {
			policy = "节能模式"
		}
		label(dc, rect{21, 554, 145, 582}, tr(policy), smallFont, teal, 0x8000)
	}
}

func studioBar(dc uintptr, b rect, n, total int, track, fill uintptr) {
	box(dc, b, track, track, 3)
	if n <= 0 || total <= 0 {
		return
	}
	b.Right = b.Left + max(2, int32(int64(b.Right-b.Left)*int64(min(total, n))/int64(total)))
	box(dc, b, fill, fill, 3)
}
func studioThumb(c aiCard) string {
	if c.Item.Thumb != "" {
		return c.Item.Thumb
	}
	return c.Item.Path
}
func (u *studioUI) picture(dc uintptr, c aiCard, b rect) {
	flowRound(dc, b, 10, func() {
		if im := u.thumbs.get(studioThumb(c)); im != nil {
			drawGalleryImage(dc, im, b)
		} else {
			box(dc, b, bg, studioLine, 0)
			label(dc, b, "\ueb9f", desk.symbol, muted, 1)
		}
	})
}
func (u *studioUI) paintGrid(dc uintptr) {
	box(dc, rect{706 + u.dx, 0, studioW + u.dx, 591 + u.dy}, white, white, 0)
	if u.editing {
		u.paintEditor(dc)
		u.paintDetails(dc, u.cards[u.pick])
		return
	}
	if u.tab == adSearch {
		label(dc, rect{178 + u.dx/2, 64, 245 + u.dx/2, 102}, tr("描述"), smallFont, muted, 0)
	}
	label(dc, rect{178 + u.dx/2, 539 + u.dy, 245 + u.dx/2, 575 + u.dy}, tr("相册名"), smallFont, muted, 0)
	sub := u.subtitle()
	if len(u.cards) > 0 {
		sub += fmt.Sprintf(tr("   ·   %d 张"), len(u.cards))
	}
	right := int32(598)
	if u.tab == adSearch {
		right = 445
	}
	label(dc, rect{337, 14, right + u.dx, 55}, sub, smallFont, muted, 0x8000)
	first := u.pick / u.pageSize() * u.pageSize()
	for i := first; i < min(first+u.pageSize(), len(u.cards)); i++ {
		c := u.cards[i]
		b := u.tileBounds(i - first)
		fill, edge, name := uintptr(white), uintptr(studioLine), uintptr(ink)
		if i == u.pick {
			fill, edge, name = pale, teal, teal
		}
		box(dc, b, fill, edge, 13)
		pic := rect{b.Left + 3, b.Top + 3, b.Right - 3, b.Bottom - 28}
		u.picture(dc, c, pic)
		tag := rect{b.Left + 8, b.Top + 8, b.Left + 71, b.Top + 31}
		box(dc, tag, 0x0a1b2b, 0x0a1b2b, 10)
		color := uintptr(studioTeal)
		if c.Score >= 90 {
			color = 0xffd688
		}
		label(dc, tag, studioScoreText(c), smallFont, color, 1)
		if i == u.pick {
			mark := rect{b.Right - 32, b.Top + 8, b.Right - 9, b.Top + 31}
			box(dc, mark, studioTeal, studioTeal, 12)
			label(dc, mark, "\ue73e", desk.symbol, studioNavy, 1)
		}
		label(dc, rect{b.Left + 9, b.Bottom - 28, b.Right - 7, b.Bottom}, filepath.Base(c.Item.Path), smallFont, name, 0x8000)
	}
	if len(u.cards) == 0 {
		title, description := "暂无匹配图片", "在模型管理中启动分析，或更换筛选条件。"
		if u.tab == adSearch && u.mode == "" {
			title, description = "描述想找的画面", "也可在图片详情里点击“找相似”。"
		}
		if u.incoming != nil {
			title, description = "正在查找…", ""
		}
		if u.notice != "" {
			description = ""
		}
		box(dc, rect{178, 119, 688 + u.dx, 488 + u.dy}, white, studioLine, 17)
		studioOrigin(dc, u.dx/2, u.dy/2)
		label(dc, rect{190, 208, 674, 244}, "\ue721", desk.symbol, teal, 1)
		label(dc, rect{190, 244, 674, 290}, tr(title), desk.title, ink, 1)
		label(dc, rect{190, 295, 674, 329}, tr(description), smallFont, muted, 1|0x8000)
		studioOrigin(dc, u.dx, 0)
		label(dc, rect{724, 7, 879, 38}, tr("图片详情"), boldFont, ink, 0)
		return
	}
	label(dc, rect{232, 499 + u.dy, 633 + u.dx, 532 + u.dy}, fmt.Sprintf("%d   /   %d", 1+first/u.pageSize(), (len(u.cards)+u.pageSize()-1)/u.pageSize()), smallFont, muted, 1)
	u.paintDetails(dc, u.cards[u.pick])
}
func studioScoreText(c aiCard) string {
	if c.Rated {
		return fmt.Sprintf(tr("我  %d"), c.Score)
	}
	return studioGrade(c) + "  " + strconv.Itoa(c.Score)
}
func studioGrade(c aiCard) string {
	if c.Selection != "" {
		return c.Selection
	}
	return aiGrade(c.Score)
}
func studioRanking(c aiCard) string {
	if c.Rated {
		return fmt.Sprintf(tr("我的评分 %d  ·  原 AI %d"), c.Score, c.Original)
	}
	if c.Total <= 0 {
		return studioTags(c.Tags)
	}
	return fmt.Sprintf(tr("画质 %d  ·  前 %.1f%%  ·  %s 级"), c.Absolute, c.TopPercent, c.Selection)
}

var studioDetailPhoto = rect{724, 44, 963, 166}

func (u *studioUI) paintDetails(dc uintptr, c aiCard) {
	studioOrigin(dc, u.dx, 0)
	label(dc, rect{724, 8, 875, 41}, filepath.Base(c.Item.Path), boldFont, ink, 0x8000)
	studioOrigin(dc, 0, 0)
	photo := studioDetailPhoto
	photo.Left += u.dx
	photo.Right += u.dx
	u.picture(dc, c, photo)
	studioOrigin(dc, u.dx, 0)
	box(dc, rect{732, 129, 805, 157}, studioNavy, studioNavy, 12)
	label(dc, rect{732, 128, 805, 157}, studioScoreText(c), boldFont, studioTeal, 1)
	label(dc, rect{724, 167, 966, 196}, fmt.Sprintf("%d × %d", c.Item.Width, c.Item.Height), smallFont, muted, 0)
	if u.mode == "similar" {
		label(dc, rect{830, 167, 966, 196}, fmt.Sprintf(tr("相似度 %.0f%%"), c.Similarity*100), smallFont, teal, 2)
	} else if c.HasNima {
		label(dc, rect{866, 167, 966, 196}, "NIMA", smallFont, teal, 2)
	}
	label(dc, rect{724, 193, 966, 219}, studioRanking(c), smallFont, teal, 0x8000)
	values := []int{c.Aesthetic, c.Technical, c.Fit, c.Composition, c.Color, c.Clean, c.Preference}
	for i, k := range []string{"美学", "技术画质", "屏幕适配", "构图", "色彩", "纯净度", "个人偏好"} {
		y := int32(217 + i*22)
		label(dc, rect{724, y, 823, y + 24}, tr(k), smallFont, muted, 0x8000)
		studioBar(dc, rect{825, y + 9, 925, y + 15}, values[i], 100, studioLine, teal)
		label(dc, rect{925, y, 963, y + 24}, strconv.Itoa(values[i]), smallFont, ink, 2)
	}
	box(dc, rect{724, 376, 963, 430}, pale, pale, 9)
	studioWrap(dc, rect{734, 381, 958, 428}, studioReason(c.Reason), teal)
}

func studioWrap(dc uintptr, b rect, s string, fg uintptr) {
	gdi.NewProc("SetBkMode").Call(dc, 1)
	gdi.NewProc("SetTextColor").Call(dc, rgb(fg))
	gdi.NewProc("SelectObject").Call(dc, smallFont)
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(s))), 0xffffffff, uintptr(unsafe.Pointer(&b)), 0x8810)
}

func studioCard(dc uintptr, b rect, title string) {
	box(dc, b, white, studioLine, 16)
	label(dc, rect{b.Left + 26, b.Top + 14, b.Right - 24, b.Top + 53}, tr(title), boldFont, ink, 0)
}

func (u *studioUI) paintTaste(dc uintptr) {
	pane := u.settingsLayout()

	studioCard(dc, pane.mapRect(rect{178, 71, 966, 566}), "你偏好的主题与风格")
	if len(u.interests) == 0 {
		label(dc, pane.mapRect(rect{215, 200, 933, 256}), tr("还没有偏好记录"), desk.title, ink, 1)
		label(dc, pane.mapRect(rect{215, 252, 933, 312}), tr("开始审美训练，或在图片详情中告诉拾景你的喜好。"), font, muted, 1)
	}
	for i, key := range u.interests[:min(5, len(u.interests))] {
		y := int32(172 + i*31)
		label(dc, pane.mapRect(rect{207, y, 400, y + 26}), studioTag(key), font, ink, 0x8000)
		studioBar(dc, pane.mapRect(rect{403, y + 9, 863, y + 18}), u.profile[key], 100, studioLine, teal)
		label(dc, pane.mapRect(rect{867, y, 937, y + 26}), fmt.Sprintf("%d%%", u.profile[key]), font, teal, 2)
	}
	label(dc, pane.mapRect(rect{205, 104, 678, 136}), portraitReference.Load().summary(), smallFont, teal, 0x8000)
	label(dc, pane.mapRect(rect{205, 136, 944, 166}), tr("样本")+"  "+portraitRoot(), smallFont, muted, 0x4000)
	label(dc, pane.mapRect(rect{205, 335, 944, 368}), portraitMonthly(), smallFont, teal, 0x8000)
	label(dc, pane.mapRect(rect{205, 389, 403, 423}), tr("推荐比例 · 合计 100%"), smallFont, ink, 0)
	for i, name := range []string{"偏好 %", "相似 %", "全新 %"} {
		x := int32(433 + i*119)
		label(dc, pane.mapRect(rect{x, 389, x + 116, 423}), tr(name), smallFont, muted, 0)
	}
}
func (u *studioUI) paintPlay(dc uintptr) {
	pane := u.settingsLayout()

	studioCard(dc, pane.mapRect(rect{178, 71, 966, 211}), "智能轮换")
	studioWrap(dc, pane.mapRect(rect{205, 129, 581, 197}), tr("选择每日精选、猜你喜欢或探索发现，让推荐结果参与后续轮换。"), muted)
	studioCard(dc, pane.mapRect(rect{178, 231, 966, 368}), "多屏搭配")
	studioWrap(dc, pane.mapRect(rect{205, 290, 581, 356}), tr("选择多块屏幕的搭配方式，例如用相近的色调连接不同风景。"), muted)
	studioCard(dc, pane.mapRect(rect{178, 388, 966, 561}), "虚拟相册")
	studioWrap(dc, pane.mapRect(rect{205, 468, 670, 542}), tr("在精选、分类或搜索中保存本次结果。虚拟相册只记录图片位置，不会额外复制原图。"), muted)
}
func (u *studioUI) paintModels(dc uintptr) {
	pane := u.settingsLayout()

	box(dc, pane.mapRect(rect{178, 67, 966, 283}), white, studioLine, 15)
	for i, t := range []string{"CLIP  ·  ViT-B/32", "NIMA  ·  MobileNet", "Chinese-CLIP  ·  RN50"} {
		y := int32(76 + i*68)
		label(dc, pane.mapRect(rect{205, y, 509, y + 32}), t, boldFont, ink, 0)
		label(dc, pane.mapRect(rect{205, y + 29, 469, y + 57}), tr([]string{"图像理解 · 89 MB", "技术画质评估 · 13 MB", "中文语义搜索 · 79 MB"}[i]), smallFont, muted, 0x8000)
		text, fg := "未安装", uintptr(muted)
		if u.ready[i] {
			text, fg = "已就绪", teal
		}
		label(dc, pane.mapRect(rect{476, y + 12, 589, y + 49}), tr(text), font, fg, 1)
		if i > 0 {
			box(dc, pane.mapRect(rect{205, y - 1, 940, y}), studioLine, studioLine, 0)
		}
	}
	box(dc, pane.mapRect(rect{178, 296, 966, 419}), white, studioLine, 15)
	s := u.status
	summary := s.Message
	if strings.HasPrefix(summary, "已识别 ") {
		summary = fmt.Sprintf(tr("已识别 %d 张图片，分析结果已保存在本机。"), s.Indexed)
	} else if strings.HasPrefix(summary, "正在识别 ") {
		summary = tr("正在分析")
	} else if summary == "" {
		summary = tr("仅分析本地图片，原图不会移动。")
	}
	label(dc, pane.mapRect(rect{206, 299, 683, 338}), tr(summary), smallFont, ink, 0x8000)
	label(dc, pane.mapRect(rect{684, 299, 940, 338}), fmt.Sprintf(tr("%d / %d 步   ·   失败 %d"), s.Done, s.Total, s.Failed), smallFont, muted, 2)
	studioBar(dc, pane.mapRect(rect{206, 340, 940, 347}), s.Done, s.Total, studioLine, teal)
	box(dc, pane.mapRect(rect{178, 432, 966, 560}), white, studioLine, 15)
	label(dc, pane.mapRect(rect{207, 435, 935, 466}), tr("后台资源控制"), boldFont, ink, 0)
}

func studioReason(reason string) string {
	parts := strings.Split(reason, " · ")
	for i, p := range parts {
		var n int
		if matches, _ := fmt.Sscanf(p, "相似组 %d 张", &n); matches == 1 {
			parts[i] = fmt.Sprintf(tr("相似组 %d 张"), n)
		} else {
			parts[i] = tr(p)
		}
	}
	return strings.Join(parts, " · ")
}

func (u *studioUI) paintEditor(dc uintptr) {
	pane := u.editorLayout()

	c := u.cards[u.pick]
	studioCard(dc, pane.mapRect(rect{178, 62, 688, 575}), "画面描述与标签")
	mine := "—"
	if c.Rated {
		mine = fmt.Sprint(c.Score)
	}
	label(dc, pane.mapRect(rect{205, 119, 664, 150}), fmt.Sprintf("美学 %d   ·   预测 %d   ·   我的 %s   ·   适配 %d", c.Aesthetic, c.Personal, mine, c.Fit), boldFont, teal, 0)
	studioWrap(dc, pane.mapRect(rect{205, 155, 664, 211}), sceneDescription(c), ink)
	evidence := "正在读取本机特征…"
	if u.evidence == nil {
		evidence = tagEvidence(c.Tags, u.evidenceVector)
	}
	studioWrap(dc, pane.mapRect(rect{205, 214, 664, 281}), evidence, teal)
	box(dc, pane.mapRect(rect{205, 287, 664, 288}), studioLine, studioLine, 0)
	label(dc, pane.mapRect(rect{205, 301, 664, 334}), tr("AI 标签"), boldFont, ink, 0)
	label(dc, pane.mapRect(rect{205, 333, 664, 363}), tr("使用逗号分隔标签。可直接调整 AI 判断的分类。"), smallFont, muted, 0x8000)
	label(dc, pane.mapRect(rect{205, 430, 664, 462}), tr("手动标签"), boldFont, ink, 0)
	label(dc, pane.mapRect(rect{205, 523, 664, 551}), tr("构图与光影为估计。匹配强度不代表识别概率。"), smallFont, muted, 0)
}

func init() {
	for zh, en := range map[string]string{
		"自然妆": "Natural makeup", "精致妆": "Polished makeup", "淡妆": "Light makeup", "长发": "Long hair", "短发": "Short hair", "盘发": "Updo", "披发": "Hair down", "马尾": "Ponytail", "汉服": "Hanfu", "旗袍": "Qipao", "时装": "Fashion", "休闲装": "Casual wear", "西装": "Suit", "礼服": "Formal wear", "电影感": "Cinematic", "环境人像": "Environmental portrait", "特写": "Close-up", "写真": "Portrait shoot", "古典": "Classical", "温柔": "Gentle", "冷淡": "Austere", "文艺": "Artistic",
		"我的审美 · 评测": "Taste review", "样本与评测": "Review", "偏好反馈 ▾": "Feedback ▾",
		"代表图片": "Examples", "盲测对比": "Blind pairs", "前 100 评测": "Top 100", "手选参考": "References", "已移出样本": "Removed examples", "永不推荐": "Blocked items", "开始评测": "Start review", "清空统计": "Reset totals", "更喜欢左图": "Prefer left", "更喜欢右图": "Prefer right",
		"恢复参考": "Restore", "恢复推荐": "Unblock", "移出参考样本": "Remove example",
		"永远不要推荐": "Never recommend", "喜欢人物，不喜欢这张照片": "Like the portrait style, dislike this shot", "喜欢构图，不喜欢人物风格": "Like the composition, dislike the portrait style",
	} {
		english[zh] = en
	}
}
