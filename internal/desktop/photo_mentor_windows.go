package desktop

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"photo-rotator/internal/photolab"
)

const (
	psMentor = 18860 + iota
	psRetake
	psField
	psFeedback
	psAssignment
	psRemember
	psGenre
)

type mentorPanel struct {
	page               uintptr
	scenic, unreadable bool
	gear               coachGear
}

func openPhotoMentor() error { return openPhotoStudio("", psMentor) }

// Use only existing catalog labels. The photographer can override the
// suggested scene for each reference without changing the catalog.
func (u *studyUI) chooseGenre(path string) {
	u.mentor.scenic = false
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		if r := c.rows[catKey(path)]; r != nil {
			switch photoTheme(r) {
			case "自然风光", "城市建筑", "夜色暮光", "静物美食":
				u.mentor.scenic = true
			}
		}
		c.mu.RUnlock()
	}
	choice := 0
	if u.mentor.scenic {
		choice = 1
	}
	setSelection(u.controls[psGenre], choice)
}

func (m *mentorPanel) reload() {
	g, e := loadCoachGear()
	m.unreadable = e != nil
	m.gear = g
	if m.page == 0 {
		m.page = psRetake
	}
}

func (u *studyUI) mentorAction(id uintptr) error {
	m := &u.mentor
	if id == psMentor {
		u.page(psMentor)
		return nil
	}
	if u.tab != psMentor {
		return nil
	}
	switch id {
	case psRetake, psField, psFeedback:
		m.page = id
	case psGenre:
		m.scenic = selected(u.controls[psGenre]) == 1
	case psAssignment:
		if !u.shot.valid() {
			return fmt.Errorf("%s", tr("请先选择参考作品。"))
		}
		m.page = psFeedback
		return u.file(true)
	case psRemember:
		return u.mentorNote()
	}
	return nil
}

// Append through the existing protected study book, keeping manual notes
// byte-for-byte. A failed write leaves both the edit and the book untouched.
func (u *studyUI) mentorNote() error {
	if !u.shot.valid() || !studyAllowed(u.shot.path) || sensitivePending(u.shot.rec.Digest) {
		return errLocalOnly
	}
	var lines []string
	if u.mentor.page == psFeedback {
		if !u.other.valid() || !studyAllowed(u.other.path) || sensitivePending(u.other.rec.Digest) {
			return fmt.Errorf("%s", tr("请先选择练习照片。"))
		}
		if u.other.rec.Digest == u.shot.rec.Digest {
			return fmt.Errorf("%s", tr("两张照片内容相同，请选择另一张作业。"))
		}
		lines = append(lines, tr("作业点评")+" · "+filepath.Base(u.other.path))
		if u.tab == idMasterPhoto {
			lines = append(lines, u.proofValues(), tr("参数建议")+" · "+u.retake()[1]+" · "+u.isoAdvice())
		}
		for _, pair := range u.critique() {
			lines = append(lines, pair[0]+" · "+pair[1])
		}
	} else {
		plan := u.retake()
		lines = append(lines, tr("复拍方案"), plan[0], plan[1], fmt.Sprintf(tr("建议对焦距离 %.3g m · 按现场光线调整快门"), u.planRetake().Setup.Distance), plan[2], plan[3])
		lines = append(lines, u.fieldAdvice()...)
	}
	return u.appendGuidance(strings.Join(lines, "\r\n"))
}
func (u *studyUI) appendGuidance(block string) error {
	key := u.shot.rec.Digest
	e := u.book.Items[key]
	if strings.HasSuffix(e.Text, block) {
		u.notice = tr("笔记已包含本次建议。")
		return nil
	}
	if e.Text != "" {
		e.Text += "\r\n\r\n"
	}
	e.Text += time.Now().Format(time.DateOnly) + "   " + block
	if len([]rune(e.Text)) > 6000 {
		return errStudySave
	}
	e.Path = u.shot.path
	e.Lesson = u.lesson
	if err := u.book.update(key, e, time.Now()); err != nil {
		return err
	}
	u.binding = true
	setText(u.controls[psEdit], e.Text)
	u.binding = false
	u.notice = tr("已追加到参考作品的练习笔记。")
	return nil
}

