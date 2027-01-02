package desktop

import (
	"fmt"
	"photo-rotator/internal/rotation"
	"strings"
)

func portraitLabel(axis int, name string) string {
	// Camera/lens identifiers and numerical EXIF values are always literal.
	if axis >= 4 && axis <= 9 {
		return name
	}
	parts := strings.Split(name, "·")
	for i, s := range parts {
		parts[i] = studioTag(s)
	}
	return strings.Join(parts, " · ")
}
func (u *tastePortraitUI) paint(dc uintptr) {
	grid := editorGrid(u.h)
	box(dc, grid.area(rect{0, 0, portraitW, portraitH}), bg, bg, 0)
	text := func(x, y, x2 int32, t string, c uintptr) {
		label(dc, grid.area(rect{x, y, x2, y + 24}), t, smallFont, c, 0x8000)
	}
	title := func(x, y, x2 int32, t string) {
		label(dc, grid.area(rect{x, y, x2, y + 29}), tr(t), boldFont, ink, 0x8000)
	}
	label(dc, grid.area(rect{25, 11, 165, 49}), tr("个人审美"), headingFont, ink, 0)
	text(26, 52, 498, fmt.Sprintf(tr("喜欢 %d   ·   已分析 %d / 可分析 %d   ·   按内容去重"), u.report.Liked, u.report.Count, u.report.Eligible), muted)
	p := u.status
	status := tr("仅本机分析，可关闭窗口继续")
	if p.Error != "" {
		status = fixedMessage(p.Error)
	} else if p.Running || p.Total > 0 {
		status = fmt.Sprintf(tr("已处理 %d / %d   ·   失败 %d"), p.Done, p.Total, p.Failed)
		if p.Paused {
			status += "   ·   " + tr("已暂停")
		}
	}
	text(502, 56, 913, status, muted)
	if p.Total > 0 {
		studioBar(dc, grid.area(rect{503, 84, 914, 88}), p.Done, p.Total, studioLine, teal)
	}
	box(dc, grid.area(rect{19, 98, 626, 489}), white, studioLine, 18)
	box(dc, grid.area(rect{640, 98, 915, 302}), white, studioLine, 18)
	box(dc, grid.area(rect{640, 313, 915, 489}), white, studioLine, 18)
	text(222, 120, 346, tr("喜欢占比"), teal)
	text(350, 120, 481, tr("图库占比"), muted)
	text(490, 120, 609, tr("90 天变化"), muted)
	a := u.current()
	page := u.index / portraitPage
	rows := a.Entries
	if len(rows) == 0 {
		label(dc, grid.area(rect{36, 217, 608, 262}), tr("暂无可用记录"), boldFont, ink, 1)
		label(dc, grid.area(rect{36, 267, 608, 308}), tr("先分析全库。缺失的参数或标签不计入该项。"), smallFont, muted, 1)
	}
	for j := range portraitPage {
		i := page*portraitPage + j
		if i >= len(rows) {
			break
		}
		y := int32(166 + 44*j)
		e := rows[i]
		if u.index == i {
			box(dc, grid.area(rect{29, y, 614, y + 42}), pale, pale, 10)
		}
		text(38, y+9, 212, portraitLabel(u.axis, e.Name), ink)
		for k, pair := range [][2]int{{e.N.Likes, e.Total.Likes}, {e.N.All, e.Total.All}} {
			x := int32(222 + 128*k)
			fg := uintptr(teal)
			if k == 1 {
				fg = muted
			}
			share := "—"
			if pair[1] > 0 {
				share = fmt.Sprintf(tr("%.0f%%  ·  %d 张"), 100*studyRatio(pair[0], pair[1]), pair[0])
			}
			text(x, y+4, x+119, share, fg)
			studioBar(dc, grid.area(rect{x, y + 31, x + 110, y + 35}), pair[0], pair[1], studioLine, fg)
		}
		trend := "—"
		if d, ok := e.Trend(); ok {
			trend = fmt.Sprintf("%+.1f pp", d)
		}
		text(490, y+9, 608, trend, ink)
	}
	totals := ""
	if len(rows) > 0 {
		t := rows[0].Total
		totals = fmt.Sprintf(tr("样本 %d / %d   ·   近两期 %d / %d"), t.Likes, t.All, t.Recent, t.Prior)
	}
	text(37, 444, 364, fmt.Sprintf("%d / %d    ", page+1, max(1, (len(rows)+portraitPage-1)/portraitPage))+totals, muted)
	title(664, 111, 894, "偏好与探索")
	for i, j := range []int{a.Favorite, a.Suggestion} {
		y := int32(146 + i*48)
		text(666, y, 890, tr([]string{"相对偏好", "建议尝试"}[i]), muted)
		name := tr("对照样本不足或分布相近")
		if j >= 0 && j < len(rows) {
			name = portraitLabel(u.axis, rows[j].Name)
		}
		text(666, y+21, 891, name, teal)
	}
	text(655, 325, 903, u.strategy, ink)
	text(24, 498, 914, tr("喜欢包含收藏或个人评分 ≥ 90 的照片。图库仅统计已分析照片，各列显示占比和张数。"), muted)
	text(24, 522, 914, tr("按入库日对比最近和此前各 90 天的喜欢占比，变化单位为百分点。每期不足 3 张显示横线。"), muted)
	hint := tr("探索优先展示优质、少见的风格。仅视觉偏好影响排序，器材信息用于学习。")
	if len(u.report.Signals) == 0 {
		hint = tr("先分析至少 3 张喜欢和 3 张其他照片。样本不足时按原有偏好和画质排序。")
	}
	if u.notice != "" {
		hint = u.notice
	}
	text(24, 548, 914, hint, teal)
}
func activeRotationLabel() string {
	mode := iqText("原有排序", "Legacy order")
	if rotationEnabled() {
		mode = tr(rotationModes[prefs.Rotation.Mode-1])
		if prefs.Rotation.Mode == rotation.Personal && prefs.ScoreGate.Basis == scoreManual && prefs.ScoreGate.HideUnknown {
			mode = iqText("我的高分优先", "My top ratings")
		}
	}
	return iqText("当前策略 · ", "Rotation · ") + mode
}
