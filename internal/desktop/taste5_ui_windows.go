package desktop

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	taste5Class = "WFPersonalRank"
	t5Profiles  = 15400 + iota
	t5Explain
	t5Report
	t5Blind
	t5Pick
	t5Switch
	t5New
	t5Create
	t5Delete
	t5Toggle
	t5Why
	t5Save
	t5Clear
	t5Item
)

type taste5UI struct {
	breakdown string
	reviewWindow
	img                     labImage
	explain                 bool
	selector, entry, reason uintptr
	names                   []string
	axes                    []int
	dims                    []taste4Dimension
	picks                   []taste5Pick
	result                  <-chan []taste5Pick
	cancel                  context.CancelFunc
	score, reasonLine       string
}

var rankUI *taste5UI
var rankRegistered bool

func taste5Window() uintptr {
	if rankUI != nil {
		return rankUI.h
	}
	return 0
}
func closeTaste5() {
	if rankUI != nil {
		user.NewProc("DestroyWindow").Call(rankUI.h)
	}
}
func openTaste5(path string) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	var img labImage
	if path != "" {
		var ok bool
		if img, ok = labLookup(path, ""); !ok {
			return fmt.Errorf("图片尚未入库或暂不可用")
		}
	}
	closeTaste5()
	if !rankRegistered {
		if e := register(taste5Class, taste5Proc, whiteBrush); e != nil {
			return e
		}
		rankRegistered = true
	}
	owner := uintptr(0)
	if path != "" {
		owner = catViewer.window
	}
	h, e := createCentered(0, taste5Class, "拾景 · 个人审美 6.0", 916, 576, 0x02c80000, owner)
	if e != nil {
		return e
	}
	setupTaste5(h, img)
	displayForm(h)
	taste5Raise(h, owner)
	return nil
}
func taste5Raise(h, owner uintptr) {
	if owner != 0 && h != 0 {
		anchor := windowBounds(owner)
		r := windowBounds(h)
		pos := popupTarget{anchor, anchor}.place(r.Right-r.Left, r.Bottom-r.Top)
		user.NewProc("SetWindowPos").Call(h, ^uintptr(0), uintptr(pos.Left), uintptr(pos.Top), 0, 0, swpNoSize)
	}
}
func setupTaste5(h uintptr, img labImage) {
	u := &taste5UI{img: img}
	rankUI = u
	u.start(h)
	u.button(t5Profiles, "审美档案", 388, 18, 118, 36)
	u.button(t5Explain, "推荐解释", 514, 18, 118, 36)
	u.button(t5Report, "审美报告", 640, 18, 118, 36)
	u.button(t5Blind, "独立盲测", 766, 18, 126, 36)
	u.selector = formCombo(h, 40, 124, 220, nil, t5Pick)
	u.button(t5Switch, "切换", 270, 121, 90, 36)
	u.button(t5Delete, "删除", 370, 121, 90, 36)
	u.entry = formControl(h, "EDIT", "", 0x00810080, 503, 124, 230, 32, t5New)
	send(u.entry, 0xc5, 18, 0)
	u.button(t5Create, "新建并切换", 744, 121, 133, 36)
	u.button(t5Toggle, "", 699, 245, 166, 36)
	u.reason = formCombo(h, 28, 318, 208, nil, t5Why)
	u.button(t5Save, "保存原因", 246, 316, 114, 36)
	u.button(t5Clear, "清除", 370, 316, 88, 36)
	for i := range 4 {
		u.button(t5Item+uintptr(i), "查看相似图", 27+int32(i)*219, 493, 205, 33)
	}
	deskShow(u.buttons[t5Explain], img.digest != "")
	u.sync(img.digest != "")
}
func (u *taste5UI) stop() {
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
	user.NewProc("KillTimer").Call(u.h, 15)
	u.result = nil
	u.picks = nil
}
func (u *taste5UI) sync(explain bool) {
	u.stop()
	u.explain = explain && u.img.digest != ""
	u.names = taste5Names()
	setRawChoices(u.selector, u.names)
	setSelection(u.selector, 0)
	for _, id := range []uintptr{t5Switch, t5Create, t5Delete, t5Toggle} {
		deskShow(u.buttons[id], !u.explain)
	}
	deskShow(u.entry, !u.explain)
	deskShow(u.selector, !u.explain)
	deskShow(u.reason, u.explain)
	deskShow(u.buttons[t5Save], u.explain)
	deskShow(u.buttons[t5Clear], u.explain)
	for i := range 4 {
		deskShow(u.buttons[t5Item+uintptr(i)], false)
	}
	if !u.explain {
		title := "仅使用长期偏好"
		if tasteCurrent().Stable {
			title = "启用近期纠偏"
		}
		setText(u.buttons[t5Toggle], title)
		u.preview()
		return
	}
	u.details()
	u.preview(u.img.thumb)
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	ch := make(chan []taste5Pick, 1)
	u.result = ch
	img := u.img
	go func() { ch <- taste5Similar(ctx, img) }()
	user.NewProc("SetTimer").Call(u.h, 15, 80, 0)
}
func (u *taste5UI) details() {
	img := u.img
	u.dims = taste4Dimensions(img.digest, img.tags)
	u.axes = []int{taste5LocalOnly}
	labels := []string{"仅此图，不泛化"}
	for i, dim := range u.dims {
		focus := i + 1
		if len(dim.Tags) > 0 || detailFocus(focus) && meshEligible(img.digest, focus) {
			u.axes = append(u.axes, focus)
			labels = append(labels, "不喜欢 · "+dim.Name)
		}
	}
	setRawChoices(u.reason, labels)
	setSelection(u.reason, max(0, slices.Index(u.axes, tasteCurrent().Reasons[img.digest])))
	raw, ok := ratingSource(img.path)
	u.score = "等待分析"
	if ok {
		kind := "AI"
		if !raw.AI {
			kind = "画质"
		}
		u.score = fmt.Sprintf("%s 原分 %d", kind, raw.Original)
		if r, rated := personalRating(img.digest); rated {
			u.score += fmt.Sprintf("    我的 %d    差值 %+d", r.Score, r.Score-r.Original)
		}
	}
	if skipRecommendation(img.digest) {
		u.score += "   ·   不主动推荐"
	}
	base := aiInterest(img.tags, aiProfile())
	interest := tasteInterest(tasteFor(img.tags), nil, img.digest, base)
	adjust, why := dnaAdjustment(img.digest, img.tags)
	split, _ := feedbackAdjustment(img.digest, img.tags)
	if why == "" {
		why = "尚无明显倾向"
	}
	u.reasonLine = fmt.Sprintf("偏好 %d  ·  分项 %+d（含近期 %+d）  ·  %s", interest, adjust+split, taste5Recent(img.tags), why)
	if _, rated := personalRating(img.digest); rated {
		u.reasonLine = fmt.Sprintf("采用个人评分  ·  相似图分项 %+d  ·  %s", adjust+split, why)
	}
	u.breakdown = ""
	if img.marks != nil {
		s := taste6Score(img.digest, img.tags, *img.marks, dnaMatch(img.digest, img.tags, interest))
		person := "—"
		if s.HasPortrait {
			person = fmt.Sprint(s.Portrait)
		}
		if s.Trained {
			u.reasonLine = taste6Reason(s)
		}
		u.breakdown = fmt.Sprintf("综合 %d    ·    个人 %d    ·    人像风格 %s    ·    美感 %d    ·    技术 %d    ·    适配 %d", s.Total, s.Personal, person, s.Quality, s.Technical, s.Fit)
	}
}
func (u *taste5UI) poll() {
	select {
	case items := <-u.result:
		u.stop()
		if privateMode() || vaultLocked() {
			return
		}
		paths := []string{u.img.thumb}
		for _, p := range items {
			if _, ok := labLookup(p.img.path, p.img.digest); !ok || skipRecommendation(p.img.digest) {
				continue
			}
			u.picks = append(u.picks, p)
			paths = append(paths, p.img.thumb)
			deskShow(u.buttons[t5Item+uintptr(len(u.picks)-1)], true)
		}
		u.preview(paths...)
	default:
	}
}
func (u *taste5UI) action(id uintptr) error {
	if id == 2 {
		closeTaste5()
		return nil
	}
	if privateMode() || vaultLocked() {
		return nil
	}
	u.notice = ""
	switch id {
	case t5Profiles, t5Explain:
		u.sync(id == t5Explain)
	case t5Report:
		closeTaste5()
		if e := openReport(); e != nil {
			return e
		}
		taste5Raise(reportWindow(), catViewer.window)
		return nil
	case t5Blind:
		closeTaste5()
		if err := openTasteLab(); err != nil {
			return err
		}
		if lab != nil {
			lab.switchMode(labBlind)
			taste5Raise(lab.h, catViewer.window)
		}
		return nil
	case t5Create, t5Switch, t5Delete:
		n := selected(u.selector)
		if n < 0 || n >= len(u.names) {
			return nil
		}
		name := u.names[n]
		if id == t5Create {
			name = editText(u.entry)
		}
		if id == t5Delete {
			if n == 0 {
				return fmt.Errorf("请先切换到另一套档案")
			}
			if !albumConfirm(u.h, "删除「"+name+"」的评分、反馈和训练记录？原图不受影响。") || rankUI != u {
				return nil
			}
			if e := taste5Delete(name); e != nil {
				return e
			}
		} else if e := taste5Change(name, id == t5Create); e != nil {
			return e
		}
		setText(u.entry, "")
		u.sync(false)
	case t5Toggle:
		f := tasteCurrent()
		f.Stable = !f.Stable
		if e := tasteStoreProfile(f, false); e != nil {
			return e
		}
		taste5Refresh()
		u.sync(false)
	case t5Save, t5Clear:
		i := selected(u.reason)
		if i < 0 || i >= len(u.axes) {
			return nil
		}
		focus := u.axes[i]
		if id == t5Clear {
			focus = 0
		}
		if err := taste5Reason(u.img, focus); err != nil {
			return err
		}
		u.notice = "已更新这张图片的反馈，原始评分保持不变。"
		u.sync(true)
	default:
		if id >= t5Item && id < t5Item+uintptr(len(u.picks)) {
			var paths []string
			for _, p := range u.picks {
				if _, ok := labLookup(p.img.path, p.img.digest); !ok || skipRecommendation(p.img.digest) {
					return fmt.Errorf("候选有变化，请重新打开")
				}
				paths = append(paths, p.img.path)
			}
			bounds := catFullScreen()
			if catViewer.window != 0 {
				bounds = windowBounds(catViewer.window)
			}
			closeTaste5()
			return photoSequence(paths, int(id-t5Item)).open(bounds, nil)
		}
	}
	return nil
}
func (u *taste5UI) paint(dc uintptr) {
	box(dc, rect{0, 0, 916, 576}, bg, bg, 0)
	if privateMode() || vaultLocked() || vaultHidden(u.img.path) {
		return
	}
	label(dc, rect{24, 10, 376, 62}, "个人审美 6.0   ·   "+taste5Name(), desk.title, ink, 0x8000)
	if u.explain {
		u.paintExplanation(dc)
		if u.notice == "" {
			label(dc, rect{26, 533, 890, 567}, u.breakdown, smallFont, teal, 0x8000)
		}
	} else {
		u.paintProfile(dc)
	}
	if u.notice != "" {
		label(dc, rect{26, 533, 890, 567}, u.notice, smallFont, teal, 0x8000)
	}
}
func (u *taste5UI) paintProfile(dc uintptr) {
	f := tasteCurrent()
	audit := auditSummary(f, time.Now())
	var m taste5Memory
	if model := activeTaste.Load(); model != nil {
		m = model.memory
	}
	for _, bounds := range []rect{{24, 72, 892, 181}, {24, 196, 892, 325}, {24, 340, 892, 523}} {
		box(dc, bounds, white, studioLine, 16)
	}
	label(dc, rect{40, 80, 480, 117}, "切换审美档案", boldFont, ink, 0)
	label(dc, rect{503, 80, 870, 117}, "新档案名称", boldFont, ink, 0)
	title := "长期记忆 + 近期纠偏"
	if f.Stable {
		title = "仅使用长期记忆"
	}
	label(dc, rect{43, 206, 867, 244}, title, boldFont, ink, 0)
	label(dc, rect{43, 245, 685, 281}, fmt.Sprintf("评分 %d 张  ·  分项反馈 %d 张  ·  近期样本 %d 张  ·  分差 ≥15 有 %d 张", len(f.Ratings), len(f.Reasons), m.samples, m.corrections), font, teal, 0x8000)
	label(dc, rect{43, 282, 865, 320}, "按最近 24 张有标签的评分微调，至少两次同标签反馈才影响推荐。低于 60 分不主动推荐。", smallFont, muted, 0x8000)
	label(dc, rect{43, 345, 864, 375}, "近 30 天   ·   精选按实际分档，盲测按有效二选一，同组仅统计两模型均有分差的回答", boldFont, ink, 0x8000)
	hits := []int{audit.At80, audit.At90, audit.Below60, audit.LowAgain, audit.SimilarAgain, audit.Correct, audit.BaseHits, audit.ModelHits}
	totals := []int{audit.Graded, audit.Graded, audit.Graded, audit.Graded, audit.Graded, audit.Decisive, audit.Paired, audit.Paired}
	for i, name := range []string{"精选 ≥80", "精选 ≥90", "精选低于 60", "低分复现", "近似重复", "盲测一致率", "同组 · 原始 AI", "同组 · 个人审美"} {
		x, y := int32(44+210*(i%4)), int32(379+67*(i/4))
		label(dc, rect{x, y, x + 203, y + 27}, name, smallFont, muted, 0)
		label(dc, rect{x, y + 27, x + 203, y + 60}, auditRate(hits[i], totals[i]), boldFont, teal, 0x8000)
	}
	if u.notice == "" {
		label(dc, rect{26, 533, 890, 567}, "各档案的评分、训练、评测独立。共用图库、手选参考和精细分析授权。", smallFont, muted, 0x8000)
	}
}
func (u *taste5UI) paintExplanation(dc uintptr) {
	u.picture(dc, u.img.thumb, rect{27, 72, 460, 229})
	label(dc, rect{28, 232, 466, 262}, u.score, boldFont, ink, 0x8000)
	label(dc, rect{28, 263, 463, 285}, u.reasonLine, smallFont, teal, 0x8000)
	label(dc, rect{28, 286, 464, 313}, "可选负反馈  ·  指定不喜欢的部分，避免整张图被当作负样本", smallFont, muted, 0x8000)
	box(dc, rect{480, 71, 892, 353}, white, studioLine, 15)
	label(dc, rect{498, 78, 880, 110}, "偏好匹配   ·   50 中性，— 暂无可用证据", boldFont, ink, 0x8000)
	for i, d := range u.dims {
		x := int32(500 + 196*(i/8))
		y := int32(113 + 29*(i%8))
		name := d.Name
		if len(d.Tags) > 0 {
			name += " · " + strings.Join(d.Tags, "/")
		}
		label(dc, rect{x, y, x + 139, y + 26}, name, smallFont, muted, 0x8000)
		value := "—"
		if d.Score != 50 || d.Evidence > 0 && (len(d.Tags) > 0 || detailFocus(i+1)) {
			value = fmt.Sprint(d.Score)
		}
		label(dc, rect{x + 141, y, x + 177, y + 26}, value, boldFont, teal, 2)
	}
	title := "相似推荐"
	if u.result != nil {
		title += "   ·   正在本机查找…"
	} else if len(u.picks) == 0 {
		title += "   ·   暂无可用图片"
	}
	label(dc, rect{27, 359, 884, 392}, title, boldFont, ink, 0)
	for i, p := range u.picks {
		x := int32(27 + 219*i)
		u.picture(dc, p.img.thumb, rect{x, 395, x + 205, 487})
	}
}
func taste5Proc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := rankUI; u != nil && u.h == h {
		switch msg {
		case wmDestroy:
			u.stop()
			u.quit()
			rankUI = nil
			return 0
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case wmTimer:
			if w == 15 {
				u.poll()
			} else {
				u.tick()
			}
			return 0
		case 0x2b:
			return reviewButton(l, w == t5Save || w == t5Create || w == t5Explain && u.explain || w == t5Profiles && !u.explain)
		case wmCommand:
			if w>>16 == 0 {
				if e := u.action(w & 0xffff); e != nil && u == rankUI {
					u.notice = e.Error()
					u.redraw()
				}
			}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
