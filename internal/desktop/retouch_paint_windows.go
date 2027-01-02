package desktop

import (
	"fmt"
	"path/filepath"
	"unsafe"
)

func (u *rtUI) canvas() rect { return rect{12, 92, u.width - 338, u.height - 175} }

// Anchor the comparison slider to the visible photo, excluding letterboxing.
const rtSplitScale = 10000

func (u *rtUI) splitSpan() (int32, int32) {
	c := u.canvas()
	left := max(c.Left, u.view.Left)
	return left, max(1, min(c.Right, u.view.Right)-left)
}

func (u *rtUI) splitX() int32 {
	left, w := u.splitSpan()
	return left + min(w-1, (w*int32(u.split)+rtSplitScale/2)/rtSplitScale)
}

func (u *rtUI) dragSplit(x int32) {
	left, w := u.splitSpan()
	u.split = int((min(w, max(0, x-left))*rtSplitScale + w/2) / w)
}

func (u *rtUI) image(dc uintptr) {
	p := u.photo
	if p == nil || len(u.pixels) == 0 {
		return
	}
	c := u.canvas()
	w, h := int(c.Right-c.Left), int(c.Bottom-c.Top)
	z := float64(u.zoom)
	if z == 0 {
		z = min(float64(w)/float64(p.size.w), float64(h)/float64(p.size.h))
		u.panX = 0
		u.panY = 0
	}
	u.factor = z
	dw, dh := int(float64(p.size.w)*z), int(float64(p.size.h)*z)
	dx, dy := (w-dw)/2, (h-dh)/2
	if dw > w {
		dx = max(w-dw, min(0, dx-int(float64(u.panX)*z)))
		u.panX = float64((w-dw)/2-dx) / z
	}
	if dh > h {
		dy = max(h-dh, min(0, dy-int(float64(u.panY)*z)))
		u.panY = float64((h-dh)/2-dy) / z
	}
	x, y := c.Left+int32(dx), c.Top+int32(dy)
	u.view = rect{x, y, x + int32(dw), y + int32(dh)}
	div := u.splitX()
	info := [10]int32{40, int32(p.size.w), -int32(p.size.h), 1 | 32<<16}
	draw := func(pix []byte, right int32) {
		gdi.NewProc("SaveDC").Call(dc)
		gdi.NewProc("IntersectClipRect").Call(dc, uintptr(c.Left), uintptr(c.Top), uintptr(right), uintptr(c.Bottom))
		gdi.NewProc("SetStretchBltMode").Call(dc, 4)
		gdi.NewProc("SetBrushOrgEx").Call(dc, 0, 0, 0)
		gdi.NewProc("StretchDIBits").Call(dc, uintptr(x), uintptr(y), uintptr(dw), uintptr(dh), 0, 0, uintptr(p.size.w), uintptr(p.size.h), uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&info)), 0, 0xcc0020)
		gdi.NewProc("RestoreDC").Call(dc, ^uintptr(0))
	}
	draw(u.pixels, c.Right)
	if u.inspect != 0 {
		u.drawInspection(dc, c)
	}
	if u.show && len(u.mask) > 0 {
		// Composite only the visible area, not an additional full-resolution image.
		a, b := max(c.Left, x), max(c.Top, y)
		rw, rh := min(c.Right, u.view.Right)-a, min(c.Bottom, u.view.Bottom)-b
		if rw > 0 && rh > 0 {
			buf := make([]byte, 4*rw*rh)
			for j := range rh {
				for i := range rw {
					idx := int(float64(j+b-y)/z)*p.size.w + int(float64(i+a-x)/z)
					alpha := float64(u.mask[idx]) * float64(u.opacity) / 25500
					for k, value := range []float64{170, 216, 24} {
						buf[4*(j*rw+i)+int32(k)] = byte(float64(u.pixels[idx*4+k])*(1-alpha) + value*alpha)
					}
					buf[4*(j*rw+i)+3] = 255
				}
			}
			flowBlit(dc, a, b, rw, rh, buf)
		}
	}
	if u.mark && u.drag == 83 {
		r := rect{min(u.anchor.X, u.pointer.X), min(u.anchor.Y, u.pointer.Y), max(u.anchor.X, u.pointer.X), max(u.anchor.Y, u.pointer.Y)}
		for _, b := range []rect{{r.Left, r.Top, r.Right, r.Top + 2}, {r.Left, r.Bottom - 2, r.Right, r.Bottom}, {r.Left, r.Top, r.Left + 2, r.Bottom}, {r.Right - 2, r.Top, r.Right, r.Bottom}} {
			box(dc, b, teal, teal, 0)
		}
	}
	if !u.hand && u.drag != 81 && !u.mark && !u.compare && u.tab >= rtLocal && c.contains(u.pointer) && u.view.contains(u.pointer) {
		x, y := u.pointer.X, u.pointer.Y
		r := int32(float64(u.brush) * max(1, z) / 2)
		gdi.NewProc("SaveDC").Call(dc)
		gdi.NewProc("IntersectClipRect").Call(dc, uintptr(c.Left), uintptr(c.Top), uintptr(c.Right), uintptr(c.Bottom))
		for _, id := range []uintptr{5, 6} {
			obj, _, _ := gdi.NewProc("GetStockObject").Call(id)
			gdi.NewProc("SelectObject").Call(dc, obj)
		}
		gdi.NewProc("Ellipse").Call(dc, uintptr(x-r), uintptr(y-r), uintptr(x+r+1), uintptr(y+r+1))
		gdi.NewProc("RestoreDC").Call(dc, ^uintptr(0))
	}
	if u.compare {
		draw(p.src, min(div, c.Right))
		if div >= c.Left && div < c.Right {
			box(dc, rect{div - 1, c.Top, div + 1, c.Bottom}, white, white, 0)
			box(dc, rect{div - 12, (c.Top+c.Bottom)/2 - 12, div + 12, (c.Top+c.Bottom)/2 + 12}, white, teal, 12)
			label(dc, rect{div - 12, (c.Top+c.Bottom)/2 - 12, div + 12, (c.Top+c.Bottom)/2 + 12}, "↔", font, ink, 1)
		}
		for i, name := range []string{"原图", "精修"} {
			x := 23 + int32(i)*(c.Right-94)
			b := rect{x, 104, x + 55, 131}
			box(dc, b, white, white, 5)
			label(dc, b, name, smallFont, ink, 1)
		}
	}
}
func (u *rtUI) paint(dc uintptr) {
	dx, dy := u.width-1100, u.height-660
	u.hit = map[int]rect{}
	const edge = 0xdce6ea
	box(dc, rect{0, 0, u.width, u.height}, bg, bg, 0)
	// Reclaim the repeated panel heading on short windows, keeping row spacing intact.
	sideShift := int32(0)
	if dy < 0 {
		sideShift = -41
	}
	txt := func(x, y, w int32, s string, color uintptr) {
		if x >= 776+dx && y >= 101 && y < 540 {
			y += sideShift
		}
		label(dc, rect{x, y, x + w, y + 28}, s, font, color, 0x8800)
	}
	btn := func(id int, x, y, w int32, s string, on bool) {
		if y == 10 && dx < 0 {
			if id >= 10 && id <= 13 {
				x -= dx
			}
			x, w = x*u.width/1100, w*u.width/1100
		}
		if x >= 776+dx && y >= 101 && (y < 540 || id == 31) {
			y += sideShift
		}
		r := rect{x, y, x + w, y + 30}
		u.hit[id] = r
		fill, line, fg := uintptr(white), uintptr(edge), uintptr(ink)
		if on {
			fill, line, fg = pale, teal, readable95(teal, pale)
		}
		if id == 9 {
			fill, line, fg = teal, teal, accentText()
		}
		box(dc, r, fill, line, 6)
		if !markedCaption(dc, r, s, font, fg) {
			label(dc, r, s, font, fg, 1)
		}
	}
	btn(1, 12, 10, 120, "＋ 添加目录", true)
	btn(2, 141, 10, 120, "＋ 添加照片", true)
	btn(3, 271, 10, 130, rtCheck(u.deep)+"包含子目录", u.deep)
	opts := u.defaults
	if len(u.items) > 0 {
		opts = u.items[u.index].Edit.Options
	}
	btn(46, 410, 10, 111, "识别 · "+opts.label()+" ▾", false)
	btn(47, 526, 10, 79, "重新识别", false)
	btn(48, 610, 10, 82, "框选人脸", u.mark)
	btn(10, 698+dx, 10, 90, "清空列表", false)
	btn(11, 821+dx, 10, 80, "撤销", false)
	btn(12, 912+dx, 10, 80, "重做", false)
	btn(13, 1004+dx, 10, 84, "重置", false)
	box(dc, rect{10, 51, 764 + dx, 589 + dy}, white, edge, 9)
	name := "照片预览"
	if len(u.items) > 0 {
		name = filepath.Base(u.items[u.index].Path)
	}
	if u.zoom > 0 && u.tab >= rtLocal && !u.compare {
		if dx > -110 {
			txt(20, 57, 135+dx, name, ink)
		}
		btn(49, 161+dx, 56, 93, "抓手平移", u.hand)
	} else {
		txt(20, 57, 230+dx, name, ink)
	}
	for i, n := range []string{"适应", "100%", "200%", "400%"} {
		btn(14+i, int32(260+i*72)+dx, 56, 67, n, u.zoom == []int{0, 1, 2, 4}[i])
	}
	btn(18, 553+dx, 56, 95, "左右对比", u.compare)
	maskLabel := "显示蒙版"
	if u.tab == rtLocal {
		maskLabel = "编辑蒙版"
	} else if u.tab == rtMask {
		maskLabel = "查看效果"
	}
	btn(19, 654+dx, 56, 100, maskLabel, u.show)
	box(dc, u.canvas(), bg, bg, 0)
	if u.photo != nil {
		u.image(dc)
	} else {
		title := "添加目录或选择多张照片"
		if u.loading {
			title = "正在读取照片…"
		} else if len(u.items) > 0 {
			title = u.notice
		}
		label(dc, rect{25, 216 + dy/2, 751 + dx, 275 + dy/2}, title, headingFont, ink, 1)
		label(dc, rect{25, 280 + dy/2, 751 + dx, 316 + dy/2}, "本机处理  ·  调整一张样片，再批量应用到勾选的照片", font, muted, 1)
	}
	txt(19, 490+dy, 172, fmt.Sprintf("已选 %d / %d", u.selected(), len(u.items)), ink)
	btn(20, 190, 489+dy, 92, "全选 / 取消", false)
	hint := "点缩略图预览 · 点勾选框选片 · 右键拖动平移"
	if u.zoom > 0 {
		hint = "左键拖动照片 · 右键也可平移"
		if u.compare {
			hint = "拖动照片平移 · 拖动分隔线对比"
		} else if u.tab >= rtLocal && !u.hand {
			hint = "左键涂抹 · 右键平移 · 可切换抓手平移"
		}
	}
	txt(297, 490+dy, 368+min(dx, 0), hint, muted)
	btn(21, 674+dx, 489+dy, 34, "‹", false)
	btn(22, 717+dx, 489+dy, 34, "›", false)
	for j := 0; j < 8 && u.offset+j < len(u.items); j++ {
		i := u.offset + j
		it := u.items[i]
		step := 93 + min(dx, 0)/8
		x := 17 + int32(j)*step + max(dx, 0)/2
		r := rect{x, 524 + dy, x + step - 6, 584 + dy}
		line := uintptr(edge)
		if i == u.index {
			line = teal
		}
		box(dc, r, line, line, 4)
		drawGalleryImage(dc, u.thumbs.get(it.Path), rect{x + 2, 526 + dy, r.Right - 2, 582 + dy})
		u.hit[60+j] = rect{x + 24, 524 + dy, r.Right, 584 + dy}
		u.hit[70+j] = rect{x, 524 + dy, x + 24, 584 + dy}
		check := rect{x + 2, 526 + dy, x + 23, 547 + dy}
		box(dc, check, white, line, 3)
		if it.Selected {
			box(dc, check, teal, teal, 3)
			label(dc, check, "✓", font, accentText(), 1)
		}
	}
	box(dc, rect{776 + dx, 51, 1090 + dx, 589 + dy}, white, edge, 9)
	if sideShift == 0 {
		label(dc, rect{792 + dx, 58, 1074 + dx, 95}, "人像精修", headingFont, ink, 0)
	}
	nf := 0
	if u.photo != nil {
		nf = len(u.photo.faces)
	}
	person := "未选择人脸"
	if nf > 0 {
		person = fmt.Sprintf("人物 %d / %d  ▾", u.face+1, nf)
	}
	btn(23, 791+dx, 101, 127, person, false)
	if u.tab < rtLocal {
		btn(24, 926+dx, 101, 149, rtCheck(u.only)+"仅当前人脸", u.only)
	} else {
		scope := "画笔 · 全图自由"
		if u.scope.FaceOnly {
			scope = "画笔 · 当前人脸"
		} else if u.scope.SkinOnly {
			scope = "画笔 · 皮肤区域"
		} else if u.scope.Guard {
			scope = "画笔 · 保护五官"
		}
		txt(929+dx, 101, 150, scope, teal)
	}
	s := u.settings()
	preset := "自定义"
	if s.Match.Target.Count > 0 {
		preset = "参考 · " + rtStyleName(s)
	}
	for i, v := range rtPresets {
		v.Body = s.Body
		if s == v {
			preset = rtNames[i]
			break
		}
	}
	btn(25, 791+dx, 141, 163, preset+"    ▾", false)
	btn(26, 962+dx, 141, 113, "保存预设", false)
	for i, n := range []string{"整体", "美肤", "分区", "专项", "质感", "全身", "局部", "蒙版"} {
		active := []bool{u.tab == 0 && !u.special && !u.texture && !u.beauty && !u.bodyPanel, u.tab == 0 && u.beauty, u.tab == 1, u.tab == 0 && u.special, u.tab == 0 && u.texture, u.tab == 0 && u.bodyPanel, u.tab == rtLocal, u.tab == rtMask}
		btn([]int{27, 109, 28, 100, 105, 122, 29, 41}[i], dx+790+int32(i*36), 183, 35, n, active[i])
	}
	slider := func(i int, y int32, name string, value, percent int) {
		txt(792+dx, y, 83, name, ink)
		y += sideShift
		u.hit[50+i] = rect{881 + dx, y, 1021 + dx, y + 29}
		box(dc, rect{881 + dx, y + 12, 1021 + dx, y + 16}, edge, edge, 2)
		x := 881 + dx + int32(percent*140/100)
		box(dc, rect{881 + dx, y + 12, x, y + 16}, teal, teal, 2)
		box(dc, rect{x - 6, y + 8, x + 6, y + 20}, teal, teal, 6)
		r := rect{1031 + dx, y, 1078 + dx, y + 28}
		u.hit[90+i] = r
		n := fmt.Sprint(value)
		border := uintptr(edge)
		if u.number == 90+i {
			n = u.digits + "|"
			border = teal
		}
		box(dc, r, white, border, 5)
		label(dc, r, n, font, ink, 1)
	}
	switch u.tab {
	case 0:
		if u.bodyPanel {
			a := s.bodySettings()
			btn(123, 791+dx, 220, 151, rtCheck(!a.Off)+"跟随面部风格", !a.Off)
			btn(138, 946+dx, 220, 130, rtCheck(!a.Separate)+"统一肤质", !a.Separate)
			for i, name := range []string{"自然协调", "全身统一", "极致无瑕"} {
				btn(139+i, 791+dx+int32(i*96), 252, 93, name, a.Mode == i+1)
			}
			btn(124, 791+dx, 284, 93, "肤色", !u.bodyRegions && !u.bodyDetail)
			btn(137, 887+dx, 284, 93, "专项", u.bodyDetail)
			btn(125, 983+dx, 284, 93, "分区强度", u.bodyRegions)
			if u.bodyRegions {
				for i, n := range rtParts {
					y := int32(314 + i*29)
					slider(i, y, "", a.Regions[i], a.Regions[i])
					btn(130+i, 791+dx, y, 86, rtCheck(a.Regions[i] > 0)+n, a.Regions[i] > 0)
				}
			} else {
				names := []string{"肤色匹配", "身体磨皮", "亮度匹配", "光影保护", "边缘融合"}
				off := 0
				if u.bodyDetail {
					names = []string{"肤质匹配", "下颌融合", "颈纹淡化", "手部精修", "纹理保留", "通透增强"}
					off = 5
				}
				for i, n := range names {
					v := a.Controls[off+i]
					slider(i, int32(314+i*29), n, v, v)
				}
				note := "以每张脸的实际变化为基准"
				if opts.NoSkin {
					note = "请先开启识别菜单中的皮肤分割"
				} else if u.photo != nil && !u.loading && !u.dirty {
					if u.photo.seg == nil {
						note = "皮肤分割不可用"
					} else if len(u.photo.faces) == 0 {
						note = "请识别人脸后再同步肤色"
					} else if a.Off {
						note = "当前人物已关闭全身协调"
					} else if b := u.photo.bodyInfo.Load(); b != nil {
						note = fmt.Sprintf("姿态 %d · 手部 %d · 重叠处保守处理", b.poses, b.hands)
						if b.warning != "" {
							note = b.warning
						}
					}
				}
				txt(792+dx, 488, 285, note, muted)
			}
			btn(127, 791+dx, 518, 186, rtCheck(u.show)+"当前人物身体蒙版", u.show)
			btn(126, 982+dx, 518, 94, "恢复默认", false)
			break
		}
		if u.beauty {
			for i, n := range rtLooks {
				btn(110+i, 791+dx+int32(i*96), 220, 93, n, s.Beauty.Kind == i+1)
			}
			if u.refPanel {
				m := s.Match
				btn(114, 792+dx, 257, 138, "选择参考图", false)
				btn(115, 937+dx, 257, 138, "重新分析", false)
				if u.analyzing != nil {
					txt(792+dx, 302, 280, "正在分析皮肤、色调与光影…", teal)
				} else if m.Target.Count == 0 {
					txt(792+dx, 306, 284, "选择一张清晰的参考人像", ink)
					txt(792+dx, 342, 284, "多人照片取最大可用人脸", muted)
					txt(792+dx, 378, 284, "本机分析 · 预设只保存数值", muted)
					txt(792+dx, 414, 284, "选择后自动应用，可再调强度", muted)
				} else {
					txt(792+dx, 292, 284, fmt.Sprintf("肤色 L %.0f   a %.0f   b %.0f", m.Target.L, m.Target.A, m.Target.B), muted)
					for i, n := range []string{"皮肤细腻度", "通透亮度", "光影柔和度", "肌肤色调"} {
						btn(116+i, 792+dx+int32(i%2*144), int32(326+i/2*36), 138, rtCheck(m.Channels[i])+n, m.Channels[i])
					}
					slider(0, 403, "匹配强度", m.Strength, m.Strength)
					btn(120, 792+dx, 444, 138, "移除匹配", false)
					btn(121, 937+dx, 444, 138, "保存为预设", false)
				}
			} else if s.Beauty.Kind == 0 {
				txt(792+dx, 270, 280, "选择上方风格，应用到当前人像", muted)
			} else {
				for i, n := range rtKnobs {
					slider(i, int32(255+i*31), n, s.Beauty.Knobs[i], s.Beauty.Knobs[i])
				}
			}
			refLabel := "参考图肤质匹配"
			if s.Match.Target.Count > 0 {
				refLabel = fmt.Sprintf("参考匹配 · %d%%", s.Match.Strength)
			}
			if u.refPanel {
				refLabel = "返回风格参数"
			}
			btn(113, 792+dx, 504, 283, refLabel, u.refPanel)
			break
		}
		if u.texture {
			for i, n := range rtTextureNames {
				slider(i, int32(219+31*i), n, s.Texture[i], s.Texture[i])
			}
			for i, n := range []string{"高频纹理", "修复差异", "纹理预警"} {
				btn(106+i, 792+dx+int32(i*96), 470, 91, n, u.inspect == i+1)
			}
			txt(792+dx, 505, 285, []string{"检查视图仅用于预览，不影响导出", "灰底显示细节 · 再点返回", "亮处变化较大 · 再点返回", "橙色提示细节减弱 · 再点返回"}[u.inspect], muted)
			break
		}
		if u.special {
			for i, n := range []string{"左眼", "右眼", "额头", "全脸"} {
				btn(101+i, 792+dx+int32(i*72), 218, 67, n, false)
			}
			for i, n := range []string{"黑眼圈", "眼袋阴影", "眼下细纹", "眼周提亮", "发丝保护", "发间精修", "边缘融合", "眼周磨皮"} {
				j := []int{0, 1, 2, 3, 5, 6, 7, 4}[i]
				slider(i, int32(252+31*j), n, s.Detail[i], s.Detail[i])
			}
			slider(8, 500, "纹理保留", s.Values[1], s.Values[1])
			break
		}
		for i, n := range []string{"磨皮强度", "纹理保留", "肤色均匀", "光影修复", "瑕疵淡化", "细纹淡化"} {
			slider(i, int32(220+i*31), n, s.Values[i], s.Values[i])
		}
		for i, n := range []string{"淡化痣", "雀斑淡化", "粗纹修复"} {
			slider(6+i, int32(406+i*31), n, s.Repair[i], s.Repair[i])
		}
		slider(9, 499, "水润光泽", s.Glow, s.Glow)
		btn(30, 925+dx, 60, 150, rtCheck(s.Protect)+"保护痣和雀斑", s.Protect)
	case 1:
		for i, n := range []string{"额头", "眼周", "双颊", "鼻翼", "法令纹", "下巴"} {
			btn(32+i, dx+int32(791+96*(i%3)), int32(228+38*(i/3)), 92, n, u.zone == i)
		}
		slider(0, 314, "分区强度", s.Zone[u.zone], s.Zone[u.zone])
		slider(1, 357, "边缘羽化", s.Feather, s.Feather)
		slider(2, 400, "蒙版透明", u.opacity, u.opacity)
		txt(792+dx, 448, 280, "绿色显示当前分区的处理范围", muted)
		txt(792+dx, 481, 280, "分区强度与整体磨皮强度叠加", muted)
	case rtLocal:
		btn(38, 792+dx, 230, 133, "修复笔", !u.restore)
		btn(39, 938+dx, 230, 137, "还原笔", u.restore)
		if !u.restore {
			slider(2, 275, "修复强度", u.strength, u.strength)
		} else {
			txt(792+dx, 275, 280, "还原笔直接恢复原始皮肤", muted)
		}
		slider(0, 315, "直径 px", u.brush, u.brush/2)
		slider(1, 355, "羽化", u.soft, u.soft)
		btn(42, 792+dx, 392, 174, rtCheck(!u.fixed)+"连续涂抹增强", !u.fixed)
		txt(792+dx, 431, 280, "下方可限制范围 · 右键拖动平移", muted)
		btn(40, 792+dx, 468, 200, "清除本图局部精修", false)
	case rtMask:
		btn(38, 792+dx, 235, 133, "补涂蒙版", !u.erase)
		btn(39, 938+dx, 235, 137, "擦除蒙版", u.erase)
		slider(0, 286, "直径 px", u.brush, u.brush/2)
		slider(1, 330, "羽化", u.soft, u.soft)
		slider(2, 374, "蒙版透明", u.opacity, u.opacity)
		btn(40, 792+dx, 425, 208, "重置本图手绘蒙版", false)
		txt(792+dx, 462, 280, "绿色表示自动精修范围", muted)
	}
	if u.tab >= rtLocal {
		btn(43, 791+dx, 502, 92, rtCheck(u.scope.FaceOnly)+"仅人脸", u.scope.FaceOnly)
		btn(44, 887+dx, 502, 92, rtCheck(u.scope.SkinOnly)+"仅皮肤", u.scope.SkinOnly)
		btn(45, 983+dx, 502, 92, rtCheck(u.scope.Guard)+"护五官", u.scope.Guard)
	}
	applyY := int32(540) + max(0, dy)
	if u.bodyPanel {
		applyY = max(applyY, 550)
	}
	btn(31, 791+dx, applyY, 284, "应用参数到选中照片", true)
	dest := u.dest
	if dest == "" {
		dest = "原目录  /  精修"
	}
	txt(14, 593+dy, 335, "PNG  ·  "+dest, ink)
	btn(4, 355, 593+dy, 64, "更改", false)
	btn(5, 425, 593+dy, 68, "默认", false)
	if dx >= -5 {
		txt(507, 593+dy, 195, "无损导出  ·  保留原图", muted)
	}
	if u.failed > 0 && !u.running && !u.paused {
		btn(7, 708+dx, 593+dy, 88, "失败详情", false)
		btn(6, 801+dx, 593+dy, 94, "重试失败", false)
	}
	action := fmt.Sprintf("导出选中照片 (%d)", u.selected())
	if u.paused {
		action = "继续导出"
	}
	if u.running {
		action = "暂停导出"
		if u.paused {
			action = "正在暂停…"
		}
	}
	btn(9, 905+dx, 593+dy, 182, action, true)
	note := u.notice
	if u.loading && u.photo != nil {
		note = "正在更新预览…"
	}
	if n := len(u.q.Items); n > 0 {
		note = fmt.Sprintf("%d / %d  ·  %s", u.count, n, note)
		box(dc, rect{715 + dx, 637 + dy, 1088 + dx, 645 + dy}, edge, edge, 4)
		if u.count > 0 {
			box(dc, rect{715 + dx, 637 + dy, 715 + dx + int32(373*u.count/n), 645 + dy}, teal, teal, 4)
		}
	}
	txt(14, 626+dy, 690+dx, note, ink)
}
func rtCheck(v bool) string {
	if v {
		return "✓ "
	}
	return "□ "
}
