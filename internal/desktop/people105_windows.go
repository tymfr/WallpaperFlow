package desktop

import (
	"context"
	"fmt"
	"strings"
)

const (
	refWeak105 = 1 << iota
	refDuplicate105
	refConflict105
	refOutlier105
)
const personRisk105 = personLabelFilter + 1

// Evaluate manual labels before discarding embeddings. Exclude the whole
// source image from each probe and keep only aggregate outcomes in the view.
func auditFaces105(ctx context.Context, rows []personMember, manual []int, samples map[string][]int) error {
	budget := 2000000
	for _, i := range manual {
		if err := ctx.Err(); err != nil {
			return err
		}
		p := &rows[i]
		if p.preference < 0 || len(p.feature) != 128 {
			continue
		}
		if p.caution != 0 {
			p.flags105 |= refWeak105
		}
		same, rival := -1.0, -1.0
		for _, j := range samples[p.Name] {
			q := rows[j]
			if p.Path == q.Path || p.Digest != "" && p.Digest == q.Digest {
				continue
			}
			v := personCosine(p.feature, q.feature)
			same = max(same, v)
			if v > .98 && !p.anchor {
				p.flags105 |= refDuplicate105
			}
		}
		if same >= 0 && same < .32 {
			p.flags105 |= refOutlier105
		}
		if budget < len(samples)*8 {
			continue
		}
		for k, anchors := range samples {
			if k == p.Name {
				continue
			}
			for _, j := range anchors {
				q := rows[j]
				if p.Path == q.Path || p.Digest != "" && p.Digest == q.Digest {
					continue
				}
				rival = max(rival, personCosine(p.feature, q.feature))
				budget--
			}
		}
		if rival >= .66 && rival+.12 >= same {
			p.flags105 |= refConflict105
		}
		if same < 0 {
			continue
		}
		switch {
		case rival >= .66 && rival-same >= .12:
			p.outcome105 = 2
		case same >= .66 && same-rival >= .12:
			p.outcome105 = 1
		case max(same, rival) < .32:
			p.outcome105 = 3
		default:
			p.outcome105 = 4
		}
	}
	return nil
}
func riskText105(v int) string {
	switch {
	case v&refConflict105 != 0:
		return iqText("跨人物相似 · 核对姓名", "Check identity")
	case v&refOutlier105 != 0:
		return iqText("与同组差异大", "Outlier")
	case v&refDuplicate105 != 0:
		return iqText("参考近似重复", "Near duplicate")
	case v&refWeak105 != 0:
		return iqText("参考质量待查", "Check quality")
	}
	return ""
}
func (u *peopleUI) review105(name string) error {
	if !peopleAccess95() {
		return errPrivateData
	}
	var totals [5]int
	unique := map[string]bool{}
	var n, sum, risks int
	for _, m := range u.entries {
		if m.Name != name || u.stale[m.Path] || !personVisible(m) {
			continue
		}
		if m.flags105 != 0 {
			risks++
		}
		if m.outcome105 > 0 && m.outcome105 <= 4 {
			totals[m.outcome105]++
		}
		if unique[m.Path] {
			continue
		}
		unique[m.Path] = true
		if r, ok := scoreRow(m.Path); ok {
			if s := rowScore(&r).ai; s >= 0 {
				n++
				sum += s
			}
		}
	}
	avg := "—"
	if n > 0 {
		avg = fmt.Sprintf("%.1f (%d)", float64(sum)/float64(n), n)
	}
	choices := []string{
		fmt.Sprintf(iqText("人物主页 · %s  /  %d 张  ·  AI 均分 %s", "Profile · %s / %d photos · AI mean %s"), name, len(unique), avg),
		iqText("精选作品", "Highlights"), iqText("拍摄系列", "Photo series"), iqText("待确认", "Pending"), iqText("参考照片", "References"),
		fmt.Sprintf(iqText("参考风险 · %d", "Reference risks · %d"), risks),
		fmt.Sprintf(iqText("人工标记交叉检查 · 一致 %d  冲突 %d  未匹配 %d  待复核 %d", "Cross-check · Agree %d  Conflict %d  Miss %d  Review %d"), totals[1], totals[2], totals[3], totals[4]),
		iqText("已确认作品 · 在图库查看", "Confirmed photos in gallery"),
	}
	i := u.personMenu(pmManage95, choices, -1)
	if i < 0 || !peopleAccess95() {
		return nil
	}
	if i == 7 {
		return openGalleryPaths95(name, confirmedPaths95(name))
	}
	if i == 2 {
		return openSeries105(name)
	}
	if i == 6 {
		u.notice = iqText("仅按已有手工标记与其他照片交叉比对，排除同文件。结果供复核，不能代表真实准确率。", "Cross-checks manual labels on distinct photos. Not an accuracy estimate.")
		return nil
	}
	if u.focus != name {
		u.searchAlbums(name)
	}
	if u.focus != name {
		return errLocalOnly
	}
	u.applyHighlights([]int{personAll, personTop, personAll, personSuggested, personAnchors, personRisk105}[i], "")
	return nil
}

const (
	pairPerson105 = 15 + iota
	pairInward105
	pairPrime105
)

func pairNew105(mode, slot int, first, item *catalogRow) int {
	if item == nil {
		return 0
	}
	switch mode {
	case pairPerson105, pairInward105:
		if !peopleAccess95() {
			return 0
		}
		for _, m := range facesByPath105[catKey(item.Path)] {
			if m.Digest != item.Digest {
				continue
			}
			if mode == pairInward105 {
				if m.Area[2] <= 0 {
					continue
				}
				x := m.Area[0] + m.Area[2]/2
				if slot == 0 {
					return max(1, min(100, int(100*x)))
				}
				return max(1, min(100, 100-int(100*x)))
			}
			if first == nil {
				return max(1, item.Quality)
			}
			for _, f := range facesByPath105[catKey(first.Path)] {
				if first.Digest == f.Digest && first.Digest != item.Digest && strings.EqualFold(f.Name, m.Name) {
					return min(100, 60+int(100*catDistance(first, item)))
				}
			}
		}
	case pairPrime105:
		if slot == pairPrimary() {
			return item.Quality
		}
		return max(1, 100-item.Plays*8)
	}
	return 0
}
