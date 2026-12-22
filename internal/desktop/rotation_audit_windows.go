package desktop

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	scorePersonalFirst = iota
	scorePureAI
	scoreQuality
	scorePredicted
	scoreManual
	scoreBasisCount
)

func scoreBasisNames() []string {
	return []string{iqText("我评优先", "My rating first"), iqText("AI 原分", "AI score"), iqText("画质综合", "Quality"), iqText("喜爱预测", "Predicted"), iqText("仅我评", "My rating")}
}
func (g scoreGate) acceptsRow(row *catalogRow) bool {
	var n int
	switch g.Basis {
	case scorePureAI:
		n = rowScore(row).ai
	case scoreQuality:
		n, _ = photoScore85(row)
	case scorePredicted:
		_, n = photoScore85(row)
	case scoreManual:
		n = -1
		if r, ok := personalRating(row.Digest); ok {
			n = r.Score
		}
	default:
		return g.allows(rowScore(row))
	}
	return g.allows(reviewScore{n, -1})
}

const (
	auditReady = iota
	auditCooling
	auditSource
	auditExcluded
	auditFavorite
	auditScore
	auditDuplicate
	auditLocked
	auditRecommendation
	auditUnavailable
	auditCount
)

type rotationAudit [auditCount][]string

// The current deck is authoritative. Classify every visible file once,
// separating temporary cooldowns from permanent filters.
func (p *playlist) auditRotation(slot int, now int64) (out rotationAudit) {
	if p == nil || privateMode() || vaultLocked() || !rotationEnabled() {
		return
	}
	pool := p.rotationDeck()
	d := pool.decks[rotationFeed(slot)]
	if d == nil {
		return
	}
	included := make(map[string]int, len(d.Items))
	for _, it := range d.Items {
		reason := auditReady
		if pool.cfg.Days > 0 && it.Last > now-int64(pool.cfg.Days)*86400 {
			reason = auditCooling
		}
		included[it.Path] = reason
	}
	keys := func(list []string) map[string]bool {
		set := make(map[string]bool, len(list))
		for _, p := range list {
			set[catKey(p)] = true
		}
		return set
	}
	blocked, liked, queued := keys(prefs.Excluded), keys(prefs.Favorites), keys(p.queue)
	pinned := map[string]bool{}
	for _, path := range p.locks {
		if id := pool.entries[path].ID; id != "" {
			pinned[id] = true
		}
	}
	dirs := slotDirectory(slot)
	for _, ref := range catalogPlayRefs(false) {
		path := ref.Path
		if path == "" || viewerPending(path) {
			continue
		}
		k := catKey(path)
		r, ok := included[path]
		if !ok {
			it := pool.entries[path]
			_, duplicate := d.Index[it.ID]
			switch {
			case ref.Broken:
				r = auditUnavailable
			case !albumSlotAllows(slot, path) || len(dirs) > 0 && !pathUnder(path, dirs):
				r = auditSource
			case blocked[k]:
				r = auditExcluded
			case favorOnly() && !liked[k]:
				r = auditFavorite
			case !eligible95(slot, path):
				r = auditScore
			case duplicate:
				r = auditDuplicate
			case pinned[it.ID]:
				r = auditLocked
			case queued[k] && rotationRecommending():
				r = auditRecommendation
			default:
				r = auditUnavailable
			}
		}
		out[r] = append(out[r], path)
	}
	return
}
func showRotationAudit(h uintptr, slot int) error {
	if !rotationEnabled() {
		return errors.New(iqText("请先应用轮换策略。", "Apply the rotation strategy first."))
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	out := wall.auditRotation(slot, time.Now().Unix())
	names := [auditCount]string{
		iqText("可轮换", "Ready"), iqText("近期避重 · 仍可候补", "Recent · eligible fallback"),
		iqText("不在本屏来源", "Outside this source"), iqText("手动排除", "Excluded"),
		iqText("仅收藏模式 · 未收藏", "Outside favorites"), iqText("评分或近期展示筛选", "Score or play history filter"),
		iqText("相同内容已入选", "Duplicate content"), iqText("锁定屏幕占用", "Reserved by a lock"),
		iqText("推荐策略暂不采用", "Recommendation filter"), iqText("未入队或文件异常", "Unavailable / not queued")}
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return errLocalOnly
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	total := 0
	for _, paths := range out {
		total += len(paths)
	}
	rule, _ := rule95(slot)
	g := rule.Gate
	title := fmt.Sprintf(iqText("屏幕 %d · 可轮换 %d / %d · %s ≥ %d", "Display %d · Eligible %d / %d · %s ≥ %d"), slot+1, len(out[0])+len(out[1]), total, scoreBasisNames()[g.Basis], g.Minimum)
	menuItem(menu, 0, strings.ReplaceAll(title, "&", "&&"), 3)
	for i, paths := range out {
		if i == auditSource {
			menuItem(menu, 0, "", 0x800)
		}
		flags := uintptr(0)
		if len(paths) == 0 || i == auditUnavailable {
			flags = 3
		}
		menuItem(menu, uintptr(i+1), fmt.Sprintf("%s\t%d", names[i], len(paths)), flags)
	}
	p, _ := cursorPoint()
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(p.X), uintptr(p.Y), 0, h, 0)
	if id == 0 || id > auditCount || privateMode() || vaultLocked() || dashboardRotation.h != h || !vaultGalleryAllowed() {
		return nil
	}
	paths := out[id-1]
	if len(paths) == 0 || id == auditUnavailable+1 {
		return nil
	}
	return photoSequence(paths, 0).open(catFullScreen(), nil)
}
