package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A scope intersects the normal gallery filter, sort and query. Filter
// the already-owned tiles in place without retaining discarded metadata.
type galleryScope struct {
	folder string
	month  int // 0 unrestricted, -1 missing EXIF date
}

func capturedMonth(date string) int {
	if len(date) < 10 {
		return -1
	}
	at, err := time.Parse(time.DateOnly, strings.ReplaceAll(date[:10], ":", "-"))
	if err != nil || at.Year() < 1 {
		return -1
	}
	return at.Year()*100 + int(at.Month())
}
func monthLabel(m int) string {
	if m == -1 {
		return iqText("无拍摄日期", "No capture date")
	}
	return fmt.Sprintf("%04d / %02d", m/100, m%100)
}
func (s galleryScope) apply(items []tile) []tile {
	dir := strings.ToLower(filepath.Clean(s.folder))
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return slices.DeleteFunc(items, func(t tile) bool {
		if s.month != 0 && capturedMonth(t.item.Captured) != s.month {
			return true
		}
		return s.folder != "" && !strings.HasPrefix(strings.ToLower(filepath.Clean(t.item.Path)), dir)
	})
}
func (s galleryScope) summary(status string) string {
	if s == (galleryScope{}) {
		return status
	}
	prefix := iqText("筛选", "Scope")
	if s.folder != "" {
		prefix += " · " + filepath.Base(s.folder)
	}
	if s.month != 0 {
		prefix += " · " + monthLabel(s.month)
	}
	return prefix + "   |   " + status
}

type workSummary struct {
	count, today, unseen, duplicates, similar, broken, untagged int
	months                                                      map[int]int
	dirs                                                        map[string]int
}

func summarizeLibrary(items []CatalogItem, now time.Time) workSummary {
	s := workSummary{months: map[int]int{}, dirs: map[string]int{}}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	end := day.AddDate(0, 0, 1).Unix()
	blocked := map[string]bool{}
	for _, path := range prefs.Excluded {
		blocked[catKey(path)] = true
	}
	for i := range items {
		x := &items[i]
		if x.Path == "" || vaultHidden(x.Path) || len(blocked) > 0 && blocked[catKey(x.Path)] {
			continue
		}
		s.count++
		if x.Added >= day.Unix() && x.Added < end {
			s.today++
		}
		if x.Plays == 0 {
			s.unseen++
		}
		if x.Broken {
			s.broken++
		}
		if x.DuplicateOf != "" {
			s.duplicates++
		}
		if x.SimilarTo != "" {
			s.similar++
		}
		if len(x.Tags) == 0 && len(x.AutoTags) == 0 {
			s.untagged++
		}
		s.months[capturedMonth(x.Captured)]++
		s.dirs[filepath.Dir(x.Path)]++
	}
	return s
}

// Popup commands return one-based positions. Never continue after a lock,
// closed gallery or stale viewer. All handles are owned by this UI thread.
func pickMenu(h uintptr, labels []string) int {
	if h == 0 || privateMode() || vaultLocked() {
		return 0
	}
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, s := range labels {
		if s == "" {
			menuItem(menu, 0, "", 0x800)
			continue
		}
		menuItem(menu, uintptr(i+1), strings.ReplaceAll(s, "&", "&&"), 0)
	}
	pos, _ := cursorPoint()
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pos.X), uintptr(pos.Y), 0, h, 0)
	if privateMode() || vaultLocked() || id > uintptr(len(labels)) || h != gallery.window && h != catViewer.window {
		return 0
	}
	return int(id)
}

func childFolders(dirs map[string]int, root string) ([]string, []string) {
	sub := map[string]int{}
	for path, n := range dirs {
		rel, e := filepath.Rel(root, path)
		if e != nil || !filepath.IsLocal(rel) || rel == "." {
			continue
		}
		child, _, _ := strings.Cut(rel, string(filepath.Separator))
		sub[child] += n
	}
	var names, labels []string
	for k := range sub {
		names = append(names, k)
	}
	slices.Sort(names)
	for _, k := range names {
		labels = append(labels, fmt.Sprintf("%s   ·   %d    ›", k, sub[k]))
	}
	return names, labels
}
func (s workSummary) folderMenu(h uintptr) string {
	roots := slices.Clone(current.Directories)
	if len(roots) == 0 {
		return ""
	}
	n := pickMenu(h, roots)
	if n == 0 {
		return ""
	}
	root := roots[n-1]
	for {
		names, labels := childFolders(s.dirs, root)
		if len(names) == 0 {
			return root
		}
		id := pickMenu(h, append([]string{iqText("选择此目录及子目录", "Use folder and subfolders") + " · " + filepath.Base(root)}, labels...))
		if id == 0 {
			return ""
		}
		if id == 1 {
			return root
		}
		root = filepath.Join(root, names[id-2])
	}
}

