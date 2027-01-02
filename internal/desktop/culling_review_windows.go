package desktop

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"unsafe"

	"photo-rotator/internal/culling"
)

func (u *cullStudio) refresh() {
	if cullUI == u {
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x81)
	}
}
func (u *cullStudio) filtered() {
	u.suggested = map[int]bool{}
	u.order = nil
	u.groupIDs = nil
	u.kept = 0
	filter := selected(u.controls[cuFilter])
	for g, group := range u.set.groups {
		found := false
		for _, idx := range group.Indices {
			info := u.set.info[idx]
			mark := u.book.Marks[info.key]
			if mark == cullKeep {
				u.kept++
			}
			if !found && u.eligible95(idx) {
				found = true
				u.suggested[idx] = true
			}
			s := u.set.shots[idx]
			if filter == 0 || filter == 1 && u.suggested[idx] || filter >= 2 && filter <= 5 && mark == filter-2 || filter == 6 && info.duplicate || filter == 7 && (s.Parts[0] < 43 || s.Parts[2] < 55) || filter == 8 && s.Parts[0] < 43 || filter == 9 && info.slow18 || filter == 10 && (info.evidence.bright >= 12 || info.evidence.dark >= 30) {
				u.order = append(u.order, idx)
				u.groupIDs = append(u.groupIDs, g)
			}
		}
	}
	u.summary13 = keeperSummary13(u.set.info, u.book.Marks)
	u.pos = max(0, min(u.pos, len(u.order)-1))
	u.first = max(0, min(u.first, u.pos, len(u.order)-u.cols))
	u.preview()
}
func (u *cullStudio) scan(root string) { u.scanPaths(root, nil) }
func (u *cullStudio) scanPaths(root string, paths []string) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan cullSet, 1)
	u.stop, u.scanning = cancel, ch
	u.count.Store(0)
	weights := u.book.Weights
	u.set = cullSet{}
	u.original = nil
	u.byPeople = 0
	u.pos = 0
	u.zoom = 0
	u.x, u.y = .5, .5
	setText(u.controls[cuPeople], "按人物")
	setSelection(u.controls[cuFilter], 0)
	u.filtered()
	u.notice = "正在扫描…"
	if u.desk.w > 0 {
		u.syncScanControls()
		setSelection(u.controls[cuDeskLayout], slices.Index(deskColumns, u.cols))
	}
	first := make(chan cullSet, 1)
	u.first15 = first
	if len(paths) > 0 {
		go func() { ch <- scanWorkSelection(ctx, paths, &u.count) }()
		return
	}
	go func() { ch <- cullScan(ctx, root, weights, &u.count, first) }()
}
func (u *cullStudio) regroup() {
	u.set.groups = u.original
	u.byPeople = 0
	setText(u.controls[cuPeople], "按人物")
	u.rank95()
	u.pos = 0
	u.filtered()
	u.notice = "已按画面与连拍分组。"
}
func (u *cullStudio) tick() {
	if privateMode() || !vaultGalleryAllowed() {
		closeCullingStudio()
		return
	}
	if u.byPeople != 0 && u.byPeople != people.mode {
		u.regroup()
		u.refresh()
	}
	select {
	case strip := <-u.view.film:
		u.view.strip = strip
		u.view.film = nil
		u.refresh()
	case images := <-u.view.pending:
		u.view.frames = images
		u.view.pending = nil
		u.refresh()
	default:
	}
	select {
	case partial := <-u.first15:
		u.first15 = nil
		u.set = partial
		u.filtered()
		u.notice = "预览前四张 · 等待完整分组后开始标记"
		u.refresh()
		return
	case result := <-u.scanning:
		u.first15 = nil
		u.scanning = nil
		if result.err != nil {
			u.set = cullSet{}
			u.filtered()
			u.notice = "扫描已停止或目录不可读。"
			break
		}
		u.set = result
		u.original = result.groups
		u.rank95()
		u.filtered()
		u.notice = fmt.Sprintf("已读取 %d 张 · 重复副本 %d · 跳过 %d · 按画面近似度、连拍及文件内容分组", len(result.shots), result.duplicates, result.skipped)
	case msg := <-u.xmpDone:
		u.xmpDone = nil
		u.notice = msg
	case result := <-u.exporting:
		u.exporting = nil
		u.notice = fmt.Sprintf("导出结束 · 已复制 %d 张 · 跳过重复 %d 张 · 失败或原图变化 %d 张 · 未处理 %d 张", result.copied, result.skipped, result.failed, u.kept-result.copied-result.skipped-result.failed)
	case result := <-u.peopleResult:
		u.peopleResult = nil
		if result.err != nil || u.peopleMode != people.mode {
			u.notice = "无法分组，请先在隐私中心完成人物相册索引。"
			break
		}
		u.byPeople = u.peopleMode
		u.set.groups = result.groups
		u.rank95()
		setText(u.controls[cuPeople], "按场景")
		u.pos = 0
		u.filtered()
		u.notice = "按已授权的人物相册分组，多人图优先最大脸，未识别的照片单独成组。"
	default:
		if u.scanning != nil {
			u.notice = fmt.Sprintf("正在扫描 %d 张 · 可切换页面继续使用，关闭选片将停止扫描", u.count.Load())
			u.refresh()
		}
		return
	}
	u.stop()
	u.stop = nil
	if u.desk.w > 0 {
		u.syncScanControls()
	}
	u.refresh()
}
func (u *cullStudio) navigate(dir int, group bool) {
	if len(u.order) == 0 {
		return
	}
	old := u.first
	next := u.pos + dir
	if group {
		for next >= 0 && next < len(u.order) && u.groupIDs[next] == u.groupIDs[u.pos] {
			next += dir
		}
		if next < 0 || next >= len(u.order) {
			return
		}
		for next > 0 && u.groupIDs[next-1] == u.groupIDs[next] {
			next--
		}
	}
	u.pos = max(0, min(len(u.order)-1, next))
	if group || u.pos < u.first || u.pos >= u.first+u.cols {
		u.first = max(0, min(u.pos, len(u.order)-u.cols))
	}
	if old != u.first {
		u.preview()
	}
}
func (u *cullStudio) action(id uintptr) {
	if privateMode() || !vaultGalleryAllowed() {
		closeCullingStudio()
		return
	}
	defer u.refresh()
	if u.desk.w > 0 {
		defer u.syncScanControls()
	}
	if u.stop != nil {
		if id == cuPurpose || id == cuBatch {
			setSelection(u.controls[cuPurpose], u.purpose)
			setSelection(u.controls[cuBatch], 0)
		}
		if id == cuFilter {
			u.pos = 0
			u.filtered()
		}
		if id == cuCancel {
			u.stop()
			u.notice = "正在停止…"
		}
		return
	}
	switch id {
	case cuAdvanced:
		u.showWeights13(!u.advanced)
		if u.desk.w > 0 {
			u.deskLayout(u.desk.w, u.desk.h)
		}
	case cuImport15:
		u.importStars15()
	case cuXMP:
		u.exportStars13()
	case cuPurpose:
		u.choosePurpose()
	case cuBatch:
		u.keepGroup95()
	case cuInspect, cuResearch, cuRate:
		u.inspect95(id)
	case cuOpen:
		path, e := chooseFolder(u.h, "选择本地照片目录，包含子目录")
		if cullUI != u {
			return
		}
		if e != nil || path != "" && !privacyLocalPath(path) {
			u.notice = "请选择可访问的本地目录。"
			return
		}
		if path != "" {
			u.scan(path)
		}
	case cuPeople:
		if u.byPeople != 0 {
			u.regroup()
			return
		}
		if people.mode == 0 || len(u.order) == 0 {
			u.notice = "请先扫描照片并在隐私中心启用人物相册。"
			return
		}
		base, mode, shots := people.base, people.mode, u.set.shots
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan cullSet, 1)
		u.peopleResult, u.stop, u.peopleMode = ch, cancel, mode
		u.notice = "读取已授权的人物索引…"
		go func() {
			groups, e := cullPeople(ctx, base, mode, shots)
			ch <- cullSet{groups: groups, err: e}
		}()
	case cuFilter:
		u.notice = map[int]string{8: "缩略图纹理偏少，可能由虚化、平滑背景或失焦引起，请查看 100%。", 9: "曝光时间长于焦距倒数（优先等效焦距），未考虑防抖或三脚架，请核实。", 10: "预览高光占比约 12% 以上或暗部约 30% 以上，不能据此判断原片过曝。"}[selected(u.controls[cuFilter])]
		u.pos = 0
		u.filtered()
	case cuApply:
		var w culling.Weights
		for i := range w {
			n, e := strconv.Atoi(editText(u.controls[cuWeight+uintptr(i)]))
			if e != nil {
				u.notice = "每项权重请填写 0 到 100 的整数。"
				return
			}
			w[i] = n
		}
		if !w.Valid() {
			u.notice = "每项权重应在 0 到 100 之间，至少一项大于零。"
			return
		}
		prior := u.book.Weights
		u.book.Weights = w
		if u.book.save() != nil {
			u.book.Weights = prior
			u.notice = "未能保存权重，仍沿用上次设置。"
			return
		}
		u.purpose = purposeCustom
		setSelection(u.controls[cuPurpose], purposeCustom)
		u.rank95()
		u.pos = 0
		u.filtered()
		u.notice = "已按相对权重重排，缺少依据的项目不参与计算。"
	case cuColumns:
		if u.desk.w > 0 {
			setSelection(u.controls[cuDeskLayout], (slices.Index(deskColumns, u.cols)+1)%4)
			u.deskAction(cuDeskLayout)
			return
		}
		u.cols = map[int]int{1: 2, 4: 2, 2: 9, 9: 4}[u.cols]
		u.first = max(0, min(u.pos, len(u.order)-u.cols))
		if u.cols == 2 {
			setText(u.controls[id], "九图对比")
		} else if u.cols == 9 {
			setText(u.controls[id], "四图对比")
		} else {
			setText(u.controls[id], "双图对比")
		}
		u.preview()
	case cuOne, cuFit, cuEyes:
		u.zoom = int(id - cuFit)
		u.x, u.y = .5, .5
		u.preview()
		u.notice = []string{"全图对比 · 选择照片后按 P 保留、X 淘汰、U 待定", "点击细节位置，同步移动所有照片的 100% 视窗。", "仅在本机临时定位最大脸部。眼部纹理供相近画面参考，请人工比较表情与对焦。"}[u.zoom]
	case cuPrev, cuGroupPrev:
		u.navigate(-1, id == cuGroupPrev)
	case cuNext, cuGroupNext:
		u.navigate(1, id == cuGroupNext)
	case cuKeep, cuReject, cuMaybe, cuClear:
		if len(u.order) == 0 {
			return
		}
		idx := u.order[u.pos]
		s := u.set.shots[idx]
		n := (int(id-cuKeep) + 1) % 4
		old := u.book.Marks[cullMarkKey(s)]
		if !cullAllowed(s.Path) || sensitivePending(s.Digest) || u.book.mark(s, n) != nil {
			u.notice = "无法保存标记，原图未改动。"
			return
		}
		u.push105(cullEdit105{s, old, n, false})
		u.notice = "已保存虚拟标记 · " + cullLabels[n] + "，不影响原文件和图库评分。"
		u.filtered()
	case cuExport:
		if u.kept == 0 {
			u.notice = "请先手动标记要保留的照片。"
			return
		}
		dest, e := chooseFolder(u.h, "选择保留项副本的本地导出目录")
		if cullUI != u || dest == "" {
			return
		}
		if e != nil || !privacyLocalPath(dest) || vaultHidden(dest) {
			u.notice = "请选择本地导出目录。"
			return
		}
		if !albumConfirm(u.h, fmt.Sprintf("将本次目录中全部 %d 个保留项的原文件复制到以下位置（包括筛选外的保留项）？\r\n%s\r\n副本包含原始元数据，重复内容自动跳过。", u.kept, dest)) || cullUI != u || privateMode() || !vaultGalleryAllowed() {
			return
		}
		var kept []culling.Shot
		for i, s := range u.set.shots {
			if u.book.Marks[u.set.info[i].key] == cullKeep {
				kept = append(kept, s)
			}
		}
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan cullExportResult, 1)
		u.stop, u.exporting = cancel, ch
		u.notice = "正在核对文件并复制保留项…"
		go func() { ch <- cullExport(ctx, dest, kept) }()
	case 2:
		closeCullingStudio()
	}
}

