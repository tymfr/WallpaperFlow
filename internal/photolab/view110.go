package photolab

import (
	"errors"
	"fmt"
	"math"
)

// ViewInput describes one orientation-corrected frame. Coordinates are measured
// from its top, in percent. SubjectCM is the actual height of an upright segment
// standing on the same level floor as the photographer. A positive CameraCM
// requests a new shot at that height. Unspecified quantities are zero.
type ViewInput struct {
	Width, Height                                                           int
	Equivalent, SubjectCM, TopPct, BottomPct, HorizonPct, Azimuth, CameraCM float64
	UseBounds, UseHorizon                                                   bool
}

// ViewPlan uses degrees (upward pitch positive, clockwise line slope positive),
// horizontal range in metres and optical centre height in centimetres. The
// azimuth is a shooting instruction relative to the subject's forward direction,
// never an inference about body orientation. LeftM points to the model's right.
type ViewPlan struct {
	Equivalent, TopPct, BottomPct, HorizonPct, Azimuth, Pitch, Roll, Distance, CameraCM, LeftM, ForwardM float64
	HasBounds, HasHorizon, HasPitch, HasRoll, HasDistance, HasCamera                                     bool
	Confidence                                                                                           string
	Evidence, Advice, Limits                                                                             []string
}

const viewRad = math.Pi / 180

func viewRange(x, lo, hi float64) bool { return x >= lo && x <= hi }
func viewValue(x, hi float64) bool     { return x == 0 || viewRange(x, 1, hi) }

func (in ViewInput) validate() error {
	switch {
	case in.Width < 0 || in.Height < 0:
		return errors.New("请核对画面尺寸。")
	case !viewValue(in.Equivalent, 2400):
		return errors.New("等效焦距应为 1–2400 mm，填 0 使用 EXIF。")
	case !viewValue(in.SubjectCM, 10000) || !viewValue(in.CameraCM, 10000):
		return errors.New("高度以厘米为单位，允许 1–10000 或填 0 留空。")
	case !viewRange(in.Azimuth, -180, 180):
		return errors.New("站位角应在 −180° 到 180° 之间。")
	case in.UseHorizon && !viewRange(in.HorizonPct, -200, 300):
		return errors.New("地平线位置应在 −200% 到 300% 之间。")
	case in.UseBounds && (!viewRange(in.TopPct, 0, 100) || !viewRange(in.BottomPct, 0, 100) || in.BottomPct-in.TopPct < 1):
		return errors.New("主体顶部与底部应在画面内，底部至少低 1 个百分点。")
	}
	return nil
}

// Keep at most one near-horizontal clue. Window frames and rails can be
// indistinguishable from a horizon. Two competing edges are a reason to abstain.
func horizonClue(lines []Segment, aspect float64) (pct, roll float64, ok bool) {
	best := 0.
	for _, s := range lines {
		if !viewRange(s.X1, 0, 1) || !viewRange(s.Y1, 0, 1) || !viewRange(s.X2, 0, 1) || !viewRange(s.Y2, 0, 1) || !viewRange(s.Strength, .45, 1) {
			continue
		}
		dx := s.X2 - s.X1
		if math.Abs(dx) < .60 {
			continue
		}
		slope := (s.Y2 - s.Y1) / dx
		a := math.Atan(slope/aspect) / viewRad
		y := 100 * (s.Y1 + (.5-s.X1)*slope)
		if math.Abs(a) > 8 || y < 6 || y > 94 {
			continue
		}
		if ok && math.Abs(y-pct) > 4 {
			return 0, 0, false
		}
		if s.Strength > best {
			pct, roll, ok, best = y, a, true, s.Strength
		}
	}
	return
}

