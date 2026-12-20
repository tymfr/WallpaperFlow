package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"sync/atomic"
)

const (
	healthClass  = "WFHealthReport"
	healthWidth  = 950
	healthHeight = 605
	checkMode    = 8400 + iota
	checkRun
	checkRows
	checkAll
	checkPrev = 8407 + iota
	checkNext
	checkOriginal
	checkReference
	checkMark
	checkMove
	checkUndo
	checkHistory
	checkRebind
)

type healthUI struct {
	reviewWindow
	mode, rows, root uintptr
	roots            []string
	inputs           [4]uintptr
	filter, page     int
	filtered         []int
	marked           map[int]bool
	tickets          []string
	report           healthReport
	done             chan healthReport
	cancel           context.CancelFunc
	progress         atomic.Int64
}

var healthView *healthUI
var healthRegistered bool

func healthWindow() uintptr {
	if healthView != nil {
		return healthView.h
	}
	return 0
}
func closeHealth() {
	if h := healthWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openHealth() error {
	if privateMode() {
		return nil
	}
	if healthView != nil {
		displayForm(healthView.h)
		return nil
	}
	if !healthRegistered {
		if err := register(healthClass, healthProc, whiteBrush); err != nil {
			return err
		}
		healthRegistered = true
	}
	h, e := centered(healthClass, tr("拾景 · 图库健康中心"), healthWidth, healthHeight, 0x02c80000)
	if e != nil {
		return e
	}
	setupHealth(h)
	displayForm(h)
	return nil
}
func setupHealth(h uintptr) {
	u := &healthUI{marked: map[int]bool{}}
	healthView = u
	u.start(h)
	u.mode = formCombo(h, 24, 82, 141, healthModes, checkMode)
	for i := range u.inputs {
		u.inputs[i] = formControl(h, "EDIT", "", 0x812081|0x10000, 180+int32(148*i), 82, 80, 29, 0)
	}
	p := healthPresets[1]
	if readJSON("health.json", &p) != nil || !p.valid() {
		p = healthPresets[1]
	}
	setSelection(u.mode, p.Mode)
	u.preset(p)
	u.button(checkRun, "开始扫描", 778, 75, 148, 41)
	u.rows = formControl(h, "LISTBOX", "", 0xa10101, 190, 167, 354, 310, checkRows)
	for i := 0; i <= len(healthLabels); i++ {
		u.button(checkAll+uintptr(i), "", 24, 147+int32(i*45), 154, 39)
	}
	u.button(checkPrev, "‹", 190, 484, 48, 33)
	u.button(checkNext, "›", 496, 484, 48, 33)
	u.button(checkOriginal, "预览原图", 568, 472, 108, 37)
	u.button(checkReference, "预览参考", 682, 472, 112, 37)
	u.button(checkMark, "勾选", 800, 472, 126, 37)
	u.root = formCombo(h, 24, 553, 292, nil, 0)
	u.refreshRoots()
	u.button(checkRebind, "迁移目录", 323, 548, 127, 38)
	u.button(checkHistory, "回收记录", 468, 548, 126, 38)
	u.button(checkUndo, "撤销上次", 602, 548, 126, 38)
	u.button(checkMove, "回收勾选项", 736, 548, 190, 38)
	u.notice = tr("检查下方目录或开始扫描，回收前请核对原图。")
	u.refresh()
}
func (u *healthUI) preset(p healthPlan) {
	for i, x := range []int{p.Resolution, p.Retention, p.Detail, p.Distance} {
		setText(u.inputs[i], strconv.Itoa(x))
		var enable uintptr
		if p.Mode == 3 {
			enable = 1
		}
		user.NewProc("EnableWindow").Call(u.inputs[i], enable)
	}
}
func (u *healthUI) plan() healthPlan {
	val := func(i int) int {
		n, e := strconv.Atoi(editText(u.inputs[i]))
		if e != nil {
			return -1
		}
		return n
	}
	return healthPlan{selected(u.mode), val(0), val(1), val(2), val(3)}
}
func (u *healthUI) scan() error {
	if u.done != nil {
		u.cancel()
		return nil
	}
	p := u.plan()
	if !p.valid() {
		return errors.New("百分比应为 1–100，细节阈值 0–100，相似距离 0–16。")
	}
	if err := atomicJSON(dataPath("health.json"), p); err != nil {
		return err
	}
	c := catalogLive.Load()
	if c == nil {
		return errors.New("图库未启动")
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.refreshRoots()
	u.cancel = cancel
	out := make(chan healthReport, 1)
	u.done = out
	u.progress.Store(0)
	u.report = healthReport{}
	u.marked = map[int]bool{}
	u.filter, u.page = 0, 0
	u.notice = tr("后台正在核对图片…")
	u.refresh()
	user.NewProc("EnableWindow").Call(u.mode, 0)
	for _, h := range u.inputs {
		user.NewProc("EnableWindow").Call(h, 0)
	}
	setText(u.buttons[checkRun], tr("取消扫描"))
	user.NewProc("SetTimer").Call(u.h, 2, 250, 0)
	screens, safe := curationScreens(displays.screens), healthProtected()
	go func() { out <- healthInspect(ctx, c, p, screens, safe, &u.progress) }()
	return nil
}
func (u *healthUI) poll() {
	select {
	case result := <-u.done:
		u.done = nil
		u.cancel()
		user.NewProc("KillTimer").Call(u.h, 2)
		user.NewProc("EnableWindow").Call(u.mode, 1)
		u.preset(u.plan())
		setText(u.buttons[checkRun], tr("重新扫描"))
		u.report = result
		if result.err != nil {
			u.report = healthReport{}
			u.notice = localizedJobMessage(result.err.Error())
			if errors.Is(result.err, context.Canceled) {
				u.notice = tr("扫描已取消。")
			}
		} else {
			u.notice = fmt.Sprintf(tr("已检查 %d 张，等待索引 %d 张。回收不释放磁盘空间。"), result.checked, result.pending)
		}
		u.refresh()
	default:
		u.notice = fmt.Sprintf(tr("已检查 %d 张…"), u.progress.Load())
		u.redraw()
	}
}

// Match the visible row count closely. Each native list insertion crosses
// the Win32 message boundary, so hidden rows cost time on every page turn.
const healthPage = 20

func (u *healthUI) refresh() {
	u.filtered = nil
	for i, x := range u.report.entries {
		if u.filter == 0 || x.issues&(1<<(u.filter-1)) != 0 {
			u.filtered = append(u.filtered, i)
		}
	}
	for i := 0; i <= len(healthLabels); i++ {
		text, n := tr("全部问题"), len(u.report.entries)
		if i > 0 {
			text, n = tr(healthLabels[i-1]), u.report.counts[i-1]
		}
		caption := fmt.Sprintf("%s  %d", text, n)
		h := u.buttons[checkAll+uintptr(i)]
		if editText(h) != caption {
			setText(h, caption)
		}
	}
	u.displayPage(0)
}
func (u *healthUI) displayPage(index int) {
	u.page = max(0, min(u.page, (len(u.filtered)-1)/healthPage))
	var lines []string
	for _, i := range u.filtered[u.page*healthPage : min((u.page+1)*healthPage, len(u.filtered))] {
		x := u.report.entries[i]
		prefix := "□  "
		if x.protected {
			prefix = "◆  "
		} else if u.marked[i] {
			prefix = "☑  "
		}
		lines = append(lines, prefix+filepath.Base(x.path))
	}
	jobListSet(u.rows, lines, index)
	u.syncPreview()
}
func (u *healthUI) current() (int, healthEntry) {
	pos := jobSelection(u.rows)
	if pos < 0 {
		return -1, healthEntry{}
	}
	n := u.page*healthPage + pos
	if n >= len(u.filtered) {
		return -1, healthEntry{}
	}
	i := u.filtered[n]
	return i, u.report.entries[i]
}
func (u *healthUI) syncPreview() {
	i, x := u.current()
	title := "勾选"
	if u.marked[i] {
		title = "取消勾选"
	} else if x.protected {
		title = "已保护"
	}
	if editText(u.buttons[checkMark]) != tr(title) {
		setText(u.buttons[checkMark], tr(title))
	}
	for id, on := range map[uintptr]bool{checkOriginal: i >= 0 && x.issues&healthBroken == 0, checkReference: x.keep != "", checkMark: i >= 0 && !x.protected, checkMove: len(u.marked) > 0, checkUndo: len(u.tickets) > 0 && u.done == nil, checkPrev: u.page > 0, checkNext: (u.page+1)*healthPage < len(u.filtered)} {
		var flag uintptr
		if on {
			flag = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], flag)
	}
	u.preview(x.thumb)
}
func (u *healthUI) action(id uintptr) error {
	i, x := u.current()
	switch {
	case id == 2:
		closeHealth()
	case id == checkRun:
		return u.scan()
	case id == checkRebind:
		return u.rebind()
	case id == checkMode:
		mode := selected(u.mode)
		if mode < len(healthPresets) {
			u.preset(healthPresets[mode])
		} else {
			u.preset(u.plan())
		}
	case id >= checkAll && id < checkPrev:
		prev := checkAll + uintptr(u.filter)
		u.filter = int(id - checkAll)
		user.NewProc("InvalidateRect").Call(u.buttons[prev], 0, 0)
		user.NewProc("InvalidateRect").Call(u.buttons[id], 0, 0)
		u.page = 0
		u.refresh()
	case id == checkPrev || id == checkNext:
		if id == checkPrev {
			u.page--
		} else {
			u.page++
		}
		u.displayPage(0)
	case id == checkRows:
		u.syncPreview()
	case id == checkOriginal && i >= 0:
		return pageSequence(len(u.filtered), u.page*healthPage+jobSelection(u.rows), func(j int) string { return u.report.entries[u.filtered[j]].path }).open(catFullScreen(), nil)
	case id == checkReference && x.keep != "":
		return photoSequence([]string{x.path, x.keep}, 1).open(catFullScreen(), nil)
	case id == checkMark && i >= 0 && !x.protected:
		if u.marked[i] {
			delete(u.marked, i)
		} else if len(u.marked) < 50 {
			u.marked[i] = true
		} else {
			return errors.New("单次最多回收 50 张，请分批选择。")
		}
		u.displayPage(jobSelection(u.rows))
	case id == checkMove && len(u.marked) > 0:
		var items []healthEntry
		for n, e := range u.report.entries {
			if u.marked[n] {
				items = append(items, e)
			}
		}
		tickets, err := healthMove(u.h, items, func(h uintptr, msg string) bool { return albumConfirm(h, msg) && healthView == u })
		if len(tickets) > 0 {
			u.tickets = tickets
			u.notice = fmt.Sprintf(tr("已移入回收站 %d 张。索引更新后请重新扫描。"), len(tickets))
			u.invalidateReport()
		}
		return err
	case id == checkUndo && len(u.tickets) > 0:
		if !albumConfirm(u.h, tr("确认恢复上次操作回收的图片？同名文件不会被覆盖。")) || healthView != u {
			return nil
		}
		n, err := healthRestore(u.tickets)
		if err == nil {
			u.tickets = nil
		}
		u.notice = fmt.Sprintf(tr("已恢复 %d 张。索引更新后请重新扫描。"), n)
		u.invalidateReport()
		return err
	case id == checkHistory:
		if err := openDuplicates(); err != nil {
			return err
		}
		if duplicatesUI.window != 0 {
			setSelection(duplicatesUI.mode, 2)
			duplicatesRefresh()
		}
	}
	return nil
}
func (u *healthUI) invalidateReport() {
	rescan()
	duplicatesRefresh()
	u.marked = map[int]bool{}
	u.report = healthReport{}
	u.refresh()
}
func (u *healthUI) paint(dc uintptr) {
	box(dc, rect{0, 0, healthWidth, healthHeight}, bg, bg, 0)
	label(dc, rect{24, 3, 300, 46}, tr("图库健康中心"), desk.title, ink, 0)
	var markedBytes int64
	for n := range u.marked {
		if n >= 0 && n < len(u.report.entries) {
			markedBytes += u.report.entries[n].size
		}
	}
	label(dc, rect{301, 5, 925, 43}, fmt.Sprintf(tr("待复核 %.1f MB  ·  完全重复 %.1f MB  ·  勾选 %d 张 / %.1f MB"), float64(u.report.possible)/(1<<20), float64(u.report.exact)/(1<<20), len(u.marked), float64(markedBytes)/(1<<20)), smallFont, teal, 2)
	label(dc, rect{24, 47, 164, 78}, tr("检查方案"), smallFont, muted, 0)
	for i, name := range []string{"分辨率下限 %", "画面保留 %", "细节阈值", "相似距离"} {
		x := int32(180 + i*148)
		label(dc, rect{x, 47, x + 145, 78}, tr(name), smallFont, muted, 0x8000)
	}
	box(dc, rect{24, 129, 926, 130}, studioLine, studioLine, 0)
	label(dc, rect{189, 133, 544, 166}, tr("双击查看原图    ◆ 已保护"), smallFont, muted, 0)
	label(dc, rect{243, 483, 492, 519}, fmt.Sprintf("%d  /  %d", u.page+1, max(1, (len(u.filtered)+healthPage-1)/healthPage)), font, muted, 1)
	i, x := u.current()
	box(dc, rect{563, 144, 926, 458}, white, studioLine, 14)
	if i < 0 {
		label(dc, rect{575, 240, 914, 280}, "\ue8b9", desk.symbol, teal, 1)
		label(dc, rect{575, 282, 914, 323}, tr("暂无待复核项目"), boldFont, ink, 1)
	} else {
		u.picture(dc, x.thumb, rect{574, 155, 915, 329})
		label(dc, rect{576, 332, 911, 359}, filepath.Base(x.path), boldFont, ink, 0x8000)
		label(dc, rect{576, 359, 911, 386}, fmt.Sprintf("%d × %d  ·  %.2f MB", x.width, x.height, float64(x.size)/(1<<20)), smallFont, muted, 0)
		studioWrap(dc, rect{576, 387, 911, 430}, x.reasons(), teal)
		desc := filepath.Dir(x.path)
		if x.keep != "" {
			desc = tr("参考图片") + "  " + filepath.Base(x.keep)
		}
		label(dc, rect{576, 427, 911, 453}, desc, smallFont, muted, 0x4000)
	}
	box(dc, rect{24, 543, 926, 544}, studioLine, studioLine, 0)
	label(dc, rect{24, 515, 926, 544}, u.notice, smallFont, muted, 0x8000)
}
func healthProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := healthView; u != nil && u.h == h {
		switch msg {
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x2b:
			return reviewButton(l, w == checkRun || w == checkAll+uintptr(u.filter))
		case 0x135, 0x138:
			return formBackground(w)
		case wmTimer:
			if w == 2 {
				u.poll()
			} else {
				u.tick()
			}
			return 0
		case wmCommand:
			id, event := w&0xffff, w>>16
			if id == checkRows && event == 2 {
				id = checkOriginal
				event = 0
			}
			if id != 0 && !privateMode() && event <= 1 {
				if e := u.action(id); e != nil && u == healthView {
					u.notice = localizedJobMessage(e.Error())
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
			}
			u.quit()
			healthView = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
