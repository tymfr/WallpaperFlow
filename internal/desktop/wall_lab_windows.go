package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"
)

const (
	wlInsights = 22401 + iota
	wlHistory
	wlGallery
	wlReload
	wlDevice
	wlBack
	wlMore
	wlAll
	wlIn
	wlSeen
	wlPending
	wlOut
	wlPolicy
	wlAlbum
	wlBind
	wlPair
	wlPairSave
	wlIcon
	wlIconSave
	wlDates
	wlDisplay
	wlTheme
	wlPlay
	wlArt
	wlTimer
)
const wallLabClass = "WallpaperFlow.WallLab"

var wallLabRegistered bool
var wallLab *wallLabUI

type labEntry struct {
	path, reason string
	state        int
}
type wallLabUI struct {
	h                uintptr
	tab, group, page int
	c                map[uintptr]uintptr
	note, summary    string
	all              []labEntry
	list             []int
	visits           []wallVisit
	names, devices   []string
	task             <-chan artProgram
	stop             context.CancelFunc
	program          artProgram
	show             []artShot
	thumbs           *galleryThumbs
}

func openWallLab(tab int) error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if wallLab == nil {
		if !wallLabRegistered {
			if e := register(wallLabClass, wallLabProc, whiteBrush); e != nil {
				return e
			}
			wallLabRegistered = true
		}
		h, e := centered(wallLabClass, "拾景   ·   "+tr("桌面与画廊"), 840, 572, 0x02ca0000)
		if e != nil {
			return e
		}
		setupWallLab(h)
	}
	wallLab.showTab(tab)
	displayForm(wallLab.h)
	return nil
}
func wallLabWindow() uintptr {
	if wallLab != nil {
		return wallLab.h
	}
	return 0
}
func closeWallLab() {
	if wallLab != nil {
		user.NewProc("DestroyWindow").Call(wallLab.h)
	}
}

