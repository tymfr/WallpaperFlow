package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
)

const (
	detailFirst   = 120
	detailBack    = detailFirst + detailFilters
	detailProcess = detailBack + 1
	detailCopyA   = detailBack + 2
	detailCopyB   = detailBack + 3
	detailSearch  = detailBack + 4
	detailList    = detailBack + 5
	detailPathA   = detailBack + 6
	detailPathB   = detailBack + 7
	detailChoice  = detailPathB + 1
	detailLast    = detailChoice + 4
	detailStep    = 44
)

type detailLayout struct{ left, right, bottom, search int32 }

func detailGeometry(g pageGrid) detailLayout {
	left, right := g.x(232), g.x(984)
	return detailLayout{left, right, g.y(575), right - min(int32(290), max(int32(143), (right-left)/5))}
}
func (u *syncWindow) initDetails(btn func(int, string, int32, int32, int32, int32)) {
	for id := detailFirst; id < detailBack; id++ {
		btn(id, "", 232, 140, 68, 31)
	}
	for i, text := range []string{"返回预览", "处理  ▾", "复制", "复制"} {
		btn(detailBack+i, text, 232, 140, 68, 31)
	}
	for i, name := range []string{"使用左侧 →", "← 使用右侧", "保留双方", "跳过本轮", "移入历史"} {
		btn(detailChoice+i, name, 232, 140, 105, 32)
	}
	for _, id := range []int{detailSearch, detailPathA, detailPathB} {
		style := uintptr(0x10080)
		if id != detailSearch {
			style |= 0x800
		} // ES_READONLY
		u.controls[id] = formControl(u.h, "EDIT", "", style, 232, 140, 140, 24, uintptr(id))
	}

	// A virtual owner-drawn list only needs the visible rows, even for a six-figure library.
	const listStyle = 0x200000 | 0x10000 | 0x2000 | 0x100 | 0x10 | 1 // WS_VSCROLL, tab, LBS_NODATA, NOINTEGRALHEIGHT, OWNERDRAWFIXED, NOTIFY
	u.controls[detailList] = formControl(u.h, "LISTBOX", "", listStyle, 232, 214, 752, 230, detailList)
	send(u.controls[detailList], 0x1a0, 0, detailStep)
	for id := detailFirst; id <= detailLast; id++ {
		deskShow(u.controls[id], false)
	}
}

func (u *syncWindow) openDetails() {
	if u.plan == nil || syncManager.result != nil {
		return
	}
	setText(u.controls[detailSearch], "")
	d := newSyncDetails(u.draft, u.plan)
	u.detail = d
	for id := detailFirst; id <= detailLast; id++ {
		deskShow(u.controls[id], true)
	}
	u.refreshDetails()
	if len(d.rows) > 0 {
		user.NewProc("SetFocus").Call(u.controls[detailList])
	} else {
		user.NewProc("SetFocus").Call(u.controls[detailBack])
	}
}

func (u *syncWindow) closeDetails() {
	u.detail = nil
	for id := detailFirst; id <= detailLast; id++ {
		deskShow(u.controls[id], false)
	}
	send(u.controls[detailList], 0x184, 0, 0)
	for _, id := range []int{detailSearch, detailPathA, detailPathB} {
		setText(u.controls[id], "")
	}
	for id, h := range u.controls {
		if id >= 20 && id < syncRowID {
			deskShow(h, true)
		}
	}
	user.NewProc("EnableWindow").Call(u.controls[48], 1)
}
func (d *syncDetails) inspectorBottom(m detailLayout) int32 {
	if d.choosing {
		return m.bottom - 48
	}
	return m.bottom
}