func (u *studyUI) planRetake() photolab.Retake {
	return photolab.PlanRetake(u.shot.rec.EXIF, u.shot.rec.Vision, u.mentor.gear.Kits, u.mentor.scenic)
}

func (u *studyUI) retake() [4]string {
	p := u.planRetake()
	k, s := p.Kit, p.Setup
	gear := tr("我的器材") + " · " + k.Camera + " / " + k.Lens
	if p.Example {
		gear = tr("示例器材 · 全画幅 24–105 mm F4")
		if u.mentor.unreadable {
			gear = tr("器材读取失败，暂用示例镜头。")
		}
	}
	settings := fmt.Sprintf(tr("建议 %.3g mm   F%.2f   1/%d s   自动 ISO"), s.Focal, s.Aperture, p.Speed)
	target := tr("建议平视拍摄，试着让主体与背景拉开距离。")
	if p.Scenic {
		target = tr("降低机位，找一层前景，检查地平线。")
	}
	ex := u.shot.rec.EXIF
	note := tr("缺少等效焦距，先对照画面边界选机位。")
	if ex.Equivalent > 0 {
		ratio := s.Focal * k.Crop / ex.Equivalent
		note = tr("视角接近，先匹配机位高度和透视。")
		if math.Abs(ratio-1) > .03 {
			note = fmt.Sprintf(tr("近似同样取景，试用原距离的 %.2f 倍，透视会变。"), ratio)
		}
	}
	return [4]string{gear, settings, target, note}
}

func (u *studyUI) fieldAdvice() []string {
	v := u.shot.rec.Vision
	p := u.planRetake()
	light := tr("试用正面柔光，观察鼻影和眼窝。")
	if p.Scenic {
		light = tr("等待阴天漫射光，观察景物层次。")
	}
	if p.Side < 0 {
		light = tr("试用左侧光，再检查右边的暗部细节。")
	}
	if p.Side > 0 {
		light = tr("试用右侧光，再检查左边的暗部细节。")
	}
	when := tr("日落前一小时，先拍一张测光。")
	if v.Brightness < .35 {
		when = tr("试试日落后的蓝调时刻，检查暗部。")
	}
	grade := tr("先校正白平衡，用轻微 S 曲线调反差。")
	if v.Warmth > .53 {
		grade = tr("逐步调暖白平衡，观察中性灰是否偏黄。")
	} else if v.Warmth < .47 {
		grade = tr("逐步调冷白平衡，避免阴影泛蓝。")
	}
	if v.Saturation < .22 {
		grade += tr("轻减饱和度。")
	}
	failure := tr("背景抢眼时换角度，再检查主体边缘。")
	if v.Highlights > .025 {
		failure = tr("高光溢出时减 1/3 EV，查看直方图再拍。")
	} else if v.Shadows > .06 {
		failure = tr("阴影过深时尝试补光，或分级曝光。")
	}
	focus := tr("对焦近眼，连拍检查运动模糊。")
	if p.Scenic {
		focus = tr("核对近景和远景是否都能接受，必要时包围对焦。")
	}
	return []string{when, light, focus, grade, failure}
}

