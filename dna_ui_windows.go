package main

import (
	"fmt"
	"slices"
	"strings"
)

const (
	dnaClass  = "WFPreferenceDNA"
	dnaToggle = 8901 + iota
	dnaClear
	dnaUndo
	dnaDaily
	dnaSave
	dnaScope
)

type dnaUI struct {
	reviewWindow
	settings dnaConfig
	scope    uintptr
}

var dnaView *dnaUI
var dnaRegistered bool

func dnaWindow() uintptr {
	if dnaView != nil {
		return dnaView.h
	}
	return 0
}
func closeDNA() {
	if h := dnaWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openDNA() error {
	if privateMode() {
		return nil
	}
	if h := dnaWindow(); h != 0 {
		displayForm(h)
		return nil
	}
	if !dnaRegistered {
		if err := register(dnaClass, dnaProc, whiteBrush); err != nil {
			return err
		}
		dnaRegistered = true
	}
	h, e := centered(dnaClass, "拾景 · 我的审美 DNA", 868, 568, 0x02c80000)
	if e != nil {
		return e
	}
	setupDNA(h)
	displayForm(h)
	return nil
}
func setupDNA(h uintptr) {
	u := &dnaUI{settings: dnaOptions()}
	dnaView = u
	u.start(h)
	for i := range dnaNames {
		y := int32(136 + 43*i)
		u.button(uintptr(9000+i*2), "−", 287, y, 34, 30)
		u.button(uintptr(9001+i*2), "+", 359, y, 34, 30)
	}
	u.button(dnaToggle, "开启 / 关闭", 472, 188, 164, 35)
	u.button(dnaClear, "清除轮廓", 651, 188, 161, 35)
	u.scope = formCombo(h, 472, 319, 172, []string{"综合对比", "人像专训", "每日对比", "个人评分", "单图反馈"}, dnaScope)
	u.button(dnaUndo, "撤销最后一次", 654, 317, 158, 35)
	u.button(dnaDaily, "每日 5 组", 470, 496, 164, 42)
	u.button(dnaSave, "保存权重", 646, 496, 192, 42)
}
func (u *dnaUI) paint(dc uintptr) {
	box(dc, rect{0, 0, 868, 568}, bg, bg, 0)
	if privateMode() {
		return
	}
	label(dc, rect{29, 9, 442, 62}, "我的审美 DNA", desk.title, ink, 0)
	scores := aiProfile()
	var tags []string
	for t, n := range scores {
		if n > 50 {
			tags = append(tags, t)
		}
	}
	slices.Sort(tags)
	slices.SortStableFunc(tags, func(a, b string) int { return scores[b] - scores[a] })
	top := "从几组对比开始，逐步了解你的喜好"
	if len(tags) > 0 {
		top = strings.Join(tags[:min(5, len(tags))], "   ·   ")
	}
	label(dc, rect{300, 14, 838, 59}, top, boldFont, teal, 2|0x8000)
	studioCard(dc, rect{28, 74, 426, 484}, "推荐权重   /   −3 到 +3")
	for i, name := range dnaNames {
		y := int32(136 + i*43)
		label(dc, rect{49, y, 144, y + 30}, name, font, ink, 0)
		v := u.settings.Weights[i]
		for j := -3; j <= 3; j++ {
			x := int32(201 + j*16)
			c := uintptr(studioLine)
			if j == 0 {
				c = muted
			} else if j*v > 0 && j*j <= v*v {
				c = teal
			}
			box(dc, rect{x, y + 10, x + 12, y + 20}, c, c, 4)
		}
		label(dc, rect{321, y, 359, y + 30}, fmt.Sprintf("%+d", v), boldFont, teal, 1)
	}
	studioCard(dc, rect{445, 74, 839, 243}, "脸型偏好   /   仅本机")
	dna.RLock()
	enabled, n, warn := dna.cfg.Enabled, len(dna.cache.References), dna.warning
	dna.RUnlock()
	status := "已关闭  ·  不提取，不参与推荐"
	if enabled {
		status = fmt.Sprintf("已开启  ·  %d 张手选参考图", n)
	}
	if warn {
		status = "轮廓读取或保存失败，请检查本地数据"
	}
	label(dc, rect{472, 119, 819, 152}, status, boldFont, teal, 0)
	label(dc, rect{472, 149, 821, 180}, "只加密保存比例。清除后自动关闭。", smallFont, muted, 0)
	studioCard(dc, rect{445, 261, 839, 484}, "学习记录")
	mode := max(0, min(4, selected(u.scope)))
	f := tasteCurrent()
	history := ""
	stat := ""
	if mode < 3 {
		pairs := [][]tasteAnswer{f.Answers, f.Portraits, f.Daily}[mode]
		for i := len(pairs) - 1; i >= max(0, len(pairs)-4); i-- {
			history += map[int]string{tasteLeft: "左图", tasteRight: "右图", tasteBoth: "都喜欢", tasteNeither: "都不", tasteSkip: "跳过"}[pairs[i].Choice] + "   "
		}
		stat = agreement(f.Predictions[mode])
	} else if mode == 3 {
		for i := len(f.Ratings) - 1; i >= max(0, len(f.Ratings)-4); i-- {
			history += fmt.Sprintf("%d 分   ", f.Ratings[i].Score)
		}
		stat = fmt.Sprintf("已评分 %d 张", len(f.Ratings))
	} else {
		for i := len(f.Feedback) - 1; i >= max(0, len(f.Feedback)-4); i-- {
			history += fmt.Sprintf("%+d   ", f.Feedback[i].Level)
		}
		stat = fmt.Sprintf("已记录 %d 次反馈", len(f.Feedback))
	}
	if history == "" {
		history = "暂无记录"
	}
	label(dc, rect{472, 361, 815, 394}, "最近   "+history, font, ink, 0x8000)
	label(dc, rect{472, 397, 823, 431}, stat, boldFont, teal, 0x8000)
	label(dc, rect{472, 432, 822, 467}, "一致率只统计有明确预测的二选一。", smallFont, muted, 0)
	note := u.notice
	if note == "" {
		note = "仅对匹配标签生效。轮廓权重 −3 时不参与推荐。"
	}
	label(dc, rect{29, 493, 460, 540}, note, smallFont, teal, 0x8000)
}
func (u *dnaUI) action(id uintptr) error {
	u.notice = ""
	switch id {
	case 2:
		closeDNA()
	case dnaClear:
		if albumConfirm(u.h, "清除本机全部轮廓比例并关闭学习？") && dnaView == u {
			if e := clearContours(); e != nil {
				return e
			}
			u.settings.Enabled = false
			u.notice = "已清除轮廓，其他评分不变"
		}
	case dnaToggle:
		c := dnaOptions()
		if !c.Enabled && (!albumConfirm(u.h, "仅在本机学习单人照片的轮廓比例？加密保存在本机，随时可关闭和清除。") || dnaView != u) {
			return nil
		}
		c.Enabled = !c.Enabled
		if e := dnaConfigure(c, false); e != nil {
			return e
		}
		u.settings.Enabled = c.Enabled
		if c.Enabled {
			aiNewPhotos.Store(true)
			u.notice = "可在 AI 工作台执行分析或人像甄选"
		}
	case dnaSave:
		u.settings.Enabled = dnaOptions().Enabled
		if e := dnaConfigure(u.settings, false); e != nil {
			return e
		}
		u.notice = "已保存，下次推荐使用新权重"
	case dnaUndo:
		if e := undoLearning(selected(u.scope)); e != nil {
			return e
		}
		u.notice = "已撤销"
		if tasteView != nil {
			tasteView.advance()
		}
	case dnaDaily:
		if e := openTaste(); e != nil {
			return e
		}
		if v := tasteView; v != nil {
			setSelection(v.scope, 2)
			return v.action(trainScope)
		}
	default:
		if id >= 9000 && id < 9016 {
			i := (id - 9000) / 2
			w := &u.settings.Weights[i]
			*w = max(-3, min(3, *w+int(id%2)*2-1))
		}
	}
	return nil
}
func dnaProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := dnaView; u != nil && u.h == h {
		switch msg {
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x2b:
			return reviewButton(l, w == dnaSave)
		case wmCommand:
			if !privateMode() && (w>>16 == 0 || w>>16 == 1) {
				if e := u.action(w & 0xffff); e != nil {
					u.notice = e.Error()
				}
				if u == dnaView {
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			u.quit()
			dnaView = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
