package desktop

import (
	"fmt"
	"math"
	"photo-rotator/internal/photolab"
	"slices"
)

var inspectNames = [...]string{"三分线", "黄金分割", "重心热图", "主体轮廓", "色彩区域", "明暗分布", "空间层次", "引导线", "亮区方向", "留白估计", "明暗警示", "直方图", "清空", "退出  Esc"}

type studyInspection struct {
	clean         bool
	strip         [5]stripItem18
	prior         uintptr
	style         uintptr
	normal        rect
	width, height int32
	pending       <-chan *studyImage
	image         *studyImage
	hist          bool
}

func (u *studyUI) inspectStart() {
	if u.inspect != nil {
		return
	}
	r := windowBounds(u.h)
	screen := fullScreenAt(point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2})
	style, _, _ := user.NewProc("GetWindowLongW").Call(u.h, ^uintptr(15))
	v := &studyInspection{normal: r, style: style, prior: u.tab, width: screen.Right - screen.Left, height: screen.Bottom - screen.Top, hist: true}
	u.inspect = v
	for _, h := range u.controls {
		deskShow(h, false)
	}
	user.NewProc("SetWindowLongW").Call(u.h, ^uintptr(15), style&^0xcf0000|wsPopup)
	ok, _, _ := user.NewProc("SetWindowPos").Call(u.h, 0, uintptr(screen.Left), uintptr(screen.Top), uintptr(v.width), uintptr(v.height), 0x24)
	if ok == 0 {
		u.inspectStop()
		u.notice = "无法切换解析视图。"
		return
	}
	user.NewProc("SetFocus").Call(u.h)
}
func (u *studyUI) inspectStop() {
	v := u.inspect
	if v == nil {
		return
	}
	u.inspect = nil
	r := v.normal
	user.NewProc("SetWindowLongW").Call(u.h, ^uintptr(15), v.style)
	user.NewProc("SetWindowPos").Call(u.h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x24)
	for id, t := range u.pages {
		if t == 0 {
			deskShow(u.controls[id], true)
		}
	}
	u.tab = v.prior
}
func (u *studyUI) inspectPoll() bool {
	v := u.inspect
	if v != nil && v.image != nil && !v.clean {
		return u.pollStrip18()
	}
	if v == nil || v.image != nil || !u.shot.valid() {
		return false
	}
	if v.pending == nil {
		v.pending = studyPreviewSized(u.shot.path, renderSize{min(2560, int(v.width)), min(1600, int(v.height))})
	}
	select {
	case v.image = <-v.pending:
		v.pending = nil
		return true
	default:
		return false
	}
}
func (v *studyInspection) button(i int) rect {
	x := v.width - 302 + int32(i%2)*146
	y := int32(60 + i/2*41)
	return rect{x, y, x + 137, y + 35}
}
func (u *studyUI) inspectClick(p point) {
	if u.inspect.clean {
		u.inspect.clean = false
		u.refresh()
		return
	}
	if u.clickStrip18(p) {
		return
	}
	for i := range inspectNames {
		if u.inspect.button(i).contains(p) {
			switch i {
			case 11:
				u.inspect.hist = !u.inspect.hist
			case 12:
				u.layers = 0
				u.inspect.hist = false
			case 13:
				u.page(u.inspect.prior)
				return
			default:
				u.layers ^= 1 << i
			}
			u.refresh()
			return
		}
	}
}
func (u *studyUI) paintInspection(dc uintptr) {
	v := u.inspect
	x := v.width - 302
	b := rect{12, 12, x - 18, v.height - 12}
	if v.clean {
		b = rect{0, 0, v.width, v.height}
	} else if len(u.list) > 1 && v.height >= 440 {
		b.Bottom -= 90
	}
	img := v.image
	if img == nil || len(img.px) == 0 {
		img = u.shot.preview
	}
	if !u.shot.valid() || img == nil || len(img.px) == 0 {
		t := "读取中…"
		if u.shot.path == "" {
			t = "请退出后选择照片。"
		} else if u.shot.rec.Error != "" {
			t = u.shot.rec.Error
		} else if img != nil {
			t = "无法读取预览"
		}
		label(dc, b, t, font, studyDim, 1)
	} else {
		px := img.px
		if !v.clean && u.layers != 0 {
			px = slices.Clone(px)
			photolab.Overlay(px, img.size.w, img.size.h, u.shot.rec.Vision, u.layers, float64(u.opacity)/100)
		}
		drawViewerFit(dc, b, img.size, px)
	}
	if v.clean {
		return
	}
	u.paintStrip18(dc)
	studyHdr(dc, x, 16, v.width-12, "图层   ·   空格隐藏面板")
	for i, name := range inspectNames {
		r := v.button(i)
		fg, bg := uintptr(studyText), uintptr(studyRaised)
		if i < 11 && u.layers&(1<<i) != 0 || i == 11 && v.hist {
			fg, bg = accentText(), studyMint
		}
		box(dc, r, bg, bg, 10)
		label(dc, r, tr(name), smallFont, fg, 1)
	}
	right := v.width - 16
	studyLineText(dc, x, 357, right, "红色 ≥ 247 · 蓝色 ≤ 8（预览亮度）", studyGold)
	studyLineText(dc, x, 385, right, "留白与主体为估计，绿色表示低重心区域。", studyDim)
	studyLineText(dc, x, 410, right, fmt.Sprintf("叠加强度 %d%%　按 + / - 调整", u.opacity), studyDim)
	if !u.shot.valid() {
		return
	}
	studyLineText(dc, x, 444, right, "EXIF · 文件记录", studyMint)
	studioWrap(dc, rect{x, 470, right, 525}, studyMeta(u.shot.rec), studyText)
	if !v.hist {
		return
	}
	a := u.shot.rec.Vision
	studyLineText(dc, x, 530, right, "亮度直方图 · 全图采样", studyMint)
	var peak uint32
	for _, n := range a.Histogram {
		peak = max(peak, n)
	}
	if peak == 0 {
		return
	}
	y := min(v.height-20, 660)
	if y < 575 {
		return
	}
	for i, n := range a.Histogram {
		h := int32(float64(y-561) * math.Sqrt(float64(n)/float64(peak)))
		if h > 0 {
			p := x + int32(i)
			box(dc, rect{p, y - h, p + 1, y}, studyMint, studyMint, 0)
		}
	}
	for _, sw := range a.Palette {
		end := min(right, x+int32(sw.Share*270))
		if y+38 < v.height && end > x {
			c := uintptr(sw.R)<<16 | uintptr(sw.G)<<8 | uintptr(sw.B)
			box(dc, rect{x, y + 12, end, y + 36}, c, c, 0)
		}
		x = end
	}
}
