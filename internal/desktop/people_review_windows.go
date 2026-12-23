package desktop

import (
	"fmt"
	"slices"
	"strings"
	"unsafe"
)

const pendingPeople = "\x00"

func personPending(m personMember, query string) bool {
	return (m.Suggest != "" || m.Source == "姓名冲突") && (query == "" || strings.Contains(strings.ToLower(m.Name+" "+m.Suggest+" "+m.Hint), query))
}

// Adjacent photos must show the winning reference face, not an
// arbitrary cover from the proposed album.
func (u *peopleUI) reference(m personMember) (int, bool) {
	name := m.Suggest
	if u.reviewAssigned(m) {
		name = m.Name
	}
	if name == "" {
		return 0, false
	}
	j := m.evidence.reference
	if j >= 0 && j < len(u.entries) && u.entries[j].Name == name && personVisible(u.entries[j]) {
		return j, true
	}
	return 0, false
}

func (u *peopleUI) searchAlbums(focus string) {
	u.cancelSearch()
	u.query = strings.ToLower(strings.TrimSpace(editText(u.search)))
	u.albums = nil
	for name := range u.counts {
		if strings.Contains(strings.ToLower(peopleTitle95(name)), u.query) {
			u.albums = append(u.albums, name)
		}
	}
	slices.SortFunc(u.albums, func(a, b string) int {
		if ca, cb := people.settings95.Cards[a], people.settings95.Cards[b]; ca.Pinned != cb.Pinned {
			if ca.Pinned {
				return -1
			}
			return 1
		}
		aa, bb := strings.HasPrefix(a, "未命名 · "), strings.HasPrefix(b, "未命名 · ")
		if aa != bb {
			if aa {
				return 1
			}
			return -1
		}
		if v := u.counts[b] - u.counts[a]; v != 0 {
			return v
		}
		return strings.Compare(a, b)
	})
	n := 0
	for _, m := range u.entries {
		if personPending(m, u.query) {
			n++
		}
	}
	u.caption(pmReview, fmt.Sprintf(iqText("待确认 %d", "Check %d"), n))
	labels := []string{fmt.Sprintf(iqText("人物总览    %d", "People    %d"), len(u.albums)), fmt.Sprintf(iqText("待确认    %d", "Review    %d"), n)}
	// Keep native ComboBox updates bounded. Additional covers remain in the grid.
	for _, s := range u.albums[:min(len(u.albums), 512)] {
		labels = append(labels, fmt.Sprintf("%s    %d", peopleTitle95(s), u.counts[s]))
	}
	send(u.choice, 11, 0, 0)
	setRawChoices(u.choice, labels)
	send(u.choice, 11, 1, 0)
	if people.mode == 0 {
		deskShow(u.choice, false)
	}
	sel := 0
	if focus == pendingPeople {
		sel = 1
	} else if i := slices.Index(u.albums, focus); i >= 0 {
		sel = i + 2
	}
	u.jumpTo(sel)
}

func (u *peopleUI) jumpTo(n int) {
	if n >= 514 && n-2 < len(u.albums) {
		u.expanded = n
		name := u.albums[n-2]
		send(u.choice, 0x144, 514, 0)
		send(u.choice, 0x143, 0, uintptr(unsafe.Pointer(wide(fmt.Sprintf("%s    %d", name, u.counts[name])))))
		setSelection(u.choice, 514)
		u.filter(n)
		return
	}
	setSelection(u.choice, n)
	u.filter(n)
}

func (u *peopleUI) toggleMark(i int, span bool) {
	if u.marked == nil {
		u.marked = map[int]bool{}
	}
	if span {
		for j := min(i, u.pick); j <= max(i, u.pick); j++ {
			u.marked[j] = true
		}
	} else if u.marked[i] {
		delete(u.marked, i)
	} else {
		u.marked[i] = true
	}
	u.selectItem(i)
}

func (u *peopleUI) updateActions() {
	u.profileControls()
	if len(u.marked) > 0 {
		u.caption(pmAssign, fmt.Sprintf(iqText("改名 · %d", "Rename %d"), len(u.marked)))
		u.caption(pmSeparate, iqText("分别拆出", "Separate"))
	} else {
		u.caption(pmAssign, tr("本张改名"))
		u.caption(pmSeparate, tr("拆出这张"))
	}
	enable := func(id uintptr, b bool) {
		var flag uintptr
		if b {
			flag = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], flag)
	}
	has := len(u.indexes) > 0
	pending := has && u.proposedPerson(u.entries[u.indexes[u.pick]]) != ""
	for _, id := range []uintptr{pmAssign, pmSkip, pmSeparate, pmFull} {
		enable(id, has)
	}
	enable(pmAccept, pending)
	enable(pmReject, pending)
	enable(pmMerge, has && len(u.marked) == 0 && u.profile.mode != personSuggested)
	enable(pmReference, has && people.mode == 2 && u.profile.mode != personSuggested)
	enable(pmRotate, has && u.profile.mode != personSuggested)
	enable(pmUndo, len(u.undo) > 0)
}

