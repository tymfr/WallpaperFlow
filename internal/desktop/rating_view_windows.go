package desktop

import (
	"fmt"
	"time"
)

const ratingTimer = 9703

type viewerRating struct {
	caption                        viewerCaption
	path                           string
	source                         photoRating
	ready, hidden, sliding, edited bool
	value                          int
	digits                         int
	typed                          time.Time
	notice                         string
}

type ratingLayout struct{ body, track, save, reset, exit, fit rect }

func ratingRects(w, h int32) ratingLayout {
	width := min(int32(648), w-24)
	x, y := (w-width)/2, h-142
	if width < 350 || y < 50 {
		return ratingLayout{}
	}
	r := ratingLayout{body: rect{x, y, x + width, y + 116}, exit: rect{w - 66, 20, w - 22, 64}}
	r.fit = rect{w - 204, 20, w - 76, 64}
	r.save = rect{r.body.Right - 114, y + 14, r.body.Right - 14, y + 54}
	r.reset = rect{r.save.Left - 106, y + 14, r.save.Left - 6, y + 54}
	r.track = rect{x + 26, y + 62, x + width - 26, y + 88}
	return r
}
func (v *viewerRating) layout() ratingLayout {
	return ratingRects(catViewer.canvas.w, catViewer.canvas.h)
}
func (v *viewerRating) changed() bool { return v.ready && v.value != v.source.Score }
func (v *viewerRating) redraw(h uintptr) {
	user.NewProc("InvalidateRect").Call(h, 0, 0)
}
func (v *viewerRating) reveal(h uintptr) {
	if v.hidden {
		v.hidden = false
		v.redraw(h)
	}
	user.NewProc("SetTimer").Call(h, ratingTimer, 2700, 0)
}
func (v *viewerRating) start(path string) {
	*v = viewerRating{path: path}
	if catViewer.sequence.review != nil {
		return
	}
	v.source, v.ready = ratingSource(path)
	// Studio can include visual similarity in the score. Retain the number
	// the user actually opened, without replacing a previous correction.
	if u := studio; v.ready && u != nil && u.pick >= 0 && u.pick < len(u.cards) {
		card := u.cards[u.pick]
		if !card.Rated && card.Item.Path == path && v.source.AI {
			if _, saved := personalRating(v.source.Digest); !saved {
				if item, ok := catalogLookup(path); ok && item.Thumb == card.Item.Thumb {
					v.source.Score, v.source.Original = card.Score, card.Score
				}
			}
		}
	}
	if c, ok := catViewer.sequence.studio[path]; ok && v.ready && v.source.AI && c.digest == v.source.Digest {
		if _, saved := personalRating(v.source.Digest); !saved {
			v.source.Score, v.source.Original = c.score, c.score
		}
	}
	v.value = v.source.Score
}
func (v *viewerRating) save(h uintptr, reset bool) {
	if !v.ready {
		return
	}
	before, exists := personalRating(v.source.Digest)
	if !exists {
		before = v.source
		before.Score = before.Original
	}
	if reset && !exists {
		v.value = v.source.Score
		v.notice = ""
	} else if !reset && exists && !v.changed() {
		v.notice = tr("评分已保存")
	} else if err := savePhotoRating(v.path, v.source, v.value, reset); err != nil {
		v.notice = err.Error()
	} else {
		after, saved := personalRating(v.source.Digest)
		catViewer.sequence.lastPick = nil
		catViewer.sequence.undo = &viewerUndo{v.path, before, after, exists, saved}
		v.edited = true
		if reset {
			v.value = v.source.Original
			v.notice = tr("已恢复原分")
		} else if v.value < recommendMinRating {
			v.notice = tr("个人评分低于 60 分，已退出主动推荐")
		} else {
			v.notice = tr("已保存，后续推荐会参考你的评分")
			if v.value != v.source.Original {
				v.notice = tr("评分已保存 · 按 E 可补充原因")
			}
		}
		v.source.Score = v.value
	}
	v.digits = 0
	v.reveal(h)
	v.redraw(h)
}
func (v *viewerRating) set(h uintptr, score int) {
	v.value = min(100, max(0, score))
	v.notice = ""
	v.redraw(h)
}
func (v *viewerRating) drag(h uintptr, x int32) {
	b := v.layout().track
	span := max(1, b.Right-b.Left)
	v.set(h, int((min(span, max(0, x-b.Left))*100+span/2)/span))
}
func (v *viewerRating) event(h uintptr, msg uint32, w uintptr, p point) bool {
	r := v.layout()
	switch msg {
	case wmTimer:
		if w != ratingTimer {
			return false
		}
		user.NewProc("KillTimer").Call(h, ratingTimer)
		if !v.changed() && !v.sliding {
			v.hidden = true
			v.redraw(h)
		}
		return true
	case 0x200:
		if catViewer.dragging {
			return false
		}
		v.reveal(h)
		if v.sliding {
			v.drag(h, p.X)
			return true
		}
	case 0x201, 0x203:
		if v.hidden {
			v.reveal(h)
			return false
		}
		v.reveal(h)
		if catViewer.sequence.focus {
			return false
		}
		if catViewer.sequence.click(h, p) {
			return true
		}
		if v.undoButton().contains(p) {
			v.undo(h)
			return true
		}
		if r.exit.contains(p) {
			requestViewerExit(h)
			return true
		}
		if r.fit.contains(p) {
			viewerToggleFit()
			v.redraw(h)
			return true
		}
		if catViewer.frame.click(p) {
			v.redraw(h)
			return true
		}
		if !r.body.contains(p) || (!v.ready && p.Y < r.body.Bottom-48) {
			return false
		}
		if !v.ready {
			return true
		}
		v.digits = 0
		switch {
		case r.save.contains(p):
			v.save(h, false)
		case r.body.Right-r.body.Left >= 490 && r.reset.contains(p):
			v.save(h, true)
		case r.track.contains(p):
			v.sliding = true
			user.NewProc("SetCapture").Call(h)
			v.drag(h, p.X)
		}
		return true
	case 0x202:
		if v.sliding {
			v.drag(h, p.X)
			v.sliding = false
			user.NewProc("ReleaseCapture").Call()
			v.reveal(h)
			return true
		}
	case 0x215:
		v.sliding = false
	case 0x100:
		if len(catViewer.sequence.paths) > 1 && (w == 0x25 || w == 0x27 || w == 0x21 || w == 0x22) {
			direction := 1
			if w == 0x25 || w == 0x21 {
				direction = -1
			}
			moveViewer(h, direction)
			return true
		}
		if w == 'Z' {
			if state, _, _ := user.NewProc("GetKeyState").Call(0x11); state&0x8000 != 0 {
				v.undo(h)
				return true
			}
		}
		if w == 27 || w == 32 {
			return false
		}
		if w == 'B' && v.ready && !privateMode() {
			before := v.path
			if level, ok := feedbackMenu(h); ok && v.path == before && catViewer.window == h && !privateMode() {
				if e := recordFeedback(v.path, level); e != nil {
					v.notice = e.Error()
				} else {
					v.notice = "已保存偏好反馈"
					v.edited = true
				}
			}
			v.reveal(h)
			v.redraw(h)
			return true
		}
		if w == 'F' {
			viewerToggleFit()
			v.reveal(h)
			v.redraw(h)
			return true
		}
		if (w == 'S' || w == 'D') && catViewer.frame.length > 0 {
			catViewer.frame.save(w == 'D')
			v.reveal(h)
			v.redraw(h)
			return true
		}
		if w == 'H' {
			v.hidden = !v.hidden
			v.redraw(h)
			return true
		}
		if !v.ready {
			return false
		}
		v.reveal(h)
		if w >= 0x60 && w <= 0x69 {
			w = w - 0x60 + '0'
		}
		if w >= '0' && w <= '9' {
			n := int(w - '0')
			if v.digits > 0 && v.digits < 3 && time.Since(v.typed) < 2*time.Second {
				n += v.value * 10
			} else {
				v.digits = 0
			}
			v.typed = time.Now()
			v.digits++
			v.set(h, n)
			return true
		}
		v.digits = 0
		switch w {
		case 13:
			v.save(h, false)
		case 'R':
			v.save(h, true)
		case 0x25, 0x28, 0xbd, 0x6d:
			v.set(h, v.value-1)
		case 0x26, 0x27, 0xbb, 0x6b:
			v.set(h, v.value+1)
		case 8:
			v.set(h, v.value/10)
		case 0x24:
			v.set(h, 0)
		case 0x23:
			v.set(h, 100)
		default:
			return false
		}
		return true
	}
	return false
}
func (v *viewerRating) paint(dc uintptr) {
	if v.hidden || privateMode() || vaultLocked() || v.path == "" {
		return
	}
	r := v.layout()
	if r.body.Right == 0 {
		return
	}
	if v.paintFocus(dc) {
		return
	}
	const bgc = 0x101d2c
	const edge = 0x35465b
	const accent = 0x77ebd4
	const bright = 0xf2f7fc
	const dim = 0xb1c4d8
	box(dc, r.fit, bgc, edge, 22)
	fit := tr("铺满屏幕")
	if catViewer.canvas.zoom > 1.0001 {
		fit = tr("完整显示")
	}
	label(dc, r.fit, fit+"  ·  F", smallFont, bright, 1)
	box(dc, r.exit, bgc, edge, 22)
	label(dc, r.exit, "×", headingFont, bright, 1)
	catViewer.frame.paint(dc)
	catViewer.sequence.paint(dc)
	drawViewerTools(dc)
	if u := v.undoButton(); u.Right > 0 {
		box(dc, u, bgc, edge, 19)
		caption := tr("撤销评分 · Ctrl+Z")
		if catViewer.sequence.lastPick != nil {
			caption = iqText("撤销快选 · Ctrl+Z", "Undo pick · Ctrl+Z")
		}
		label(dc, u, caption, smallFont, accent, 1)
	}
	b := r.body
	if !v.ready {
		b.Top = b.Bottom - 48
		box(dc, b, bgc, edge, 22)
		info := v.notice
		if info == "" {
			info = tr("暂无可评分的图库记录") + "    ·    Esc " + tr("返回")
		}
		label(dc, b, info, smallFont, dim, 1)
		return
	}
	box(dc, b, bgc, edge, 22)
	x, y := b.Left, b.Top
	full := b.Right-x >= 490
	base := journalScore(v.source.Original, v.source.AI)
	right := r.reset.Left
	if !full {
		right = r.save.Left
	}
	label(dc, rect{x + 20, y + 12, x + 112, y + 56}, base, boldFont, dim, 0)
	if full {
		label(dc, rect{x + 115, y + 12, x + 196, y + 56}, tr("我的评分"), font, bright, 0)
		label(dc, rect{x + 200, y + 9, right, y + 57}, fmt.Sprint(v.value), headingFont, accent, 0)
		label(dc, r.reset, tr("恢复原分"), smallFont, dim, 1)
	} else {
		label(dc, rect{x + 112, y + 10, right, y + 56}, fmt.Sprint(v.value), boldFont, accent, 0)
	}
	box(dc, r.save, accent, accent, 18)
	label(dc, r.save, tr("保存评分"), boldFont, 0x09211f, 1)
	track := r.track
	mid := (track.Top + track.Bottom) / 2
	pos := track.Left + (track.Right-track.Left)*int32(v.value)/100
	box(dc, rect{track.Left, mid - 2, track.Right, mid + 3}, edge, edge, 3)
	if pos > track.Left {
		box(dc, rect{track.Left, mid - 2, pos, mid + 3}, accent, accent, 3)
	}
	box(dc, rect{pos - 8, mid - 8, pos + 9, mid + 9}, bright, accent, 9)
	info := v.notice
	if info == "" {
		info = tr("数字评分 · ↑↓ 微调 · 回车保存 · B 反馈 · H 隐藏")
		if catViewer.sequence.quick {
			info = quickHint()
		}
		if v.changed() {
			info = tr("未保存 · 按回车或点击保存评分")
		}
	}
	label(dc, rect{x + 18, y + 85, x + 62, y + 109}, "0", smallFont, dim, 1)
	label(dc, rect{x + 60, y + 85, b.Right - 60, y + 109}, info, smallFont, dim, 1|0x8000)
	label(dc, rect{b.Right - 60, y + 85, b.Right - 12, y + 109}, "100", smallFont, dim, 1)
}