func setupWallLab(h uintptr) {
	u := &wallLabUI{h: h, c: map[uintptr]uintptr{}}
	wallLab = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, label string, x, y, w int32) {
		u.c[id] = formControl(h, "BUTTON", tr(label), 0x1000b, x, y, w, 38, id)
	}
	combo := func(id uintptr, x, y, w int32, list []string) {
		u.c[id] = formCombo(h, x, y, w, list, id)
		setSelection(u.c[id], 0)
	}
	btn(wlInsights, "轮换洞察", 22, 16, 138)
	btn(wlHistory, "历史与搭配", 169, 16, 149)
	btn(wlGallery, "沉浸画廊", 327, 16, 140)
	btn(wlReload, "刷新", 618, 16, 96)
	btn(2, "关闭", 722, 16, 96)
	combo(wlDevice, 22, 78, 160, nil)
	btn(wlBack, "‹", 700, 509, 52)
	btn(wlMore, "›", 764, 509, 52)
	for i := range 5 {
		btn(wlAll+uintptr(i), "", 22+int32(i)*161, 127, 151)
	}
	btn(wlPolicy, "轮换管理", 665, 73, 152)
	combo(wlAlbum, 196, 78, 290, nil)
	btn(wlBind, "绑定本屏", 499, 73, 145)
	btn(wlDisplay, "显示器设置", 656, 73, 162)
	combo(wlPair, 22, 137, 219, studioPairs)
	btn(wlPairSave, "应用搭配", 250, 132, 136)
	combo(wlIcon, 396, 137, 236, []string{"图标在左侧", "图标在右侧", "左侧多列图标", "不预留图标区", "图标在两侧"})
	btn(wlIconSave, "启用主体裁剪", 646, 132, 172)
	combo(wlDates, 620, 228, 198, []string{"全部记录", "今天", "昨天", "最近 7 天", "最近 30 天"})
	combo(wlTheme, 22, 78, 336, artThemes)
	btn(wlArt, "音乐与放映设置", 373, 73, 205)
	btn(wlPlay, "全屏放映", 593, 73, 225)
	user.NewProc("SetTimer").Call(h, wlTimer, 220, 0)
}
func (u *wallLabUI) redraw() { user.NewProc("InvalidateRect").Call(u.h, 0, 0) }
func (u *wallLabUI) showTab(tab int) {
	u.tab = max(0, min(2, tab))
	u.page = 0
	u.note = ""
	for id, h := range u.c {
		visible := id < wlDevice || id == wlDevice && u.tab != 2 || id >= wlBack && id <= wlMore || id >= wlAll && id <= wlPolicy && u.tab == 0 || id >= wlAlbum && id <= wlDisplay && u.tab == 1 || id >= wlTheme && u.tab == 2
		deskShow(h, visible)
	}
	if u.stop != nil {
		u.stop()
		u.stop = nil
		u.task = nil
	}
	if u.tab == 2 {
		setChoices(u.c[wlTheme], artThemes)
		u.program = artProgram{}
		u.show = nil
		u.task, u.stop = artCollectAsync()
		setSelection(u.c[wlTheme], artToday)
		u.note = tr("正在生成展览…")
		u.redraw()
		return
	}
	var labels []string
	u.devices = nil
	for i, m := range displays.screens {
		if i > 0 && mirrorMode() {
			break
		}
		labels = append(labels, fmt.Sprintf(tr("显示器 %d"), i+1))
		u.devices = append(u.devices, m.id)
	}
	setRawChoices(u.c[wlDevice], labels)
	setSelection(u.c[wlDevice], max(0, min(flowSlot(), len(labels)-1)))
	if tab == 1 {
		setSelection(u.c[wlPair], aiPairMode())
		setSelection(u.c[wlIcon], labConfig.Icons)
		u.timeline()
	}
	u.device()
}
func (u *wallLabUI) device() {
	slot := selected(u.c[wlDevice])
	if u.tab == 0 {
		u.insights(slot)
		return
	}
	b, e := loadAlbums()
	u.names = []string{""}
	labels := []string{tr("跟随目录或全局相册")}
	if e == nil {
		for _, a := range b.Albums {
			u.names = append(u.names, a.Name)
			labels = append(labels, albumNameForList(a))
		}
	}
	setRawChoices(u.c[wlAlbum], labels)
	n := slices.Index(u.names, screenAlbum(slot))
	setSelection(u.c[wlAlbum], max(0, n))
	if n < 0 {
		u.note = tr("绑定的相册已移除，请重新选择。")
	}
	u.redraw()
}
func (u *wallLabUI) timeline() {
	u.page = 0
	u.visits = nil
	now := time.Now()
	for _, v := range visitSnapshot(labTimeline) {
		if v.Session == sessionID() && historyMatches(time.Unix(v.Pair.Time, 0), now, selected(u.c[wlDates])) && !slices.ContainsFunc(v.Pair.Paths, func(p string) bool { return !pathUnder(p, activeDirs()) }) {
			u.visits = append(u.visits, v)
		}
	}
	u.note = tr("点击恢复整组。仅列出当前桌面，较早记录每 3 小时保留一组。")
	u.redraw()
}
func (u *wallLabUI) insights(slot int) {
	u.all = nil
	u.summary = ""
	var counts [5]int
	var pool *rotationPool
	deckPaths := map[string]bool{}
	if wall != nil && rotationEnabled() {
		pool = wall.rotationDeck()
		if d := pool.decks[rotationFeed(slot)]; d != nil {
			for _, it := range d.Items {
				deckPaths[it.Path] = true
			}
		}
	}
	feed := rotationFeed(slot)
	c := catalogLive.Load()
	now := time.Now().Unix()
	dirs := slotDirectory(slot)
	if len(dirs) == 0 {
		dirs = activeDirs()
	}
	for _, ref := range catalogPlayRefs(false) {
		path := ref.Path
		state := 4
		reason := ""
		switch {
		case ref.Broken:
			reason = "索引或解码失败"
		case !allowed(path):
			reason = "已排除或仅收藏模式"
		case !pathUnder(path, dirs):
			reason = "不在本屏目录"
		case !albumSlotAllows(slot, path):
			reason = "不符合本屏相册"
		case pool == nil:
			reason = "当前策略不统计轮次"
		case deckPaths[path]:
			item := pool.entries[path]
			state = 3
			reason = "等待本轮展示"
			if wall.rounds[feed][item.ID] {
				state = 2
				reason = "本轮已展示"
			} else if pool.cfg.Days > 0 && item.Last > now-int64(pool.cfg.Days)*86400 {
				reason = "近期已看，延后展示"
			}
		case !eligible95(slot, path):
			reason = "未达到评分或近期展示条件"
		case pool.entries[path].ID != "":
			reason = "重复内容或锁屏占用"
		default:
			reason = "等待队列更新"
			if c != nil && rotationRecommending() {
				c.mu.RLock()
				if r := c.rows[catKey(path)]; r != nil {
					switch {
					case r.Snooze > now:
						reason = "暂缓推荐"
					case sensitivePending(r.Digest):
						reason = "等待隐私复核"
					case skipRecommendation(r.Digest):
						reason = "低评分或已屏蔽推荐"
					}
				}
				c.mu.RUnlock()
			}
		}
		u.all = append(u.all, labEntry{path, reason, state})
		counts[0]++
		counts[state]++
		if state != 4 {
			counts[1]++
		}
	}
	for i, name := range []string{"图库", "可轮换", "本轮已看", "本轮未看", "未参与"} {
		value := fmt.Sprintf("%s   %d", tr(name), counts[i])
		if pool == nil && i != 0 {
			value = tr(name) + "   —"
		}
		setText(u.c[wlAll+uintptr(i)], value)
	}
	src := currentSource(slot)
	u.summary = fmt.Sprintf("%s · %s     %.1f%%", src.kind, src.name, 100*float64(counts[2])/float64(max(1, counts[1])))
	u.note = tr("选中上方数字查看原因，点击文件名全屏浏览。")
	if pool == nil {
		u.note = tr("当前策略不统计轮次，请在轮换管理中选择策略。")
		u.group = 0
	}
	if wall != nil && wall.locks[slot] != "" {
		u.note = tr("此屏已锁定，以下为解锁后的来源范围。")
	}
	u.filter(u.group)
}
func (u *wallLabUI) filter(group int) {
	u.group = group
	u.page = 0
	u.list = nil
	for i, v := range u.all {
		if group == 0 || group == 1 && v.state != 4 || v.state == group {
			u.list = append(u.list, i)
		}
	}
	u.redraw()
}
func (u *wallLabUI) size() (int, int) {
	switch u.tab {
	case 0:
		return len(u.list), 7
	case 1:
		return len(u.visits), 5
	}
	return len(u.show), 6
}
func (u *wallLabUI) changePage(delta int) {
	n, count := u.size()
	u.page = max(0, min(u.page+delta, (n-1)/count))
	if u.tab == 2 {
		if u.thumbs == nil {
			u.thumbs = newGalleryThumbs()
		}
		var paths []string
		for i := u.page * count; i < min(n, (u.page+1)*count); i++ {
			if p := u.show[i].path; allowed(p) && privacyLocalPath(p) {
				paths = append(paths, p)
			}
		}
		u.thumbs.update(paths)
	}
	u.redraw()
}
func (u *wallLabUI) selectArt() {
	u.page = 0
	u.show = u.program.selectTheme(selected(u.c[wlTheme]))
	u.note = tr("展览按本机策展规则筛选。空格暂停，T 时钟，D 日期，I 参数。")
	if len(u.show) == 0 {
		u.note = tr("本栏暂无可用图片。")
	}
	u.changePage(0)
}
func (u *wallLabUI) tick() {
	if privateMode() || !vaultGalleryAllowed() {
		closeWallLab()
		return
	}
	if u.thumbs != nil && u.thumbs.changed() {
		u.redraw()
	}
	select {
	case u.program = <-u.task:
		u.stop()
		u.stop = nil
		u.task = nil
		var labels []string
		for i, t := range artThemes {
			labels = append(labels, fmt.Sprintf("%s   ·   %d", tr(t), u.program.count[i]))
		}
		sel := selected(u.c[wlTheme])
		setRawChoices(u.c[wlTheme], labels)
		setSelection(u.c[wlTheme], sel)
		u.selectArt()
	default:
	}
}
func (u *wallLabUI) act(id, code uintptr) error {
	if privateMode() || !vaultGalleryAllowed() {
		closeWallLab()
		return nil
	}
	switch id {
	case 2:
		closeWallLab()
	case wlInsights, wlHistory, wlGallery:
		u.showTab(int(id - wlInsights))
	case wlReload:
		u.showTab(u.tab)
	case wlBack:
		u.changePage(-1)
	case wlMore:
		u.changePage(1)
	case wlDevice:
		if code == 1 {
			u.device()
		}
	case wlAll, wlIn, wlSeen, wlPending, wlOut:
		u.filter(int(id - wlAll))
	case wlPolicy:
		return openRotationDashboard(u.h)
	case wlDisplay:
		return command(idDisplaySettings)
	case wlDates:
		if code == 1 {
			u.timeline()
		}
	case wlBind:
		slot, n := selected(u.c[wlDevice]), selected(u.c[wlAlbum])
		if slot >= len(u.devices) || slot >= len(displays.screens) || u.devices[slot] != displays.screens[slot].id || n >= len(u.names) {
			return errPrivateData
		}
		if e := bindScreenAlbum(slot, u.names[n]); e != nil {
			return e
		}
		u.note = tr("已更新本屏来源，下次轮换生效。")
	case wlPairSave:
		if e := aiSetPair(selected(u.c[wlPair])); e != nil {
			return e
		}
		u.note = tr("已更新多屏搭配。")
	case wlIconSave:
		next := labConfig
		next.Icons = selected(u.c[wlIcon])
		if e := atomicJSON(dataPath(wallLabFile), next); e != nil {
			return e
		}
		labConfig = next
		labIcons.Store(int32(next.Icons))
		p := prefs
		p.Fit = "subject"
		if e := p.save(); e != nil {
			return e
		}
		prefs = p
		u.note = tr("已启用主体裁剪，下次换图时生效。")
	case wlTheme:
		if code == 1 && u.task == nil {
			u.selectArt()
		}
	case wlPlay:
		if u.task != nil {
			return errors.New(tr("正在生成展览…"))
		}
		opt := autoEngine.rules.Art.normalized()
		opt.Theme = selected(u.c[wlTheme])
		valid := u.program.selectTheme(opt.Theme)
		if len(valid) == 0 {
			return errors.New(tr("本栏暂无可用图片。"))
		}
		return artLaunch(valid, opt, artScreenBoxes(), false, false, true)
	case wlArt:
		return openArtGallery()
	}
	u.redraw()
	return nil
}

