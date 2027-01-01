package desktop

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"unsafe"

	"photo-rotator/internal/photolab"
)

const (
	psShoot110 = 28640 + iota
	shootTop110
	shootBottom110
	shootHorizon110
	shootKit110
	shootReset110
	shootSave110
	shootRecall110
	shootExport110
	shootCompare110
	shootReturn110
	shootField110
	shootText110 = shootField110 + 7
)

var shootLabels110 = [...]string{"等效 mm", "主体 cm", "顶点 %", "底点 %", "地平 %", "机高 cm", "站位 °"}

type shootPanel110 struct {
	light light20
	mark  uintptr
	input photolab.ViewInput
	plan  photolab.ViewPlan
	lines []string
	err   error
}

func openShoot110() error {
	if u := photoStudio; u != nil && u.shot.path != "" && studyAllowed(u.shot.path) {
		if e := u.action(psShoot110); e != nil {
			return e
		}
		displayForm(u.h)
		return nil
	}
	return openPhotoStudio("", psShoot110)
}
func closeShoot110() {
	if u := photoStudio; u != nil && u.tab == psShoot110 {
		closePhotoStudio()
	}
}

func (u *studyUI) setupShoot110(btn func(uintptr, uintptr, string, int32, int32, int32)) {
	btn(psShoot110, psMentor, "机位推演", 595, 115, 107)
	btn(shootLamp20, psShoot110, "切换主光", 771, 243, 157)
	for i, s := range []string{"标顶点", "标底点", "标地平线"} {
		btn(shootTop110+uintptr(i), psShoot110, s, 20+int32(i)*116, 382, 109)
	}
	for i, s := range []string{"用我的镜头", "清除标注", "追加到笔记", "读取标线", "导出拍摄卡", "对比试拍", "复拍方案"} {
		btn(shootKit110+uintptr(i), psShoot110, s, 20+int32(i)*132, 471, 126)
	}
	for i, cue := range []string{"EXIF", "实高", "0–99", "1–100", "自动", "推算", "0"} {
		id := shootField110 + uintptr(i)
		h := formControl(u.h, "EDIT", "", 0x810081, 376+int32(81*i), 420, 76, 30, id)
		send(h, 0xc5, 10, 0)
		user.NewProc("SendMessageW").Call(h, 0x1501, 0, uintptr(unsafe.Pointer(wide(cue))))
		u.controls[id] = h
		u.pages[id] = psShoot110
	}
	u.controls[shootText110] = formControl(u.h, "EDIT", "", 0x10200844, 376, 289, 562, 99, shootText110)
	u.pages[shootText110] = psShoot110
}
func (u *studyUI) resetShoot110() {
	u.shoot = shootPanel110{}
	prev := u.binding
	u.binding = true
	for id := uintptr(shootField110); id < shootText110; id++ {
		setText(u.controls[id], "")
	}
	u.binding = prev
	u.updateShoot110()
}
func (u *studyUI) shootInput110() (photolab.ViewInput, error) {
	return u.parseShoot110(u.shootFields110())
}
func (u *studyUI) shootFields110() (values [7]string) {
	for i := range values {
		values[i] = strings.TrimSpace(editText(u.controls[shootField110+uintptr(i)]))
	}
	return
}
func (u *studyUI) parseShoot110(values [7]string) (photolab.ViewInput, error) {
	var in photolab.ViewInput
	if im := u.shot.preview; im != nil {
		in.Width, in.Height = im.source.w, im.source.h
	}
	var set [7]bool
	for i, f := range []*float64{&in.Equivalent, &in.SubjectCM, &in.TopPct, &in.BottomPct, &in.HorizonPct, &in.CameraCM, &in.Azimuth} {
		raw := values[i]
		if raw == "" {
			continue
		}
		v, e := strconv.ParseFloat(raw, 64)
		if e != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return in, fmt.Errorf("请在「%s」填写数字或留空。", shootLabels110[i])
		}
		*f = v
		set[i] = true
	}
	in.UseHorizon = set[4]
	in.UseBounds = set[2] && set[3]
	if set[2] != set[3] {
		return in, errors.New("请依次标出同一竖直主体的顶点和底点，或同时留空。")
	}
	return in, nil
}

