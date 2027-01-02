package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"
)

const (
	ldList = 28600 + iota
	ldAll
	ldNone
	ldDestination
	ldSave
	ldPeer
	ldDirection
	ldSearch
	ldPrev
	ldNext
	ldRefresh
	ldBrowse20
)
const ldClass = "WallpaperFlowLANDetails"
const lanPage = 12

type lanDetailsWindow struct {
	hint                                                              uintptr
	width, height                                                     int32
	h, kind, list, summary, details, combo, filter, query, back, next uintptr
	roots, choices, peers                                             []string
	destination                                                       string
	job                                                               *lanJob
	rows                                                              []lanRecord
	page                                                              int
	refresh                                                           time.Time
	lastLines, lastPeers                                              []string
}

var ldRegistered bool
var ld *lanDetailsWindow

func closeLANDetails() {
	if ld != nil {
		user.NewProc("DestroyWindow").Call(ld.h)
	}
}
func openLANDetails(kind uintptr) error {
	if privateMode() || vaultLocked() || lanForm.h == 0 {
		return errOffline
	}
	if prior := lanForm.details[kind]; prior != nil {
		ld = prior
		if kind == lanRecords {
			ld.showRecords()
			return nil
		}
		if ld.job == sharing && slices.Equal(ld.roots, current.Directories) {
			return nil
		}
		closeLANDetails()
	}
	if !ldRegistered {
		if e := register(ldClass, lanDetailsProc, whiteBrush); e != nil {
			return e
		}
		ldRegistered = true
	}
	h, e := lanPanel(ldClass)
	if e != nil {
		return e
	}
	v := &lanDetailsWindow{h: h, kind: kind, job: sharing}
	ld = v
	lanForm.details[kind] = v
	label := func(text string, x, y, w int32) uintptr {
		return formControl(h, "STATIC", text, 0x4080, x, y, w, 26, 0)
	}
	btn := func(id uintptr, text string, x, y, w int32) uintptr {
		return formControl(h, "BUTTON", text, 0x1000b, x, y, w, 35, id)
	}
	v.hint = label("", 0, 0, 1)
	send(v.hint, 0x30, smallFont, 0)
	if kind == lanManage {
		v.roots = slices.Clone(current.Directories)
		v.destination = lanForm.selection.destination()
		btn(ldAll, "全选", 535, 12, 84)
		btn(ldNone, "清空", 630, 12, 86)
		setText(v.hint, "开启的目录会共享所有子目录中的原图，可能包含 GPS 位置。")
		v.list = formControl(h, "LISTBOX", "", 0x310159, 0, 0, 1, 1, ldList)
		send(v.list, 0x1a0, 0, 66)
		lines := make([]string, len(v.roots))
		var counts map[string]int
		if sharing != nil && sharing.disk != nil {
			counts, _ = sharing.disk.counts.Load().(map[string]int)
		}
		for i, p := range v.roots {
			lines[i] = p
			if n, ok := counts[catKey(p)]; ok {
				lines[i] = fmt.Sprintf("%d 张    %s", n, p)
			}
			if !lanAvailable(p) {
				lines[i] = "暂不可用    " + p
			}
		}
		v.lastLines = lines
		jobListSet(v.list, lines, -1)
		for i, p := range v.roots {
			if pathIndex(lanForm.selection.Dirs, p) >= 0 {
				send(v.list, 0x185, 1, uintptr(i))
			}
		}
		v.summary = label("", 22, 279, 692)

		v.combo = formCombo(h, 121, 317, 595, []string{}, ldDestination)
		v.details = label("", 22, 359, 693)

		btn(2, "取消", 424, 453, 120)
		btn(ldSave, "保存并应用", 556, 453, 160)
		v.pickRoots()
	} else {
		setText(v.hint, "仅保留最近 24 小时的记录，照片不会随记录删除。双击文件查看原图。")
		v.combo = formCombo(h, 22, 59, 255, []string{"全部电脑"}, ldPeer)
		v.filter = formCombo(h, 287, 59, 142, []string{"全部方向", "我发出的", "我收到的", "对方已保存", "未确认", "失败"}, ldDirection)
		v.query = formControl(h, "EDIT", "", 0x810080, 439, 57, 176, 31, ldSearch)
		send(v.query, 0xc5, 100, 0)
		btn(ldRefresh, "查询", 625, 55, 91)
		v.summary = label("", 22, 101, 695)
		v.list = formControl(h, "LISTBOX", "", 0x310151, 0, 0, 1, 1, ldList)
		send(v.list, 0x1a0, 0, 32)
		v.details = formControl(h, "EDIT", "", 0x10880, 22, 382, 694, 28, 0)

		btn(ldBrowse20, "图片浏览", 155, 453, 132)
		v.back = btn(ldPrev, "上一页", 301, 453, 112)
		v.next = btn(ldNext, "下一页", 425, 453, 112)

		v.showRecords()
	}

	return nil
}
func (v *lanDetailsWindow) arrange(w, h int32) {
	v.width, v.height = w, h
	move := func(id uintptr, x, y, width int32) { settingMove(settingID(v.h, id), x, y, width, 36) }
	if v.kind == lanManage {
		settingMove(v.hint, 0, 6, w-196, 26)
		move(ldAll, w-184, 0, 84)
		move(ldNone, w-90, 0, 90)
		settingMove(v.list, 6, 53, w-12, h-273)
		settingMove(v.summary, 0, h-211, w, 28)
		settingMove(v.combo, w/2-30, h-157, w/2+7, 240)
		settingMove(v.details, 20, h-114, w-40, 26)
		move(2, w-239, h-37, 95)
		move(ldSave, w-133, h-37, 133)
	} else {
		settingMove(v.combo, 0, 5, w/3, 245)
		settingMove(v.filter, w/3+12, 5, 140, 245)
		settingMove(v.query, w/3+165, 4, w-w/3-265, 29)
		move(ldRefresh, w-90, 0, 90)
		settingMove(v.summary, 0, 44, w, 24)
		settingMove(v.list, 6, 109, w-12, h-216)
		send(v.list, 0x1a0, 0, uintptr(min(60, (h-216)/lanPage)))
		settingMove(v.details, 0, h-97, w, 25)
		settingMove(v.hint, 0, h-68, w, 24)
		move(ldBrowse20, 0, h-36, 125)
		move(ldPrev, w-218, h-36, 103)
		move(ldNext, w-104, h-36, 104)
	}
	settingInvalidate(v.h)
	settingInvalidate(v.list)
}
func (v *lanDetailsWindow) paint(dc uintptr) {
	w, h := v.width, v.height
	if v.kind == lanManage {
		box(dc, rect{0, 52, w, h - 219}, white, settingsLine, 9)
		settingGroup(dc, 0, h-174, w, 98, 1)
		label(dc, rect{20, h - 164, w/2 - 40, h - 122}, "接收位置", boldFont, settingsText, 0)
		label(dc, rect{0, h - 44, w - 248, h - 4}, "只补齐缺少的照片。更换位置不会移动旧照片。", smallFont, settingsHint, 0x8000)
	} else {
		box(dc, rect{0, 73, w, h - 106}, settingsSide, settingsLine, 10)
		v.columns(dc, rect{0, 74, w, 108}, []string{"时间", "本机文件名", "设备", "方向", "大小", "状态"}, settingsHint)
	}
}
func (v *lanDetailsWindow) columns(dc uintptr, b rect, values []string, col uintptr) {
	edges := []int32{12, 134, b.Right * 44 / 100, b.Right * 60 / 100, b.Right * 70 / 100, b.Right - 103, b.Right}
	for i, s := range values {
		label(dc, rect{edges[i], b.Top, edges[i+1] - 6, b.Bottom}, s, smallFont, col, 0x8000)
	}
}
func (v *lanDetailsWindow) drawRow(d *drawItem) {
	dc, b := d.DC, d.Bounds
	i := int(d.Index)
	on := d.State&1 != 0
	fill := uintptr(white)
	if on && v.kind == lanRecords {
		fill = settingsSide
	}
	box(dc, b, fill, fill, 0)
	settingRule(dc, b.Left, b.Bottom-1, b.Right)
	if v.kind == lanManage && i < len(v.roots) {
		path := v.roots[i]
		label(dc, rect{12, b.Top, 56, b.Bottom}, "", desk.symbol, settingsHint, 1)
		label(dc, rect{65, b.Top + 7, b.Right - 85, b.Top + 33}, filepath.Base(path), font, settingsText, 0x8000)
		label(dc, rect{65, b.Top + 32, b.Right - 85, b.Bottom - 4}, v.lastLines[i], smallFont, settingsHint, 0x8000)
		settingSwitch(dc, b.Right-63, (b.Top+b.Bottom)/2, on)
	} else if v.kind == lanRecords && i+v.page*lanPage < len(v.rows) {
		row := v.rows[i+v.page*lanPage]
		peer := lanHistory().names.Load().computer(row.Device, row.Address, row.Name, false)
		v.columns(dc, b, []string{row.At.Local().Format("01-02 15:04:05"), row.name(), peer.title(), map[bool]string{true: "↓ 收到", false: "↑ 发出"}[row.Received || row.Failed], lanAmount(row.Size), row.state()}, settingsText)
	} else if i == 0 {
		label(dc, b, "最近 24 小时没有符合条件的记录", smallFont, settingsHint, 1)
	}
	if d.State&0x210 == 0x10 {
		flowFocusRing(dc, b)
	}
}
func (v *lanDetailsWindow) pickRoots() {
	v.choices = nil
	for i, p := range v.roots {
		if send(v.list, 0x187, uintptr(i), 0) == 1 {
			v.choices = append(v.choices, p)
		}
	}
	idx := pathIndex(v.choices, v.destination)
	if idx < 0 {
		v.destination = ""
	}
	setRawChoices(v.combo, append([]string{"请选择一个已选目录"}, v.choices...))
	setSelection(v.combo, idx+1)
	setText(v.summary, fmt.Sprintf("已选择 %d / %d 个目录 · 只接收缺少的照片，每张只存一份", len(v.choices), len(v.roots)))
	v.describe()
}
func (v *lanDetailsWindow) describe() {
	v.destination = ""
	n := selected(v.combo) - 1
	if n < 0 || n >= len(v.choices) {
		setText(v.details, "请先选中共享目录，再指定接收位置。")
		return
	}
	v.destination = v.choices[n]
	info := "暂不可用"
	if free, ok := lanFree(v.destination); ok {
		info = "可用 " + lanAmount(free)
	}
	setText(v.details, info+"  ·  "+filepath.Join(v.destination, "局域网同享"))
}
func (v *lanDetailsWindow) apply() error {
	if len(v.choices) == 0 || pathIndex(v.choices, v.destination) < 0 {
		return errors.New("请选择共享目录和接收位置")
	}
	if !slices.Equal(v.roots, current.Directories) || v.job != sharing {
		return errors.New("共享状态或绑定目录已变化，请重新打开")
	}
	cfg := lanAuto.cfg
	cfg.Dirs = slices.Clone(v.choices)
	cfg.Receive = v.destination
	if e := cfg.validateRoots(); e != nil {
		return e
	}
	if !lanAvailable(cfg.Receive) && cfg.Receive != lanForm.selection.destination() {
		return errors.New("请选择可用的接收目录")
	}
	msg := "确认共享以下目录及子目录中的原图？照片可能包含 GPS。\n\n" + strings.Join(cfg.Dirs, "\n") + "\n\n接收位置：" + filepath.Join(cfg.Receive, "局域网同享")
	if sharing == nil && !cfg.Auto {
		msg += "\n\n请在「连接与启动」确认共享码并启动共享。"
	}
	if !albumConfirm(lanForm.h, msg) {
		return nil
	}
	if v != ld || privateMode() || vaultLocked() || sharing != v.job || !slices.Equal(v.roots, current.Directories) {
		return errOffline
	}
	if sharing != nil {
		p := sharing.network.Prefix
		lanAuto.paused = true
		stopLAN("正在应用共享目录")
		if e := startLAN(cfg, p, true); e != nil {
			lanAuto.paused = true
			v.job = nil
			return fmt.Errorf("未应用，已暂停共享。%w", e)
		}
	} else {
		// Never persist an unconfirmed new code or enable background access from this dialog.
		var saved lanConfig
		if e := readJSON(lanSettings, &saved); e != nil {
			return e
		}
		saved.Dirs, saved.Receive = cfg.Dirs, cfg.Receive
		if !cfg.Auto {
			saved.Auto = false
		}
		if err := atomicJSON(dataPath(lanSettings), saved); err != nil {
			return err
		}
		lanAuto.cfg.Dirs, lanAuto.cfg.Receive = cfg.Dirs, cfg.Receive
	}
	lanForm.selection = lanConfig{Dirs: cfg.Dirs, Receive: cfg.Receive}

	lanForm.warning = ""
	lanRefresh()
	closeLANDetails()
	lanForm.navigate(lanHub20)
	return nil
}
func (r lanRecord) peer() string {
	if r.Device != "" {
		return r.Device
	}
	return r.Address
}
func (r lanRecord) state() string {
	if r.Failed {
		return "接收失败"
	}
	if r.Received {
		return "我已收到"
	}
	if r.Confirmed {
		return "对方已保存"
	}
	return "已发·未确认"
}
func (r lanRecord) name() string {
	if r.Path != "" {
		return filepath.Base(r.Path)
	}
	return r.Digest
}
func (r lanRecord) matches(peer string, filter int, word string) bool {
	if peer != "" && peer != r.peer() {
		return false
	}
	if filter == 5 && !r.Failed || r.Failed && filter != 0 && filter != 5 {
		return false
	}
	if filter == 1 && r.Received || filter == 2 && !r.Received || filter == 3 && !r.Confirmed || filter == 4 && (r.Received || r.Confirmed) {
		return false
	}
	return word == "" || strings.Contains(strings.ToLower(r.name()+" "+r.Digest), word)
}
func (v *lanDetailsWindow) showRecords() {
	now := time.Now()
	v.refresh = now.Add(5 * time.Second)
	peer := ""
	if i := selected(v.combo); i < len(v.peers) {
		peer = v.peers[i]
	}
	filter := selected(v.filter)
	word := strings.ToLower(editText(v.query))
	rows := lanHistory().snapshot(now)
	v.rows = nil
	devices := lanHistory().names.Load().computers(rows, lanLivePeers(), true)
	tx, rx, ack, failed := 0, 0, 0, 0
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if vaultHidden(r.Path) || sensitivePending(r.Digest) {
			continue
		}
		match := word
		if word != "" && strings.Contains(strings.ToLower(devices[r.peer()].label()+" "+r.Address+" "+r.Name), word) {
			match = ""
		}
		if !r.matches(peer, filter, match) {
			continue
		}
		v.rows = append(v.rows, r)
		if r.Failed {
			failed++
		} else if r.Received {
			rx++
		} else {
			tx++
			if r.Confirmed {
				ack++
			}
		}
	}
	keys := lanComputerKeys(devices)
	if peer != "" && !slices.Contains(keys, peer) {
		peer = ""
		v.peers = nil
		setSelection(v.combo, 0)
		v.showRecords()
		return
	}
	labels := []string{"全部电脑"}
	for _, k := range keys {
		labels = append(labels, devices[k].label())
	}
	v.peers = append([]string{""}, keys...)
	if !slices.Equal(v.lastPeers, labels) && send(v.combo, 0x157, 0, 0) == 0 {
		v.lastPeers = labels
		setRawChoices(v.combo, labels)
		setSelection(v.combo, slices.Index(v.peers, peer))
	}
	pages := max(1, (len(v.rows)+lanPage-1)/lanPage)
	v.page = min(max(v.page, 0), pages-1)
	setText(v.summary, fmt.Sprintf("当前结果   发出 %d 张 · 对方已保存 %d 张 · 未确认 %d 张 · 收到 %d 张 · 失败 %d     %d / %d 页", tx, ack, tx-ack, rx, failed, v.page+1, pages))
	lines := []string{}
	for _, r := range v.rows[v.page*lanPage : min(len(v.rows), (v.page+1)*lanPage)] {
		lines = append(lines, fmt.Sprintf("%s    %-15s    %s    %s    %s", r.At.Local().Format("02日 15:04:05"), devices[r.peer()].title(), r.state(), lanAmount(r.Size), r.name()))
	}
	if len(lines) == 0 {
		lines = []string{"最近 24 小时没有符合条件的文件记录"}
	}
	index := int(int32(send(v.list, 0x188, 0, 0)))
	if !slices.Equal(lines, v.lastLines) {
		v.lastLines = lines
		jobListSet(v.list, lines, max(0, min(index, len(lines)-1)))
	}
	v.fileInfo()
	for h, on := range map[uintptr]bool{v.back: v.page > 0, v.next: v.page+1 < pages} {
		var b uintptr
		if on {
			b = 1
		}
		user.NewProc("EnableWindow").Call(h, b)
	}
}
func (v *lanDetailsWindow) fileInfo() {
	n := int(int32(send(v.list, 0x188, 0, 0)))
	if n < 0 || v.page*lanPage+n >= len(v.rows) {
		setText(v.details, "")
		return
	}
	row := v.rows[v.page*lanPage+n]
	setText(v.details, fmt.Sprintf("%s · %s · %s · 摘要 %.12s · %s", row.At.Local().Format(time.DateTime), row.Address, row.state(), row.Digest, row.Path))
}
func refreshLANDetails() {
	if lanForm.page == lanRecords && ld != nil && ld.kind == lanRecords && !vaultLocked() && !privateMode() && time.Now().After(ld.refresh) && send(ld.combo, 0x157, 0, 0) == 0 {
		ld.showRecords()
	}
}
func lanDetailsProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		d := *(**drawItem)(unsafe.Pointer(&l))
		if d != nil && d.ID == ldList && ld != nil && ld.h == h {
			ld.drawRow(d)
			return 1
		}
		return settingButton(l, ldSave)
	case wmPaint:
		if ld != nil && ld.h == h {
			settingPaint(h, ld.paint)
		}
	case wmDestroy:
		for k, v := range lanForm.details {
			if v.h == h {
				delete(lanForm.details, k)
			}
		}
		if ld != nil && ld.h == h {
			ld = nil
		}
	case wmCommand:
		v := ld
		if v == nil || h != v.h || privateMode() || vaultLocked() {
			return 0
		}
		id, event := w&0xffff, w>>16
		if event == 2 && id == ldList && v.kind == lanRecords {
			n := int(int32(send(v.list, 0x188, 0, 0)))
			if n >= 0 && v.page*lanPage+n < len(v.rows) {
				r := v.rows[v.page*lanPage+n]
				if !privacyLocalPath(r.Path) || !photoFile(r.Path) || vaultHidden(r.Path) || sensitivePending(r.Digest) || time.Since(r.At) >= lanRetention {
					setText(v.details, "这张图片当前不可用")
				} else if info, err := os.Stat(r.Path); err != nil || !info.Mode().IsRegular() {
					setText(v.details, "本机文件已移动或删除")
				} else if err := openPhotoStudio(r.Path, 0); err != nil {
					setText(v.details, err.Error())
				}
			}
		} else if event == 1 {
			switch id {
			case ldList:
				if v.kind == lanManage {
					v.pickRoots()
				} else {
					v.fileInfo()
				}
			case ldDestination:
				v.describe()
			case ldPeer, ldDirection:
				v.page = 0
				v.showRecords()
			}
		} else if event == 0 {
			switch id {
			case ldBrowse20:
				peer := ""
				if i := selected(v.combo); i >= 0 && i < len(v.peers) {
					peer = v.peers[i]
				}
				lanForm.navigate(chTransfers)
				if hub20 != nil {
					hub20.showTransfers(peer, selected(v.filter), strings.ToLower(editText(v.query)))
				}
			case lanDevices:
				lanForm.navigate(lanHub20)
			case 2:
				closeLANDetails()
				lanForm.navigate(lanHub20)
			case ldAll, ldNone:
				var on uintptr
				if id == ldAll {
					on = 1
				}
				send(v.list, 0x185, on, ^uintptr(0))
				v.pickRoots()
			case ldSave:
				if e := v.apply(); e != nil && ld == v {
					setText(v.details, e.Error())
				}
			case ldPrev, ldNext, ldRefresh:
				if id == ldNext {
					v.page++
				} else if id == ldPrev {
					v.page--
				} else {
					v.page = 0
				}
				v.showRecords()
			}
		}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
