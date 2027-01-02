package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"

	"photo-rotator/internal/filing"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"
)

const (
	cfSource = 22220 + iota
	cfMode
	cfPlan
	cfList
	cfBack
	cfNext
	cfView
	cfExport
	cfSwap
	cfHealth
	cfCull
	cfStop
	cfEdit
	cfDefault
	cfApply
	cfMonitor
	cfUpdate
	cfOnline
	cfTimer
)
const craftClass = "WallpaperFlow.Archive"
const ticketFile = "last-export.json"

var craft *craftUI
var craftRegistered bool

type craftUI struct {
	h, tab   uintptr
	btn      map[uintptr]uintptr
	roots    []string
	list     *exportList
	page     int
	notice   string
	done     <-chan craftResult
	cancel   context.CancelFunc
	progress atomic.Int64
	ticket   exportTicket
	recipe   filing.Plugin
	usage    usageSample
}

func craftWindow() uintptr {
	if craft != nil {
		return craft.h
	}
	return 0
}
func closeCraft() {
	if h := craftWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openCraft(tab uintptr) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if craft == nil {
		if !craftRegistered {
			if e := register(craftClass, craftProc, whiteBrush); e != nil {
				return e
			}
			craftRegistered = true
		}
		h, e := centered(craftClass, tr("拾景 · 归档助手"), 858, 567, 0x02ca0000)
		if e != nil {
			return e
		}
		setupCraft(h)
	}
	craft.show(tab)
	displayForm(craft.h)
	return nil
}
func setupCraft(h uintptr) {
	u := &craftUI{h: h, btn: map[uintptr]uintptr{}, usage: sampleUsage(usageSample{})}
	craft = u
	setWindowIcons(h)
	themeFrame(h)
	button := func(id uintptr, s string, x, y, w int32) {
		u.btn[id] = formControl(h, "BUTTON", tr(s), 0x1000b, x, y, w, 36, id)
	}
	button(idArchiveDesk, "归档助手", 23, 18, 154)
	button(idExtensions, "扩展与性能", 187, 18, 178)
	button(2, "关闭", 733, 18, 101)
	for _, path := range current.Directories {
		if !vaultHidden(path) {
			u.roots = append(u.roots, path)
		}
	}
	u.btn[cfSource] = formCombo(h, 26, 97, 380, nil, cfSource)
	setRawChoices(u.btn[cfSource], u.roots)
	u.btn[cfMode] = formCombo(h, 418, 97, 240, []string{"拍摄年份 · 缺失用修改年", "摄影主题", "艺术风格 · 缺失用色系", "自定义规则插件", "年份归档 · 副本序号命名"}, cfMode)
	setSelection(u.btn[cfMode], 0)
	button(cfPlan, "生成预览", 675, 92, 158)
	u.btn[cfList] = formControl(h, "LISTBOX", "", 0xa10101, 24, 183, 519, 238, cfList)
	button(cfBack, "‹", 24, 427, 54)
	button(cfNext, "›", 87, 427, 54)
	button(cfView, "查看原片", 394, 427, 149)
	button(cfHealth, "图库健康中心", 576, 277, 231)
	button(cfCull, "连拍优选", 576, 325, 231)
	button(cfStop, "停止任务", 576, 373, 231)
	button(cfExport, "复制到…", 640, 473, 193)
	button(cfSwap, "撤销或恢复上次归档", 382, 473, 243)
	u.btn[cfEdit] = formControl(h, "EDIT", "", 0xb110c4, 25, 144, 512, 278, cfEdit)
	send(u.btn[cfEdit], 0xc5, 32768, 0)
	raw, e := privacyReadFile(dataPath(pluginFile))
	if os.IsNotExist(e) {
		raw = []byte(recipeExample)
	}
	if p, e := filing.Parse(raw); e == nil {
		u.recipe = p
		setText(u.btn[cfEdit], strings.ReplaceAll(strings.ReplaceAll(string(raw), "\r", ""), "\n", "\r\n"))
	}
	button(cfDefault, "填入示例", 25, 438, 145)
	button(cfApply, "保存并预览", 350, 438, 187)
	button(cfMonitor, "资源中心", 573, 273, 232)
	button(cfUpdate, "备份与恢复", 573, 322, 232)
	button(cfOnline, "版本与更新", 573, 371, 232)
	if e := readJSON(ticketFile, &u.ticket); e != nil {
		u.ticket = exportTicket{}
	}
	user.NewProc("SetTimer").Call(h, cfTimer, 300, 0)
}
func (u *craftUI) status(s string) { u.notice = s; user.NewProc("InvalidateRect").Call(u.h, 0, 0) }
func (u *craftUI) show(tab uintptr) {
	u.tab = tab
	for id, h := range u.btn {
		deskShow(h, id < cfSource || tab == idArchiveDesk && id < cfEdit || tab == idExtensions && id >= cfEdit)
	}
	if tab == idArchiveDesk {
		u.status(tr("按内容去重，仅复制到独立目录。不会改动原片。"))
	} else {
		u.status(tr("仅运行本地分类规则。按顺序匹配，不执行脚本或联网。"))
	}
}
func (u *craftUI) source() string {
	i := selected(u.btn[cfSource])
	if i >= len(u.roots) {
		return ""
	}
	src := u.roots[i]
	if pathIndex(current.Directories, src) < 0 || vaultHidden(src) {
		return ""
	}
	return src
}
func (u *craftUI) display(n int) {
	var lines []string
	u.page = 0
	if u.list != nil {
		u.page = min(max(0, n), max(0, (len(u.list.entries)-1)/100))
		for i, r := range u.list.entries[u.page*100 : min(len(u.list.entries), 100*(u.page+1))] {
			lines = append(lines, "  "+r.group+"     /     "+u.list.name105(u.page*100+i))
		}
	}
	jobListSet(u.btn[cfList], lines, 0)
	u.status("")
}
func (u *craftUI) start(job func(context.Context) craftResult) {
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	ch := make(chan craftResult, 1)
	u.done = ch
	u.progress.Store(0)
	go func() { ch <- job(ctx) }()
}
func (u *craftUI) plan() error {
	src, mode, p, c := u.source(), selected(u.btn[cfMode]), u.recipe, catalogLive.Load()
	if src == "" || c == nil {
		return errLocalOnly
	}
	if mode == 3 && p.Version != 1 {
		return filing.ErrFormat
	}
	u.list = nil
	u.display(0)
	u.start(func(ctx context.Context) craftResult {
		r, e := collectExport(ctx, c, src, mode, p, &u.progress)
		return craftResult{list: r, err: e}
	})
	return nil
}
func (u *craftUI) poll() {
	if u.tab == idExtensions && time.Since(u.usage.at) > 2*time.Second {
		u.usage = sampleUsage(u.usage)
		u.status(u.notice)
	}
	if u.done == nil {
		return
	}
	select {
	case r := <-u.done:
		u.cancel()
		u.cancel = nil
		u.done = nil
		if r.err != nil {
			if errors.Is(r.err, context.Canceled) {
				u.status(tr("已停止，保留已完成的副本。"))
			} else {
				u.status(r.err.Error())
			}
			return
		}
		if r.list != nil {
			u.list = r.list
			u.display(0)
			u.status(tr("先核对目标分组，再选择图库以外的本机目录。"))
			return
		}
		if r.ticket.Count > 0 {
			u.ticket = r.ticket
			if e := atomicJSON(dataPath(ticketFile), u.ticket); e != nil {
				u.status(e.Error())
				return
			}
		}
		note := fmt.Sprintf(tr("已归档 %d 张，跳过 %d 张。"), r.ticket.Count, r.skipped)
		if r.ticket.Undone {
			note = tr("已撤销，副本保留在目标目录的回收区。")
		}
		u.status(note + "  " + r.ticket.Name)
	default:
		u.status(fmt.Sprintf(tr("后台处理与校验中  ·  %d"), u.progress.Load()))
	}
}
func (u *craftUI) action(id, code uintptr) error {
	switch id {
	case 2:
		closeCraft()
		return nil
	case cfStop:
		if u.cancel != nil {
			u.cancel()
		}
		return nil
	case cfHealth:
		return openHealth()
	case cfCull:
		return openCullingStudio()
	case cfMonitor:
		return openProductCenter()
	case cfUpdate:
		return openSpaces(idWorkbench)
	case cfOnline:
		return openRelease()
	case cfEdit:
		return nil
	}
	if u.done != nil {
		if (id == cfMode || id == cfSource) && code == 1 {
			u.cancel()
			u.list = nil
			u.display(0)
		}
		return nil
	}
	switch id {
	case idArchiveDesk, idExtensions:
		u.show(id)
	case cfSource, cfMode:
		if code == 1 {
			u.list = nil
			u.display(0)
		}
	case cfPlan:
		return u.plan()
	case cfDefault:
		setText(u.btn[cfEdit], strings.ReplaceAll(recipeExample, "\n", "\r\n"))
	case cfApply:
		p, e := filing.Parse([]byte(editText(u.btn[cfEdit])))
		if e != nil {
			return errors.New(tr("规则无效，请检查格式、版本和目录名。"))
		}
		if e = atomicJSON(dataPath(pluginFile), p); e != nil {
			return e
		}
		u.recipe = p
		u.show(idArchiveDesk)
		setSelection(u.btn[cfMode], 3)
		return u.plan()
	case cfNext:
		u.display(u.page + 1)
	case cfBack:
		u.display(u.page - 1)
	case cfList, cfView:
		if id == cfList && code != 2 {
			return nil
		}
		pos := jobSelection(u.btn[cfList])
		idx := u.page*100 + pos
		if u.list != nil && pos >= 0 && idx < len(u.list.entries) {
			r := u.list.entries[idx]
			if u.source() == "" || vaultHidden(r.path) || sensitivePending(r.digest) || !privacyLocalPath(r.path) {
				return errLocalOnly
			}
			return viewPhoto(r.path)
		}
	case cfExport:
		l, src := u.list, u.source()
		if l == nil || len(l.entries) == 0 || src == "" {
			return errors.New(tr("请先生成预览。"))
		}
		dest, e := chooseFolder(u.h, tr("选择归档目标目录"))
		if e != nil || dest == "" || u != craft {
			return e
		}
		if !privacyLocalPath(dest) || pathUnder(dest, current.Directories) || vaultHidden(dest) {
			return errLocalOnly
		}
		if albumConfirm(u.h, fmt.Sprintf(tr("复制 %d 张到独立目录？保留原始元数据，仅最近一批支持撤销。\n%s"), len(l.entries), dest)) && u == craft && u.source() == src && u.list == l && u.done == nil && vaultGalleryAllowed() && !privateMode() {
			u.start(func(ctx context.Context) craftResult { return runExport(ctx, src, dest, l, &u.progress) })
		}
	case cfSwap:
		t := u.ticket
		if t.Name == "" || !t.valid() || pathUnder(t.path(false), current.Directories) {
			return errors.New(tr("暂无可操作的归档。"))
		}
		s := tr("将这批副本移入归档回收区？")
		if t.Undone {
			s = tr("恢复这批归档副本？")
		}
		if albumConfirm(u.h, s+"\n"+t.path(t.Undone)) && u == craft && u.done == nil && vaultGalleryAllowed() && !privateMode() {
			u.start(func(ctx context.Context) craftResult { return swapExport(ctx, t) })
		}
	}
	return nil
}