func cullingMessage(m message) bool {
	u := cullUI
	if u == nil || m.ID != 0x100 || !belongs(u.h, m.Window) || keyPressed(18) {
		return false
	}
	for i := range cullFields {
		if m.Window == u.controls[cuWeight+uintptr(i)] {
			return false
		}
	}
	if (m.Window == u.controls[cuFilter] || m.Window == u.controls[cuPurpose] || m.Window == u.controls[cuBatch] || m.Window == u.controls[cuDeskLayout]) && send(m.Window, 0x157, 0, 0) != 0 {
		return false
	}
	if keyPressed(17) {
		if m.WParam != 'Z' {
			return false
		}
		if m.LParam&(1<<30) == 0 {
			u.edit105(-1)
		}
		return true
	}
	if m.WParam >= '0' && m.WParam <= '5' {
		if m.LParam&(1<<30) == 0 {
			u.edit105(int(m.WParam - '0'))
		}
		return true
	}
	id := map[uintptr]uintptr{'C': cuColumns, 32: cuOne, 'F': cuFit, 'P': cuKeep, 'X': cuReject, 'U': cuMaybe, 37: cuPrev, 39: cuNext, 33: cuGroupPrev, 34: cuGroupNext}[m.WParam]
	if m.WParam == 32 && u.zoom != 0 {
		id = cuFit
	}
	if id == 0 {
		return false
	}
	if m.LParam&(1<<30) == 0 || id == cuPrev || id == cuNext {
		u.action(id)
	}
	return true
}

