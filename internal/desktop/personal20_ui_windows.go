package desktop

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	pSave20 = 29700 + iota
	pReload20
	pHistory20
	pResolve20
	pKeep20
	pList20
	pCheckbox20
)
const pClass20 = "WallpaperFlowPersonal20"

type pWindow20 struct {
	h, list, detail, note, caption, toggle, keep, resolve uintptr
	checks                                                [pKinds20]uintptr
	group                                                 string
	history                                               bool
	rows                                                  []pChange20
}

var pForm20 *pWindow20
var pRegistered20 bool

func personalClose20() {
	if pForm20 != nil {
		user.NewProc("DestroyWindow").Call(pForm20.h)
	}
	personalBook20 = nil
	pCache20 = nil
	pEpoch20.Add(1)
	if pPending20 != nil {
		<-pPending20
		pPending20 = nil
	}
}
func pInvalidate20() {
	if sharing != nil && sharing.disk != nil && sharing.disk.cloud != nil {
		sharing.disk.cloud.invalidate()
	}
}
func personalOpen20(owner uintptr, group string) {
	if pForm20 != nil {
		if pForm20.group == group {
			return
		}
		personalClose20()
	}
	b := pLocal20(group)
	if b == nil {
		alert("请先加入共享组并解锁图库，确认本机资料可用。")
		return
	}
	if !pRegistered20 {
		if e := register(pClass20, pProc20, whiteBrush); e != nil {
			alert(e.Error())
			return
		}
		pRegistered20 = true
	}
	h, e := lanPanel(pClass20)
	if e != nil {
		alert(e.Error())
		return
	}
	u := &pWindow20{h: h, group: group}
	pForm20 = u
	label := func(txt string, x, y, width, height int32) uintptr {
		return formControl(h, "STATIC", txt, 0x80, x, y, width, height, 0)
	}
	button := func(id uintptr, txt string, x, y, width int32) uintptr {
		return formControl(h, "BUTTON", txt, 0x1000b, x, y, width, 34, id)
	}
	for i, name := range pNames20 {
		u.checks[i] = settingCheck(h, pCheckbox20+uintptr(i), name, 0, 0, 1, 1)
		setTick(u.checks[i], b.Mask&(1<<i) != 0)
	}
	button(pSave20, "保存选择", 602, 104, 133)
	u.caption = label("", 22, 215, 402, 28)
	send(u.caption, 0x30, boldFont, 1)
	u.toggle = button(pHistory20, "查看历史", 452, 207, 140)
	button(pReload20, "刷新", 602, 207, 133)
	u.list = formControl(h, "LISTBOX", "", 0x010101|0x200000, 22, 250, 713, 132, pList20)

	u.detail = label("", 22, 391, 714, 50)
	u.note = label("", 22, 446, 715, 28)
	u.keep = button(pKeep20, "保留本机", 233, 484, 158)
	u.resolve = button(pResolve20, "采用对方", 403, 484, 159)

	u.refresh(b)
}

