package desktop

import (
	"cmp"
	"fmt"
	"photo-rotator/internal/photolab"
	"slices"
	"strings"
)

const (
	workTools = 29100 + iota
	workCull
	workGrid
	workKit
	workBoard
	workPrev
	workNext
	workSimilar
)

// These same labels and commands drive the single-photo toolbar and Ctrl+K.
var shotTools = []navItem{
	{idPhotoData, "拍摄参数"}, {idPhotoGrid, "裁剪与构图"}, {idPhotoLight, "光影与色彩"},
	{idMasterPhoto, "摄影诊断"}, {idPhotoSim, "模拟曝光与布光"}, {idPhotoDiff, "对比照片"}, {idPhotoNotes, "摄影笔记"},
}
var tools13 = []struct {
	id   uintptr
	name string
}{
	{idMentor105, "摄影导师报告"}, {psResearch95, "作品与月度复盘"}, {idPhotoProfile, "风格与器材统计"}, {idPhotoGear, "我的器材"}, {psShoot110, "机位与拍摄卡"}, {psCritique85, "双图点评"}, {psList, "学习清单"}, {idPhotoPlan, "学习计划"}, {idPhotoDaily, "每日一课"}, {hub18, "项目交付"}, {idJourney110, "随身摄影档案"},
}

func toolNames13() []string {
	a := []string{"更多工具"}
	for _, t := range tools13 {
		a = append(a, t.name)
	}
	return a
}

func review13(v photolab.Vision) [3]string {
	focus := "没有明显的视觉重心。先按拍摄意图确定主体。"
	if v.Confidence > 0 {
		focus = fmt.Sprintf("视觉重心在%s。点「定位重心」核对是否符合你的意图。", [3][3]string{{"左上方", "上方", "右上方"}, {"左侧", "中央", "右侧"}, {"左下方", "下方", "右下方"}}[min(2, max(0, int(v.Y*3)))][min(2, max(0, int(v.X*3)))])
	}
	light := fmt.Sprintf("高光 %.0f%%，暗部 %.0f%%。放大检查重要区域的纹理。", 100*v.Highlights, 100*v.Shadows)
	if v.Highlights > .12 {
		light = fmt.Sprintf("高光约 %.0f%%。检查亮处细节，必要时尝试压低高光。", 100*v.Highlights)
	} else if v.Shadows > .3 {
		light = fmt.Sprintf("暗部约 %.0f%%。若主体偏暗，尝试局部提亮。", 100*v.Shadows)
	}
	framing := "试试 4:5 裁剪，对比画面边缘是否更干净。"
	if v.Confidence > 0 && (v.X < .2 || v.X > .8 || v.Y < .2 || v.Y > .8) {
		framing = "重心靠近边缘。试裁时留意主体是否被切断。"
	}
	return [3]string{focus, light, framing}
}
func (u *studyUI) paintReview13(dc uintptr) {
	origin15(dc, 0, 0)
	b := rect{20, 112, 683 + u.layout.dx, 506 + u.layout.dy}
	shot := u.reviewShot15()
	u.showShot(dc, &shot, b, false)
	origin15(dc, u.layout.dx, u.layout.dy/2)
	box(dc, rect{693, 112, 940, 506}, studyCard, studyLine, 14)
	if !u.shot.valid() {
		studyHdr(dc, 709, 135, 927, "看图")
		studioWrap(dc, rect{709, 185, 922, 407}, "选择照片查看构图、明暗和裁剪建议。也可以进入选片，逐组比较连拍。", studyDim)
		return
	}
	meta := studyMeta(u.shot.rec)

	studyLineText(dc, 709, 117, 928, photoReview(u.shot.path).label(), studyGold)
	studioWrap(dc, rect{709, 141, 925, 184}, meta, studyText)
	v := u.shot.rec.Vision
	lines := review13(v)
	if u.layout.spot != 0 {
		lines[1] = spotNotes18[u.layout.spot]
	}
	for i, line := range lines {
		y := int32(185 + i*70)
		studyLineText(dc, 709, y, 928, []string{"构图 · 视觉重心", "光影 · 明暗分布", "裁剪建议"}[i], studyMint)
		studioWrap(dc, rect{709, y + 23, 925, y + 69}, line, studyText)
	}

	origin15(dc, 0, 0)
	if im := shot.preview; im != nil && im.size.w > 0 && v.Confidence > 0 && u.insight != 0 {
		_, to := renderLayout(im.size, renderSize{int(b.Right - b.Left), int(b.Bottom - b.Top)}, "fit")
		x, y := b.Left+int32(to.x+int(v.X*float64(to.w))), b.Top+int32(to.y+int(v.Y*float64(to.h)))
		studyOutline(dc, rect{x - 10, y - 10, x + 10, y + 10}, studyGold)
	}
}