func (u *peopleUI) help() string {
	if n := len(u.marked); n > 0 {
		return fmt.Sprintf(iqText("已勾选 %d 项 · 操作只影响勾选项 · 单击任一图片取消多选", "%d selected · Only checked items will change · Click to reset"), n)
	}
	if u.focus == "" {
		return iqText("双击进入相册 · 拖到另一封面合并 · Ctrl+F 搜索 · Ctrl+Z 撤销 / Ctrl+Y 重做", "Double-click a cover · Ctrl+F to find · Wheel to page · Ctrl+Z to undo")
	}
	tip := iqText("Ctrl 多选 · Shift 连选 · 双击看图 · 拖到人物选择框改名", "Ctrl-click to mark · Shift for range · Double-click to open · Ctrl+Z to undo")
	if u.pick < len(u.indexes) {
		m := u.entries[u.indexes[u.pick]]
		if m.Suggest != "" || u.reviewAssigned(m) {
			if m.evidence.rival > 0 && m.evidence.runner >= 0 && m.evidence.runner < len(u.entries) && personVisible(u.entries[m.evidence.runner]) {
				return fmt.Sprintf(iqText("左为本图 · 右为参考 %.2f · 次选 %s %.2f · Y 确认 / N 拒绝", "Match %.2f · Rival %s %.2f · Y/N"), m.evidence.best, u.entries[m.evidence.runner].Name, m.evidence.rival)
			}
			return fmt.Sprintf(iqText("左为本图，右为参考 · 相似度 %.2f · 次选 %.2f · Y 确认 / N 非此人 · Ctrl 单击多选", "Left is current · Similarity %.2f · Rival %.2f · Y accept / N reject · Ctrl-click to mark"), m.evidence.best, m.evidence.rival)
		}
		if m.Source == "姓名冲突" {
			return iqText("照片的姓名标注不一致，请核对后改名或拆出。", "Conflicting labels. Check before renaming or separating.")
		}
		if m.evidence.best > 0 {
			tip = fmt.Sprintf(iqText("相似度 %.2f · 次选 %.2f   ", "Similarity %.2f · Rival %.2f   "), m.evidence.best, m.evidence.rival) + tip
		}
	}
	return tip
}

func (u *peopleUI) quickKey(m message, ctrl bool) bool {
	if ctrl && m.WParam == 'F' && !u.config {
		user.NewProc("SetFocus").Call(u.search)
		send(u.search, 0xb1, 0, ^uintptr(0))
		return true
	}
	if m.Window == u.search {
		if m.WParam == 13 {
			u.flushSearch()
		}
		if m.WParam == 13 && len(u.albums) > 0 {
			u.jumpTo(2)
			user.NewProc("SetFocus").Call(u.h)
			return true
		}
		return false
	}
	if m.Window == u.edit || m.Window == u.choice {
		return false
	}
	var id uintptr
	switch {
	case ctrl && m.WParam == 'Y':
		id = pmRedo95
	case ctrl && m.WParam == 'Z':
		id = pmUndo
	case ctrl:
		return false
	case m.WParam >= 37 && m.WParam <= 40:
		delta := []int{-1, -u.grid.cols, 1, u.grid.cols}[m.WParam-37]
		u.marked = nil
		u.selectItem(u.pick + delta)
		return true
	case m.WParam == 33:
		id = pmPrev
	case m.WParam == 34:
		id = pmNext
	case m.WParam == 'Y' && (u.focus == pendingPeople || u.profile.mode == personSuggested || u.profile.mode == personCheck):
		id = pmAccept
	case m.WParam == 'N' && (u.focus == pendingPeople || u.profile.mode == personSuggested || u.profile.mode == personCheck):
		id = pmReject
	default:
		return false
	}
	if m.LParam&(1<<30) == 0 {
		send(u.h, wmCommand, id, 0)
	}
	return true
}

func (u *peopleUI) selectedPeople(whole bool) []personMember {
	if len(u.indexes) == 0 {
		return nil
	}
	m := u.entries[u.indexes[u.pick]]
	var out []personMember
	if whole {
		for _, p := range u.entries {
			if p.Name == m.Name {
				out = append(out, p)
			}
		}
	} else if len(u.marked) > 0 {
		for i, index := range u.indexes {
			if u.marked[i] {
				out = append(out, u.entries[index])
			}
		}
	} else {
		out = append(out, m)
	}
	return out
}

func (u *peopleUI) reviewAssigned(m personMember) bool {
	return u.profile.mode == personCheck && m.Name == u.focus && m.Suggest == "" && m.Source != "姓名冲突" && m.reviewMatch() && m.evidence.best > 0
}

func (u *peopleUI) proposedPerson(m personMember) string {
	if u.reviewAssigned(m) {
		return m.Name
	}
	if m.Suggest != "" {
		return m.Suggest
	}
	if m.Source == "姓名冲突" {
		return m.Hint
	}
	return ""
}