// Infer a second horizon clue from at least three well-separated lines
// assumed to be vertical in the world. In sensor coordinates centred on the
// principal point (f=1, y down), write each line as x=b+a*y. All verticals
// intersect at (vx,vy), so a=intercept+slope*b, with slope=-1/vy and
// intercept=vx/vy. The orthogonal ground plane has horizon
// vx*x+vy*y+1=0. Fitting inverse depth works even for parallel verticals.
func verticalClue(lines []Segment, aspect float64, f viewFrame) (pct, roll float64, ok bool) {
	type edge struct{ a, b float64 }
	var edges []edge
	var meanA, meanB float64
	left, right := math.Inf(1), math.Inf(-1)
	for _, s := range lines {
		if !viewRange(s.X1, 0, 1) || !viewRange(s.Y1, 0, 1) || !viewRange(s.X2, 0, 1) || !viewRange(s.Y2, 0, 1) || !viewRange(s.Strength, .35, 1) {
			continue
		}
		dy := s.Y2 - s.Y1
		if math.Abs(dy) < .40 {
			continue
		}
		a := aspect * (s.X2 - s.X1) / dy
		if math.Abs(a) > .45 {
			continue
		}
		b := ((s.X1-.5)*aspect - (s.Y1-.5)*a) * f.heightOverF
		left, right = min(left, b), max(right, b)
		meanA += a
		meanB += b
		edges = append(edges, edge{a, b})
	}
	if len(edges) < 3 || right-left < .40*aspect*f.heightOverF {
		return 0, 0, false
	}
	meanA /= float64(len(edges))
	meanB /= float64(len(edges))
	var num, den float64
	for _, e := range edges {
		num += (e.a - meanA) * (e.b - meanB)
		den += (e.b - meanB) * (e.b - meanB)
	}
	slope := num / den
	intercept := meanA - slope*meanB
	for _, e := range edges {
		if math.Abs(e.a-intercept-slope*e.b) > .025 {
			return 0, 0, false
		}
	}
	// The detector quantises edge directions in two-degree steps. Do not
	// extrapolate a vanishing point if the baseline cannot resolve convergence.
	if math.Abs(slope)*(right-left) < .065 {
		return 0, 0, false
	}
	pct = 100 * (.5 + slope/f.heightOverF)
	roll = -math.Atan(intercept) / viewRad
	return pct, roll, math.Abs(roll) <= 8 && viewRange(pct, -200, 300)
}

// A pinhole camera with centred principal point and no roll. Ray elevation
// relative to the optical axis is positive above centre. The full-frame
// equivalent focal length matches diagonal field of view, including portrait.
type viewFrame struct{ heightOverF float64 }

func (f viewFrame) ray(pct float64) float64       { return math.Atan((.5 - pct/100) * f.heightOverF) }
func (f viewFrame) horizon(pitch float64) float64 { return 100 * (.5 + math.Tan(pitch)/f.heightOverF) }

// Top and base have the same horizontal depth d. Their heights relative
// to the camera are d*tan(pitch+ray(top)) and d*tan(pitch+ray(base)).
func (f viewFrame) solve(in ViewInput, pitch float64) (distance, height float64, ok bool) {
	top, bottom := pitch+f.ray(in.TopPct), pitch+f.ray(in.BottomPct)
	if top >= math.Pi/2 || bottom <= -math.Pi/2 || bottom > 1e-9 {
		return 0, 0, false
	}
	a, b := math.Tan(top), math.Tan(bottom)
	d := in.SubjectCM / (a - b)
	h := max(0., -b*d)
	if !viewRange(d, .01, 1000000) || !viewRange(h, 0, 10000) {
		return 0, 0, false
	}
	return d / 100, h, true
}

// At a given camera height solve for pitch. With the lens below the
// subject's top the residual is monotone. Above the subject there can
// be two solutions. Choose the more distant one for a practical setup.
func (f viewFrame) aim(in ViewInput) (float64, bool) {
	if in.CameraCM == in.SubjectCM {
		return -f.ray(in.TopPct), true
	}
	span := f.ray(in.TopPct) - f.ray(in.BottomPct)
	// The two sight lines enclose span. Dot and cross products give
	// d² - H*cot(span)*d + h*(h-H) = 0, with d, H and h all in cm.
	b := in.SubjectCM / math.Tan(span)
	disc := b*b - 4*in.CameraCM*(in.CameraCM-in.SubjectCM)
	if disc < 0 {
		return 0, false
	}
	d := (b + math.Sqrt(disc)) / 2
	if d <= 0 {
		return 0, false
	}
	return -math.Atan2(in.CameraCM, d) - f.ray(in.BottomPct), true
}

