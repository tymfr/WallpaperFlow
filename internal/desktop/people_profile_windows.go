package desktop

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"
)

const (
	personAll = iota
	personTop
	personFit
	personUnplayed
	personManual
	personAnchors
	personCheck
	personSuggested
	personTogether
	personLabelFilter
)

type personProfile struct {
	name                                   string
	mode                                   int
	value                                  string
	total, manual, anchors, pending, check int
	// Popup facets and tile details belong to this in-memory view only.
	companions, tags map[string]int
	captions         map[int]string
}

func (u *peopleUI) profileOpen() bool {
	return u.focus != "" && u.focus != pendingPeople && people.mode != 0
}

func (m personMember) reviewMatch() bool {
	// Keep automatic assignments open to human review, particularly cases
	// with weak independent support or a close alternative.
	return m.Source != "手动" && (m.Source == "姓名冲突" || m.caution != 0 ||
		m.evidence.best > 0 && m.Suggest == "" && (m.evidence.best < .74 || m.evidence.best-m.evidence.rival < .20))
}

func (u *peopleUI) buildProfile() {
	q := &u.profile
	if q.name != u.focus {
		*q = personProfile{name: u.focus}
	}
	*q = personProfile{name: q.name, mode: q.mode, value: q.value, companions: map[string]int{}, tags: map[string]int{}, captions: map[int]string{}}
	photos := map[string]bool{}
	confirmed := map[string]bool{}
	paired := map[string]bool{}
	seen := map[string]bool{}
	rank := map[int]int{}
	u.indexes = nil
	for _, m := range u.entries {
		if m.Name == u.focus {
			photos[m.Path] = true
		}
	}
	q.total = len(photos)
	type pair struct{ path, name string }
	counted := map[pair]bool{}
	for _, m := range u.entries {
		key := pair{m.Path, m.Name}
		if photos[m.Path] && m.Name != u.focus && !personPending(m, "") && !counted[key] {
			counted[key] = true
			q.companions[m.Name]++
			if q.mode == personTogether && q.value == m.Name {
				paired[m.Path] = true
			}
		}
	}
	for i, m := range u.entries {
		if m.Suggest == q.name {
			q.pending++
			if q.mode == personSuggested {
				u.indexes = append(u.indexes, i)
			}
		}
		if m.Name != q.name {
			continue
		}
		if m.Source == "手动" {
			confirmed[m.Path] = true
		}
		if m.anchor {
			q.anchors++
		}
		if m.reviewMatch() {
			q.check++
		}
		r, ok := scoreRow(m.Path)
		if !ok || r.Broken || r.Digest != m.Digest {
			continue
		}
		matched := false
		if !seen[m.Path] {
			seen[m.Path] = true
			unique := map[string]bool{}
			for _, list := range [][]string{r.Tags, r.AutoTags} {
				for _, tag := range list {
					if tag != "" && !unique[tag] {
						q.tags[tag]++
						unique[tag] = true
					}
					if tag == q.value {
						matched = true
					}
				}
			}
		} else if q.mode == personLabelFilter {
			matched = slices.Contains(r.Tags, q.value) || slices.Contains(r.AutoTags, q.value)
		}
		switch q.mode {
		case personSuggested:
			continue
		case personTogether:
			if !paired[m.Path] {
				continue
			}
		case personLabelFilter:
			if !matched {
				continue
			}
		case personTop:
			n := rowScore(&r).ai
			if n < 0 {
				continue
			}
			rank[i] = n
			q.captions[i] = fmt.Sprintf("AI %d", n)
		case personFit:
			if r.AI == nil || r.AI.Version != aiVersion || r.AI.Fit < 70 || !allowed(m.Path) || !scoreAllowed(m.Path) || personPending(m, "") {
				continue
			}
			rank[i] = r.AI.Fit
			q.captions[i] = fmt.Sprintf(iqText("适配 %d", "Fit %d"), r.AI.Fit)
		case personUnplayed:
			if r.Plays > 0 || r.LastPlayed > 0 {
				continue
			}
		case personManual:
			if m.Source != "手动" {
				continue
			}
		case personAnchors:
			if !m.anchor && m.preference == 0 {
				continue
			}
		case personRisk105:
			if m.flags105 == 0 {
				continue
			}
		case personCheck:
			if !m.reviewMatch() {
				continue
			}
		}
		u.indexes = append(u.indexes, i)
	}
	q.manual = len(confirmed)
	if q.mode == personTop || q.mode == personFit {
		slices.SortStableFunc(u.indexes, func(a, b int) int { return cmp.Compare(rank[b], rank[a]) })
		clear(seen)
		u.indexes = slices.DeleteFunc(u.indexes, func(i int) bool {
			key := u.entries[i].Digest
			if seen[key] {
				return true
			}
			seen[key] = true
			return false
		})
		if q.mode == personTop && len(u.indexes) > 100 {
			u.indexes = u.indexes[:100]
		}
	}
}