func (u *cullStudio) resize(w, h int32) {
	if photoUI.pages[u.h] != nil && w > 0 && h > 0 {
		u.deskLayout(w, h)
		return
	}
	dx, dy := max(0, w-cullW), max(0, h-cullH)
	if u.dx == dx && u.dy == dy {
		return
	}
	u.dx, u.dy = dx, dy
	for id, p := range u.anchors {
		if p.Y == 526 {
			p.Y += dy
			p.X += dx / 2
		} else {
			p.X += dx
		}
		user.NewProc("SetWindowPos").Call(u.controls[id], 0, uintptr(p.X), uintptr(p.Y), 0, 0, 4|swpNoActivate|swpNoSize)
	}
	u.resizePending = u.sizing
	if !u.sizing {
		u.preview()
	}
	u.refresh()
}

func cullProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := cullUI; u != nil && h == u.h {
		switch msg {
		case 0x24:
			if l != 0 {
				r := rect{Right: cullW, Bottom: cullH}
				user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), cullStyle, 0)
				m := *(**[5]point)(unsafe.Pointer(&l))
				m[3] = point{r.Right - r.Left, r.Bottom - r.Top}
				return 0
			}
		case 0x231:
			u.sizing = true
		case 0x232:
			u.sizing = false
			if u.resizePending {
				u.resizePending = false
				u.preview()
				u.refresh()
			}
		case wmSize:
			if w != 1 && u.anchors != nil {
				u.resize(int32(l&0xffff), int32(l>>16&0xffff))
			}
		case wmDestroy:
			user.NewProc("KillTimer").Call(h, cullTimer)
			if u.stop != nil {
				u.stop()
			}
			if u.view.cancel != nil {
				u.view.cancel()
			}
			cullUI = nil
			return 0
		case wmCommand:
			id, code := w&0xffff, w>>16
			if u.desk.w > 0 && (id == cuDeskLayout && code == 1 || (id == cuDeskFill || id == cuDeskMore) && code == 0) {
				u.deskAction(id)
				return 0
			}
			if code == 0 && id < cuWeight || code == 1 && (id == cuFilter || id == cuPurpose || id == cuBatch) {
				u.action(id)
			}
			return 0
		case wmTimer:
			if w == cullTimer {
				u.tick()
				return 0
			}
		case 0x201:
			u.click(point{int32(int16(l)), int32(int16(l >> 16))})
			return 0
		case 0x14:
			return 1
		case wmPaint:
			u.paint()
			return 0
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d != nil && d.Type == 4 {
				if u.desk.w > 0 {
					active := w == cuDeskFill && u.zoom == 3 || u.zoom < 3 && w == cuFit+uintptr(u.zoom) || w == cuAdvanced && u.advanced
					settingAction(d, active, w != cuKeep && w != cuReject && w != cuMaybe)
				} else {
					drawReviewButton(*d, w == cuOpen || w == cuFit+uintptr(u.zoom))
				}
				return 1
			}
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
