package photolab

import (
	"errors"
	"fmt"
	"math"
	"strings"
)

// Kit is a pairing. Min and Max are actual focal lengths in mm. Wide is the
// smallest supported f-number across the chosen range (for variable apertures,
// enter the telephoto value, or create a separate profile per focal length).
type Kit struct {
	Camera, Lens, Lighting string
	Crop, Min, Max, Wide   float64
}

func (k Kit) Validate() error {
	if strings.TrimSpace(k.Camera) == "" || strings.TrimSpace(k.Lens) == "" || len([]rune(k.Camera)) > 80 || len([]rune(k.Lens)) > 80 || len([]rune(k.Lighting)) > 120 || strings.ContainsAny(k.Camera+k.Lens+k.Lighting, "\x00\r\n") {
		return errors.New("请填写相机与镜头名称，单项最多 80 字")
	}
	if !(k.Crop >= 0.3 && k.Crop <= 12 && k.Min >= 1 && k.Min <= k.Max && k.Max <= 2400 && k.Wide >= .5 && k.Wide <= 64) {
		return errors.New("画幅系数 0.3–12，焦段 1–2400 mm，最大光圈 F0.5–64")
	}
	return nil
}

type Setup struct{ Focal, Aperture, Distance float64 }
type Optics struct {
	Equivalent, Horizontal, Width, Hyperfocal, Near, Far float64
}

// Simulate uses a 36 mm / crop sensor width (3:2), circle of confusion
// 0.03 mm / crop, and the thin lens model. All output distances are meters.
func Simulate(k Kit, s Setup) (Optics, error) {
	if e := k.Validate(); e != nil {
		return Optics{}, e
	}
	if !(s.Focal >= k.Min && s.Focal <= k.Max && s.Aperture >= k.Wide && s.Aperture <= 128 && s.Distance >= 0.05 && s.Distance <= 10000 && s.Distance*1000 > s.Focal) {
		return Optics{}, errors.New("请核对焦段、光圈和对焦距离（米），数值须在器材范围内")
	}
	f, d := s.Focal, s.Distance*1000
	h := f * f / (s.Aperture * (0.03 / k.Crop))
	out := Optics{Equivalent: f * k.Crop, Horizontal: 2 * math.Atan(18/(k.Crop*f)) * 180 / math.Pi, Width: 36 * (d - f) / (k.Crop * f) / 1000, Hyperfocal: (h + f) / 1000, Near: s.Distance * h / (h + (d - f)), Far: math.Inf(1)}
	if d-f < h {
		out.Far = s.Distance * h / (h - (d - f))
	}
	return out, nil
}
func (o Optics) Span() string {
	if math.IsInf(o.Far, 1) {
		return fmt.Sprintf("%.3g m – ∞", o.Near)
	}
	return fmt.Sprintf("%.4g – %.4g m", o.Near, o.Far)
}

// When equivalent focal length is absent do not infer a sensor from branding.
func Suggest(k Kit, ex EXIF) Setup {
	focal := ex.Focal
	if ex.Equivalent > 0 {
		focal = ex.Equivalent / k.Crop
	}
	if focal <= 0 {
		focal = 50 / k.Crop
	}
	focal = min(k.Max, max(k.Min, focal))
	aperture := ex.Aperture
	if aperture <= 0 || aperture > 128 {
		aperture = 2.8
	}
	if ex.Equivalent > 0 && ex.Focal > 0 && ex.Aperture > 0 && ex.Aperture <= 128 {
		aperture = ex.Aperture * (ex.Equivalent / ex.Focal) / k.Crop
	}
	aperture = min(128, max(k.Wide, aperture))
	// Frame a 2m wide scene when a comparable focus distance is unavailable.
	d := focal/1000 + 2*focal*k.Crop/36
	if ex.Distance > 0 && ex.Equivalent > 0 {
		d = ex.Distance * (focal * k.Crop) / ex.Equivalent
	}
	return Setup{focal, aperture, min(10000, max(.05, focal/1000+.01, d))}
}

func Recommend(gear []Kit, ex EXIF) int {
	best, loss := -1, math.Inf(1)
	for i, k := range gear {
		if k.Validate() != nil {
			continue
		}
		s := Suggest(k, ex)
		target := ex.Equivalent
		if target <= 0 {
			target = ex.Focal * k.Crop
		}
		if target <= 0 {
			target = 50
		}
		penalty := math.Abs(math.Log(s.Focal * k.Crop / target))
		if ex.Aperture > 0 {
			ap := ex.Aperture
			if ex.Equivalent > 0 && ex.Focal > 0 {
				ap *= ex.Equivalent / ex.Focal / k.Crop
			}
			penalty += .35 * math.Abs(math.Log(s.Aperture/ap))
		}
		if penalty < loss {
			best, loss = i, penalty
		}
	}
	return best
}

func MatchNote(k Kit, ex EXIF, s Setup) string {
	if ex.Equivalent <= 0 {
		if ex.Focal > 0 {
			return "缺少原片等效焦距，暂按实际焦距选镜头。先对照画面边界取景，再调整机位。"
		}
		return "原片未记录焦距。以等效 50 mm 附近练习，先用机位确定前后景关系。"
	}
	ratio := s.Focal * k.Crop / ex.Equivalent
	if math.Abs(ratio-1) < .02 {
		return "视角接近。优先匹配机位与拍摄高度，再调整主体到背景的间距。"
	}
	return fmt.Sprintf("原片等效 %g mm。同样取景时尝试约 %.2f 倍原拍摄距离，注意移动机位会改变透视。", ex.Equivalent, ratio)
}