func (p personProfile) title() string {
	switch p.mode {
	case personTop:
		return iqText("AI 前 100", "AI Top 100")
	case personFit:
		return iqText("壁纸精选", "For wallpaper")
	case personUnplayed:
		return iqText("未展示", "Unplayed")
	case personManual:
		return iqText("已确认", "Confirmed")
	case personAnchors:
		return iqText("参考管理", "References")
	case personRisk105:
		return iqText("参考体检", "Reference check")
	case personCheck:
		return iqText("建议复核", "Inspect")
	case personSuggested:
		return iqText("疑似遗漏", "Candidates")
	case personTogether:
		return iqText("同框", "Together")
	case personLabelFilter:
		return iqText("标签", "Tags")
	default:
		return iqText("人物精选", "Highlights")
	}
}

func (p personProfile) summary() string {
	text := fmt.Sprintf(iqText("%d 张   已确认 %d   参考 %d   待确认 %d   建议复核 %d", "%d photos   Confirmed %d   Refs %d   Pending %d   Inspect %d"), p.total, p.manual, p.anchors, p.pending, p.check)
	if p.value != "" {
		text = p.title() + " · " + p.value + "     " + text
	}
	return text
}

func (u *peopleUI) profileControls() {
	show := u.profileOpen() && !u.config
	for _, id := range []uintptr{pmHighlights, pmReference, pmRotate} {
		deskShow(u.buttons[id], show)
	}
	if show {
		setText(u.buttons[pmHighlights], u.profile.title()+"  ▾")
	}
}

func personFacetKeys(options map[string]int) []string {
	keys := make([]string, 0, len(options))
	for k := range options {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b string) int {
		if d := cmp.Compare(options[b], options[a]); d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	return keys
}

func (u *peopleUI) personMenu(button uintptr, choices []string, checked int) int {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return -1
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, s := range choices {
		var flags uintptr
		if i == checked {
			flags = 8
		}
		s = strings.NewReplacer("&", "&&", "\t", " ", "\n", " ", "\r", " ").Replace(s)
		menuItem(menu, uintptr(i+1), s, flags)
	}
	revision := u.revision
	b := windowBounds(u.buttons[button])
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x122, uintptr(b.Left), uintptr(b.Top), 0, u.h, 0)
	if id == 0 || id > uintptr(len(choices)) || peopleView != u || revision != u.revision || people.mode == 0 || privateMode() || vaultLocked() {
		return -1
	}
	return int(id) - 1
}

func (u *peopleUI) chooseHighlights() {
	if !u.profileOpen() {
		return
	}
	q := u.profile
	options := []string{
		iqText("全部标记", "All marks"),
		iqText("AI 原分最高的 100 张", "Top 100 original AI scores"),
		iqText("壁纸精选 · 适配 ≥ 70", "Wallpaper picks · Fit ≥ 70"),
		iqText("从未展示", "Never played"),
		fmt.Sprintf(iqText("人工确认 · %d 张", "Confirmed · %d photos"), q.manual),
		fmt.Sprintf(iqText("参考管理 · %d 个生效", "References · %d active"), q.anchors),
		fmt.Sprintf(iqText("建议复核 · %d 项", "Check matches · %d"), q.check),
		fmt.Sprintf(iqText("疑似遗漏 · %d 项", "Possible additions · %d"), q.pending),
		iqText("与另一人同框…", "Appears with…"),
		iqText("服装、场景与其他标签…", "Outfits, scenes and tags…"),
	}
	options = append(options, iqText("参考体检 · 冲突与质量", "Reference check"))
	mode := u.personMenu(pmHighlights, options, q.mode)
	if mode < 0 {
		return
	}
	value := ""
	if mode == personTogether || mode == personLabelFilter {
		counts := q.tags
		if mode == personTogether {
			counts = q.companions
		}
		keys := personFacetKeys(counts)
		if len(keys) == 0 {
			u.notice = iqText("暂无可选项，请更新图库或人物相册。", "No options. Refresh the library or people.")
			return
		}
		// Keep popup height bounded on small monitors, without hiding rare entries.
		for start := 0; start < len(keys); {
			end := min(start+16, len(keys))
			var choices []string
			for _, k := range keys[start:end] {
				choices = append(choices, fmt.Sprintf("%s   ·   %d", k, counts[k]))
			}
			if end < len(keys) {
				choices = append(choices, iqText("更多…", "More…"))
			}
			pick := u.personMenu(pmHighlights, choices, -1)
			if pick < 0 {
				return
			}
			if pick == end-start {
				start = end
				continue
			}
			value = keys[start+pick]
			break
		}
	}
	u.applyHighlights(mode, value)
}

func (u *peopleUI) applyHighlights(mode int, value string) {
	u.marked = nil
	u.profile.mode, u.profile.value = mode, value
	u.buildProfile()
	u.selectItem(0)
}