func (v *galleryView) workbench() error {
	h := gallery.window
	if privateMode() || vaultLocked() || h == 0 {
		return nil
	}
	now := time.Now()
	s := summarizeLibrary(catalogItems(), now)
	fmtCount := func(zh, en string, n int) string { return fmt.Sprintf("%s     %d", iqText(zh, en), n) }
	id := pickMenu(h, []string{
		fmtCount("图库总览 · 全部图片", "All photos", s.count),
		fmtCount("今天新增", "Added today", s.today),
		fmtCount("从未播放", "Never played", s.unseen),
		fmtCount("重复副本", "Duplicate copies", s.duplicates),
		fmtCount("相似照片", "Similar", s.similar),
		fmtCount("无法解码", "Unreadable", s.broken),
		fmtCount("尚无标签", "Untagged", s.untagged), "",
		iqText("按绑定目录逐级选择…", "Browse folders…"), iqText("按拍摄月份筛选…", "Capture month…"),
		iqText("清除目录与月份限制", "Clear folder and month")})
	if id == 0 || gallery.view != v {
		return nil
	}
	filter, query := 2, ""
	scope := galleryScope{}
	switch id {
	case 1:
	case 2:
		query = "added=" + now.Format(time.DateOnly)
	case 3:
		filter = 5
	case 4:
		filter = 7
	case 5:
		filter = 8
	case 6:
		filter = 14
	case 7:
		filter = untaggedFilter
	case 9, 10, 11:
		scope = v.scope
		if id == 9 {
			if scope.folder = s.folderMenu(h); scope.folder == "" {
				return nil
			}
		} else if id == 10 {
			var months []int
			for m := range s.months {
				months = append(months, m)
			}
			slices.Sort(months)
			slices.Reverse(months)
			var labels []string
			for _, m := range months {
				labels = append(labels, fmt.Sprintf("%s    ·    %d", monthLabel(m), s.months[m]))
			}
			if len(labels) == 0 {
				return nil
			}
			n := pickMenu(h, labels)
			if n == 0 {
				return nil
			}
			scope.month = months[n-1]
		} else {
			scope = galleryScope{}
		}
		if id == 11 || selected(gallery.filter) >= 2 {
			filter = selected(gallery.filter)
			query = editText(gallery.query)
		}
	default:
		return nil
	}
	if gallery.view != v || privateMode() || vaultLocked() {
		return nil
	}
	v.scope = scope
	setSelection(gallery.filter, filter)
	if editText(gallery.query) != query {
		setText(gallery.query, query)
	} else {
		galleryReload(true)
	}
	user.NewProc("SetFocus").Call(h)
	return nil
}

// Keep the management menu independent of catalog scans and selection filters.
var galleryCollections = []navItem{{idAlbums, "智能相册"}, {idPeople, "人物相册"}, {idOrganizer, "智能整理"}}
var galleryCleanup = []navItem{{idDedup, "重复管理"}, {idClean85, "智能清理"}, {idArchiveDesk, "归档助手"}}

func libraryManagementItems() []navItem {
	items := []navItem{{gImport, "＋ 添加文件夹"}, {idLayout, iqText("管理壁纸文件夹", "Manage wallpaper folders")}, {}}
	items = append(items, galleryCollections...)
	items = append(items, navItem{gBasket, iqText("收藏篮    Ctrl+B", "Basket    Ctrl+B")})
	items = append(items, navItem{})
	items = append(items, galleryCleanup...)
	return append(items, navItem{}, navItem{idRecycle85, "拾景回收站"})
}
func (v *galleryView) manageLibrary() error {
	h := gallery.window
	if h == 0 || v == nil || gallery.view != v || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	items := libraryManagementItems()
	labels := make([]string, len(items))
	for i, item := range items {
		if item.id != 0 {
			labels[i] = tr(item.label)
		}
	}
	n := pickMenu(h, labels)
	if n == 0 || gallery.window != h || gallery.view != v || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	id := items[n-1].id
	switch id {
	case 0:
		return nil
	case gImport, gBasket:
		return galleryAction(id)
	case idLayout:
		showPanel()
	}
	return command(id)
}
