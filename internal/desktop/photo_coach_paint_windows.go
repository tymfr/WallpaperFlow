package desktop

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"

	"photo-rotator/internal/photolab"
)

func (u *coachUI) paint(dc uintptr) {
	box(dc, rect{0, 0, 942, 584}, bg, bg, 0)
	if !u.permitted() {
		return
	}
	label(dc, rect{24, 6, 237, 62}, "私人摄影教练", desk.title, ink, 0)
	label(dc, rect{214, 11, 406, 62}, "PHOTO   /   PRACTICE", smallFont, teal, 0)
	status := []string{"器材组合保存在本机。定焦镜头的焦段起点与终点填相同数值。", "模拟基于 3:2 画幅、薄透镜与 0.03 mm ÷ 画幅系数的弥散圆，实际镜头可能不同。", "离线解答按关键词匹配，参考复拍模拟的当前数值。本机模型需自行选择组件。", "模型路径仅在本次会话使用。每次运行前都会请你确认。"}[u.page]
	if u.notice != "" {
		status = u.notice
	}
	label(dc, rect{24, 542, 916, 581}, status, smallFont, teal, 0x8000)
	switch u.page {
	case 0:
		u.paintGear(dc)
	case 1:
		u.paintSim(dc)
	case 2:
		u.reference(dc, 329)
		studioCard(dc, rect{338, 73, 918, 536}, "问摄影教练")
		label(dc, rect{550, 89, 891, 124}, u.kit().Camera+"  ·  "+u.kit().Lens, smallFont, teal, 2|0x8000)
		label(dc, rect{44, 479, 301, 514}, "点击问题，立即离线解答", smallFont, muted, 1)
	case 3:
		u.paintModels(dc)
	}
}
func (u *coachUI) reference(dc uintptr, right int32) {
	box(dc, rect{22, 73, right, 536}, white, studioLine, 16)
	b := rect{41, 93, right - 19, 250}
	if u.path != "" {
		u.picture(dc, u.path, b)
	} else {
		box(dc, b, studioNavy, studioNavy, 12)
		label(dc, b, "选择作品后可对照参考图", smallFont, studioTeal, 1)
	}
	text := strings.TrimSpace(u.ex.Camera + "  " + u.ex.Lens)
	if text == "" {
		text = "未记录相机和镜头"
	}
	label(dc, rect{43, 260, right - 20, 288}, text, boldFont, ink, 0x8000)
	meta := u.ex.Summary()
	if meta == "" {
		meta = "未读取到曝光参数"
	}
	label(dc, rect{43, 288, right - 20, 315}, meta, smallFont, muted, 0x8000)
}
func (u *coachUI) paintGear(dc uintptr) {
	u.reference(dc, 382)
	label(dc, rect{42, 318, 363, 349}, fmt.Sprintf("选择组合   ·   已保存 %d 组", len(u.gear.Kits)), font, teal, 0)
	studioWrap(dc, rect{42, 463, 364, 520}, "每组可保存一台相机、一支镜头与可用灯光。可以为同一机身添加多组镜头。", muted)
	studioCard(dc, rect{398, 73, 918, 536}, "编辑器材组合")
	for i, text := range []string{"相机名称", "镜头名称", "画幅系数", "焦段起点  mm", "焦段终点  mm", "最大光圈  F", "灯光及附件"} {
		y := int32(135 + i*46)
		label(dc, rect{435, y, 568, y + 29}, text, font, ink, 0)
	}
	label(dc, rect{563, 88, 881, 121}, "全画幅 1   /   APS-C 常用 1.5 或 1.6", smallFont, muted, 2)
	label(dc, rect{562, 476, 701, 514}, "变光圈填长焦端", smallFont, muted, 1)
}
func (u *coachUI) paintModels(dc uintptr) {
	studioCard(dc, rect{23, 73, 919, 535}, "专业模式   ·   本机多模态模型")
	label(dc, rect{65, 114, 888, 147}, "选用可信的 llama.cpp 实验版多模态工具。无需安装服务，拾景不会下载模型。", font, muted, 0)
	for i, path := range []string{u.model.exe, u.model.weights, u.model.projector} {
		y := int32(153 + 72*i)
		box(dc, rect{65, y, 703, y + 53}, pale, pale, 10)
		label(dc, rect{81, y, 215, y + 53}, []string{"01   工具", "02   主模型", "03   视觉投影"}[i], boldFont, teal, 0)
		text := []string{"llama-mtmd-cli.exe", "视觉语言模型的 .gguf 权重", "配套的 mmproj-*.gguf"}[i]
		if path != "" {
			text = "已选   " + filepath.Base(path)
		}
		label(dc, rect{223, y, 676, y + 53}, text, font, ink, 0x8000)
	}
	studioWrap(dc, rect{67, 375, 878, 463}, "例如支持视觉的量化小模型和同版本投影文件。内存用量取决于模型和运行库。每次调用使用 4 个 CPU 线程、4096 上下文、最多 512 个生成词元，3 分钟后自动取消。\n以 --offline 运行外部程序，使用去除拍摄信息的缩略图和问题临时文件。请确认工具、依赖和模型来源可信。", muted)
	label(dc, rect{226, 473, 881, 509}, "选择完成后回到「摄影问答」，输入问题并点击「本机模型问答」。", font, teal, 2)
}
func (u *coachUI) paintSim(dc uintptr) {
	studioCard(dc, rect{22, 73, 482, 536}, "复拍参数")
	label(dc, rect{190, 88, 454, 122}, "调整下方数值，实时查看变化", smallFont, muted, 2)
	for i, s := range []string{"实际焦距  mm", "光圈  F", "对焦距离  m"} {
		x := int32(50 + i*139)
		label(dc, rect{x, 174, x + 132, 203}, s, smallFont, ink, 0)
	}
	setup, opt, e := u.simulation()
	k := u.kit()
	if e == nil {
		box(dc, rect{50, 254, 454, 351}, pale, pale, 12)
		for i, v := range []string{fmt.Sprintf("等效焦距    %.3g mm", opt.Equivalent), fmt.Sprintf("水平视角    %.1f°", opt.Horizontal), "景深   " + opt.Span(), fmt.Sprintf("视野宽    %.3g m", opt.Width)} {
			x, y := int32(63+208*(i%2)), int32(263+39*(i/2))
			label(dc, rect{x, y, x + 187, y + 41}, v, font, teal, 0x8000)
		}
		studioWrap(dc, rect{50, 362, 454, 414}, setup.Exposure(k.Crop, false), ink)
		studioWrap(dc, rect{50, 416, 454, 481}, photolab.MatchNote(k, u.ex, setup), muted)
		label(dc, rect{50, 481, 281, 522}, fmt.Sprintf("超焦距  %.3g m", opt.Hyperfocal), font, teal, 0x8000)
	} else {
		studioWrap(dc, rect{50, 266, 454, 449}, fmt.Sprintf("%s\n\n当前组合支持 %g–%g mm，光圈数值从 F%g 起。", e, k.Min, k.Max, k.Wide), muted)
	}
	studioCard(dc, rect{496, 73, 918, 536}, "布光实验   ·   俯视示意")
	label(dc, rect{714, 87, 895, 124}, "拖动三个圆点", smallFont, teal, 2)
	u.paintLight(dc)
}

