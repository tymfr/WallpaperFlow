package desktop

import (
	"fmt"
	"path/filepath"
	"strconv"
	"unsafe"
)

func (u *cullStudio) paint() {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(u.h, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 {
		return
	}
	width, height := cullW+u.dx, cullH+u.dy
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(width), uintptr(height))
	if bmp == 0 {
		return
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	box(mem, rect{0, 0, width, height}, bg, bg, 0)
	if !privateMode() && vaultGalleryAllowed() {
		if u.desk.w > 0 {
			u.composeDesk(mem)
		} else {
			u.compose(mem)
		}
	}
	gdi.NewProc("BitBlt").Call(dc, 0, 0, uintptr(width), uintptr(height), mem, 0, 0, 0xcc0020)
}

func cullPoints(score int) string {
	if score < 0 {
		return "—"
	}
	return strconv.Itoa(score)
}
func (u *cullStudio) compose(dc uintptr) {
	dx, dy := u.dx, u.dy
	text := fmt.Sprintf("%d 张 · %d 组 · 建议 %d · 已留 %d", len(u.set.shots), len(u.set.groups), len(u.suggested), u.kept)
	studyLineText(dc, 20, 57, 333, text, teal)

	box(dc, rect{758 + dx, 89, 962 + dx, 512 + dy}, white, studioLine, 14)
	if u.advanced {
		label(dc, rect{772 + dx, 96, 874 + dx, 126}, "评价依据", boldFont, ink, 0x8000)
		studyLineText(dc, 772+dx, 123, 949+dx, "维度              分数      权重", muted)
	} else {
		label(dc, rect{772 + dx, 96, 953 + dx, 126}, "本次选片", boldFont, ink, 0x8000)
		for i, t := range u.summary13 {
			studyLineText(dc, 772+dx, 138+int32(31*i), 955+dx, t, ink)
		}
		studioWrap(dc, rect{772 + dx, 307, 949 + dx, 393}, "P 保留   X 淘汰   U 待定\n1–5 星   0 清星\n空格看原图   C 切对比\nCtrl+Z 撤销", muted)
	}
	var parts [7]int
	for i := range parts {
		parts[i] = -1
	}
	for i := 0; i < u.cols && len(u.order) > 0; i++ {
		idx := u.index(i)
		b := u.tile(i)
		line := uintptr(studioLine)
		active := u.pos-u.first == i && idx >= 0
		if active {
			line = teal
		}
		box(dc, b, white, line, 11)
		if idx < 0 {
			continue
		}
		s, info := u.set.shots[idx], u.set.info[idx]
		if vaultHidden(s.Path) || sensitivePending(s.Digest) {
			continue
		}
		frame := u.view.frames[i]
		note := frame.note
		if len(frame.pixels) > 0 {
			w, h := int32(frame.size.w), int32(frame.size.h)
			if w <= b.Right-b.Left && h <= b.Bottom-b.Top-65 {
				flowBlit(dc, b.Left+(b.Right-b.Left-w)/2, b.Top+33+(b.Bottom-b.Top-65-h)/2, w, h, frame.pixels)
			}
		} else {
			if note == "" {
				note = "读取中…"
			}
			label(dc, b, note, font, muted, 1)
			note = ""
		}
		mark := u.book.Marks[info.key]
		title := fmt.Sprintf("第 %d 组", u.groupIDs[u.first+i]+1)
		if stars := u.book.Stars[info.key]; stars > 0 {
			title += fmt.Sprintf("  %d★", stars)
		}
		if info.external15 > 0 && u.book.Stars[info.key] == 0 {
			title += fmt.Sprintf("  XMP %d★", info.external15)
		}
		if info.raw13 != "" {
			title += "  RAW"
		}
		if u.advanced && u.suggested[idx] {
			title += "  ★ 推荐"
		}
		if info.duplicate {
			title += "  重复"
		}
		if mark > 0 && mark < len(cullLabels) {
			title += "  " + cullLabels[mark]
		}
		title += "  " + note
		box(dc, rect{b.Left + 7, b.Top + 7, b.Right - 7, b.Top + 32}, bg, bg, 8)
		studyLineText(dc, b.Left+13, b.Top+8, b.Right-10, title, ink)
		fg := uintptr(muted)
		if active {
			fg = teal
			parts = u.parts95(idx)
			if u.advanced {
				studyLineText(dc, 772+dx, 440, 950+dx, info.source, muted)
			} else {
				studyLineText(dc, 772+dx, 440, 950+dx, info.focal13, teal)
			}
			studyLineText(dc, 772+dx, 467, 950+dx, info.notes, ink)
			studyLineText(dc, 767+dx, 531+dy, 963+dx, fmt.Sprintf("%d / %d  ·  %d × %d", u.pos+1, len(u.order), info.width, info.height), ink)
		}
		name := filepath.Base(s.Path)
		if u.advanced {
			name = cullPoints(u.weights95().Score(u.parts95(idx))) + " 分   " + name
		}
		studyLineText(dc, b.Left+10, b.Bottom-28, b.Right-12, name, fg)
	}
	if u.advanced {
		for i, name := range cullFields {
			if i == 4 {
				name = u.purposeField()
			}
			y := int32(151 + 34*i)
			studyLineText(dc, 772+dx, y, 854+dx, name, ink)
			studyLineText(dc, 857+dx, y, 897+dx, cullPoints(parts[i]), teal)
		}
	}
	if len(u.order) == 0 {
		text := "没有符合当前筛选的作品"
		if len(u.set.shots) == 0 {
			text = "选择照片目录，开始对比选片"
		}
		if u.scanning != nil {
			text = "正在分析画面与连拍…"
		}
		box(dc, rect{18, 89, 748 + dx, 512 + dy}, white, studioLine, 14)
		label(dc, rect{18, 89, 748 + dx, 512 + dy}, text, boldFont, ink, 1)
	}
	studyLineText(dc, 18, 574+dy, 960+dx, u.notice, muted)
}