func (u *pWindow20) arrange(w, h int32) {
	for i, ctrl := range u.checks {
		settingMove(ctrl, 20+int32(i%2)*(w/2), 9+int32(i/2)*43, w/2-40, 34)
	}
	move := func(id uintptr, x, y, width int32) { settingMove(settingID(u.h, id), x, y, width, 36) }
	move(pSave20, w-130, 235, 130)
	settingMove(u.caption, 0, 238, w-371, 30)
	move(pHistory20, w-350, 235, 112)
	move(pReload20, w-227, 235, 86)
	settingMove(u.list, 0, 284, w, h-405)
	settingMove(u.detail, 0, h-112, w, 48)
	settingMove(u.note, 0, h-54, w-270, 50)
	move(pKeep20, w-264, h-45, 122)
	move(pResolve20, w-136, h-45, 136)
	settingInvalidate(u.h)
}
func pRefresh20(group string) {
	if sharing != nil && sharing.disk != nil {
		if c := sharing.disk.cloud; c != nil && c.group == group {
			c.invalidate()
			signalCloud20()
		}
	}
}
func (b *pBook20) options(mask uint64) error {
	return b.restrict(mask, pProfile20())
}
func (b *pBook20) restrict(mask uint64, profile string) error {
	next := *b
	next.dirty = true
	next.Mask = mask
	next.Profile = profile
	retain := mask
	if b.Profile != next.Profile {
		retain &^= 1<<pRating20 | 1<<pFeedback20
	}
	// Re-enabling a removed category must not reuse a clock that another
	// device has already observed at a higher revision.
	if b.Mask&^retain != 0 {
		node, e := pNode20()
		if e != nil {
			return e
		}
		next.Node = node
	}
	next.Cells = maps.Clone(b.Cells)
	maps.DeleteFunc(next.Cells, func(k string, _ pCell20) bool { return !pAllowed20(retain, k) })
	next.Conflicts = maps.Clone(b.Conflicts)
	maps.DeleteFunc(next.Conflicts, func(_ string, c pChange20) bool { return !pAllowed20(retain, c.Key) })
	next.History = slices.DeleteFunc(slices.Clone(b.History), func(c pChange20) bool { return !pAllowed20(retain, c.Key) })
	if e := next.save(); e != nil {
		return e
	}
	*b = next
	return nil
}
func (u *pWindow20) save(b *pBook20) {
	var mask uint64
	for i, h := range u.checks {
		if ticked(h) {
			mask |= 1 << i
		}
	}
	if mask&(1<<pPeople20) != 0 {
		if !peopleAccess95() {
			setText(u.note, "请先在人物相册中启用人物标注，再单独授权同步。")
			return
		}
		if b.Mask&(1<<pPeople20) == 0 && !albumConfirm(lanForm.h, "允许与同组已授权电脑交换匹配照片的人工姓名、纠正、移除和参考选择？不会同步人脸向量。") {
			return
		}
	}
	if mask&^b.Mask != 0 || mask&(1<<pFeedback20|1<<pRating20) != 0 && b.Profile != pProfile20() {
		if !albumConfirm(lanForm.h, "同组电脑也勾选时将互相应用所选资料，包括手动文字。发生冲突时保留本机并等待确认。继续吗？") {
			return
		}
	}
	if pForm20 != u || b != pLocal20(u.group) {
		return
	}
	if e := b.options(mask); e != nil {
		setText(u.note, "保存失败，请检查磁盘空间和本机权限。")
		return
	}
	if mask&(1<<pPeople20) == 0 {
		pCache20 = nil
		pEpoch20.Add(1)
	}
	b.notice = "选择已保存，连接后将按双方选择同步。"
	if mask == 0 {
		b.notice = "本共享组已关闭个人资料同步。"
	}
	pRefresh20(u.group)
	u.refresh(b)
}
func pLabel20(k, v string) string {
	if v == "" {
		return "无"
	}
	switch pKind20(k) {
	case pFavorite20:
		return "已收藏"
	case pAlbum20:
		return "已加入 " + k[65:]
	case pStudy20:
		var s studyEntry
		pParse20(v, &s)
		return s.Text
	case pPeople20:
		var m pPerson20
		pParse20(v, &m)
		if m.Name == "" {
			return "已移除标注"
		}
		return fmt.Sprintf("%s（参考 %d）", m.Name, m.Ref)
	case pFeedback20:
		if k == pWeightKey20 {
			return "评分权重 " + v
		}
		if len(k) > 65 {
			return "配对选择 " + v + " · " + k[67:75]
		}
		var a pVote20
		pParse20(v, &a)
		return fmt.Sprintf("偏好 %+d", a.Level)
	case pLook20:
		var look pLookSettings20
		pParse20(v, &look)
		return fmt.Sprintf("主题 %d · 预设 %d · 颜色 %d · 取色 %t · 光晕 %t · 背景 %t", look.Theme, look.Preset, look.FixedColor, !look.NoTint, !look.NoGlow, !look.NoBackdrop)
	case pRule20:
		var g scoreGate
		pParse20(v, &g)
		return fmt.Sprintf("门槛 %d 分 · 依据 %d · 隐藏未知 %t", g.Minimum, g.Basis+1, g.HideUnknown)
	}
	return v
}
func pShort20(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return string(r)
}
func (u *pWindow20) refresh(b *pBook20) {
	u.rows = nil
	mask := personalMask20(u.group)
	title := "待确认"
	toggle := "查看历史"
	action := "采用对方"
	if u.history {
		title = "变更历史 · 最近 200 项"
		toggle = "查看冲突"
		action = "恢复到变更前"
		u.rows = slices.Clone(b.History)
		slices.Reverse(u.rows)
	} else {
		for _, key := range slices.Sorted(maps.Keys(b.Conflicts)) {
			u.rows = append(u.rows, b.Conflicts[key])
		}
	}
	u.rows = slices.DeleteFunc(u.rows, func(r pChange20) bool {
		return !pAllowed20(mask, r.Key) || r.Key != pLookKey20 && r.Key != pRuleKey20 && r.Key != pWeightKey20 && (b.files[r.Key[1:65]] == "" || sensitivePending(r.Key[1:65]) || vaultHidden(b.files[r.Key[1:65]]))
	})
	setText(u.caption, fmt.Sprintf("%s  ·  %d 项", title, len(u.rows)))
	setText(u.toggle, toggle)
	setText(u.resolve, action)
	var lines []string
	for _, r := range u.rows {
		name := filepath.Base(b.files[r.Key[1:65]])
		if r.Key == pLookKey20 {
			name = "界面外观"
		}
		if r.Key == pRuleKey20 {
			name = "评分筛选"
		}
		if r.Key == pWeightKey20 {
			name = "评分权重"
		}
		peer := "#" + r.Peer[:min(6, len(r.Peer))]
		if j := lanHistory(); j != nil && j.names.Load() != nil {
			if a := j.names.Load().Aliases[r.Peer]; a != "" {
				peer = a
			}
		}
		lines = append(lines, fmt.Sprintf("%s   %s   %s   ·   %s", time.Unix(r.At, 0).Format("01-02 15:04"), pNames20[pKind20(r.Key)], peer, name))
	}
	if len(lines) == 0 {
		if u.history {
			lines = []string{"还没有可恢复的变更。"}
		} else {
			lines = []string{"暂无冲突。另一台电脑加入后，请两边勾选相同的项目。"}
		}
	}
	jobListSet(u.list, lines, 0)
	deskShow(u.list, len(u.rows) > 0)
	settingInvalidate(u.h)
	u.selectRow(b)
	note := b.notice
	if note == "" {
		note = "新电脑只需配置一次。清空勾选并保存可关闭同步。"
	}
	if mask != b.Mask {
		note = "档案已切换或人物授权已关闭。相应项目暂停，请检查后保存选择。"
	}
	setText(u.note, note)
}
func (u *pWindow20) selectRow(b *pBook20) {
	i := int(int32(send(u.list, 0x188, 0, 0)))
	valid := i >= 0 && i < len(u.rows)
	show := ""
	if valid {
		r := u.rows[i]
		before, after := "本机", "对方"
		v := b.Cells[r.Key].V
		if u.history {
			before, after = "变更前", "变更后"
			v = r.Before
		}
		show = before + "    " + pShort20(pLabel20(r.Key, v), 38) + "\r\n" + after + "    " + pShort20(pLabel20(r.Key, r.Cell.V), 38)
	}
	setText(u.detail, show)
	for h, on := range map[uintptr]bool{u.keep: valid && !u.history, u.resolve: valid} {
		deskShow(h, on)
	}
}
func (b *pBook20) resolve(s *pSnapshot20, r pChange20, keep, history bool) string {
	if !s.accept(r.Key) {
		return "索引未就绪或项目不可用，请稍后重试。"
	}
	b.reconcile(s)
	old := b.Cells[r.Key]
	next := r.Cell.V
	if history {
		if !maps.Equal(old.C, r.Cell.C) {
			return "此项已有后续修改，请先核对最新变更。"
		}
		next = r.Before
	} else {
		now, ok := b.Conflicts[r.Peer+"|"+r.Key]
		if !ok || !maps.Equal(now.Cell.C, r.Cell.C) || old.V != r.Before {
			return "数据已变化，请刷新后再选择。"
		}
		if keep {
			next = old.V
		}
	}
	if !pValid20(r.Key, next) {
		return "此项无法恢复。"
	}
	v := old.C.join(r.Cell.C)
	v[b.Node]++
	cell := pCell20{next, v}
	if next != old.V && len(s.apply(map[string]pCell20{r.Key: cell})) == 0 {
		return "写入失败，请关闭对应编辑窗口并重试。"
	}
	b.commit(r.Key, r.Peer, cell)
	if !history {
		delete(b.Conflicts, r.Peer+"|"+r.Key)
	}
	if b.save() != nil {
		return b.notice
	}
	return "已处理，变更会在下一次连接时同步。"
}
func pProc20(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case wmPaint:
		settingPaint(h, func(dc uintptr) {
			w := lanForm.metrics().w
			settingGroup(dc, 0, 4, w, 43, 5)
			if pForm20 != nil && len(pForm20.rows) == 0 {
				msg := "暂无冲突。两台电脑都开启相同的项目后即可同步。"
				if pForm20.history {
					msg = "还没有可恢复的变更。"
				}
				settingGroup(dc, 0, 284, w, 80, 1)
				label(dc, rect{16, 284, w - 16, 364}, msg, smallFont, settingsHint, 1)
			}
		})
	case 0x2b:
		return settingButton(l, pSave20)
	case wmDestroy:
		if pForm20 != nil && pForm20.h == h {
			pForm20 = nil
		}
	case wmCommand:
		u := pForm20
		if u == nil || u.h != h {
			return 0
		}
		b := pLocal20(u.group)
		id, event := w&0xffff, w>>16
		if id == 2 || b == nil {
			user.NewProc("DestroyWindow").Call(h)
			lanForm.navigate(lanHub20)
			return 0
		}
		if id == pList20 && event == 1 {
			u.selectRow(b)
			return 0
		}
		if event != 0 {
			return 0
		}
		switch id {
		case pSave20:
			u.save(b)
		case pReload20:
			u.refresh(b)
		case pHistory20:
			u.history = !u.history
			u.refresh(b)
		case pKeep20, pResolve20:
			i := int(int32(send(u.list, 0x188, 0, 0)))
			if i >= 0 && i < len(u.rows) {
				r := u.rows[i]
				if u.history && !albumConfirm(lanForm.h, "恢复到这次变更之前的值，并在下次同步时通知同组电脑？") {
					return 0
				}
				if u != pForm20 || pLocal20(u.group) != b {
					return 0
				}
				s := pRead20(personalMask20(u.group), b.files)
				b.notice = b.resolve(s, r, id == pKeep20, u.history)
				pRefresh20(u.group)
				u.refresh(b)
			}
		}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