func init() {
	for zh, en := range map[string]string{
		"铺满屏幕": "Fill", "我的评分": "My score", "保存评分": "Save", "恢复原分": "Reset", "评分已保存": "Saved", "已恢复原分": "Original restored",
		"已保存，后续推荐会参考你的评分":                             "Saved for future recommendations",
		"拖动或键入评分  ·  回车保存  ·  B 偏好反馈  ·  H 隐藏":        "Drag or type   ·   Enter to save   ·   B feedback   ·   H to hide",
		"未保存 · 按回车或点击保存评分":                            "Unsaved   ·   Press Enter or click Save",
		"评分 %d 尚未保存。放弃修改并退出吗？\n选择“否”返回，按回车或点击“保存评分”。": "Rating %d has not been saved. Discard and exit?\nChoose No to return, then press Enter or click Save.",
		"个人评分低于 60 分，已退出主动推荐":                         "Your rating is below 60. Removed from recommendations.",
		"评分已更新，返回后重新排序":                               "Rating updated. Results will refresh when you return.",
		"我的评分 %d  ·  原 AI %d":                         "My score %d  ·  Original AI %d",
		"暂时无法评分":                                      "Rating unavailable", "暂无可评分的图库记录": "No indexed photo available for rating",
		"图片已变化，请重新打开": "Photo changed. Open it again.", "保存失败，请重试": "Could not save. Try again.",
		"我  %d": "Me  %d",
	} {
		english[zh] = en
	}
}
