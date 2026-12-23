package desktop

import (
	"fmt"
	"slices"
	"strings"
)

func (u *studyUI) refreshReport() bool {
	r := photoLibraryReport()
	if len(r.Stats) > 0 && len(u.report.Stats) > 0 && &r.Stats[0] == &u.report.Stats[0] {
		return false
	}
	if r.personal95.n == u.report.personal95.n && r.Count == u.report.Count && r.Liked == u.report.Liked && slices.Equal(r.Stats, u.report.Stats) && slices.Equal(r.Trend, u.report.Trend) && slices.Equal(r.Examples, u.report.Examples) {
		return false
	}
	var chosen string
	if u.exampleIndex < len(u.rows) {
		chosen = u.rows[u.exampleIndex].Name
	}
	u.report = r
	u.collectStats(chosen)
	return true
}
func (u *studyUI) updateStats() { u.collectStats("") }
func (u *studyUI) collectStats(chosen string) {
	u.exampleIndex = 0
	var rows []photoStat
	for _, s := range u.report.Stats {
		if s.Group == u.group {
			if chosen != "" && s.Name == chosen {
				u.statPage = len(rows) / 6
				u.exampleIndex = len(rows) % 6
			}
			rows = append(rows, s)
		}
	}
	pages := max(1, (len(rows)+5)/6)
	u.statPage = (u.statPage + pages) % pages
	beg := u.statPage * 6
	u.rows = rows[beg:min(len(rows), beg+6)]
	u.selectExamples()
}
func (u *studyUI) selectExamples() {
	u.examples = nil
	if u.exampleIndex < len(u.rows) {
		s := u.rows[u.exampleIndex]
		u.examples = photoLibraryExamples(s.Group, s.Name)
	}
}
func studyRatio(n, d int) float64 {
	if d <= 0 {
		return 0
	}
	return float64(n) / float64(d)
}
func (u *studyUI) paintReport(dc uintptr) {
	box(dc, rect{20, 112, 598, 509}, studyCard, studyLine, 16)
	studyLineText(dc, 297, 138, 495, fmt.Sprintf("第 %d 页    ·    点击行选作品", u.statPage+1), studyDim)
	studyLineText(dc, 40, 177, 250, "分类   /   按喜欢数排列", studyDim)
	studyLineText(dc, 267, 177, 417, "喜欢占比", studyMint)
	studyLineText(dc, 420, 177, 575, "已分析图库占比", studyGold)
	if len(u.rows) == 0 {
		label(dc, rect{24, 247, 590, 292}, "暂时没有这项记录", boldFont, studyText, 1)
		label(dc, rect{24, 289, 590, 337}, "可分析更多作品。缺少参数或标签的照片不参与本项统计。", smallFont, studyDim, 1)
	}
	for i, s := range u.rows {
		y := int32(207 + 43*i)
		if i == u.exampleIndex {
			box(dc, rect{31, y, 587, y + 40}, studyRaised, studyLine, 9)
		}
		studyLineText(dc, 40, y+8, 256, s.Name, studyText)
		for j, pair := range [][2]int{{s.Liked, s.LikedTotal}, {s.Count, s.Total}} {
			color := []uintptr{studyMint, studyGold}[j]
			x := int32(267 + j*153)
			ratio := studyRatio(pair[0], pair[1])
			cap := "—"
			if pair[1] > 0 {
				cap = fmt.Sprintf("%.0f%%   %d / %d", 100*ratio, pair[0], pair[1])
			}
			studyLineText(dc, x, y+2, x+148, cap, color)
			box(dc, rect{x, y + 29, x + 131, y + 33}, studyLine, studyLine, 2)
			if ratio > 0 {
				box(dc, rect{x, y + 29, x + max(2, int32(131*ratio)), y + 33}, color, color, 2)
			}
		}
	}
	studyLineText(dc, 40, 473, 580, "已按内容去重   ·   仅计有记录的照片   ·   焦距为实际焦距", studyDim)
	studySide(dc, 124, fmt.Sprintf("喜欢 %d 张    /    已分析 %d 张", u.report.Liked, u.report.Count), studyMint)
	studyWrap(dc, 247, 317, "喜欢包括收藏及本人评分 ≥ 90 的作品。分析全库后再比较偏好，仅分析喜欢的照片会使两组分布重合。")
	studySide(dc, 319, "按入库月份 · 过半色调", studyGold)
	for i, txt := range u.report.Trend[:min(3, len(u.report.Trend))] {
		studySide(dc, 344+int32(i)*23, strings.ReplaceAll(strings.ReplaceAll(txt, " 入库 · 喜欢 ", "  ♥"), " 张 · ", "  "), studyDim)
	}
	studySide(dc, 418, fmt.Sprintf("本行有 %d 张代表作", len(u.examples)), studyMint)
}