func (u *craftUI) paint(dc uintptr) {
	grid := editorGrid(u.h)
	box(dc, grid.area(rect{0, 0, 858, 567}), bg, bg, 0)
	if privateMode() || !vaultGalleryAllowed() {
		return
	}
	text := func(x, y, w int32, s string, face, color uintptr) {
		label(dc, grid.area(rect{x, y, x + w, y + 28}), tr(s), face, color, 0x8000)
	}
	if u.tab == idArchiveDesk {
		text(26, 63, 370, "来源目录", smallFont, muted)
		text(418, 63, 245, "归档规则", smallFont, muted)
		text(25, 143, 512, "预览    /    目标分组与副本文件名", boldFont, ink)
		box(dc, grid.area(rect{558, 151, 829, 433}), white, studioLine, 18)
		n, size, dups, skip := 0, int64(0), 0, 0
		if u.list != nil {
			n, size, dups, skip = len(u.list.entries), u.list.size, u.list.duplicates, u.list.excluded
		}
		text(575, 165, 235, fmt.Sprintf(tr("%d 张  ·  %s"), n, assetSize(size)), boldFont, teal)
		text(575, 203, 235, fmt.Sprintf(tr("重复 %d  ·  排除 %d"), dups, skip), smallFont, muted)
		text(575, 238, 235, "先选片，再归档", smallFont, ink)
		text(165, 430, 210, fmt.Sprintf("%d  /  %d", u.page+1, max(1, (n+99)/100)), smallFont, ink)
		if u.ticket.Count > 0 {
			text(26, 476, 345, u.ticket.Name, smallFont, muted)
		}
	} else {
		text(25, 76, 790, "归档规则插件    /    JSON · v1", boldFont, ink)
		text(25, 107, 810, "匹配首条规则。支持标签、画幅、最小宽度与质量分，未匹配的图片会跳过。", smallFont, muted)
		box(dc, grid.area(rect{550, 144, 830, 440}), white, studioLine, 18)
		text(573, 161, 230, "拾景进程", boldFont, ink)
		text(573, 197, 241, fmt.Sprintf("CPU   %.2f%%", u.usage.cpu), font, teal)
		text(573, 229, 241, fmt.Sprintf("RAM   %s", mib(int64(u.usage.memory))), font, teal)
	}
	text(25, 519, 806, u.notice, smallFont, teal)
}
func craftProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := craft; u != nil && u.h == h {
		if (msg == wmCommand || msg == wmTimer || msg == wmPaint) && (privateMode() || !vaultGalleryAllowed()) {
			closeCraft()
			return 0
		}
		switch msg {
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
			}
			user.NewProc("KillTimer").Call(h, cfTimer)
			craft = nil
			return 0
		case wmTimer:
			if w == cfTimer {
				u.poll()
				return 0
			}
		case wmCommand:
			if e := u.action(w&65535, w>>16); e != nil && craft == u {
				u.status(e.Error())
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
			fill, fg := uintptr(white), uintptr(ink)
			if id == u.tab || id == cfApply || id == cfExport || d.State&1 != 0 {
				fill, fg = teal, accentText()
			}
			box(d.DC, d.Bounds, bg, bg, 0)
			box(d.DC, d.Bounds, fill, studioLine, 12)
			label(d.DC, d.Bounds, editText(d.Window), smallFont, fg, 1)
			return 1
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
func init() {
	for zh, en := range map[string]string{
		"拾景 · 归档助手": "WallpaperFlow · Archive", "拍摄年份 · 缺失用修改年": "Year, fallback modified", "摄影主题": "Photo theme", "艺术风格 · 缺失用色系": "Style, fallback color", "自定义规则插件": "Custom plugin", "生成预览": "Build preview", "查看原片": "View original", "连拍优选": "Burst review", "停止任务": "Stop task", "复制到…": "Copy to…", "撤销或恢复上次归档": "Undo or restore last export", "填入示例": "Example", "保存并预览": "Save & preview", "按内容去重，仅复制到独立目录。不会改动原片。": "Deduplicated copies go to a new folder. Originals stay untouched.", "仅运行本地分类规则。按顺序匹配，不执行脚本或联网。": "Local ordered rules only. No scripts or network access.", "已停止，保留已完成的副本。": "Stopped. Completed copies are retained.", "先核对目标分组，再选择图库以外的本机目录。": "Check the groups, then select a local folder outside your library.", "已归档 %d 张，跳过 %d 张。": "Archived %d, skipped %d. ", "已撤销，副本保留在目标目录的回收区。": "Undone. Copies are kept in the archive recovery folder.", "后台处理与校验中  ·  %d": "Processing and verifying  ·  %d", "规则无效，请检查格式、版本和目录名。": "Check the plugin version, format and folder names.", "请先生成预览。": "Build a preview first.", "选择归档目标目录": "Choose destination", "复制 %d 张到独立目录？保留原始元数据，仅最近一批支持撤销。\n%s": "Copy %d photos including metadata? Only the last batch supports undo.\n%s", "暂无可操作的归档。": "No available archive.", "将这批副本移入归档回收区？": "Move these copies to the recovery folder?", "恢复这批归档副本？": "Restore this archive?", "归档已改变或无法核验，已保留原状。": "Cannot verify unchanged contents. No action taken.", "来源目录": "Source folder", "归档规则": "Grouping", "预览    /    目标分组与副本文件名": "Preview    /    Group and filename", "重复 %d  ·  排除 %d": "Duplicates %d  ·  Excluded %d", "先选片，再归档": "Review before export", "归档规则插件    /    JSON · v1": "Archive plugins    /    JSON · v1", "匹配首条规则。支持标签、画幅、最小宽度与质量分，未匹配的图片会跳过。": "First match by tag, shape, minimum width and quality. Unmatched photos are skipped.", "拾景进程": "Process usage",
	} {
		english[zh] = en
	}
}
