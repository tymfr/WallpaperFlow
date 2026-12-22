package desktop

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"photo-rotator/internal/photolab"
)

const (
	psCritique85 = 22480 + iota
	psChoose85
	psSwap85
	psGenre85
	psChecklist85
	psAdjust85
	psSeries85
)

func (u *studyUI) setupCritique85(btn func(uintptr, uintptr, string, int32, int32, int32)) {
	btn(psCritique85, idMasterPhoto, iqText("双图点评", "Critique"), 811, 466, 129)
	btn(psChoose85, psCritique85, iqText("选择右图", "Right photo"), 20, 467, 134)
	btn(psSwap85, psCritique85, iqText("交换左右", "Swap"), 164, 467, 118)
	btn(psGenre85, psCritique85, iqText("切换题材", "Genre"), 292, 467, 120)
	btn(psAdjust85, psCritique85, iqText("试调对比", "Adjust"), 422, 467, 128)
	btn(psSeries85, psCritique85, iqText("焦段与光圈", "Lens stats"), 560, 467, 154)
	btn(psChecklist85, psCritique85, iqText("存复拍清单到灵感库", "Save checklist"), 724, 467, 216)
}

// Single-image advice remains available before a second photo is loaded.
// Values are thumbnail measurements, never inferred camera settings.
func critique85(v photolab.Vision) [3]string {
	frame := iqText("重心不明确，沿边缘检查干扰物。", "Check frame edges manually.")
	if v.Confidence > 0 {
		switch {
		case v.X < .13 || v.X > .87 || v.Y < .13 || v.Y > .87:
			frame = iqText("重心靠边，试着为主体多留一点空间。", "Try more room at the edges.")
		case v.Space < .12:
			frame = iqText("留白较少，退半步对比背景。", "Step back for more breathing room.")
		case v.Space > .55:
			frame = iqText("留白较多，试着靠近主体再拍。", "Try a tighter frame.")
		default:
			frame = iqText("对比居中和三分构图，留意视线方向。", "Compare center and thirds.")
		}
	}
	color := iqText("保留主色，检查背景的高饱和区域。", "Check saturated distractions.")
	if v.Saturation < .2 {
		color = iqText("色彩克制，可用明暗分开主体和背景。", "Use contrast to separate tones.")
	} else if v.Saturation > .65 {
		color = iqText("颜色鲜明，检查高饱和区域是否丢细节。", "Inspect detail in saturated areas.")
	}
	light := iqText("明暗较均衡，试拍侧光观察立体感。", "Try side light to reveal shape.")
	switch {
	case v.Highlights > .025 && v.Shadows > .06:
		light = iqText("两端较重，试包围曝光或补光。", "Bracket exposures or add fill.")
	case v.Highlights > .025:
		light = iqText("亮部集中，试减 1/3 EV 后查看直方图。", "Try −1/3 EV and check highlights.")
	case v.Shadows > .06 || v.Brightness < .28:
		light = iqText("暗部较多，试用反光板补光。", "Try fill light for dark areas.")
	case v.Contrast < .12:
		light = iqText("反差柔和，可借侧光突出轮廓。", "Try side light to reveal edges.")
	}
	return [3]string{frame, color, light}
}

func (u *studyUI) critiqueReady85() bool {
	return u.shot.valid() && u.other.valid() && u.shot.rec.Digest != u.other.rec.Digest
}

