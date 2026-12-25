package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const scoreClass = "WallpaperFlow.ScoreBrowser"
const idScoreBrowser = 16940
const (
	sbMode = 16941 + iota
	sbLow
	sbApply
	sbSort
	sbTrash
	sbPage
	sbView
	sbRate
	sbReset
	sbRemove
	sbRestore
	sbPurge
	sbPrev
	sbNext
	sbAnalyze
)

type scoreBrowser struct {
	reviewWindow
	scoreTools
	mode, lower, upper, edit uintptr
	low                      int
	applied                  scoreFilter
	bin, desc, busy          bool
	rows                     []scoreEntry
	pick, anchor             int
	marks                    map[int]bool
	press                    overviewPress
	width, height            int32
	cols, lines              int
	paths                    []string
	epoch                    uint64
}

var scores *scoreBrowser
var scoresRegistered bool

func scoreWindow() uintptr {
	if scores != nil {
		return scores.h
	}
	return 0
}
func closeScoreBrowser() {
	if h := scoreWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}

type scoreView int

const (
	viewScores scoreView = iota
	viewCleanup
	scoreBinView
	viewMyRatings
)

func openScoreBrowser(floor int) error { return openScoreView(floor, viewScores) }
func openScoreView(floor int, view scoreView) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if scores != nil {
		u := scores
		if u.busy {
			return nil
		}
		err := u.switchView(view, floor)
		displayForm(u.h)
		return err
	}
	if !scoresRegistered {
		if e := register(scoreClass, scoreProc, whiteBrush); e != nil {
			return e
		}
		scoresRegistered = true
	}
	h, e := centered(scoreClass, iqText("拾景 · 照片评分", "WallpaperFlow · Photo ratings"), 1140, 772, peopleStyle)
	if e != nil {
		return e
	}
	setupScoreView(h, floor, view)
	displayForm(h)
	return nil
}

func setupScoreBrowser(h uintptr, floor int) { setupScoreView(h, floor, viewScores) }
func setupScoreView(h uintptr, floor int, view scoreView) {
	if floor <= 0 || floor > 100 {
		floor = 60
	}
	u := &scoreBrowser{low: floor}
	scores = u
	u.start(h)
	themeFrame(h)
	u.mode = formCombo(h, 20, 65, 159, []string{iqText("AI 原分", "AI score"), iqText("生效分数", "Effective"), iqText("未有 AI 评分", "Not analyzed"), iqText("已人工评分", "Reviewed"), iqText("全部图片", "All photos"), iqText("画质综合", "Quality"), iqText("喜爱预测", "Predicted"), iqText("我评区间", "My rating")}, sbMode)
	setSelection(u.mode, byAI)
	edit := func(x, y int32, n int) uintptr {
		c := formControl(h, "EDIT", strconv.Itoa(n), 0x810080|0x2000, x, y, 56, 30, 0)
		send(c, 0xc5, 3, 0)
		return c
	}
	u.lower = edit(192, 65, 0)
	u.upper = edit(271, 65, floor-1)
	u.edit = edit(0, 0, 80)
	for _, b := range []struct {
		id     uintptr
		zh, en string
	}{
		{sbApply, "筛选", "Filter"}, {sbLow, fmt.Sprintf("AI 低于 %d", floor), fmt.Sprintf("AI < %d", floor)},
		{sbSort, "低分在前 ↑", "Low first ↑"}, {sbTrash, "回收站", "Recycle bin"}, {sbPage, "全选本页", "Select page"}, {sbView, "查看大图", "Full view"},
		{sbRate, "设置我评", "Rate"}, {sbReset, "撤销我评", "Clear rating"}, {sbRemove, "移入回收站", "Recycle"},
		{sbRestore, "恢复到原位置", "Restore"}, {sbPurge, "永久删除…", "Delete forever…"}, {sbPrev, "‹", "‹"}, {sbNext, "›", "›"}, {sbAnalyze, "AI 分析", "Analyze"},
	} {
		u.button(b.id, iqText(b.zh, b.en), 0, 0, 1, 1)
	}
	u.setupTools()
	if e := u.switchView(view, floor); e != nil {
		u.notice = e.Error()
	}
	user.NewProc("SetTimer").Call(h, 2, 500, 0)
}