// Explain uses only measured evidence. Never infer an author’s intent or
// fabricate capture settings from brightness, depth or a missing EXIF block.
func Explain(ex EXIF, v Vision) string {
	note := "先观察主体轮廓与背景的重叠，再左右移动半步，比较画面边缘的干扰。"
	if v.Confidence > 0 && v.Composition != "" {
		note = fmt.Sprintf("画面接近%s，视觉重心距左 %.0f%%、距顶 %.0f%%。", v.Composition, 100*v.X, 100*v.Y)
		switch v.Composition {
		case "中心构图", "对称构图":
			note += "尝试对齐中轴，再把主体移至三分线，对比稳定感。"
		case "三分法", "偏置构图", "留白构图":
			note += "对比两侧留白，给动作或视线方向预留空间。"
		case "对角线", "水平分割", "垂直分割":
			note += "沿主要线条调整机位，观察线条是否把视线引向主体。"
		default:
			note += "留意周围亮斑是否抢走视线。"
		}
	}
	if v.Light != "" && v.Cols > 0 {
		note += "画面" + v.Light + "，亮部也可能是浅色物体。"
	}
	if ex.Aperture > 0 {
		if ex.Aperture <= 2.8 {
			note += fmt.Sprintf("记录为 F%g。试着收小一档，比较背景细节与主体清晰范围。", ex.Aperture)
		} else {
			note += fmt.Sprintf("记录为 F%g。可先固定机位，开大一档观察层次变化。", ex.Aperture)
		}
	}
	return note
}

func (s Setup) Exposure(crop float64, moving bool) string {
	limit := max(125., s.Focal*crop*1.5)
	if moving {
		limit = max(limit, 1000)
	}
	shutter := 8000
	for _, speed := range []int{125, 160, 200, 250, 320, 400, 500, 640, 800, 1000, 1250, 1600, 2000, 2500, 3200, 4000, 5000, 6400, 8000} {
		if float64(speed) >= limit {
			shutter = speed
			break
		}
	}
	return fmt.Sprintf("试拍起点  %.4g mm · F%.3g · 1/%ds · 自动 ISO。按现场测光和运动速度调整。", s.Focal, s.Aperture, shutter)
}

// Answer is an offline intent matcher. Its output is practice guidance, not
// an EXIF reconstruction; allow several intents in one prompt.
func Answer(question string, ex EXIF, v Vision, k Kit, s Setup) string {
	q := strings.ToLower(strings.TrimSpace(question))
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(q, w) {
				return true
			}
		}
		return false
	}
	var notes []string
	add := func(text string) { notes = append(notes, text) }
	if has("原图", "原片", "记录", "参数", "光圈", "快门", "焦距", "iso", "相机", "机身", "镜头", "器材", "exif", "camera", "lens") {
		meta := strings.TrimSpace(strings.Join([]string{ex.Camera, ex.Lens, ex.Summary()}, " "))
		if meta == "" {
			meta = "缺少机身、镜头和曝光参数，不从画面猜测型号。"
		}
		add("文件记录  " + meta)
	}
	if has("构图", "取景", "留白", "主体", "好看", "视觉", "裁剪", "姿势", "姿态", "composition") {
		add(Explain(ex, v))
	}
	if has("焦距", "视角", "机位", "复拍", "怎么拍", "拍出", "镜头", "器材", "拍摄", "距离", "lens", "focal") {
		add(fmt.Sprintf("用 %s 配 %s，从 %.3g m 试拍。", k.Camera, k.Lens, s.Distance) + MatchNote(k, ex, s))
	}
	if has("光圈", "虚化", "景深", "背景", "距离", "aperture", "bokeh") {
		if o, e := Simulate(k, s); e == nil {
			add(fmt.Sprintf("按当前 %.4g mm、F%.3g、%.3g m 模拟，景深范围 %s。保持构图，增大主体到背景的距离，可进一步柔化背景。", s.Focal, s.Aperture, s.Distance, o.Span()))
		}
	}
	moving := has("跑", "运动", "跳", "抓拍", "走动", "动作", "motion")
	if moving || has("曝光", "快门", "iso", "参数", "复拍", "怎么拍", "拍出", "拍摄", "shutter") {
		add(s.Exposure(k.Crop, moving))
		if moving {
			add("使用连续对焦追踪主体，放大检查边缘有无拖影。")
		}
	}
	if has("布光", "光线", "自然光", "柔光", "补光", "侧光", "逆光", "闪光", "灯", "光源", "light") {
		if v.Light != "" && v.Cols > 0 {
			add("观察到" + v.Light + "。亮度分布无法确定灯位或数量。")
		}
		light := "让主体靠窗，以白墙反光减淡阴影。"
		if k.Lighting != "" {
			light = "可用设备为 " + k.Lighting + "。先单独测试主光，再按阴影浓度加补光。"
		}
		add(light + "在复拍模拟中移动主光，尝试 45° 侧前光与侧逆光。")
	}
	if has("色", "后期", "调", "风格", "lr", "lightroom", "color") {
		if v.Tone != "" && v.Cols > 0 {
			add(fmt.Sprintf("画面呈%s，高光占 %.1f%%、阴影占 %.1f%%。", v.Tone, 100*v.Highlights, 100*v.Shadows))
		}
		add("先校白平衡和曝光，再微调曲线。高光偏多时先看高光警告，暗部过重时局部提亮，最后对比原图饱和度。")
	}
	if len(notes) == 0 {
		add("离线教练支持构图、光线、参数、镜头、调色和复拍。可以试问「用我的镜头怎么拍出这样的背景虚化？」")
	}
	return strings.Join(notes, "\n\n")
}
