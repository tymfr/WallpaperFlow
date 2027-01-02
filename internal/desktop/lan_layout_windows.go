package desktop

import (
	"fmt"
	"slices"
)

type lanMetrics struct {
	rail, x, y, w, h, step, head, row, editor, summary int32
	capacity                                           int
}

const (
	lanTabHeight = 52
	lanPaneWidth = lanMinW - 184
)

func (u *lanWindow) metrics() lanMetrics {
	rail := min(264, max(184, u.width/5))
	maxWidth := int32(820)
	top := int32(0)
	if embeddedSettings(u.h) {
		rail = 0
		maxWidth = u.width
		top = lanTabHeight
	}
	width := min(maxWidth, u.width-rail-64)
	if rail != 0 && (u.page == lanRecords || u.page == chTransfers || u.page == chReview) {
		width = min(1150, u.width-rail-52)
	}
	m := lanMetrics{rail: rail, x: rail + (u.width-rail-width)/2, w: width}
	extra := min(200, max(0, u.height-lanMinH-top))
	m.y = 73 + extra/8 + top
	m.h = u.height - m.y - 40
	m.step = 55 + extra/9
	m.row = 59 + extra/8
	m.head = 45 + extra/11
	m.summary = 48 + extra/10
	if rail == 0 && u.height < lanMinH+top {
		m.y = 116
		m.h = u.height - m.y - 12
		m.step, m.head = 51, 40
	}
	available := m.h - 2*m.step - 2*m.head - m.summary
	m.capacity = max(3, min(8, int(available/m.row)))
	if u.expanded != "" {
		m.editor = 93
		m.capacity = max(3, min(m.capacity, int((available-m.editor)/52)))
		m.row = min(m.row, (available-m.editor)/int32(m.capacity))
		if m.row < 52 {
			m.row = 52
			m.step = 52
			m.head = 39
		}
	}
	return m
}
func (m lanMetrics) top() int32 { return m.y + 2*m.step + m.head }
func (m lanMetrics) navY(i int) int32 {
	y := int32(88 + 46*i)
	if i >= 3 {
		y += 54
	}
	if i >= 5 {
		y += 54
	}
	return y
}
func (u *lanWindow) layout() {
	if u.h == 0 || u.page == 0 {
		return
	}
	m := u.metrics()
	x, y, w, h := m.x, m.y, m.w, m.h
	overview, conn := u.page == lanHub20, u.page == lanConnection
	c := cloudCurrent20()
	place := func(ctrl uintptr, left, top, width, height int32, on bool) {
		if ctrl == 0 {
			return
		}
		if on {
			settingMove(ctrl, left, top, width, height)
		}
		deskShow(ctrl, on)
	}
	for i, s := range lanSections {
		if m.rail == 0 {
			left, right := x+w*int32(i)/int32(len(lanSections)), x+w*int32(i+1)/int32(len(lanSections))
			place(u.buttons[s.id], left, 3, right-left, 43, true)
		} else {
			place(u.buttons[s.id], 13, m.navY(i), m.rail-26, 42, true)
		}
		settingInvalidate(u.buttons[s.id])
	}
	if m.rail == 0 {
		editX := x + w - 125
		if u.running {
			editX -= 130
		}
		place(u.buttons[lanDevices], editX, y-64, 125, 36, overview)
	} else {
		place(u.buttons[lanDevices], 13, u.height-72, m.rail-26, 58, true)
	}
	settingInvalidate(u.buttons[lanDevices])
	place(u.tip, x, u.height-34, w, 25, true)
	place(u.buttons[lanNow], x+w-120, y-64, 120, 36, overview && u.running)
	if i := slices.IndexFunc(u.devices, func(d lanDeviceRow) bool { return d.key == u.expanded }); i >= 0 {
		u.offset = i / m.capacity * m.capacity
	}
	if u.offset >= len(u.devices) {
		u.offset = max(0, (len(u.devices)-1)/m.capacity*m.capacity)
	}
	place(u.buttons[lanLog], x+w-108, m.top()+int32(min(m.capacity, len(u.devices)-u.offset))*m.row+m.editor+(m.head-34)/2, 108, 34, overview)
	place(u.buttons[lanPrev], x+w-209, m.top()-(m.head+32)/2, 32, 32, overview && u.offset > 0)
	place(u.buttons[lanNext], x+w-167, m.top()-(m.head+32)/2, 32, 32, overview && u.offset+m.capacity < len(u.devices))
	off := c == nil && (u.page == chProfile || u.page == chReview)
	addY := m.top() - (m.head+34)/2
	if off {
		addY = y + 84
	}
	place(u.buttons[lanAdd], x+w-121, addY, 121, 34, overview || off)
	editorY := int32(0)
	top := m.top()
	for i := range 8 {
		b := u.buttons[lanRows+uintptr(i)]
		k := u.offset + i
		on := overview && i < m.capacity && k < len(u.devices)
		if on {
			cloudSet20(b, u.devices[k].title)
			settingInvalidate(b)
		}
		place(b, x+9, top+2, w-18, m.row-4, on)
		top += m.row
		if on && u.devices[k].key == u.expanded {
			editorY = top
			top += m.editor
		}
	}
	edit := editorY > 0
	place(u.alias, x+160, editorY+1, w-274, 29, edit)
	place(u.buttons[lanRename], x+w-102, editorY-1, 80, 34, edit)
	place(u.buttons[lnHistory], x+74, editorY+42, 110, 34, edit && u.expanded != "local")
	place(u.buttons[lnRemove], x+196, editorY+42, 116, 34, edit && u.expanded != "local")
	place(u.buttons[lanActions], x+w-144, editorY+42, 122, 34, edit && c != nil)
	if edit {
		user.NewProc("EnableWindow").Call(u.alias, boolWord(u.expanded == "local" || len(u.expanded) == 26))
	}
	startX, startY, startW := x+w-65, y+(m.step-32)/2, int32(46)
	if conn {
		startX, startY, startW = x+w-141, y-61, 141
	}
	if off {
		startX, startY, startW = x, y+84, 130
	}
	place(u.buttons[lanStop], startX, startY, startW, 34, (overview || conn) && (u.running || u.waiting))
	place(u.buttons[lanStart], startX, startY, startW, 34, (overview || conn || off) && !u.running && !u.waiting)
	if conn && u.waiting && !u.running {
		place(u.buttons[lanStart], startX-152, startY, 140, 34, true)
	}
	settingInvalidate(u.buttons[lanStart])
	settingInvalidate(u.buttons[lanStop])
	if !conn {
		place(u.auto, x+w-65, y+m.step+(m.step-32)/2, 46, 32, overview)
	}
	step := m.step
	place(u.network, x+165, y+step+(step-26)/2, w-314, 240, conn)
	place(u.buttons[lanPolicy], x+w-129, y+step+(step-36)/2, 110, 36, conn)
	codeW := w - 362
	if u.running {
		codeW += 75
	}
	place(u.code, x+128, y+(step-30)/2, codeW, 30, conn && !u.revealed)
	place(u.plain, x+128, y+(step-30)/2, codeW, 30, conn && u.revealed)
	place(u.buttons[lanNew], x+w-224, y+(step-36)/2, 65, 36, conn && !u.running)
	place(u.buttons[lanCopy], x+w-150, y+(step-36)/2, 65, 36, conn)
	place(u.show, x+w-77, y+(step-30)/2, 61, 30, conn)
	if conn {
		place(u.auto, x+w-65, y+2*step+(step-32)/2, 46, 32, true)
	}
	for i, id := range []uintptr{lanStrict, lanReview, lanEco} {
		top := y + int32(3+i)*step + m.head
		if i == 2 {
			top += m.head
		}
		place(u.buttons[id], x+w-65, top+(step-32)/2, 46, 32, conn && c != nil)
		if conn && c != nil {
			setTick(u.buttons[id], []bool{c.cfg.Strict, c.cfg.Review, !c.cfg.ManualSpeed}[i])
		}
	}
	place(u.speed, x+w-181, y+6*step+2*m.head+(step-28)/2, 160, 240, conn && c != nil)
	if conn && c != nil {
		setSelection(u.speed, max(0, slices.Index([]int{0, 1, 5, 20}, c.cfg.Speed)))
	}
	for key, v := range u.details {
		if key == u.page {
			v.arrange(w, h)
		}
		place(v.h, x, y, w, h, key == u.page)
	}
	if pForm20 != nil {
		if u.page == chProfile {
			pForm20.arrange(w, h)
		}
		place(pForm20.h, x, y, w, h, u.page == chProfile && c != nil)
	}
	if v := hub20; v != nil {
		show := u.page == chReview && c != nil || u.page == chTransfers
		if show {
			v.arrange(w, h)
		}
		place(v.h, x, y, w, h, show)
	}
	settingInvalidate(u.h)
}