// Explicit menu destinations must not inherit a destructive selection or
// a hidden filter from the previously displayed page.
func (u *scoreBrowser) switchView(view scoreView, floor int) error {
	if floor < 1 || floor > 100 {
		floor = 60
	}
	u.low = floor
	setText(u.buttons[sbLow], fmt.Sprintf(iqText("AI 低于 %d", "AI < %d"), floor))
	u.clean = cleanOff
	u.facets = 0
	if view == viewCleanup {
		u.clean = cleanNear
		setSelection(u.mode, allScores)
	} else if view == viewMyRatings {
		u.setDescending(true)
		setSelection(u.mode, byManual85)
		setText(u.lower, "0")
		setText(u.upper, "100")
	} else if view == viewScores {
		u.setDescending(false)
		setSelection(u.mode, byAI)
		setText(u.lower, "0")
		setText(u.upper, strconv.Itoa(floor-1))
	}
	return u.changePage(view == scoreBinView)
}

func (u *scoreBrowser) changePage(bin bool) error {
	u.bin = bin
	u.binMode = 0
	u.groups = nil
	u.rows = nil
	u.marks = nil
	u.pick, u.anchor = 0, 0
	u.layout()
	err := u.reload(false)
	user.NewProc("InvalidateRect").Call(u.h, 0, 0, 0)
	return err
}
func (u *scoreBrowser) pageName() string {
	if u.bin {
		return iqText("拾景回收站", "Recycle bin")
	}
	if u.clean != cleanOff {
		return iqText("智能清理", "Smart cleanup")
	}
	if selected(u.mode) == byManual85 {
		return iqText("我的评分", "My ratings")
	}
	return iqText("照片评分", "Photo ratings")
}