func (u *syncWindow) layoutDetails(g pageGrid) {
	d := u.detail
	m := detailGeometry(g)
	move := func(id int, x, y, w, h int32) { settingMove(u.controls[id], x, y, w, h) }
	move(detailBack, m.right-108, 16, 108, 34)
	move(detailSearch, m.search+48, 145, m.right-m.search-57, 22)
	b := d.inspectorBottom(m)
	// Fit whole rows, including when the conflict actions take an extra line.
	room := b - 215 - 123
	rows := max(int32(1), room/detailStep)
	step := max(int32(detailStep), room/rows)
	if list := u.controls[detailList]; send(list, 0x1a1, 0, 0) != uintptr(step) {
		send(list, 0x1a0, 0, uintptr(step))
	}
	move(detailList, m.left, 215, m.right-m.left, rows*step)
	move(detailProcess, m.right-92, b-114, 92, 32)
	title := "处理  ▾"
	if d.choosing {
		title = "收起  ▴"
	}
	setText(u.controls[detailProcess], title)
	cx := m.left + 92
	for id := detailChoice; id <= detailLast; id++ {
		visible := d.choosing && d.selected >= 0 && u.draft.canResolve(u.plan.Rows[d.selected], id-detailChoice+1)
		if visible {
			width := int32(106)
			if id == detailChoice || id == detailChoice+1 {
				width = 144
				title := "使用 " + u.draft.sideLabel(0) + " →"
				if id != detailChoice {
					title = "← 使用 " + u.draft.sideLabel(1)
				}
				setText(u.controls[id], title)
			}
			move(id, cx, m.bottom-40, width, 32)
			cx += width + 8
		}
		deskShow(u.controls[id], visible)
	}
	for i := 0; i < 2; i++ {
		y := b - 73 + int32(i*35)
		move(detailCopyA+i, m.right-58, y, 58, 28)
		move(detailPathA+i, m.left+86, y+4, m.right-m.left-156, 21)
	}
	labels := []string{"全部", "到 " + u.draft.sideLabel(1), "到 " + u.draft.sideLabel(0), "冲突", "移入历史", "跳过", "保留双方"}
	x := m.left
	for i, s := range labels {
		id := detailFirst + i
		show := i <= detailArchive || d.counts[i] > 0 || d.filter == i
		deskShow(u.controls[id], show)
		if !show {
			continue
		}
		width := []int32{80, 97, 97, 72, 94, 66, 90}[i] + min(28, (m.search-m.left-615)/7)
		move(id, x, 140, width, 32)
		setText(u.controls[id], fmt.Sprintf("%s %d", s, d.counts[i]))
		x += width + 1
	}
	d.top = -1
}

func (u *syncWindow) refreshDetails() {
	setText(u.controls[48], "同步全部")
	for id, h := range u.controls {
		if id >= 20 && id < 100 && id != 48 {
			deskShow(h, false)
		}
	}
	u.reloadDetails(false)
}
func (u *syncWindow) reloadDetails(reset bool) {
	d := u.detail
	list := u.controls[detailList]
	top := send(list, 0x18e, 0, 0)
	if reset {
		top = 0
	}
	send(list, 0xb, 0, 0)
	d.choosing = false
	old := d.selected
	selected := d.rebuild(u.plan)
	if old != d.selected && selected >= 0 {
		top = 0
	}
	send(list, 0x1a7, uintptr(len(d.rows)), 0)
	send(list, 0x186, uintptr(selected), 0)
	send(list, 0x197, min(top, uintptr(max(0, len(d.rows)-1))), 0)
	send(list, 0xb, 1, 0)
	deskShow(list, len(d.rows) > 0)
	u.layoutDetails(editorGrid(u.h))
	u.updateInspector()
	for i := 0; i < detailFilters; i++ {
		user.NewProc("InvalidateRect").Call(u.controls[detailFirst+i], 0, 0)
	}
	user.NewProc("InvalidateRect").Call(list, 0, 0)
	u.detailThumbs()
}
func (u *syncWindow) updateInspector() {
	d := u.detail
	var info syncDetailInfo
	if d.selected >= 0 {
		info = u.draft.inspectChange(u.plan.Rows[d.selected])
	}
	deskShow(u.controls[detailProcess], d.selected >= 0)
	for i, s := range info.paths {
		deskShow(u.controls[detailCopyA+i], s != "")
		deskShow(u.controls[detailPathA+i], d.selected >= 0)
		if s == "" {
			s = "此侧无文件"
		}
		setText(u.controls[detailPathA+i], s)
	}
	enabled := uintptr(0)
	if d.executable() > 0 {
		enabled = 1
	}
	user.NewProc("EnableWindow").Call(u.controls[48], enabled)
	user.NewProc("InvalidateRect").Call(u.h, 0, 0)
}
func (u *syncWindow) detailNotify(id int, code uintptr) {
	d := u.detail
	if d == nil {
		return
	}
	if id == detailSearch && code == 0x300 {
		d.query = strings.ToLower(filepath.ToSlash(editText(u.controls[id])))
		clear(d.folded)
		d.selected = -1
		d.hint = ""
		u.reloadDetails(true)
	}
	if id == detailList && code == 1 {
		n := int(send(u.controls[id], 0x188, 0, 0))
		if n < 0 || n >= len(d.rows) {
			return
		}
		row := d.rows[n]
		d.hint = ""
		if row.index < 0 {
			d.folded[row.folder] = !d.folded[row.folder]
			u.reloadDetails(false)
		} else {
			d.selected = row.index
			user.NewProc("InvalidateRect").Call(u.controls[detailList], 0, 0)
			if d.choosing {
				d.choosing = false
				u.layoutDetails(editorGrid(u.h))
			}
			u.updateInspector()
		}
	}
}
func (u *syncWindow) detailAction(id int) {
	d := u.detail
	if d == nil {
		return
	}
	d.hint = ""
	switch {
	case id < detailBack:
		d.filter = id - detailFirst
		clear(d.folded)
		d.selected = -1
		u.reloadDetails(true)
	case id == detailBack:
		if d.selected >= 0 {
			u.page = d.selected / u.rowsPerPage()
		}
		u.closeDetails()
		u.refresh()
	case id == detailProcess && d.selected >= 0:
		d.choosing = !d.choosing
		u.layoutDetails(editorGrid(u.h))
		u.updateInspector()
	case id >= detailChoice && id <= detailLast && d.choosing && d.selected >= 0:
		u.applyResolution(d.selected, id-detailChoice+1)
	case (id == detailCopyA || id == detailCopyB) && d.selected >= 0:
		info := u.draft.inspectChange(u.plan.Rows[d.selected])
		p := info.paths[id-detailCopyA]
		if p != "" {
			if err := localClipboard(u.h, p, false); err != nil {
				d.hint = "无法访问剪贴板，请重试"
			} else {
				d.hint = "已复制" + info.roles[id-detailCopyA] + "路径"
			}
			user.NewProc("InvalidateRect").Call(u.h, 0, 0)
		}
	}
}

