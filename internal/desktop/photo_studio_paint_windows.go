package desktop

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"photo-rotator/internal/photolab"
)

const (
	studyNight  = bg
	studyWell   = bg
	studyCard   = white
	studyRaised = white
	studyLine   = studioLine
	studyMint   = teal
	studyGold   = 1 << 24 // Secondary series, resolved by themeColor.
	studyText   = ink
	studyDim    = muted
)

func (u *studyUI) draw(d drawItem) {
	id := uintptr(d.ID)
	fill, line, fg := uintptr(studyCard), uintptr(studyLine), uintptr(studyText)
	if id >= idPhotoStudio && id <= idPhotoPlan || id == idMasterPhoto || id == idPhotoSim {
		fill, line, fg = studyNight, studyNight, studyDim
	}
	if id == psChecklist85 || id == psCritique85 || id == psMentor || id == idPhotoDaily || id == idPhotoChat || id == psDone || id == psLike || id == psCompare {
		fill, line, fg = pale, studyLine, readable95(teal, pale)
	}
	if id == psInspire && (u.tab == workBoard || u.tab == prep15) || id == psGrowth && u.tab == year18 || id == u.tab || (u.tab == psShoot110 && u.shoot.mark != 0 && id == u.shoot.mark) || (u.tab == psMentor && id == u.mentor.page) || (id >= psLayers && id < psLayers+9 && u.layers&(1<<(id-psLayers)) != 0) {
		fill, line, fg = studyMint, studyMint, accentText()
	}
	if d.State&1 != 0 {
		fill, line, fg = pale, teal, ink
	}
	if d.State&0x210 == 0x10 {
		line = studyGold
	}
	if d.State&4 != 0 {
		fill, line, fg = studyCard, studyCard, muted
	}
	base := uintptr(studyNight)
	if u.pages[id] != 0 {
		base = studyCard
	}
	box(d.DC, d.Bounds, base, base, 0)
	box(d.DC, d.Bounds, fill, line, 10)
	f := smallFont
	if id == psPrev || id == psNext || id == psGroupPrev || id == psGroupNext {
		f = desk.title
	}
	text := editText(d.Window)
	if id >= task15 && id < task15+uintptr(len(checklist15)) && markedCaption(d.DC, d.Bounds, text, f, fg) {
		return
	}
	label(d.DC, d.Bounds, text, f, fg, 1|0x8000)
}
func (u *studyUI) paint() {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	w, h := uintptr(studyW+u.layout.dx), uintptr(studyH+u.layout.dy)
	if u.inspect != nil {
		w, h = uintptr(u.inspect.width), uintptr(u.inspect.height)
	}
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, w, h)
	if bmp == 0 {
		return
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	box(mem, rect{0, 0, int32(w), int32(h)}, studyNight, studyNight, 0)
	if !privateMode() && vaultGalleryAllowed() && !vaultHidden(u.shot.path) && !vaultHidden(u.other.path) {
		if u.inspect != nil {
			u.paintInspection(mem)
		} else {
			u.compose(mem)
			origin15(mem, 0, 0)
		}
	}
	gdi.NewProc("BitBlt").Call(dc, 0, 0, w, h, mem, 0, 0, 0xcc0020)
}
func studyLineText(dc uintptr, x, y, right int32, text string, color uintptr) {
	label(dc, rect{x, y, right, y + 23}, text, smallFont, color, 0x8000)
}
func studyHdr(dc uintptr, x, y, right int32, text string) {
	label(dc, rect{x, y, right, y + 30}, text, boldFont, studyText, 0x8000)
}
func studySide(dc uintptr, y int32, text string, color uintptr) {
	studyLineText(dc, 632, y, 923, text, color)
}
func studyWrap(dc uintptr, y, bottom int32, text string) {
	studioWrap(dc, rect{632, y, 921, bottom}, text, studyDim)
}
func studyMeta(r photoRecord) string {
	if meta := r.EXIF.Summary(); meta != "" {
		return meta
	}
	return iqText("未读取到曝光参数", "No exposure data")
}
func (u *studyUI) compose(dc uintptr) {
	label(dc, rect{19, 13, 55, 54}, "\ue722", desk.symbol, studyMint, 1)
	label(dc, rect{61, 9, 199, 56}, tr("摄影工作台"), desk.title, studyText, 0x8000)
	dx, dy := u.layout.dx, u.layout.dy
	origin15(dc, 0, dy)
	box(dc, rect{20, 565, 940 + dx, 566}, studyLine, studyLine, 0)
	left := u.notice
	color := uintptr(studyGold)
	if left == "" {
		left = "仅在本机分析   ·   EXIF 为文件记录，画面推测和复拍建议仅供参考。"
		color = studyDim
	}
	studyLineText(dc, 22, 574, 655+dx, left, color)
	summary := fmt.Sprintf("收藏与高分  %d 张", len(u.choices))
	if s := u.status; s.Total > 0 || s.Running || s.Error != "" {
		stage := "已分析"
		if s.Running {
			stage = "后台分析"
		}
		if s.Paused {
			stage = "已暂停"
		}
		summary = fmt.Sprintf("%s  %d / %d   ·   跳过 %d", stage, s.Done, s.Total, s.Failed)
		if s.Running && s.Total == 0 && !s.Paused {
			summary = "等待图库索引…"
		}
		if s.Error != "" {
			summary = s.Error
		}
	}
	label(dc, rect{652 + dx, 570, 938 + dx, 599}, summary, smallFont, studyMint, 2|0x8000)
	origin15(dc, dx/2, dy/2)
	if u.tab == hub18 || u.tab == year18 {
		u.paint18(dc)
		return
	}
	if u.tab == prep15 {
		u.paintPrep15(dc)
		return
	}
	if u.tab == workBoard {
		u.paintBoard13(dc)
		return
	}
	if u.tab == psShoot110 {
		u.paintShoot110(dc)
		return
	}
	if u.tab == psResearch95 {
		u.paintResearch95(dc)
		return
	}
	if u.tab == psInspire {
		u.paintInspire(dc)
		return
	}
	if u.tab == psGrowth {
		u.paintGrowth(dc)
		return
	}
	if u.tab == psCritique85 {
		u.paintCritique85(dc)
		return
	}
	if u.tab == idMasterPhoto {
		u.paintProof(dc)
		return
	}
	if u.tab == psMentor {
		u.paintMentor(dc)
		return
	}
	if u.tab == idPhotoDiff {
		u.paintPair(dc)
		return
	}
	if u.tab == idPhotoStudio {
		u.paintReview13(dc)
		return
	}
	if u.widePhoto() {
		origin15(dc, dx, dy/2)
	}
	box(dc, rect{610, 112, 940, 509}, studyCard, studyLine, 16)
	if u.tab == idPhotoPlan {
		u.paintPlan(dc)
		return
	}
	if u.tab == idPhotoProfile {
		u.paintReport(dc)
		return
	}
	s := &u.shot
	r := s.rec
	v := r.Vision
	if u.tab == idPhotoNotes {
		u.paintPractice(dc)
		return
	}
	if !u.widePhoto() {
		dx, dy = 0, 0
	} else {
		origin15(dc, 0, 0)
	}
	u.showShot(dc, s, rect{20, 112, 598 + dx, 461 + dy}, u.tab == idPhotoGrid)
	if u.widePhoto() {
		origin15(dc, dx, dy/2)
	}
	if !s.valid() {
		studyHdr(dc, 633, 128, 920, "作品解析")
		text := "正在提取文件信息和画面特征…"
		if s.path == "" {
			text = "选择一张照片，或从图库、全屏预览按 P 进入研习室。"
		} else if r.Error != "" {
			text = r.Error
		}
		if u.widePhoto() {
			origin15(dc, 0, dy)
		}
		studyLineText(dc, 23, 474, 591+dx, text, studyDim)
		return
	}
	meta := studyMeta(r)
	if u.tab == idPhotoData && r.EXIF.Flash == "" {
		meta = iqText("原图没有可读取的闪光记录，无法确认是否使用了闪光灯。", "Only available metadata is shown. Missing flash data does not imply no flash.")
	}
	if u.tab == idPhotoGrid {
		meta = "蓝远绿中橙近  ·  红色为高关注区  ·  亮区箭头不代表真实灯位"
	}
	if u.tab == idPhotoLight {
		meta = "估计特征    " + v.Light + "     /     " + v.Tone
		if u.lighting != "" {
			meta = u.lighting
		}
	}
	if u.widePhoto() {
		origin15(dc, 0, dy)
	}
	studyLineText(dc, 23, 474, 591+dx, meta, studyMint)
	if u.widePhoto() {
		origin15(dc, dx, dy/2)
	}
	switch u.tab {
	case idPhotoGrid:
		studyHdr(dc, 632, 121, 920, "叠加图层")
		label(dc, rect{677, 280, 786, 314}, fmt.Sprintf("图层强度 %d%%", u.opacity), smallFont, studyDim, 1)
		if im := s.preview; im != nil && len(im.px) > 0 {
			hint := studyCropHint(u.crop.area(im, v), im.size, v)
			studyWrap(dc, 385, 451, hint)
		}
		studySide(dc, 466, "拖动取景框预演裁剪，不修改原图。", studyMint)
	case idPhotoLight:
		u.paintLight(dc, v)
	case idPhotoData:
		paintStudyExif(dc, r.EXIF)
	}
}