func (u *scoreBrowser) layout() {
	setText(u.h, iqText("拾景 · ", "WallpaperFlow · ")+u.pageName())
	var r rect
	user.NewProc("GetClientRect").Call(u.h, uintptr(unsafe.Pointer(&r)))
	w, h := r.Right, r.Bottom
	if w < 1 || h < 1 {
		return
	}
	u.width, u.height = w, h
	u.cols = max(1, min(10, int(w-30)/192))
	u.lines = max(1, min(5, int(h-262)/150))
	move := func(c uintptr, x, y, width int32) {
		user.NewProc("SetWindowPos").Call(c, 0, uintptr(x), uintptr(y), uintptr(width), 34, 0x14)
	}
	btn := func(id uintptr, x, y, width int32) { move(u.buttons[id], x, y, width) }
	btn(sbApply, 340, 61, 87)
	btn(sbLow, 437, 61, 124)
	btn(sbSort, 571, 61, 122)
	btn(sbAnalyze, w-254, 61, 108)
	btn(sbTrash, w-137, 61, 117)
	btn(sbPrev, w-114, 13, 43)
	btn(sbNext, w-64, 13, 44)
	y := h - 72
	btn(sbPage, 20, y, 120)
	btn(sbView, 150, y, 119)
	move(u.edit, w-502, y, 58)
	btn(sbRate, w-435, y, 117)
	btn(sbReset, w-309, y, 121)
	btn(sbRemove, w-160, y, 140)
	btn(sbRestore, w-350, y, 148)
	btn(sbPurge, w-184, y, 164)
	for _, ctrl := range []uintptr{u.mode, u.lower, u.upper, u.edit, u.buttons[sbRate], u.buttons[sbReset], u.buttons[sbRemove], u.buttons[sbLow], u.buttons[sbSort], u.buttons[sbView], u.buttons[sbAnalyze]} {
		deskShow(ctrl, !u.bin)
	}
	deskShow(u.buttons[sbRestore], u.bin)
	deskShow(u.buttons[sbPurge], u.bin)
	if u.bin {
		back := iqText("返回评分", "Scores")
		if u.clean != cleanOff {
			back = iqText("返回清理", "Cleanup")
		}
		setText(u.buttons[sbTrash], back)
		setText(u.buttons[sbApply], iqText("刷新", "Refresh"))
	} else {
		setText(u.buttons[sbTrash], iqText("回收站", "Recycle bin"))
		setText(u.buttons[sbApply], iqText("筛选", "Filter"))
	}
	u.layoutTools(btn)
	u.loadPage()
}
func (u *scoreBrowser) page() (int, int) {
	size := max(1, u.cols*u.lines)
	start := max(0, u.pick) / size * size
	return start, min(len(u.rows), start+size)
}
func (u *scoreBrowser) tile(i int) rect {
	x, y := int32(i%u.cols), int32(i/u.cols)
	w, h := u.width-30, u.height-251
	return rect{20 + x*w/int32(u.cols), 150 + y*h/int32(u.lines), 10 + (x+1)*w/int32(u.cols), 140 + (y+1)*h/int32(u.lines)}
}
func (u *scoreBrowser) loadPage() {
	start, end := u.page()
	u.paths = nil
	dirs := activeDirs()
	for i := start; i < end; i++ {
		it := u.rows[i]
		path := it.item.Thumb
		if u.bin {
			path = ""
			if recycleTarget(it.record, dirs) == nil {
				path = it.record.Stored
			}
		} else if path == "" {
			path = it.item.Path
		}
		if it.item.Broken || vaultHidden(it.item.Path) || sensitivePending(it.record.Digest) {
			path = ""
		}
		u.paths = append(u.paths, path)
	}
	u.press = overviewPress{}
	u.preview(u.paths...)
}

// Windows forbids moving an item while its thumbnail decoder still holds it.
// Stop and join the single preview worker before a confirmed file operation.
func releaseScorePreviews() {
	if u := scores; u != nil && u.thumbs != nil {
		// Once a batch has drained the decoder, subsequent restores need no restart.
		u.thumbs.mu.Lock()
		pending := u.thumbs.loading != "" || len(u.thumbs.queue) > 0
		u.thumbs.mu.Unlock()
		if !pending {
			return
		}
		close(u.thumbs.stop)
		<-u.thumbs.done
		u.thumbs = newGalleryThumbs()
	}
}
func (u *scoreBrowser) reload(keep bool) error {
	u.notice = ""
	var rows []scoreEntry
	var err error
	if u.bin {
		rows, err = scoreTrash()
		now := time.Now()
		filtered := rows[:0]
		for _, it := range rows {
			if u.binMatch(it.record, now) {
				filtered = append(filtered, it)
			}
		}
		rows = filtered
	} else {
		mode := selected(u.mode)
		a, b := 0, 100
		if (scoreFilter{mode: mode}).ranged() {
			a, err = scoreNumber(editText(u.lower))
			if err != nil {
				return err
			}
			b, err = scoreNumber(editText(u.upper))
			if err != nil {
				return err
			}
			setText(u.lower, strconv.Itoa(a))
			setText(u.upper, strconv.Itoa(b))
			if a > b {
				return errors.New(iqText("最低分不能高于最高分。", "Minimum exceeds maximum."))
			}
		}
		for _, h := range []uintptr{u.lower, u.upper} {
			flag := uintptr(0)
			if (scoreFilter{mode: mode}).ranged() {
				flag = 1
			}
			user.NewProc("EnableWindow").Call(h, flag)
		}
		u.applied = scoreFilter{mode, a, b, u.desc}
		u.dist = [7]int{}
		rows = scoreScan(u.applied, u.facets, u.clean, &u.dist)
	}
	u.rows = rows
	u.reindex()
	u.epoch = catalogRevision()
	if !keep {
		u.pick = 0
	}
	u.pick = max(0, min(u.pick, len(rows)-1))
	u.anchor = u.pick
	u.marks = nil
	u.loadPage()
	return err
}

