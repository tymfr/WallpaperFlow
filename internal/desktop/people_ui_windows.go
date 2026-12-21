package desktop

import (
	"fmt"
	"image"
	"image/draw"
	"slices"
	"strings"
)

const peopleClass = "WallpaperFlowPeople"
const (
	pmNames = 16520 + iota
	pmMatch
	pmOff
	pmClear
	pmScan
	pmSelect
	pmPrev
	pmNext
	pmFull
	pmEdit
	pmAssign
	pmMerge
	pmAccept
	pmSeparate
	pmSkip
	pmPrivacy
	pmAlbumFull
)

type peopleUI struct {
	reviewWindow
	grid         peopleLayout
	restore      *peopleFrame
	style        uintptr
	choice, edit uintptr
	albums       []string
	covers       map[string]int
	counts       map[string]int
	entries      []personMember
	indexes      []int
	pick         int
	press        overviewPress
	status       string
	focus        string
}

var peopleView *peopleUI
var peopleRegistered bool

func peopleWindow() uintptr {
	if peopleView != nil {
		return peopleView.h
	}
	return 0
}
func closePeople() {
	if h := peopleWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openPeople(config bool) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if config && privacyCenterWindow() == 0 || !config && people.mode == 0 {
		if e := openPrivacyCenter(); e != nil {
			return e
		}
		if privacyView != nil {
			privacyView.page = pvOverview
			privacyView.status = "点击「人物相册」选择仅按姓名或同时分析人脸。"
			privacyView.refresh()
		}
		return nil
	}
	if peopleView == nil {
		if !peopleRegistered {
			if e := register(peopleClass, peopleProc, whiteBrush); e != nil {
				return e
			}
			peopleRegistered = true
		}
		h, e := centered(peopleClass, tr("拾景 · 人物相册"), 962, 608, peopleStyle)
		if e != nil {
			return e
		}
		setupPeople(h)
	} else if config {
		peopleView.permissions(true)
	}
	if peopleView.restore != nil {
		user.NewProc("SetForegroundWindow").Call(peopleView.h)
		return nil
	}
	displayForm(peopleWindow())
	return nil
}
func setupPeople(h uintptr) {
	u := &peopleUI{}
	peopleView = u
	u.start(h)
	themeFrame(h)
	btn := func(id uintptr, text string) { u.button(id, text, 0, 0, 1, 1) }
	btn(pmNames, "仅读姓名")
	btn(pmMatch, "AI 人脸归类")
	btn(pmOff, "停用")
	btn(pmClear, "清除人物数据")
	btn(pmPrivacy, "隐私中心")
	u.choice = formCombo(h, 22, 87, 290, nil, pmSelect)
	btn(pmPrev, "‹")
	btn(pmNext, "›")
	btn(pmFull, iqText("查看大图", "View photo"))
	btn(pmAlbumFull, iqText("相册全屏  F11", "Full album  F11"))
	btn(pmScan, "更新相册")
	u.edit = formControl(h, "EDIT", "", 0x810080, 24, 484, 221, 32, pmEdit)
	send(u.edit, 0xc5, 64, 0)
	btn(pmAssign, "本张改名")
	btn(pmMerge, "整组合并 / 改名")
	btn(pmAccept, "确认匹配")
	btn(pmSeparate, "拆出这张")
	btn(pmSkip, "移除标记")
	user.NewProc("SetTimer").Call(h, 88, 350, 0)
	u.resize()
	u.reset()
	if people.mode > 0 && people.result == nil {
		peopleRun(false, false)
	}
}
func (u *peopleUI) permissions(config bool) {
	for _, id := range []uintptr{pmNames, pmMatch, pmOff, pmClear} {
		deskShow(u.buttons[id], config)
	}
	deskShow(u.buttons[pmPrivacy], !config)
}
func (u *peopleUI) reset() {
	if people.mode == 0 && u.restore != nil {
		u.toggleAlbum()
	}
	u.entries, u.indexes, u.albums = nil, nil, nil
	u.pick, u.press, u.focus, u.notice = 0, overviewPress{}, "", ""
	u.permissions(privacyCenterWindow() != 0)
	setText(u.edit, "")
	setRawChoices(u.choice, nil)
	u.thumbs.mu.Lock()
	clear(u.thumbs.cache)
	u.thumbs.mu.Unlock()
	u.loadPage()
	for _, id := range []uintptr{pmPrev, pmNext, pmFull, pmAlbumFull, pmScan, pmAssign, pmMerge, pmAccept, pmSeparate, pmSkip} {
		deskShow(u.buttons[id], people.mode != 0)
	}
	deskShow(u.edit, people.mode != 0)
	deskShow(u.choice, people.mode != 0)
	u.refresh()
}
func (u *peopleUI) refresh() {
	title := "更新相册"
	if people.result != nil {
		title = "暂停扫描"
	} else if people.paused {
		title = "继续扫描"
	}
	setText(u.buttons[pmScan], tr(title))
	u.status = peopleState()
	u.redraw()
}
func personVisible(p personMember) bool {
	if vaultHidden(p.Path) || sensitivePending(p.Digest) {
		return false
	}
	c := catalogLive.Load()
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(p.Path)]
	return r != nil && !r.Broken && r.Digest == p.Digest && pathIndex(prefs.Excluded, p.Path) < 0
}
func (u *peopleUI) show(rows []personMember) {
	// A background scan can finish while the user is typing a name.
	var selected personMember
	var draft string
	dirty := false
	if u.pick < len(u.indexes) {
		selected = u.entries[u.indexes[u.pick]]
		dirty = send(u.edit, 0xb8, 0, 0) != 0 // EM_GETMODIFY
		if dirty {
			draft = editText(u.edit)
		}
	}
	counts := map[string]int{}
	u.counts = counts
	u.covers = map[string]int{}
	pending := 0
	u.entries = nil
	u.albums = nil
	for _, r := range rows {
		if !personVisible(r) {
			continue
		}
		u.entries = append(u.entries, r)
		if r.Suggest != "" || r.Source == "姓名冲突" {
			pending++
		}
		if counts[r.Name] == 0 {
			u.covers[r.Name] = len(u.entries) - 1
			u.albums = append(u.albums, r.Name)
		}
		counts[r.Name]++
	}
	slices.SortFunc(u.albums, func(a, b string) int {
		if strings.HasPrefix(a, "未命名 · ") != strings.HasPrefix(b, "未命名 · ") {
			if strings.HasPrefix(a, "未命名 · ") {
				return 1
			}
			return -1
		}
		if v := counts[b] - counts[a]; v != 0 {
			return v
		}
		return strings.Compare(a, b)
	})
	labels := []string{fmt.Sprintf("人物总览    %d", len(u.albums)), fmt.Sprintf("待确认    %d", pending)}
	for _, s := range u.albums {
		labels = append(labels, fmt.Sprintf("%s    %d", s, counts[s]))
	}
	setRawChoices(u.choice, labels)
	sel := 0
	if u.focus == "\x00" {
		sel = 1
	} else if i := slices.Index(u.albums, u.focus); i >= 0 {
		sel = i + 2
	}
	setSelection(u.choice, sel)
	u.filter(sel)
	if selected.Path != "" {
		for i, index := range u.indexes {
			m := u.entries[index]
			if m.Path == selected.Path && m.Key == selected.Key && m.Digest == selected.Digest && m.Name == selected.Name {
				u.selectItem(i)
				if dirty {
					setText(u.edit, draft)
					send(u.edit, 0xb9, 1, 0) // EM_SETMODIFY
				}
				break
			}
		}
	}
}
func (u *peopleUI) filter(n int) {
	u.focus = ""
	if n == 1 {
		u.focus = "\x00"
	} else if n >= 2 && n-2 < len(u.albums) {
		u.focus = u.albums[n-2]
	}
	u.indexes = nil
	if n == 0 {
		for _, name := range u.albums {
			u.indexes = append(u.indexes, u.covers[name])
		}
		u.selectItem(0)
		return
	}
	for i, m := range u.entries {
		if u.focus == "" || u.focus == "\x00" && (m.Suggest != "" || m.Source == "姓名冲突") || u.focus == m.Name {
			u.indexes = append(u.indexes, i)
		}
	}
	u.selectItem(0)
}
func (u *peopleUI) selectItem(n int) {
	u.pick = max(0, min(n, len(u.indexes)-1))
	u.press = overviewPress{}
	u.loadPage()
	u.editSelection()
}
func (u *peopleUI) loadPage() {
	start, end := u.grid.page(u.pick, len(u.indexes))
	enable := func(id uintptr, on bool) {
		var flag uintptr
		if on {
			flag = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], flag)
	}
	enable(pmPrev, start > 0)
	enable(pmNext, end < len(u.indexes))
	var paths []string
	for i := start; i < end; i++ {
		m := u.entries[u.indexes[i]]
		if personVisible(m) {
			paths = append(paths, m.Path)
			if j, ok := u.covers[m.Suggest]; ok && personVisible(u.entries[j]) {
				paths = append(paths, u.entries[j].Path)
			}
		}
	}
	u.preview(paths...)
}
func (u *peopleUI) editSelection() {
	setText(u.edit, "")
	if len(u.indexes) > 0 {
		r := u.entries[u.indexes[u.pick]]
		if r.Suggest != "" {
			setText(u.edit, r.Suggest)
		} else if r.Source == "姓名冲突" {
			setText(u.edit, r.Hint)
		} else if !strings.HasPrefix(r.Name, "未命名 · ") {
			setText(u.edit, r.Name)
		}
	}
}
func (u *peopleUI) view(bounds rect) error {
	var paths []string
	seen := map[string]bool{}
	pick := -1
	if len(u.indexes) == 0 {
		return nil
	}
	path := u.entries[u.indexes[u.pick]].Path
	for _, i := range u.indexes {
		m := u.entries[i]
		if !personVisible(m) || seen[m.Path] {
			continue
		}
		seen[m.Path] = true
		if m.Path == path {
			pick = len(paths)
		}
		paths = append(paths, m.Path)
	}
	if pick < 0 {
		return nil
	}
	return photoSequence(paths, pick).open(bounds, u.thumbs)
}
func (u *peopleUI) action(id uintptr) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	u.notice = ""
	confirm := func(s string) bool {
		return albumConfirm(u.h, s) && peopleView == u && !privateMode() && !vaultLocked()
	}
	switch id {
	case 2:
		if u.restore != nil {
			u.toggleAlbum()
			return nil
		}
		closePeople()
		return nil
	case pmPrivacy:
		if e := openPrivacyCenter(); e != nil {
			return e
		}
		if privacyView != nil {
			privacyView.page = pvOverview
			privacyView.refresh()
		}
		return nil
	case pmNames, pmMatch, pmOff, pmClear:
		if privacyCenterWindow() == 0 {
			return nil
		}
		mode := 0
		prompt := "停用后停止扫描，保留本机加密数据。"
		if id == pmNames {
			mode = 1
			prompt = "仅按照片和同名 XMP 中的姓名建立本机加密相册？不会分析人脸。原有加密特征保留，点清除可删除。"
		}
		if id == pmMatch {
			mode = 2
			prompt = "允许读取普通图库中的姓名并在本机分析人脸？加密保存比对特征、位置与姓名。高相似度自动归类，其余由你确认。可停用和清除。"
		}
		if id == pmClear {
			prompt = "停用并删除本机人物姓名、分组、人脸特征及标记？不会删除原图或更改照片元数据。"
		}
		if confirm(prompt) && privacyCenterWindow() != 0 {
			if mode == 2 {
				if _, err := clipAPI(); err != nil {
					u.notice = "本机 ONNX Runtime 不可用，请更新系统或选择仅读姓名。"
					return nil
				}
			}
			return peopleConsent(mode, id == pmClear)
		}
	case pmScan:
		if people.result != nil {
			peopleCancel()
			people.follow = false
			people.paused = true
			people.last = "已暂停，可继续扫描"
			peopleRun(false, false)
		} else {
			people.paused = false
			peopleRun(true, true)
		}
	case pmSelect:
		u.filter(selected(u.choice))
	case pmPrev, pmNext:
		start, end := u.grid.page(u.pick, len(u.indexes))
		if id == pmPrev && start > 0 {
			u.selectItem(start - u.grid.size())
		}
		if id == pmNext && end < len(u.indexes) {
			u.selectItem(end)
		}
	case pmAlbumFull:
		u.toggleAlbum()
	case pmFull:
		return u.view(u.screen())
	case pmAssign, pmAccept, pmMerge, pmSeparate, pmSkip:
		if len(u.indexes) == 0 {
			return nil
		}
		m := u.entries[u.indexes[u.pick]]
		if !personVisible(m) {
			return errLocalOnly
		}
		target := cleanPerson(editText(u.edit))
		if id == pmAccept {
			target = m.Suggest
			if target == "" && m.Source == "姓名冲突" {
				target = m.Hint
			}
		}
		if id == pmSeparate {
			target = "单独 · " + strings.TrimPrefix(unnamedPerson(m), "未命名 · ")
		}
		if id == pmSkip {
			target = ""
		} else if target == "" {
			u.notice = "请填写姓名或选中待确认的匹配。"
			return nil
		}
		list := []personMember{m}
		if id == pmMerge {
			list = nil
			for _, v := range u.entries {
				if v.Name == m.Name {
					list = append(list, v)
				}
			}
			if !confirm(fmt.Sprintf("将「%s」的 %d 条人物标记全部改为「%s」？同名相册会合并。", m.Name, len(list), target)) {
				return nil
			}
		} else if id == pmSkip && !confirm("只移除此标记？不会删除原图。") {
			return nil
		}
		resume := people.result != nil && people.refresh
		peopleCancel()
		if e := peopleEdit(people.base, list, target); e != nil {
			return e
		}
		u.focus = target
		u.notice = "已在本机保存，原图保持不变。"
		people.follow = resume
		peopleRun(false, false)
	}
	return nil
}