func (u *peopleUI) correct(id uintptr) error {
	if people.mode == 0 || len(u.indexes) == 0 || id == pmMerge && (len(u.marked) > 0 || u.profile.mode == personSuggested) {
		return nil
	}
	list := u.selectedPeople(id == pmMerge)
	if len(list) == 0 {
		return nil
	}
	for _, p := range list {
		if u.stale[p.Path] {
			u.notice = iqText("标记正在刷新，请稍后重试。", "Refreshing this photo. Try again shortly.")
			return nil
		}
	}
	m := list[0]
	target := cleanPerson(editText(u.edit))
	split := id == pmSeparate || id == pmReject
	if id == pmAccept || id == pmReject {

		target = u.proposedPerson(m)
		for _, p := range list {
			if id == pmAccept && (p.Suggest != "" || u.reviewAssigned(p)) {
				if _, ok := u.reference(p); !ok {
					return errLocalOnly
				}
			}
			if target == "" || u.proposedPerson(p) != target {
				u.notice = iqText("请选择同一候选人的待确认项。", "Select items with the same proposed name.")
				return nil
			}
		}
	}
	if id == pmAccept {
		if hasPeopleCollision(u.entries, list, target) {
			u.notice = iqText("同一张照片中有多个人选，请逐张核对。", "Multiple faces in one photo. Check them separately.")
			return nil
		}
	}
	prompt := ""
	switch {
	case split:
		prompt = fmt.Sprintf(iqText("将选中的 %d 项分别拆出，不再自动合并？", "Keep each of the %d items separate?"), len(list))
	case id == pmSkip:
		target = ""
		prompt = fmt.Sprintf(iqText("移除 %d 条标记？保留全部原图。", "Remove %d marks and keep the photos?"), len(list))
	case target == "":
		u.notice = iqText("请填写有效的姓名。", "Enter a valid name.")
		return nil
	default:
		if len(list) > 1 || id == pmMerge || id == pmAssign && target != m.Name && u.counts[target] > 0 {
			prompt = fmt.Sprintf(iqText("将 %d 条人物标记归入「%s」？同名相册会合并。", "Assign %d marks to %s? Albums with this name will merge."), len(list), target)
		}
	}
	rev := u.revision
	if (len(list) > 1 || id == pmSkip || !split) && prompt != "" && (!albumConfirm(u.h, prompt) || peopleView != u || u.revision != rev) {
		return nil
	}
	return u.commitEdits(personTargets(list, target, split), false)
}

// Confirmation cannot override the co-occurrence constraint. A deliberate
// rename remains available for collages and mirror photos.
func hasPeopleCollision(rows, list []personMember, target string) bool {
	paths := map[string]string{}
	for _, p := range list {
		if key, ok := paths[p.Path]; ok && key != p.Key {
			return true
		}
		paths[p.Path] = p.Key
	}
	for _, p := range rows {
		if key, ok := paths[p.Path]; ok && key != p.Key && p.Name == target {
			return true
		}
	}
	return false
}

func (u *peopleUI) revert() error {
	if len(u.undo) == 0 {
		return nil
	}
	return u.commitEdits(u.undo, true)
}

func (u *peopleUI) commitEdits(edits []personEdit, undo bool) error {
	return u.execute95(edits, undo, false)
}
func (u *peopleUI) execute95(edits []personEdit, undo, redo bool) error {
	if people.mode == 0 || peopleView != u || privateMode() || vaultLocked() {
		return errLocalOnly
	}
	for _, e := range edits {
		if !personVisible(e.member) {
			return errLocalOnly
		}
	}
	resume := people.follow || people.result != nil && people.refresh
	peopleCancel()
	reverse, err := applyPersonEdits(people.base, edits)
	if err != nil {
		people.follow = resume
		peopleRun(false, false)
		return err
	}
	if u.stale == nil {
		u.stale = map[string]bool{}
	}
	for _, edit := range edits {
		u.stale[edit.member.Path] = true
	}
	publishPeople95(nil)
	u.track95(reverse, undo, redo)
	if undo {
		u.notice = iqText("已撤销上次操作。", "Last change undone.")
	} else if redo {
		u.notice = iqText("已重做上次操作。", "Change redone.")
	} else {
		u.notice = fmt.Sprintf(iqText("已处理 %d 项 · 原图不变 · 可撤销", "Updated %d · Originals kept · Undo available"), len(edits))
	}
	u.marked = nil
	u.updateActions()
	// Keep reviewing the current queue instead of jumping into the
	// accepted person's album. Suppress repeats while the DB reloads.
	if (u.focus == pendingPeople || u.profile.mode == personSuggested || u.profile.mode == personCheck) && !undo {
		type key struct{ path, face string }
		changed := map[key]bool{}
		for _, edit := range edits {
			changed[key{edit.member.Path, edit.member.Key}] = true
		}
		remaining := u.indexes[:0]
		for _, index := range u.indexes {
			m := u.entries[index]
			if changed[key{m.Path, m.Key}] {
				continue
			}
			remaining = append(remaining, index)
		}
		u.indexes = remaining
		u.selectItem(u.pick)
	} else if u.focus != pendingPeople && u.profile.mode != personSuggested && u.profile.mode != personCheck {
		u.focus = edits[0].name
		if undo {
			u.focus = edits[0].member.Name
		}
	}
	people.follow = resume
	peopleRun(false, false)
	return nil
}