// Never open a remote file for a preview. Only schedule visible local images.
func (u *syncWindow) detailLocal(side int, f syncFile) string {
	if !f.exists() || u.draft.Ends[side].Protocol != "" || !photoFile(f.Path) {
		return ""
	}
	return u.draft.detailPath(side, f.Path)
}
func (u *syncWindow) detailThumbs() {
	d := u.detail
	list := u.controls[detailList]
	top := int(send(list, 0x18e, 0, 0))
	if top >= 0 && d.top != top {
		d.top = top
		b := windowBounds(list)
		end := min(len(d.rows), top+int(b.Bottom-b.Top)/detailStep+2)
		var paths []string
		for i := top; i < end; i++ {
			if j := d.rows[i].index; j >= 0 {
				c := u.plan.Rows[j]
				for side, f := range []syncFile{c.Left, c.Right} {
					if p := u.detailLocal(side, f); p != "" {
						paths = append(paths, p)
					}
				}
			}
		}
		u.thumbs.update(paths)
	}
	if u.thumbs.changed() {
		user.NewProc("InvalidateRect").Call(list, 0, 0)
	}
}

func (u *syncWindow) drawDetailControl(item drawItem) {
	d := u.detail
	if d == nil {
		return
	}
	id, dc, b := int(item.ID), item.DC, item.Bounds
	if id == detailList {
		if item.Index >= uint32(len(d.rows)) {
			return
		}
		row := d.rows[item.Index]
		if row.index < 0 {
			box(dc, b, settingsSide, settingsSide, 0)
			arrow := "⌄"
			if d.folded[row.folder] {
				arrow = "›"
			}
			label(dc, rect{6, b.Top, 31, b.Bottom}, arrow, font, muted, 1)
			browserFolderIcon(dc, 39, (b.Top+b.Bottom)/2)
			name := row.folder
			if name == "." {
				name = "根目录"
			}
			label(dc, rect{68, b.Top, b.Right - 82, b.Bottom}, name, font, ink, 0x8000)
			label(dc, rect{b.Right - 78, b.Top, b.Right - 14, b.Bottom}, fmt.Sprintf("%d 项", row.count), smallFont, muted, 2)
			return
		}
		c := u.plan.Rows[row.index]
		bg := uintptr(white)
		if row.index == d.selected {
			bg = pale
		}
		box(dc, b, bg, bg, 0)
		if row.index == d.selected {
			box(dc, rect{0, b.Top, 3, b.Bottom}, teal, teal, 0)
		}
		box(dc, rect{0, b.Bottom - 1, b.Right, b.Bottom}, settingsLine, settingsLine, 0)
		mid := b.Right / 2
		mode := syncDetailMode(c)
		for side, f := range []syncFile{c.Left, c.Right} {
			left, right := int32(17), mid-63
			if side == 1 {
				left, right = mid+67, b.Right-10
			}
			tile := rect{left, b.Top + 8, left + 39, b.Bottom - 8}
			text, col := filepath.Base(f.Path), uintptr(ink)
			if !f.exists() {
				col = muted
				text = "此侧无文件"
				if mode == detailRight || mode == detailLeft {
					text = "将新增 " + filepath.Base(f.Path)
				}
				box(dc, tile, bg, settingsLine, 4)
				label(dc, tile, "+", font, muted, 1)
			} else {
				ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(f.Path), "."))
				if ext == "" {
					ext = "文件"
				}
				box(dc, tile, settingsSide, settingsLine, 4)
				label(dc, tile, ext, smallFont, muted, 0x8001)
				if p := u.detailLocal(side, f); p != "" {
					drawGalleryImage(dc, u.thumbs.get(p), tile)
				}
				label(dc, rect{right - 85, b.Top, right, b.Bottom}, assetSize(f.Size), smallFont, muted, 2)
				right -= 90
			}
			label(dc, rect{left + 49, b.Top, right, b.Bottom}, text, font, col, 0x8000)
		}
		text, fill, fg := c.Action, uintptr(0xe1f5ee), uintptr(0x066657)
		switch mode {
		case detailRight:
			text += "  →"
		case detailLeft:
			text, fill, fg = "←  "+text, 0xe8efff, 0x2956a2
		case detailConflict:
			fill, fg = 0xffefd8, 0x95560b
		case detailArchive:
			text, fill, fg = "移入历史", 0xffe9e8, 0xa43e38
		case detailSkipped:
			fill, fg = 0xeff2f6, 0x5a6c80
		case detailBoth:
			fill, fg = 0xf1ebff, 0x6944a4
		}
		badge := rect{mid - 48, b.Top + 8, mid + 48, b.Bottom - 8}
		box(dc, badge, fill, fill, 7)
		label(dc, badge, text, font, fg, 1)
		return
	}
	fill, edge, fg := uintptr(white), uintptr(settingsLine), uintptr(ink)
	if id < detailBack {
		edge = fill
		if d.filter == id-detailFirst {
			fill, edge, fg = pale, pale, teal
		}
	}
	if item.State&1 != 0 || item.State&16 != 0 {
		edge = teal
	}
	box(dc, b, white, white, 0)
	box(dc, b, fill, edge, 7)
	label(dc, b, editText(item.Window), smallFont, fg, 0x8001)
}