func (u *lanWindow) paint(dc uintptr) {
	m := u.metrics()
	x, y, w := m.x, m.y, m.w
	if m.rail != 0 {
		box(dc, rect{0, 0, m.rail, u.height}, settingsSide, settingsSide, 0)
		box(dc, rect{m.rail, 0, m.rail + 1, u.height}, settingsLine, settingsLine, 0)
		if headerIcon != 0 {
			user.NewProc("DrawIconEx").Call(dc, 25, 25, headerIcon, 29, 29, 0, 0, 3)
		}
		label(dc, rect{65, 16, m.rail, 62}, "局域网同享", boldFont, settingsText, 0)
		for i, txt := range map[int]string{3: "活动", 5: "设置"} {
			top := m.navY(i)
			label(dc, rect{25, top - 41, m.rail, top - 5}, txt, smallFont, settingsHint, 0)
		}
	} else {
		settingRule(dc, x, 45, x+w)
	}
	name := "收发浏览器"
	for _, s := range lanSections {
		if u.page == s.id {
			name = s.title
		}
	}
	if u.page == chTransfers && hub20 != nil {
		name = editText(hub20.heading)
	}
	label(dc, rect{x, y - 69, x + w - 175, y - 17}, name, desk.title, settingsText, 0)
	line := func(text, sub string, top int32) {
		mid := top + m.step/2
		if sub == "" {
			label(dc, rect{x + 22, mid - 15, x + w - 190, mid + 15}, text, font, settingsText, 0)
			return
		}
		label(dc, rect{x + 22, mid - 24, x + w - 88, mid}, text, font, settingsText, 0)
		label(dc, rect{x + 22, mid, x + w - 85, mid + 24}, sub, smallFont, settingsHint, 0x8000)
	}
	heading := func(top int32, text string) {
		label(dc, rect{x, top, x + w - 238, top + m.head}, text, boldFont, settingsText, 0)
	}
	if u.page == lanHub20 {
		settingGroup(dc, x, y, w, m.step, 2)
		state := "未启动  ·  请先设置共享码和目录"
		if len(editText(u.codeField())) == 26 {
			state = "已停止  ·  接收的照片保留在本机"
		}
		if u.waiting {
			state = "等待自动共享"
		}
		if u.running {
			state = fmt.Sprintf("运行中   ·   已发现 %d 台电脑", len(lanLivePeers()))
		}
		line("局域网同享", "    "+state, y)
		col := uintptr(settingsHint)
		if u.running {
			col = teal
		}
		box(dc, rect{x + 23, y + m.step/2 + 9, x + 30, y + m.step/2 + 16}, col, col, 4)
		auto := "登录 Windows 后自动发现同组电脑，同步新增照片。"
		if ticked(u.auto) && !lanAuto.cfg.Auto {
			auto = "启动共享后保存自动启动设置。"
		}
		if lanAuto.cfg.Auto && !autoStart {
			auto = "拾景的登录启动项已关闭，请在设置中心重新开启。"
		}
		line("登录后自动共享", auto, y+m.step)
		heading(y+2*m.step, fmt.Sprintf("我的设备   %d", len(u.devices)))
		top := m.top()
		n := min(len(u.devices)-u.offset, m.capacity)
		bottom := top + int32(n)*m.row + m.editor
		box(dc, rect{x, top, x + w, bottom}, white, settingsLine, 14)
		for i := range n {
			if i > 0 {
				settingRule(dc, x+2, top, x+w-2)
			}
			d := u.devices[u.offset+i]
			top += m.row
			if d.key == u.expanded {
				caption := "本机备注"
				if d.key == "local" {
					caption = "显示名称"
				}
				label(dc, rect{x + 76, top, x + 153, top + 32}, caption, smallFont, settingsHint, 0)
				label(dc, rect{x + 322, top + 42, x + w - 149, top + 76}, d.detail, smallFont, settingsHint, 0x8000)
				top += m.editor
			}
		}
		heading(bottom, "最近 24 小时")
		top = bottom + m.head
		settingGroup(dc, x, top, w, m.summary, 1)
		for i, txt := range []string{"↑   已发出", "↓   已收到", "ⓘ   失败"} {
			left := x + int32(i)*w/3
			if i > 0 {
				box(dc, rect{left, top + 14, left + 1, top + m.summary - 14}, settingsLine, settingsLine, 0)
			}
			label(dc, rect{left, top, left + w/3, top + m.summary}, fmt.Sprintf("%s    %d 张", txt, u.totals[i]), font, settingsText, 1)
		}
	} else if u.page == lanConnection {
		s := m.step
		settingGroup(dc, x, y, w, s, 3)
		line("共享码", "", y)
		line("本机地址", "", y+s)
		line("登录后自动共享", "登录 Windows 后使用已保存的共享码与目录。", y+2*s)
		top := y + 3*s
		heading(top, "共享权限")
		top += m.head
		if cloudCurrent20() == nil {
			label(dc, rect{x, top, x + w, top + 42}, "启动共享后，可管理设备批准、全组请求和传输速度。", font, settingsHint, 0)
			return
		}
		settingGroup(dc, x, top, w, s, 2)
		line("仅允许已批准的设备", "新电脑需要经过本机确认才能传输照片。", top)
		line("接收和发送全组操作请求", "排除与回收需各台分别确认。关闭后清空未处理的请求。", top+s)
		top += 2 * s
		heading(top, "传输设置")
		top += m.head
		settingGroup(dc, x, top, w, s, 2)
		line("自动降低传输负载", "使用电池、会议或全屏时减少资源占用。", top)
		line("传输速度上限（收发合计）", "", top+s)
	} else if cloudCurrent20() == nil && (u.page == chReview || u.page == chProfile) {
		label(dc, rect{x, y, x + w, y + 60}, "请先启动共享，连接后可管理本组的同步内容与请求。", font, settingsHint, 0)
	}
}