// EstimateView produces one reproducible shooting setup. No hidden sensor
// assumption is made from the lens's actual focal length or camera brand.
func EstimateView(ex EXIF, v Vision, in ViewInput) (ViewPlan, error) {
	if err := in.validate(); err != nil {
		return ViewPlan{}, err
	}
	p := ViewPlan{Azimuth: in.Azimuth, Confidence: "待校准"}
	if in.CameraCM > 0 {
		p.CameraCM, p.HasCamera = in.CameraCM, true
		p.Evidence = append(p.Evidence, fmt.Sprintf("指定复拍机位高 %.0f cm，以镜头中心为准。", in.CameraCM))
	}
	switch {
	case in.Equivalent > 0:
		p.Equivalent = in.Equivalent
		p.Evidence = append(p.Evidence, fmt.Sprintf("手动等效焦距 %.1f mm。", in.Equivalent))
	case viewRange(ex.Equivalent, 1, 2400):
		p.Equivalent = ex.Equivalent
		p.Evidence = append(p.Evidence, fmt.Sprintf("EXIF 等效焦距 %.1f mm。", ex.Equivalent))
	default:
		p.Limits = append(p.Limits, "缺少等效焦距。可用实际焦距乘画幅系数，裁剪后需另行修正。")
	}
	if in.UseBounds {
		p.HasBounds, p.TopPct, p.BottomPct = true, in.TopPct, in.BottomPct
		p.Evidence = append(p.Evidence, fmt.Sprintf("已标注主体占画高 %.1f%%。", p.BottomPct-p.TopPct))
	} else if viewRange(v.Confidence, .30, 1) && viewRange(v.Top, 0, 1) && viewRange(v.Bottom, 0, 1) && v.Bottom-v.Top >= .08 {
		p.HasBounds, p.TopPct, p.BottomPct = true, v.Top*100, v.Bottom*100
		p.Evidence = append(p.Evidence, fmt.Sprintf("视觉关注区占画高约 %.0f%%，请核对头顶、脚底。", p.BottomPct-p.TopPct))
	}
	w, h := in.Width, in.Height
	if w == 0 || h == 0 {
		w, h = v.Cols, v.Rows
		if w > 0 && h > 0 {
			p.Limits = append(p.Limits, "画幅按分析网格近似，建议核对原图宽高。")
		}
	}
	aspect := float64(w) / float64(h)
	validSize := w > 0 && h > 0 && viewRange(aspect, .02, 50)
	if !validSize {
		p.Limits = append(p.Limits, "缺少有效画幅比例，无法换算视角。")
	}
	if in.UseHorizon {
		p.HorizonPct, p.HasHorizon = in.HorizonPct, true
		p.Evidence = append(p.Evidence, fmt.Sprintf("已标注地平线在画高 %.1f%% 处。", in.HorizonPct))
	} else if validSize {
		if y, a, ok := horizonClue(v.Lines, aspect); ok {
			p.HasHorizon, p.HorizonPct, p.HasRoll, p.Roll = true, y, true, a
			p.Evidence = append(p.Evidence, fmt.Sprintf("候选水平线在 %.1f%%，倾斜 %+.1f°。", y, a))
			p.Limits = append(p.Limits, "长边线可能是栏杆或墙沿，请手动确认真实地平线。")
		}
	}
	knownSize := in.SubjectCM > 0 && in.UseBounds
	if !knownSize {
		p.Limits = append(p.Limits, "推算距离需标注同一竖直物体的顶底并填写该段真实高度。")
	}
	if validSize && p.Equivalent > 0 {
		f := viewFrame{math.Hypot(36, 24) / math.Hypot(1, aspect) / p.Equivalent}
		if !in.UseHorizon && !(in.CameraCM > 0 && knownSize) {
			if y, angle, ok := verticalClue(v.Lines, aspect, f); ok {
				if p.HasHorizon && (math.Abs(p.HorizonPct-y) > 8 || math.Abs(angle-p.Roll) > 4) {
					p.HasHorizon, p.HasRoll = false, false
					p.Roll, p.HorizonPct = 0, 0
					p.Limits = append(p.Limits, "横线与竖线透视不符，请手动标地平线。")
				} else if !p.HasHorizon {
					p.HorizonPct, p.Roll, p.HasHorizon, p.HasRoll = y, angle, true, true
					p.Evidence = append(p.Evidence, fmt.Sprintf("由多条竖线透视推测地平线在 %.1f%% 处。", y))
					p.Limits = append(p.Limits, "假定这些长边在现实中平行且竖直，请核对。")
				}
			}
		}
		if in.CameraCM > 0 && knownSize {
			angle, ok := f.aim(in)
			if !ok || math.Abs(angle) >= math.Pi/2 {
				return ViewPlan{}, errors.New("这个高度无法拍到所标的主体占比，请降低机位或缩小主体占比。")
			}
			if p.HasHorizon {
				p.Limits = append(p.Limits, fmt.Sprintf("按指定高度重算，参考地平线对应角度 %+.1f°。", -f.ray(p.HorizonPct)/viewRad))
			}
			p.HorizonPct, p.HasHorizon = f.horizon(angle), true
			p.Roll, p.HasRoll = 0, false
			p.Confidence = "指定机位模拟"
		} else if in.UseHorizon {
			p.Confidence = "手动校准估算"
		} else if p.HasHorizon {
			p.Confidence = "低 · 待核对水平线"
		}
		if p.HasHorizon {
			p.HasPitch, p.Pitch = true, math.Atan((p.HorizonPct/100-.5)*f.heightOverF*math.Cos(p.Roll*viewRad))/viewRad
			if p.HorizonPct < 0 || p.HorizonPct > 100 {
				p.Evidence = append(p.Evidence, "地平线位于画面外。")
			}
			if in.CameraCM == 0 || !knownSize {
				g := viewFrame{f.heightOverF * math.Cos(p.Roll*viewRad)}
				errDeg := max(math.Abs(p.Pitch+g.ray(p.HorizonPct+1)/viewRad), math.Abs(p.Pitch+g.ray(p.HorizonPct-1)/viewRad))
				p.Limits = append(p.Limits, fmt.Sprintf("地平线偏移 1%% 画高，俯仰约变 %.2f°。", errDeg))
			}
			if knownSize {
				d, c, ok := f.solve(in, p.Pitch*viewRad)
				if ok {
					p.HasDistance, p.Distance, p.HasCamera, p.CameraCM = true, d, true, c
					if in.CameraCM == 0 {
						p.Limits = append(p.Limits, f.sensitivity(in, p))
					}
				} else if in.CameraCM > 0 {
					return ViewPlan{}, errors.New("当前机位超出可模拟范围，请调整高度或主体标线。")
				} else {
					p.Limits = append(p.Limits, "标线与同层站位不符，请核对地平线是否高于主体脚底。")
				}
			}
		} else if knownSize {
			// With no horizon we can offer only a level-camera trial range.
			p.Distance = in.SubjectCM / ((in.BottomPct - in.TopPct) * f.heightOverF)
			p.HasDistance = viewRange(p.Distance, .01, 10000)
			if !p.HasDistance {
				p.Distance = 0
			}
			p.Confidence = "假定平拍 · 试拍起点"
			p.Evidence = append(p.Evidence, "距离按平拍试算。请标地平线或指定机位高确认角度。")
		}
	}
	if !p.HasHorizon && !knownSize {
		p.Limits = append(p.Limits, "若能辨认地平线，请在画面中心列标出它的位置，以估算俯仰。")
	}
	if !p.HasDistance && viewRange(ex.Distance, .05, 10000) {
		p.Evidence = append(p.Evidence, fmt.Sprintf("EXIF 对焦距离 %.2f m，仅作试拍参考。", ex.Distance))
	}
	if p.HasDistance || p.HasPitch {
		p.Limits = append(p.Limits, "假设画面平正、主体近中轴、原图居中无裁剪，广角畸变与后期校正会影响结果。")
	}
	p.directions()
	return p, nil
}