func (u *scoreBrowser) selectAt(i int, ctrl, shift bool) {
	if i < 0 || i >= len(u.rows) {
		return
	}
	u.notice = ""
	a, _ := u.page()
	if shift {
		if !ctrl || u.marks == nil {
			u.marks = map[int]bool{}
		}
		for j := min(u.anchor, i); j <= max(u.anchor, i); j++ {
			u.marks[j] = true
		}
	} else if ctrl {
		if u.marks == nil {
			u.marks = map[int]bool{u.pick: true}
		}
		if u.marks[i] {
			delete(u.marks, i)
		} else {
			u.marks[i] = true
		}
		u.anchor = i
	} else {
		u.marks = nil
		u.anchor = i
	}
	u.pick = i
	if start, _ := u.page(); start != a {
		u.loadPage()
	} else {
		u.redraw()
	}
}
func (u *scoreBrowser) chosen() []scoreEntry {
	if len(u.rows) == 0 {
		return nil
	}
	if u.marks == nil {
		return u.rows[u.pick : u.pick+1]
	}
	var out []scoreEntry
	for i, r := range u.rows {
		if u.marks[i] {
			out = append(out, r)
		}
	}
	return out
}
func (u *scoreBrowser) openImage() error {
	if u.bin || u.clean == cleanBroken || len(u.rows) == 0 {
		return nil
	}
	paths := make([]string, len(u.rows))
	for i, r := range u.rows {
		paths[i] = r.item.Path
	}
	return photoSequence(paths, u.pick).open(catFullScreen(), nil)
}