// Rank the next experiment by the largest measured gap. Avoid presenting
// the per-axis similarity as a judgement of the photographer's skill.
func (u *studyUI) priority85() string {
	if !u.critiqueReady85() {
		return iqText("参考图建议", "Reference advice")
	}
	d := photolab.CompareStudy(u.shot.rec.Vision, u.other.rec.Vision)
	names := [3]string{tr("构图"), tr("色彩"), tr("光影")}
	scores := [3]int{d.Framing, d.Color, d.Light}
	weakest := 1
	for i, n := range scores {
		if n >= 0 && n < scores[weakest] {
			weakest = i
		}
	}
	if scores[weakest] >= 95 {
		return iqText("整体接近 · 复查细节", "Close match · Check details")
	}
	return iqText("优先练习 · ", "Practice · ") + names[weakest]
}
func (u *studyUI) critiqueLines85() [3][2]string {
	v := u.shot.rec.Vision
	if u.critiqueReady85() {
		pair := u.critique()
		for i := range pair {
			pair[i][1] = strings.ReplaceAll(pair[i][1], "练习照", "右图")
		}
		return pair
	}
	frame := iqText("构图 · 重心不明确", "Framing · Uncertain")
	if v.Confidence > 0 {
		frame = fmt.Sprintf(iqText("构图 · 留白约 %.0f%%", "Framing · Space %.0f%%"), 100*v.Space)
	}
	advises := critique85(v)
	return [3][2]string{
		{frame, advises[0]},
		{fmt.Sprintf(iqText("色彩 · 饱和度 %.0f%%", "Color · Saturation %.0f%%"), v.Saturation*100), advises[1]},
		{fmt.Sprintf(iqText("光影 · 亮部 %.1f%% / 暗部 %.1f%%", "Light · Bright %.1f%% / dark %.1f%%"), v.Highlights*100, v.Shadows*100), advises[2]},
	}
}

func (u *studyUI) makeChecklist85(now time.Time) (inspirationProject, error) {
	var p inspirationProject
	if !u.shot.valid() || !studyAllowed(u.shot.path) || sensitivePending(u.shot.rec.Digest) {
		return p, errLocalOnly
	}
	if u.other.path != "" && (!u.other.valid() || !studyAllowed(u.other.path) || sensitivePending(u.other.rec.Digest)) {
		return p, errLocalOnly
	}
	r := u.shot.rec
	r.Path = u.shot.path
	if err := p.link(r, false, now); err != nil {
		return p, err
	}
	gear, field := u.retake(), u.fieldAdvice()
	voice := u.critiqueLines85()
	old := iqText("参考图 EXIF 未记录曝光参数", "Reference · No exposure EXIF")
	if s := r.EXIF.Summary(); s != "" {
		old = "EXIF · " + s
	}
	// The right-hand photo may be a second reference. Do not label it as
	// the user's own work or include it in their growth metrics.
	p.Fields = [8]string{
		iqText("复拍 · ", "Retake · ") + filepath.Base(r.Path),
		"□ " + voice[0][1] + "   " + gear[2],
		"□ " + field[1] + "   " + voice[1][1],
		"□ " + field[2],
		"□ " + gear[3],
		old + "    □ " + gear[0] + "   " + gear[1],
		"□ " + field[0],
		"□ " + u.priority85() + "   " + voice[2][1] + "   " + field[4],
	}
	if u.critiqueReady85() {
		p.Fields[7] += "   " + iqText("对照图 ", "Compared with ") + filepath.Base(u.other.path)
	}
	return p, nil
}

func (u *studyUI) saveChecklist85() error {
	u.mentor.reload()
	p, err := u.makeChecklist85(time.Now())
	if err != nil {
		return err
	}
	i := len(u.book.Projects)
	for j, prior := range u.book.Projects {
		if len(prior.Shots) == 1 && prior.Shots[0].Digest == p.Shots[0].Digest && prior.Fields == p.Fields {
			i = j
			break
		}
	}
	if i == len(u.book.Projects) {
		if err := u.book.changeProject(i, p, false); err != nil {
			return err
		}
	}
	u.inspiration.index = i
	u.page(psInspire)
	u.notice = iqText("已保存复拍清单。可编辑计划，右图未标为个人作品。", "Saved. Edit the plan here. Only the reference was linked.")
	return nil
}

