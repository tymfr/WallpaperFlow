package desktop

import (
	"fmt"
	"slices"
	"strings"
)

func peopleTitle95(name string) string {
	card := people.settings95.Cards[name]
	if card.Alias != "" {
		name += " · " + card.Alias
	}
	if card.Pinned {
		name = "★ " + name
	}
	return name
}
func (u *peopleUI) pages95(n int) string {
	page := fmt.Sprintf("%d/%d", min(len(u.indexes), u.pick/n+1), (len(u.indexes)+n-1)/n)
	if r := u.grid.pageLabel(); r.Right-r.Left >= 190 {
		return fmt.Sprintf(iqText("%s · %d 项", "%s · %d"), page, len(u.indexes))
	}
	return page
}
func (u *peopleUI) applyCovers95() {
	for i, m := range u.entries {
		c := people.settings95.Cards[m.Name]
		if c.CoverDigest != "" && c.CoverDigest == m.Digest && c.CoverKey == m.Key {
			u.covers[m.Name] = i
		}
	}
}
func (u *peopleUI) manage95() error {
	if !peopleAccess95() {
		return errLocalOnly
	}
	loadPeopleSettings95()
	policy := []string{iqText("均衡", "Balanced"), iqText("严格", "Strict"), iqText("宽松 · 增加待确认", "Broad · more reviews")}
	items := []string{iqText("候选策略 · ", "Candidate policy · ") + policy[people.settings95.Tier], iqText("重做   Ctrl+Y", "Redo   Ctrl+Y"), iqText("备份人物数据…", "Back up People…"), iqText("合并恢复备份…", "Restore missing marks…")}
	var m personMember
	var card personCard95
	if u.pick < len(u.indexes) {
		m = u.entries[u.indexes[u.pick]]
		if personVisible(m) && !u.stale[m.Path] && !personPending(m, "") {
			card = people.settings95.Cards[m.Name]
			pin := iqText("置顶", "Pin")
			if card.Pinned {
				pin = iqText("取消置顶", "Unpin")
			}
			items = append(items, pin+" · "+m.Name, iqText("用输入框设置别名…", "Set alias from name field…"), iqText("将当前照片设为封面", "Use as cover"), iqText("查看同框人物…", "Together…"), iqText("创建动态相册 · 仅手动确认…", "Live album · manual only…"), iqText("人物主页与参考体检…", "Profile and reference check…"))
		}
	}
	choice := u.personMenu(pmManage95, items, -1)
	next := people.settings95.copy()
	switch choice {
	case 0:
		if people.mode != 2 {
			u.notice = iqText("候选策略需要先授权 AI 人脸归类。", "Enable face grouping first.")
			return nil
		}
		i := u.personMenu(pmManage95, policy, next.Tier)
		if i < 0 || i == next.Tier {
			return nil
		}
		next.Tier = i
		if err := savePeopleSettings95(next); err != nil {
			return err
		}
		resume := people.follow || people.result != nil && people.refresh
		peopleCancel()
		people.follow = resume
		peopleRun(false, false)
		u.notice = iqText("已切换候选策略 · ", "Candidate policy · ") + policy[i]
		return nil
	case 1:
		return u.repeat95()
	case 2, 3:
		return u.backupAction95(choice == 3)
	case 4:
		card.Pinned = !card.Pinned
	case 5:
		raw := strings.TrimSpace(editText(u.edit))
		alias := cleanPerson(raw)
		if raw != "" && (alias == "" || strings.EqualFold(alias, m.Name)) {
			u.notice = iqText("先在左下角输入别名，再点此项。清空输入框可移除别名。", "Type a new alias below first. Clear the field to remove it.")
			return nil
		}
		for name := range u.counts {
			if alias != "" && name != m.Name && (strings.EqualFold(name, alias) || strings.EqualFold(next.Cards[name].Alias, alias)) {
				u.notice = iqText("该姓名或别名已被使用。", "That name or alias is in use.")
				return nil
			}
		}
		rev := u.revision
		prompt := fmt.Sprintf(iqText("将「%s」的别名设为「%s」？不合并相册。", "Use %s with the alias %s? No albums are merged."), m.Name, alias)
		if alias == "" {
			prompt = iqText("清除别名？", "Clear alias?")
		}
		if !albumConfirm(u.h, prompt) || peopleView != u || rev != u.revision {
			return nil
		}
		card.Alias = alias
	case 6:
		card.CoverDigest, card.CoverKey = m.Digest, m.Key
	case 7:
		if u.focus != m.Name {
			if i := slices.Index(u.albums, m.Name); i >= 0 {
				u.jumpTo(i + 2)
			} else {
				return nil
			}
		}
		names := personFacetKeys(u.profile.companions)
		if len(names) == 0 {
			u.notice = iqText("暂无同框人物。", "No co-occurrences.")
			return nil
		}
		var labels []string
		for _, name := range names[:min(len(names), 64)] {
			labels = append(labels, fmt.Sprintf("%s   ·   %d", peopleTitle95(name), u.profile.companions[name]))
		}
		if i := u.personMenu(pmManage95, labels, -1); i >= 0 {
			u.applyHighlights(personTogether, names[i])
		}
		return nil
	case 9:
		return u.review105(m.Name)
	case 8:
		return u.dynamic95(m.Name)
	default:
		return nil
	}
	if !personVisible(m) {
		return errLocalOnly
	}
	next.Cards[m.Name] = card
	if err := savePeopleSettings95(next); err != nil {
		return err
	}
	u.applyCovers95()
	u.searchAlbums(u.focus)
	u.notice = iqText("已更新 · ", "Updated · ") + peopleTitle95(m.Name)
	return nil
}

