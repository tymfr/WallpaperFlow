package desktop

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"time"
	"unsafe"
)

func duplicateGroups(items []CatalogItem, mode int) []dupeGroup {
	byPath := make(map[string]CatalogItem, len(items))
	for _, it := range items {
		if !it.Broken {
			byPath[catKey(it.Path)] = it
		}
	}
	roots := map[string]int{}
	var groups []dupeGroup
	for _, it := range items {
		if it.Broken {
			continue
		}
		root := it.DuplicateOf
		if mode == 1 {
			if it.DuplicateOf != "" {
				continue
			}
			root = it.SimilarTo
		}
		if root == "" {
			continue
		}
		key := catKey(root)
		first, found := byPath[key]
		if !found || key == catKey(it.Path) {
			continue
		}
		idx, ok := roots[key]
		if !ok {
			idx = len(groups)
			roots[key] = idx
			groups = append(groups, dupeGroup{members: []CatalogItem{first}})
		}
		groups[idx].members = append(groups[idx].members, it)
	}
	favorites := map[string]bool{}
	for _, path := range prefs.Favorites {
		favorites[catKey(path)] = true
	}
	for _, g := range groups {
		slices.SortStableFunc(g.members, func(a, b CatalogItem) int {
			fa, fb := favorites[catKey(a.Path)], favorites[catKey(b.Path)]
			if fa != fb {
				if fa {
					return -1
				}
				return 1
			}
			if a.Quality != b.Quality {
				return cmp.Compare(b.Quality, a.Quality)
			}
			if a.Width*a.Height != b.Width*b.Height {
				return cmp.Compare(b.Width*b.Height, a.Width*a.Height)
			}
			return cmp.Compare(b.Size, a.Size)
		})
	}
	return groups
}
func setupDuplicates(h uintptr) {
	u := &duplicatesUI
	u.window = h
	u.mode = formCombo(h, 20, 20, 166, []string{"完全相同", "相似及不同尺寸", iqText("操作历史", "History")}, dupKind)
	u.groups = formCombo(h, 196, 20, 504, nil, dupGroup)
	albumButton(h, dupRefresh, "刷新", 712, 16, 108)
	u.summary = albumText(h, "", 20, 64, 800, true)
	u.list = formControl(h, "LISTBOX", "", 0xa10101, 20, 340, 800, 115, dupList)
	u.detail = formControl(h, "STATIC", "", 0x8080, 20, 464, 800, 25, 0)
	u.detail2 = formControl(h, "STATIC", "", 0x8080, 20, 491, 800, 25, 0)
	u.notice = albumText(h, "", 20, 521, 802, false)
	albumButton(h, dupPreview, "查看原图", 20, 564, 120)
	albumButton(h, dupKeep, "保留选中", 150, 564, 110)
	albumButton(h, dupOne, "回收选中…", 270, 564, 122)
	albumButton(h, dupMove, "回收本组其余…", 402, 564, 156)
	albumButton(h, dupRestore, "拾景回收站", 688, 564, 132)
	duplicatesRefresh()
}
func (u dupeGroup) size(keep int) int64 {
	var n int64
	for i, it := range u.members {
		if i != keep {
			n += it.Size
		}
	}
	return n
}
func duplicatesRefresh() {
	u := &duplicatesUI
	if u.window == 0 {
		return
	}
	u.group = 0
	mode := selected(u.mode)
	history := mode == 2
	var choices []string
	u.history = recycleBook{}
	u.data = nil
	if history {
		b, err := readRecycle()
		if err != nil {
			setText(u.summary, tr("读取记录失败 · ")+galleryError(err))
			return
		}
		u.history = b
		choices = []string{tr("回收及恢复历史")}
		setText(u.summary, fmt.Sprintf(iqText("共 %d 条操作记录   ·   可在拾景回收站恢复或永久删除", "%d records · Restore or permanently delete in the recycle bin"), len(b.Records)))
	} else {
		u.data = duplicateGroups(catalogItems(), mode)
		var n int64
		for i, g := range u.data {
			n += g.size(0)
			choices = append(choices, fmt.Sprintf(tr("第 %d 组  ·  %d 张    %s"), i+1, len(g.members), filepath.Base(g.members[0].Path)))
		}
		if len(choices) == 0 {
			choices = append(choices, tr("未找到匹配项，可在索引完成后刷新"))
		}
		setText(u.summary, fmt.Sprintf(tr("共 %d 组   ·   其余文件约 %.1f MB   ·   优先保留收藏和画质较高的图片"), len(u.data), float64(n)/(1<<20)))
	}
	// Entries include original filenames. Avoid translating the entire value.
	setRawChoices(u.groups, choices)
	duplicateSelectGroup()
}
func dupEnable(id uintptr, enabled bool) {
	h, _, _ := user.NewProc("GetDlgItem").Call(duplicatesUI.window, id)
	var flag uintptr
	if enabled {
		flag = 1
	}
	user.NewProc("EnableWindow").Call(h, flag)
}
func duplicateSelectGroup() {
	u := &duplicatesUI
	u.pick, u.keep = 1, 0
	u.group = selected(u.groups)
	send(u.list, 0x184, 0, 0)
	add := func(s string) { user.NewProc("SendMessageW").Call(u.list, 0x180, 0, uintptr(unsafe.Pointer(wide(s)))) }
	if selected(u.mode) == 2 {
		u.pick = 0
		for i := len(u.history.Records) - 1; i >= 0; i-- {
			item := u.history.Records[i]
			state := "已回收"
			if item.Restored > 0 {
				state = "已恢复"
			}
			add(fmt.Sprintf("%s   ·   %s    %s", time.Unix(item.At, 0).Format(time.DateTime), tr(state), item.Path))
		}
	} else if u.group < len(u.data) {
		for _, p := range u.data[u.group].members {
			add(fmt.Sprintf(tr("%d 分    %d × %d    %.2f MB    %s"), p.Quality, p.Width, p.Height, float64(p.Size)/(1<<20), filepath.Base(p.Path)))
		}
	}
	send(u.list, 0x186, uintptr(u.pick), 0)
	duplicateDetails()
}
func duplicateItems() (*CatalogItem, *CatalogItem) {
	u := &duplicatesUI
	if u.group < 0 || u.group >= len(u.data) {
		return nil, nil
	}
	list := u.data[u.group].members
	if min(u.keep, u.pick) < 0 || max(u.keep, u.pick) >= len(list) {
		return nil, nil
	}
	return &list[u.keep], &list[u.pick]
}
func duplicateDetails() {
	u := &duplicatesUI
	keep, chosen := duplicateItems()
	restore := false
	setText(u.detail, "")
	setText(u.detail2, "")
	setText(u.notice, "")
	if chosen != nil {
		setText(u.detail, tr("保留   ")+keep.Path)
		setText(u.detail2, tr("选中   ")+chosen.Path)
		text := fmt.Sprintf(tr("本组其余文件 %.2f MB。移入拾景回收站后仍占用磁盘空间。"), float64(u.data[u.group].size(u.keep))/(1<<20))
		if selected(u.mode) == 1 {
			text = "相似照片可能是不同作品，请比较原图后再操作。"
		}
		setText(u.notice, text)
	} else if idx := len(u.history.Records) - u.pick - 1; u.pick >= 0 && idx >= 0 {
		r := u.history.Records[idx]
		setText(u.detail, r.Path)
		restore = r.Restored == 0
		if restore {
			setText(u.notice, "恢复时将验证内容。若原位置存在同名文件，操作会停止。")
		} else {
			setText(u.notice, tr("恢复于 ")+time.Unix(r.Restored, 0).Format(time.DateTime))
		}
	}
	dupEnable(dupKeep, chosen != nil && u.keep != u.pick)
	dupEnable(dupPreview, chosen != nil)
	dupEnable(dupOne, chosen != nil && u.keep != u.pick)
	dupEnable(dupMove, chosen != nil)
	dupEnable(dupRestore, selected(u.mode) != 2 || restore)
	user.NewProc("InvalidateRect").Call(u.window, 0, 0)
}
func duplicateAction(id uintptr) error {
	u := &duplicatesUI
	keep, pick := duplicateItems()
	switch id {
	case 2:
		user.NewProc("DestroyWindow").Call(u.window)
	case dupKind, dupRefresh:
		duplicatesRefresh()
	case dupGroup:
		duplicateSelectGroup()
	case dupList:
		u.pick = int(int32(send(u.list, 0x188, 0, 0)))
		duplicateDetails()
	case dupKeep:
		if pick != nil {
			u.keep = u.pick
			duplicateDetails()
		}
	case dupPreview:
		if pick != nil {
			members := u.data[u.group].members
			return pageSequence(len(members), u.pick, func(i int) string { return members[i].Path }).open(catFullScreen(), nil)
		}
	case dupOne:
		if pick != nil && u.keep != u.pick {
			return confirmRecycle(u.window, []CatalogItem{*pick}, keep)
		}
	case dupMove:
		if pick != nil {
			group := u.data[u.group].members
			return confirmRecycle(u.window, slices.Delete(slices.Clone(group), u.keep, u.keep+1), keep)
		}
	case dupRestore:
		if selected(u.mode) != 2 {
			return openScoreRecycle()
		}
		i := len(u.history.Records) - 1 - u.pick
		if i < 0 || i >= len(u.history.Records) {
			return changedPhotoError()
		}
		record := u.history.Records[i]
		if err := openScoreRecycle(); err != nil {
			return err
		}
		if scores == nil || scores.busy || !scores.bin || privateMode() || !vaultGalleryAllowed() {
			return nil
		}
		return scores.focusRecord(record)
	}
	return nil
}