func (u *studyUI) critiqueAction85(id uintptr) error {
	if id == psCritique85 {
		u.page(psCritique85)
		return nil
	}
	if u.tab != psCritique85 {
		return nil
	}
	switch id {
	case psChoose85:
		return u.file(true)
	case psSwap85:
		if !u.critiqueReady85() || !studyAllowed(u.shot.path) || !studyAllowed(u.other.path) {
			return errors.New(iqText("请先选两张不同的照片。", "Select two different photos."))
		}
		left := u.shot
		u.selectShot(u.other.path)
		if photoStudio == u {
			u.other = left
		}
	case psGenre85:
		u.mentor.scenic = !u.mentor.scenic
		if u.mentor.scenic {
			setSelection(u.controls[psGenre], 1)
		} else {
			setSelection(u.controls[psGenre], 0)
		}
	case psChecklist85:
		return u.saveChecklist85()
	case psAdjust85:
		u.page(idMasterPhoto)
	case psSeries85:
		for i, group := range photoGroups {
			if group == "焦距" {
				setSelection(u.controls[psGroup], i)
				u.group = group
				u.statPage = 0
				u.page(idPhotoProfile)
				u.collectStats("")
				u.notice = iqText("可切换至光圈。只统计原片有记录的样本。", "Select aperture here. Uses recorded EXIF only.")
				return nil
			}
		}
	}
	return nil
}

func (u *studyUI) paintCritique85(dc uintptr) {
	for i, shot := range []*studyShot{&u.shot, &u.other} {
		x := int32(20 + i*286)
		head := []string{iqText("A  参考图", "A  Reference"), iqText("B  对照图", "B  Comparison")}[i]
		if shot.path != "" {
			head += "   ·   " + filepath.Base(shot.path)
		}
		studyHdr(dc, x+1, 108, x+275, head)
		u.showShot(dc, shot, rect{x, 143, x + 275, 323}, false)
		if !shot.valid() {
			continue
		}
		meta := shot.rec.EXIF.Summary()
		if meta == "" {
			meta = iqText("未记录", "Unavailable")
		}
		studyLineText(dc, x+2, 327, x+275, "EXIF   "+meta, studyMint)
		v := shot.rec.Vision
		caption := iqText("重心不明确", "No clear center")
		if v.Confidence > 0 {
			caption = fmt.Sprintf(iqText("重心 %.0f%% × %.0f%%    留白 %.0f%%", "Center %.0f%% × %.0f%%   Space %.0f%%"), 100*v.X, 100*v.Y, 100*v.Space)
		}
		studyLineText(dc, x+2, 352, x+275, caption, studyText)
		studyLineText(dc, x+2, 376, x+275, fmt.Sprintf(iqText("亮度 %.0f%%    饱和度 %.0f%%", "Brightness %.0f%%   Saturation %.0f%%"), 100*v.Brightness, 100*v.Saturation), studyDim)
	}
	box(dc, rect{595, 115, 940, 451}, studyCard, studyLine, 16)
	if !u.shot.valid() {
		studyLineText(dc, 611, 142, 925, iqText("先从上方选择参考图。", "Choose a reference above."), studyMint)
		return
	}
	studyHdr(dc, 611, 121, 925, u.priority85())
	for i, line := range u.critiqueLines85() {
		y := int32(156 + i*57)
		studyLineText(dc, 611, y, 925, line[0], studyMint)
		studyLineText(dc, 611, y+24, 925, line[1], studyText)
	}
	box(dc, rect{611, 332, 925, 333}, studyLine, studyLine, 0)
	plan := u.retake()
	kind := iqText("人像", "Portrait")
	if u.mentor.scenic {
		kind = iqText("风光", "Scenery")
	}
	studyLineText(dc, 611, 342, 925, kind+"   ·   "+plan[0], studyGold)
	studyLineText(dc, 611, 369, 925, plan[1], studyText)
	studyLineText(dc, 611, 396, 925, u.fieldAdvice()[1], studyDim)
	tip := iqText("选右图即可比较构图、色彩和光影。", "Choose a second photo to compare.")
	if u.critiqueReady85() {
		d := photolab.CompareStudy(u.shot.rec.Vision, u.other.rec.Vision)
		tip = fmt.Sprintf(iqText("右图相对左图   亮度 %+.0f   饱和度 %+.0f   ·   右侧为相似度", "B vs A   Brightness %+.0f   Saturation %+.0f   ·   Similarity on right"), math.Round(d.Brightness*100), math.Round(d.Saturation*100))
	} else if u.other.valid() {
		tip = iqText("内容相同，当前仅点评参考图。", "Identical photos. Showing reference advice.")
	}
	studyLineText(dc, 21, 417, 588, tip, studyGold)
}