func (u *studyUI) updateShoot110() {
	s := &u.shoot
	s.plan = photolab.ViewPlan{}
	s.light.scenic = u.mentor.scenic
	if !s.light.manual {
		s.light.side = u.planRetake().Side
	}
	if h := u.controls[shootLamp20]; h != 0 {
		value := s.light.caption()
		if editText(h) != value {
			setText(h, value)
		}
	}
	s.lines = nil
	s.input, s.err = u.shootInput110()
	if !u.shot.valid() {
		s.err = errors.New("请在上方选择参考照片，等画面分析完成。")
	} else if s.err == nil {
		s.plan, s.err = photolab.EstimateView(u.shot.rec.EXIF, u.shot.rec.Vision, s.input)
	}
	if s.err != nil {
		s.lines = []string{s.err.Error()}
	} else {
		s.lines = u.guidance110()
	}
	detail := strings.Join(s.lines, "\r\n")
	if h := u.controls[shootText110]; editText(h) != detail {
		setText(h, detail)
	}
}
func (u *studyUI) guidance110() []string {
	s := u.shoot
	p := s.plan
	in := s.input
	r := u.shot.rec
	lines := []string{"原始 EXIF   " + studyMeta(r), "机位推演 · " + p.Confidence + "   /   " + strings.Join(p.Advice, "")}
	lines = append(lines, s.light.guidance(r.Vision.Light))
	if !p.HasDistance || !p.HasPitch {
		lines = append(lines, "补充信息   输入等效焦距与主体实高，标顶、底和真实地平线。站位由你选择，图示不按比例。")
	}
	if in.SubjectCM > 0 {
		lines = append(lines, fmt.Sprintf("参照高度   %.1f cm · 同一地面上的竖直主体", in.SubjectCM))
	}
	if in.UseBounds {
		lines = append(lines, fmt.Sprintf("手动标线   顶 %.1f%% · 底 %.1f%%", in.TopPct, in.BottomPct))
	}
	if in.UseHorizon {
		lines = append(lines, fmt.Sprintf("参考地平线   %.1f%%", in.HorizonPct))
	}
	if p.HasDistance {
		lines = append(lines, fmt.Sprintf("平面坐标   以主体为原点，主体自身向右 %+.2f m、向前 %+.2f m。负数表示反向。", p.LeftM, p.ForwardM))
	}
	if len(p.Evidence) > 0 {
		lines = append(lines, "依据   "+strings.Join(p.Evidence, ""))
	}
	lines = append(lines, "条件   "+strings.Join(p.Limits, ""))
	lines = append(lines, frameAdvice20(r.Vision))
	if r.Vision.Confidence >= .25 {
		lines = append(lines, fmt.Sprintf("视觉重心估计   距左 %.0f%% · 距顶 %.0f%%。复拍时先匹配画面边缘。", 100*r.Vision.X, 100*r.Vision.Y))
	}
	ex := r.EXIF
	if in.Equivalent > 0 {
		ex.Equivalent = in.Equivalent
	}
	kit := photolab.PlanRetake(ex, r.Vision, u.mentor.gear.Kits, u.mentor.scenic)
	equip := kit.Kit.Camera + " / " + kit.Kit.Lens
	if kit.Example {
		equip = "示例器材（可在「我的器材」录入）"
	}
	lines = append(lines, fmt.Sprintf("器材建议   %s · %.3g mm（等效 %.3g mm）· F%.2g · 1/%d s 起 · 自动 ISO，现场测光", equip, kit.Setup.Focal, kit.Setup.Focal*kit.Kit.Crop, kit.Setup.Aperture, kit.Speed))
	if p.Equivalent > 0 && math.Abs(kit.Setup.Focal*kit.Kit.Crop-p.Equivalent) > 1 {
		lines = append(lines, "视角有差异。保持原机位可保留透视。按「用我的镜头」重算同占比试拍距离。")
	}
	if !u.mentor.scenic {
		cue := "肩膀放松，眼睛看向镜头。保持双脚位置，只转动上身，试拍正面和侧身各一张。"
		if math.Abs(p.Azimuth) > 10 {
			cue = "身体保持原朝向，眼睛看镜头。头部再向镜头轻转，比较肩线和面部轮廓。"
		}
		lines = append(lines, "试拍口令   "+cue)
	}
	advice := u.fieldAdvice()
	lines = append(lines, "试拍检查   "+advice[2]+advice[4], "后期建议   "+advice[3])
	return lines
}

