package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const (
	syncClass  = "ShijingFileSync"
	syncWidth  = 1010
	syncHeight = 646
	syncBG     = 0x0b1826
	syncPanel  = 0x112539
	syncEdge   = 0x2d495e
	syncMint   = 0x70ecd5
	syncText   = 0xeaf4fa
	syncMuted  = 0xa8c1d3
)

var syncRegistered bool
var syncUI *syncWindow

type syncWindow struct {
	h, brush                uintptr
	controls                map[int]uintptr
	index, offset, page     int
	draft                   syncTask
	dirty, loading, history bool
	plan                    *syncPreview
	notice                  string
	thumbs                  *galleryThumbs
}

func openFileSync() error {
	if privateMode() || !localProtection.Load() {
		return errPrivateData
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if syncUI != nil {
		displayForm(syncUI.h)
		return nil
	}
	if e := syncManager.load(); e != nil {
		return e
	}
	if !syncRegistered {
		if e := register(syncClass, fileSyncProc, 0); e != nil {
			return e
		}
		syncRegistered = true
	}
	h, e := centered(syncClass, "拾景   /   常用工具   /   文件同步", syncWidth, syncHeight, 0x02ca0000)
	if e != nil {
		return e
	}
	u := &syncWindow{h: h, controls: map[int]uintptr{}, thumbs: newGalleryThumbs(), loading: true}
	syncUI = u
	u.brush, _, _ = gdi.NewProc("CreateSolidBrush").Call(rgb(syncPanel))
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id int, s string, x, y, w, height int32) {
		u.controls[id] = formControl(h, "BUTTON", s, 0x1000b, x, y, w, height, uintptr(id))
	}
	field := func(id int, x, y, w int32) {
		u.controls[id] = formControl(h, "EDIT", "", 0x10080, x, y, w, 26, uintptr(id))
	}
	btn(10, "＋", 156, 18, 34, 32)
	for i := 0; i < 7; i++ {
		btn(100+i, "", 12, 66+int32(i)*61, 180, 54)
	}
	btn(11, "上一组", 14, 504, 82, 30)
	btn(12, "下一组", 108, 504, 82, 30)
	btn(13, "移除任务", 14, 553, 176, 32)
	btn(14, "同步记录", 14, 596, 176, 34)
	field(20, 240, 23, 284)
	btn(21, "保存设置", 870, 16, 114, 38)
	btn(22, "单向同步", 232, 70, 112, 33)
	btn(23, "双向同步", 346, 70, 112, 33)
	field(24, 244, 156, 240)
	field(25, 664, 156, 240)
	btn(26, "更改", 492, 152, 60, 31)
	btn(27, "更改", 912, 152, 60, 31)
	btn(28, "本地 ▾", 435, 120, 117, 28)
	btn(29, "本地 ▾", 855, 120, 117, 28)
	btn(38, "网络权限", 719, 16, 131, 38)
	for i, name := range []string{"仅图片", "全部文件", "自定义"} {
		btn(30+i, name, 324+int32(i)*92, 214, 90, 32)
	}
	field(33, 616, 217, 180)
	btn(34, "包含子文件夹", 818, 214, 166, 32)
	u.controls[35] = formCombo(h, 324, 264, 178, syncFrequencies, 35)
	btn(36, "同步删除", 518, 260, 138, 32)
	btn(37, "重新扫描", 860, 313, 124, 33)
	for i := 0; i < 4; i++ {
		btn(40+i, "处理 ›", 902, 391+int32(i)*44, 74, 30)
	}
	btn(45, "‹", 733, 314, 34, 31)
	btn(46, "›", 811, 314, 34, 31)
	btn(47, "重新启动", 720, 589, 122, 39)
	btn(48, "启动同步", 854, 589, 130, 39)
	u.selectTask(min(0, len(syncManager.Tasks)-1))
	user.NewProc("SetTimer").Call(h, 1, 250, 0)
	displayForm(h)
	return nil
}
func (u *syncWindow) selectTask(i int) {
	u.loading = true
	u.index = i
	u.history = false
	u.plan = nil
	u.page = 0
	u.dirty = false
	u.draft = syncTask{Name: "照片备份", Recursive: true, Extensions: "jpg, png, raw"}
	if i >= 0 {
		u.draft = syncManager.Tasks[i]
		u.offset = i / 7 * 7
	} else if len(syncManager.Tasks) > 0 {
		u.draft.Name = fmt.Sprintf("同步任务 %d", len(syncManager.Tasks)+1)
	}
	t := u.draft
	for id, s := range map[int]string{20: t.Name, 24: t.A, 25: t.B, 33: t.Extensions} {
		setText(u.controls[id], s)
	}
	u.frequencyOptions(t.Frequency)
	u.notice = "启动同步会直接复制，重新扫描仅预览差异"
	if i >= 0 {
		u.notice = "先复制缺失文件，再比对同名文件，冲突将跳过"
	}
	u.loading = false
	u.refresh()
}
func (u *syncWindow) frequencyOptions(current int) {
	choices := syncFrequencies
	if u.draft.remote() {
		choices = choices[:3]
	}
	if current >= len(choices) {
		current = 0
	}
	setChoices(u.controls[35], choices)
	setSelection(u.controls[35], current)
}
func (u *syncWindow) save() error {
	t := u.draft
	t.Name = editText(u.controls[20])
	t.A = editText(u.controls[24])
	t.B = editText(u.controls[25])
	t.Extensions = editText(u.controls[33])
	t.Frequency = selected(u.controls[35])
	if e := t.validate(); e != nil {
		return e
	}
	t.A = t.Ends[0].clean(t.A)
	t.B = t.Ends[1].clean(t.B)
	if !t.remote() && (!privacyLocalPath(t.A) || !privacyLocalPath(t.B)) {
		return fmt.Errorf("请选择本地磁盘上的普通文件夹")
	}
	d := syncManager.syncSettingsData
	d.Tasks = append([]syncTask(nil), d.Tasks...)
	for i, x := range d.Tasks {
		if i != u.index && strings.EqualFold(x.Name, t.Name) {
			return fmt.Errorf("任务名已存在")
		}
	}
	idx := u.index
	if idx < 0 {
		idx = len(d.Tasks)
		d.Tasks = append(d.Tasks, t)
	} else {
		old := d.Tasks[idx]
		if t.A != old.A || t.B != old.B || !t.sameServers(old) {
			t.Base = nil
		} else {
			t.Base = old.Base
		}
		d.Tasks[idx] = t
	}
	if e := syncManager.save(d); e != nil {
		return e
	}
	syncManager.unwatch(idx)
	syncManager.schedule(idx)
	u.index = idx
	u.offset = idx / 7 * 7
	u.draft = t
	u.dirty = false
	u.notice = "任务已保存"
	u.refresh()
	return nil
}
func (u *syncWindow) changed() {
	u.dirty = true
	u.history = false
	u.plan = nil
	u.page = 0
	u.notice = "设置已修改，请保存或重新扫描"
	u.refresh()
}
func (u *syncWindow) pages() int {
	n := 0
	if u.history {
		n = len(syncManager.History)
	} else if u.plan != nil {
		n = len(u.plan.Rows)
	}
	return max(1, (n+3)/4)
}
func (u *syncWindow) refresh() {
	if u != syncUI {
		return
	}
	busy := syncManager.meter != nil
	for side, e := range u.draft.Ends {
		s := "本地"
		if e.Protocol != "" {
			s = e.Protocol
		}
		setText(u.controls[28+side], s+" ▾")
	}
	deskShow(u.controls[37], !busy)
	deskShow(u.controls[47], busy || u.plan != nil)
	if busy {
		setText(u.controls[47], "取消")
	} else {
		setText(u.controls[47], "重新启动")
	}
	tasks := syncManager.Tasks
	for i := 0; i < 7; i++ {
		j := u.offset + i
		h := u.controls[100+i]
		if j < len(tasks) {
			setText(h, tasks[j].Name)
		}
		deskShow(h, j < len(tasks))
	}
	for _, id := range []int{11, 12} {
		deskShow(u.controls[id], len(tasks) > 7)
	}
	deskShow(u.controls[33], u.draft.Kind == 2)
	deskShow(u.controls[13], u.index >= 0)
	u.page = max(0, min(u.page, u.pages()-1))
	paths := []string{}
	for i := 0; i < 4; i++ {
		j := u.page*4 + i
		show := !busy && !u.history && u.plan != nil && j < len(u.plan.Rows)
		if show && !u.draft.remote() {
			a, b := u.plan.Rows[j].pair()
			if !a.exists() {
				a = b
			}
			if strings.Contains(" "+syncImages+" ", " "+strings.TrimPrefix(strings.ToLower(filepath.Ext(a.Path)), ".")+" ") {
				paths = append(paths, a.Path)
			}
		}
		deskShow(u.controls[40+i], show)
	}
	u.thumbs.update(paths)
	for _, id := range []int{45, 46} {
		deskShow(u.controls[id], !busy && u.pages() > 1)
	}
	title := "启动同步"
	if busy {
		title = "同步中"
		if syncManager.meter.snapshot().Preview {
			title = "扫描中"
		}
	}
	setText(u.controls[48], title)
	if u.history {
		setText(u.controls[14], "返回预览")
	} else {
		setText(u.controls[14], "同步记录")
	}
	for _, id := range []int{20, 24, 25, 33, 35} {
		var on uintptr = 1
		if syncManager.result != nil {
			on = 0
		}
		user.NewProc("EnableWindow").Call(u.controls[id], on)
	}
	user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x81)
}
func (u *syncWindow) resolve(id int) {
	j := u.page*4 + id - 40
	if u.plan == nil || j >= len(u.plan.Rows) {
		return
	}
	c := &u.plan.Rows[j]
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, f := range []syncFile{c.Left, c.Right} {
		detail := "不存在"
		if f.Pending {
			detail = fmt.Sprintf("%s    %s    无需哈希", assetSize(f.Size), f.Time.Format("2006-01-02 15:04:05"))
		} else if f.Hash != "" {
			detail = fmt.Sprintf("%s    %s    SHA-256 %s…", assetSize(f.Size), f.Time.Format("2006-01-02 15:04:05"), f.Hash[:12])
		}
		menuItem(menu, 0, []string{"左侧    ", "右侧    "}[i]+detail, 1)
	}
	menuItem(menu, 0, "", 0x800)
	if c.Left.exists() {
		menuItem(menu, 1, "使用左侧版本 →", 0)
	}
	if u.draft.Both && c.Right.exists() {
		menuItem(menu, 2, "使用右侧版本 ←", 0)
	}
	if c.Left.exists() && c.Right.exists() {
		menuItem(menu, 3, "保留双方（左侧 _v1，右侧 _v2，已有编号顺延）", 0)
	}
	menuItem(menu, 4, "跳过此文件", 0)
	if u.draft.Delete && (!c.Left.exists() || !c.Right.exists()) && u.draft.Base[strings.ToLower(syncRelative(u.draft, *c))] != "" && (u.draft.Both || !c.Left.exists()) {
		menuItem(menu, 5, "移入历史目录", 0)
	}
	b := windowBounds(u.controls[id])
	n, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(b.Left), uintptr(b.Bottom), 0, u.h, 0)
	if n == 0 {
		return
	}
	c.Reverse = n == 2
	c.KeepBoth = n == 3
	c.Action = "更新"
	if !c.Left.exists() || !c.Right.exists() {
		c.Action = "新增"
	}
	switch n {
	case 3:
		c.Action = "保留双方"
	case 4:
		c.Action = "跳过"
	case 5:
		c.Action = "删除"
		c.Reverse = !c.Right.exists()
	}
	u.refresh()
}
func (u *syncWindow) action(id int) error {
	s := &syncManager
	if s.dialog {
		return nil
	}
	s.dialog = true
	defer func() { s.dialog = false }()
	if s.result != nil {
		if id == 47 {
			s.cancel()
			u.notice = "正在停止…"
			u.refresh()
		}
		return nil
	}
	switch {
	case id == 10 || id >= 100:
		if u.dirty && !albumConfirm(u.h, "放弃未保存的设置？") {
			return nil
		}
		if id == 10 {
			u.selectTask(-1)
		} else if j := u.offset + id - 100; j < len(s.Tasks) {
			u.selectTask(j)
		}
	case id == 11:
		u.offset = max(0, u.offset-7)
	case id == 12:
		if u.offset+7 < len(s.Tasks) {
			u.offset += 7
		}
	case id == 13 && u.index >= 0:
		if !albumConfirm(u.h, "移除此任务及同步基准？磁盘上的文件将保留。") {
			return nil
		}
		d := s.syncSettingsData
		d.Tasks = append(append([]syncTask(nil), d.Tasks[:u.index]...), d.Tasks[u.index+1:]...)
		if e := s.save(d); e != nil {
			return e
		}
		for i := range s.watches {
			s.unwatch(i)
		}
		clear(s.due)
		for i := range s.Tasks {
			s.schedule(i)
		}
		u.offset = 0
		u.selectTask(min(u.index, len(s.Tasks)-1))
	case id == 14:
		u.history = !u.history
		u.page = 0
	case id == 21:
		return u.save()
	case id == 22 || id == 23:
		u.draft.Both = id == 23
		u.changed()
	case id == 38:
		return openSyncPermissions()
	case id == 28 || id == 29:
		return u.chooseEndpoint(id - 28)
	case id == 26 || id == 27:
		if u.draft.Ends[id-26].Protocol != "" {
			return u.editEndpoint(id-26, u.draft.Ends[id-26].Protocol)
		}
		path, e := chooseFolder(u.h, "选择同步文件夹")
		if e != nil {
			return e
		}
		if path != "" {
			setText(u.controls[id-2], path)
		}
	case id >= 30 && id <= 32:
		u.draft.Kind = id - 30
		u.changed()
	case id == 34:
		u.draft.Recursive = !u.draft.Recursive
		u.changed()
	case id == 36:
		if !u.draft.Delete && !albumConfirm(u.h, "启用同步删除？已同步过的文件被删除后，另一侧未修改的版本将移入 .shijing-history。单向模式仅从左向右生效。") {
			return nil
		}
		u.draft.Delete = !u.draft.Delete
		u.changed()
	case id == 37 || id == 47 || id == 48:
		if u.dirty || u.index < 0 {
			if e := u.save(); e != nil {
				return e
			}
		}
		if u.draft.remote() && !networkPolicy().allows(networkSync, true) {
			return fmt.Errorf("请在「网络权限」选择每次询问或允许 FTP / SFTP 同步")
		}
		u.history = false
		if id == 47 || id == 48 && u.plan == nil {
			if (u.draft.Delete || id == 47) && !albumConfirm(u.h, "立即从头同步？先复制缺失文件，再校验同名同大小文件。冲突将跳过，旧版本移入 .shijing-history。") {
				return nil
			}
			u.plan = nil
			s.start(u.index, false, nil)
		} else if id == 37 {
			u.plan = nil
			s.start(u.index, true, nil)
		} else {
			if len(u.plan.Rows) > 0 && !albumConfirm(u.h, "执行预览中的变更？未处理的冲突将跳过，旧版本移入 .shijing-history。") {
				return nil
			}
			p := u.plan
			u.plan = nil
			s.start(u.index, false, p)
		}
	case id >= 40 && id <= 43:
		u.resolve(id)
	case id == 45:
		u.page--
	case id == 46:
		u.page++
	}
	u.refresh()
	return nil
}
func (u *syncWindow) draw(d drawItem) {
	id := int(d.ID)
	b := d.Bounds
	dc := d.DC
	active := id == 22 && !u.draft.Both || id == 23 && u.draft.Both || id == 30+u.draft.Kind || id == 34 && u.draft.Recursive || id == 36 && u.draft.Delete || id >= 100 && id-100+u.offset == u.index
	fill, edge, fg := uintptr(syncPanel), uintptr(syncEdge), uintptr(syncText)
	if active || d.State&1 != 0 {
		fill, edge, fg = 0x145047, syncMint, syncMint
	}
	if id == 48 {
		fill, edge, fg = syncMint, syncMint, syncBG
	}
	if d.State&16 != 0 {
		edge = syncMint
	}
	box(dc, b, syncBG, syncBG, 0)
	box(dc, b, fill, edge, 8)
	s := editText(d.Window)
	if id >= 100 {
		j := id - 100 + u.offset
		if j >= len(syncManager.Tasks) {
			return
		}
		t := syncManager.Tasks[j]
		mode := "单向"
		if t.Both {
			mode = "双向"
		}
		b.Left += 12
		b.Right -= 6
		label(dc, rect{b.Left, 2, b.Right, 29}, t.Name, font, fg, 0x8800)
		label(dc, rect{b.Left, 27, b.Right, 51}, mode+"  ·  "+syncFrequencies[t.Frequency], smallFont, syncMuted, 0)
		return
	}
	if id == 34 || id == 36 {
		if active {
			s = "✓  " + s
		} else {
			s = "□  " + s
		}
	}
	label(dc, b, s, font, fg, 1)
}
func (u *syncWindow) paint(dc uintptr) {
	box(dc, rect{0, 0, syncWidth, syncHeight}, syncBG, syncBG, 0)
	box(dc, rect{204, 0, 205, syncHeight}, syncEdge, syncEdge, 0)
	line := func(y int32) { box(dc, rect{205, y, syncWidth, y + 1}, syncEdge, syncEdge, 0) }
	txt := func(x, y, w int32, s string, color uintptr) {
		label(dc, rect{x, y, x + w, y + 30}, s, font, color, 0x8800)
	}
	title := func(x, y int32, s string) { label(dc, rect{x, y, x + 184, y + 36}, s, headingFont, syncText, 0) }
	title(18, 16, "同步任务")
	box(dc, rect{232, 16, 532, 56}, syncPanel, syncEdge, 7)
	arrow, hint := "→", "仅从左侧复制到右侧"
	names := []string{"来源文件夹", "目标文件夹"}
	if u.draft.Both {
		arrow, hint = "⇄", "两侧互相同步，双方都修改时保留待处理"
		names = []string{"文件夹 A", "文件夹 B"}
	}
	txt(480, 71, 500, hint, syncMuted)
	for i, s := range names {
		x := int32(232 + 420*i)
		box(dc, rect{x, 116, x + 332, 197}, syncPanel, syncEdge, 10)
		box(dc, rect{x + 16, 128, x + 27, 135}, syncMint, syncMint, 3)
		box(dc, rect{x + 16, 131, x + 38, 145}, 0x36bdc2, syncMint, 4)
		if ep := u.draft.Ends[i]; ep.Protocol != "" {
			s = ep.Host
		}
		txt(x+50, 120, 146, s, syncText)
	}
	label(dc, rect{564, 120, 652, 194}, arrow, headingFont, syncMint, 1)
	txt(232, 215, 90, "文件类型", syncText)
	txt(232, 260, 90, "同步频率", syncText)
	if u.draft.Kind == 2 {
		box(dc, rect{610, 213, 802, 247}, syncPanel, syncEdge, 6)
	}
	txt(670, 261, 310, "旧版本保存在 .shijing-history", syncMuted)
	line(302)
	line(575)
	if m := syncManager.meter; m != nil {
		st := m.snapshot()
		heading := "同步进度"
		if st.Preview {
			heading = "扫描进度"
		}
		title(232, 311, heading)
		txt(390, 315, 585, st.Task, syncMuted)
		txt(232, 360, 746, fmt.Sprintf("已发现 %d    ·    已完成 %d    ·    内容相同 %d    ·    跳过 %d", st.Found, st.Done, st.Same, st.Skip), syncText)
		phase := st.Phase
		if st.Applying {
			phase += fmt.Sprintf("    ·    执行变更 %d / %d", st.Applied, st.Planned)
		} else if st.Pairs > 0 {
			phase += fmt.Sprintf("    ·    校验 %d / %d", st.Compared, st.Pairs)
		}
		txt(232, 402, 740, phase, syncMint)
		label(dc, rect{232, 435, 980, 465}, st.Path, font, syncText, 0x8000|0x4000)
		box(dc, rect{232, 478, 982, 487}, syncEdge, syncEdge, 4)
		if st.Size > 0 {
			fraction := min(1.0, float64(st.Current)/float64(st.Size))
			if w := int32(750 * fraction); w > 0 {
				box(dc, rect{232, 478, 232 + w, 487}, syncMint, syncMint, 4)
			}
			txt(232, 496, 730, fmt.Sprintf("当前文件   %s / %s    %.1f%%", assetSize(st.Current), assetSize(st.Size), fraction*100), syncMuted)
		} else {
			txt(232, 496, 730, "正在读取目录和文件信息…", syncMuted)
		}
		elapsed := time.Since(st.Started)
		txt(232, 532, 750, fmt.Sprintf("已传输 %s    ·    平均 %s/s    ·    用时 %s", assetSize(st.Bytes), assetSize(int64(float64(st.Bytes)/max(0.1, elapsed.Seconds()))), elapsed.Truncate(time.Second)), syncText)
		hint := "新增文件优先复制，仅校验同名同大小文件"
		if st.Preview {
			hint = "仅预览差异，不写入文件"
		}
		if u.notice == "正在停止…" {
			hint = u.notice
		}
		txt(232, 593, 600, hint, syncMuted)
		return
	}
	if u.history {
		title(232, 311, "同步记录")
	} else {
		title(232, 311, "变更预览")
	}
	if u.pages() > 1 {
		label(dc, rect{766, 313, 812, 346}, fmt.Sprintf("%d/%d", u.page+1, u.pages()), smallFont, syncMuted, 1)
	}
	if u.history {
		if len(syncManager.History) == 0 {
			txt(232, 360, 700, "暂无同步记录", syncMuted)
		}
		for i := 0; i < 4 && u.page*4+i < len(syncManager.History); i++ {
			txt(232, 368+int32(i)*46, 748, syncManager.History[u.page*4+i], syncText)
		}
	} else if u.plan != nil {
		counts := map[string]int{}
		for _, c := range u.plan.Rows {
			counts[c.Action]++
		}
		txt(376, 315, 352, fmt.Sprintf("新增 %d    更新 %d    冲突 %d    删除 %d", counts["新增"], counts["更新"]+counts["保留双方"], counts["冲突"], counts["删除"]), syncMint)
		box(dc, rect{232, 354, 984, 384}, syncPanel, syncEdge, 4)
		txt(246, 354, 300, "文件名 / 相对路径", syncMuted)
		txt(638, 354, 100, "大小", syncMuted)
		txt(770, 354, 120, "方向与状态", syncMuted)
		for i := 0; i < 4 && u.page*4+i < len(u.plan.Rows); i++ {
			c := u.plan.Rows[u.page*4+i]
			a, b := c.pair()
			if !a.exists() {
				a = b
			}
			y := int32(389 + i*44)
			if !u.draft.remote() {
				drawGalleryImage(dc, u.thumbs.get(a.Path), rect{244, y, 296, y + 33})
			}
			txt(310, y, 310, syncRelative(u.draft, c), syncText)
			txt(638, y, 115, assetSize(a.Size), syncMuted)
			dir := "→  "
			if c.Reverse {
				dir = "←  "
			}
			color := uintptr(syncMint)
			if c.Action == "冲突" || c.Action == "跳过" {
				dir = ""
				color = 0xffbf65
			}
			if c.Action == "删除" {
				color = 0xff9672
			}
			txt(770, y, 128, dir+c.Action, color)
		}
	} else {
		txt(232, 368, 742, "缺失文件立即复制，只有同名且大小相同的文件才会计算 SHA-256。", syncMuted)
		txt(232, 410, 742, "单向同步时大小不同会更新目标并归档旧版。双向冲突可选择保留两个编号版本。", syncMuted)
		hint := "点击文件夹右上角的「本地」可切换到 SFTP 或 FTP。"
		if u.draft.remote() {
			hint = "远程任务支持手动和定时同步。首次使用请点击「网络权限」授权。"
		}
		txt(232, 452, 742, hint, syncMuted)
	}
	txt(232, 593, 476, u.notice, syncText)
}
func fileSyncProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := syncUI; u != nil && h == u.h {
		switch msg {
		case wmPaint:
			galleryFrame95(h, syncWidth, syncHeight, u.paint)
			return 0
		case 0x14:
			return 1
		case 0x133, 0x138:
			gdi.NewProc("SetTextColor").Call(w, rgb(syncText))
			gdi.NewProc("SetBkColor").Call(w, rgb(syncPanel))
			return u.brush
		case 0x2b:
			if d := *(**drawItem)(unsafe.Pointer(&l)); d != nil {
				u.draw(*d)
			}
			return 1
		case wmTimer:
			if u.thumbs.changed() || syncManager.meter != nil {
				user.NewProc("InvalidateRect").Call(h, 0, 0)
			}
			return 0
		case wmCommand:
			if u.loading {
				return 0
			}
			id := int(w & 0xffff)
			if w>>16 == 0x300 || id == 35 && w>>16 == 1 {
				u.changed()
			} else if w>>16 == 0 {
				if id == 2 {
					user.NewProc("SendMessageW").Call(h, 0x10, 0, 0)
				} else if e := u.action(id); e != nil {
					u.notice = e.Error()
					u.refresh()
				}
			}
			return 0
		case 0x10:
			if u.dirty && !albumConfirm(h, "放弃未保存的设置并关闭？") {
				return 0
			}
			user.NewProc("DestroyWindow").Call(h)
			return 0
		case wmDestroy:
			close(u.thumbs.stop)
			gdi.NewProc("DeleteObject").Call(u.brush)
			syncUI = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
