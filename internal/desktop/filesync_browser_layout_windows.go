package desktop

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"unsafe"
)

type folderTreeRow struct {
	dir, label, kind string
	depth            int32
}
type folderHit struct {
	box           rect
	action, value string
}
type folderGeometry struct {
	rail, footer, bar, head, row, sideStep, searchX int32
	count, sideCount                                int
}

func (b *folderBrowser) metrics() folderGeometry {
	m := folderGeometry{rail: min(249, b.width/4), footer: b.height - 82, bar: 157, head: 114, row: 50, sideStep: 32, searchX: b.width - 259}
	if b.height < 700 {
		m.footer = b.height - 70
		m.bar = 141
		m.head = 101
		m.row = 41
		m.sideStep = 30
	}
	if b.width < 960 {
		m.searchX = b.width - 202
	}
	m.count = max(1, int((m.footer-m.bar-42)/m.row))
	m.sideCount = max(1, int((m.footer-m.head-12)/m.sideStep))
	return m
}
func (b *folderBrowser) clamp() {
	m := b.metrics()
	b.sideTop = min(max(0, len(b.sideRows)-m.sideCount), max(0, b.sideTop))
	b.listTop = min(max(0, len(b.visible)-m.count), max(0, b.listTop))
}
func (b *folderBrowser) layout() {
	var area rect
	user.NewProc("GetClientRect").Call(b.d.h, uintptr(unsafe.Pointer(&area)))
	b.width, b.height = area.Right, area.Bottom
	m := b.metrics()
	settingMove(b.chosen, 26, m.footer+35, b.width-285, 26)
	settingMove(b.search, m.searchX+35, m.head-43, b.width-m.searchX-68, 26)
	settingMove(b.address, 181, m.head-43, m.searchX-238, 26)
	settingMove(b.use, b.width-146, (m.footer+b.height)/2-20, 121, 40)
	settingMove(b.back, b.width-238, (m.footer+b.height)/2-20, 81, 40)
	b.clamp()
	b.redraw()
}
func (b *folderBrowser) buildSide() {
	b.sideRows = nil
	group := func(title string, paths []string) {
		if paths == nil && title != "远程目录" {
			return
		}
		b.sideRows = append(b.sideRows, folderTreeRow{label: title, kind: "group"})
		for _, p := range paths {
			b.sideRows = append(b.sideRows, folderTreeRow{dir: p, label: path.Base(p), kind: "shortcut"})
		}
	}
	if len(b.places.Favorites) > 0 {
		group("常用目录", b.places.Favorites)
	}
	if len(b.places.Recent) > 0 {
		group("最近使用", b.places.Recent)
	}
	group("远程目录", nil)
	var add func(string, int32)
	add = func(p string, depth int32) {
		name := path.Base(p)
		if p == "/" {
			name = "根目录"
		}
		b.sideRows = append(b.sideRows, folderTreeRow{p, name, "tree", depth})
		if b.expanded[p] {
			for _, child := range b.branches(p) {
				add(child, depth+1)
			}
		}
	}
	add("/", 0)
	b.clamp()
}
func (b *folderBrowser) hit(r rect, action, value string) {
	b.hits = append(b.hits, folderHit{r, action, value})
}
func (b *folderBrowser) click(p point, double bool) {
	for i := len(b.hits) - 1; i >= 0; i-- {
		hit := b.hits[i]
		if !hit.box.contains(p) {
			continue
		}
		if double && hit.action != "select" {
			return
		}
		action, v := hit.action, hit.value
		if action != "scroll" {
			b.abandon()
		}
		if action != "go" && action != "edit" && b.editing {
			b.endEdit()
		}
		user.NewProc("SetFocus").Call(b.d.h)
		b.notice = ""
		switch action {
		case "edit":
			b.editPath(b.current)
		case "go":
			b.goPath()
		case "back":
			b.historyMove(-1)
		case "forward":
			b.historyMove(1)
		case "refresh":
			b.request(remoteQuery{dir: b.current}, true)
		case "navigate":
			b.request(remoteQuery{dir: v}, false)
		case "select":
			if double {
				b.request(remoteQuery{dir: path.Join(b.current, v)}, false)
			} else {
				b.selected = v
			}
		case "current":
			b.selected = ""
		case "star":
			b.bookmark(v)
		case "toggle":
			if _, known := b.cache[v]; known && b.expanded[v] {
				delete(b.expanded, v)
				b.buildSide()
			} else {
				b.request(remoteQuery{dir: v, action: folderExpand}, false)
			}
		case "sort":
			byDate := v == "date"
			if b.byDate == byDate {
				b.descending = !b.descending
			} else {
				b.descending = byDate
			}
			b.byDate = byDate
			b.listTop = 0
			b.updateRows()
		case "scroll":
			b.drag = v
			user.NewProc("SetCapture").Call(b.d.h)
			b.scrollTo(p.Y)
		case "clear":
			setText(b.search, "")
		}
		b.redraw()
		return
	}
}
func (b *folderBrowser) scrollTo(y int32) {
	m := b.metrics()
	top, room, total, count, offset := m.bar, m.footer-42-m.bar, len(b.visible), m.count, &b.listTop
	if b.drag == "side" {
		top, room, total, count, offset = m.head, m.footer-m.head, len(b.sideRows), m.sideCount, &b.sideTop
	}
	thumb := max(22, room*int32(count)/int32(max(1, total)))
	*offset = int(y-top-thumb/2) * (total - count) / int(max(1, room-thumb))
	b.clamp()
	b.redraw()
}
func (b *folderBrowser) scrollbar(dc uintptr, which string, x, y, bottom int32, total, offset, count int) {
	if total <= count {
		return
	}
	length := bottom - y
	h := max(22, length*int32(count)/int32(total))
	start := y + int32(int(length-h)*offset/(total-count))
	box(dc, rect{x - 6, start, x, start + h}, 0xcdd8e6, 0xcdd8e6, 4)
	b.hit(rect{x - 13, y, x + 2, bottom}, "scroll", which)
}
func browserFolderIcon(dc uintptr, x, y int32) {
	box(dc, rect{x, y - 8, x + 9, y - 2}, 0xe9a335, 0xe9a335, 2)
	box(dc, rect{x, y - 6, x + 19, y + 8}, 0xffdf8a, 0xeab047, 2)
	box(dc, rect{x, y - 3, x + 19, y + 8}, 0xffc855, 0xffc855, 2)
}
func (b *folderBrowser) paintSide(dc uintptr, m folderGeometry) {
	box(dc, rect{0, m.head + 1, m.rail, m.footer}, settingsSide, settingsSide, 0)
	box(dc, rect{m.rail, m.head, m.rail + 1, m.footer}, settingsLine, settingsLine, 0)
	y := m.head + 5
	for _, r := range b.sideRows[b.sideTop:min(len(b.sideRows), b.sideTop+m.sideCount)] {
		mid := y + m.sideStep/2
		bounds := rect{10, y, m.rail - 11, y + m.sideStep}
		if r.kind == "group" {
			x := int32(23)
			if r.label != "远程目录" {
				sym := "\ue734"
				if r.label == "最近使用" {
					sym = "\ue823"
				}
				label(dc, rect{x, y, x + 21, bounds.Bottom}, sym, desk.symbol, settingsHint, 1)
				x += 28
			}
			label(dc, rect{x, y, m.rail - 12, bounds.Bottom}, r.label, smallFont, settingsHint, 0)
		} else {
			col := uintptr(settingsText)
			if b.current == r.dir && r.kind == "tree" {
				col = settingsBlue
				box(dc, bounds, 0xe4efff, 0xe4efff, 8)
			}
			b.hit(bounds, "navigate", r.dir)
			x := int32(25)
			if r.kind == "tree" {
				x = 37 + min(m.rail-123, r.depth*16)
				cached, known := b.cache[r.dir]
				if !known || len(cached.rows) > 0 || b.expanded[r.dir] {
					glyph := "\ue76c"
					if known && b.expanded[r.dir] {
						glyph = "\ue70d"
					}
					arrow := rect{x - 24, y, x - 1, bounds.Bottom}
					label(dc, arrow, glyph, desk.symbol, settingsHint, 1)
					b.hit(arrow, "toggle", r.dir)
				}
			}
			if r.dir == "/" {
				label(dc, rect{x, y, x + 21, bounds.Bottom}, "\ue7f4", desk.symbol, settingsHint, 1)
			} else {
				browserFolderIcon(dc, x, mid)
			}
			label(dc, rect{x + 28, y, m.rail - 16, bounds.Bottom}, r.label, smallFont, col, 0x8000)
		}
		y += m.sideStep
	}
	b.scrollbar(dc, "side", m.rail-1, m.head, m.footer, len(b.sideRows), b.sideTop, m.sideCount)
}
func (b *folderBrowser) paintAddress(dc uintptr, m folderGeometry) {
	y := m.head - 51
	for i, a := range []struct {
		glyph, action string
		enabled       bool
	}{
		{"\ue72b", "back", b.index > 0}, {"\ue72a", "forward", b.index+1 < len(b.history)}, {"\ue74a", "navigate", b.current != "" && b.current != "/"}, {"\ue72c", "refresh", b.current != ""}} {
		left := int32(20 + 35*i)
		r := rect{left, y, left + 33, y + 39}
		color := uintptr(0xc1cbd7)
		if a.enabled {
			color = settingsHint
			b.hit(r, a.action, path.Dir(b.current))
		}
		label(dc, r, a.glyph, desk.symbol, color, 1)
	}
	right := m.searchX - 13
	border := uintptr(0xd6dfeb)
	if b.editing {
		border = settingsBlue
	}
	area := rect{166, y, right, y + 40}
	box(dc, area, white, border, 8)
	if b.editing {
		r := rect{right - 44, y, right, y + 40}
		label(dc, r, "前往", smallFont, settingsBlue, 1)
		b.hit(r, "go", "")
	} else {
		b.hit(area, "edit", "")
		label(dc, rect{right - 40, y, right - 3, y + 40}, "\ue70f", desk.symbol, settingsHint, 1)
		x := int32(176)
		parts := []string{"根目录"}
		if b.current != "" && b.current != "/" {
			parts = append(parts, strings.Split(b.current[1:], "/")...)
		}
		widths := make([]int32, len(parts))
		var total int32
		for i, name := range parts {
			size := rect{}
			gdi.NewProc("SelectObject").Call(dc, font)
			user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(name))), 0xffffffff, uintptr(unsafe.Pointer(&size)), 0xc20)
			widths[i] = min(180, size.Right+12)
			total += widths[i] + 18
		}
		skip := 1
		for total > right-x-43 && skip < len(parts)-1 {
			total -= widths[skip] + 18
			skip++
		}
		var dest string
		for i, s := range parts {
			if i > 0 {
				dest += "/" + s
			}
			if i > 0 && i < skip {
				continue
			}
			if i > 0 {
				arrow := "›"
				if i == skip && skip > 1 {
					arrow = "…"
				}
				label(dc, rect{x, y, x + 18, y + 40}, arrow, font, settingsHint, 1)
				x += 18
			}
			w := min(widths[i], right-40-x)
			r := rect{x, y, x + w, y + 40}
			label(dc, r, s, font, settingsText, 0x8001)
			b.hit(r, "navigate", path.Clean("/"+dest))
			x += w
		}
	}
	box(dc, rect{m.searchX, y, b.width - 23, y + 40}, white, 0xd6dfeb, 8)
	label(dc, rect{m.searchX, y, m.searchX + 34, y + 40}, "\ue721", desk.symbol, settingsHint, 1)
	settingRule(dc, 0, m.head, b.width)
}

