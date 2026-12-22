package desktop

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"photo-rotator/internal/photolab"
)

const (
	psResearch95 = 19420 + iota
	psSingle95
	psBatch95
	psPersonal95
	psMonth95
	psResearchRun95
	psPrior95
	psLater95
	psPractice95
	psCompare95
)

type researchState95 struct {
	mode   uintptr
	offset int
}

func openStudy95() error { return openPhotoStudio("", psResearch95) }
func (u *studyUI) setupResearch95(btn func(uintptr, uintptr, string, int32, int32, int32)) {
	btn(psResearch95, 0, "研究室", 780, 16, 76)
	for i, name := range []string{"单图研究", "喜欢的作品", "本人 >90", "月度复盘", "分析喜欢的", "‹ 上月", "下月 ›", "开始练习", "双图对比"} {
		btn(psSingle95+uintptr(i), psResearch95, name, 20+int32(i)*103, 470, 97)
	}
}

var researchAxes95 = [...]string{"构图", "光线", "色调", "风格", "焦距", "光圈", "ISO", "快门"}

type studyStats95 struct {
	n     int
	paths []string
	axes  [8]map[string]int
}

func (r *studyStats95) observe(i int, name string, n int) {
	if name == "" || n <= 0 {
		return
	}
	if r.axes[i] == nil {
		r.axes[i] = map[string]int{}
	}
	r.axes[i][name] += n
}
func (r *studyStats95) add(labels [13]string) {
	r.n++
	for i, k := range [...]int{0, 1, 2, 12, 4, 5, 8, 9} {
		r.observe(i, labels[k], 1)
	}
}
func researchLikes(r photoReport) studyStats95 {
	out := studyStats95{n: r.Liked}
	for _, s := range r.Stats {
		if i := slices.Index(researchAxes95[:], s.Group); i >= 0 {
			out.observe(i, s.Name, s.Liked)
		}
	}
	return out
}
func (r studyStats95) summary(i int) (total int, text string) {
	m := r.axes[i]
	names := make([]string, 0, len(m))
	for k, n := range m {
		names = append(names, k)
		total += n
	}
	if total == 0 {
		return 0, "暂无有效样本"
	}
	slices.SortFunc(names, func(a, b string) int { return cmp.Or(cmp.Compare(m[b], m[a]), strings.Compare(a, b)) })
	var out []string
	for _, k := range names[:min(len(names), 3)] {
		out = append(out, fmt.Sprintf("%s  %d 张 (%.0f%%)", k, m[k], 100*float64(m[k])/float64(total)))
	}
	return total, strings.Join(out, "      ·      ")
}

type studyMonth95 struct {
	month string
	growthSet
	paths []string
	days  map[string]bool
}