func (u *studyUI) shootAction110(id uintptr) error {
	if id == psShoot110 {
		u.page(psShoot110)
		return nil
	}
	if u.tab != psShoot110 {
		return nil
	}
	switch id {
	case shootReturn110:
		u.page(psMentor)
		return nil
	case shootReset110:
		u.resetShoot110()
		return nil
	}
	if !u.shot.valid() || !studyAllowed(u.shot.path) || sensitivePending(u.shot.rec.Digest) {
		return errLocalOnly
	}
	switch id {
	case shootTop110, shootBottom110, shootHorizon110:
		if u.shoot.mark == id {
			u.shoot.mark = 0
		} else {
			u.shoot.mark = id
		}
		return nil
	case shootRecall110:
		return u.recallShoot110()
	case shootLamp20:
		u.shoot.light.cycle()
		u.updateShoot110()
		u.notice = u.shoot.light.caption() + " · 方向以相机看向主体为准，点击按钮可切换。"
		return nil
	case shootCompare110:
		if e := u.file(true); e != nil {
			return e
		}
		if photoStudio == u && u.other.path != "" {
			u.page(psMentor)
			u.mentor.page = psFeedback
		}
		return nil
	case shootKit110:
		gear, e := loadCoachGear()
		if e != nil {
			return e
		}
		u.mentor.gear = gear
		ex := u.shot.rec.EXIF
		if u.shoot.input.Equivalent > 0 {
			ex.Equivalent = u.shoot.input.Equivalent
		}
		k := photolab.PlanRetake(ex, u.shot.rec.Vision, gear.Kits, u.mentor.scenic)
		if k.Example {
			return errors.New("请先在「我的器材」录入机身和镜头。")
		}
		setText(u.controls[shootField110], strconv.FormatFloat(k.Setup.Focal*k.Kit.Crop, 'f', 1, 64))
		u.updateShoot110()
		u.notice = "已按匹配镜头重算。改变距离会改变透视，清空等效焦距可恢复 EXIF。"
		return nil
	}
	u.updateShoot110()
	if u.shoot.err != nil {
		return u.shoot.err
	}
	if id == shootExport110 {
		dir, e := chooseFolder(u.h, "选择离线 HTML 拍摄卡的本地目录")
		if e != nil || dir == "" || photoStudio != u {
			return e
		}
		if !albumConfirm(u.h, "导出未加密的拍摄指导卡？仅含示意图、机位与器材建议，不包含照片或路径。") || photoStudio != u {
			return nil
		}
		if !u.shootCurrent110() {
			return errLocalOnly
		}
		name, e := u.shoot.card110(dir)
		if e == nil {
			u.notice = "已保存 · " + filepath.Base(name)
		}
		return e
	}
	if id == shootSave110 {
		if !u.shootCurrent110() {
			return errors.New("原图或访问权限已变化，请重新选择。")
		}
		fields := u.shootFields110()
		for i, v := range fields {
			if v == "" {
				v = "—"
			}
			fields[i] = shootLabels110[i] + "=" + v
		}
		return u.appendGuidance(strings.Join(u.shoot.lines, "\r\n") + "\r\n" + shootStamp110 + strings.Join(fields[:], " · ") + u.shoot.light.stamp())
	}
	return nil
}
func (u *studyUI) shootCurrent110() bool {
	if privateMode() || !vaultGalleryAllowed() || !studyAllowed(u.shot.path) || sensitivePending(u.shot.rec.Digest) {
		return false
	}
	digest, e := albumFileHash(u.shot.path)
	return e == nil && digest == u.shot.rec.Digest
}

const shootStamp110 = "标线参数   "

// Restore only calibrated numeric fields of the current image. Incoming notes
// are untrusted, so validate the entire set before touching an active plan.
func (u *studyUI) recallShoot110() error {
	note := u.book.Items[u.shot.rec.Digest].Text
	i := strings.LastIndex(note, shootStamp110)
	if i < 0 {
		return errors.New("本图尚无标线记录，请先追加到笔记或导入拍摄笔记。")
	}
	raw, extra, _ := strings.Cut(note[i+len(shootStamp110):], "\n")
	parts := strings.Split(strings.TrimSpace(raw), " · ")
	var fields [7]string
	bad := errors.New("笔记中的标线参数不完整，请检查原文。")
	if len(parts) != len(fields) {
		return bad
	}
	for i, v := range parts {
		s, ok := strings.CutPrefix(v, shootLabels110[i]+"=")
		if !ok || s == "" || len(s) > 10 {
			return bad
		}
		if s != "—" {
			fields[i] = s
		}
	}
	in, e := u.parseShoot110(fields)
	if e != nil {
		return e
	}
	if _, e = photolab.EstimateView(u.shot.rec.EXIF, u.shot.rec.Vision, in); e != nil {
		return e
	}
	u.binding = true
	for i, v := range fields {
		setText(u.controls[shootField110+uintptr(i)], v)
	}
	u.binding = false
	u.shoot.mark = 0
	u.shoot.light = recallLight20(extra)
	u.updateShoot110()
	u.notice = "已按本图笔记中最近一次保存的标线重新推演。"
	return nil
}