func (b *folderBrowser) paint(dc uintptr) {
	b.hits = b.hits[:0]
	m := b.metrics()
	w := b.width
	label(dc, rect{26, 3, 267, m.head - 55}, "选择远程目录", desk.title, settingsText, 0)
	state := "已连接"
	if b.current == "" {
		state = "未连接"
	}
	if b.pending != nil {
		state = "读取中"
	}
	label(dc, rect{270, 3, w - 112, m.head - 55}, b.endpoint.label(), smallFont, settingsHint, 0x8002)
	statusColor := uintptr(0x07825d)
	if state != "已连接" {
		statusColor = settingsHint
	}
	label(dc, rect{w - 106, 3, w - 26, m.head - 55}, "●  "+state, smallFont, statusColor, 2)
	b.paintAddress(dc, m)
	b.paintSide(dc, m)
	left, right := m.rail+24, w-25
	sortColumn := func(r rect, title, which string, active bool) {
		if active {
			if b.descending {
				title += " ↓"
			} else {
				title += " ↑"
			}
		}
		label(dc, r, title, smallFont, settingsHint, 0)
		b.hit(r, "sort", which)
	}
	sortColumn(rect{left + 12, m.head, right - 247, m.bar}, "文件夹名称", "name", !b.byDate)
	sortColumn(rect{right - 243, m.head, right - 90, m.bar}, "修改时间", "date", b.byDate)
	label(dc, rect{right - 90, m.head, right - 39, m.bar}, "收藏", smallFont, settingsHint, 1)
	settingRule(dc, left, m.bar, right)
	y := m.bar + 4
	for _, f := range b.visible[b.listTop:min(len(b.visible), b.listTop+m.count)] {
		r := rect{left, y, right, y + m.row - 2}
		col := uintptr(settingsText)
		face := font
		if f.name == b.selected {
			box(dc, r, 0xeaf2ff, 0xbcd5fa, 8)
			col = settingsBlue
			face = boldFont
		}
		b.hit(r, "select", f.name)
		browserFolderIcon(dc, left+14, y+m.row/2)
		label(dc, rect{left + 46, y, right - 254, r.Bottom}, f.name, face, col, 0x8000)
		when := "—"
		if !f.modified.IsZero() {
			when = f.modified.Local().Format("2006-01-02  15:04")
		}
		label(dc, rect{right - 243, y, right - 90, r.Bottom}, when, smallFont, settingsHint, 0)
		dir := path.Join(b.current, f.name)
		star := rect{right - 90, y, right - 39, r.Bottom}
		if slices.Contains(b.places.Favorites, dir) {
			label(dc, star, "\ue735", desk.symbol, 0xeaa02b, 1)
		} else {
			label(dc, star, "\ue734", desk.symbol, settingsHint, 1)
		}
		b.hit(star, "star", dir)
		arrow := rect{right - 39, y, right, r.Bottom}
		label(dc, arrow, "\ue76c", desk.symbol, settingsHint, 1)
		b.hit(arrow, "navigate", dir)
		y += m.row
	}
	b.scrollbar(dc, "list", w-8, m.bar, m.footer-42, len(b.visible), b.listTop, m.count)
	if len(b.visible) == 0 {
		msg := "没有子文件夹，可直接使用当前目录"
		if b.current == "" {
			msg = "请在地址栏填写远程路径，或从左侧选择目录"
		}
		if b.pending != nil {
			msg = "正在读取目录…"
		}
		if b.filter != "" {
			msg = "没有匹配的文件夹，点击清除筛选"
		}
		r := rect{left, m.bar + 3, right, m.footer - 42}
		label(dc, r, msg, font, settingsHint, 1)
		if b.filter != "" {
			b.hit(r, "clear", "")
		}
	}
	settingRule(dc, left, m.footer-40, right)
	note := rect{left, m.footer - 39, right, m.footer}
	switch {
	case b.pending != nil:
		prefix := "正在读取  "
		if b.pending.action == folderConfirm {
			prefix = "正在确认  "
		}
		label(dc, note, prefix+b.pending.dir, smallFont, settingsBlue, 0x8000)
	case b.notice != "":
		label(dc, note, b.notice, smallFont, 0xba5221, 0x8000)
	default:
		label(dc, note, fmt.Sprintf("%d 个文件夹", len(b.visible)), smallFont, settingsHint, 0)
		label(dc, note, "单击选中   ·   双击进入   ·   F4 输入路径", smallFont, settingsHint, 2)
	}
	settingRule(dc, 0, m.footer, w)
	caption := "当前目录"
	if b.editing {
		caption = "输入路径"
	} else if b.selected != "" {
		caption = "已选目录"
		link := rect{105, m.footer + 7, 225, m.footer + 34}
		label(dc, link, "改选当前目录", smallFont, settingsBlue, 0)
		b.hit(link, "current", "")
	}
	label(dc, rect{26, m.footer + 7, 103, m.footer + 34}, caption, smallFont, settingsHint, 0)

}