func (u *scoreBrowser) reindex() {
	u.groups = nil
	u.bytes = 0
	group := 0
	for i, it := range u.rows {
		u.bytes += it.record.Size
		if u.grouped() {
			if i == 0 || groupKey(u.rows[i-1], u.clean) != groupKey(it, u.clean) {
				group++
			}
			u.groups = append(u.groups, group)
		}
	}
	u.updateTools()
}
func (u *scoreBrowser) checkRange() error {
	f := u.applied
	if selected(u.mode) != f.mode || f.ranged() && (editText(u.lower) != strconv.Itoa(f.min) || editText(u.upper) != strconv.Itoa(f.max)) {
		return errors.New(iqText("范围已更改，请先点「筛选」。", "Range changed. Filter again first."))
	}
	return nil
}
func (u *scoreBrowser) action(id uintptr) error {
	if u.busy || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	u.busy = true
	defer func() { u.busy = false }()
	u.notice = ""
	switch id {
	case 2:
		closeScoreBrowser()
		return nil
	case sbTrash:
		return u.changePage(!u.bin)
	case sbMode, sbApply:
		return u.reload(false)
	case sbAnalyze:
		return openVisionCenter()
	case sbSort:
		u.setDescending(!u.desc)
		return u.reload(false)
	case sbLow:
		u.setDescending(false)
		u.facets = 0
		setSelection(u.mode, byAI)
		setText(u.lower, "0")
		setText(u.upper, strconv.Itoa(u.low-1))
		return u.reload(false)
	case sbPrev, sbNext:
		step := u.cols * u.lines
		if id == sbPrev {
			step = -step
		}
		u.selectAt(max(0, min(len(u.rows)-1, u.pick+step)), false, false)
		return nil
	case sbPage:
		start, end := u.page()
		u.marks = map[int]bool{}
		for i := start; i < end; i++ {
			u.marks[i] = true
		}
		return nil
	case sbView:
		return u.openImage()
	case sbRate, sbReset, sbRemove, sbRestore, sbPurge:
	default:
		return u.toolsAction(id)
	}
	if !u.bin {
		if u.clean == cleanBroken {
			return errors.New(iqText("读取失败的条目仅供检查。", "Unreadable files are read-only."))
		}
		if e := u.checkRange(); e != nil {
			return e
		}
	}
	rows := u.chosen()
	if len(rows) == 0 {
		return errors.New(iqText("请先选中照片。", "Select photos first."))
	}
	ask := func(text string) bool {
		return albumConfirm(u.h, text) && scores == u && !privateMode() && vaultGalleryAllowed()
	}
	if u.bin {
		if id != sbRestore && id != sbPurge {
			return nil
		}
		n, e := updateScoreBin(rows, id == sbPurge, ask)
		if n == 0 {
			if e != nil && scores == u {
				u.loadPage()
			}
			return e
		}
		rescan()
		duplicatesRefresh()
		if scores != u {
			return e
		}
		loadErr := u.reload(true)
		u.notice = fmt.Sprintf(iqText("已处理 %d 张。", "Processed %d."), n)
		return errors.Join(e, loadErr)
	}
	switch id {
	case sbRate, sbReset:
		n := 0
		text := iqText("清除我评，恢复按 AI 评分筛选", "Clear ratings and revert to AI")
		if id == sbRate {
			var e error
			n, e = scoreNumber(editText(u.edit))
			if e != nil {
				return e
			}
			text = fmt.Sprintf(iqText("我评设为 %d 分", "Rate %d"), n)
		}
		if !ask(fmt.Sprintf(iqText("%s？共 %d 张。相同内容共享我评，AI 原分保留。", "%s for %d photos? Identical content shares your rating. AI scores are retained."), text, len(rows))) {
			return nil
		}
		if e := rateScoreEntries(rows, n, id == sbReset); e != nil {
			return e
		}
		if scores != u {
			return nil
		}
		if e := u.reload(true); e != nil {
			return e
		}
		u.notice = fmt.Sprintf(iqText("已更新 %d 张。", "Updated %d."), len(rows))
	case sbRemove:
		reason := "review"
		if u.clean != cleanOff {
			reason = "cleanup-" + strconv.Itoa(u.clean)
		}
		n, e := recycleReviewed(rows, ask, reason)
		if n == 0 {
			if e != nil && scores == u {
				u.loadPage()
			}
			return e
		}
		rescan()
		duplicatesRefresh()
		if scores != u {
			return e
		}
		moved := map[string]bool{}
		for _, row := range rows[:n] {
			moved[row.item.Path] = true
			u.dist[scoreBand(row.score.ai)]--
		}
		keep := u.rows[:0]
		for _, it := range u.rows {
			if !moved[it.item.Path] {
				keep = append(keep, it)
			}
		}
		if u.grouped() {
			keep = scoreGroups(keep, u.clean)
		}
		u.rows = keep
		u.reindex()
		u.pick = max(0, min(u.pick, len(keep)-1))
		u.marks = nil
		u.anchor = u.pick
		u.loadPage()
		u.notice = fmt.Sprintf(iqText("已移入回收站 %d 张。", "Recycled %d."), n)
		if e != nil {
			return e
		}
	}
	return nil
}