// Up to 20 transactions, including batch edits. A new edit invalidates
// the forward branch. Stale or failed transactions do not move the cursor.
func (u *peopleUI) track95(reverse []personEdit, undo, redo bool) {
	if undo {
		u.redo95 = append(u.redo95, reverse)
		u.undo = nil
		if n := len(u.history95); n > 0 {
			u.undo = u.history95[n-1]
			u.history95 = slices.Delete(u.history95, n-1, n)
		}
		return
	}
	if redo {
		n := len(u.redo95)
		u.redo95 = slices.Delete(u.redo95, n-1, n)
	} else {
		u.redo95 = nil
	}
	if len(u.undo) > 0 {
		u.history95 = append(u.history95, u.undo)
		if len(u.history95) >= 20 {
			u.history95 = slices.Delete(u.history95, 0, 1)
		}
	}
	u.undo = reverse
}
func (u *peopleUI) repeat95() error {
	if len(u.redo95) == 0 {
		u.notice = iqText("没有可重做的操作。", "Nothing to redo.")
		return nil
	}
	return u.execute95(u.redo95[len(u.redo95)-1], false, true)
}

type peopleDrag95 struct {
	index    int
	revision uint64
	focus    string
	start    point
}

func (u *peopleUI) drop95(d *peopleDrag95, p point) error {
	dx, dy := p.X-d.start.X, p.Y-d.start.Y
	if !peopleAccess95() || d.revision != u.revision || d.focus != u.focus || d.index != u.pick || d.index >= len(u.indexes) || dx*dx+dy*dy < 64 {
		return nil
	}
	u.press = overviewPress{}
	var target string
	if u.focus == "" {
		start, end := u.grid.page(u.pick, len(u.indexes))
		for i := start; i < end; i++ {
			if i != u.pick && u.grid.tile(i-start).contains(p) {
				target = u.entries[u.indexes[i]].Name
				break
			}
		}
	} else if p.X >= 22 && p.X <= 22+u.grid.selectorWidth() && p.Y >= 80 && p.Y <= 123 {
		if i := u.personMenu(pmManage95, u.albums[:min(len(u.albums), 64)], -1); i >= 0 {
			target = u.albums[i]
		}
	}
	list := u.selectedPeople(u.focus == "")
	if target == "" || len(list) == 0 || list[0].Name == target {
		return nil
	}
	cover, ok := u.covers[target]
	if !ok || cover >= len(u.entries) || !personVisible(u.entries[cover]) || u.stale[u.entries[cover].Path] {
		return errLocalOnly
	}
	if hasPeopleCollision(u.entries, list, target) {
		u.notice = iqText("同一张照片中存在多张人脸，请逐张核对。", "Check the faces in this group photo individually.")
		return nil
	}
	for _, m := range list {
		if u.stale[m.Path] || !personVisible(m) {
			return errLocalOnly
		}
	}
	if !albumConfirm(u.h, fmt.Sprintf(iqText("将 %d 项移到「%s」？仅修改人物标记，Ctrl+Z 可撤销。", "Move %d marks to %s? Originals are unchanged. Ctrl+Z to undo."), len(list), target)) || peopleView != u || d.revision != u.revision {
		return nil
	}
	return u.commitEdits(personTargets(list, target, false), false)
}