func (u *wallLabUI) openItem(pt point) error {
	if privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	n, count := u.size()
	for i := u.page * count; i < min(n, (u.page+1)*count); i++ {
		b := u.cell(i % count)
		if !b.contains(pt) {
			continue
		}
		if u.tab == 1 {
			if e := visitRestore(u.visits[i]); e != nil {
				return e
			}
			u.note = tr("已恢复整组壁纸。")
			u.redraw()
			return nil
		}
		var photos []string
		start := -1
		for j := 0; j < n; j++ {
			var path string
			if u.tab == 0 {
				path = u.all[u.list[j]].path
			} else {
				path = u.show[j].path
			}
			if !vaultHidden(path) && pathUnder(path, activeDirs()) {
				if i == j {
					start = len(photos)
				}
				photos = append(photos, path)
			}
		}
		if start < 0 {
			return errPrivateData
		}
		return photoSequence(photos, start).open(catFullScreen(), nil)
	}
	return nil
}
func (u *wallLabUI) cell(i int) rect {
	switch u.tab {
	case 0:
		y := int32(188 + 44*i)
		return rect{22, y, 818, y + 40}
	case 1:
		y := int32(271 + 46*i)
		return rect{22, y, 818, y + 41}
	}
	x, y := int32(22+268*(i%3)), int32(166+166*(i/3))
	return rect{x, y, x + 260, y + 158}
}
func (u *wallLabUI) paint(dc uintptr) {
	box(dc, rect{0, 0, 840, 572}, bg, bg, 0)
	if privateMode() || !vaultGalleryAllowed() {
		return
	}
	line := func(x, y, w int32, s string, f, c uintptr) { label(dc, rect{x, y, x + w, y + 30}, s, f, c, 0x8000) }
	n, count := u.size()
	if u.tab == 0 {
		line(205, 77, 450, u.summary, boldFont, ink)
	} else if u.tab == 1 {
		line(26, 177, 788, tr("专属相册优先于目录。主体裁剪为图标与任务栏预留空间，保留手动构图。"), smallFont, muted)
		line(26, 224, 520, tr("整组历史")+"   ·   "+desktopLabel(), headingFont, ink)
	} else {
		line(24, 122, 792, tr("那年今日按 EXIF 拍摄日期匹配，不使用文件修改时间。"), smallFont, muted)
	}
	if n == 0 {
		note := tr("暂无记录")
		if u.tab == 2 && u.task != nil {
			note = tr("正在生成展览…")
		} else if u.tab == 2 && selected(u.c[wlTheme]) == artToday {
			note = tr("没有往年同日的拍摄记录。可切换至其他主题。")
		}
		label(dc, rect{28, 322, 812, 375}, note, boldFont, muted, 1)
	}
	for i := u.page * count; i < min(n, (u.page+1)*count); i++ {
		r := u.cell(i % count)
		y := r.Top + 5
		box(dc, r, white, studioLine, 11)
		switch u.tab {
		case 0:
			v := u.all[u.list[i]]
			if vaultHidden(v.path) {
				continue
			}
			line(37, y, 70, fmt.Sprintf("%03d", i+1), smallFont, muted)
			line(115, y, 432, filepath.Base(v.path), font, ink)
			line(560, y, 250, tr(v.reason), smallFont, teal)
		case 1:
			v := u.visits[i].Pair
			if slices.ContainsFunc(v.Paths, vaultHidden) {
				continue
			}
			names := []string{}
			for _, p := range v.Paths {
				names = append(names, filepath.Base(p))
			}
			line(37, y, 168, time.Unix(v.Time, 0).Format("2006-01-02  15:04"), smallFont, muted)
			line(220, y, 495, strings.Join(names, "   ·   "), font, ink)
			line(734, y, 80, tr("恢复")+"  ↗", smallFont, teal)
		case 2:
			s := u.show[i]
			if !allowed(s.path) {
				continue
			}
			if img := u.thumbs.get(s.path); img != nil {
				frame := r
				frame.Bottom -= 34
				flowRound(dc, frame, 11, func() { drawGalleryImage(dc, img, frame) })
			}
			line(r.Left+10, r.Bottom-33, 241, filepath.Base(s.path), smallFont, ink)
		}
	}
	line(25, 514, 551, u.note, smallFont, teal)
	line(584, 514, 113, fmt.Sprintf("%d  /  %d", u.page+1, max(1, (n+count-1)/count)), boldFont, ink)
}
func wallLabProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := wallLab; u != nil && h == u.h {
		switch msg {
		case wmDestroy:
			if u.stop != nil {
				u.stop()
			}
			if u.thumbs != nil {
				close(u.thumbs.stop)
				<-u.thumbs.done
			}
			user.NewProc("KillTimer").Call(h, wlTimer)
			wallLab = nil
			return 0
		case wmTimer:
			u.tick()
			return 0
		case wmCommand, 0x202:
			var e error
			if msg == wmCommand {
				e = u.act(w&0xffff, w>>16)
			} else {
				e = u.openItem(point{int32(int16(l)), int32(int16(l >> 16))})
			}
			if e != nil && wallLab == u {
				u.note = e.Error()
				u.redraw()
			}
			return 0
		case 0x20a:
			if int16(w>>16) > 0 {
				u.changePage(-1)
			} else {
				u.changePage(1)
			}
			return 0
		case wmPaint:
			var ps paintStruct
			dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			if dc != 0 {
				u.paint(dc)
			}
			user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			return 0
		case 0x14:
			return 1
		case 0x135, 0x138:
			return formBackground(w)
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d == nil {
				return 0
			}
			id := uintptr(d.ID)
			fill, fg, edge := uintptr(white), uintptr(ink), uintptr(studioLine)
			if id == wlInsights+uintptr(u.tab) || d.State&1 != 0 || id == wlPlay || id == wlBind {
				fill, fg, edge = 0x08645d, 0xffffff, 0x08645d
			} else if id == wlAll+uintptr(u.group) || d.State&16 != 0 {
				edge = teal
				fg = teal
				fill = flowMix(white, teal, 15)
			}
			box(d.DC, d.Bounds, bg, bg, 0)
			box(d.DC, d.Bounds, fill, edge, 12)
			label(d.DC, d.Bounds, editText(d.Window), smallFont, fg, 1)
			return 1
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
