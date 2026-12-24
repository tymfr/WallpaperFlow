package desktop

import (
	"errors"
	"fmt"
	"math/bits"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"
)

const (
	hub18 = 29300 + iota
	project18
	item18
	stage18
	link18
	add18
	see18
	proof18
	feedback18
	apply18
	year18
)

var stages18 = []string{"初选", "精修", "校样", "已交付"}

func (u *studyUI) setup18(btn func(uintptr, uintptr, string, int32, int32, int32), combo func(uintptr, uintptr, int32, int32, int32, []string)) {
	combo(project18, hub18, 30, 119, 336, nil)
	btn(link18, hub18, "导入选片保留项", 382, 115, 168)
	btn(add18, hub18, "加入当前照片", 562, 115, 152)
	btn(proof18, hub18, "导出离线校样册", 726, 115, 202)
	combo(item18, hub18, 36, 304, 480, nil)
	combo(stage18, hub18, 530, 304, 191, stages18)
	btn(see18, hub18, "查看作品", 734, 300, 176)
	h := formControl(u.h, "EDIT", "", 0x00810080, 36, 417, 672, 32, feedback18)
	u.controls[feedback18] = h
	u.pages[feedback18] = hub18
	send(h, 0xc5, 2048, 0)
	send(h, 0x1501, 1, uintptr(unsafe.Pointer(wide("粘贴本项目校样册生成的选择码"))))
	btn(apply18, hub18, "导入客户选择", 722, 415, 188)
	btn(year18, psGrowth, "作品年鉴", 415, 415, 150)
}
func own18(p inspirationProject) []inspirationShot {
	var a []inspirationShot
	for _, s := range p.Shots {
		if s.Own && s.Digest != "" && !sensitivePending(s.Digest) && !vaultHidden(s.Path) && !viewerPending(s.Path) {
			a = append(a, s)
		}
	}
	return a
}
func (u *studyUI) sync18(sel int) {
	u.binding = true
	defer func() { u.binding = false }()
	var projects, photos []string
	for _, p := range u.book.Projects {
		projects = append(projects, p.Fields[0])
	}
	i := u.inspiration.index
	setRawChoices(u.controls[project18], projects)
	if i < len(projects) {
		setSelection(u.controls[project18], i)
		list := own18(u.book.Projects[i])
		for _, s := range list {
			extra := ""
			if s.Pick18 {
				extra = "  ·  客户已选"
			}
			photos = append(photos, stages18[min(int(s.Stage18), 3)]+"    "+filepath.Base(s.Path)+extra)
		}
		if len(list) > 0 {
			sel = max(0, min(sel, len(list)-1))
			setSelection(u.controls[stage18], min(3, int(list[sel].Stage18)))
		}
	}
	setRawChoices(u.controls[item18], photos)
	if len(photos) > 0 {
		setSelection(u.controls[item18], sel)
	}
}
func (u *studyUI) action18(id uintptr) error {
	if u.delivery18 != nil && id != proof18 {
		return errors.New("请等待校样册完成，或先取消导出。")
	}
	if id == year18 {
		u.page(id)
		return nil
	}
	if len(u.book.Projects) == 0 {
		u.page(psInspire)
		u.notice = "先填写计划名称，点保存，再进入项目交付。"
		return nil
	}
	if id == hub18 || id == project18 {
		i := min(u.inspiration.index, len(u.book.Projects)-1)
		if id == project18 {
			i = selected(u.controls[project18])
		}
		u.loadProject(max(i, 0))
		u.sync18(0)
		setText(u.controls[feedback18], "")
		u.page(hub18)
		return nil
	}
	i := u.inspiration.index
	if i < 0 || i >= len(u.book.Projects) || u.tab != hub18 {
		return nil
	}
	p := u.book.Projects[i]
	p.Shots = slices.Clone(p.Shots)
	list := own18(p)
	sel := selected(u.controls[item18])
	switch id {
	case item18:
		u.sync18(sel)
		return nil
	case stage18, see18:
		if sel < 0 || sel >= len(list) {
			return errors.New("请先添加作品。")
		}
		s := list[sel]
		if id == see18 {
			if !studyAllowed(s.Path) {
				return errLocalOnly
			}
			u.selectShot(s.Path)
			u.page(idPhotoStudio)
			return nil
		}
		n := selected(u.controls[stage18])
		if n < 0 || n >= len(stages18) {
			return nil
		}
		for k := range p.Shots {
			if p.Shots[k].Digest == s.Digest && p.Shots[k].Own {
				p.Shots[k].Stage18 = uint8(n)
			}
		}
	case add18:
		if !u.shot.valid() {
			return errors.New("先选择并打开一张作品。")
		}
		r := u.shot.rec
		r.Path = u.shot.path
		if e := p.link(r, true, time.Now()); e != nil {
			return e
		}
		sel = len(list)
	case link18:
		c := cullUI
		if c == nil || c.stop != nil || c.kept == 0 {
			u.notice = "在选片中用 P 保留照片，保持选片窗口打开，再点导入。"
			return openCullingStudio()
		}
		known := map[string]bool{}
		for _, s := range p.Shots {
			known[s.Digest] = true
		}
		count := 0
		for _, v := range c.set.info {
			s := v.ref18
			if c.book.Marks[v.key] != cullKeep || s.Digest == "" || known[s.Digest] || sensitivePending(s.Digest) || !studyAllowed(s.Path) {
				continue
			}
			s.Linked = time.Now().Format(time.DateOnly)
			p.Shots = append(p.Shots, s)
			known[s.Digest] = true
			count++
		}
		if count == 0 {
			return errors.New("没有可新增的保留项。重复作品和不支持的格式会跳过。")
		}
		u.notice = fmt.Sprintf("已关联 %d 张保留项，不移动原图。", count)
	case proof18:
		return u.startProof18(list)
	case apply18:
		n, e := receive18(&p, editText(u.controls[feedback18]))
		if e != nil {
			return e
		}
		u.notice = fmt.Sprintf("客户选择已合并，共匹配 %d 张。", n)
	default:
		return nil
	}
	if e := u.book.changeProject(i, p, false); e != nil {
		u.sync18(sel)
		return e
	}
	if id == apply18 {
		setText(u.controls[feedback18], "")
	}
	u.loadProject(i)
	u.sync18(sel)
	return nil
}
func (u *studyUI) paint18(dc uintptr) {
	if u.tab == year18 {
		u.paintYear18(dc)
		return
	}
	i := u.inspiration.index
	if i < 0 || i >= len(u.book.Projects) {
		return
	}
	p := u.book.Projects[i]
	list := own18(p)
	var counts [4]int
	chosen := 0
	for _, s := range list {
		counts[min(3, int(s.Stage18))]++
		if s.Pick18 {
			chosen++
		}
	}
	for j, name := range stages18 {
		x := int32(26 + j*230)
		box(dc, rect{x, 164, x + 217, 254}, studyCard, studyLine, 12)
		studyLineText(dc, x+16, 173, x+202, name, studyDim)
		studyHdr(dc, x+16, 201, x+201, fmt.Sprintf("%02d", counts[j]))
	}
	box(dc, rect{24, 265, 934, 504}, studyCard, studyLine, 14)
	studyLineText(dc, 36, 271, 919, fmt.Sprintf("拍摄准备 %d/6    ·    我的作品 %d    ·    客户已选 %d    ·    选择作品后切换阶段", bits.OnesCount8(p.Ready15&63), len(list), chosen), studyMint)
	studyLineText(dc, 36, 348, 922, "仅导出「校样」阶段的预览图，不包含参考图、原图路径和拍摄参数。", studyDim)
	studyLineText(dc, 36, 383, 922, "客户可在手机或电脑浏览器中选择照片，将选择码发回。", studyText)
	studyLineText(dc, 36, 463, 929, "反馈只追加标记，不会改变选片结果或交付阶段。", studyDim)
}
func yearly18(b studyBook) []string {
	type stats struct {
		n, delivered, liked int
		lens                map[string]int
	}
	all := map[string]*stats{}
	seen := map[string]bool{}
	for _, p := range b.Projects {
		for _, s := range own18(p) {
			if seen[s.Digest] {
				continue
			}
			seen[s.Digest] = true
			y := "日期未知"
			if len(s.Captured) >= 4 {
				if t, e := time.Parse("2006", s.Captured[:4]); e == nil {
					y = t.Format("2006")
				}
			}
			if all[y] == nil {
				all[y] = &stats{lens: map[string]int{}}
			}
			r := all[y]
			r.n++
			if s.Stage18 == 3 {
				r.delivered++
			}
			if s.Pick18 {
				r.liked++
			}
			if s.Lens18 != "" {
				r.lens[s.Lens18]++
			}
		}
	}
	var out []string
	for y, v := range all {
		lens := "未记录镜头"
		best := 0
		for k, n := range v.lens {
			if n > best || n == best && k < lens {
				lens = k
				best = n
			}
		}
		out = append(out, fmt.Sprintf("%s    ·    %d 张    ·    客户选中 %d    ·    已交付 %d    ·    %s", y, v.n, v.liked, v.delivered, strings.TrimSpace(lens)))
	}
	slices.Sort(out)
	slices.Reverse(out)
	return out
}
func (u *studyUI) paintYear18(dc uintptr) {
	studyHdr(dc, 26, 121, 928, "我的作品年鉴   /   拍摄年份")
	rows := yearly18(u.book)
	if len(rows) == 0 {
		rows = []string{"将本人作品加入项目后，可查看按拍摄年份汇总的交付、选中数和常用镜头。"}
	}
	for i, line := range rows[:min(6, len(rows))] {
		y := int32(170 + i*48)
		box(dc, rect{25, y, 934, y + 41}, studyCard, studyLine, 8)
		studyLineText(dc, 43, y+8, 915, line, studyText)
	}
	studyLineText(dc, 26, 472, 928, "最多展示六行。跨项目相同内容按首次关联统计，年份来自 EXIF。", studyDim)
}
