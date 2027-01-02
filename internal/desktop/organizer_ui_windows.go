package desktop

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"
)

const (
	orgClass = "WFOrganizer"
	orgW     = 954
	orgH     = 605
	orgPage  = 18
	orgList  = 23700 + iota
	orgFoldersList
	orgInput
	orgFind
	orgRefresh
	orgDeep
	orgLeft
	orgRight
	orgPreview
	orgCompare
	orgApply
	orgSave
	orgTrash
	orgRecover
)

type organizerUI struct {
	reviewWindow
	folders, list, input, stage uintptr
	report                      orgReport
	filtered                    []int
	page                        int
	done                        chan orgReport
	cancel                      context.CancelFunc
	progress                    atomic.Int64
	deep                        bool
	query                       orgQuery
}

var organizer *organizerUI
var organizerRegistered bool

func organizerWindow() uintptr {
	if organizer != nil {
		return organizer.h
	}
	return 0
}
func closeOrganizer() {
	if h := organizerWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openOrganizer() error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if organizer == nil {
		if !organizerRegistered {
			if e := register(orgClass, organizerProc, whiteBrush); e != nil {
				return e
			}
			organizerRegistered = true
		}
		h, e := centered(orgClass, tr("拾景 · 智能整理"), orgW, orgH, 0x02c80000)
		if e != nil {
			return e
		}
		setupOrganizer(h)
	}
	displayForm(organizer.h)
	return nil
}
func setupOrganizer(h uintptr) {
	u := &organizerUI{}
	organizer = u
	u.start(h)
	themeFrame(h)
	u.input = formControl(h, "EDIT", "", 0x810080, 22, 58, 465, 32, orgInput)
	u.button(orgFind, "组合搜索", 498, 55, 118, 37)
	u.button(orgRefresh, "刷新目录", 627, 55, 123, 37)
	u.button(orgDeep, "深度查重与诊断", 761, 55, 171, 37)
	u.folders = formControl(h, "LISTBOX", "", 0xa10101, 22, 149, 218, 325, orgFoldersList)
	u.list = formControl(h, "LISTBOX", "", 0xa10101, 250, 149, 298, 325, orgList)
	u.button(orgLeft, "‹", 250, 483, 48, 34)
	u.button(orgRight, "›", 500, 483, 48, 34)
	u.button(orgSave, "另存为虚拟相册", 22, 483, 218, 34)
	u.button(orgPreview, "查看原图", 562, 483, 171, 34)
	u.button(orgCompare, "对比参考图", 741, 483, 191, 34)
	u.stage = formCombo(h, 22, 554, 148, orgStages, 0)
	u.button(orgApply, "设置阶段", 178, 550, 119, 37)
	u.button(orgTrash, "移到回收站", 559, 550, 128, 37)
	u.button(orgRecover, "拾景回收站", 696, 550, 121, 37)
	u.button(2, "关闭", 826, 550, 106, 37)
	user.NewProc("SetTimer").Call(h, 2, 300, 0)
	u.scan(false)
}
func (u *organizerUI) scan(deep bool) {
	if u.done != nil {
		u.cancel()
		return
	}
	b, e := loadAlbums()
	if e != nil {
		u.notice = e.Error()
		u.redraw()
		return
	}
	c, safe := catalogLive.Load(), healthProtected()
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan orgReport, 1)
	u.done, u.cancel, u.deep = out, cancel, deep
	u.progress.Store(0)
	setText(u.buttons[orgDeep], "取消扫描")
	u.showFolders(0)
	go func() { defer cancel(); out <- orgInspect(ctx, c, deep, safe, b.Stages, &u.progress) }()
}
func (u *organizerUI) poll() {
	if u.done == nil {
		dna.RLock()
		gen := dna.generation
		dna.RUnlock()
		if u.report.counts != nil && gen != u.report.generation {
			u.report = orgReport{}
			u.scan(false)
		}
		return
	}
	select {
	case r := <-u.done:
		u.done = nil
		setText(u.buttons[orgDeep], "深度查重与诊断")
		if r.err != nil {
			u.notice = r.err.Error()
			if errors.Is(r.err, context.Canceled) {
				u.notice = "已取消，保留原结果。"
			}
		} else {
			u.report = r
			u.notice = "虚拟目录不移动原图。归档仅用于分类。深度扫描可比对裁剪、压缩与水印版本。"
			if r.deep {
				u.notice = fmt.Sprintf("深度扫描完成，跳过 %d 张。诊断仅供复核，眼部需授权数据，遮挡依据标签。回收不释放空间。", r.skipped)
			}
		}
		u.showFolders(0)
	default:
		u.notice = fmt.Sprintf("后台整理中 · %d 张", u.progress.Load())
		u.redraw()
	}
}
func (u *organizerUI) showFolders(n int) {
	lines := make([]string, 0, len(u.report.folders))
	for _, name := range u.report.folders {
		lines = append(lines, fmt.Sprintf(" %s   %d", name, u.report.counts[name]))
	}
	jobListSet(u.folders, lines, n)
	u.filter()
}
func (u *organizerUI) filter() {
	u.filtered = nil
	u.page = 0
	n := jobSelection(u.folders)
	now := time.Now()
	if n >= 0 && n < len(u.report.folders) {
		folder := u.report.folders[n]
		for i := range u.report.photos {
			x := &u.report.photos[i]
			if orgSafe(x) && (folder == orgAll || slices.Contains(x.groups(), folder)) && u.query.match(x, now) {
				u.filtered = append(u.filtered, i)
			}
		}
	}
	u.displayPage()
}
func (u *organizerUI) displayPage() {
	u.page = max(0, min(u.page, (len(u.filtered)-1)/orgPage))
	var lines []string
	for _, i := range u.filtered[u.page*orgPage : min(len(u.filtered), (u.page+1)*orgPage)] {
		x := u.report.photos[i]
		lines = append(lines, fmt.Sprintf(" %3d   %s", x.score, filepath.Base(x.item.Path)))
	}
	jobListSet(u.list, lines, 0)
	u.sync()
}
func (u *organizerUI) current() *orgPhoto {
	n := jobSelection(u.list)
	i := u.page*orgPage + n
	if n < 0 || i >= len(u.filtered) {
		return nil
	}
	x := &u.report.photos[u.filtered[i]]
	if !orgSafe(x) {
		return nil
	}
	return x
}
func (u *organizerUI) reference(x *orgPhoto) *orgPhoto {
	if x == nil || x.keep < 0 || x.keep >= len(u.report.photos) {
		return nil
	}
	y := &u.report.photos[x.keep]
	if !orgSafe(y) {
		return nil
	}
	return y
}
func (u *organizerUI) sync() {
	x := u.current()
	y := u.reference(x)
	var paths []string
	if x != nil {
		paths = append(paths, x.item.Thumb)
		setSelection(u.stage, max(0, slices.Index(orgStages, x.stage)))
	}
	if y != nil {
		paths = append(paths, y.item.Thumb)
	}
	for id, on := range map[uintptr]bool{orgLeft: u.page > 0, orgRight: (u.page+1)*orgPage < len(u.filtered), orgPreview: x != nil, orgCompare: y != nil, orgApply: x != nil && u.done == nil, orgTrash: x != nil && x.cleanable() && u.done == nil, orgRefresh: u.done == nil, orgSave: len(u.filtered) > 0} {
		var v uintptr
		if on {
			v = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], v)
	}
	u.preview(paths...)
}
func (u *organizerUI) action(id uintptr) error {
	x := u.current()
	y := u.reference(x)
	switch id {
	case 2:
		closeOrganizer()
	case orgRefresh:
		u.scan(false)
	case orgDeep:
		u.scan(true)
	case orgFind:
		q, e := parseOrgQuery(editText(u.input))
		if e != nil {
			return e
		}
		u.query = q
		u.filter()
		u.notice = fmt.Sprintf("当前目录匹配 %d 张，清空搜索框后再次搜索可恢复全部。", len(u.filtered))
		u.redraw()
	case orgFoldersList:
		u.filter()
	case orgList:
		u.sync()
	case orgLeft:
		u.page--
		u.displayPage()
	case orgRight:
		u.page++
		u.displayPage()
	case orgPreview:
		if x != nil {
			return pageSequence(len(u.filtered), u.page*orgPage+jobSelection(u.list), func(i int) string {
				p := &u.report.photos[u.filtered[i]]
				if orgSafe(p) {
					return p.item.Path
				}
				return ""
			}).open(catFullScreen(), nil)
		}
	case orgCompare:
		if y != nil {
			return photoSequence([]string{x.item.Path, y.item.Path}, 0).open(catFullScreen(), nil)
		}
	case orgSave:
		var paths []string
		for _, i := range u.filtered {
			p := &u.report.photos[i]
			if orgSafe(p) {
				paths = append(paths, p.item.Path)
			}
		}
		name := "整理 · " + time.Now().Format("20060102-150405")
		if e := aiSaveAlbum(name, paths, false); e != nil {
			return e
		}
		u.notice = "已保存到智能相册 · " + name
		u.redraw()
	case orgApply:
		if x == nil || u.done != nil {
			return nil
		}
		if e := orgChange(x, orgStages[selected(u.stage)]); e != nil {
			return e
		}
		u.report.summarize()
		u.notice = "阶段已更新。归档不改变轮换和收藏设置。"
		u.showFolders(max(0, jobSelection(u.folders)))
	case orgTrash:
		if x == nil || !x.cleanable() || u.done != nil {
			return nil
		}
		item := healthEntry{path: x.item.Path, size: x.item.Size, digest: x.digest}
		if x.keep >= 0 && y == nil {
			return errors.New("参考图不可用，请刷新。")
		}
		if y != nil {
			item.keep = y.item.Path
		}
		moved, e := healthMove(u.h, []healthEntry{item}, func(h uintptr, s string) bool {
			if y != nil {
				s += "\n保留参考图   " + y.item.Path
			}
			return albumConfirm(h, s) && organizer == u && orgSafe(x) && !vaultLocked() && (y == nil || orgSafe(y))
		})
		if len(moved) > 0 && organizer == u {
			u.report = orgReport{}
			u.notice = "已移到回收站，可在拾景回收站中恢复。索引完成后请刷新。"
			u.showFolders(0)
			rescan()
			refreshRecycleViews()
		}
		return e
	case orgRecover:
		return openScoreRecycle()
	}
	return nil
}
func (u *organizerUI) paint(dc uintptr) {
	grid := editorGrid(u.h)
	box(dc, grid.area(rect{0, 0, orgW, orgH}), bg, bg, 0)
	if privateMode() || vaultLocked() {
		return
	}
	label(dc, grid.area(rect{22, 3, 223, 47}), tr("智能整理"), desk.title, ink, 0)
	label(dc, grid.area(rect{222, 5, 932, 46}), u.report.stats(), smallFont, teal, 2)
	label(dc, grid.area(rect{22, 94, 932, 125}), "试试「最近30天新增的横屏人像，无水印」或「我的评分80分以上的汉服」。空间按可复核项去重统计。", smallFont, muted, 0x8000)
	label(dc, grid.area(rect{22, 121, 235, 149}), "虚拟目录", smallFont, teal, 0)
	label(dc, grid.area(rect{250, 121, 548, 149}), "评分与文件名  ·  双击看原图", smallFont, muted, 0)
	label(dc, grid.area(rect{300, 482, 500, 517}), fmt.Sprintf("%d 张   %d / %d", len(u.filtered), u.page+1, max(1, (len(u.filtered)+orgPage-1)/orgPage)), font, muted, 1)
	box(dc, grid.area(rect{562, 132, 932, 474}), white, studioLine, 15)
	x := u.current()
	y := u.reference(x)
	if x != nil {
		img := grid.area(rect{572, 142, 922, 345})
		if y != nil {
			img.Right = grid.x(744)
			u.picture(dc, y.item.Thumb, grid.area(rect{750, 142, 922, 345}))
		}
		u.picture(dc, x.item.Thumb, img)
		label(dc, grid.area(rect{576, 351, 920, 379}), filepath.Base(x.item.Path), boldFont, ink, 0x8000)
		label(dc, grid.area(rect{576, 379, 920, 407}), fmt.Sprintf("%d × %d  ·  %s", x.item.Width, x.item.Height, mib(x.item.Size)), smallFont, muted, 0)
		studioWrap(dc, grid.area(rect{576, 407, 920, 447}), x.explain(), teal)
		desc := filepath.Dir(x.item.Path)
		if y != nil {
			desc = "右侧参考 · " + filepath.Base(y.item.Path)
		}
		label(dc, grid.area(rect{576, 443, 920, 470}), desc, smallFont, muted, 0x8000)
	} else {
		label(dc, grid.area(rect{569, 267, 924, 322}), "暂无匹配照片", boldFont, muted, 1)
	}
	label(dc, grid.area(rect{22, 518, 932, 548}), u.notice, smallFont, muted, 0x8000)
}
func organizerProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := organizer; u != nil && u.h == h {
		switch msg {
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x2b:
			return reviewButton(l, w == orgDeep || w == orgFind)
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
			if id == orgList && event == 2 {
				id = orgPreview
				event = 0
			}
			if id != 0 && event <= 1 && !privateMode() && !vaultLocked() {
				if e := u.action(id); e != nil && organizer == u {
					u.notice = e.Error()
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
			}
			user.NewProc("KillTimer").Call(h, 2)
			u.quit()
			organizer = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
