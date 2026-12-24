package desktop

import "slices"

const spot18 = 29401

var spotNames18 = []string{"局部检查", "亮区定位 ›", "压暗亮区 ›", "纹理分布 ›"}
var spotNotes18 = []string{"已恢复原图。", "橙色标出画面边缘较亮的区域。若分散注意力，可再点一次预览压暗。", "仅压低边缘高亮部分。再点一次查看纹理分布。", "青色表示局部反差较强。纹理、噪点都会影响结果，请放大核实焦点。"}

func localMap18(src []byte, w, h, mode int) []byte {
	if mode < 1 || mode > 3 || w < 3 || h < 3 || len(src) != w*h*4 {
		return src
	}
	out := slices.Clone(src)
	lum := func(i int) int { return (29*int(src[i]) + 150*int(src[i+1]) + 77*int(src[i+2])) >> 8 }
	abs := func(x int) int {
		if x < 0 {
			return -x
		}
		return x
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := 4 * (y*w + x)
			l := lum(i)
			if mode == 3 {
				contrast := 0
				if x > 0 && y > 0 && x < w-1 && y < h-1 {
					contrast = abs(lum(i+4)-lum(i-4)) + abs(lum(i+4*w)-lum(i-4*w))
				}
				out[i], out[i+1], out[i+2] = byte(min(255, l/3+contrast*3)), byte(min(255, l/3+contrast*4)), byte(l/3)
				continue
			}
			edge := max(0, 100-min(min(x, w-1-x)*400/w, min(y, h-1-y)*400/h))
			amount := edge * max(0, l-170) / 85
			if amount == 0 {
				continue
			}
			for c, v := range [3]int{33, 136, 255} {
				old := int(src[i+c])
				if mode == 1 {
					out[i+c] = byte((old*(100-amount) + v*amount) / 100)
				} else {
					out[i+c] = byte(old * (300 - amount) / 300)
				}
			}
		}
	}
	return out
}
func (u *studyUI) boardDrag18(msg uint32, p point) {
	b := &u.board
	target := -1
	for i := 0; i < 6 && i+b.start < len(b.shots); i++ {
		if boardTile13(i).contains(p) {
			target = i + b.start
			break
		}
	}
	switch msg {
	case 0x215:
		b.drag = 0
	case 0x201:
		if target >= 0 {
			b.drag = target + 1
			user.NewProc("SetCapture").Call(u.h)
		}
	case 0x202:
		from := b.drag - 1
		b.drag = 0
		user.NewProc("ReleaseCapture").Call()
		if from < 0 || target < 0 || from >= len(b.shots) {
			return
		}
		if from == target {
			u.boardClick13(p.X, p.Y)
			return
		}
		idx := u.inspiration.index
		if b.filtered || idx >= len(u.book.Projects) {
			u.notice = "请回到单个项目的情绪板排序。"
			u.refresh()
			return
		}
		plan := u.book.Projects[idx]
		plan.Shots = slices.Clone(plan.Shots)
		a, c := -1, -1
		for i, s := range plan.Shots {
			if s.Digest == b.shots[from].Digest {
				a = i
			}
			if s.Digest == b.shots[target].Digest {
				c = i
			}
		}
		if a < 0 || c < 0 {
			return
		}
		plan.Shots[a], plan.Shots[c] = plan.Shots[c], plan.Shots[a]
		if e := u.book.changeProject(idx, plan, false); e != nil {
			u.notice = e.Error()
			u.refresh()
			return
		}
		b.shots[from], b.shots[target] = b.shots[target], b.shots[from]
		b.images = [6]*studyImage{}
		b.loading = [6]<-chan *studyImage{}
		u.notice = "参考图顺序已保存"
		u.refresh()
	}
}
