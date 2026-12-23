package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"unsafe"
)

const (
	tasteClass  = "WFLocalComparison"
	tasteWidth  = 920
	tasteHeight = 645
	trainA      = 8250 + iota
	trainB
	trainBoth
	trainNeither
	trainSkip
	trainReset
	trainRefresh
	trainViewA
	trainViewB
	trainScope
	trainFocus
	trainUndo
	trainHistory85
	trainReveal85
	trainCompare85
	trainReport85
)

type reviewWindow struct {
	h       uintptr
	buttons map[uintptr]uintptr
	thumbs  *galleryThumbs
	notice  string
}

func (v *reviewWindow) start(h uintptr) {
	v.h = h
	v.buttons = map[uintptr]uintptr{}
	v.thumbs = newGalleryThumbs()
	setWindowIcons(h)
}
func (v *reviewWindow) quit() {
	if v.thumbs != nil {
		close(v.thumbs.stop)
		<-v.thumbs.done
		v.thumbs = nil
	}
	user.NewProc("KillTimer").Call(v.h, 1)
	v.h = 0
}
func (v *reviewWindow) button(id uintptr, name string, x, y, w, h int32) {
	v.buttons[id] = formControl(v.h, "BUTTON", tr(name), 0x1000b, x, y, w, h, id)
}
func (v *reviewWindow) preview(paths ...string) {
	if v.thumbs.update(paths) {
		user.NewProc("SetTimer").Call(v.h, 1, 65, 0)
	}
	v.redraw()
}
func (v *reviewWindow) redraw() { user.NewProc("InvalidateRect").Call(v.h, 0, 0) }
func (v *reviewWindow) tick() {
	if v.thumbs.changed() {
		v.redraw()
	}
	t := v.thumbs
	t.mu.Lock()
	quiet := t.loading == "" && len(t.queue) == 0 && !t.dirty
	t.mu.Unlock()
	if quiet {
		user.NewProc("KillTimer").Call(v.h, 1)
	}
}
func (v *reviewWindow) picture(dc uintptr, path string, b rect) {
	flowRound(dc, b, 12, func() {
		if im := v.thumbs.get(path); im != nil {
			drawGalleryImage(dc, im, b)
		} else {
			box(dc, b, 0x162c41, 0x162c41, 0)
			label(dc, b, "\ueb9f", desk.symbol, studioSoft, 1)
		}
	})
}
func reviewButton(l uintptr, primary bool) uintptr {
	d := *(**drawItem)(unsafe.Pointer(&l))
	drawReviewButton(*d, primary)
	return 1
}
func drawReviewButton(d drawItem, primary bool) {
	fill, edge, fg := uintptr(white), uintptr(studioLine), uintptr(ink)
	if primary {
		fill, edge, fg = 0x087968, 0x087968, white
		if darkUI {
			fill, edge, fg = studioTeal, studioTeal, studioNavy
		}
	}
	if d.State&0x210 == 0x10 {
		edge = teal
	}
	if d.State&1 != 0 {
		fill, fg = pale, teal
	}
	if d.State&4 != 0 {
		fill, edge, fg = bg, studioLine, muted
	}
	box(d.DC, d.Bounds, bg, bg, 0)
	box(d.DC, d.Bounds, fill, edge, 9)
	label(d.DC, d.Bounds, editText(d.Window), font, fg, 1|0x8000)
}
func reviewPaint(h uintptr, fn func(uintptr)) {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	fn(dc)
}

var tasteView *tasteUI
var tasteRegistered bool

type tasteUI struct {
	review pairReview85
	reviewWindow
	scope, focus uintptr
	photos       []tastePhoto
	pair         [2]tastePhoto
}