type board13 struct {
	drag     int
	filtered bool
	shots    []inspirationShot
	start    int
	images   [6]*studyImage
	loading  [6]<-chan *studyImage
	similar  bool
}

func match13(s inspirationShot, v photolab.Vision) int {
	score := 0
	if s.Tone != "" && s.Tone == v.Tone {
		score++
	}
	if s.Light != "" && s.Light == v.Light {
		score++
	}
	if s.Composition != "" && s.Composition == v.Composition {
		score++
	}
	return score
}
func (u *studyUI) boardAction13(id uintptr) {
	b := &u.board
	switch id {
	case workBoard, workSimilar, search15:
		q := ""
		if id == search15 {
			q = strings.TrimSpace(editText(u.controls[query15]))
		} else {
			setText(u.controls[query15], "")
		}
		similar := id == workSimilar && !b.similar
		if similar && !u.shot.valid() {
			u.notice = "请先打开一张照片。"
			return
		}
		*b = board13{similar: similar, filtered: id == search15 || similar}
		for i, p := range u.book.Projects {
			if id != search15 && !similar && i != u.inspiration.index {
				continue
			}
			for _, s := range p.Shots {
				if !boardMatches15(q, p, s) || s.Own || sensitivePending(s.Digest) || !studyAllowed(s.Path) {
					continue
				}
				if similar && (s.Digest == u.shot.rec.Digest || match13(s, u.shot.rec.Vision) == 0) {
					continue
				}
				b.shots = append(b.shots, s)
			}
		}
		if similar {
			slices.SortStableFunc(b.shots, func(a, c inspirationShot) int {
				return cmp.Compare(match13(c, u.shot.rec.Vision), match13(a, u.shot.rec.Vision))
			})
		}
	case workNext:
		if b.start+6 < len(b.shots) {
			b.start += 6
		}
	case workPrev:
		b.start = max(0, b.start-6)
	}
	b.images = [6]*studyImage{}
	b.loading = [6]<-chan *studyImage{}
	setText(u.controls[workSimilar], map[bool]string{true: "返回当前计划", false: "跨计划找相似"}[b.similar])
	u.page(workBoard)
	if !b.filtered {
		u.notice = "拖动两张参考图可交换顺序。点击照片查看。"
	}
	u.pollBoard13()
}
func (u *studyUI) pollBoard13() bool {
	b := &u.board
	changed := false
	for i, s := range b.shots[b.start:min(b.start+6, len(b.shots))] {
		if b.images[i] != nil {
			continue
		}
		if sensitivePending(s.Digest) || !studyAllowed(s.Path) {
			b.images[i] = &studyImage{}
			continue
		}
		if b.loading[i] == nil {
			b.loading[i] = studyPreviewSized(s.Path, renderSize{290, 135})
		}
		select {
		case b.images[i] = <-b.loading[i]:
			changed = true
		default:
		}
	}
	return changed
}
func boardTile13(i int) rect {
	x, y := int32(20+i%3*310), int32(158+i/3*177)
	return rect{x, y, x + 300, y + 142}
}
func (u *studyUI) paintBoard13(dc uintptr) {
	b := &u.board
	title := ""
	if len(b.shots) == 0 {
		title = "没有匹配的参考图。清空搜索词再搜索，或在灵感计划中添加参考图。"
		if b.similar {
			title = "其他参考图中没有相同的构图、光线或色调。"
		}
	}
	studyLineText(dc, 620, 120, 785, fmt.Sprintf("%d 张 · 第 %d 页", len(b.shots), 1+b.start/6), studyMint)
	if len(b.shots) == 0 {
		studyLineText(dc, 125, 280, 900, title, studyDim)
	}
	for i, s := range b.shots[b.start:min(b.start+6, len(b.shots))] {
		r := boardTile13(i)
		box(dc, r, studyWell, studyLine, 10)
		if sensitivePending(s.Digest) || !studyAllowed(s.Path) {
			continue
		}
		im := b.images[i]
		if im != nil && len(im.px) > 0 {
			drawViewerFit(dc, r, im.size, im.px)
		} else if im != nil {
			label(dc, r, "无法读取", font, studyDim, 1)
		}
		studyLineText(dc, r.Left, r.Bottom+2, r.Right, s.Composition+" · "+s.Light+" · "+s.Tone, studyDim)
	}
}
func (u *studyUI) boardClick13(x, y int32) {
	b := &u.board
	for i, s := range b.shots[b.start:min(b.start+6, len(b.shots))] {
		r := boardTile13(i)
		if x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom && studyAllowed(s.Path) && !sensitivePending(s.Digest) {
			u.selectShot(s.Path)
			u.page(idPhotoStudio)
			return
		}
	}
}
