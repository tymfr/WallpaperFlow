package desktop

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unsafe"

	"photo-rotator/internal/lanshare"
)

const (
	lanConnection = 28536 + iota
	lanAdd
	lanLog
	lanAlias
	lanRename
	lanActions
	lanPrev
	lanNext
	lanStrict
	lanReview
	lanEco
	lanLimit
	lanRows
)
const (
	lanMinW = 916
	lanMinH = 605
)

type lanSection struct {
	id          uintptr
	title, icon string
}

var lanSections = []lanSection{
	{lanHub20, "共享概览", "\ue80f"}, {lanManage, "共享目录", "\ue838"}, {chProfile, "同步内容", "\ue895"},
	{lanRecords, "收发记录", "\ue8ab"}, {chReview, "待确认", "\ue715"}, {lanConnection, "连接与启动", "\ue713"},
}

type lanDeviceRow struct {
	key, title, addr, kind, count, state, detail string
}
type lanLayout struct {
	page, alias, speed, tip              uintptr
	width, height                        int32
	running, waiting                     bool
	expanded                             string
	offset, pending                      int
	devices                              []lanDeviceRow
	totals                               [3]int
	lastNote                             string
	historyAt, nextPoll, syncNoticeUntil time.Time
	historical                           map[string]lanComputer
	details                              map[uintptr]*lanDetailsWindow
}