func (u *syncWindow) paintDetails(dc uintptr, g pageGrid) {
	d := u.detail
	m := detailGeometry(g)
	l, r, b := m.left, m.right, m.bottom
	mid := (l + r) / 2
	box(dc, rect{g.x(205), 0, g.x(syncWidth), b + 4}, white, white, 0)
	if len(syncManager.Tasks) <= 5 {
		y := g.y(553) - 133
		x, z := g.x(18), g.x(190)
		rule, note := "内容校验", "同名等大时核对内容"
		if u.draft.remote() && !u.draft.FullCheck {
			rule, note = "快速比对", "同路径、同大小即跳过"
		}
		label(dc, rect{x, y, z, y + 29}, rule, font, ink, 0)
		label(dc, rect{x, y + 30, z, y + 55}, note, smallFont, muted, 0)
		if u.draft.remote() {
			label(dc, rect{x, y + 72, z, y + 95}, "远端仅显示文件信息", smallFont, muted, 0)
			label(dc, rect{x, y + 95, z, y + 118}, "浏览时不下载原图", smallFont, muted, 0)
		}
	}
	label(dc, rect{l, 10, l + 105, 53}, "同步详情", headingFont, ink, 0)
	label(dc, rect{l + 109, 10, r - 339, 53}, u.draft.Name, font, muted, 0x8000)
	label(dc, rect{r - 334, 10, r - 125, 53}, fmt.Sprintf("相同 %d  ·  变更 %d", d.same, len(u.plan.Rows)), smallFont, teal, 2)
	box(dc, rect{l, 59, r, 129}, settingsSide, settingsLine, 10)
	for i := range 2 {
		a, z := l+14, mid-41
		if i == 1 {
			a, z = mid+41, r-14
		}
		side := u.draft.sideLabel(i)
		if ep := u.draft.Ends[i]; ep.Protocol != "" {
			side += "   ·   " + ep.Host
		}
		browserFolderIcon(dc, a, 79)
		label(dc, rect{a + 28, 62, z, 96}, side, font, ink, 0x8000)
		label(dc, rect{a, 93, z, 124}, u.draft.detailPath(i, ""), smallFont, muted, 0x4000)
	}
	arrow := "→"
	if u.draft.Both {
		arrow = "⇄"
	}
	label(dc, rect{mid - 37, 61, mid + 37, 127}, arrow, headingFont, teal, 1)
	box(dc, rect{m.search, 140, r, 172}, white, settingsLine, 7)
	label(dc, rect{m.search + 4, 140, m.search + 44, 172}, "搜索", smallFont, muted, 1)
	box(dc, rect{l, 182, r, 215}, settingsSide, settingsLine, 6)
	label(dc, rect{l + 14, 182, mid - 80, 215}, u.draft.sideLabel(0)+" 文件", smallFont, muted, 0)
	label(dc, rect{mid - 60, 182, mid + 60, 215}, "同步操作", smallFont, muted, 1)
	label(dc, rect{mid + 62, 182, r - 10, 215}, u.draft.sideLabel(1)+" 文件", smallFont, muted, 0)
	label(dc, rect{mid - 155, 182, mid - 72, 215}, "大小", smallFont, muted, 2)
	label(dc, rect{r - 112, 182, r - 23, 215}, "大小", smallFont, muted, 2)
	if d.choosing {
		box(dc, rect{l, b - 48, r, b}, settingsSide, settingsSide, 7)
		label(dc, rect{l + 13, b - 48, l + 90, b}, "本轮处理", smallFont, ink, 0)
	}
	b = d.inspectorBottom(m)
	box(dc, rect{l, b - 124, r, b - 123}, settingsLine, settingsLine, 0)
	if d.selected >= 0 {
		c := u.plan.Rows[d.selected]
		info := u.draft.inspectChange(c)
		label(dc, rect{l, b - 116, l + 188, b - 78}, filepath.Base(c.Left.Path), font, ink, 0x8000)
		note := info.note
		if d.hint != "" {
			note = d.hint
		}
		label(dc, rect{l + 198, b - 116, r - 100, b - 78}, note, smallFont, teal, 0x8000)
		for i, s := range info.roles {
			y := b - 73 + int32(i*35)
			label(dc, rect{l, y, l + 81, y + 28}, s, smallFont, muted, 0x8000)
		}
	} else {
		msg := "展开目录，选择文件查看来源和目标"
		if len(d.rows) == 0 {
			msg = "没有匹配的文件，请清除筛选或搜索条件"
		}
		if len(u.plan.Rows) == 0 {
			msg = "两端没有需要同步的变更"
		}
		area := rect{l, b - 122, r, b}
		if len(d.rows) == 0 {
			area.Top = 215
			area.Bottom = b - 124
		}
		label(dc, area, msg, font, muted, 1)
	}
	b = m.bottom
	footer := fmt.Sprintf("将执行 %d 项   ·   预计传输 %s   ·   冲突 %d   ·   移入历史 %d", d.executable(), assetSize(d.bytes), d.counts[detailConflict], d.counts[detailArchive])
	label(dc, rect{l, b + 8, g.x(845), b + 37}, footer, font, ink, 0x8000)
	label(dc, rect{l, b + 34, g.x(845), b + 59}, "筛选仅影响显示，启动后执行整份计划，未处理的冲突会跳过。", smallFont, muted, 0x8000)
}