func tasteWindow() uintptr {
	if tasteView != nil {
		return tasteView.h
	}
	return 0
}
func closeTaste() {
	closeTaste6()
	closeTaste5()
	closeReport()
	closeTasteLab()
	closeDNA()
	if h := tasteWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openTaste() error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if tasteView != nil {
		displayForm(tasteView.h)
		return nil
	}
	if !tasteRegistered {
		if err := register(tasteClass, tasteProc, whiteBrush); err != nil {
			return err
		}
		tasteRegistered = true
	}
	h, err := centered(tasteClass, iqText("拾景 · 审美对练", "WallpaperFlow · Taste pairs"), tasteWidth, tasteHeight, 0x02c80000)
	if err != nil {
		return err
	}
	setupTaste(h)
	displayForm(h)
	return nil
}
func setupTaste(h uintptr) {
	u := &tasteUI{}
	tasteView = u
	u.start(h)
	themeFrame(h)
	u.review.combo = formCombo(h, 24, 552, 286, nil, trainHistory85)
	u.button(trainReveal85, iqText("显示评分", "Show scores"), 324, 546, 167, 40)
	u.button(trainCompare85, iqText("双图点评", "Photo critique"), 502, 546, 190, 40)
	u.button(trainReport85, iqText("审美画像", "Taste report"), 703, 546, 193, 40)
	u.button(trainA, "A  更喜欢左图", 24, 376, 318, 44)
	u.button(trainViewA, "看原图", 350, 376, 100, 44)
	u.button(trainB, "B  更喜欢右图", 470, 376, 318, 44)
	u.button(trainViewB, "看原图", 796, 376, 100, 44)
	u.button(trainBoth, "都喜欢", 24, 436, 214, 40)
	u.button(trainNeither, "都不喜欢", 248, 436, 214, 40)
	u.button(trainSkip, "跳过这组", 472, 436, 212, 40)
	u.button(trainRefresh, "更换候选", 694, 436, 202, 40)
	u.button(trainUndo, "撤销上次", 766, 496, 130, 37)
	u.button(trainReset, "重置训练", 766, 21, 130, 37)
	u.scope = formCombo(h, 472, 22, 155, []string{"综合训练", "人像专训", "每日 5 组"}, trainScope)
	axes := make([]string, len(focusNames))
	for i, name := range focusNames {
		axes[i] = tr(name)
	}
	u.focus = formCombo(h, 300, 22, 154, axes, trainFocus)
	u.photos = tasteCandidates()
	u.advance()
}
func (u *tasteUI) portrait() bool { return selected(u.scope) == 1 }
func (u *tasteUI) axis() int {
	return max(0, min(focusCount-1, selected(u.focus)))
}
func (u *tasteUI) training() tasteFile {
	f := tasteCurrent()
	if u.portrait() {
		f.Answers = f.Portraits
	} else if selected(u.scope) == 2 {
		f.Answers = dailySlice(f)
	}
	return f
}
func (u *tasteUI) advance() {
	u.trainingHistory()
	f := u.training()
	var undoable uintptr
	if len(f.Answers) > 0 {
		undoable = 1
	}
	user.NewProc("EnableWindow").Call(u.buttons[trainUndo], undoable)
	u.pair = activeCompareFocus(tasteNext(u.photos, f), u.photos, f, u.axis())
	if selected(u.scope) == 2 && len(f.Answers) >= 5 {
		u.pair = [2]tastePhoto{}
	}
	available := u.pair[0].digest != ""
	for _, id := range []uintptr{trainA, trainB, trainViewA, trainViewB, trainBoth, trainNeither, trainSkip, trainCompare85} {
		var on uintptr
		if available {
			on = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], on)
	}
	u.preview(u.pair[0].thumb, u.pair[1].thumb)
}
func (u *tasteUI) action(id uintptr) error {
	u.notice = ""
	switch id {
	case 2:
		closeTaste()
		return nil
	case trainHistory85:
		return u.showHistory()
	case trainReport85:
		return openReport()
	case trainCompare85:
		return compareTastePair85(u.pair)
	case trainReveal85:
		u.review.reveal = !u.review.reveal
		t := iqText("显示评分", "Show scores")
		if u.review.reveal {
			t = iqText("隐藏评分", "Hide scores")
		}
		setText(u.buttons[id], t)
		u.redraw()
		return nil
	case trainUndo:
		if u.review.snapshot != activeTaste.Load() || u.review.mode != selected(u.scope) {
			u.advance()
			return errLocalOnly
		}
		if err := undoLearning(selected(u.scope)); err != nil {
			return err
		}
	case trainFocus:
		// Keep the visible pair if the user chooses a reason after looking.
		u.photos = candidatesByFocus(u.portrait(), u.axis())
		if u.pair[0].digest != "" && validateTrainingFocus(u.pair, u.axis()) == nil {
			u.redraw()
			return nil
		}
		if u.pair[0].digest != "" && len(u.photos) >= 2 {
			u.notice = "已更换为该维度可比较的候选，请重新选择。"
		}
	case trainRefresh, trainScope:
		if id == trainScope {
			setSelection(u.focus, focusOverall)
		}
		u.photos = candidatesByFocus(u.portrait(), u.axis())
	case trainReset:
		if !albumConfirm(u.h, tr("重置双图训练进度？单张图片的反馈会保留。")) || tasteView != u {
			return nil
		}
		f := tasteCurrent()
		if u.portrait() {
			f.Portraits = nil
		} else if selected(u.scope) == 2 {
			f.Daily = nil
			f.DailyStart = 0
		} else {
			f.Answers = nil
		}
		f.Predictions[selected(u.scope)] = nil
		if err := tasteStore(f); err != nil {
			return err
		}
		u.photos = candidatesByFocus(u.portrait(), u.axis())
	case trainViewA, trainViewB:
		if !trainingEligible(u.pair[0], u.axis()) || !trainingEligible(u.pair[1], u.axis()) {
			return errLocalOnly
		}
		if path := u.pair[id-trainViewA].path; path != "" {
			return photoSequence([]string{u.pair[0].path, u.pair[1].path}, int(id-trainViewA)).open(catFullScreen(), u.thumbs)
		}
	case trainA, trainB, trainBoth, trainNeither, trainSkip:
		if u.review.snapshot != activeTaste.Load() || u.review.mode != selected(u.scope) {
			u.advance()
			return errors.New(iqText("审美档案已变更，请重新选择。", "Profile changed. Choose again."))
		}
		if u.review.at > 0 {
			if err := u.review.replace(u.pair, int(id-trainA)+1); err != nil {
				return err
			}
			u.notice = iqText("已修正这组反馈。", "Feedback corrected.")
		} else if selected(u.scope) == 2 {
			if err := dailyChooseFocus(u.pair, int(id-trainA)+1, u.axis()); err != nil {
				return err
			}
		} else if err := tasteChooseFocus(u.pair, int(id-trainA)+1, u.portrait(), u.axis()); err != nil {
			return err
		}
	default:
		return nil
	}
	if c := catalogLive.Load(); c != nil && activeTaste.Load() != u.review.snapshot {
		c.revision.Add(1)
		refreshScoreQueues()
	}
	u.advance()
	return nil
}
func (u *tasteUI) paint(dc uintptr) {
	box(dc, rect{0, 0, tasteWidth, tasteHeight}, bg, bg, 0)
	if privateMode() || !vaultGalleryAllowed() {
		return
	}
	f := u.training()
	n := len(f.Answers)
	limit := tasteRounds
	if selected(u.scope) == 2 {
		limit = 5
	}
	label(dc, rect{24, 11, 290, 54}, iqText("审美对练", "Taste pairs"), desk.title, ink, 0x8000)
	label(dc, rect{617, 16, 744, 62}, fmt.Sprintf("%02d   /   %02d", n, limit), boldFont, teal, 2)
	for i := range limit {
		step := int32(880 / limit)
		left := int32(24) + step*int32(i)
		c := uintptr(studioLine)
		if i < n {
			c = teal
			if f.Answers[i].Choice == tasteSkip {
				c = muted
			}
		}
		box(dc, rect{left, 74, left + step - 8, 80}, c, c, 3)
	}
	note := tr("自动保存每次选择。仅使用本机已分析的图片，个人偏好不会改变原始画质分。")
	if u.portrait() {
		note = tr("比较整张人像作品的风格、构图和氛围。选择只影响你的个人推荐。")
	}
	if u.pair[0].digest == "" {
		box(dc, rect{24, 99, 896, 360}, white, studioLine, 16)
		title := tr("先分析两张不同的图片")
		if u.portrait() {
			title = tr("请先分析至少两张人像")
		}
		note = tr("在 AI 工作台完成分析，再点击“更换候选”。")
		if u.axis() != 0 {
			title = tr("暂无可对比的样本")
			note = tr("需要两张该维度有区别的图片，请更换候选或切换维度。")
			if detailFocus(u.axis()) {
				note = tr("请先在「我的审美 DNA」授权精细比例学习，并分析两张不同的单人人像。")
			}
		}
		if n >= limit {
			title = tr("已完成 20 轮审美训练")
			if limit == 5 {
				title = "已完成今天的 5 组训练"
			}
			note = tr("已保存本地结果。打开 AI 工作台查看“猜你喜欢”。")
		}
		label(dc, rect{37, 162, 883, 221}, title, headingFont, ink, 1)
		label(dc, rect{37, 226, 883, 278}, note, font, teal, 1)
	} else {
		for i, p := range u.pair {
			if !trainingEligible(p, u.axis()) {
				continue
			}
			x := int32(24 + i*446)
			box(dc, rect{x, 99, x + 426, 362}, white, studioLine, 15)
			u.picture(dc, p.thumb, rect{x + 4, 103, x + 422, 325})
			box(dc, rect{x + 16, 117, x + 51, 149}, studioNavy, studioNavy, 10)
			label(dc, rect{x + 16, 117, x + 51, 149}, []string{"A", "B"}[i], boldFont, studioTeal, 1)
			caption := filepath.Base(p.path)
			if tagFocus(u.axis()) {
				caption = trainingCaption(p, u.axis())
			}
			label(dc, rect{x + 14, 325, x + 412, 360}, caption, smallFont, ink, 0x8000)
		}
	}
	u.paintEvidence(dc)
	if pred := f.Predictions[selected(u.scope)]; len(pred) > 0 {
		note = agreement(pred) + "    ·    仅统计明确二选一，平分不计"
	}
	if u.axis() != 0 {
		note = fmt.Sprintf(tr("只学习「%s」偏好"), tr(focusNames[u.axis()])) + "   ·   " + agreement(f.Predictions[selected(u.scope)])
	}
	if limit == 5 && n < limit {
		note = tr("优先比较模型难以取舍的图片") + "   ·   " + note
	}
	if u.notice != "" {
		note = u.notice
	}
	label(dc, rect{24, 493, 750, 537}, note, smallFont, muted, 0x8000)
}
func tasteProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := tasteView; u != nil && h == u.h {
		switch msg {
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case wmTimer:
			u.tick()
			return 0
		case 0x2b:
			return reviewButton(l, w == trainA || w == trainB)
		case wmCommand:
			if !privateMode() && vaultGalleryAllowed() && (w>>16 == 0 || (w&0xffff == trainHistory85 || w&0xffff == trainScope || w&0xffff == trainFocus) && w>>16 == 1) {
				if e := u.action(w & 0xffff); e != nil && tasteView == u {
					u.notice = localizedJobMessage(e.Error())
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			u.quit()
			tasteView = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