// Empty values stay unknown. Never substitute estimates from the coach.
func shotRecordRows(e photolab.EXIF) [][2]string {
	var rows [][2]string
	group := func(title string, fields ...[2]string) {
		first := true
		for _, f := range fields {
			if strings.TrimSpace(f[1]) == "" {
				continue
			}
			if first {
				rows = append(rows, [2]string{title, ""})
				first = false
			}
			rows = append(rows, f)
		}
	}
	number := func(n float64, suffix string) string {
		if n <= 0 {
			return ""
		}
		return fmt.Sprintf("%.4g%s", n, suffix)
	}
	pair := func(a, b string) string {
		if a == "" {
			return b
		}
		if b == "" || a == b {
			return a
		}
		return a + " · " + b
	}
	aperture, bias, iso := "", "", ""
	if e.Aperture > 0 {
		aperture = "F" + number(e.Aperture, "")
	}
	if e.HasBias {
		bias = fmt.Sprintf("%+.2g EV", e.Bias)
	}
	if e.ISO > 0 {
		iso = fmt.Sprintf("ISO %d", e.ISO)
	}
	focal := number(e.Focal, " mm")
	if e.Equivalent > 0 {
		focal = pair(focal, "等效 "+number(e.Equivalent, " mm"))
	}
	group("曝光与用光", [2]string{"光圈", aperture}, [2]string{"快门", e.ShutterText()}, [2]string{"感光度", iso}, [2]string{"曝光补偿", bias}, [2]string{"闪光", e.Flash}, [2]string{"白平衡", pair(e.WhiteBalance, e.LightSource)}, [2]string{"测光", e.Metering}, [2]string{"曝光模式", pair(e.ExposureMode, e.Program)})
	group("器材与取景", [2]string{"焦距", focal}, [2]string{"机身", pair(e.Make, e.Camera)}, [2]string{"镜头", e.Lens}, [2]string{"镜头厂商", e.LensMake}, [2]string{"对焦范围", pair(e.Focus, number(e.Distance, " m"))})
	group("文件记录", [2]string{"拍摄时间", e.Captured}, [2]string{"处理软件", e.Software})
	return rows
}
func paintStudyExif(dc uintptr, e photolab.EXIF) {
	rows := shotRecordRows(e)
	if len(rows) == 0 {
		studyHdr(dc, 632, 130, 922, "未读取到拍摄参数")
		studyWrap(dc, 178, 310, "这张照片没有可读取的 EXIF。可尝试打开保留拍摄信息的原图，或查看构图和光影分析。")
		return
	}
	for i, row := range rows {
		y := int32(116 + 21*i)
		if row[1] == "" {
			studySide(dc, y, row[0], studyMint)
			continue
		}
		studyLineText(dc, 632, y, 709, row[0], studyDim)
		studyLineText(dc, 712, y, 933, row[1], studyText)
	}
}
func (u *studyUI) paintLight(dc uintptr, v photolab.Vision) {
	studySide(dc, 124, "测量   /   亮度直方图与 RGB 通道", studyMint)
	box(dc, rect{630, 158, 922, 253}, studyWell, studyLine, 8)
	var peak uint32
	for i := range v.Histogram {
		peak = max(peak, v.Histogram[i], v.Red[i], v.Green[i], v.Blue[i])
	}
	if peak > 0 {
		height := func(q uint32) int32 { return int32(77 * math.Sqrt(float64(q)/float64(peak))) }
		for i, n := range v.Histogram {
			x := 648 + int32(i)
			if h := height(n); h > 0 {
				box(dc, rect{x, 244 - h, x + 1, 245}, muted, muted, 0)
			}
			for k, q := range [3]uint32{v.Red[i], v.Green[i], v.Blue[i]} {
				if q > 0 {
					c := [3]uintptr{0xff8580, studyMint, 0x77aaff}[k]
					y := 244 - height(q)
					box(dc, rect{x, y, x + 2, y + 2}, c, c, 0)
				}
			}
		}
	}
	studySide(dc, 261, fmt.Sprintf("暗部 %.0f%%    亮部 %.0f%%    对比 %.0f%%", 100*v.Shadows, 100*v.Highlights, 100*v.Contrast), studyDim)
	x := int32(632)
	for _, sw := range v.Palette {
		w := int32(math.Round(288 * sw.Share))
		if w < 2 {
			continue
		}
		color := uintptr(sw.R)<<16 | uintptr(sw.G)<<8 | uintptr(sw.B)
		box(dc, rect{x, 299, x + w - 1, 331}, color, color, 4)
		x += w
	}
	if len(v.Palette) > 0 {
		p := v.Palette[0]
		studySide(dc, 338, fmt.Sprintf("主色 #%02X%02X%02X   %.0f%%    饱和度 %.0f%%", p.R, p.G, p.B, 100*p.Share, 100*v.Saturation), studyText)
	}
	studySide(dc, 375, "调色建议   /   Lightroom · Camera Raw", studyGold)
	studyWrap(dc, 405, 451, studyGrade(v))
}
func (u *studyUI) paintPractice(dc uintptr) {
	s := &u.shot
	u.showShot(dc, s, rect{20, 112, 598, 311}, false)
	if s.valid() {
		studyLineText(dc, 23, 319, 595, studyMeta(s.rec), studyMint)
	}
	task := studyTasks[u.lesson]
	studyHdr(dc, 23, 352, 595, fmt.Sprintf("练习 %02d    %s", u.lesson+1, task.title))
	studioWrap(dc, rect{23, 389, 590, 434}, task.look, studyDim)
	studioWrap(dc, rect{23, 435, 590, 508}, task.try, studyMint)
	studyHdr(dc, 632, 126, 921, "我的摄影笔记")
	note := u.book.Items[s.rec.Digest]
	text := time.Now().Format("2006.01.02") + "    ·    记录这次拍摄"
	if note.Finished != "" {
		text = "上次完成    " + note.Finished
	}
	studySide(dc, 169, text, studyGold)
	total := 0
	for _, n := range u.book.Dates {
		total += n
	}
	studySide(dc, 418, fmt.Sprintf("已练习 %d 天   ·   共完成 %d 次", len(u.book.Dates), total), studyMint)
}
func (u *studyUI) paintPair(dc uintptr) {
	for i, s := range []*studyShot{&u.shot, &u.other} {
		x := int32(20 + i*466)
		u.showShot(dc, s, rect{x, 112, x + 454, 360}, false)
		name := []string{"参考", "练习"}[i]
		if s.path != "" {
			name += "   /   " + filepath.Base(s.path)
		}
		studyLineText(dc, x+3, 363, x+450, name, studyText)
		if !s.valid() {
			continue
		}
		studyLineText(dc, x+3, 388, x+450, studyMeta(s.rec), studyMint)
		v := s.rec.Vision
		studyLineText(dc, x+3, 412, x+450, strings.Join([]string{v.Composition, v.Tone, v.Light}, "  ·  "), studyDim)
	}
	box(dc, rect{20, 441, 940, 509}, studyCard, studyLine, 12)
	text := "选择自己的练习照，对比两张作品的参数、色调、重心与留白。"
	if u.shot.valid() && u.other.valid() {
		text = "练习图相对参考图    " + strings.Join(studyDelta(u.shot.rec, u.other.rec), "  ")
	}
	studioWrap(dc, rect{37, 455, 612, 505}, text, studyDim)
}