func (u *scoreBrowser) paint(dc uintptr) {
	w, h := u.width, u.height
	box(dc, rect{0, 0, w, h}, bg, bg, 0)
	if privateMode() || !vaultGalleryAllowed() || u.cols < 1 {
		return
	}
	title := u.pageName()
	if u.bin {

		label(dc, rect{20, 62, 326, 95}, iqText("仅显示当前目录内尚未恢复的文件", "Unrestored files in active folders"), smallFont, muted, 0x8000)
	} else {
		label(dc, rect{248, 65, 271, 94}, "–", font, ink, 1)
	}
	u.drawTools(dc)
	label(dc, rect{20, 10, 224, 49}, title, headingFont, ink, 0)
	size := max(1, u.cols*u.lines)
	total := len(u.rows)
	label(dc, rect{682, 13, w - 122, 45}, fmt.Sprintf(iqText("%d 张 · %d/%d", "%d photos · %d/%d"), total, u.pick/size+1, max(1, (total+size-1)/size)), boldFont, teal, 2)
	start, end := u.page()
	if total == 0 {
		label(dc, rect{30, 150, w - 30, h - 107}, iqText("暂无匹配图片", "No matching photos"), headingFont, muted, 1)
	}
	for i := start; i < end; i++ {
		r := u.tile(i - start)
		row := u.rows[i]
		if vaultHidden(row.item.Path) || sensitivePending(row.record.Digest) {
			continue
		}
		chosen := u.marks == nil && i == u.pick || u.marks[i]
		fg, edge := uintptr(ink), uintptr(studioLine)
		if chosen {
			fg, edge = teal, teal
			box(dc, r, edge, edge, 14)
			r = flowInset(r, 2)
		}
		box(dc, r, white, edge, 12)
		pic := rect{r.Left + 3, r.Top + 3, r.Right - 3, r.Bottom - 34}
		if i-start < len(u.paths) {
			u.picture(dc, u.paths[i-start], pic)
		}
		name := filepath.Base(row.item.Path)
		if u.grouped() && i < len(u.groups) {
			star := ""
			if i == 0 || u.groups[i-1] != u.groups[i] {
				star = "★ "
			}
			name = fmt.Sprintf("%s#%d  %s", star, u.groups[i], name)
		}
		if chosen {
			name = "✓ " + name
		}
		label(dc, rect{r.Left + 10, r.Bottom - 32, r.Right - 7, r.Bottom - 3}, name, smallFont, fg, 0x8000)
		chip := iqText("AI 未评分", "No AI")
		tint := uintptr(studioTeal)
		if u.bin {
			chip = time.Unix(row.record.At, 0).Format("01-02") + fmt.Sprintf(" · %.1f MB", float64(row.item.Size)/(1<<20))
		} else {
			s := row.score
			chip = s.label()
			if s.effective() >= 0 && s.effective() < u.low {
				tint = 0xffbe82
			}
			if u.applied.mode == byQuality85 || u.applied.mode == byPreference85 {
				key := iqText("画质", "Quality")
				if u.applied.mode == byPreference85 {
					key = iqText("喜爱", "Taste")
				}
				chip = fmt.Sprintf("%s %d", key, row.metric)
			}
		}
		b := rect{r.Left + 9, r.Top + 9, min(r.Right-8, r.Left+166), r.Top + 37}
		box(dc, b, studioNavy, studioNavy, 14)
		label(dc, b, chip, smallFont, tint, 1|0x8000)
	}
	count := len(u.marks)
	if u.marks == nil && total > 0 {
		count = 1
	}
	info := fmt.Sprintf(iqText("已选 %d 张", "Selected %d"), count)
	if total > 0 {
		info += "     " + u.rows[u.pick].item.Path
	}
	label(dc, rect{20, h - 105, w - 18, h - 76}, info, smallFont, ink, 0x8000)
	if !u.bin {
		label(dc, rect{w - 615, h - 72, w - 513, h - 39}, iqText("我评 0–100", "Rate 0–100"), smallFont, ink, 2)
	}
	hint := u.notice
	if hint == "" {
		hint = iqText("Ctrl 多选 · Shift 连选 · 滚轮翻页 · 双击看大图 · 我评优先，AI 原分保留", "Ctrl/Shift to select · Scroll for pages · Double-click to open · Ratings override AI")
		if u.clean == cleanOff && u.facets != 0 && !u.bin {
			var names []string
			for i, s := range scoreFacetLabels() {
				if u.facets&(1<<i) != 0 {
					names = append(names, s)
				}
			}
			hint = strings.Join(names, " · ")
		}
		if u.grouped() {
			hint = iqText("★ 本组推荐 · 分组仅限当前结果，保留操作只勾选其他照片，确认后才会移动。", "★ Best in filtered set. Keep actions only select alternatives for review.")
		}
		if u.bin {
			hint = iqText("恢复不会覆盖同名文件。永久删除无法撤销。", "Restore never overwrites. Permanent deletion cannot be undone.")
		}
		if u.epoch != catalogRevision() && !u.bin {
			hint = iqText("图库或评分已变化，点「筛选」刷新结果。", "Library changed. Filter to refresh.")
		}
	}
	label(dc, rect{20, h - 36, w - 18, h - 5}, hint, smallFont, teal, 0x8000)
}

func scoreProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := scores; u != nil && u.h == h {
		run := func(id uintptr) {
			err := u.action(id)
			if scores == u {
				if err != nil {
					u.notice += err.Error()
				}
				u.redraw()
			}
		}
		switch msg {
		case wmDestroy:
			u.quit()
			scores = nil
			return 0
		case 0x24:
			if l != 0 {
				m := *(**[5]point)(unsafe.Pointer(&l))
				m[3] = point{1010, 565}
				return 0
			}
		case wmSize:
			if w != 1 {
				u.layout()
			}
			return 0
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x14:
			return 1
		case 0x135, 0x138:
			return formBackground(w)
		case 0x2b:
			return reviewButton(l, w == sbApply || w == sbRate || w == sbRestore)
		case wmTimer:
			if privateMode() || !vaultGalleryAllowed() {
				closeScoreBrowser()
				return 0
			}
			if w == 1 {
				u.tick()
			} else if u.epoch != catalogRevision() && !u.bin && u.notice == "" {
				u.notice = iqText("图库或评分已变化，点「筛选」刷新结果。", "Library changed. Filter to refresh.")
				u.redraw()
			}
			return 0
		case wmCommand:
			id := w & 0xffff
			if id != 0 && (w>>16 == 0 || w>>16 == 1) {
				run(id)
			}
			return 0
		case 0x20a:
			if int16(w>>16) > 0 {
				run(sbPrev)
			} else {
				run(sbNext)
			}
			return 0
		case 0x100:
			if u.busy {
				return 0
			}
			switch w {
			case 13:
				run(sbView)
			case 27:
				closeScoreBrowser()
			case 33:
				run(sbPrev)
			case 34:
				run(sbNext)
			case 'A':
				if keyPressed(17) {
					run(sbPage)
				}
			case 37, 38, 39, 40:
				u.selectAt(u.pick+[]int{-1, -u.cols, 1, u.cols}[w-37], false, keyPressed(16))
			}
			return 0
		case 0x201, 0x203:
			if u.busy || privateMode() || !vaultGalleryAllowed() {
				return 0
			}
			p := point{int32(int16(l)), int32(int16(l >> 16))}
			start, end := u.page()
			for i := start; i < end; i++ {
				if !u.tile(i - start).contains(p) {
					continue
				}
				user.NewProc("SetFocus").Call(h)
				t, _, _ := user.NewProc("GetMessageTime").Call()
				hit := overviewPress{p, uint32(t), i, u.rows[i].item.Path}
				open := u.press.matches(hit, msg == 0x203)
				u.selectAt(i, w&8 != 0, w&4 != 0)
				if open && w&12 == 0 {
					u.press = overviewPress{}
					run(sbView)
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
func init() { english["AI 评分浏览器"] = "AI score browser" }
func (u *scoreBrowser) setDescending(desc bool) {
	u.desc = desc
	name := iqText("低分在前 ↑", "Low first ↑")
	if desc {
		name = iqText("高分在前 ↓", "High first ↓")
	}
	setText(u.buttons[sbSort], name)
}
