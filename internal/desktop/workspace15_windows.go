package desktop

import (
	"fmt"
	"slices"
	"strings"
	"unsafe"
)

const (
	mode15 = 29200 + iota
	query15
	search15
	prep15
	task15
)

var modes15 = []string{"原片", "曝光警示", "明暗平衡", "增强对比"}

type layout15 struct {
	spot     int
	base     map[uintptr]rect
	dx, dy   int32
	mode     int
	hi       *studyImage
	pending  <-chan *studyImage
	adjusted *studyImage
	source   *studyImage
}

func (u *studyUI) widePhoto() bool {
	switch u.tab {
	case idPhotoStudio, idPhotoGrid, idPhotoLight, idPhotoData:
		return true
	}
	return false
}
func (u *studyUI) layout15() {
	if u.inspect != nil {
		return
	}
	a := &u.layout
	if a.base == nil {
		a.base = map[uintptr]rect{}
		for id, h := range u.controls {
			r := windowBounds(h)
			user.NewProc("MapWindowPoints").Call(0, u.h, uintptr(unsafe.Pointer(&r)), 2)
			a.base[id] = r
		}
	}
	var r rect
	user.NewProc("GetClientRect").Call(u.h, uintptr(unsafe.Pointer(&r)))
	a.dx = max(0, r.Right-studyW)
	a.dy = max(0, r.Bottom-studyH)
	for id, p := range a.base {
		if u.pages[id] == 0 && (p.Top < 105 || p.Top >= 510) {
			y, height := p.Top, p.Bottom-p.Top
			if p.Top >= 510 {
				y += a.dy
			}
			if id == psPick || id == workTools {
				height = 300
			}
			left := expandAxis(p.Left, 203, 940, a.dx)
			right := expandAxis(p.Right, 203, 940, a.dx)
			settingMove(u.controls[id], left, y, right-left, height)
			continue
		}
		x := a.dx / 2
		if u.widePhoto() {
			x = a.dx
		}
		user.NewProc("SetWindowPos").Call(u.controls[id], 0, uintptr(p.Left+x), uintptr(p.Top+a.dy/2), 0, 0, 0x15)
	}
	u.refresh()
}
func (u *studyUI) poll15() bool {
	a := &u.layout
	if u.tab != idPhotoStudio || !u.shot.valid() || a.hi != nil || a.dx < 100 && a.dy < 100 {
		return false
	}
	if a.pending == nil {
		a.pending = studyPreviewSized(u.shot.path, renderSize{2304, 1536})
	}
	select {
	case a.hi = <-a.pending:
		a.pending = nil
		return true
	default:
		return false
	}
}
func exposure15(src []byte, mode int) []byte {
	if mode == 0 {
		return src
	}
	dst := slices.Clone(src)
	for i := 0; i+3 < len(dst); i += 4 {
		y := (29*int(src[i]) + 150*int(src[i+1]) + 77*int(src[i+2])) >> 8
		if mode == 1 {
			if y >= 247 {
				dst[i], dst[i+1], dst[i+2] = 42, 62, 255
			} else if y <= 8 {
				dst[i], dst[i+1], dst[i+2] = 255, 119, 44
			}
			continue
		}
		shift := (128 - y) * min(64, min(y, 255-y)) / 256
		if mode == 3 {
			shift = (y - 128) / 5
		}
		for j := 0; j < 3; j++ {
			dst[i+j] = byte(max(0, min(255, int(src[i+j])+shift)))
		}
	}
	return dst
}
func (u *studyUI) reviewShot15() studyShot {
	s := u.shot
	a := &u.layout
	if a.hi != nil && len(a.hi.px) > 0 {
		s.preview = a.hi
	}
	if s.preview != nil && a.spot != 0 {
		if a.adjusted == nil || a.source != s.preview {
			im := *s.preview
			im.px = localMap18(im.px, im.size.w, im.size.h, a.spot)
			a.source = s.preview
			a.adjusted = &im
		}
		s.preview = a.adjusted
	}
	if s.preview != nil && a.mode != 0 {
		if a.adjusted == nil || a.source != s.preview {
			im := *s.preview
			im.px = exposure15(im.px, a.mode)
			a.source = s.preview
			a.adjusted = &im
		}
		s.preview = a.adjusted
	}
	return s
}
func (u *studyUI) mode15() {
	a := &u.layout
	a.mode = (a.mode + 1) % len(modes15)
	a.adjusted = nil
	setText(u.controls[mode15], modes15[a.mode]+"  ›")
	u.notice = []string{"显示原片", "红色为亮度 ≥247，蓝色为 ≤8。按预览图估计。", "提亮暗部、压低高光。仅预览，不修改照片。", "对比度增加约 20%。再次点击恢复原片。"}[a.mode]
}
func origin15(dc uintptr, x, y int32) {
	gdi.NewProc("SetViewportOrgEx").Call(dc, uintptr(x), uintptr(y), 0)
}

