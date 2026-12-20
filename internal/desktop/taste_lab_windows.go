package desktop

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	labClass      = "WFPreferencesLab"
	labSamplesTab = 9340 + iota
	labBlind
	labTop
	labAxis
	labPrev
	labNext
	labRemove
	labOpen
	labWeights
	labLeft
	labRight
	labSkip
	labRestart
	labReset
	labRespond
	labHigh
	labMid
)

type tasteLabUI struct {
	reviewWindow
	mode, axis uintptr
	rows       []labImage
	graded     []labImage
	position   int
	cancel     context.CancelFunc
	result     <-chan studioResult
}

var lab *tasteLabUI
var labRegistered bool

func tasteLabWindow() uintptr {
	if lab != nil {
		return lab.h
	}
	return 0
}
func closeTasteLab() {
	if h := tasteLabWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openTasteLab() error {
	if privateMode() {
		return nil
	}
	if h := tasteLabWindow(); h != 0 {
		displayForm(h)
		return nil
	}
	if !labRegistered {
		if e := register(labClass, tasteLabProc, whiteBrush); e != nil {
			return e
		}
		labRegistered = true
	}
	h, e := centered(labClass, "拾景 · 我的审美与评测", 898, 576, 0x02c80000)
	if e != nil {
		return e
	}
	setupTasteLab(h)
	displayForm(h)
	return nil
}
func setupTasteLab(h uintptr) {
	u := &tasteLabUI{}
	lab = u
	u.start(h)
	for i, name := range []string{"代表图片", "盲测对比", "前 100 评测"} {
		u.button(labSamplesTab+uintptr(i), name, 367+int32(i)*170, 19, 159, 38)
	}
	u.axis = formCombo(h, 34, 90, 214, append([]string{"手选参考", "已移出样本", "永不推荐"}, dnaNames...), labAxis)
	u.button(labWeights, "偏好权重", 264, 87, 124, 36)
	u.button(labPrev, "上一张", 33, 426, 110, 39)
	u.button(labNext, "下一张", 151, 426, 110, 39)
	u.button(labOpen, "看原图", 269, 426, 112, 39)
	u.button(labRemove, "移出样本", 390, 426, 138, 39)
	u.button(labRespond, "反馈 ▾", 742, 426, 121, 39)
	u.button(labLeft, "更喜欢左图", 34, 414, 241, 42)
	u.button(labRight, "更喜欢右图", 289, 414, 241, 42)
	u.button(labHigh, "80–89 分", 160, 414, 116, 42)
	u.button(labMid, "60–79 分", 286, 414, 116, 42)
	u.button(labSkip, "跳过", 546, 414, 118, 42)
	u.button(labRestart, "开始评测", 681, 414, 182, 42)
	u.button(labReset, "清空统计", 742, 511, 122, 37)
	u.switchMode(labSamplesTab)
}
func (u *tasteLabUI) stop() {
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
	u.result = nil
	user.NewProc("KillTimer").Call(u.h, 13)
	holdBlind(nil)
}
func (u *tasteLabUI) switchMode(mode uintptr) {
	u.stop()
	u.mode = mode
	u.rows = nil
	u.graded = nil
	u.position = 0
	u.notice = ""
	samples := mode == labSamplesTab
	deskShow(u.axis, samples)
	deskShow(u.buttons[labHigh], mode == labTop)
	deskShow(u.buttons[labMid], mode == labTop)
	for _, id := range []uintptr{labWeights, labPrev, labNext, labOpen, labRemove, labRespond} {
		deskShow(u.buttons[id], samples)
	}
	for _, id := range []uintptr{labLeft, labRight, labSkip, labRestart, labReset} {
		deskShow(u.buttons[id], !samples)
	}
	if samples {
		u.rows = labSamples(selected(u.axis), false)
	} else {
		left, right := "更喜欢左图", "更喜欢右图"
		width, x := uintptr(241), uintptr(289)
		if mode == labTop {
			left, right = "90–100 分", "0–59 分"
			width, x = 116, 412
		}
		user.NewProc("MoveWindow").Call(u.buttons[labLeft], 34, 414, width, 42, 1)
		user.NewProc("MoveWindow").Call(u.buttons[labRight], x, 414, width, 42, 1)
		setText(u.buttons[labLeft], left)
		setText(u.buttons[labRight], right)
	}
	u.update()
}
func (u *tasteLabUI) update() {
	paths := []string{}
	if u.position < len(u.rows) {
		paths = append(paths, u.rows[u.position].thumb)
		if u.mode == labBlind && u.position+1 < len(u.rows) {
			paths = append(paths, u.rows[u.position+1].thumb)
		}
	}
	enable := func(id uintptr, yes bool) {
		var on uintptr
		if yes {
			on = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], on)
	}
	for _, id := range []uintptr{labOpen, labRemove, labRespond, labLeft, labRight, labHigh, labMid, labSkip} {
		enable(id, len(paths) > 0)
	}
	enable(labPrev, u.position > 0)
	enable(labNext, u.position+1 < len(u.rows))
	enable(labRestart, u.result == nil)
	if u.mode == labSamplesTab {
		axis := selected(u.axis)
		title := "移出参考样本"
		if axis == 1 {
			title = "恢复参考"
		} else if axis == 2 {
			title = "恢复推荐"
		}
		setText(u.buttons[labRemove], title)
		enable(labRespond, len(paths) > 0 && axis != 1 && axis != 2)
		if len(paths) > 0 {
			enable(labRemove, axis == 1 || axis == 2 || u.rows[u.position].reference)
		}
	} else if len(paths) == 0 && len(u.rows) > 0 {
		holdBlind(nil)
		u.notice = "本轮评测完成，结果不参与训练。"
	}
	u.preview(paths...)
}
func (u *tasteLabUI) begin() {
	u.switchMode(u.mode)
	if u.mode == labBlind {
		u.rows = blindPlan(labSamples(0, true))
		holdBlind(u.rows)
		if len(u.rows) == 0 {
			u.notice = "可用样本不足，请先分析更多未评价、未播放的图片。"
		}
	} else {
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan studioResult, 1)
		u.cancel = cancel
		u.result = ch
		u.notice = "正在本机读取猜你喜欢的前 100 张…"
		user.NewProc("SetTimer").Call(u.h, 13, 120, 0)
		go func() { cards, e := aiQuery(ctx, "audit100", ""); ch <- studioResult{cards: cards, err: e} }()
	}
	u.update()
}
func (u *tasteLabUI) poll() {
	select {
	case res := <-u.result:
		u.stop()
		u.notice = ""
		if privateMode() {
			u.rows = nil
			u.update()
			return
		}
		if res.err != nil {
			u.notice = res.err.Error()
		} else {
			for _, card := range res.cards {
				if it, ok := labLookup(card.Item.Path, card.digest); ok && !skipRecommendation(it.digest) {
					u.rows = append(u.rows, it)
				}
			}
			if len(u.rows) == 0 {
				u.notice = "暂无可评测的推荐图片。"
			} else {
				auditPrior(u.rows, tasteCurrent(), time.Now())
			}
		}
		u.update()
	default:
	}
}
func (u *tasteLabUI) action(id uintptr) error {
	if privateMode() {
		return nil
	}
	switch id {
	case 2:
		closeTasteLab()
		return nil
	case labSamplesTab, labBlind, labTop:
		u.switchMode(id)
		return nil
	case labAxis:
		u.switchMode(labSamplesTab)
		return nil
	case labWeights:
		return openDNA()
	case labRestart:
		u.begin()
		return nil
	case labReset:
		if albumConfirm(u.h, "清空近 30 天评测统计？不会删除训练记录。") && lab == u {
			f := tasteCurrent()
			f.Audit = preferenceAudit{}
			if e := tasteStore(f); e != nil {
				return e
			}
			u.switchMode(u.mode)
		}
		return nil
	}
	if u.position >= len(u.rows) {
		return nil
	}
	it := u.rows[u.position]
	if _, ok := labLookup(it.path, it.digest); !ok {
		u.switchMode(u.mode)
		u.notice = "图片已变化，请重新开始。"
		return nil
	}
	switch id {
	case labPrev:
		u.position = max(0, u.position-1)
	case labNext:
		u.position = min(len(u.rows)-1, u.position+1)
	case labOpen:
		return pageSequence(len(u.rows), u.position, func(i int) string { return u.rows[i].path }).open(catFullScreen(), u.thumbs)
	case labRespond:
		level, ok := feedbackMenu(u.h)
		if ok && u == lab && !privateMode() {
			if e := recordFeedback(it.path, level); e != nil {
				return e
			}
			u.switchMode(u.mode)
			u.notice = "已保存偏好。"
		}
		return nil
	case labRemove:
		axis := selected(u.axis)
		if axis != 1 && axis != 2 && (!it.reference || !albumConfirm(u.h, "仅从参考样本移出并清除单图反馈？原文件、手动评分和对比历史保留。") || lab != u) {
			return nil
		}
		if e := labMark(it, axis); e != nil {
			return e
		}
		u.switchMode(u.mode)
		u.notice = "已更新，原文件未改动。"
		return nil
	case labLeft, labRight, labHigh, labMid, labSkip:
		if u.mode == labBlind && u.position+1 < len(u.rows) {
			other := u.rows[u.position+1]
			if _, ok := labLookup(other.path, other.digest); !ok {
				u.switchMode(u.mode)
				return nil
			}
			if id != labSkip {
				v := taste5BlindVote(it, other, int(id-labLeft)+1)
				if v.Decisive > 0 {
					if e := auditRecord(v); e != nil {
						return e
					}
				}
			}
			u.position += 2
		} else if u.mode == labTop {
			if id != labSkip {
				rec, low := auditGrade(it, u.graded, id)
				if e := auditSave(rec, low); e != nil {
					return e
				}
				u.graded = append(u.graded, it)
			}
			u.position++
		}
	}
	u.update()
	return nil
}
func auditPct(n, total int) string {
	if total == 0 {
		return "—"
	}
	return fmt.Sprintf("%.1f%% (%d/%d)", 100*float64(n)/float64(total), n, total)
}
func (u *tasteLabUI) paint(dc uintptr) {
	box(dc, rect{0, 0, 898, 576}, bg, bg, 0)
	if privateMode() {
		return
	}
	label(dc, rect{32, 8, 349, 66}, "我的审美 · 评测中心", desk.title, ink, 0)
	if u.mode == labSamplesTab {
		if len(u.rows) > 0 {
			it := u.rows[u.position]
			u.picture(dc, it.thumb, rect{33, 136, 528, 409})
			label(dc, rect{399, 84, 533, 126}, fmt.Sprintf("%d / %d", u.position+1, len(u.rows)), boldFont, teal, 2)
			label(dc, rect{35, 474, 844, 510}, strings.Join(it.tags, " · "), font, ink, 0x8000)
		} else {
			label(dc, rect{31, 144, 501, 390}, "此分类暂无可用图片", font, muted, 1)
		}
		studioCard(dc, rect{550, 83, 864, 407}, "偏好标签 · 学习分")
		p := aiProfile()
		var tags []string
		for t := range p {
			tags = append(tags, t)
		}
		slices.Sort(tags)
		slices.SortStableFunc(tags, func(a, b string) int { return p[b] - p[a] })
		if len(tags) == 0 {
			label(dc, rect{559, 162, 851, 244}, "完成对比后在这里查看", smallFont, muted, 1)
		}
		for i, t := range tags[:min(7, len(tags))] {
			y := int32(141 + 36*i)
			label(dc, rect{575, y, 677, y + 27}, t, smallFont, ink, 0x8000)
			studioBar(dc, rect{682, y + 9, 789, y + 17}, p[t], 100, studioLine, teal)
			label(dc, rect{793, y, 842, y + 27}, fmt.Sprint(p[t]), smallFont, teal, 2)
		}
		note := "手选参考来自人像样本目录。可切换维度浏览代表作或移出错误样本。"
		if u.notice != "" {
			note = u.notice
		}
		label(dc, rect{34, 509, 865, 557}, note, smallFont, muted, 0x8000)
		return
	}
	hint := "保留部分手选样本并混入未评价候选。只统计预测有分差的二选一。"
	if u.mode == labTop {
		hint = "按你的感受给精选图分档。只用于评测，跳过不计。低分摘要本机保留 30 天。"
	}
	if u.notice != "" {
		hint = u.notice
	}
	label(dc, rect{34, 74, 717, 116}, hint, font, muted, 0x8000)
	if u.position < len(u.rows) {
		label(dc, rect{714, 74, 864, 116}, fmt.Sprintf("%d / %d", u.position+1, len(u.rows)), boldFont, teal, 2)
		if u.mode == labBlind {
			u.picture(dc, u.rows[u.position].thumb, rect{34, 126, 441, 397})
			u.picture(dc, u.rows[u.position+1].thumb, rect{457, 126, 864, 397})
		} else {
			u.picture(dc, u.rows[u.position].thumb, rect{141, 126, 757, 397})
		}
	} else {
		label(dc, rect{38, 147, 855, 249}, "开始评测后将隐藏评分与文件名", desk.title, ink, 1)
		label(dc, rect{38, 237, 855, 303}, "低分复现指此前评为 60 分以下的图再次出现。近似重复在同轮已评图片间比较。", smallFont, muted, 1)
	}
	d := auditSummary(tasteCurrent(), time.Now())
	if u.mode == labTop {
		values := []int{d.At80, d.At90, d.Below60, d.LowAgain, d.SimilarAgain}
		for i, name := range []string{"精选 ≥80", "≥90", "低于 60", "低分复现", "近似重复"} {
			x, y := int32(34+276*(i%3)), int32(467+44*(i/3))
			label(dc, rect{x, y, x + 272, y + 41}, name+" "+auditRate(values[i], d.Graded), smallFont, teal, 0x8000)
		}
		label(dc, rect{586, 511, 734, 552}, "近 30 天", smallFont, muted, 0)
	} else {
		label(dc, rect{34, 467, 864, 508}, "近 30 天   ·   盲测一致率 "+auditRate(d.Correct, d.Decisive), boldFont, teal, 0x8000)
		label(dc, rect{34, 511, 731, 552}, "同组对比   原始 AI "+auditRate(d.BaseHits, d.Paired)+"   个人审美 "+auditRate(d.ModelHits, d.Paired), smallFont, ink, 0x8000)
	}
}
func tasteLabProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := lab; u != nil && h == u.h {
		switch msg {
		case wmTimer:
			if w == 13 {
				u.poll()
			} else {
				u.tick()
			}
			return 0
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x2b:
			return reviewButton(l, w == u.mode || w == labRestart)
		case wmCommand:
			if w>>16 == 0 || w>>16 == 1 && w&0xffff == labAxis {
				if e := u.action(w & 0xffff); e != nil {
					u.notice = e.Error()
				}
				if lab == u {
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			u.stop()
			u.quit()
			lab = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