func paintDuplicates(h uintptr) {
	grid := editorGrid(h)
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	var canvas uintptr
	gdip.NewProc("GdipCreateFromHDC").Call(dc, uintptr(unsafe.Pointer(&canvas)))
	if canvas != 0 {
		defer gdip.NewProc("GdipDeleteGraphics").Call(canvas)
	}
	render := func(x int32, title string, p *CatalogItem) {
		r := grid.area(rect{x, 94, x + 394, 294})
		box(dc, r, bg, bg, 8)
		if p != nil {
			title = tr(title) + fmt.Sprintf(tr("  ·  %d 分    %d × %d"), p.Quality, p.Width, p.Height)
			if canvas != 0 {
				drawThumb(canvas, p.Thumb, r)
			}
		} else {
			title = ""
		}
		label(dc, grid.area(rect{x, 296, x + 394, 334}), title, boldFont, ink, 1)
	}
	keep, pick := duplicateItems()
	render(20, "保留", keep)
	render(426, "选中", pick)
}
func duplicatesProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case wmPaint:
		paintDuplicates(h)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		if !privateMode() && w>>16 <= 1 {
			if err := duplicateAction(w & 0xffff); err != nil {
				popupText(h, galleryError(err))
			}
		}
	case wmDestroy:
		if duplicatesUI.token != 0 {
			gdip.NewProc("GdiplusShutdown").Call(duplicatesUI.token)
		}
		duplicatesUI.token, duplicatesUI.window = 0, 0
		duplicatesUI.data = nil
		duplicatesUI.history = recycleBook{}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