var checklist15 = []string{"核对时间、地点和天气", "确认服装、道具与动作", "检查机身、镜头和电池", "准备存储卡与备份", "现场试光并检查焦点", "核对成片并完成备份"}

func (u *studyUI) prepare15(id uintptr) error {
	i := u.inspiration.index
	if i < 0 || i >= len(u.book.Projects) {
		u.notice = "请先命名并保存拍摄计划。"
		return nil
	}
	p := u.book.Projects[i]
	if id != prep15 {
		p.Ready15 ^= 1 << uint(id-task15)
		if err := u.book.changeProject(i, p, false); err != nil {
			return err
		}
	}
	for j, t := range checklist15 {
		prefix := "□   "
		if p.Ready15&(1<<j) != 0 {
			prefix = "✓   "
		}
		setText(u.controls[task15+uintptr(j)], prefix+t)
	}
	u.page(prep15)
	return nil
}
func (u *studyUI) paintPrep15(dc uintptr) {
	i := u.inspiration.index
	if i < 0 || i >= len(u.book.Projects) {
		return
	}
	p := u.book.Projects[i]
	studyHdr(dc, 32, 120, 920, "出发前   /   "+p.Fields[0])
	box(dc, rect{24, 164, 536, 501}, studyCard, studyLine, 13)
	for j, k := range []int{6, 4, 5, 2, 3, 1} {
		y := int32(178 + j*52)
		studyLineText(dc, 42, y, 157, inspirationLabels[k], studyMint)
		t := p.Fields[k]
		if t == "" {
			t = "回到灵感计划补充"
		}
		studioWrap(dc, rect{161, y, 519, y + 50}, t, studyText)
	}
}
func boardMatches15(q string, p inspirationProject, s inspirationShot) bool {
	if q == "" {
		return true
	}
	text := strings.ToLower(strings.Join(p.Fields[:], " ") + " " + s.Tone + " " + s.Composition + " " + s.Light)
	if c := catalogLive.Load(); c != nil && s.Digest != "" {
		c.mu.RLock()
		if r := c.rows[catKey(s.Path)]; r != nil && r.Digest == s.Digest && !r.Broken {
			text += " " + strings.ToLower(strings.Join(r.Tags, " ")+" "+strings.Join(r.AutoTags, " "))
		}
		c.mu.RUnlock()
	}
	if s.Focal > 0 {
		text += fmt.Sprintf(" %.0fmm", s.Focal)
		if s.Focal >= 70 {
			text += " 长焦"
		} else if s.Focal <= 28 {
			text += " 广角"
		}
	}
	q = terms15.Replace(strings.ToLower(q))
	for _, t := range strings.Fields(q) {
		if !strings.Contains(text, t) {
			return false
		}
	}
	return true
}

var terms15 = strings.NewReplacer("长焦", " 长焦 ", "广角", " 广角 ", "人像", " 人像 ", "风光", " 风光 ", "夜景", " 夜景 ", "暖色", " 暖 ", "冷色", " 冷 ", "找一些", "", "帮我找", "", "找出", "", "的", " ", "照片", "", "参考图", "", "，", " ", "、", " ", "和", " ", "偏暖", " 暖 ", "偏冷", " 冷 ")