func (u *peopleUI) personPlaylist() []string {
	if !u.profileOpen() || u.profile.mode == personSuggested || privateMode() || vaultLocked() {
		return nil
	}
	seen := map[string]bool{}
	var paths []string
	for i, index := range u.indexes {
		if len(u.marked) > 0 && !u.marked[i] {
			continue
		}
		m := u.entries[index]
		if u.stale[m.Path] || seen[m.Path] || m.Name != u.focus || personPending(m, "") || !personVisible(m) || !pathUnder(m.Path, current.Directories) || !allowed(m.Path) || !scoreAllowed(m.Path) || !privacyLocalPath(m.Path) {
			continue
		}
		paths = append(paths, m.Path)
		seen[m.Path] = true
	}
	return paths
}

// Publishing a selection as a path-only snapshot is an explicit operation.
// The ordinary album must never receive face data, labels or the person's name.
func (u *peopleUI) rotatePeople() error {
	paths := u.personPlaylist()
	if len(paths) == 0 {
		u.notice = iqText("没有符合当前轮换设置的照片，请先核对候选和评分。", "No eligible photos. Check candidates and scores.")
		return nil
	}
	if plan.Paused || len(plan.Dirs) > 0 || currentSource(flowSlot()).override {
		u.notice = iqText("请先退出场景或专属来源。", "Exit the scene or dedicated source first.")
		return nil
	}
	name := iqText("壁纸选集 ", "Wallpaper picks ") + time.Now().Format("20060102-150405")
	rev := u.revision
	prompt := fmt.Sprintf(iqText("将当前筛选或勾选中可用的 %d 张保存至普通相册「%s」，设为共享轮换来源？\n\n壁纸会显示整张照片，可能包含其他人。快照仅保存路径，路径可能包含姓名。普通相册独立保留，清除人物数据不会删除该相册。轮换中可能立即换图。", "Save %d eligible photos in the regular album %s and set it as the shared wallpaper source?\n\nFull photos may include others. Only paths are saved and they may contain names. Erasing people data leaves this album intact. Active rotation may change immediately."), len(paths), name)
	if !albumConfirm(u.h, prompt) || peopleView != u || u.revision != rev || !slices.Equal(paths, u.personPlaylist()) || plan.Paused || len(plan.Dirs) > 0 || currentSource(flowSlot()).override {
		return nil
	}
	if err := aiSaveAlbum(name, paths, false); err != nil {
		return err
	}
	if err := changeSource(name); err != nil {
		u.notice = iqText("已保存普通相册，切换来源失败。", "Saved album, source switch failed.")
		return nil
	}
	u.notice = iqText("已切换轮换来源 · ", "Rotation source · ") + name
	return nil
}

func (u *peopleUI) chooseReference() error {
	if !u.profileOpen() || people.mode != 2 || len(u.indexes) == 0 {
		return nil
	}
	list := u.selectedPeople(false)
	if len(list) == 0 {
		return nil
	}
	for _, m := range list {
		if !strings.HasPrefix(m.Key, "face/") || personPending(m, "") || u.stale[m.Path] || m.Name != u.focus || strings.HasPrefix(m.Name, "单独 · ") || strings.HasPrefix(m.Name, "未命名 · ") {
			u.notice = iqText("请先给这张脸命名或确认匹配。", "Name or confirm the face first.")
			return nil
		}
	}
	mode := u.personMenu(pmReference, []string{iqText("优先参考 · 确认身份", "Confirm and prioritize"), iqText("取消参考 · 保留身份", "Skip as reference, keep identity"), iqText("自动挑选 · 确认身份", "Confirm and use automatic selection")}, -1)
	if mode < 0 {
		return nil
	}
	if hasPeopleCollision(u.entries, list, u.focus) {
		u.notice = iqText("同框存在重名，请先核对。", "Review names in the same frame first.")
		return nil
	}
	pref := []int8{1, -1, 0}[mode]
	prompt := fmt.Sprintf(iqText("将 %d 项确认为「%s」，并更新参考设置？\n\n每人最多采用 8 张独立参考脸，优先选择不同角度、清晰无遮挡的照片。", "Confirm %d as %s and change reference settings?\n\nUp to 8 distinct faces per person. Choose unobstructed views from different angles."), len(list), u.focus)
	rev := u.revision
	if !albumConfirm(u.h, prompt) || peopleView != u || u.revision != rev {
		return nil
	}
	edits := personTargets(list, u.focus, false)
	for i := range edits {
		edits[i].preference = pref
	}
	return u.commitEdits(edits, false)
}

func (u *peopleUI) tileNote(p personMember, index int, note string) string {
	if !u.profileOpen() {
		return note
	}
	if text := u.profile.captions[index]; text != "" {
		note = text + " · " + note
	}
	if text := riskText105(p.flags105); text != "" {
		return text
	}
	if p.preference < 0 {
		return iqText("已停用参考", "Skipped reference")
	}
	if p.anchor {
		if p.preference > 0 {
			return iqText("★ 优先参考", "★ Priority reference")
		}
		return iqText("参考 · ", "Reference · ") + note
	}
	if p.preference > 0 {
		return iqText("优先 · 未入选", "Priority · inactive")
	}
	if warn := faceWarning(p.caution); warn != "" {
		note = warn + " · " + note
	}
	return note
}