func (u *studyUI) critique() [3][2]string {
	m := photolab.CompareStudy(u.shot.rec.Vision, u.other.rec.Vision)
	framing := tr("重心接近，检查画面边缘是否整洁。")
	switch {
	case m.Framing < 0:
		framing = tr("重心不明确，请手动对照线条和边界。")
	case math.Abs(m.DX) > .05 && math.Abs(m.DX) >= math.Abs(m.DY):
		framing = tr("重心偏右，向右转动相机让主体左移。")
		if m.DX < 0 {
			framing = tr("重心偏左，向左转动相机让主体右移。")
		}
	case m.DY > .05:
		framing = tr("重心偏低，镜头稍向下倾。")
	case m.DY < -.05:
		framing = tr("重心偏高，镜头稍向上仰。")
	case m.Space > .1:
		framing = tr("留白更多，试着靠近主体。")
	case m.Space < -.1:
		framing = tr("留白更少，尝试退后半步。")
	}
	color := tr("比较主色面积，在局部调整饱和度。")
	switch {
	case m.Warmth > .04:
		color = tr("练习照偏暖，稍调低色温。")
	case m.Warmth < -.04:
		color = tr("练习照偏冷，稍调高色温。")
	case m.Saturation > .04:
		color = tr("练习照色彩偏浓，降低饱和度。")
	case m.Saturation < -.04:
		color = tr("练习照色彩偏淡，试加自然饱和度。")
	}
	light := tr("检查高光和阴影的方向与过渡。")
	switch {
	case m.Brightness > .04:
		light = tr("练习照偏亮，下次试减 1/3 EV 后复查。")
	case m.Brightness < -.04:
		light = tr("练习照偏暗，保护高光并稍提曝光。")
	case m.Contrast > .05:
		light = tr("反差偏大，尝试补光或柔光。")
	case m.Contrast < -.05:
		light = tr("反差偏小，试试侧光或轻微 S 曲线。")
	}
	metric := func(name string, n int) string {
		if n < 0 {
			return tr(name) + "   —"
		}
		return fmt.Sprintf("%s   %d%%", tr(name), n)
	}
	return [3][2]string{{metric("构图", m.Framing), framing}, {metric("色彩", m.Color), color}, {metric("光影", m.Light), light}}
}

func (u *studyUI) paintMentor(dc uintptr) {
	box(dc, rect{20, 106, 940, 157}, studyCard, studyCard, 12)
	if !u.shot.valid() {
		u.showShot(dc, &u.shot, rect{20, 167, 940, 508}, false)
		return
	}
	switch u.mentor.page {
	case psFeedback:
		u.paintCritique(dc)
	case psField:
		u.paintField(dc)
	default:
		u.paintRetake(dc)
	}
}
func (u *studyUI) paintCritique(dc uintptr) {
	for i, s := range []*studyShot{&u.shot, &u.other} {
		x := int32(20 + 466*i)
		u.showShot(dc, s, rect{x, 166, x + 454, 346}, false)
		name := tr("参考作品")
		if i == 1 {
			name = tr("我的作品")
		}
		if s.path != "" {
			name += "   ·   " + filepath.Base(s.path)
		}
		studyLineText(dc, x+6, 348, x+446, name, studyDim)
	}
	if !u.other.valid() {
		studyLineText(dc, 25, 394, 927, tr("选择一张练习照片，查看与参考作品的构图、色彩和光影差异。"), studyMint)
		return
	}
	for i, pair := range u.critique() {
		x := int32(20 + 309*i)
		box(dc, rect{x, 377, x + 300, 475}, studyCard, studyLine, 12)
		studyHdr(dc, x+13, 383, x+291, pair[0])
		studioWrap(dc, rect{x + 13, 418, x + 287, 472}, pair[1], studyMint)
	}
	note := tr("接近度来自视觉重心、留白、对称性、直方图及色调等特征，仅供对照。")
	if u.other.rec.Digest == u.shot.rec.Digest {
		note = tr("两张照片内容相同，请选择另一张作业。")
	}
	studyLineText(dc, 23, 481, 938, note, studyGold)
}