func boolWord(b bool) uintptr {
	if b {
		return 1
	}
	return 0
}
func lanPanel(class string) (uintptr, error) {
	return createWindow(0x10000, class, "", wsChild|0x02000000, 0, 0, 10, 10, lanForm.h, 0)
}
func (u *lanWindow) buildShell(w, h int32) {
	u.width, u.height = w, h
	u.details = map[uintptr]*lanDetailsWindow{}
	add := func(id uintptr, name string) {
		u.buttons[id] = formControl(u.h, "BUTTON", name, 0x1000b, 0, 0, 1, 1, id)
	}
	for _, s := range lanSections {
		add(s.id, s.title)
	}
	for _, a := range []struct {
		id   uintptr
		name string
	}{
		{lanStart, "启动共享"}, {lanStop, "停止共享"}, {lanNow, "立即同步"}, {lanPolicy, "联网权限"}, {lanCopy, "复制"}, {lanNew, "生成"},
		{lanAdd, "＋ 添加设备"}, {lanLog, "查看记录  ›"}, {lanDevices, "编辑本机名称"}, {lanRename, "保存"}, {lanActions, "更多操作  ⌄"},
		{lnHistory, "收发记录"}, {lnRemove, "清除备注"}, {lanPrev, "‹"}, {lanNext, "›"},
	} {
		add(a.id, a.name)
	}
	for i, name := range []string{"仅允许已批准的设备", "接收和发送全组操作请求", "自动降低传输负载"} {
		id := lanStrict + uintptr(i)
		u.buttons[id] = settingCheck(u.h, id, name, 0, 0, 46, 32)
	}
	for i := range 8 {
		add(lanRows+uintptr(i), "")
	}
	u.alias = formControl(u.h, "EDIT", "", 0x810080, 0, 0, 1, 1, lanAlias)
	send(u.alias, 0xc5, lanshare.MaxName*2, 0)
	u.speed = formCombo(u.h, 0, 0, 160, []string{"不限速", "1 MiB/s", "5 MiB/s", "20 MiB/s"}, lanLimit)
	u.tip = formControl(u.h, "STATIC", "", 0x4080, 0, 0, 1, 1, 0)
	send(u.tip, 0x30, smallFont, 0)
}
func (u *lanWindow) refreshDevices() {
	if u.h == 0 {
		return
	}
	j := lanHistory()
	prefs := j.names.Load()
	now := time.Now()
	totals := u.totals
	if !now.Before(u.historyAt) {
		rows := j.snapshot(now)
		u.historical = prefs.computers(rows, nil, false)
		totals = [3]int{}
		for _, r := range rows {
			if vaultHidden(r.Path) || sensitivePending(r.Digest) {
				continue
			}
			switch {
			case r.Failed:
				totals[2]++
			case r.Received:
				totals[1]++
			default:
				totals[0]++
			}
		}
		u.historyAt = now.Add(5 * time.Second)
	}
	live := lanLivePeers()
	m := prefs.computers(nil, live, true)
	for key, d := range u.historical {
		if old := m[key]; !old.online {
			d.alias = prefs.Aliases[key]
			m[key] = d
		}
	}
	me := lanDeviceRow{key: "local", title: prefs.broadcastName(), kind: localKind20(), state: "未共享", addr: "本机"}
	if i := selected(u.network); i < len(u.bindings) {
		me.addr = u.bindings[i].Prefix.Addr().String()
	}
	if sharing != nil {
		me.state = "运行中"
		me.addr = sharing.network.Prefix.Addr().String()
	}
	c := cloudCurrent20()
	pending := 0
	var stats []lanshare.DeviceStats
	if c != nil {
		pending = len(c.cfg.Pending)
		if c.files != nil {
			me.count = fmt.Sprintf("%d 张", len(c.files))
		}
		stats = sharing.session.Stats()
		for id, s := range c.cfg.Seen {
			if !m[id].online {
				m[id] = prefs.computer(id, s.Address, s.Name, false)
			}
		}
	}
	list := []lanDeviceRow{me}
	for _, key := range lanComputerKeys(m) {
		d := m[key]
		r := lanDeviceRow{key: key, title: d.title(), addr: d.addr, state: "离线"}
		if d.name != "" && d.alias != "" && d.alias != d.name {
			r.addr = d.name + "  ·  " + d.addr
		}
		if c != nil {
			if s, ok := c.cfg.Seen[key]; ok {
				r.kind = s.Kind
				r.count = fmt.Sprintf("%d 张", s.Count)
				r.detail = "上次连接  " + s.At.Format("01-02 15:04")
			}
			if d.online {
				r.state = "核对中"
				for _, s := range stats {
					if s.Device != d.id || s.Address != d.addr {
						continue
					}
					r.count = fmt.Sprintf("%d 张", s.Count)
					r.detail = fmt.Sprintf("本机缺 %d 张   ·   对方缺 %d 张   ·   %s/s", s.Missing, len(s.Offer), lanAmount(s.Rate))
					switch {
					case s.Error != "":
						r.state = "连接异常"
						r.detail = s.Error
					case s.Failed > 0:
						r.state = fmt.Sprintf("失败 %d 张", s.Failed)
					case s.Missing > 0:
						r.state = fmt.Sprintf("待收 %d 张", s.Missing)
					case len(s.Offer) > 0:
						r.state = "待对方接收"
					case !s.At.IsZero():
						r.state = "已同步"
					}
				}
				if !sharing.disk.AllowDevice(d.id) {
					r.state = "待授权"
				}
			}
			if c.cfg.Access[key] < 0 {
				r.state = "已暂停"
			}
		}
		list = append(list, r)
	}
	if pending != u.pending && u.page == chReview && hub20 != nil && len(hub20.chosen) == 0 {
		hub20.refresh(true)
	}
	if !slices.Equal(list, u.devices) || u.totals != totals || pending != u.pending {
		u.devices, u.totals, u.pending = list, totals, pending
		if !slices.ContainsFunc(list, func(d lanDeviceRow) bool { return d.key == u.expanded }) {
			u.expanded = ""
		}
		u.layout()
	}
}
func (u *lanWindow) notice() {
	s := u.warning
	if s == "" && u.page == lanHub20 && sharing != nil && time.Now().Before(u.syncNoticeUntil) {
		s = "已安排同步，正在核对图库。"
	}
	if s == "" && u.page == lanHub20 {
		s = u.message
		if sharing != nil {
			s, _ = sharing.note.Load().(string)
			if sharing.disk != nil {
				if e, _ := sharing.disk.estimate.Load().(string); strings.Contains(e, "暂停") || strings.Contains(e, "不可用") || strings.Contains(e, "离线") {
					s = e
				}
			}
			if lanHistory().failed.Load() {
				s = "收发记录暂时无法保存，请检查本机数据目录"
			}
		} else if u.waiting {
			s = lanAuto.waiting
		}
	}
	if s == "" && u.page == lanConnection {
		s = "第一台电脑生成共享码，其他电脑填写同一个码。请只与可信设备共享。"
	}
	if s == "" && u.page == chProfile {
		s = "只同步两台电脑都开启的资料。目录、轮换时间和屏幕布局各自保留。"
	}
	if s != u.lastNote {
		cloudSet20(u.tip, s)
		u.lastNote = s
	}
}
func (u *lanWindow) navigate(page uintptr) {
	if u.h == 0 || privateMode() || vaultLocked() {
		return
	}
	u.warning = ""
	if u.page == page && page == lanHub20 && hub20 != nil {
		u.layout()
		u.notice()
		return
	}
	if page != lanConnection {
		u.reveal(false)
	}
	var err error
	switch page {
	case lanManage, lanRecords:
		err = openLANDetails(page)
	case chProfile:
		if c := cloudCurrent20(); c != nil {
			personalOpen20(u.h, c.group)
		}
	case lanHub20, chReview, chTransfers:
		if err = u.ensureHub(); err == nil {
			tab := page
			if tab == lanHub20 {
				tab = chDevices
			}
			hub20.command(tab, 0)
		}
	}
	if err != nil {
		u.warning = err.Error()
		page = lanHub20
	}
	u.page = page
	u.layout()
	u.notice()
}
func (u *lanWindow) editDevice(key string) {
	if u.page != lanHub20 {
		u.navigate(lanHub20)
	}
	if u.expanded == key {
		u.expanded = ""
	} else {
		u.expanded = key
		n := lanHistory().names.Load()
		value := n.Aliases[key]
		if key == "local" {
			value = n.Local
		}
		setText(u.alias, value)
	}
	u.layout()
}
func (u *lanWindow) deviceCommand(id uintptr) {
	key := u.expanded
	switch id {
	case lanDevices:
		u.editDevice("local")
	case lanPrev, lanNext:
		// Advance past the visible rows before collapsing the inline editor.
		n := u.metrics().capacity
		u.expanded = ""
		if id == lanNext {
			u.offset += n
		} else {
			u.offset = max(0, u.offset-u.metrics().capacity)
		}
		u.layout()
	case lanRename, lnRemove:
		if key == "" {
			return
		}
		value := editText(u.alias)
		if key == "local" {
			key = ""
		}
		if id == lnRemove {
			value = ""
		}
		if e := lanHistory().saveName(key, value); e != nil {
			u.warning = e.Error()
			return
		}
		u.historyAt = time.Time{}
		u.expanded = ""
		u.warning = "已保存。备注只在本机显示。"
		if key == "" {
			u.warning = "已更新本机显示名。同组设备下次连接时可见。"
		}
		u.refreshDevices()
		u.layout()
	case lnHistory:
		u.navigate(lanRecords)
		if ld != nil && ld.kind == lanRecords {
			setSelection(ld.combo, max(0, slices.Index(ld.peers, key)))
			setText(ld.query, "")
			setSelection(ld.filter, 0)
			ld.page = 0
			ld.showRecords()
		}
	case lanActions:
		if e := u.ensureHub(); e != nil {
			u.warning = e.Error()
			return
		}
		v := hub20
		v.switchTo(chDevices)
		v.selected = key
		c := cloudCurrent20()
		if c == nil {
			u.warning = "请先启动共享"
			return
		}
		choices := []string{"查看本机缺少的照片", "查看对方缺少的照片", "允许这台电脑", "暂停同步", "重试失败项", "连接诊断"}
		actions := []int{1, 2, 3, 4, 5, 7}
		if key == "local" {
			choices = []string{"共享目录", "当前壁纸处理"}
			actions = []int{-1, 8}
		}
		idx := v.popupAt(u.buttons[lanActions], choices)
		if idx == 0 || cloudCurrent20() != c || u.expanded != key {
			return
		}
		if actions[idx-1] == -1 {
			u.navigate(lanManage)
			return
		}
		if err := v.deviceAction(c, actions[idx-1]); err != nil {
			u.warning = err.Error()
		} else if hub20 == v && v.tab == chDevices {
			u.warning = editText(v.notice)
		}
	}
}
func (u *lanWindow) shellMessage(msg uint32, w, l uintptr) (bool, uintptr) {
	switch msg {
	case 0x24:
		settingMinimum(l, lanMinW, lanMinH, settingsFrame)
	case wmSize:
		if w != 1 {
			u.width, u.height = int32(l&65535), int32(l>>16)
			u.layout()
		}
	case wmPaint:
		settingPaint(u.h, u.paint)
	case 0x14:
		return true, 1
	case 0x2b:
		d := *(**drawItem)(unsafe.Pointer(&l))
		if d != nil {
			u.drawButton(d)
			return true, 1
		}
	case wmCommand:
		if privateMode() || vaultLocked() {
			return true, 0
		}
		id, evt := w&65535, w>>16
		if evt == 1 && id == lanLimit {
			u.option(4 + selected(u.speed))
			return true, 0
		}
		if evt != 0 {
			return false, 0
		}
		u.warning = ""
		switch {
		case id >= lanRows && id < lanRows+8:
			i := u.offset + int(id-lanRows)
			if i < len(u.devices) {
				u.editDevice(u.devices[i].key)
			}
		case id == lanAdd:
			u.navigate(lanConnection)
		case id == lanLog:
			u.navigate(lanRecords)
		case id >= lanStrict && id <= lanEco:
			u.option(int(id-lanStrict) + 1)
		case id == lanDevices || id == lanRename || id == lnRemove || id == lnHistory || id == lanActions || id == lanPrev || id == lanNext:
			u.deviceCommand(id)
		default:
			return false, 0
		}
		if u.h != 0 {
			lanRefresh()
		}
	default:
		return false, 0
	}
	return true, 0
}
func (u *lanWindow) option(id int) {
	if c := cloudCurrent20(); c != nil {
		if err := applyLANOption(u.h, c, id); err != nil {
			u.warning = err.Error()
		}
	}
	if u.h != 0 {
		u.layout()
		u.notice()
	}
}
