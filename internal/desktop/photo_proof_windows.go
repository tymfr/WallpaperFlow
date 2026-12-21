package desktop

import (
	"fmt"
	"math"
	"photo-rotator/internal/photolab"
	"slices"
)

const (
	proofChoose = 22200 + iota
	proofStrength
	proofNote
	proofKind
	proofGrid
	proofReturn
)

func (u *studyUI) proofAction(id uintptr) error {
	if u.tab != idMasterPhoto {
		return nil
	}
	switch id {
	case proofChoose:
		return u.file(true)
	case proofStrength:
		u.proofMode = selected(u.controls[id])
	case proofNote:
		prev := u.mentor.page
		u.mentor.page = psFeedback
		defer func() { u.mentor.page = prev }()
		return u.mentorNote()
	case proofGrid:
		u.page(idPhotoGrid)
	case proofKind:
		u.mentor.scenic = !u.mentor.scenic
		v := 0
		if u.mentor.scenic {
			v = 1
		}
		setSelection(u.controls[psGenre], v)
	case proofReturn:
		u.page(psMentor)
	}
	return nil
}
func (u *studyUI) proofValues() string {
	g := photolab.MatchGrade(u.shot.rec.Vision, u.other.rec.Vision)
	return fmt.Sprintf(tr("试调  EV %+.2f   对比 %+.0f%%   冷暖 %+.0f   饱和 %+.0f%%"), g.EV, g.Contrast*100, g.Warmth*100, g.Saturation*100)
}
func (u *studyUI) isoAdvice() string {
	n := photolab.EquivalentISO(u.shot.rec.EXIF, u.planRetake())
	if n == 0 {
		return tr("自动 ISO")
	}
	return fmt.Sprintf(tr("同光线下约 ISO %d"), n)
}
func (u *studyUI) paintProof(dc uintptr) {
	ready := u.shot.valid() && u.other.valid()
	g := photolab.MatchGrade(u.shot.rec.Vision, u.other.rec.Vision)
	for i, orig := range []*studyShot{&u.shot, &u.other} {
		x := int32(20 + i*295)
		s := *orig
		heading := []string{tr("参考作品"), tr("我的作品")}[i]
		if s.preview != nil && s.valid() {
			im := *s.preview
			if u.proofMode == 3 {
				im.px = slices.Clone(im.px)
				photolab.Overlay(im.px, im.size.w, im.size.h, s.rec.Vision, photolab.LayerThirds|photolab.LayerContour|photolab.LayerLight, .81)
			} else if i == 1 && ready && u.proofMode > 0 {
				im.px = g.Proof(im.px, 50*u.proofMode)
				heading += fmt.Sprintf("  ·  %d%%", 50*u.proofMode)
			}
			s.preview = &im
		}
		studyHdr(dc, x+3, 108, x+281, heading)
		u.showShot(dc, &s, rect{x, 141, x + 283, 340}, false)
		meta := "EXIF  ·  —"
		if s.valid() && s.rec.EXIF.Summary() != "" {
			meta = s.rec.EXIF.Summary()
		}
		studyLineText(dc, x+1, 342, x+283, meta, studyDim)
	}
	box(dc, rect{610, 112, 940, 453}, studyCard, studyLine, 16)
	if !u.shot.valid() {
		studySide(dc, 135, tr("请先选择参考作品。"), studyGold)
		return
	}
	p := u.planRetake()
	name := tr("人像与主体")
	if p.Scenic {
		name = tr("风光与静物")
	}
	studyHdr(dc, 630, 124, 924, tr("参数建议")+"   /   "+name)
	kit := p.Kit.Camera + " · " + p.Kit.Lens
	if p.Example {
		kit = tr("示例器材 · 全画幅 24–105 mm F4")
	}
	studySide(dc, 161, kit, studyMint)
	studySide(dc, 189, fmt.Sprintf("%.3g mm    F%.2f    1/%d s", p.Setup.Focal, p.Setup.Aperture, p.Speed), studyText)
	studySide(dc, 216, u.isoAdvice(), studyText)
	if d, e := photolab.Simulate(p.Kit, p.Setup); e == nil {
		end := fmt.Sprintf("%.2f", d.Far)
		if math.IsInf(d.Far, 1) {
			end = "∞"
		}
		studySide(dc, 244, fmt.Sprintf(tr("景深估算  %.2f – %s m"), d.Near, end), studyGold)
	}
	if !ready {
		studyWrap(dc, 291, 440, tr("选择自己的练习照，将它与参考作品对照。试调仅作用于预览，原图保持不变。"))
		studyLineText(dc, 20, 395, 590, tr("顶部切换参考作品，下方选择自己的照片。"), studyMint)
		return
	}
	for i, v := range u.critique() {
		studySide(dc, 282+int32(i*53), v[0], studyMint)
		studySide(dc, 305+int32(i*53), v[1], studyDim)
	}
	studyLineText(dc, 22, 378, 597, u.proofValues(), studyGold)
	match := photolab.CompareStudy(u.shot.rec.Vision, u.other.rec.Vision)
	pos := tr("主体位置不明确")
	if match.Framing >= 0 {
		pos = fmt.Sprintf(tr("重心偏移  X %+.0f%%  Y %+.0f%%"), match.DX*100, match.DY*100)
	}
	studyLineText(dc, 22, 406, 597, pos+"    ·    "+tr("试调仅用于预览，原片不变。"), studyDim)
}
func init() {
	for zh, en := range map[string]string{
		"试调 50%": "Preview 50%", "试调 100%": "Preview 100%", "原片": "Original", "重心与构图": "Composition", "记录建议": "Save notes", "切换题材": "Genre", "构图图层": "Overlays", "试调  EV %+.2f   对比 %+.0f%%   冷暖 %+.0f   饱和 %+.0f%%": "EV %+.2f   Contrast %+.0f%%   Warmth %+.0f   Saturation %+.0f%%", "自动 ISO": "Auto ISO", "同光线下约 ISO %d": "Same light ~ ISO %d", "参考作品": "Reference", "我的作品": "My photo", "参数建议": "Suggested settings", "景深估算  %.2f – %s m": "Est. focus range %.2f – %s m", "顶部切换参考作品，下方选择自己的照片。": "Choose a reference above and your photo below.", "选择自己的练习照，将它与参考作品对照。试调仅作用于预览，原图保持不变。": "Choose your practice shot to compare with the reference. All changes are preview-only.", "主体位置不明确": "No clear subject", "重心偏移  X %+.0f%%  Y %+.0f%%": "Center shift X %+.0f%% Y %+.0f%%", "试调仅用于预览，原片不变。": "Preview only. Originals are untouched.",
	} {
		english[zh] = en
	}
}