func (u *lanWindow) drawButton(d *drawItem) {
	id, b, dc := uintptr(d.ID), d.Bounds, d.DC
	selected := id == u.page || id == lanRecords && u.page == chTransfers
	defer func() {
		if d.State&0x210 == 0x10 {
			flowFocusRing(dc, b)
		}
	}()
	for _, s := range lanSections {
		if s.id != id {
			continue
		}
		if embeddedSettings(u.h) {
			box(dc, b, white, white, 0)
			text := s.title
			if id == chReview && u.pending > 0 {
				text += fmt.Sprintf(" (%d)", u.pending)
			}
			face, col := font, uintptr(settingsHint)
			if selected || d.State&1 != 0 {
				face, col = boldFont, settingsText
				box(dc, rect{12, b.Bottom - 3, b.Right - 12, b.Bottom}, teal, teal, 2)
			}
			label(dc, b, text, face, col, 1)
			return
		}
		box(dc, b, settingsSide, settingsSide, 0)
		face := font
		if selected || d.State&1 != 0 {
			box(dc, b, settingsActive, settingsActive, 10)
			face = boldFont
		}
		label(dc, rect{9, 0, 40, b.Bottom}, s.icon, desk.symbol, settingsText, 1)
		label(dc, rect{47, 0, b.Right - 8, b.Bottom}, s.title, face, settingsText, 0)
		if id == chReview && u.pending > 0 {
			label(dc, rect{b.Right - 48, 0, b.Right - 9, b.Bottom}, fmt.Sprint(u.pending), smallFont, settingsHint, 2)
		}
		return
	}
	box(dc, b, white, white, 0)
	switch {
	case id == lanDevices:
		if embeddedSettings(u.h) {
			label(dc, b, iqText("编辑本机名称", "Rename PC"), smallFont, settingsText, 1)
			return
		}
		box(dc, b, settingsSide, settingsSide, 0)
		label(dc, rect{6, 0, 37, b.Bottom}, "\ue7f4", desk.symbol, settingsText, 1)
		if len(u.devices) > 0 {
			label(dc, rect{44, 6, b.Right - 28, 31}, u.devices[0].title, smallFont, settingsText, 0x8000)
		}
		label(dc, rect{44, 30, b.Right - 8, 53}, "本机 · 编辑名称", smallFont, settingsHint, 0)
		label(dc, rect{b.Right - 30, 0, b.Right, b.Bottom}, "\ue70f", desk.symbol, settingsHint, 1)
	case (id == lanStart || id == lanStop) && u.page == lanHub20:
		settingSwitch(dc, 4, b.Bottom/2, id == lanStop)
	case id >= lanRows && id < lanRows+8:
		i := u.offset + int(id-lanRows)
		if i >= len(u.devices) {
			return
		}
		dev := u.devices[i]
		mid := b.Bottom / 2
		symbol := "\ue7f4"
		if dev.kind == "laptop" {
			symbol = "\ue770"
		}
		tile := rect{19, mid - 20, 59, mid + 20}
		box(dc, tile, settingsSide, settingsSide, 11)
		label(dc, tile, symbol, desk.symbol, settingsText, 1)
		label(dc, rect{74, mid - 23, b.Right - 302, mid + 1}, dev.title, font, settingsText, 0x8000)
		label(dc, rect{74, mid, b.Right - 302, mid + 23}, dev.addr, smallFont, settingsHint, 0x8000)
		label(dc, rect{b.Right - 301, 0, b.Right - 187, b.Bottom}, dev.count, smallFont, settingsHint, 0)
		state, col := dev.state, uintptr(settingsHint)
		if state == "已同步" || state == "运行中" {
			col = teal
			state = "✓  " + state
		}
		label(dc, rect{b.Right - 161, 0, b.Right - 41, b.Bottom}, state, smallFont, col, 0x8000)
		chev := "›"
		if u.expanded == dev.key {
			chev = "⌄"
		}
		label(dc, rect{b.Right - 46, 0, b.Right - 8, b.Bottom}, chev, boldFont, settingsHint, 1)
	default:
		settingAction(d, id == lanStart || id == lanRename, id == lanAdd || id == lanLog || id == lnRemove)
	}
}
