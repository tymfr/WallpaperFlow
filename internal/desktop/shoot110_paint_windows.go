package desktop

import (
	"fmt"
	"math"
	"strconv"

	"photo-rotator/internal/photolab"
)

var shootReference110 = rect{20, 110, 361, 374}

func (u *studyUI) shootFrame110() rect {
	im := u.shot.preview
	if im == nil || len(im.px) == 0 || !im.size.valid() {
		return rect{}
	}
	r := shootReference110
	_, to := renderLayout(im.size, renderSize{int(r.Right - r.Left), int(r.Bottom - r.Top)}, "fit")
	return rect{r.Left + int32(to.x), r.Top + int32(to.y), r.Left + int32(to.x+to.w), r.Top + int32(to.y+to.h)}
}

const shootX110, shootY110 = 514, 196

func (u *studyUI) shootPoint110(p point) {
	if !u.shot.valid() || privateMode() || !vaultGalleryAllowed() {
		return
	}
	s := &u.shoot
	f := u.shootFrame110()
	dx, dy := float64(shootX110-p.X), float64(p.Y-shootY110)
	switch {
	case p.X >= f.Left && p.X < f.Right && p.Y >= f.Top && p.Y < f.Bottom:
		if s.mark == 0 {
			u.notice = "先选择「标顶点」「标底点」或「标地平线」，再点击参考图。"
			break
		}
		y := 100 * float64(p.Y-f.Top) / float64(max(1, f.Bottom-f.Top-1))
		field := shootField110 + 2 + (s.mark - shootTop110)
		setText(u.controls[field], strconv.FormatFloat(y, 'f', 1, 64))
		if s.mark == shootTop110 {
			s.mark = shootBottom110
		} else {
			s.mark = 0
		}
	case math.Hypot(dx, dy) >= 8 && math.Hypot(dx, dy) <= 60:
		setText(u.controls[shootField110+6], strconv.FormatFloat(math.Atan2(dx, dy)*180/math.Pi, 'f', 0, 64))
	}
	u.refresh()
}

