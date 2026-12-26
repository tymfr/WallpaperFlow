package desktop

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	taste6Class = "WallpaperFlowTasteModel6"
	t6Model     = 16830 + iota
	t6Samples
	t6Daily
	t6Adjust
	t6Learn
	t6Undo
	t6Erase
	t6Profile
	t6Scope
	t6Find
	t6Search
	t6Folder
	t6Previous
	t6Next
	t6Open
	t6Add
	t6Remove
	t6Batch
	t6Rate
	t6Apply
	t6Limit
	t6Skip
	t6DailySave
	t6Weight
)

type taste6UI struct {
	reviewWindow
	mode                      uintptr
	profile                   string
	weights                   [5]uintptr
	scope, query, rate, limit uintptr
	rows                      []taste6Example
	position                  int
}

var modelUI *taste6UI
var modelRegistered bool

func taste6Window() uintptr {
	if modelUI != nil {
		return modelUI.h
	}
	return 0
}
func closeTaste6() {
	if h := taste6Window(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openTaste6() error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if modelUI != nil {
		displayAnalysisTool(modelUI.h, adScoring)
		return nil
	}
	if !modelRegistered {
		if e := register(taste6Class, taste6Proc, whiteBrush); e != nil {
			return e
		}
		modelRegistered = true
	}
	h, e := centered(taste6Class, "拾景 · 个人审美 6.0", 920, 572, 0x02c80000)
	if e != nil {
		return e
	}
	setupTaste6(h)
	displayAnalysisTool(h, adScoring)
	return nil
}
func setupTaste6(h uintptr) {
	u := &taste6UI{profile: taste5Name()}
	modelUI = u
	u.start(h)
	for i, label := range []string{"预测模型", "样本中心", "每日学习"} {
		u.button(t6Model+uintptr(i), label, 445+int32(i)*151, 18, 142, 38)
	}
	for i := range u.weights {
		u.weights[i] = formControl(h, "EDIT", "", 0x00812001, 49+int32(i)*142, 144, 100, 34, t6Weight+uintptr(i))
		send(u.weights[i], 0xc5, 3, 0)
	}
	u.button(t6Adjust, "保存权重", 750, 140, 118, 39)
	u.button(t6Learn, "本机训练", 39, 459, 192, 44)
	u.button(t6Undo, "回退上一版", 244, 459, 192, 44)
	u.button(t6Erase, "清除模型", 449, 459, 192, 44)
	u.button(t6Profile, "档案与盲测", 654, 459, 220, 44)
	u.scope = formCombo(h, 28, 80, 181, []string{"手选目录", "已加入参考", "已评分图片", "已排除", "从图库添加"}, t6Scope)
	u.query = formControl(h, "EDIT", "", 0x00810080, 220, 80, 207, 32, t6Search)
	u.button(t6Find, "搜索", 437, 78, 88, 36)
	u.button(t6Folder, "更换手选目录", 536, 78, 161, 36)
	u.button(t6Batch, "加入筛选结果", 708, 78, 182, 36)
	u.button(t6Previous, "上一张", 29, 463, 140, 40)
	u.button(t6Open, "看原图", 179, 463, 140, 40)
	u.button(t6Next, "下一张", 329, 463, 140, 40)
	u.button(t6Add, "加入参考", 544, 463, 163, 40)
	u.button(t6Remove, "排除样本", 717, 463, 166, 40)
	u.rate = formControl(h, "EDIT", "", 0x00812001, 545, 380, 109, 35, t6Rate)
	send(u.rate, 0xc5, 3, 0)
	u.button(t6Apply, "保存个人评分", 666, 377, 217, 40)
	u.limit = formCombo(h, 761, 80, 126, []string{"5 张", "6 张", "7 张", "8 张", "9 张", "10 张"}, t6Limit)
	u.button(t6Skip, "跳过", 337, 463, 132, 40)
	u.button(t6DailySave, "保存并下一张", 666, 377, 217, 40)
	u.tab(t6Model)
}
func (u *taste6UI) tab(mode uintptr) {
	u.mode = mode
	u.rows = nil
	u.position = 0
	u.notice = ""
	model, daily := mode == t6Model, mode == t6Daily
	prefs := taste6Options(tasteCurrent())
	for i, h := range u.weights {
		deskShow(h, model)
		setText(h, strconv.Itoa(prefs.Weights[i]))
	}
	for _, id := range []uintptr{t6Adjust, t6Learn, t6Undo, t6Erase, t6Profile} {
		deskShow(u.buttons[id], model)
	}
	for _, id := range []uintptr{t6Find, t6Folder, t6Batch, t6Previous, t6Next, t6Add, t6Remove, t6Apply} {
		deskShow(u.buttons[id], mode == t6Samples)
	}
	deskShow(u.scope, mode == t6Samples)
	deskShow(u.query, mode == t6Samples)
	deskShow(u.buttons[t6Open], !model)
	deskShow(u.rate, !model)
	deskShow(u.limit, daily)
	deskShow(u.buttons[t6Skip], daily)
	deskShow(u.buttons[t6DailySave], daily)
	if prefs.Previous == nil {
		user.NewProc("EnableWindow").Call(u.buttons[t6Undo], 0)
	} else {
		user.NewProc("EnableWindow").Call(u.buttons[t6Undo], 1)
	}
	setSelection(u.limit, prefs.Limit-5)
	if daily {
		u.rows = taste6Uncertain(prefs.Limit)
	}
	if mode == t6Samples {
		u.rows = taste6Collect(max(0, selected(u.scope)), editText(u.query))
	}
	u.showItem()
}
func (u *taste6UI) showItem() {
	for _, id := range []uintptr{t6Previous, t6Open, t6Next, t6Add, t6Remove, t6Apply, t6Skip, t6DailySave, t6Batch} {
		var enabled uintptr
		if len(u.rows) > 0 && (id != t6Previous || u.position > 0) && (id != t6Next || u.position+1 < len(u.rows)) {
			enabled = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], enabled)
	}
	setText(u.rate, "")
	if len(u.rows) == 0 {
		u.preview()
		return
	}
	x := u.rows[u.position]
	if r, ok := personalRating(x.photo.digest); ok {
		setText(u.rate, strconv.Itoa(r.Score))
	}
	u.preview(x.photo.thumb)
}
func (u *taste6UI) action(id uintptr) error {
	if id == 2 {
		closeTaste6()
		return nil
	}
	if privateMode() || vaultLocked() || u.profile != taste5Name() {
		return nil
	}
	u.notice = ""
	p := taste6Options(tasteCurrent())
	switch id {
	case t6Model, t6Samples, t6Daily:
		u.tab(id)
		return nil
	case t6Profile:
		closeTaste6()
		return openTaste5("")
	case t6Adjust:
		for i, h := range u.weights {
			n, e := strconv.Atoi(editText(h))
			if e != nil {
				return fmt.Errorf("请填写 0–100 的整数权重")
			}
			p.Weights[i] = n
		}
		p.Configured = true
		if err := taste6Save(p); err != nil {
			return err
		}
		u.notice = "已更新综合评分权重，手动评分始终优先。"
		return nil
	case t6Learn:
		if err := taste6Train(); err != nil {
			return err
		}
		u.tab(t6Model)
		u.notice = "已完成本机训练。测试组不参与模型拟合。"
		return nil
	case t6Undo:
		if err := taste6Restore(); err != nil {
			return err
		}
		u.tab(t6Model)
		u.notice = "已切换训练版本，评分与样本保持不变。"
		return nil
	case t6Erase:
		if albumConfirm(u.h, "清除当前档案的 6.0 模型、备份和权重？保留个人评分、参考样本与原图。") && u == modelUI {
			if err := taste6Clear(); err != nil {
				return err
			}
			u.tab(t6Model)
		}
		return nil
	case t6Scope, t6Find:
		u.tab(t6Samples)
		return nil
	case t6Folder:
		folder, err := chooseFolder(u.h, "选择已入库的手选目录，会同时更新人像参考目录")
		if err != nil || folder == "" || u != modelUI {
			return err
		}
		if err = portraitFolder(folder); err != nil {
			return err
		}
		setSelection(u.scope, 0)
		setText(u.query, "")
		u.tab(t6Samples)
		return nil
	case t6Limit:
		p.Limit = 5 + selected(u.limit)
		if e := taste6Save(p); e != nil {
			return e
		}
		u.tab(t6Daily)
		return nil
	case t6Batch:
		if len(u.rows) > 0 && albumConfirm(u.h, fmt.Sprintf("将筛选结果中的 %d 张作为正向参考？排除甄选目录，已有评分优先。", len(u.rows))) && modelUI == u {
			if err := taste6Examples(u.rows, false); err != nil {
				return err
			}
			u.tab(t6Samples)
			u.notice = "已更新参考样本，请回到预测模型重新训练。"
		}
		return nil
	}
	if len(u.rows) == 0 {
		return nil
	}
	x := u.rows[u.position]
	if _, ok := labLookup(x.photo.path, x.photo.digest); !ok {
		u.tab(u.mode)
		return fmt.Errorf("当前图片已变化，请重新选择")
	}
	switch id {
	case t6Open:
		return viewPhoto(x.photo.path)
	case t6Previous:
		u.position = max(0, u.position-1)
	case t6Next:
		u.position = min(len(u.rows)-1, u.position+1)
	case t6Add, t6Remove:
		if err := taste6Examples([]taste6Example{x}, id == t6Remove); err != nil {
			return err
		}
		at := u.position
		u.tab(t6Samples)
		u.position = max(0, min(len(u.rows)-1, at))
		u.notice = "样本已更新。下次本机训练生效，原图保持不变。"
	case t6Apply, t6DailySave, t6Skip:
		if id != t6Skip {
			v, e := strconv.Atoi(editText(u.rate))
			if e != nil || v < 0 || v > 100 {
				return fmt.Errorf("请输入 0–100 的个人评分")
			}
			source, ok := ratingSource(x.photo.path)
			if !ok || source.Digest != x.photo.digest {
				return fmt.Errorf("评分来源已变化")
			}
			if err := savePhotoRating(x.photo.path, source, v, false); err != nil {
				return err
			}
			u.notice = "个人评分已保存，下一次本机训练会更新预测。"
		}
		if u.mode == t6Daily {
			if err := taste6DailyDone(x.photo.digest); err != nil {
				return err
			}
			u.rows = u.rows[1:]
		}
	}
	u.showItem()
	return nil
}
func (u *taste6UI) paint(dc uintptr) {
	var pane paneLayout
	if studio != nil {
		if p := studio.panel(adScoring); p != nil && p.h == u.h {
			pane = p.layout
		}
	}

	box(dc, pane.mapRect(rect{0, 0, 920, 572}), bg, bg, 0)
	if privateMode() || vaultLocked() {
		return
	}
	label(dc, pane.mapRect(rect{24, 11, 435, 62}), "个人审美 6.0  ·  "+u.profile, desk.title, ink, 0x8000)
	note := u.notice
	p := taste6Options(tasteCurrent())
	if u.mode == t6Model {
		box(dc, pane.mapRect(rect{24, 72, 896, 203}), white, studioLine, 14)
		label(dc, pane.mapRect(rect{43, 78, 871, 110}), "综合权重  ·  合计 100%，无可用人像特征时按其余项目折算", boldFont, ink, 0x8000)
		for i, name := range taste6Names {
			x := int32(49 + 142*i)
			label(dc, pane.mapRect(rect{x, 109, x + 128, 142}), name, smallFont, muted, 0)
		}
		box(dc, pane.mapRect(rect{24, 219, 896, 439}), white, studioLine, 14)
		if m := p.Current; m != nil {
			label(dc, pane.mapRect(rect{43, 232, 873, 270}), fmt.Sprintf("版本 %d    ·    %s    ·    训练 %d 张（参考 %d）    ·    独立留测 %d 张", m.Version, m.Date, m.Count, m.References, m.Validation.Count), boldFont, ink, 0x8000)
			old := "暂无可比较版本"
			if m.PriorVersion != 0 {
				old = fmt.Sprintf("版本 %d    %s", m.PriorVersion, m.Prior.report())
			}
			for i, row := range []string{"本版预测    " + m.Validation.report(), "原始 AI      " + m.Baseline.report(), "上次训练    " + old} {
				y := int32(277 + i*36)
				label(dc, pane.mapRect(rect{44, y, 877, y + 34}), row, font, teal, 0x8000)
			}
			label(dc, pane.mapRect(rect{43, 387, 882, 429}), "同一留测集比较。MAE 为平均绝对误差，目标 ≤10 分。未评估表示暂无独立评分。", smallFont, muted, 0x8000)
		} else {
			label(dc, pane.mapRect(rect{45, 236, 870, 288}), "用你自己打的分，预测下一张会不会喜欢", headingFont, ink, 0)
			label(dc, pane.mapRect(rect{45, 294, 871, 333}), fmt.Sprintf("已有 %d 张评分、%d 张参考。进入样本中心选择参考，或在每日学习中逐张评分。", len(tasteCurrent().Ratings), len(p.Samples)), font, teal, 0x8000)
			label(dc, pane.mapRect(rect{45, 343, 871, 380}), "约 20% 图片按摘要固定留测。训练至少需要 6 张有效样本和 2 张实评分。", smallFont, muted, 0)
			label(dc, pane.mapRect(rect{45, 379, 871, 417}), "仅使用本机已有画面标签、画质和构图数据，不读取人物身份。", smallFont, muted, 0)
		}
		if note == "" {
			note = "训练时自动保存上一版。置信分取决于样本数量、标签覆盖和留测误差，不代表概率。"
		}
	} else {
		if u.mode == t6Daily {
			done := 0
			if p.Day == taste6Date() {
				done = len(p.Done)
			}
			label(dc, pane.mapRect(rect{28, 76, 737, 118}), fmt.Sprintf("今日 %d / %d    ·    优先显示低置信、分歧大的未评分图片", done, p.Limit), boldFont, teal, 0x8000)
		}
		if len(u.rows) == 0 {
			msg := "暂无可用图片，请调整筛选条件或先完成图库分析"
			if u.mode == t6Daily {
				msg = "今日已完成或没有更多未评分图片，可回到预测模型训练"
			}
			label(dc, pane.mapRect(rect{30, 200, 890, 366}), msg, headingFont, ink, 1)
		} else {
			x := u.rows[u.position]
			u.picture(dc, x.photo.thumb, pane.mapRect(rect{29, 132, 504, 445}))
			box(dc, pane.mapRect(rect{521, 132, 897, 445}), white, studioLine, 14)
			label(dc, pane.mapRect(rect{542, 144, 875, 182}), filepath.Base(x.photo.path), boldFont, ink, 0x8000)
			label(dc, pane.mapRect(rect{542, 182, 875, 218}), strings.Join(x.tags, " · "), smallFont, muted, 0x8000)
			if u.mode == t6Samples {
				state := "未加入参考"
				if _, ok := p.Samples[x.photo.digest]; ok {
					state = "正向参考"
				}
				if _, ok := personalRating(x.photo.digest); ok {
					state = "手动评分优先"
				}
				if p.Excluded[x.photo.digest] {
					state = "已排除训练"
				}
				label(dc, pane.mapRect(rect{542, 221, 875, 254}), fmt.Sprintf("%d / %d   ·   %s", u.position+1, len(u.rows), state), font, teal, 0x8000)
				s := taste6Score(x.photo.digest, x.tags, x.marks, aiAffinity(x.tags))
				label(dc, pane.mapRect(rect{542, 258, 880, 291}), fmt.Sprintf("美感 %d    画质 %d    适配 %d", s.Quality, s.Technical, s.Fit), smallFont, ink, 0x8000)
				if s.Trained {
					label(dc, pane.mapRect(rect{542, 296, 884, 332}), taste6Reason(s), smallFont, teal, 0x8000)
				}
			} else {
				label(dc, pane.mapRect(rect{542, 245, 874, 290}), "根据第一印象打分，预测结果已隐藏。", font, teal, 0x8000)
			}
			label(dc, pane.mapRect(rect{544, 335, 881, 367}), "我的评分  0–100", smallFont, muted, 0)
		}
		if note == "" {
			note = "参考样本排除甄选目录。仅使用已分析的本地图片，低于 60 分不主动推荐。"
		}
	}
	label(dc, pane.mapRect(rect{29, 516, 891, 557}), note, smallFont, muted, 0x8000)
}
func taste6Proc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := modelUI; u != nil && u.h == h {
		switch msg {
		case wmDestroy:
			panelClosed(h)
			u.quit()
			modelUI = nil
			return 0
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case wmTimer:
			u.tick()
			return 0
		case 0x2b:
			return reviewButton(l, w == u.mode || w == t6Learn || w == t6DailySave)
		case wmCommand:
			if w>>16 == 0 || w>>16 == 1 && (w&0xffff == t6Scope || w&0xffff == t6Limit) {
				if err := u.action(w & 0xffff); err != nil && modelUI == u {
					u.notice = err.Error()
				}
				if modelUI == u {
					u.redraw()
				}
			}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
