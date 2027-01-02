package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

const (
	matchClass111 = "WallpaperFlowMatch111"
	matchW111     = 916
	matchH111     = 612
	list111       = 51
)

var matchReady111 bool
var matchUI111 *matchWindow111

type matchWindow111 struct {
	reviewWindow
	data                  *matchSet111
	group, pos, candidate int
	list                  uintptr
	cancel                context.CancelFunc
	done                  chan *matchSet111
	vault                 *vaultIndex
	pending               *map[string]int
}

func closeMatch111() {
	if u := matchUI111; u != nil {
		user.NewProc("DestroyWindow").Call(u.h)
	}
}
func openMatch111() error {
	if privateMode() || !localProtection.Load() {
		return errPrivateData
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if matchUI111 != nil {
		displayForm(matchUI111.h)
		return nil
	}
	if !matchReady111 {
		if err := register(matchClass111, matchProc111, whiteBrush); err != nil {
			return err
		}
		matchReady111 = true
	}
	h, err := centered(matchClass111, "拾景 · 跨设备照片匹配中心", matchW111, matchH111, 0x02ca0000)
	if err != nil {
		return err
	}
	u := &matchWindow111{group: -1, vault: vaultProtected.Load(), pending: sensitiveFlags.Load()}
	matchUI111 = u
	u.start(h)
	themeFrame(h)
	u.button(10, "随身摄影档案", 496, 18, 139, 36)
	u.button(11, "目录映射与修复", 646, 18, 153, 36)
	u.button(12, "刷新", 810, 18, 86, 36)
	for i := 0; i < 3; i++ {
		u.button(uintptr(i+20), "…", 20+int32(i)*124, 83, 116, 37)
	}
	u.list = formControl(h, "LISTBOX", "", 0xa10101, 20, 136, 364, 356, list111)
	u.button(13, "恢复忽略项", 20, 505, 130, 36)
	u.button(14, "上一候选", 408, 438, 110, 36)
	u.button(15, "下一候选", 526, 438, 110, 36)
	u.button(16, "全屏查看", 780, 438, 116, 36)
	u.button(17, "忽略此候选", 408, 505, 136, 36)
	u.button(18, "确认匹配", 555, 505, 203, 36)
	u.button(2, "关闭", 780, 505, 116, 36)
	user.NewProc("SetTimer").Call(h, 2, 160, 0)
	u.refresh("按内容精确匹配。仅在你确认后，才把评分和标记复制到相似照片。")
	displayForm(h)
	return nil
}
func (u *matchWindow111) active() bool {
	return u == matchUI111 && !privateMode() && localProtection.Load() && vaultGalleryAllowed() && u.vault == vaultProtected.Load() && u.pending == sensitiveFlags.Load()
}
func (u *matchWindow111) refresh(msg string) {
	if u.cancel != nil {
		u.cancel()
	}
	u.done = nil
	u.data = nil
	u.notice = "正在查找本机照片…"
	jobListSet(u.list, nil, -1)
	u.show()
	s, err := collectMatch111()
	if err != nil {
		u.notice = err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan *matchSet111, 1)
	u.cancel = cancel
	u.done = ch
	u.notice = msg
	go func() {
		if s.build(ctx) {
			ch <- s
		}
	}()
}
func (u *matchWindow111) poll() {
	select {
	case result := <-u.done:
		u.done = nil
		u.data = result
		if u.group < 0 {
			u.group = exact111
			if len(result.groups[near111]) != 0 {
				u.group = near111
			} else if len(result.groups[missing111]) != 0 {
				u.group = missing111
			}
		}
		u.fill()
	default:
	}
}
func (u *matchWindow111) fill() {
	var names []string
	if u.data != nil && u.group >= 0 {
		for _, e := range u.data.groups[u.group] {
			names = append(names, u.data.name(e))
		}
		for i, txt := range []string{"已匹配", "疑似匹配", "待匹配"} {
			setText(u.buttons[uintptr(20+i)], fmt.Sprintf("%s  %d", txt, len(u.data.groups[i])))
		}
	}
	u.pos = min(max(0, u.pos), len(names)-1)
	u.candidate = 0
	jobListSet(u.list, names, u.pos)
	u.show()
}
func (u *matchWindow111) current() (matchEntry111, string, string) {
	if u.data == nil || u.group < 0 || u.pos < 0 || u.pos >= len(u.data.groups[u.group]) {
		return matchEntry111{}, "", ""
	}
	e := u.data.groups[u.group][u.pos]
	d := e.dest
	if len(e.near) > 0 {
		d = e.near[u.candidate].Digest
	}
	return e, d, u.data.paths[d]
}
func (u *matchWindow111) show() {
	e, d, p := u.current()
	for id, on := range map[uintptr]bool{13: len(prefs.Rejected111) > 0, 14: len(e.near) > 1, 15: len(e.near) > 1, 16: p != "", 17: len(e.near) > 0, 18: len(e.near) > 0} {
		var v uintptr
		if on {
			v = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], v)
	}
	name := "确认匹配"
	if e.rating >= 0 && len(e.near) > 0 {
		name = fmt.Sprintf("确认并继承 %d 分", e.rating)
		if _, ok := personalRating(d); ok {
			name = "确认并保留本机评分"
		}
	}
	setText(u.buttons[18], name)
	if it, ok := (galleryRef95{p, d}).item(); ok && it.Thumb != "" {
		u.preview(it.Thumb)
	} else {
		u.preview()
	}
}
func (u *matchWindow111) action(id uintptr) error {
	if !u.active() || id == 2 {
		closeMatch111()
		return nil
	}
	e, d, p := u.current()
	switch id {
	case 10:
		return openJourney110()
	case 11:
		return openRemap111()
	case 12:
		attachJourney110()
		u.refresh("已刷新当前审美档案、收藏、排除和笔记。")
	case 13:
		if len(prefs.Rejected111) > 0 && albumConfirm(u.h, "恢复所有已忽略的候选供重新复核？不会更改照片和评分。") && u.active() {
			next := prefs
			next.Rejected111 = nil
			if err := next.save(); err != nil {
				return err
			}
			prefs = next
			u.refresh("已恢复忽略项。")
		}
	case 14, 15:
		if n := len(e.near); n > 0 {
			step := 1
			if id == 14 {
				step = -1
			}
			u.candidate = (u.candidate + n + step) % n
			u.show()
		}
	case 16:
		if _, ok := (galleryRef95{p, d}).item(); ok && p != "" {
			return viewPhoto(p)
		}
	case 17:
		if len(e.near) == 0 {
			return nil
		}
		if err := rejectMatch111(e, d); err != nil {
			return err
		}
		u.refresh("已忽略这对候选，不会排除本机壁纸。")
	case 18:
		if len(e.near) == 0 {
			return nil
		}
		text := fmt.Sprintf("确认这张本机照片与档案中的照片对应？\r\n\r\n%s\r\n档案 %s  ·  %s\r\n\r\n复制缺少的评分、收藏或排除和笔记，保留本机已有记录。不会改动照片文件。", p, e.key[:10], e.summary())
		if albumConfirm(u.h, text) && u.active() {
			if err := u.data.confirm(e, d); err != nil {
				return err
			}
			u.refresh("已确认匹配，保留本机已有数据。")
		}
	case 20, 21, 22:
		u.group = int(id) - 20
		u.pos = 0
		u.fill()
	}
	return nil
}
func (u *matchWindow111) paint(dc uintptr) {
	grid := editorGrid(u.h)
	box(dc, grid.area(rect{0, 0, matchW111, matchH111}), bg, bg, 0)
	if !u.active() {
		return
	}
	label(dc, grid.area(rect{20, 11, 470, 44}), "跨设备照片匹配中心", boldFont, ink, 0)
	label(dc, grid.area(rect{20, 41, 481, 69}), "当前审美档案   /   评分、收藏、排除与摄影笔记", smallFont, muted, 0)
	label(dc, grid.area(rect{20, 556, 896, 597}), u.notice, smallFont, muted, 0x8800)
	if u.data != nil && u.group >= 0 && u.pos >= 0 {
		label(dc, grid.area(rect{163, 505, 384, 541}), fmt.Sprintf("第 %d / %d 条", u.pos+1, len(u.data.groups[u.group])), smallFont, muted, 2)
	}
	e, d, p := u.current()
	card := grid.area(rect{408, 84, 896, 381})
	box(dc, card, white, studioLine, 14)
	if e.key == "" {
		msg := "当前分类暂无记录"
		if u.data == nil {
			msg = "正在整理本机图库…"
		} else if len(u.data.entries) == 0 {
			msg = "请导入随身档案，或先为照片评分。"
		}
		label(dc, card, msg, font, muted, 1)
		return
	}
	head := "精确匹配   ·   " + e.summary()
	if e.confirmed {
		head = "人工确认   ·   " + e.summary()
	}
	if len(e.near) > 0 {
		head = fmt.Sprintf("相似度 %d / 100   ·   候选 %d / %d   ·   %s", e.near[u.candidate].Score, u.candidate+1, len(e.near), e.summary())
	}
	if p == "" {
		head = "等待关联   ·   " + e.summary()
	}
	label(dc, grid.area(rect{423, 89, 882, 125}), head, font, ink, 0x8800)
	pic := grid.area(rect{424, 128, 880, 365})
	if p != "" {
		if it, ok := (galleryRef95{p, d}).item(); ok && it.Thumb != "" {
			u.picture(dc, it.Thumb, pic)
		} else {
			label(dc, pic, "预览不可用，请刷新索引。", font, muted, 1)
		}
		kind := "本机   ·   " + filepath.Base(p)
		if r, ok := personalRating(d); ok {
			kind = fmt.Sprintf("本机 %d 分   ·   %s", r.Score, filepath.Base(p))
		}
		label(dc, grid.area(rect{408, 388, 896, 429}), kind, font, ink, 0x8800)
	} else {
		msg := "将原图复制到已绑定目录，等待索引后刷新。"
		if !e.original.valid() {
			msg = "缺少相似特征。可从新版重新导出，或复制原图。"
		}
		label(dc, pic, msg, smallFont, muted, 1)
	}
	if e.original.valid() {
		label(dc, grid.area(rect{642, 438, 777, 475}), fmt.Sprintf("%d × %d", e.original.Width, e.original.Height), smallFont, muted, 1)
	}
}
func matchProc111(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := matchUI111; u != nil && u.h == h {
		switch msg {
		case wmPaint:
			grid := editorGrid(h)
			galleryFrame95(h, grid.x(matchW111), grid.y(matchH111), u.paint)
			return 0
		case 0x14:
			return 1
		case 0x2b:
			return reviewButton(l, w == 18 || int(w) == 20+u.group && u.group >= 0)
		case wmTimer:
			if !u.active() {
				closeMatch111()
				return 0
			}
			if w == 1 {
				u.tick()
			} else {
				u.poll()
			}
			return 0
		case wmCommand:
			id := w & 0xffff
			if id == list111 && w>>16 == 1 {
				u.pos = jobSelection(u.list)
				u.candidate = 0
				u.show()
			}
			if id == list111 && w>>16 == 2 {
				id = 16
			}
			if w>>16 == 0 || id == 16 {
				if err := u.action(id); err != nil && u.active() {
					u.notice = strings.TrimSpace(err.Error())
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			matchUI111 = nil
			if u.cancel != nil {
				u.cancel()
			}
			u.quit()
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