// Normalized positions are shared by the native diagrams and the mobile card.
func shootXY110(azimuth float64) (float64, float64) {
	a := azimuth * math.Pi / 180
	return -math.Sin(a), math.Cos(a)
}
func (s shootPanel110) side110() (subject, camera, aim float64) {
	subject = s.input.SubjectCM
	if !(subject > 0) || s.err != nil {
		subject = 170
	}
	camera = subject * .5
	if s.plan.HasCamera {
		camera = s.plan.CameraCM
	}
	scale := max(1, subject, camera)
	aim = camera
	if s.plan.HasPitch {
		span := 2 * scale
		if s.plan.HasDistance {
			span = s.plan.Distance * 100
		}
		aim += span * math.Tan(s.plan.Pitch*math.Pi/180)
	}
	return subject / scale, camera / scale, aim / scale
}
func shootAngle110(p photolab.ViewPlan) string {
	if !p.HasPitch {
		return "俯仰待校准"
	}
	if math.Abs(p.Pitch) <= .2 {
		return "近似平拍"
	}
	if p.Pitch > 0 {
		return fmt.Sprintf("仰 %.1f°", p.Pitch)
	}
	return fmt.Sprintf("俯 %.1f°", -p.Pitch)
}
func (u *studyUI) paintShoot110(dc uintptr) {
	s := &u.shoot
	p := s.plan
	u.showShot(dc, &u.shot, shootReference110, false)
	old, _, _ := gdi.NewProc("GetStockObject").Call(19)
	prev, _, _ := gdi.NewProc("SelectObject").Call(dc, old)
	defer gdi.NewProc("SelectObject").Call(dc, prev)
	line := func(x, y, X, Y int32, c uintptr) {
		gdi.NewProc("SetDCPenColor").Call(dc, rgb(c))
		gdi.NewProc("MoveToEx").Call(dc, uintptr(x), uintptr(y), 0)
		gdi.NewProc("LineTo").Call(dc, uintptr(X), uintptr(Y))
	}
	dot := func(x, y, r int32, c uintptr) { box(dc, rect{x - r, y - r, x + r, y + r}, c, c, r*2) }
	if r := u.shootFrame110(); r.Bottom > r.Top {
		mark := func(pct float64, c uintptr) {
			if !(pct >= 0 && pct <= 100) {
				return
			}
			y := r.Top + int32(math.Round(pct*float64(r.Bottom-r.Top-1)/100))
			line(r.Left, y, r.Right, y, c)
			dot(r.Left+5, y, 4, c)
		}
		if p.HasBounds {
			mark(p.TopPct, studyMint)
			mark(p.BottomPct, studyMint)
		} else {
			if editText(u.controls[shootField110+2]) != "" {
				mark(s.input.TopPct, studyMint)
			}
			if editText(u.controls[shootField110+3]) != "" {
				mark(s.input.BottomPct, studyMint)
			}
		}
		if p.HasHorizon {
			mark(p.HorizonPct, studyGold)
		}
	}
	tip := "点按钮后在图上定位 · 青色主体，金色地平线"
	if s.mark != 0 {
		tip = "请点击图中" + []string{"竖直主体的顶点", "同一主体的底点", "画面中央的真实地平线"}[s.mark-shootTop110]
	}
	studyLineText(dc, 21, 419, 361, tip, studyGold)
	studyLineText(dc, 21, 442, 361, "机高可选 · 正角向主体自身右侧绕行", studyDim)
	for i, l := range shootLabels110 {
		x := int32(377 + 81*i)
		studyLineText(dc, x, 393, x+79, l, studyDim)
	}
	box(dc, rect{376, 110, 652, 282}, studyCard, studyLine, 14)
	box(dc, rect{662, 110, 940, 282}, studyCard, studyLine, 14)
	studyLineText(dc, 391, 117, 641, "俯视 · 点击圆环试站位", studyText)
	studyLineText(dc, 676, 117, 929, "侧视 · 镜头中心与朝向示意", studyText)
	for n := 0; n < 48; n++ {
		x, y := shootXY110(float64(n) * 7.5)
		c := uintptr(studyLine)
		if n%6 == 0 {
			c = studyDim
		}
		dot(shootX110+int32(math.Round(x*50)), shootY110+int32(math.Round(y*50)), 2, c)
	}
	x, y := shootXY110(p.Azimuth)
	cx, cy := int32(shootX110+math.Round(x*50)), int32(shootY110+math.Round(y*50))
	line(cx, cy, shootX110, shootY110, studyMint)
	dot(shootX110, shootY110, 7, studyGold)
	line(shootX110-5, shootY110+10, shootX110, shootY110+15, studyGold)
	line(shootX110+5, shootY110+10, shootX110, shootY110+15, studyGold)
	box(dc, rect{cx - 7, cy - 5, cx + 7, cy + 5}, studyMint, studyMint, 3)
	studyLineText(dc, 390, 181, 453, "主体右", studyDim)
	studyLineText(dc, 578, 181, 643, "主体左", studyDim)
	dist := "距离待校准"
	if p.HasDistance {
		dist = fmt.Sprintf("约 %.2f m", p.Distance)
	}
	studyLineText(dc, 395, 252, 647, fmt.Sprintf("建议站位 %+.0f°   ·   %s", p.Azimuth, dist), studyMint)
	subj, cam, aim := s.side110()
	level := func(v float64) int32 { return 242 - int32(math.Round(v*87)) }
	sy, ly := level(subj), level(cam)
	line(679, 243, 927, 243, studyDim)
	line(706, ly, 706, 242, studyDim)
	line(706, ly, 689, 242, studyDim)
	line(706, ly, 723, 242, studyDim)
	line(706, ly, 896, ly, studyLine)
	end := max(-.05, min(1.1, aim))
	tx := int32(896)
	if end != aim {
		tx = 706 + int32(190*(end-cam)/(aim-cam))
	}
	line(706, ly, tx, level(end), studyMint)
	if p.HasCamera {
		box(dc, rect{697, ly - 6, 715, ly + 6}, studyMint, studyMint, 4)
	} else {
		studyOutline(dc, rect{697, ly - 6, 715, ly + 6}, studyDim)
	}
	if sy < 220 {
		dot(896, sy+6, 6, studyGold)
		line(896, sy+12, 896, level(subj*.4), studyGold)
		line(886, level(subj*.57), 896, level(subj*.72), studyGold)
		line(906, level(subj*.57), 896, level(subj*.72), studyGold)
		line(896, level(subj*.4), 886, 242, studyGold)
		line(896, level(subj*.4), 906, 242, studyGold)
	} else {
		line(896, sy, 896, 242, studyGold)
	}
	height := "机高待校准"
	if p.HasCamera {
		height = fmt.Sprintf("机高 %.0f cm", p.CameraCM)
	}
	studyLineText(dc, 678, 252, 935, height+"   ·   "+shootAngle110(p), studyMint)
}
