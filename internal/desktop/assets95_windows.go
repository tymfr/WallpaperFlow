package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
)

const assetsClass95 = "WallpaperFlow.Inventory95"
const (
	inventoryRoot = 26050 + iota
	inventoryFilter
	inventoryScan
	inventoryList
	inventoryPrevious
	inventoryNext
	inventoryBrowse
	inventoryRepair
	inventoryUndo
	inventoryHistory
	inventoryMarks
	inventoryOrganize
	inventoryArchive
	inventoryOffline
	inventoryBackup
	inventoryHealth
)
const assetPage95 = 13

type inventoryWindow95 struct {
	reviewWindow
	root, filter, list uintptr
	dirs               []directory95
	matches            []assetRecord95
	page               int
	stop               context.CancelFunc
	result             chan []directory95
	journal            []migration95
}

var inventoryUI95 *inventoryWindow95
var inventoryRegistered95 bool

func assetsWindow95() uintptr {
	if inventoryUI95 != nil {
		return inventoryUI95.h
	}
	return 0
}

func openAssets95() error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if inventoryUI95 == nil {
		if !inventoryRegistered95 {
			if e := register(assetsClass95, inventoryProc95, whiteBrush); e != nil {
				return e
			}
			inventoryRegistered95 = true
		}
		h, e := centered(assetsClass95, iqText("拾景 · 文件与副本核对", "WallpaperFlow · Files and copies"), 938, 588, 0x02c80000)
		if e != nil {
			return e
		}
		setupAssets95(h)
	}
	displayForm(inventoryUI95.h)
	return nil
}
func setupAssets95(h uintptr) {
	u := new(inventoryWindow95)
	inventoryUI95 = u
	u.start(h)
	themeFrame(h)
	u.root = formCombo(h, 22, 64, 495, nil, inventoryRoot)
	u.filter = formCombo(h, 530, 64, 222, []string{iqText("全部记录", "All records"), iqText("重复副本", "Extra copies"), iqText("跨盘重复 · 含原件", "Across volumes"), iqText("文件缺失", "Missing"), iqText("离线或不可访问", "Offline or unavailable"), iqText("读取异常或有变化", "Changed or broken")}, inventoryFilter)
	setSelection(u.filter, 0)
	u.button(inventoryScan, iqText("重新核对", "Recheck"), 765, 60, 149, 35)
	u.list = formControl(h, "LISTBOX", "", 0xa10101, 22, 115, 495, 296, inventoryList)
	u.button(inventoryPrevious, "‹", 22, 414, 54, 35)
	u.button(inventoryNext, "›", 84, 414, 54, 35)
	u.button(inventoryBrowse, iqText("浏览筛选结果", "Browse filtered"), 336, 414, 181, 35)
	u.button(inventoryRepair, iqText("补回标签与播放记录", "Relink metadata"), 534, 318, 216, 37)
	u.button(inventoryUndo, iqText("撤销上次", "Undo last"), 762, 318, 152, 37)
	u.button(inventoryHistory, iqText("本次迁移历史", "Session history"), 534, 366, 176, 37)
	u.button(inventoryHealth, iqText("检查与修复", "Library health"), 721, 366, 193, 37)
	labels := []string{iqText("星标与 XMP", "Marks & XMP"), iqText("智能整理", "Organize"), iqText("归档与撤销", "Export & undo"), iqText("离线图库", "Offline"), iqText("备份与恢复", "Backup")}
	for i, t := range labels {
		u.button(inventoryMarks+uintptr(i), t, 22+int32(i)*181, 493, 168, 38)
	}
	u.scan()
}
func (u *inventoryWindow95) scan() {
	if u.stop != nil {
		u.stop()
	}
	var roots []string
	for _, root := range current.Directories {
		if !vaultHidden(root) {
			roots = append(roots, root)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan []directory95, 1)
	c := catalogLive.Load()
	u.stop, u.result = cancel, out
	u.dirs = nil
	setRawChoices(u.root, roots)
	setSelection(u.root, 0)
	u.show(0)
	u.notice = iqText("正在后台核对本机目录…", "Checking local folders…")
	user.NewProc("SetTimer").Call(u.h, 2, 120, 0)
	go func() { out <- inventory95(ctx, c, roots) }()
}
func (u *inventoryWindow95) poll() {
	select {
	case dirs := <-u.result:
		user.NewProc("KillTimer").Call(u.h, 2)
		u.stop()
		u.stop = nil
		u.result = nil
		u.dirs = dirs
		u.notice = iqText("占用按已索引文件长度计算。选择缺失文件可按相同内容补回标签与播放记录，原图不变。", "Logical file sizes. Select a missing file to relink metadata by content. Originals are never changed.")
		u.show(0)
	default:
	}
}
func (u *inventoryWindow95) directory() *directory95 {
	i := selected(u.root)
	if i < 0 || i >= len(u.dirs) || vaultHidden(u.dirs[i].root) {
		return nil
	}
	return &u.dirs[i]
}
func (u *inventoryWindow95) show(page int) {
	if page == 0 {
		u.matches = nil
		if d := u.directory(); d != nil {
			filter := selected(u.filter)
			for _, r := range d.rows {
				if r.visible() && (filter == 0 || filter == 1 && r.duplicate || filter == 2 && r.cross || filter == 3 && r.missing || filter == 4 && r.offline || filter == 5 && r.broken) {
					u.matches = append(u.matches, r)
				}
			}
		}
	}
	u.page = max(0, min(page, (len(u.matches)-1)/assetPage95))
	start := u.page * assetPage95
	var lines []string
	for _, r := range u.matches[start:min(start+assetPage95, len(u.matches))] {
		state := assetSize(r.size)
		switch {
		case r.offline:
			state = iqText("离线", "Offline")
		case r.missing:
			state = iqText("缺失", "Missing")
		case r.broken:
			state = iqText("异常", "Changed")
		case r.cross:
			state = iqText("跨盘", "Across")
		case r.duplicate:
			state = iqText("副本", "Copy")
		}
		lines = append(lines, state+"    ·    "+filepath.Base(r.path))
	}
	jobListSet(u.list, lines, 0)
	u.redraw()
}
func (u *inventoryWindow95) current() (assetRecord95, bool) {
	i := jobSelection(u.list)
	n := u.page*assetPage95 + i
	if i < 0 || n >= len(u.matches) || !u.matches[n].visible() {
		return assetRecord95{}, false
	}
	return u.matches[n], true
}
func (u *inventoryWindow95) target(r assetRecord95) (assetRecord95, bool) {
	var found assetRecord95
	for _, d := range u.dirs {
		for _, x := range d.rows {
			if x.active && !x.missing && !x.offline && !x.broken && x.digest == r.digest && len(x.digest) == 64 && x.visible() {
				if found.path != "" {
					return assetRecord95{}, false
				}
				found = x
			}
		}
	}
	return found, found.path != ""
}
func (u *inventoryWindow95) action(id uintptr) error {
	switch id {
	case 2:
		user.NewProc("DestroyWindow").Call(u.h)
	case inventoryRoot, inventoryFilter:
		u.show(0)
	case inventoryPrevious:
		u.show(u.page - 1)
	case inventoryNext:
		u.show(u.page + 1)
	case inventoryScan:
		u.scan()
	case inventoryBrowse:
		var paths []string
		for _, r := range u.matches {
			if !r.broken && !r.offline && !r.missing && r.visible() {
				paths = append(paths, r.path)
			}
		}
		return openGalleryPaths95(iqText("数字资产", "Files and copies"), paths)
	case inventoryMarks:
		return openAssetCenter()
	case inventoryOrganize:
		return openOrganizer()
	case inventoryArchive:
		return openCraft(idArchiveDesk)
	case inventoryOffline:
		return openSpaces(idOffline)
	case inventoryHealth:
		return openHealth()
	case inventoryBackup:
		if err := openProductCenter(); err != nil {
			return err
		}
		if center != nil {
			return center.action(pcBackup)
		}
	case inventoryRepair:
		src, ok := u.current()
		if !ok || !src.missing {
			u.notice = iqText("请先选择一条缺失记录。", "Select a missing record.")
			return nil
		}
		target, ok := u.target(src)
		if !ok {
			u.notice = iqText("没有唯一的同内容文件，请检查目录和重复副本。", "No unique content match.")
			return nil
		}
		m := migration95{from: src, to: target}
		if !albumConfirm(u.h, fmt.Sprintf(iqText("合并以下记录的标签，保留较大播放次数与最近播放时间？不移动原图。\n%s\n→ %s", "Merge tags and keep higher play count and latest date? No files moved.\n%s\n→ %s"), src.path, target.path)) || u != inventoryUI95 {
			return nil
		}
		if e := migrateAsset95(&m, false); e != nil {
			return e
		}
		u.journal = append(u.journal, m)
		u.notice = iqText("标签与播放记录已合并，关闭此窗口前可撤销。", "Metadata merged. Undo is available until you close this window.")
	case inventoryHistory, inventoryUndo:
		n := len(u.journal)
		if n == 0 {
			u.notice = iqText("本次没有可撤销的迁移记录。", "No pending migrations.")
			return nil
		}
		if id == inventoryHistory {
			var lines []string
			for i := n - 1; i >= 0 && i >= n-20; i-- {
				m := u.journal[i]
				if m.from.visible() && m.to.visible() {
					lines = append(lines, m.date.Format("15:04:05")+"   "+filepath.Base(m.from.path)+"  →  "+filepath.Base(m.to.path))
				}
			}
			if j := u.historyMenu95(lines); j >= 0 {
				u.notice = lines[j]
			}
			return nil
		}
		m := u.journal[n-1]
		if !m.to.visible() || !albumConfirm(u.h, iqText("撤销上次标签和播放记录合并？\n", "Undo last metadata merge?\n")+m.to.path) || inventoryUI95 != u {
			return nil
		}
		if e := migrateAsset95(&m, true); e != nil {
			return e
		}
		u.journal = slices.Delete(u.journal, n-1, n)
		u.notice = iqText("已撤销上次迁移。", "Last merge undone.")
	}
	return nil
}
func (u *inventoryWindow95) historyMenu95(lines []string) int {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return -1
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, line := range lines {
		menuItem(menu, uintptr(i+1), line, 0)
	}
	b := windowBounds(u.buttons[inventoryHistory])
	value, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x122, uintptr(b.Left), uintptr(b.Top), 0, u.h, 0)
	if value == 0 || value > uintptr(len(lines)) || inventoryUI95 != u {
		return -1
	}
	return int(value) - 1
}
func (u *inventoryWindow95) paint(dc uintptr) {
	grid := editorGrid(u.h)
	box(dc, grid.area(rect{0, 0, 938, 588}), bg, bg, 0)
	label(dc, grid.area(rect{22, 4, 478, 54}), iqText("文件与副本核对", "Files and copies"), desk.title, ink, 0)
	label(dc, grid.area(rect{146, 414, 327, 449}), fmt.Sprintf("%d / %d   ·   %d", u.page+1, max(1, (len(u.matches)+assetPage95-1)/assetPage95), len(u.matches)), font, muted, 1)
	if d := u.directory(); d != nil {
		label(dc, grid.area(rect{390, 4, 914, 54}), fmt.Sprintf(iqText("目录占用   %s    ·    共 %d 条记录", "Folder size   %s    ·    %d records"), assetSize(d.bytes), len(d.rows)), font, teal, 2)
		stats := []string{fmt.Sprintf(iqText("重复副本  %s", "Copies  %s"), assetSize(d.duplicates)), fmt.Sprintf(iqText("跨盘重复  %d", "Across disks  %d"), d.cross), fmt.Sprintf(iqText("缺失  %d", "Missing  %d"), d.missing), fmt.Sprintf(iqText("离线 / 受限  %d", "Unavailable  %d"), d.offline)}
		for i, t := range stats {
			x, y := int32(534+195*(i%2)), int32(115+82*(i/2))
			b := grid.area(rect{x, y, x + 185, y + 70})
			box(dc, b, white, studioLine, 15)
			label(dc, b, t, boldFont, ink, 1|0x8000)
		}
		label(dc, grid.area(rect{534, 271, 914, 311}), fmt.Sprintf(iqText("读取异常或内容变化  %d", "Changed or unreadable  %d"), d.broken), smallFont, muted, 0)
	}
	if r, ok := u.current(); ok {
		label(dc, grid.area(rect{22, 452, 914, 485}), r.path, smallFont, muted, 0x8000)
	}
	label(dc, grid.area(rect{22, 540, 914, 582}), u.notice, smallFont, teal, 0x8000)
}
func inventoryProc95(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := inventoryUI95; u != nil && u.h == h {
		if (msg == wmPaint || msg == wmCommand || msg == wmTimer) && (privateMode() || vaultLocked() || !vaultGalleryAllowed()) {
			user.NewProc("DestroyWindow").Call(h)
			return 0
		}
		switch msg {
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x2b:
			return reviewButton(l, w == inventoryBrowse)
		case 0x135, 0x138:
			return formBackground(w)
		case wmTimer:
			if w == 2 {
				u.poll()
			}
			return 0
		case wmCommand:
			if w>>16 <= 1 {
				if e := u.action(w & 65535); e != nil {
					u.notice = e.Error()
				}
				if inventoryUI95 == u {
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			if u.stop != nil {
				u.stop()
			}
			u.quit()
			inventoryUI95 = nil
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