func (p *ViewPlan) directions() {
	a := p.Azimuth * viewRad
	if p.HasDistance {
		p.LeftM, p.ForwardM = p.Distance*math.Sin(a), p.Distance*math.Cos(a)
	}
	where := "主体正前方"
	if math.Abs(p.Azimuth) == 180 {
		where = "主体正后方"
	} else if p.Azimuth != 0 {
		side := "左"
		if p.Azimuth > 0 {
			side = "右"
		}
		where = fmt.Sprintf("从主体正前方向主体自身%s侧绕 %.0f°", side, math.Abs(p.Azimuth))
	}
	s := "试拍站位 · " + where
	if p.HasDistance {
		s += fmt.Sprintf("，距主体水平约 %.2f m", p.Distance)
	}
	p.Advice = append(p.Advice, s+"。")
	vertical := "从平拍开始，检查主体与背景交叠。"
	if p.HasPitch {
		switch {
		case p.Pitch > .2:
			vertical = fmt.Sprintf("镜头上仰约 %.1f°。", p.Pitch)
		case p.Pitch < -.2:
			vertical = fmt.Sprintf("镜头下俯约 %.1f°。", -p.Pitch)
		default:
			vertical = "镜头接近水平。"
		}
	}
	if p.HasCamera {
		vertical = fmt.Sprintf("镜头中心离地约 %.0f cm，", p.CameraCM) + vertical
	}
	p.Advice = append(p.Advice, vertical)
	if p.HasBounds {
		p.Advice = append(p.Advice, fmt.Sprintf("核对上方留白 %.0f%%、下方留白 %.0f%%，先调整透视再裁切。", p.TopPct, 100-p.BottomPct))
	}
	p.Limits = append(p.Limits, "单张照片无法唯一确定绕主体的方位角，站位为练习建议。")
}

// Evaluate four perturbations, rather than assigning an unsupported confidence
// interval. This isolates the effect of marking a short reference imprecisely.
func (f viewFrame) sensitivity(in ViewInput, p ViewPlan) string {
	var drift, delta float64
	original := in
	for _, top := range []float64{original.TopPct - 1, original.TopPct + 1} {
		for _, bottom := range []float64{original.BottomPct - 1, original.BottomPct + 1} {
			if bottom <= top {
				return "标线过近，建议改选占画面更大的参照物。"
			}
			in.TopPct, in.BottomPct = top, bottom
			d, h, ok := f.solve(in, p.Pitch*viewRad)
			if !ok {
				return "标线误差可能改变推算结果，请核对顶底。"
			}
			drift = max(drift, math.Abs(d-p.Distance))
			delta = max(delta, math.Abs(h-p.CameraCM))
		}
	}
	return fmt.Sprintf("顶底各偏移 ±1%% 画高试算，距离最多变 %.2f m，机高最多变 %.1f cm。", drift, delta)
}
