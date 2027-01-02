package desktop

import (
	"encoding/hex"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"photo-rotator/internal/lanshare"
)

const (
	chDevices = 29400 + iota
	chTransfers
	chReview
	chProfile
	chSetup
	chSettings
	chPrev
	chNext
	chSync
	chRefresh
	chPeer
	chDirection
	chAction
	chScore
	chApply
	chReset
	chSelect
	chOpen
	chTiles = 29500
)
const hubClass20 = "WallpaperFlowMyDevices"

var hubRegistered20 bool
var hub20 *cloudHub20

type cloudCard20 struct {
	key, title, sub, line, footer, path, digest string
	person                                      lanComputer
	stat                                        lanshare.DeviceStats
	intent                                      cloudIntent20
	progress                                    int
}
type cloudHub20 struct {
	h, heading, summary, notice, counter uintptr
	controls                             map[uintptr]uintptr
	tab                                  uintptr
	peers                                []string
	peer, word                           string
	current                              []cloudCard20
	chosen                               map[string]bool
	selected                             string
	page                                 int
	thumbs                               *galleryThumbs
	until                                time.Time
}

func (v *cloudHub20) btn(id uintptr, text string, x, y, w int32) {
	style := uintptr(0x1000b)
	if id >= chTiles {
		style |= 0x4000
	}
	v.controls[id] = formControl(v.h, "BUTTON", text, style, x, y, w, 35, id)
}
func (v *cloudHub20) text(x, y, w int32, bold bool) uintptr {
	h := formControl(v.h, "STATIC", "", 0x4080, x, y, w, 28, 0)
	if bold {
		send(h, 0x30, boldFont, 1)
	}
	return h
}
func cloudCurrent20() *cloudState20 {
	if sharing != nil && sharing.disk != nil {
		return sharing.disk.cloud
	}
	return nil
}
func openCloud20() {
	if err := openLANShare(); err != nil {
		describeError(err)
		return
	}
	lanForm.navigate(lanHub20)
}
func (u *lanWindow) ensureHub() error {
	if hub20 != nil {
		return nil
	}
	if !hubRegistered20 {
		if e := register(hubClass20, hubProc20, whiteBrush); e != nil {
			return e
		}
		hubRegistered20 = true
	}
	h, e := lanPanel(hubClass20)
	if e != nil {
		return e
	}
	v := &cloudHub20{h: h, controls: map[uintptr]uintptr{}, thumbs: newGalleryThumbs()}
	hub20 = v
	v.heading = v.text(22, 14, 179, true)
	deskShow(v.heading, false)
	v.summary = v.text(22, 56, 837, false)
	v.controls[chPeer] = formCombo(h, 22, 56, 264, []string{"全部电脑"}, chPeer)
	v.controls[chDirection] = formCombo(h, 295, 56, 178, []string{"全部方向", "我发出的", "我收到的", "对方已保存", "已发未确认", "接收失败"}, chDirection)
	v.btn(chRefresh, "刷新", 483, 54, 100)
	v.btn(chSelect, "全选本页", 593, 54, 124)
	v.btn(chOpen, "全屏查看", 727, 54, 139)
	for i := range 8 {
		v.btn(chTiles+uintptr(i), "", 0, 0, 20)
	}
	v.counter = v.text(22, 423, 360, false)
	v.btn(chPrev, "上一页", 397, 420, 104)
	v.btn(chNext, "下一页", 509, 420, 104)

	v.btn(chReset, "回收站", 753, 420, 113)
	v.notice = v.text(22, 464, 843, false)
	v.controls[chAction] = formCombo(h, 22, 508, 438, []string{}, chAction)
	v.controls[chScore] = formControl(h, "EDIT", "90", 0x812080, 474, 509, 88, 31, chScore)
	send(v.controls[chScore], 0xc5, 3, 0)
	v.btn(chApply, "执行", 579, 505, 159)

	user.NewProc("SetTimer").Call(h, 1, 250, 0)
	v.switchTo(chDevices)
	return nil
}
func closeHub20() {
	if hub20 != nil {
		user.NewProc("DestroyWindow").Call(hub20.h)
	}
}
func cloudSet20(h uintptr, s string) {
	if editText(h) != s {
		setText(h, s)
	}
}
func (v *cloudHub20) status(s string) { cloudSet20(v.notice, s) }
func (v *cloudHub20) switchTo(tab uintptr) {
	v.page = 0
	v.tab = tab
	cloudSet20(v.controls[chApply], "执行")
	v.current = nil
	v.selected = ""
	v.chosen = map[string]bool{}
	deskShow(v.summary, tab == chDevices)
	deskShow(v.counter, true)
	for _, id := range []uintptr{chPeer, chDirection, chRefresh, chSelect, chOpen} {
		deskShow(v.controls[id], tab != chDevices)
	}
	deskShow(v.controls[chDirection], tab == chTransfers)
	actions := []string{"查看这台电脑的收发记录", "查看差异 · 本机缺少", "查看差异 · 对方缺少", "允许这台电脑", "暂停这台电脑", "优先重试失败项", "电脑名与备注", "连接诊断", "当前壁纸 · 按本机或全组处理"}
	title := "我的设备"
	if tab == chTransfers {
		title = "收发浏览器"
		actions = []string{"加入收藏", "批量评分（右侧填写 0–100）", "本机排除 · 保留文件", "本机回收 · 不再补回", "全组排除 · 发送请求", "全组回收 · 发送请求", "重试选中的接收失败项", "在图库浏览本次筛选"}
	} else if tab == chReview {
		title = "处理请求"
		actions = []string{"确认选中的请求", "忽略选中的请求", "撤回我发出的请求"}
	}
	cloudSet20(v.heading, title)
	setRawChoices(v.controls[chAction], actions)
	setSelection(v.controls[chAction], 0)
	deskShow(v.controls[chScore], false)
	for i := range 8 {
		btn := v.controls[chTiles+uintptr(i)]
		w, n := 213, 4
		if tab == chDevices {
			w, n = 426, 2
		}
		deskShow(btn, false)
		user.NewProc("MoveWindow").Call(btn, uintptr(22+i%n*w), uintptr(99+i/n*158), uintptr(w-8), 149, 0)
	}
	v.refresh(true)
	if tab == chTransfers || tab == chReview {
		lanForm.page = tab
		lanForm.layout()
	}
}
func (v *cloudHub20) showTransfers(peer string, filter int, word string) {
	v.peer, v.word = peer, word
	setSelection(v.controls[chDirection], filter)
	v.switchTo(chTransfers)
}
func (v *cloudHub20) arrange(w, h int32) {
	move := func(id uintptr, x, y, width, height int32) { settingMove(v.controls[id], x, y, width, height) }
	move(chPeer, 0, 5, w-450, 260)
	move(chDirection, w-440, 5, 155, 240)
	move(chRefresh, w-274, 0, 70, 36)
	move(chSelect, w-195, 0, 92, 36)
	move(chOpen, w-94, 0, 94, 36)
	dy := (h - 185) / 2
	for i := range 8 {
		move(chTiles+uintptr(i), int32(i%4)*w/4, 49+int32(i/4)*dy, w/4-6, dy-7)
	}
	settingMove(v.counter, 0, h-129, w-264, 32)
	move(chPrev, w-264, h-130, 82, 34)
	move(chNext, w-177, h-130, 82, 34)
	move(chReset, w-90, h-130, 90, 34)
	settingMove(v.notice, 0, h-86, w, 31)
	move(chAction, 0, h-36, w-246, 270)
	move(chScore, w-231, h-36, 86, 31)
	move(chApply, w-132, h-39, 132, 36)
	settingInvalidate(v.h)
}
func (v *cloudHub20) pageSize() int {
	if v.tab == chDevices {
		return 4
	}
	return 8
}
func (v *cloudHub20) cards() []cloudCard20 {
	start := v.page * v.pageSize()
	return v.current[min(start, len(v.current)):min(start+v.pageSize(), len(v.current))]
}
func (v *cloudHub20) refresh(force bool) {
	if !force && time.Now().Before(v.until) {
		return
	}
	v.until = time.Now().Add(2 * time.Second)
	if v.tab != chDevices && !force {
		for _, r := range v.current {
			if !r.stat.At.IsZero() && time.Since(r.stat.At) >= lanRetention {
				force = true
				break
			}
		}
		if !force {
			return
		}
	}
	old := slices.Clone(v.cards())
	c := cloudCurrent20()
	if v.tab == chDevices {
		v.devices(c)
	} else {
		v.results(c)
	}
	if force {
		clear(v.chosen)
	}
	v.page = min(v.page, max(0, (len(v.current)-1)/v.pageSize()))
	if v.tab == chDevices {
		if !slices.ContainsFunc(v.current, func(r cloudCard20) bool { return r.key == v.selected }) {
			v.selected = ""
			if len(v.current) > 0 {
				v.selected = v.current[0].key
			}
		}
	}
	cards := v.cards()
	paths := make([]string, 0, 8)
	for i := range 8 {
		h := v.controls[chTiles+uintptr(i)]
		deskShow(h, i < len(cards))
		if i < len(cards) {
			if cards[i].path != "" {
				paths = append(paths, cards[i].path)
			}
			if force || i >= len(old) || old[i].title != cards[i].title || old[i].digest != cards[i].digest || old[i].sub != cards[i].sub || old[i].line != cards[i].line || old[i].footer != cards[i].footer || old[i].progress != cards[i].progress || old[i].key != cards[i].key {
				cloudSet20(h, cards[i].title)
				user.NewProc("InvalidateRect").Call(h, 0, 0)
			}
		}
	}
	if v.tab != chDevices {
		if force || (len(cards) == 0) != (len(old) == 0) {
			settingInvalidate(v.h)
		}
		v.thumbs.update(paths)
	}
	v.updateCounter()
}
func (v *cloudHub20) updateCounter() {
	text := fmt.Sprintf("%d 项    ·    第 %d / %d 页", len(v.current), v.page+1, max(1, (len(v.current)+v.pageSize()-1)/v.pageSize()))
	if v.tab != chDevices {
		text += fmt.Sprintf("    ·    已选 %d", len(v.chosen))
	}
	cloudSet20(v.counter, text)
	if v.tab != chDevices {
		has := len(v.current) > 0
		deskShow(v.counter, has)
		for _, id := range []uintptr{chSelect, chOpen, chAction, chApply} {
			deskShow(v.controls[id], has)
		}
		deskShow(v.controls[chScore], has && v.tab == chTransfers && selected(v.controls[chAction]) == 1)
		for _, id := range []uintptr{chPrev, chNext} {
			deskShow(v.controls[id], len(v.current) > v.pageSize())
		}
	}
}
func deviceRows20(c *cloudState20, rows []lanRecord) map[string]lanComputer {
	n := lanHistory().names.Load()
	devices := n.computers(rows, lanLivePeers(), false)
	if c != nil {
		for id, s := range c.cfg.Seen {
			if _, ok := devices[id]; !ok {
				devices[id] = n.computer(id, s.Address, s.Name, false)
			}
		}
	}
	return devices
}
func (v *cloudHub20) devices(c *cloudState20) {
	v.current = nil
	devices := deviceRows20(c, nil)
	lastHint := editText(v.notice)
	if strings.HasPrefix(lastHint, "第 1 步") || strings.HasPrefix(lastHint, "还没有发现") {
		v.status("")
	}
	var stats []lanshare.DeviceStats
	summary := "尚未共享 · 在「加入与目录」选择本机目录，填写同一个共享码并启动。"
	if c != nil {
		stats = sharing.session.Stats()
		n := lanHistory().names.Load()
		summary = fmt.Sprintf("本机   %s    ·    共享 %d 张    ·    发现 %d 台    ·    %d 项待确认", n.broadcastName(), len(c.files), len(lanLivePeers()), len(c.cfg.Pending))
		if c.note != "" {
			summary += "    ·    " + c.note
		}
	}
	cloudSet20(v.summary, summary)
	for _, id := range lanComputerKeys(devices) {
		p := devices[id]
		row := cloudCard20{key: id, title: p.title(), person: p, sub: p.addr, progress: -1}
		if len(p.id) >= 6 {
			row.sub += "    ·    #" + p.id[:6]
		}
		if c != nil {
			if s, ok := c.cfg.Seen[id]; ok {
				row.digest = s.Kind
				row.line = fmt.Sprintf("上次记录 %d 张  ·  %s", s.Count, lanAmount(s.Bytes))
				row.footer = "离线 · " + s.At.Format("01-02 15:04")
			}
			if p.online {
				row.footer = "正在核对图库…"
				if !sharing.disk.AllowDevice(p.id) {
					row.footer = "待授权 · 选择「允许这台电脑」"
				} else {
					for _, s := range stats {
						if s.Device != p.id || s.Address != p.addr {
							continue
						}
						row.stat = s
						row.line = fmt.Sprintf("%d 张 · %s    本机缺 %d · 对方缺 %d", s.Count, lanAmount(s.Bytes), s.Missing, len(s.Offer))
						if s.Unknown > 0 {
							row.line += fmt.Sprintf(" · %d 张大小未知", s.Unknown)
						}
						row.footer = "本机已补齐 · " + s.At.Format("15:04")
						if s.Missing > 0 {
							row.progress = 100 * s.Added / max(1, s.Missing+s.Added)
							row.footer = fmt.Sprintf("待收 %d · %s/s", s.Missing, lanAmount(s.Rate))
							if s.Rate > 0 && s.PendingBytes > 0 {
								row.footer += fmt.Sprintf(" · 约 %d 秒", max(1, s.PendingBytes/s.Rate))
							}
						}
						if s.Failed > 0 {
							row.footer = fmt.Sprintf("%d 张失败 · 可重试", s.Failed)
						}
						if s.Error != "" {
							row.footer = s.Error
						}
					}
				}
			}
			if c.cfg.Access[id] < 0 {
				row.footer = "已暂停 · 选择「允许这台电脑」恢复"
			}
		}
		v.current = append(v.current, row)
	}
	otherCount := len(v.current)
	if c != nil {
		local := lanHistory().names.Load().broadcastName()
		v.current = append(v.current, cloudCard20{key: "local", title: local, line: fmt.Sprintf("共享 %d 张  ·  %s    %d 个目录", len(c.files), lanAmount(c.bytesLocal.Load()), len(sharing.disk.dirs)), sub: sharing.network.Prefix.Addr().String(), footer: "本机 · 点击配置共享目录与接收位置", digest: localKind20(), progress: -1})
	}
	if otherCount == 0 {
		hint := "还没有发现其他电脑。请核对同一子网、共享码、系统时间和联网权限。"
		if c == nil {
			hint = "第 1 步  点击「加入与目录」，绑定本地图库并启动共享。"
		}
		v.current = append(v.current, cloudCard20{key: "setup", title: "添加电脑", sub: "先在每台电脑打开局域网同享", line: "共享码相同，目录和轮换方式可不同", footer: "点击此卡片开始设置", progress: -1})
		v.status(hint)
	}
}
func (v *cloudHub20) results(c *cloudState20) {
	v.current = nil
	rows := lanHistory().snapshot(time.Now())
	devices := deviceRows20(c, rows)
	keys := lanComputerKeys(devices)
	if c != nil && v.tab == chReview {
		for k := range c.cfg.Pending {
			id, _, _ := strings.Cut(k, ":")
			if !slices.Contains(keys, id) {
				keys = append(keys, id)
				devices[id] = lanComputer{id: id}
			}
		}
	}
	v.peers = append([]string{""}, keys...)
	names := []string{"全部电脑"}
	for _, id := range keys {
		names = append(names, devices[id].label())
	}
	if v.tab == chReview {
		names = append(names, "我发出的请求")
		v.peers = append(v.peers, "self")
	}
	if !slices.Contains(v.peers, v.peer) && v.peer != "" {
		names = append(names, "原设备已离线")
		v.peers = append(v.peers, v.peer)
	}
	setRawChoices(v.controls[chPeer], names)
	setSelection(v.controls[chPeer], slices.Index(v.peers, v.peer))
	if v.tab == chTransfers {
		cloudSet20(v.heading, "收发浏览器")
		cloudSet20(v.controls[chApply], "执行")
	}
	if v.tab == chReview {
		if c == nil {
			v.status("请先启动同享。")
			return
		}
		for _, k := range slices.Sorted(maps.Keys(c.cfg.Pending)) {
			id, _, _ := strings.Cut(k, ":")
			if v.peer != "" && v.peer != id {
				continue
			}
			v.addRequest(c, k, devices[id].title(), c.cfg.Pending[k])
		}
		if v.peer == "" || v.peer == "self" {
			for _, k := range slices.Sorted(maps.Keys(c.cfg.Out)) {
				v.addRequest(c, "self:"+k, "我发出的", c.cfg.Out[k])
			}
		}
		v.status("全组操作需要各台确认。撤回只停止待处理请求，已回收的照片请在对应电脑恢复。")
		if len(v.current) == 0 {
			v.status("没有待处理的请求。")
		}
		if !c.cfg.Review {
			v.status("全组操作已关闭。在「连接与启动」中启用后，才能收发排除和回收请求。")
		}
		return
	}
	filter := selected(v.controls[chDirection])
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		if sensitivePending(r.Digest) || vaultHidden(r.Path) {
			continue
		}
		word := v.word
		if strings.Contains(strings.ToLower(devices[r.peer()].label()+" "+r.Name+" "+r.Address), word) {
			word = ""
		}
		if !r.matches(v.peer, filter, word) {
			continue
		}
		path := r.Path
		if !photoFile(path) || !privacyLocalPath(path) {
			path = ""
		}
		v.current = append(v.current, cloudCard20{key: fmt.Sprintf("%s-%d-%d", r.Digest, r.At.UnixNano(), i), digest: r.Digest, path: path, title: devices[r.peer()].title() + " · " + r.state(), line: r.At.Format("15:04:05") + "   " + r.name(), stat: lanshare.DeviceStats{Device: r.Device, At: r.At, Failed: map[bool]int{true: 1}[r.Failed]}})
	}
	v.status("单击多选，双击全屏。记录保留最近 24 小时，缩略图来自本机。")
	if len(v.current) == 0 {
		v.status("最近 24 小时没有匹配的文件。请更换电脑或方向筛选。")
	}
}
func (v *cloudHub20) addRequest(c *cloudState20, k, from string, r cloudIntent20) {
	if sensitivePending(r.Digest) {
		return
	}
	path := c.files[r.Digest]
	if path != "" && vaultHidden(path) {
		return
	}
	op := "排除"
	if r.Bin {
		op = "回收"
	}
	line := filepath.Base(path)
	if path == "" {
		line = "本机未找到 · " + r.Digest[:min(12, len(r.Digest))]
	}
	v.current = append(v.current, cloudCard20{key: k, title: from + " · " + op, path: path, digest: r.Digest, line: line, intent: r})
}
func (v *cloudHub20) paint(d *drawItem) uintptr {
	i := int(d.ID) - chTiles
	cards := v.cards()
	if i < 0 || i >= len(cards) {
		return 1
	}
	item := cards[i]
	b, dc := d.Bounds, d.DC
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	defer gdi.NewProc("RestoreDC").Call(dc, saved)
	edge, fill := uintptr(studioLine), uintptr(white)
	sel := v.chosen[item.key] || v.tab == chDevices && item.key == v.selected
	if sel || d.State&1 != 0 {
		edge, fill = teal, pale
	}
	box(dc, b, fill, edge, 16)
	text := func(x, y, right int32, s string, f, col uintptr) { label(dc, rect{x, y, right, y + 23}, s, f, col, 0) }
	if v.tab == chDevices {
		icon := "\ue7f8"
		if item.digest == "laptop" {
			icon = "\ue770"
		} else if item.digest == "desktop" {
			icon = "\ue7f4"
		}
		if item.key == "setup" {
			icon = "\ue710"
		}
		text(16, 13, 46, icon, desk.symbol, teal)
		text(48, 12, b.Right-96, item.title, boldFont, ink)
		state, col := "离线", uintptr(muted)
		if item.person.online {
			state, col = "在线", teal
		}
		if item.key == "local" {
			state, col = "本机", teal
		}
		if item.key == "setup" {
			state = "设置"
		}
		text(b.Right-77, 12, b.Right-6, state, smallFont, col)
		text(18, 40, b.Right-10, item.sub, smallFont, muted)
		text(18, 69, b.Right-10, item.line, font, ink)
		text(18, 99, b.Right-10, item.footer, smallFont, teal)
		if item.progress >= 0 {
			box(dc, rect{18, 128, b.Right - 18, 133}, studioLine, studioLine, 3)
			if item.progress > 0 {
				box(dc, rect{18, 128, 18 + (b.Right-36)*int32(item.progress)/100, 133}, teal, teal, 3)
			}
		}
	} else {
		pic := rect{4, 4, b.Right - 4, b.Bottom - 56}
		if im := v.thumbs.get(item.path); im != nil {
			drawGalleryImage(dc, im, pic)
		} else {
			label(dc, pic, "无本机预览", smallFont, muted, 1)
		}
		if sel {
			box(dc, rect{9, 9, 36, 35}, teal, teal, 13)
			label(dc, rect{9, 9, 36, 35}, "✓", boldFont, white, 1)
		}
		text(10, b.Bottom-54, b.Right-8, item.title, font, ink)
		text(10, b.Bottom-29, b.Right-8, item.line, smallFont, muted)
	}
	return 1
}
func hubProc20(h uintptr, msg uint32, w, l uintptr) uintptr {
	v := hub20
	if v != nil && v.h == h {
		switch msg {
		case 0x14:
			return 1
		case wmPaint:
			settingPaint(h, func(dc uintptr) {
				if v.tab == chDevices || len(v.current) != 0 {
					return
				}
				var b rect
				user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&b)))
				cy := (b.Bottom - 80) / 2
				title, sub := "没有符合条件的照片", "试试切换电脑或收发方向。"
				if v.tab == chReview {
					title, sub = "暂无待确认的请求", "其他电脑发来的排除和回收请求会显示在这里。"
					if v.peer == "self" {
						title, sub = "暂无已发出的请求", "你发出的全组操作请求会显示在这里。"
					}
				}
				label(dc, rect{0, cy - 20, b.Right, cy + 12}, title, boldFont, settingsText, 1)
				label(dc, rect{0, cy + 17, b.Right, cy + 46}, sub, smallFont, settingsHint, 1)
			})
			return 0
		case 0x135, 0x138:
			return formBackground(w)
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d != nil && d.ID >= chTiles && d.ID < chTiles+8 {
				return v.paint(d)
			}
			return settingButton(l, chApply)
		case wmTimer:
			if privateMode() || vaultLocked() {
				closeHub20()
				return 0
			}
			if v.thumbs.changed() {
				for i := range v.cards() {
					user.NewProc("InvalidateRect").Call(v.controls[chTiles+uintptr(i)], 0, 0)
				}
			}
			return 0
		case wmDestroy:
			close(v.thumbs.stop)
			hub20 = nil
			return 0
		case wmCommand:
			if privateMode() || vaultLocked() {
				return 0
			}
			v.command(w&65535, w>>16)
			return 0
		}
	}
	r, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return r
}
func cloudPhotoOK20(r cloudCard20) bool {
	if !r.stat.At.IsZero() && time.Since(r.stat.At) >= lanRetention {
		return false
	}
	if r.path == "" || vaultHidden(r.path) || sensitivePending(r.digest) || !privacyLocalPath(r.path) || !photoFile(r.path) {
		return false
	}
	if _, ok := cloudID20(r.digest); !ok {
		return false
	}
	st, e := os.Stat(r.path)
	return e == nil && st.Mode().IsRegular() && checkAlbumFile(r.path, r.digest, st.Size()) == nil
}
func cloudDiff20(ids []lanshare.ID, c *cloudState20) []cloudCard20 {
	out := make([]cloudCard20, 0, len(ids))
	for _, id := range ids {
		digest := hex.EncodeToString(id[:])
		path := c.files[digest]
		if sensitivePending(digest) || path != "" && vaultHidden(path) {
			continue
		}
		line := "本机尚无此图"
		if path != "" {
			line = filepath.Base(path)
		}
		out = append(out, cloudCard20{key: digest, digest: digest, title: digest[:16], path: path, line: line})
	}
	return out
}