func (u *studyUI) paintRetake(dc uintptr) {
	r := u.shot.rec
	p := u.planRetake()
	picture := u.shot
	if im := picture.preview; im != nil && len(im.px) > 0 {
		preview := *im
		preview.px = append([]byte(nil), im.px...)
		photolab.Overlay(preview.px, im.size.w, im.size.h, r.Vision, photolab.LayerThirds|photolab.LayerLines|photolab.LayerContour, .84)
		picture.preview = &preview
	}
	u.showShot(dc, &picture, rect{20, 167, 518, 442}, false)
	hint := tr("画面估计 · 重心分散，参考三分线检查取景。")
	if v := r.Vision; v.Confidence > 0 {
		hint = fmt.Sprintf(tr("画面估计 · 重心距左 %.0f%%，距顶 %.0f%%"), 100*v.X, 100*v.Y)
	}
	studyLineText(dc, 28, 450, 517, hint, studyMint)
	studyLineText(dc, 28, 477, 517, tr("三分线、引导线和轮廓仅辅助取景。"), studyDim)
	box(dc, rect{530, 167, 940, 509}, studyCard, studyLine, 14)
	line := func(y int32, msg string, c uintptr) { studyLineText(dc, 548, y, 925, msg, c) }
	studyHdr(dc, 548, 178, 924, tr("原片记录 · EXIF"))
	camera := strings.Trim(strings.Join([]string{r.EXIF.Camera, r.EXIF.Lens}, " / "), " /")
	if camera == "" {
		camera = tr("原片未记录器材")
	}
	line(214, camera, studyText)
	line(239, tr(studyMeta(r)), studyDim)
	box(dc, rect{548, 270, 922, 271}, studyLine, studyLine, 0)
	plan := u.retake()
	line(281, plan[0], studyGold)
	line(309, plan[1], studyMint)
	line(337, fmt.Sprintf(tr("建议对焦距离 %.3g m · 按现场光线调整快门"), p.Setup.Distance), studyDim)
	studioWrap(dc, rect{548, 372, 922, 426}, plan[2], studyText)
	studioWrap(dc, rect{548, 430, 922, 496}, plan[3], studyDim)
}

func (u *studyUI) paintField(dc uintptr) {
	p := u.planRetake()
	box(dc, rect{20, 167, 473, 509}, studyCard, studyLine, 14)
	studyHdr(dc, 38, 177, 452, tr("俯视示意 · 建议机位和光向"))
	subject := point{245, 320}
	camera := point{245, 424}
	key := point{145, 417}
	if p.Side == 1 {
		key = point{398, 284}
	} else if p.Side == -1 {
		key = point{92, 284}
	}

	pen, _, _ := gdi.NewProc("GetStockObject").Call(19)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, pen)
	line := func(a, b point, c uintptr) {
		gdi.NewProc("SetDCPenColor").Call(dc, rgb(c))
		gdi.NewProc("MoveToEx").Call(dc, uintptr(a.X), uintptr(a.Y), 0)
		gdi.NewProc("LineTo").Call(dc, uintptr(b.X), uintptr(b.Y))
	}
	for x := int32(47); x < 461; x += 36 {
		line(point{x, 215}, point{x, 458}, studyLine)
	}
	for y := int32(218); y < 460; y += 30 {
		line(point{39, y}, point{455, y}, studyLine)
	}
	for _, x := range []int32{90, 400} {
		line(camera, point{x, 235}, 0x559e99)
	}
	line(camera, subject, studyMint)
	line(key, subject, studyGold)
	dx, dy := float64(subject.X-key.X), float64(subject.Y-key.Y)
	angle := math.Atan2(dy, dx)
	mx, my := float64(key.X)+.55*dx, float64(key.Y)+.55*dy
	for _, a := range []float64{angle - .6, angle + .6} {
		line(point{int32(mx), int32(my)}, point{int32(mx - 13*math.Cos(a)), int32(my - 13*math.Sin(a))}, studyGold)
	}
	gdi.NewProc("SelectObject").Call(dc, old)
	for i, pos := range []point{subject, camera, key} {
		c := []uintptr{studyText, studyMint, studyGold}[i]
		b := rect{pos.X - 38, pos.Y - 18, pos.X + 38, pos.Y + 18}
		box(dc, b, c, c, 18)
		label(dc, b, tr([]string{"主体", "机位", "主光"}[i]), smallFont, studyNight, 1)
	}
	label(dc, rect{178, 216, 313, 241}, tr("背景"), smallFont, studyDim, 1)
	label(dc, rect{255, 351, 430, 381}, fmt.Sprintf("%.3g m", p.Setup.Distance), smallFont, studyMint, 0)
	studyLineText(dc, 36, 474, 461, tr("亮区可能来自物体本身，真实灯位未知。"), studyGold)
	for i, tip := range u.fieldAdvice() {
		y := int32(167 + i*69)
		box(dc, rect{483, y, 940, y + 64}, studyCard, studyLine, 12)
		label(dc, rect{492, y, 572, y + 64}, tr([]string{"时机", "布光", "对焦", "调色", "排错"}[i]), smallFont, studyMint, 1)
		studioWrap(dc, rect{579, y + 8, 925, y + 62}, tip, studyText)
	}
}

