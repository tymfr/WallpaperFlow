package desktop

import (
	"fmt"
)

var growthAxes = [...]string{"构图", "色调", "光线", "焦距", "光圈"}

type growthSet struct {
	count  int
	totals [5]int
	axes   [5]map[string]int
}
type growthReport struct {
	favorites, refs, own               growthSet
	learned, days, completed, captures int
}

func (g *growthSet) add(i int, label string, n int) {
	if n <= 0 || label == "" || label == "特征不足" {
		return
	}
	if g.axes[i] == nil {
		g.axes[i] = map[string]int{}
	}
	g.axes[i][label] += n
	g.totals[i] += n
}
func (g *growthSet) top(i int) (string, int, bool) {
	var name string
	var n int
	tie := false
	for k, v := range g.axes[i] {
		if v > n {
			name, n, tie = k, v, false
		} else if v == n {
			tie = true
			if k < name {
				name = k
			}
		}
	}
	return name, n, !tie && n >= 2 && g.totals[i] >= 3
}
func (g *growthSet) summary(i int) string {
	name, n, strong := g.top(i)
	if n == 0 {
		return "—"
	}
	if !strong {
		if g.totals[i] < 3 {
			return fmt.Sprintf("仅 %d 张，至少需 3 张", g.totals[i])
		}
		return fmt.Sprintf("%d 张，偏好不明显", g.totals[i])
	}
	return fmt.Sprintf("%s  %d/%d", name, n, g.totals[i])
}
func (r growthReport) advice() string  { text, _ := r.exerciseTip95(); return text }
func (r growthReport) exercise95() int { _, id := r.exerciseTip95(); return id }
func (r growthReport) exerciseTip95() (string, int) {
	if r.own.count < 3 {
		return "先把三张自己拍的照片加入灵感库，标为「我的作品」。同一场景尝试居中和三分构图，记录你更喜欢哪一张。", 0
	}
	for _, g := range []*growthSet{&r.refs, &r.favorites} {
		for _, i := range []int{0, 3, 1, 2, 4} {
			want, _, ok := g.top(i)
			have, _, known := r.own.top(i)
			if !ok || !known || want == have {
				continue
			}
			tip := []string{"保持背景不变，移动机位，改变主体位置。", "选择同一场景，比较两种白平衡。", "固定构图，在不同时段分别拍摄。", "拍同一主体，改变焦距并移动机位保持主体大小。实际焦距受画幅影响。", "固定焦距和机位，调整光圈比较景深。"}[i]
			source := "计划参考"
			if g == &r.favorites {
				source = "收藏与高分"
			}
			return fmt.Sprintf("%s常见「%s」，你的作品常见「%s」。%s", source, want, have, tip), studySkill(growthAxes[i], want)
		}
	}
	return "暂无足够数据区分偏好。挑选一张参考图，只改变一个变量复拍，在计划里写下观察。", 0
}
func buildGrowth(b studyBook, report photoReport) growthReport {
	var out growthReport
	out.favorites.count = report.Liked
	for _, s := range report.Stats {
		for i, name := range growthAxes {
			if s.Group == name {
				out.favorites.add(i, s.Name, s.Liked)
			}
		}
	}
	for _, n := range b.Dates {
		if n > 0 {
			out.days++
			out.completed += n
		}
	}
	for key, e := range b.Items {
		if e.Saved && !vaultHidden(e.Path) && !sensitivePending(key) {
			out.learned++
		}
	}
	var numeric photoNumeric
	seen := map[string]bool{}
	// A practice image reused as a reference in another project is still
	// the user's work. Do not let it bias both sides of the comparison.
	for _, own := range []bool{true, false} {
		for _, p := range b.Projects {
			for _, s := range p.Shots {
				if s.Own != own || s.Digest == "" || seen[s.Digest] || vaultHidden(s.Path) || sensitivePending(s.Digest) || viewerPending(s.Path) {
					continue
				}
				seen[s.Digest] = true
				g := &out.refs
				if own {
					g = &out.own
					if m, _ := shotMonth95(s.Captured); m != "" {
						out.captures++
					}
				}
				g.count++
				for i, v := range []string{s.Composition, s.Tone, s.Light, numeric.text(0, s.Focal), numeric.text(1, s.Aperture)} {
					g.add(i, v, 1)
				}
			}
		}
	}
	return out
}
func (u *studyUI) paintGrowth(dc uintptr) {
	r := buildGrowth(u.book, u.report)
	studyHdr(dc, 24, 115, 936, fmt.Sprintf("成长报告      %d 个计划   ·   学习清单 %d 张   ·   已练习 %d 天 / %d 次   ·   有拍摄时间的作品 %d 张", len(u.book.Projects), r.learned, r.days, r.completed, r.captures))
	box(dc, rect{20, 155, 940, 379}, studyCard, studyLine, 14)
	for j, g := range []*growthSet{&r.favorites, &r.refs, &r.own} {
		x := int32(158 + 259*j)
		studyLineText(dc, x, 168, x+250, fmt.Sprintf("%s   ·   %d 张", []string{"收藏与高分", "计划参考", "我的作品"}[j], g.count), studyMint)
		for i, name := range growthAxes {
			y := int32(205 + i*33)
			if j == 0 {
				studyLineText(dc, 38, y, 150, name, studyDim)
			}
			studyLineText(dc, x, y, x+250, g.summary(i), studyText)
		}
	}
	studyLineText(dc, 25, 387, 930, "最常见的特征及其张数 / 有记录的张数。构图、色调、光线为估计，焦距和光圈仅取 EXIF。计划按内容去重。", studyDim)
	studyLineText(dc, 25, 420, 930, "下一次拍摄", studyGold)
	studioWrap(dc, rect{25, 452, 739, 511}, r.advice(), studyText)
}