var coachMap = rect{520, 135, 894, 403}

func (u *coachUI) resetLight() {
	u.points = [3]point{{594, 213}, {714, 265}, {708, 359}}
	u.drag = -1
}
func (u *coachUI) lightEvent(msg uint32, p point) bool {
	switch msg {
	case 0x201:
		for i, v := range u.points {
			x, y := float64(v.X-p.X), float64(v.Y-p.Y)
			if x*x+y*y <= 25*25 {
				u.drag = i
				user.NewProc("SetCapture").Call(u.h)
				return true
			}
		}
	case 0x200, 0x202:
		if u.drag < 0 {
			return false
		}
		p.X = min(max(p.X, coachMap.Left+26), coachMap.Right-26)
		p.Y = min(max(p.Y, coachMap.Top+26), coachMap.Bottom-26)
		for i, v := range u.points {
			x, y := v.X-p.X, v.Y-p.Y
			if i != u.drag && x*x+y*y < 52*52 {
				p = u.points[u.drag]
				break
			}
		}
		u.points[u.drag] = p
		if msg == 0x202 {
			u.drag = -1
			user.NewProc("ReleaseCapture").Call()
		}
		u.redraw()
		return true
	case 0x215:
		u.drag = -1
	}
	return false
}
func coachAngle(p [3]point) (float64, string, string) {
	ray := func(v point) float64 { return math.Atan2(float64(v.Y-p[1].Y), float64(v.X-p[1].X)) }
	a := math.Abs(math.Remainder(ray(p[0])-ray(p[2]), 2*math.Pi)) * 180 / math.Pi
	switch {
	case a < 20:
		return a, "顺光", "光线来自相机方向，面部明暗差可能较小。"
	case a < 70:
		return a, "侧前光", "留意靠近主光的一侧，在另一侧用反光板调整反差。"
	case a < 110:
		return a, "侧光", "观察轮廓和纹理，让主体略朝向光源。"
	case a < 155:
		return a, "侧逆光", "以边缘亮线分离主体，观察暗侧是否需要补光。"
	default:
		return a, "逆光", "注意背景高光，按主体曝光并考虑正面补光。"
	}
}
func (u *coachUI) paintLight(dc uintptr) {
	box(dc, coachMap, studioNavy, studioNavy, 16)
	line := func(a, b point, color uintptr) {
		gdi.NewProc("SetDCPenColor").Call(dc, rgb(color))
		gdi.NewProc("MoveToEx").Call(dc, uintptr(a.X), uintptr(a.Y), 0)
		gdi.NewProc("LineTo").Call(dc, uintptr(b.X), uintptr(b.Y))
	}
	for x := int32(556); x < 886; x += 37 {
		line(point{x, 147}, point{x, 390}, 0x1a3247)
	}
	for y := int32(158); y < 396; y += 37 {
		line(point{533, y}, point{883, y}, 0x1a3247)
	}
	gold := uintptr(0xffcd77)
	line(u.points[0], u.points[1], gold)
	line(u.points[1], u.points[2], studioTeal)
	for i, p := range u.points {
		b := rect{p.X - 24, p.Y - 24, p.X + 24, p.Y + 24}
		c := []uintptr{gold, 0xe9f4ff, studioTeal}[i]
		box(dc, b, c, c, 24)
		label(dc, b, []string{"主光", "主体", "机位"}[i], smallFont, studioNavy, 1)
	}
	angle, name, tip := coachAngle(u.points)
	label(dc, rect{523, 410, 894, 443}, fmt.Sprintf("%s   ·   主光与机位夹角 %.0f°", name, angle), boldFont, teal, 0)
	studioWrap(dc, rect{523, 448, 892, 480}, tip, muted)
	label(dc, rect{523, 484, 758, 521}, "示意图不代表原片灯位", smallFont, muted, 0)
}