func shotMonth95(timestamp string) (string, string) {
	t, err := time.Parse("2006:01:02 15:04:05", strings.TrimSpace(timestamp))
	if err != nil {
		t, err = time.Parse(time.DateOnly, strings.TrimSpace(timestamp))
	}
	if err != nil || t.Year() < 1 {
		return "", ""
	}
	return t.Format("2006-01"), t.Format(time.DateOnly)
}
func researchMonths(b studyBook) ([]studyMonth95, int) {
	missing := 0
	seen := map[string]bool{}
	series := map[string]*studyMonth95{}
	var numeric photoNumeric
	for _, project := range b.Projects {
		for _, s := range project.Shots {
			if !s.Own || s.Digest == "" || seen[s.Digest] || vaultHidden(s.Path) || sensitivePending(s.Digest) || viewerPending(s.Path) {
				continue
			}
			seen[s.Digest] = true
			month, day := shotMonth95(s.Captured)
			if month == "" {
				missing++
				continue
			}
			p := series[month]
			if p == nil {
				p = &studyMonth95{month: month, days: map[string]bool{}}
				series[month] = p
			}
			p.days[day] = true
			p.paths = append(p.paths, s.Path)
			p.count++
			for i, v := range []string{s.Composition, s.Tone, s.Light, numeric.text(0, s.Focal), numeric.text(1, s.Aperture)} {
				p.add(i, v, 1)
			}
		}
	}
	months := make([]studyMonth95, 0, len(series))
	for _, m := range series {
		months = append(months, *m)
	}
	slices.SortFunc(months, func(a, b studyMonth95) int { return strings.Compare(b.month, a.month) })
	return months, missing
}
func (u *studyUI) researchAction95(id uintptr) error {
	state := &u.research95
	switch id {
	case psResearch95:
		u.page(psResearch95)
	case psSingle95, psBatch95, psPersonal95, psMonth95:
		state.mode = id
	case psResearchRun95:
		if state.mode != psPersonal95 {
			state.mode = psBatch95
		}
		return u.action(psLike)
	case psCompare95:
		u.page(psCritique85)
	case psPrior95, psLater95:
		months, _ := researchMonths(u.book)
		state.mode = psMonth95
		if id == psPrior95 {
			state.offset++
		} else {
			state.offset--
		}
		state.offset = max(0, min(state.offset, len(months)-1))
	case psPractice95:
		if state.mode == psMonth95 {
			months, _ := researchMonths(u.book)
			if len(months) == 0 {
				return errors.New("请先将有拍摄日期的照片加入灵感库，标记为「我的作品」。")
			}
			m := months[min(state.offset, len(months)-1)]
			r := buildGrowth(u.book, u.report)
			r.own = m.growthSet
			return u.practice(m.paths, r.exercise95())
		}
		if state.mode == psPersonal95 || state.mode == psBatch95 {
			if state.mode == psPersonal95 {
				var paths []string
				for _, path := range u.report.personal95.paths {
					if studyAllowed(path) {
						paths = append(paths, path)
					}
				}
				if len(paths) == 0 {
					return errors.New("请先给图库作品评分超过 90 分。")
				}
				return u.practice(paths, 0)
			}
			if len(u.report.Examples) == 0 {
				return errors.New("请先分析喜欢的作品。")
			}
			return u.practice(u.report.Examples, 0)
		}
		if !u.shot.valid() {
			return errors.New("请选择一张照片并等待分析。")
		}
		return u.practice([]string{u.shot.path}, u.lesson)
	}
	return nil
}

func (u *studyUI) paintResearch95(dc uintptr) {
	switch u.research95.mode {
	case psMonth95:
		u.paintMonth95(dc)
	case psBatch95, psPersonal95:
		personal := u.research95.mode == psPersonal95
		stats := u.report.personal95
		title := "本人评分 >90"
		if !personal {
			stats = researchLikes(u.report)
			title = "收藏或本人评分 ≥90"
		}
		studyHdr(dc, 24, 111, 933, fmt.Sprintf("批量研究   ·   %s   /   已分析 %d 张   ·   每项展示前三种", title, stats.n))
		box(dc, rect{20, 146, 940, 416}, studyCard, studyLine, 12)
		for i, name := range researchAxes95 {
			y := int32(154 + i*32)
			n, text := stats.summary(i)
			studyLineText(dc, 38, y, 116, name, studyMint)
			studyLineText(dc, 132, y, 266, fmt.Sprintf("有效 %d / %d", n, stats.n), studyDim)
			studyLineText(dc, 271, y, 930, text, studyText)
		}
		studyLineText(dc, 24, 425, 935, "按内容去重。比例按该项有效样本计算。构图、光线、色调为估计，风格来自标签。缺失 EXIF 不计入相应参数。", studyGold)
	default:
		u.paintSingle95(dc)
	}
}