func personCrop(img *image.RGBA, a [4]float64) *image.RGBA {
	if img == nil || a[2] <= 0 || a[3] <= 0 {
		return img
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	x, y := int((a[0]+a[2]/2)*float64(w)), int((a[1]+a[3]/2)*float64(h))
	ch := min(h, max(1, int(max(a[2]*float64(w), a[3]*float64(h))*1.65)))
	cw := min(w, ch*2)
	left, top := max(0, min(x-cw/2, w-cw)), max(0, min(y-ch/2, h-ch))
	crop := image.NewRGBA(image.Rect(0, 0, cw, ch))
	draw.Draw(crop, crop.Bounds(), img, image.Pt(left, top), draw.Src)
	return crop
}
func (u *peopleUI) paint(dc uintptr) {
	g := u.grid
	w, h := g.width, g.height
	box(dc, rect{0, 0, w, h}, bg, bg, 0)
	if privateMode() || vaultLocked() {
		return
	}
	label(dc, rect{20, 10, 204, 60}, tr("人物相册"), desk.title, ink, 0)
	label(dc, rect{204, 10, min(w-590, 375), 60}, tr([]string{"已停用", "仅按姓名", "AI 优先"}[people.mode]), font, teal, 0)
	if people.mode == 0 {
		box(dc, rect{22, 88, w - 22, h - 118}, white, studioLine, 19)
		label(dc, rect{60, 127, w - 60, 184}, tr("同一个人，收进同一本相册"), desk.title, ink, 0)
		for i, s := range []string{"选择「AI 人脸归类」，识别普通图库中的人脸，同一张合照可进入多个人物相册。", "先按人脸相似度分组，再用元数据辅助命名。同名不会自动合并，不确定的匹配由你确认。", "选择「仅读姓名」仅使用照片或同名 XMP 的人物标注，不分析人脸。", "照片不会上传。特征和姓名仅在本机加密保存，不随迁移包导出。停用后可以清除。"} {
			y := int32(197 + i*58)
			label(dc, rect{60, y, w - 46, y + 43}, tr(s), font, muted, 0x8000)
		}
	} else {
		n := g.size()
		label(dc, rect{g.selectorWidth() + 414, 82, w - 158, 119}, fmt.Sprintf(iqText("%d / %d  ·  %d 项", "%d / %d  ·  %d"), min(len(u.indexes), u.pick/n+1), (len(u.indexes)+n-1)/n, len(u.indexes)), smallFont, muted, 1|0x8000)
		start, end := g.page(u.pick, len(u.indexes))
		for i := start; i < end; i++ {
			p := u.entries[u.indexes[i]]
			if !personVisible(p) {
				continue
			}
			b := g.tile(i - start)
			fill, edge := uintptr(white), uintptr(studioLine)
			if i == u.pick {
				fill, edge = pale, teal
			}
			box(dc, b, fill, edge, 13)
			photo := rect{b.Left + 3, b.Top + 3, b.Right - 3, b.Bottom - 53}
			drawPic := func(item personMember, r rect) {
				if im := personCrop(u.thumbs.get(item.Path), item.Area); im != nil {
					flowRound(dc, r, 10, func() { drawGalleryImage(dc, im, r) })
				} else {
					box(dc, r, studioNavy, studioNavy, 9)
				}
			}
			if j, ok := u.covers[p.Suggest]; ok && personVisible(u.entries[j]) {
				l, r := photo, photo
				l.Right = (photo.Left+photo.Right)/2 - 2
				r.Left = l.Right + 4
				drawPic(p, l)
				drawPic(u.entries[j], r)
			} else {
				drawPic(p, photo)
			}
			label(dc, rect{b.Left + 10, b.Bottom - 52, b.Right - 7, b.Bottom - 26}, p.Name, boldFont, ink, 0x8000)
			note := p.Source
			if u.focus == "" {
				note = fmt.Sprintf("%d 项   ·   %s", u.counts[p.Name], note)
			}
			if p.Suggest != "" {
				note += " → " + p.Suggest
			} else if p.Source == "姓名冲突" {
				note += " · " + p.Hint
			}
			label(dc, rect{b.Left + 10, b.Bottom - 27, b.Right - 7, b.Bottom - 2}, note, smallFont, teal, 0x8000)
		}
		if len(u.indexes) == 0 {
			label(dc, rect{22, 133, w - 22, h - 134}, tr("暂无匹配标记。更新完成后可在下拉框中选择人物。"), font, muted, 1)
		}
		label(dc, rect{24, h - 87, w - 24, h - 54}, tr("双击封面进入相册，再双击看原图。待确认项左边为本图，右边为候选人。"), smallFont, muted, 0x8000)
	}
	label(dc, rect{24, h - 50, w / 2, h - 11}, u.status, smallFont, teal, 0x8000)
	label(dc, rect{w/2 + 8, h - 50, w - 24, h - 11}, u.notice, smallFont, ink, 0x8000)
}
func peopleProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := peopleView; u != nil && u.h == h {
		switch msg {
		case 0x24:
			if l != 0 && u.restore == nil {
				u.minSize(l)
				return 0
			}
		case wmSize:
			if w != 1 {
				u.resize()
			}
		case 0x7e:
			if u.restore != nil {
				u.toggleAlbum()
			}
		case 0x100:
			if u.albumKey(w, l) {
				return 0
			}
		case wmDestroy:
			u.quit()
			peopleView = nil
			return 0
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case wmTimer:
			if w == 1 {
				u.tick()
			} else if w == 88 {
				if privateMode() || vaultLocked() {
					closePeople()
					return 0
				}
				if u.status != peopleState() {
					u.refresh()
				}
			}
			return 0
		case 0x2b:
			return reviewButton(l, w == pmAlbumFull || w == pmMatch || w == pmAssign || w == pmAccept)
		case wmCommand:
			if w>>16 == 0 || w>>16 == 1 {
				e := u.action(w & 0xffff)
				if peopleView == u {
					if e != nil {
						u.notice = "操作失败，请检查本机文件或解锁后重试。"
					}
					u.refresh()
				}
			}
			return 0
		case 0x201, 0x203:
			p := point{int32(int16(l)), int32(int16(l >> 16))}
			g := u.grid
			start, end := g.page(u.pick, len(u.indexes))
			for i := start; i < end; i++ {
				if !g.tile(i - start).contains(p) {
					continue
				}
				t, _, _ := user.NewProc("GetMessageTime").Call()
				hit := overviewPress{p, uint32(t), i, u.entries[u.indexes[i]].Path}
				open := u.press.matches(hit, msg == 0x203)
				u.selectItem(i)
				if open && u.focus == "" {
					setSelection(u.choice, i+2)
					u.filter(i + 2)
				} else if open {
					describeError(u.view(clickScreen(h, p)))
				} else {
					u.press = hit
				}
				return 0
			}
		}
	}
	n, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return n
}
func init() {
	for zh, en := range map[string]string{"人物相册": "People", "拾景 · 人物相册": "WallpaperFlow · People", "AI 人脸归类": "Group by face", "仅读姓名": "Names", "仅按姓名": "Names only", "AI 优先": "Faces first", "本张改名": "Rename", "整组合并 / 改名": "Merge / rename", "确认匹配": "Confirm", "拆出这张": "Separate", "移除标记": "Unmark", "清除人物数据": "Erase people", "更新相册": "Refresh", "甄选规则": "Pick rules", "甄选审核台": "Pick review", "审美模型 6.0": "Taste 6.0"} {
		english[zh] = en
	}
}
