package desktop

import (
	"errors"
	"fmt"
	"math/bits"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

// Other windows can move or restore files while the bin is visible.
// Rebuild selection by transaction, never by the previous row number.
func refreshRecycleViews() {
	duplicatesRefresh()
	u := scores
	if u == nil || u.busy || !u.bin || privateMode() || !vaultGalleryAllowed() {
		return
	}
	keep := map[recycleRecord]bool{}
	for _, item := range u.chosen() {
		keep[item.record] = true
	}
	if err := u.reload(true); err != nil {
		u.notice = err.Error()
	}
	u.marks = map[int]bool{}
	for i, row := range u.rows {
		if keep[row.record] {
			if len(u.marks) == 0 {
				u.pick = i
				u.anchor = i
			}
			u.marks[i] = true
		}
	}
	u.loadPage()
}

// Match the exact transaction, since a filename can be reused.
func (u *scoreBrowser) focusRecord(record recycleRecord) error {
	for i, row := range u.rows {
		if row.record == record && record.Stored != "" && record.Restored == 0 {
			u.selectAt(i, false, false)
			return nil
		}
	}
	u.marks = map[int]bool{}
	u.notice = iqText("这条记录已变化或不在当前图库，请刷新后再选择。", "Record changed or outside this library. Refresh and select again.")
	u.redraw()
	return errPrivateData
}

func openScoreCleanup() error { return openScoreView(prefs.ScoreGate.Minimum, viewCleanup) }
func openScoreRecycle() error { return openScoreView(prefs.ScoreGate.Minimum, scoreBinView) }

const (
	sbExplain = 17301 + iota
	sbMore
	sbSaveAlbum
	sbClean
	sbKeep1
	sbKeep3
	sbJump
	sbBatch
	sbBinFilter
	sbBand
)

type scoreTools struct {
	facets   scoreFacets
	dist     [7]int
	clean    int
	binMode  int
	binDir   string
	binBatch int64
	bytes    int64
	groups   []int
}

func (u *scoreBrowser) setupTools() {
	for i, s := range []string{
		iqText("详情", "Details"), iqText("组合筛选 ▾", "Filters ▾"), iqText("存为相册", "Save album"), iqText("智能清理 ▾", "Cleanup ▾"),
		iqText("选中其余 · 留最佳 1 张", "Select all but best"), iqText("选中其余 · 留最佳 3 张", "Select all but top 3"), iqText("下一组 ›", "Next set ›"), iqText("选中同一批次", "Select batch"), iqText("筛选回收记录 ▾", "Filter bin ▾"),
	} {
		u.button(sbExplain+uintptr(i), s, 0, 0, 1, 1)
	}
	for i := range scoreBands {
		u.button(sbBand+uintptr(i), "", 0, 0, 1, 1)
	}
}
func (u *scoreBrowser) grouped() bool {
	return !u.bin && (u.clean == cleanNear || u.clean == cleanExact)
}
func (u *scoreBrowser) layoutTools(btn func(uintptr, int32, int32, int32)) {
	w := u.width
	show := func(id uintptr, x, y, width int32, visible bool) {
		btn(id, x, y, width)
		deskShow(u.buttons[id], visible)
	}
	normal := !u.bin && u.clean == cleanOff
	show(sbExplain, 226, 13, 82, true)
	show(sbMore, 316, 13, 110, normal)
	show(sbSaveAlbum, 434, 13, 112, normal)
	show(sbClean, 554, 13, 122, !u.bin)
	show(sbBatch, 316, 13, 160, u.bin)
	show(sbBinFilter, 484, 13, 156, u.bin)
	for i := range scoreBands {
		dx := (w - 40) / 7
		show(sbBand+uintptr(i), 20+int32(i)*dx, 106, dx-5, normal)
	}
	show(sbKeep1, w-580, 106, 202, u.grouped())
	show(sbKeep3, w-367, 106, 202, u.grouped())
	show(sbJump, w-154, 106, 134, u.grouped())
	deskShow(u.buttons[sbSort], !u.bin && !u.grouped())
}
func (u *scoreBrowser) updateTools() {
	if u.bin {
		return
	}
	if u.clean == cleanOff {
		s := iqText("组合筛选 ▾", "Filters ▾")
		if u.facets != 0 {
			s = fmt.Sprintf(iqText("条件 %d ▾", "Filters %d ▾"), bits.OnesCount32(uint32(u.facets)))
		}
		setText(u.buttons[sbMore], s)
		for i, ab := range scoreBands {
			title := fmt.Sprintf("%d–%d", ab[0], ab[1])
			if ab[0] < 0 {
				title = iqText("未评", "None")
			}
			setText(u.buttons[sbBand+uintptr(i)], fmt.Sprintf("%s · %d", title, u.dist[i]))
		}
	}
}

func (u *scoreBrowser) drawTools(dc uintptr) {
	w := u.width
	if u.bin {
		title := fmt.Sprintf(iqText("本次筛选共 %.2f MB", "Filtered files · %.2f MB"), float64(u.bytes)/(1<<20))
		if u.binMode != 0 {
			title += "   ·   " + binFilters()[u.binMode]
		}
		label(dc, rect{20, 105, w - 20, 140}, title, boldFont, teal, 0x8000)
	} else if u.clean != cleanOff {
		s := cleanLabels()[u.clean]
		if u.grouped() {
			if u.pick < len(u.groups) {
				s += fmt.Sprintf(iqText(" · 第 %d/%d 组", " · Set %d/%d"), u.groups[u.pick], u.groups[len(u.groups)-1])
			}
		} else {
			s += fmt.Sprintf("    ·    %.2f MB", float64(u.bytes)/(1<<20))
		}
		label(dc, rect{20, 105, w - 590, 140}, s, boldFont, teal, 0x8000)
	} else if peak := slices.Max(u.dist[:]); peak > 0 {
		dx := (w - 40) / 7
		for i, n := range u.dist {
			if n > 0 {
				x := 20 + int32(i)*dx
				box(dc, rect{x, 141, x + max(2, int32(int(dx-5)*n/peak)), 144}, teal, teal, 2)
			}
		}
	}
}
func (u *scoreBrowser) menu(labels []string, checked uint32) int {
	h, _, _ := user.NewProc("CreatePopupMenu").Call()
	if h == 0 {
		return -1
	}
	defer user.NewProc("DestroyMenu").Call(h)
	for i, l := range labels {
		flag := uintptr(0)
		if checked&(1<<i) != 0 {
			flag = 8
		}
		menuItem(h, uintptr(i+1), l, flag)
	}
	pt, _ := cursorPoint()
	id, _, _ := user.NewProc("TrackPopupMenu").Call(h, 0x102, uintptr(pt.X), uintptr(pt.Y), 0, u.h, 0)
	if scores != u || privateMode() || !vaultGalleryAllowed() || id > uintptr(len(labels)) {
		return -1
	}
	return int(id) - 1
}

func (u *scoreBrowser) useCleanup(mode int) error {
	u.clean = mode
	u.facets = 0
	setSelection(u.mode, allScores)
	u.layout()
	return u.reload(false)
}

func (u *scoreBrowser) saveDynamic() error {
	if albumsUI.window != 0 {
		return errors.New(iqText("请先保存并关闭相册管理窗口。", "Finish editing and close Albums first."))
	}
	if e := u.checkRange(); e != nil {
		return e
	}
	name := iqText("评分", "Scores") + " · " + time.Now().Format("01-02 15:04:05")
	if !albumConfirm(u.h, fmt.Sprintf(iqText("保存动态相册「%s」？当前匹配 %d 张，后续随评分和条件自动更新。可在智能相册中改名。", "Save dynamic album %s with %d current matches? Rename it in Albums."), name, len(u.rows))) || scores != u || !vaultGalleryAllowed() {
		return nil
	}
	b, e := loadAlbums()
	if e != nil {
		return e
	}
	if e = b.save(-1, album{Name: name, Query: scoreAlbumRule(u.applied, u.facets)}); e != nil {
		return e
	}
	u.notice = iqText("已保存动态相册 · ", "Saved · ") + name
	return nil
}

func scoreValue(n int) string {
	if n < 0 {
		return "—"
	}
	return strconv.Itoa(n)
}
func scoreDetails(it scoreEntry, bin bool) string {
	s := it.score
	text := it.item.Path + fmt.Sprintf("\n%.2f MB\n\n", float64(it.item.Size)/(1<<20))
	text += fmt.Sprintf(iqText("AI 原分 %s    我评 %s    生效分数 %s", "AI %s    My rating %s    Effective %s"), scoreValue(s.ai), scoreValue(s.mine), scoreValue(s.effective()))
	if bin {
		reason := iqText("未记录", "Unknown")
		if it.record.Reason == "review" {
			reason = iqText("人工复核", "Review")
		}
		if key, ok := strings.CutPrefix(it.record.Reason, "cleanup-"); ok {
			if n, e := strconv.Atoi(key); e == nil && n > 0 && n < len(cleanLabels()) {
				reason = cleanLabels()[n]
			}
		}
		return text + "\n\n" + time.Unix(it.record.At, 0).Format("2006-01-02 15:04:05") + " · " + reason
	}
	r, ok := scoreRow(it.item.Path)
	if !ok || r.Digest != it.record.Digest || sensitivePending(r.Digest) || vaultHidden(it.item.Path) {
		return iqText("图片已变化，请先刷新。", "Refresh this view first.")
	}
	text += fmt.Sprintf("\n%d × %d   ·   %s", r.Width, r.Height, r.Camera)
	if r.Broken {
		return text + iqText("\n读取失败，请核对原图。", "\nCannot decode. Check the source file.")
	}
	if r.AI == nil || r.AI.Version != aiVersion {
		return text + iqText("\n还没有当前版本的 AI 分析。", "\nNo current AI analysis yet.")
	}
	quality, predicted := photoScore85(&r)
	text += fmt.Sprintf(iqText("\n画质综合 %s    喜爱预测 %s", "\nQuality %s    Predicted taste %s"), scoreValue(quality), scoreValue(predicted))
	a := r.AI
	v := taste6Score(r.Digest, r.AutoTags, *a, 50)
	text += fmt.Sprintf(iqText("\n\n美感 %d    技术质量 %d    桌面适配 %d\n构图 %d    色彩 %d    简洁度 %d", "\n\nAesthetic %d    Technical %d    Fit %d\nComposition %d    Color %d    Clean %d"), a.Aesthetic, a.Technical, a.Fit, a.Composition, a.Color, a.Clean)
	if v.HasPortrait {
		text += fmt.Sprintf(iqText("\n人像偏好 %d", "\nPortrait preference %d"), v.Portrait)
	}
	if v.Trained {
		text += fmt.Sprintf(iqText("\n个人模型预测 %d  ·  置信度 %d", "\nPredicted taste %d  ·  Confidence %d"), v.Predicted, v.Confidence)
	}
	if r.HealthDetail > 0 {
		text += fmt.Sprintf(iqText("\n细节 %d", "\nDetail %d"), r.HealthDetail-1)
	}
	text += fmt.Sprintf(iqText("\n平均亮度 %.0f%%", "\nMean brightness %.0f%%"), 100*r.Brightness)
	if p := taste6Options(tasteCurrent()); p.weighted() {
		weights := p.Weights
		if !v.HasPortrait {
			weights[1] = 0
		}
		text += fmt.Sprintf(iqText("\n\n当前权重 · 偏好 / 人像 / 质量 / 技术 / 适配\n%v", "\n\nCurrent weights · Taste / Portrait / Quality / Technical / Fit\n%v"), weights)
	} else {
		text += iqText("\n\nAI 综合分 · 美感 30%，技术和适配各 15%，\n构图、色彩、简洁度、偏好各 10%。", "\n\nAI · Aesthetic 30%, technical and fit 15% each,\ncomposition, color, clean and taste 10% each.")
	}
	text += iqText("\n各项为当前估算。修改我评后保留当时的 AI 原分。", "\nCurrent estimates can differ from the saved original AI score.")
	return text
}

func binFilters() []string {
	return []string{iqText("全部回收记录", "All records"), iqText("最近 7 天", "Last week"), iqText("超过 30 天", "Older than 30 days"), iqText("所选照片的原目录", "Selected folder"), iqText("所选照片的同一批次", "Selected batch"), iqText("智能清理移入", "From cleanup")}
}
func (u *scoreBrowser) binMatch(r recycleRecord, now time.Time) bool {
	switch u.binMode {
	case 1:
		return r.At >= now.AddDate(0, 0, -7).Unix()
	case 2:
		return r.At < now.AddDate(0, 0, -30).Unix()
	case 3:
		return strings.EqualFold(filepath.Dir(r.Path), u.binDir)
	case 4:
		return r.Batch != 0 && r.Batch == u.binBatch
	case 5:
		return strings.HasPrefix(r.Reason, "cleanup-")
	}
	return true
}

func (u *scoreBrowser) selectBatch() error {
	if len(u.rows) == 0 || u.rows[u.pick].record.Batch == 0 {
		return errors.New(iqText("没有可用批次。", "No batch metadata."))
	}
	u.marks = map[int]bool{}
	for i, r := range u.rows {
		if r.record.Batch == u.rows[u.pick].record.Batch {
			u.marks[i] = true
		}
	}
	return nil
}

func (u *scoreBrowser) markAlternates(keep int) error {
	if !u.grouped() || len(u.groups) == 0 {
		return nil
	}
	u.marks = map[int]bool{}
	var bytes int64
	for i, n := range u.groups {
		if n != u.groups[u.pick] {
			continue
		}
		if keep > 0 {
			keep--
			continue
		}
		r := u.rows[i]
		if !albumProtected(r.item.Path) {
			u.marks[i] = true
			bytes += r.item.Size
		}
	}
	u.notice = fmt.Sprintf(iqText("本组选中 %d 张 · %.2f MB，跳过保护项。核对后可移入回收站。", "Selected %d alternatives · %.2f MB. Protected items skipped. Review before recycling."), len(u.marks), float64(bytes)/(1<<20))
	return nil
}

func (u *scoreBrowser) toolsAction(id uintptr) error {
	if id == sbExplain && len(u.rows) > 0 {
		if r := u.rows[u.pick]; vaultHidden(r.item.Path) || sensitivePending(r.record.Digest) {
			return errLocalOnly
		}
		text := scoreDetails(u.rows[u.pick], u.bin)
		user.NewProc("MessageBoxW").Call(u.h, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide(iqText("评分与文件信息", "Score details")))), 0x40)
		return nil
	}
	if u.bin {
		switch id {
		case sbBatch:
			return u.selectBatch()
		case sbBinFilter:
			n := u.menu(binFilters(), 1<<u.binMode)
			if n < 0 {
				return nil
			}
			if n == 3 || n == 4 {
				if len(u.rows) == 0 {
					return errors.New(iqText("请先选择照片。", "Select a photo first."))
				}
				r := u.rows[u.pick].record
				if n == 4 && r.Batch == 0 {
					return errors.New(iqText("旧记录未保存批次。", "Legacy item has no batch."))
				}
				u.binDir, u.binBatch = filepath.Dir(r.Path), r.Batch
			}
			u.binMode = n
			return u.reload(false)
		}
		return nil
	}
	switch id {
	case sbClean:
		mode := u.menu(cleanLabels(), 1<<u.clean)
		if mode >= 0 {
			return u.useCleanup(mode)
		}
	case sbMore:
		if e := u.checkRange(); e != nil {
			return e
		}
		labels := scoreFacetLabels()
		n := u.menu(append(labels, iqText("清除条件", "Reset filters")), uint32(u.facets))
		if n >= 0 {
			if n == len(labels) {
				u.facets = 0
			} else {
				flag := scoreFacets(1) << n
				u.facets ^= flag
				if u.facets&flag != 0 && flag&(scoreUndervalued|scoreOvervalued|scoreDisagree|scoreUncertain) != 0 {
					u.facets &= ^(scoreUndervalued | scoreOvervalued | scoreDisagree | scoreUncertain)
					u.facets |= flag
					setSelection(u.mode, allScores)
				}
			}
			return u.reload(false)
		}
	case sbSaveAlbum:
		return u.saveDynamic()
	case sbKeep1:
		return u.markAlternates(1)
	case sbKeep3:
		return u.markAlternates(3)
	case sbJump:
		if u.grouped() && len(u.groups) > 0 {
			i := u.pick + 1
			for i < len(u.groups) && u.groups[i] == u.groups[u.pick] {
				i++
			}
			u.selectAt(i%len(u.groups), false, false)
		}
	default:
		if id >= sbBand && id < sbBand+uintptr(len(scoreBands)) {
			ab := scoreBands[id-sbBand]
			if ab[0] < 0 {
				setSelection(u.mode, unscoredOnly)
			} else {
				setSelection(u.mode, byAI)
				setText(u.lower, strconv.Itoa(ab[0]))
				setText(u.upper, strconv.Itoa(ab[1]))
			}
			u.facets = 0
			return u.reload(false)
		}
	}
	return nil
}