func (u *studyUI) paintMonth95(dc uintptr) {
	months, missing := researchMonths(u.book)
	if len(months) == 0 {
		studyHdr(dc, 30, 160, 930, "建立你的月度作品档案")
		studyLineText(dc, 30, 212, 930, "在灵感库新建计划，分别加入「参考图」和「我的作品」。只有自己的作品按 EXIF 拍摄日期归入月份。", studyText)
		studyLineText(dc, 30, 254, 930, fmt.Sprintf("未记录有效拍摄日期 %d 张，可在成长报告中查看全部作品。", missing), studyGold)
		return
	}
	i := min(u.research95.offset, len(months)-1)
	m := months[i]
	r := buildGrowth(u.book, u.report)
	r.own = m.growthSet
	studyHdr(dc, 22, 111, 938, fmt.Sprintf("我的作品   /   %s    ·    拍摄 %d 天    ·    %d 张    ·    未归月 %d 张", m.month, len(m.days), m.count, missing))
	box(dc, rect{20, 150, 940, 355}, studyCard, studyLine, 12)
	titles := []string{"本月", "上一个有作品的月份", "参考作品（全部）"}
	sets := []growthSet{m.growthSet, {}, r.refs}
	if i+1 < len(months) {
		titles[1] = months[i+1].month
		sets[1] = months[i+1].growthSet
	}
	for j, s := range sets {
		x := int32(148 + j*263)
		studyLineText(dc, x, 160, x+252, titles[j], studyMint)
		for k, name := range growthAxes {
			y := int32(193 + k*31)
			if j == 0 {
				studyLineText(dc, 38, y, 144, name, studyDim)
			}
			studyLineText(dc, x, y, x+251, s.summary(k), studyText)
		}
	}
	studyLineText(dc, 25, 364, 936, "按有效拍摄月份切换。主项次数 / 有效样本，少于三张或并列时不推断偏好。构图、色调和光线为估计。", studyDim)
	studioWrap(dc, rect{25, 399, 932, 460}, "下次练习    "+r.advice(), studyGold)
}

func singleResearch95(r photoRecord, lighting string) []string {
	v, e := r.Vision, r.EXIF
	camera := strings.Trim(strings.Join([]string{e.Camera, e.Lens}, "    "), " ")
	if camera == "" {
		camera = "机身和镜头未记录"
	}
	subject := "主体不明确，请对照原图检查背景干扰。"
	if v.Confidence >= .25 {
		subject = fmt.Sprintf("估计主体重心 (%.0f%%, %.0f%%)，留白 %.0f%%。", v.X*100, v.Y*100, v.Space*100)
	}
	depth := "拍摄距离或画幅未知，不能确定实际景深。"
	if e.Aperture > 0 {
		depth = fmt.Sprintf("F%.3g，固定焦距与距离，试收小一档比较背景细节。", e.Aperture)
	}
	if lighting == "" {
		lighting = "人物姿态待复核，试比较眼线、肩线和手部位置。"
	}
	edit := "试微调白平衡，比较中性色与背景。"
	switch {
	case v.Highlights > .08:
		edit = "尝试压低高光，检查亮部纹理是否仍有层次。"
	case v.Shadows > .18:
		edit = "轻提阴影，检查暗部细节和噪点。"
	case v.Contrast < .22:
		edit = "用轻微 S 曲线比较反差，观察暗部和高光。"
	}
	return []string{"文件记录    " + camera, studyMeta(r), "画面推测    " + v.Composition + "   ·   " + v.Tone, subject,
		fmt.Sprintf("%s，暗部 %.0f%%，高光 %.0f%%。亮区不能确定灯位。", v.Light, v.Shadows*100, v.Highlights*100),
		lighting, "景深    " + depth, "后期    " + edit}
}
func (u *studyUI) paintSingle95(dc uintptr) {
	u.showShot(dc, &u.shot, rect{20, 112, 435, 456}, false)
	box(dc, rect{446, 112, 940, 456}, studyCard, studyLine, 12)
	if !u.shot.valid() {
		studyHdr(dc, 463, 137, 930, "选择照片并等待本地分析")
		return
	}
	r := u.shot.rec
	for i, line := range singleResearch95(r, u.lighting) {
		color := uintptr(studyText)
		if i == 0 || i == 2 {
			color = studyMint
		}
		studyLineText(dc, 462, int32(120+i*31), 929, line, color)
	}
	studyLineText(dc, 462, 372, 929, "复拍方案   ·   可在「光影与色彩」单独分析眼线与受光", studyGold)
	studioWrap(dc, rect{462, 399, 926, 454}, photolab.Explain(r.EXIF, r.Vision), studyText)
}
