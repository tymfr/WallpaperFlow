package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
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
	editor                                                            *lanNameEditor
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

func (u *lanWindow) updateFolders() {
	var names []string
	for _, p := range u.selection.Dirs {
		names = append(names, filepath.Base(p))
	}
	if len(names) == 0 {
		setText(u.folder, "请先到设置中心绑定壁纸目录")
		setText(u.destination, "")
		return
	}
	setText(u.folder, fmt.Sprintf("已选 %d / %d 个 · %s", len(names), len(current.Directories), strings.Join(names, "、")))
	setText(u.destination, "新图存入  "+filepath.Join(u.selection.destination(), "局域网同享"))
}
func closeLANDetails() {
	if ld != nil {
		user.NewProc("DestroyWindow").Call(ld.h)
	}
}
func openLANDetails(kind uintptr) error {
	if privateMode() || vaultLocked() || lanForm.h == 0 {
		return errOffline
	}
	if ld != nil {
		if ld.kind == kind || ld.kind == lanManage || ld.kind == lanDevices {
			displayForm(ld.h)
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
	title := "管理共享目录"
	if kind == lanRecords {
		title = "收发记录 · 最近 24 小时"
	} else if kind == lanDevices {
		title = "电脑与备注"
	}
	h, e := createCentered(0, ldClass, "拾景 · "+title, 740, 508, 0x02c80000, lanForm.h)
	if e != nil {
		return e
	}
	v := &lanDetailsWindow{h: h, kind: kind, job: sharing}
	ld = v
	label := func(text string, x, y, w int32) uintptr {
		return formControl(h, "STATIC", text, 0x4080, x, y, w, 26, 0)
	}
	btn := func(id uintptr, text string, x, y, w int32) uintptr {
		return formControl(h, "BUTTON", text, 0x1000b, x, y, w, 35, id)
	}
	send(label(title, 22, 16, 342), 0x30, boldFont, 1)
	if kind == lanDevices {
		v.buildNames()
	} else if kind == lanManage {
		v.roots = slices.Clone(current.Directories)
		v.destination = lanForm.selection.destination()
		btn(ldAll, "全选", 535, 12, 84)
		btn(ldNone, "清空", 630, 12, 86)
		label("点击目录切换选中状态 · 包含子目录和原图位置，请只选择愿意共享的目录。", 22, 55, 695)
		v.list = formControl(h, "LISTBOX", "", 0x810109|0x300000, 22, 84, 694, 188, ldList)
		send(v.list, 0x194, 1500, 0)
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
		jobListSet(v.list, lines, -1)
		for i, p := range v.roots {
			if pathIndex(lanForm.selection.Dirs, p) >= 0 {
				send(v.list, 0x185, 1, uintptr(i))
			}
		}
		v.summary = label("", 22, 279, 692)
		label("接收位置", 22, 321, 98)
		v.combo = formCombo(h, 121, 317, 595, []string{}, ldDestination)
		v.details = label("", 22, 359, 693)
		label("更换位置只影响新图。取消共享不会删除照片。以后新绑定的目录默认不共享。", 22, 401, 697)
		btn(2, "取消", 424, 453, 120)
		btn(ldSave, "保存并应用", 556, 453, 160)
		v.pickRoots()
	} else {
		label("仅保存在本机 · 到期自动清理记录，保留照片", 379, 17, 342)
		v.combo = formCombo(h, 22, 59, 255, []string{"全部电脑"}, ldPeer)
		v.filter = formCombo(h, 287, 59, 142, []string{"全部方向", "我发出的", "我收到的", "对方已保存", "未确认", "失败"}, ldDirection)
		v.query = formControl(h, "EDIT", "", 0x810080, 439, 57, 176, 31, ldSearch)
		send(v.query, 0xc5, 100, 0)
		btn(ldRefresh, "查询", 625, 55, 91)
		v.summary = label("", 22, 101, 695)
		label("时间               电脑                    状态                     大小                本机文件名", 22, 133, 695)
		v.list = formControl(h, "LISTBOX", "", 0x810101|0x300000, 22, 159, 694, 217, ldList)
		send(v.list, 0x194, 2600, 0)
		send(v.list, 0x30, smallFont, 1)
		v.details = formControl(h, "EDIT", "", 0x810880, 22, 382, 694, 28, 0)
		label("可搜电脑名、备注、文件名或摘要 · 双击查看本机图片", 22, 414, 695)
		btn(lanDevices, "电脑与备注", 22, 453, 127)
		btn(ldBrowse20, "图片浏览", 155, 453, 132)
		v.back = btn(ldPrev, "上一页", 301, 453, 112)
		v.next = btn(ldNext, "下一页", 425, 453, 112)
		btn(2, "关闭", 556, 453, 160)
		v.showRecords()
	}
	displayForm(h)
	return nil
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
		msg += "\n\n请在主窗口点击「启动共享」确认共享码。"
	}
	if !albumConfirm(v.h, msg) {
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
	lanForm.updateFolders()
	lanForm.warning = ""
	lanRefresh()
	closeLANDetails()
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
	if ld != nil && ld.kind == lanDevices && !vaultLocked() && !privateMode() && time.Now().After(ld.refresh) {
		ld.refreshNames()
	}
	if ld != nil && ld.kind == lanRecords && !vaultLocked() && !privateMode() && time.Now().After(ld.refresh) && send(ld.combo, 0x157, 0, 0) == 0 {
		ld.showRecords()
	}
}
func lanDetailsProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmDestroy:
		if ld != nil && ld.h == h {
			ld = nil
		}
	case wmCommand:
		v := ld
		if v == nil || h != v.h || privateMode() || vaultLocked() {
			return 0
		}
		id, event := w&0xffff, w>>16
		if v.kind == lanDevices {
			if event == 1 && id == ldList {
				v.chooseComputer()
			} else if event == 0 {
				v.nameCommand(id)
			}
			return 0
		}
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
				openCloud20()
				if hub20 != nil {
					hub20.showTransfers(peer, selected(v.filter), strings.ToLower(editText(v.query)))
				}
			case lanDevices:
				_ = openLANDetails(lanDevices)
			case 2:
				closeLANDetails()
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
