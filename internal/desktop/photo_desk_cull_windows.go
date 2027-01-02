package desktop

import (
	"fmt"
	"path/filepath"
	"photo-rotator/internal/culling"
	"slices"
)

const (
	cuDeskLayout = 31400 + iota
	cuDeskMore
	cuDeskFill
)

var deskColumns = []int{1, 2, 4, 9}

type deskCullLayout struct{ w, h, right, bar, film int32 }

func deskCullSize(w, h int32, advanced bool) deskCullLayout {
	right := w - 16
	if advanced {
		right -= 221
	}
	film := int32(0)
	if h >= 550 {
		film = min(82, h/10)
	}
	return deskCullLayout{w, h, right, h - 80 - film, film}
}
func (a deskCullLayout) tile(i, n int) rect {
	cols := map[int]int32{1: 1, 2: 2, 4: 2, 9: 3}[n]
	rows := int32(n) / cols
	w, h := (a.right-16+10)/cols, (a.bar-60)/rows
	x, y := 16+int32(i)%cols*w, 61+int32(i)/cols*h
	return rect{x, y, x + w - 10, y + h - 8}
}
func (a deskCullLayout) pitch() int32 { return min(104, (a.w-32)/9) }
func (a deskCullLayout) strip(first, total int) (start, count int) {
	if a.film == 0 {
		return 0, 0
	}
	count = min(total, int((a.w-32)/a.pitch()))
	return max(0, min(first-min(2, max(0, count-9)), total-count)), count
}
func (a deskCullLayout) thumb(i int) rect {
	x, y := 16+int32(i)*a.pitch(), a.bar+46
	return rect{x, y, x + a.pitch() - 6, y + a.film - 6}
}
func (u *cullStudio) deskLayout(w, h int32) {
	if u.controls[cuDeskLayout] == 0 {
		u.controls[cuDeskLayout] = formCombo(u.h, 16, 16, 94, []string{"单图", "双图", "四图", "九图"}, cuDeskLayout)
		for id, t := range map[uintptr]string{cuDeskFill: "填满", cuDeskMore: "更多  ▾"} {
			u.controls[id] = formControl(u.h, "BUTTON", tr(t), 0x1000b, 0, 0, 1, 1, id)
		}
	}
	u.dx, u.dy = w-cullW, h-cullH
	u.desk = deskCullSize(w, h, u.advanced)
	a := u.desk
	used := map[uintptr]bool{}
	put := func(id uintptr, x, y, w, h int32) { settingMove(u.controls[id], x, y, w, h); used[id] = true }
	row := func(x, y int32, gap int32, ids []uintptr, widths []int32) {
		for i, id := range ids {
			height := int32(34)
			dy := int32(0)
			if id == cuDeskLayout || id == cuFilter || id == cuPurpose || id == cuBatch {
				height = 300
				dy = 4
			}
			put(id, x, y+dy, widths[i], height)
			x += widths[i] + gap
		}
	}
	setSelection(u.controls[cuDeskLayout], slices.Index(deskColumns, u.cols))
	row(16, 13, 5, []uintptr{cuOpen, cuFilter, cuDeskLayout}, []int32{94, 108, 77})
	row(max(310, w-362), 13, 3, []uintptr{cuFit, cuDeskFill, cuOne, cuEyes, cuAdvanced}, []int32{52, 52, 59, 76, 94})
	if w >= 860 {
		put(cuPeople, 315, 13, 93, 34)
	}
	if w >= 1050 {
		put(cuPurpose, 418, 17, 122, 300)
	}
	if w >= 1150 {
		put(cuBatch, 550, 17, 126, 300)
	}
	if u.advanced {
		x := w - 215
		put(cuPurpose, x, 99, 186, 300)
		for i := range cullFields {
			put(cuWeight+uintptr(i), x+123, 141+int32(i)*34, 60, 25)
		}
		put(cuApply, x, 386, 184, 34)
	}
	row(max(16, (w-626)/2), a.bar, 4, []uintptr{cuPrev, cuKeep, cuMaybe, cuReject, cuNext, cuClear, cuExport, cuDeskMore}, []int32{72, 73, 73, 73, 72, 82, 93, 68})
	if w > 1030 {
		put(cuGroupPrev, 20, a.bar, 72, 34)
		put(cuGroupNext, 96, a.bar, 72, 34)
	}
	if w >= 1150 {
		put(cuInspect, w-164, a.bar, 68, 34)
		put(cuRate, w-90, a.bar, 68, 34)
	}
	settingMove(u.controls[cuCancel], 16, 13, 94, 34)
	used[cuOpen] = u.stop == nil
	used[cuCancel] = u.stop != nil
	for id, c := range u.controls {
		deskShow(c, used[id])
	}
	u.preview()
	u.refresh()
}
func (u *cullStudio) syncScanControls() {
	deskShow(u.controls[cuOpen], u.stop == nil)
	deskShow(u.controls[cuCancel], u.stop != nil)
}
func (u *cullStudio) deskAction(id uintptr) {
	if u.stop != nil {
		if id == cuDeskLayout {
			setSelection(u.controls[id], slices.Index(deskColumns, u.cols))
		}
		return
	}
	switch id {
	case cuDeskLayout:
		i := selected(u.controls[id])
		if i < 0 || i >= len(deskColumns) {
			return
		}
		u.cols = deskColumns[i]
		u.first = u.pos / u.cols * u.cols
		u.preview()
	case cuDeskFill:
		u.zoom = 3
		u.notice = iqText("填满会裁切画面边缘，查看构图请切回全图。", "Fill crops edges. Switch to Fit to see the entire frame.")
		u.preview()
	case cuDeskMore:
		ids := []uintptr{cuInspect, cuResearch, cuPeople, cuRate, cuXMP, cuImport15, cuGroupPrev, cuGroupNext}
		i := pickMenu(u.h, []string{"单张诊断", "摄影研究", "按人物分组", "我的评分", "导出 XMP", "导入 XMP 星级", "上一组", "下一组", "本组保留最佳", "本组保留前三", "本组全部保留", "本组人工选择"})
		if cullUI != u || i <= 0 {
			return
		}
		if i <= len(ids) {
			u.action(ids[i-1])
		} else {
			setSelection(u.controls[cuBatch], i-len(ids))
			u.action(cuBatch)
		}
	}
	u.refresh()
}
func (u *cullStudio) filmShots() []culling.Shot {
	first, n := u.desk.strip(u.first, len(u.order))
	shots := make([]culling.Shot, 0, n)
	for _, idx := range u.order[first : first+n] {
		shots = append(shots, u.set.shots[idx])
	}
	return shots
}
func (u *cullStudio) filmClick(p point) bool {
	start, n := u.desk.strip(u.first, len(u.order))
	for i := range n {
		if u.desk.thumb(i).contains(p) {
			u.pos = start + i
			if u.pos < u.first || u.pos >= u.first+u.cols {
				u.first = u.pos / u.cols * u.cols
				u.preview()
			}
			u.refresh()
			return true
		}
	}
	return false
}
func (u *cullStudio) composeDesk(dc uintptr) {
	a := u.desk
	box(dc, rect{0, 0, a.w, a.h}, white, white, 0)
	if u.advanced {
		x := a.w - 215
		label(dc, rect{x, 60, a.w - 22, 95}, tr("选片权重"), boldFont, ink, 0)
		for i, name := range cullFields {
			if i == 4 {
				name = u.purposeField()
			}
			studyLineText(dc, x, 140+int32(i)*34, x+118, name, ink)
		}
	}
	if len(u.order) == 0 {
		t := iqText("选择目录，或从图库勾选照片后点击「去选片」", "Select a folder or photos in the library.")
		if u.scanning != nil {
			t = tr("正在分析画面与连拍…")
		} else if len(u.set.shots) > 0 {
			t = tr("没有符合当前筛选的作品")
		}
		label(dc, rect{16, 70, a.right, a.bar - 10}, t, boldFont, muted, 1|0x8000)
	}
	for i := 0; i < u.cols; i++ {
		b := u.tile(i)
		idx := u.index(i)
		if idx < 0 {
			continue
		}
		shot, info := u.set.shots[idx], u.set.info[idx]
		if vaultHidden(shot.Path) || sensitivePending(shot.Digest) {
			continue
		}
		active := u.pos == u.first+i
		fg := uintptr(0xf1f6ff)
		if active {
			box(dc, b, settingsBlue, settingsBlue, 12)
		}
		box(dc, flowInset(b, 3), studioNavy, studioNavy, 10)
		frame := u.view.frames[i]
		if len(frame.pixels) > 0 {
			w, h := int32(frame.size.w), int32(frame.size.h)
			if w <= b.Right-b.Left-6 && h <= b.Bottom-b.Top-65 {
				flowBlit(dc, b.Left+(b.Right-b.Left-w)/2, b.Top+(b.Bottom-b.Top-h)/2, w, h, frame.pixels)
			}
		} else {
			t := frame.note
			if t == "" {
				t = tr("读取中…")
			}
			label(dc, b, t, smallFont, fg, 1|0x8000)
		}
		title := fmt.Sprintf("%c    %d / %d", 65+i, u.first+i+1, len(u.order))
		if active {
			title += "   " + tr("当前")
		}
		if m := u.book.Marks[info.key]; m > 0 && m < len(cullLabels) {
			title += "    " + tr(cullLabels[m])
		}
		if n := u.book.Stars[info.key]; n > 0 {
			title += fmt.Sprintf("    ★ %d", n)
		}
		if info.duplicate {
			title += "   " + tr("重复")
		}
		label(dc, rect{b.Left + 12, b.Top + 2, b.Right - 8, b.Top + 32}, title, smallFont, fg, 0x8800)
		text := filepath.Base(shot.Path)
		if frame.note != "" {
			text += "    " + frame.note
		} else if info.focal13 != "" {
			text += "    " + info.focal13
		}
		label(dc, rect{b.Left + 12, b.Bottom - 32, b.Right - 8, b.Bottom - 2}, text, smallFont, fg, 0x8800)
	}
	start, n := a.strip(u.first, len(u.order))
	for i := range n {
		idx := u.order[start+i]
		shot := u.set.shots[idx]
		if vaultHidden(shot.Path) || sensitivePending(shot.Digest) {
			continue
		}
		b := a.thumb(i)
		edge := uintptr(settingsLine)
		if u.pos == start+i {
			edge = settingsBlue
		}
		box(dc, b, edge, edge, 8)
		if i < len(u.view.strip) {
			f := u.view.strip[i]
			w, h := int32(f.size.w), int32(f.size.h)
			if len(f.pixels) > 0 && w <= b.Right-b.Left-6 && h <= b.Bottom-b.Top-6 {
				flowBlit(dc, b.Left+(b.Right-b.Left-w)/2, b.Top+(b.Bottom-b.Top-h)/2, w, h, f.pixels)
			}
		}
		if m := u.book.Marks[u.set.info[idx].key]; m >= 1 && m <= 3 {
			r := rect{b.Left + 3, b.Top + 3, b.Left + 23, b.Top + 23}
			box(dc, r, studioNavy, studioNavy, 5)
			label(dc, r, []string{"", "P", "X", "U"}[m], smallFont, white, 1)
		}
	}
	label(dc, rect{18, a.h - 34, a.w - 20, a.h - 2}, fmt.Sprintf(iqText("已保留 %d   ·   共 %d 张      %s", "%d kept   ·   %d photos     %s"), u.kept, len(u.set.shots), u.notice), smallFont, muted, 0x8800)
}