func init() {
	for zh, en := range map[string]string{
		"我也想拍  T": "Recreate  T", "复拍  T": "Shoot  T", "复拍方案": "Shot plan", "现场与后期": "Light & edit", "作业点评": "Feedback", "选择作业": "My photo", "保存到笔记": "Add to notes", "人像与主体": "Portrait / subject", "风光与静物": "Landscape / still life",
		"参考作品": "Reference", "我的作品": "Practice", "主体": "Subject", "机位": "Camera", "主光": "Key", "背景": "Background", "构图": "Framing", "色彩": "Color", "光影": "Light", "时机": "When", "布光": "Light", "对焦": "Focus", "调色": "Edit", "排错": "Check",
		"原片记录 · EXIF": "File metadata · EXIF", "原片未记录器材": "Camera and lens not recorded", "原图未记录曝光参数": "Exposure settings not recorded",
		"选择一张本地照片": "Select a local image", "请先选择参考作品。": "Choose a reference first.", "请先选择练习照片。": "Choose a practice shot first.",
		"示例器材 · 全画幅 24–105 mm F4": "Example · full frame, 24–105 mm F4", "器材读取失败，暂用示例镜头。": "Could not load your kit. Using example gear.",
		"建议 %.3g mm   F%.2f   1/%d s   自动 ISO": "Try %.3g mm   F%.2f   1/%d s   Auto ISO",
		"建议对焦距离 %.3g m · 按现场光线调整快门":            "Focus near %.3g m · Check shutter on site",
		"建议平视拍摄，试着让主体与背景拉开距离。":                 "Start at eye level. Increase the gap between subject and background.",
		"降低机位，找一层前景，检查地平线。":                    "Lower the camera, include a foreground layer and level the horizon.",
		"缺少等效焦距，先对照画面边界选机位。":                   "No 35 mm equivalent recorded. Match the frame edges before choosing a viewpoint.",
		"视角接近，先匹配机位高度和透视。":                     "Similar angle of view. Match height and perspective first.",
		"近似同样取景，试用原距离的 %.2f 倍，透视会变。":           "Try %.2f times the original distance for similar framing. Perspective will change.",
		"试用正面柔光，观察鼻影和眼窝。":                      "Try soft frontal light. Check nose and eye shadows.",
		"等待阴天漫射光，观察景物层次。":                      "Try overcast light. Look for distinct layers.",
		"试用左侧光，再检查右边的暗部细节。":                    "Light from the left. Check right-side shadows.",
		"试用右侧光，再检查左边的暗部细节。":                    "Light from the right. Check left-side shadows.",
		"日落前一小时，先拍一张测光。":                       "Try an exposure test one hour before sunset.",
		"试试日落后的蓝调时刻，检查暗部。":                     "Try blue hour after sunset. Check the shadows.",
		"先校正白平衡，用轻微 S 曲线调反差。":                  "Set white balance and apply a gentle S-curve.",
		"逐步调暖白平衡，观察中性灰是否偏黄。":                   "Warm the whites. Check grays for yellow tones.",
		"逐步调冷白平衡，避免阴影泛蓝。":                      "Cool the whites. Avoid blue shadows.",
		"轻减饱和度。": " Reduce saturation slightly.",
		"背景抢眼时换角度，再检查主体边缘。":                "Change angle to clear distractions near the subject.",
		"高光溢出时减 1/3 EV，查看直方图再拍。":           "If highlights clip, try −1/3 EV and check the histogram.",
		"阴影过深时尝试补光，或分级曝光。":                 "If shadows are too dark, try fill or bracket exposures.",
		"对焦近眼，连拍检查运动模糊。":                   "Focus on the nearer eye. Check a burst for blur.",
		"核对近景和远景是否都能接受，必要时包围对焦。":           "Check near and far sharpness. Try focus bracketing.",
		"重心接近，检查画面边缘是否整洁。":                 "Similar placement. Check the edges for clutter.",
		"重心不明确，请手动对照线条和边界。":                "No clear center. Inspect edges and lines.",
		"重心偏右，向右转动相机让主体左移。":                "Center too far right. Pan right to shift the subject left.",
		"重心偏左，向左转动相机让主体右移。":                "Center too far left. Pan left to shift the subject right.",
		"重心偏低，镜头稍向下倾。":                     "Center too low. Tilt down slightly.",
		"重心偏高，镜头稍向上仰。":                     "Center too high. Tilt up slightly.",
		"留白更多，试着靠近主体。":                     "More space. Move closer.",
		"留白更少，尝试退后半步。":                     "Less space. Take a half step back.",
		"比较主色面积，在局部调整饱和度。":                 "Compare dominant colors. Adjust saturation locally.",
		"练习照偏暖，稍调低色温。":                     "Warmer. Lower the color temperature.",
		"练习照偏冷，稍调高色温。":                     "Cooler. Raise the color temperature.",
		"练习照色彩偏浓，降低饱和度。":                   "More vivid. Reduce saturation.",
		"练习照色彩偏淡，试加自然饱和度。":                 "Less vivid. Try adding vibrance.",
		"检查高光和阴影的方向与过渡。":                   "Check light direction and shadow falloff.",
		"练习照偏亮，下次试减 1/3 EV 后复查。":           "Brighter. Try −1/3 EV and review.",
		"练习照偏暗，保护高光并稍提曝光。":                 "Darker. Raise exposure while protecting highlights.",
		"反差偏大，尝试补光或柔光。":                    "Higher contrast. Try soft or fill light.",
		"反差偏小，试试侧光或轻微 S 曲线。":               "Lower contrast. Try side light or an S-curve.",
		"接近度来自视觉重心、留白、对称性、直方图及色调等特征，仅供对照。": "Similarity uses visual center, space, symmetry, histograms and tones. Use as a guide.",
		"两张照片内容相同，请选择另一张作业。":               "Identical content. Choose another practice photo.",
		"画面估计 · 重心分散，参考三分线检查取景。":           "Estimate · No clear center. Check the grid.",
		"画面估计 · 重心距左 %.0f%%，距顶 %.0f%%":     "Estimated center · %.0f%% from left, %.0f%% from top",
		"三分线、引导线和轮廓仅辅助取景。":                 "Grid, leading lines and contours are visual aids.",
		"亮区可能来自物体本身，真实灯位未知。":               "Bright areas may be objects. Actual lights unknown.",
		"俯视示意 · 建议机位和光向":                   "Overhead plan · Suggested positions",
		"选择一张练习照片，查看与参考作品的构图、色彩和光影差异。":     "Pick your shot to compare framing, color and light.",
		"已追加到参考作品的练习笔记。":                   "Added to your reference notes.", "笔记已包含本次建议。": "Already saved in your notes.",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
