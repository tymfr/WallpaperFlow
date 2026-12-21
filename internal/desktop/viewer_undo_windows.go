package desktop

// One undo record belongs to the current viewing session, not the picture
// currently visible. Never overwrite a newer correction from another editor.
type viewerUndo struct {
	path           string
	before, after  photoRating
	existed, saved bool
}

func (v *viewerRating) undo(h uintptr) {
	if catViewer.sequence.lastPick != nil {
		if err := undoPick(h); err != nil {
			quickNotice(h, err.Error())
		}
		return
	}
	u := catViewer.sequence.undo
	if u == nil || privateMode() || vaultLocked() || vaultHidden(u.path) {
		return
	}
	v.reveal(h)
	defer v.redraw(h)
	if v.changed() {
		v.notice = tr("未保存 · 按回车或点击保存评分")
		return
	}
	if current, ok := personalRating(u.before.Digest); ok != u.saved || current != u.after {
		v.notice = tr("评分已变化，无法撤销")
		return
	}
	if err := savePhotoRating(u.path, u.before, u.before.Score, !u.existed); err != nil {
		v.notice = err.Error()
		return
	}
	if v.source.Digest == u.before.Digest {
		v.source = u.before
		v.value = u.before.Score
		v.edited = true
		v.digits = 0
	}
	catViewer.sequence.undo = nil
	v.notice = tr("已撤销上次评分")
}

func (v *viewerRating) undoButton() rect {
	if catViewer.sequence.undo == nil && catViewer.sequence.lastPick == nil {
		return rect{}
	}
	r := v.layout().body
	if r.Top < 180 {
		return rect{}
	}
	return rect{r.Right - 176, r.Top - 46, r.Right, r.Top - 8}
}

func init() {
	for zh, en := range map[string]string{
		"评分已变化，无法撤销":                        "Rating changed. Cannot undo.",
		"已撤销上次评分":                           "Last rating undone",
		"撤销评分 · Ctrl+Z":                     "Undo · Ctrl+Z",
		"评分 %d 尚未保存。放弃修改并切换图片吗？":            "Rating %d is not saved. Discard and switch photos?",
		"此图片不可用，请返回列表刷新":                    "Unavailable. Refresh the list.",
		"数字评分 · ↑↓ 微调 · 回车保存 · B 反馈 · H 隐藏": "Type · ↑↓ adjust · Enter save · B feedback · H hide",
	} {
		english[zh] = en
	}
}
