package desktop

import (
	"fmt"
	"maps"
	"photo-rotator/internal/culling"
)

type cullEdit105 struct {
	shot      culling.Shot
	old, next int
	star      bool
}

func (u *cullStudio) push105(e cullEdit105) {
	if e.old != e.next {
		u.undo105 = append(u.undo105, e)
		if len(u.undo105) > 100 {
			u.undo105 = u.undo105[1:]
		}
	}
}
func (b *cullBook) star105(k string, n int) error {
	if n < 0 || n > 5 {
		return errPrivateData
	}
	next := *b
	next.Stars = maps.Clone(b.Stars)
	if next.Stars == nil {
		next.Stars = map[string]int{}
	}
	if n == 0 {
		delete(next.Stars, k)
	} else {
		next.Stars[k] = n
	}
	if e := next.save(); e != nil {
		return e
	}
	*b = next
	return nil
}
func (u *cullStudio) edit105(n int) {
	if privateMode() || !vaultGalleryAllowed() || u.stop != nil {
		return
	}
	defer u.refresh()
	var edit cullEdit105
	if n < 0 {
		if len(u.undo105) == 0 {
			u.notice = "暂无可撤销操作"
			return
		}
		edit = u.undo105[len(u.undo105)-1]
	} else {
		if len(u.order) == 0 {
			return
		}
		s := u.set.shots[u.order[u.pos]]
		edit = cullEdit105{s, u.book.Stars[cullMarkKey(s)], n, true}
	}
	if !cullAllowed(edit.shot.Path) || sensitivePending(edit.shot.Digest) {
		return
	}
	key := cullMarkKey(edit.shot)
	v := u.book.Marks[key]
	if edit.star {
		v = u.book.Stars[key]
	}
	if n < 0 && v != edit.next {
		u.notice = "标记已变更，无法撤销。"
		u.undo105 = u.undo105[:len(u.undo105)-1]
		return
	}
	value := edit.next
	if n < 0 {
		value = edit.old
	}
	var err error
	if edit.star {
		err = u.book.star105(key, value)
	} else {
		err = u.book.mark(edit.shot, value)
	}
	if err != nil {
		u.notice = "无法写入选片记录。"
		return
	}
	if n < 0 {
		u.undo105 = u.undo105[:len(u.undo105)-1]
		u.notice = "已撤销上一次选片标记或星级。"
		u.filtered()
	} else {
		u.push105(edit)
		u.notice = fmt.Sprintf("选片星级 %d / 5 · Ctrl+Z 撤销，星级仅在本机选片时使用。", n)
	}
}

func exposureBins105(p []byte) (bins [8]int, low, high int) {
	for i := 0; i+3 < len(p); i += 4 {
		y := (int(p[i])*29 + int(p[i+1])*150 + int(p[i+2])*77) >> 8
		bins[y/32]++
		if y < 6 {
			low++
		}
		if y >= 250 {
			high++
		}
	}
	return
}
func (u *cullStudio) exposure105() string {
	i := u.pos - u.first
	if i < 0 || i >= u.cols {
		return ""
	}
	f := u.view.frames[i]
	n := float64(len(f.pixels) / 4)
	if n == 0 {
		return ""
	}
	bins, low, high := exposureBins105(f.pixels)
	txt := ""
	for _, v := range bins {
		txt += fmt.Sprintf(" %.0f%%", float64(v)*100/n)
	}
	return fmt.Sprintf("\r\n当前视窗亮度分布（暗 → 亮）%s\r\n近黑 %.1f%% · 近白 %.1f%% · 纹理梯度 %.1f（辅助判断对焦）", txt, float64(low)*100/n, float64(high)*100/n, cullDetail(f.pixels, f.size.w))
}
