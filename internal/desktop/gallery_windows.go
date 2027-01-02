package desktop

import (
	"cmp"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const (
	galleryClass    = "PhotoRotatorGallery"
	galleryWidth    = 964
	galleryHeight   = 662
	galleryPageSize = 8
	gFilter         = 701 + iota
	gOrder
	gSearch
	gLeft
	gRight
	gFavorite
	gExclude
	gLocate
	gLock
	gChange
	gApply
	gSafe
	gView
	gTag
	gRefresh
	gTarget
	gHelp
	gAlbums
	gQuickPicks
	gInfo
	gCopyPath
	gCopyFile
	gOriginal
	gLater
	gRecycle
	gRelated
	gReset
	gAI
	gVaultHide
	gPhotoStudy
)

const curatedFilter = 16

var galleryFilters = []string{"当前屏幕", "播放历史", "全部图片", "我的收藏", "已排除", "未播放", "最近播放", "完全重复", "近似图片", "横屏", "竖屏", "超宽屏", "4K 及以上", "智能推荐", "损坏图片", "已打标签", "图片甄选"}
var gallerySort = []string{"默认顺序", "文件名", "像素从高到低", "文件从大到小", "最近修改", "播放次数", "最近播放", "推荐分数", "亮度", "最近添加", "画质评分", "个人匹配度", "相似聚合"}

const albumFilter = 17
const basketFilter = 18
const untaggedFilter = 19

var activeAlbum album

type tile struct {
	item   CatalogItem
	group  photoSet
	screen int
}

var gallery struct {
	window, filter, sort, query, target, title, desc, tags, progress, pageLabel uintptr
	tiles                                                                       []tile
	view                                                                        *galleryView
	registered                                                                  bool
	page, pick                                                                  int
	token                                                                       uintptr
	targetNames                                                                 []string
	tagPath, tagSource                                                          string
	tagDrafts                                                                   map[string]string
	sidebar                                                                     bool
}

const galleryHelp = "输入 match>=80 可按个人匹配度筛选。点击匹配分可快速评分。Ctrl 多选 2 到 4 张后，按 C 对比。\n\n" + "普通词可以搜索文件名、目录、标签、分类、分辨率和日期。多个条件用空格分隔，所有条件都满足时才显示。\n\n" +
	"数值可用 =、>、>=、<、<=。文件大小支持 B、KB、MB、GB，默认单位 MB，1 MB 按 1024 KB 计算。\n\n" +
	"size>1.5MB size<=8MB    文件大小\n" +
	"width>=1920 height>=1080    宽度和高度\n" +
	"pixels>=2073600    总像素数\n" +
	"plays=0    从未播放\n" +
	"added=2026-12-18    本地文件创建日期\n" +
	"added>=2026-12-01 added<2027-01-01    日期范围\n\n" +
	"quality>=90    画质评分 0 到 100\n" +
	"中文检索可试“最近一个月新增的高清横屏人像”或“深色城市壁纸”。分类词依赖名称与标签。\n" +
	"历史按组恢复。搜索、全屏查看、标签、收藏和单图操作针对每组首张图片。"

type galleryRule struct {
	field, op string
	value     float64
	end       int64 // Exclusive end of a local calendar day.
}

func galleryDate(ts int64) string {
	if ts <= 0 {
		return "未知"
	}
	return time.Unix(ts, 0).Local().Format(time.DateOnly)
}

// Parse once per query. Text and structured terms use AND semantics.
func galleryQuery(search string) ([]string, []galleryRule, error) {
	if id, ok := strings.CutPrefix(search, salonPrefix); ok {
		if _, known := salonThemeFor(id); !known {
			return nil, nil, fmt.Errorf("%s", iqText("未知策展主题", "Unknown curation theme"))
		}
	}
	var text []string
	var rules []galleryRule
	for _, word := range albumTerms(search) {
		i := strings.IndexAny(word, "<>=")
		if i < 1 || !slices.Contains([]string{"size", "width", "height", "pixels", "plays", "added", "quality", "match"}, word[:i]) {
			text = append(text, word)
			continue
		}
		rule := galleryRule{field: word[:i], op: word[i : i+1]}
		raw := word[i+1:]
		if rule.op != "=" && strings.HasPrefix(raw, "=") {
			rule.op += "="
			raw = raw[1:]
		}
		if rule.field == "added" {
			date, err := time.ParseInLocation(time.DateOnly, raw, time.Local)
			if err != nil {
				return nil, nil, fmt.Errorf("日期格式应为 added=2026-12-18。")
			}
			rule.value = float64(date.Unix())
			rule.end = date.AddDate(0, 0, 1).Unix()
		} else {
			scale := float64(1)
			if rule.field == "size" {
				scale = 1 << 20
				for i, unit := range []string{"gb", "mb", "kb", "b"} {
					if strings.HasSuffix(raw, unit) {
						raw = strings.TrimSuffix(raw, unit)
						scale = math.Ldexp(1, 10*(3-i))
						break
					}
				}
			}
			n, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(n) || math.IsInf(n*scale, 0) || n < 0 || rule.field != "size" && math.Trunc(n) != n {
				return nil, nil, fmt.Errorf("筛选条件 %q 无效，请查看筛选说明。", word)
			}
			rule.value = n * scale
		}
		rules = append(rules, rule)
	}
	return text, rules, nil
}

func (r galleryRule) matches(item CatalogItem) bool { return r.matchesProfile(item, nil) }
func (r galleryRule) matchesProfile(item CatalogItem, profile map[string]int) bool {
	var v float64
	switch r.field {
	case "width", "height", "pixels":
		if item.Width <= 0 || item.Height <= 0 {
			return false
		}
		v = float64(item.Width)
		if r.field == "height" {
			v = float64(item.Height)
		}
		if r.field == "pixels" {
			v *= float64(item.Height)
		}
	case "size":
		v = float64(item.Size)
	case "plays":
		v = float64(item.Plays)
	case "match":
		if profile == nil {
			profile = aiProfile()
		}
		v = float64(galleryMatch(item.Path, profile))
		if v < 0 {
			return false
		}
	case "quality":
		v = float64(item.Quality)
	case "added":
		if item.Added <= 0 {
			return false
		}
		v = float64(item.Added)
		// Treat the entire day as equal even across a daylight saving change.
		if v >= r.value && item.Added < r.end {
			v = r.value
		}
	}
	switch r.op {
	case ">=":
		return v >= r.value
	case "<=":
		return v <= r.value
	case ">":
		return v > r.value
	case "<":
		return v < r.value
	}
	return v == r.value
}

func filterItems(items []CatalogItem, filter, order int, search string) []tile {
	var result []tile
	now := time.Now()
	if filter == albumFilter {
		items = activeAlbum.filter(items)
	}
	var visionMatch func(CatalogItem) bool
	if text, ok := strings.CutPrefix(search, visionRulePrefix); ok {
		visionMatch = visionRuleFilter(text, now)
		search = ""
	}
	query, rules, err := galleryQuery(search)
	if err != nil {
		return nil
	}
	var profile map[string]int
	if order == 11 || slices.ContainsFunc(rules, func(v galleryRule) bool { return v.field == "match" }) {
		profile = aiProfile()
	}
	// Collect row numbers for large, selective queries before allocating
	// tiles. Repeatedly growing a []tile copies all photo metadata each time.
	sparse := len(items) >= 4096 && filter >= 2 && filter != 3 && filter != 4 &&
		(filter != 2 || len(query) > 0 || len(rules) > 0)
	var positions []int
	pos := 0
	add := func(item CatalogItem, group photoSet, screen int) {
		if item.Path == "" || vaultHidden(item.Path) || slices.ContainsFunc(group, vaultHidden) {
			return
		}
		if visionMatch != nil && !visionMatch(item) {
			return
		}
		for _, rule := range rules {
			if !rule.matchesProfile(item, profile) {
				return
			}
		}
		if len(query) > 0 {
			haystack := ""
			for _, word := range query {
				if strings.HasPrefix(word, "@") {
					if !albumFacet(word, item, now) {
						return
					}
					continue
				}
				if haystack == "" {
					haystack = strings.ToLower(fmt.Sprintf("%s %s %s %s %dx%d %.1fMB %s %s %s %s %s", item.Path, item.Category, item.Predicted, strings.Join(item.Tags, " "), item.Width, item.Height, float64(item.Size)/(1<<20), galleryDate(item.Modified), galleryDate(item.Added), item.Camera, item.Captured, strings.Join(item.AutoTags, " ")))
				}
				if !strings.Contains(haystack, word) {
					return
				}
			}
		}
		if sparse {
			positions = append(positions, pos)
			return
		}
		result = append(result, tile{item, group, screen})
	}
	lookup := func(path string) CatalogItem {
		if v, ok := catalogLookup(path); ok {
			return v
		}
		return CatalogItem{Path: path}
	}
	switch filter {
	case 0:
		if wall != nil {
			for i, path := range wall.shown {
				add(lookup(path), nil, i)
			}
		}
	case 1:
		if wall != nil {
			for i := len(wall.history) - 1; i >= 0; i-- {
				set := wall.history[i]
				if len(set) > 0 {
					add(lookup(set[0]), set, -1)
				}
			}
		}
	case 3, 4:
		list := prefs.Favorites
		if filter == 4 {
			list = prefs.Excluded
		}
		for i := len(list) - 1; i >= 0; i-- {
			add(lookup(list[i]), nil, -1)
		}
	default:
		if filter == 2 && len(query) == 0 && len(rules) == 0 {
			result = make([]tile, 0, len(items))
		}
		excluded := make(map[string]bool, len(prefs.Excluded))
		for _, path := range prefs.Excluded {
			excluded[strings.ToLower(path)] = true
		}
		for index, v := range items {
			pos = index
			if filter != basketFilter && filter != resultsFilter95 && len(excluded) > 0 && excluded[strings.ToLower(v.Path)] {
				continue
			}
			switch filter {
			case 5:
				if v.Plays > 0 {
					continue
				}
			case 6:
				if v.LastPlayed == 0 {
					continue
				}
			case 7:
				if v.DuplicateOf == "" {
					continue
				}
			case 8:
				if v.SimilarTo == "" {
					continue
				}
			case 9:
				if v.Width <= v.Height {
					continue
				}
			case 10:
				if v.Width >= v.Height {
					continue
				}
			case 11:
				if v.Height <= 0 || v.Width*10 < v.Height*21 {
					continue
				}
			case 12:
				if max(v.Width, v.Height) < 3840 {
					continue
				}
			case 13:
				if !dailyVisible(v.Path) {
					continue
				}
				if v.Broken || v.DuplicateOf != "" {
					continue
				}
			case 14:
				if !v.Broken {
					continue
				}
			case 15:
				if len(v.Tags) == 0 && len(v.AutoTags) == 0 {
					continue
				}
			case untaggedFilter:
				if len(v.Tags)+len(v.AutoTags) > 0 {
					continue
				}
			case curatedFilter:
				dir := curatedDir(current.Directories)
				if dir == "" || !pathUnder(v.Path, []string{dir}) {
					continue
				}
			}
			add(v, nil, -1)
		}
	}
	if len(positions) > 0 {
		// Sorting compact keys avoids shuffling hundreds of bytes per tile
		// and re-extracting the same base name on every comparison.
		if order == 1 {
			type namedPosition struct {
				name string
				pos  int
			}
			keys := make([]namedPosition, len(positions))
			for i, n := range positions {
				keys[i] = namedPosition{filepath.Base(items[n].Path), n}
			}
			slices.SortStableFunc(keys, func(a, b namedPosition) int { return strings.Compare(a.name, b.name) })
			for i, k := range keys {
				positions[i] = k.pos
			}
			order = -1
		}
		result = make([]tile, len(positions))
		for i, index := range positions {
			result[i] = tile{items[index], nil, -1}
		}
	}
	if filter == 6 && order == 0 {
		order = 6
	}
	if filter == 13 && order == 0 {
		order = 7
	}
	if order == 12 {
		return gallerySeries(result)
	}
	if order > 0 {
		var matches map[string]int
		if order == 11 {
			matches = make(map[string]int, len(result))
			for _, t := range result {
				matches[t.item.Path] = galleryMatch(t.item.Path, profile)
			}
		}
		slices.SortStableFunc(result, func(a, b tile) int {
			x, y := a.item, b.item
			switch order {
			case 1:
				return strings.Compare(filepath.Base(x.Path), filepath.Base(y.Path))
			case 2:
				return cmp.Compare(y.Width*y.Height, x.Width*x.Height)
			case 3:
				return cmp.Compare(y.Size, x.Size)
			case 4:
				return cmp.Compare(y.Modified, x.Modified)
			case 5:
				return cmp.Compare(y.Plays, x.Plays)
			case 6:
				return cmp.Compare(y.LastPlayed, x.LastPlayed)
			case 7:
				return cmp.Compare(y.Score, x.Score)
			case 8:
				return cmp.Compare(y.Brightness, x.Brightness)
			case 9:
				return cmp.Compare(y.Added, x.Added)
			case 10:
				return cmp.Compare(y.Quality, x.Quality)
			case 11:
				return cmp.Compare(matches[y.Path], matches[x.Path])
			}
			return 0
		})
	}
	return result
}

func selectedTile() (tile, bool) {
	if gallery.pick < 0 || gallery.pick >= len(gallery.tiles) {
		return tile{}, false
	}
	return gallery.tiles[gallery.pick], true
}

func galleryReload(reset bool) {
	if gallery.window == 0 || privateMode() {
		return
	}
	v := gallery.view
	v.favorites = make(map[string]bool, len(prefs.Favorites))
	for _, p := range prefs.Favorites {
		if !vaultHidden(p) && !viewerPending(p) {
			v.favorites[strings.ToLower(p)] = true
		}
	}
	v.recordPage95()
	if v.drag.active {
		user.NewProc("ReleaseCapture").Call()
	}
	v.drag = galleryDrag{}
	if len(v.compare) > 0 {
		_ = v.toggleCompare()
	}
	anchor, delta := v.grid.anchor()
	var anchorPath string
	if anchor < len(gallery.tiles) {
		anchorPath = gallery.tiles[anchor].item.Path
	}
	old, had := selectedTile()
	filter := selected(gallery.filter)
	var items []CatalogItem
	if filter == resultsFilter95 {
		items = v.browser.current().source.items()
	} else if filter == 2 || filter > 4 && filter != basketFilter {
		items = catalogItems()
	}
	search := editText(gallery.query)
	if filter == basketFilter {
		items = basketItems(pickBasket)
	}
	gallery.tiles = filterItems(items, filter, selected(gallery.sort), search)
	if v.scope != (galleryScope{}) {
		gallery.tiles = v.scope.apply(gallery.tiles)
	}
	if reset {
		gallery.page, gallery.pick = 0, 0
		anchor, delta = 0, 0
		v.sel = gallerySelection{}
	} else if had {
		for i, t := range gallery.tiles {
			if t.item.Path == old.item.Path && t.screen == old.screen && slices.Equal(t.group, old.group) {
				gallery.pick = i
				gallery.page = i / galleryPageSize
				break
			}
		}
	}
	if !reset && anchorPath != "" && (anchor >= len(gallery.tiles) || gallery.tiles[anchor].item.Path != anchorPath) {
		for i := range gallery.tiles {
			if gallery.tiles[i].item.Path == anchorPath {
				anchor = i
				break
			}
		}
	}
	if gallery.pick >= len(gallery.tiles) {
		gallery.pick = max(0, len(gallery.tiles)-1)
	}
	if !reset && v.sel.paths != nil {
		kept := make(map[string]bool)
		for i := range gallery.tiles {
			p := gallery.tiles[i].item.Path
			if v.sel.paths[p] {
				kept[p] = true
			}
		}
		if len(kept) < 2 {
			kept = nil
		}
		v.sel.paths = kept
		v.sel.anchor = gallery.pick
	}
	v.layout(min(anchor, len(gallery.tiles)-1), delta)
	pages := max(1, (len(gallery.tiles)+galleryPageSize-1)/galleryPageSize)
	gallery.page = gallery.pick / galleryPageSize
	setText(gallery.pageLabel, fmt.Sprintf(tr("%d / %d 页  ·  %d 项"), gallery.page+1, pages, len(gallery.tiles)))
	progress := galleryIndexProgress(catalogProgress())
	if filter == albumFilter {
		progress = albumNameForList(activeAlbum) + "  ·  " + progress
	}
	if filter == resultsFilter95 {
		progress = v.browser.current().title() + "  ·  " + progress
	}
	if !catalogReady {
		progress = tr("图库未就绪，请检查索引目录。")
	}
	if _, _, err := galleryQuery(search); err != nil {
		progress = galleryError(err)
	}
	setText(gallery.progress, v.scope.summary(progress))
	basketLabel := fmt.Sprintf(iqText("临时篮 %d ▾", "Basket %d ▾"), len(pickBasket))
	setText(galleryChild(gBasket), basketLabel)
	oldTarget := selected(gallery.target)
	var names []string
	for i := 0; i < screenCount(); i++ {
		name := fmt.Sprintf(tr("屏幕 %d"), i+1)
		if mirrorMode() {
			name = tr("全部屏幕")
		}
		if wall != nil && wall.locks[i] != "" {
			name += tr(" · 锁定")
		}
		names = append(names, name)
	}
	if !slices.Equal(gallery.targetNames, names) {
		setChoices(gallery.target, names)
		send(gallery.target, 0x14e, uintptr(min(len(names)-1, oldTarget)), 0)
		gallery.targetNames = names
	}
	galleryDetails(reset)
}

// The current screen or the history can change while the edit box has
// focus. Keep unsaved text tied to its source photo, not its tile index.
func bindGalleryTags(item CatalogItem) {
	oldPath := gallery.tagPath
	editor := editText(gallery.tags)
	if oldPath != "" {
		if editor != gallery.tagSource {
			if gallery.tagDrafts == nil {
				gallery.tagDrafts = make(map[string]string)
			}
			gallery.tagDrafts[oldPath] = editor
		} else {
			delete(gallery.tagDrafts, oldPath)
		}
	}
	gallery.tagPath = item.Path
	gallery.tagSource = strings.Join(item.Tags, ", ")
	text := gallery.tagSource
	if draft, ok := gallery.tagDrafts[item.Path]; ok {
		text = draft
	}
	if oldPath != item.Path || text != editor {
		setText(gallery.tags, text)
	}
}

func galleryDetails(followScreen bool) {
	h := gallery.window
	if h == 0 {
		return
	}
	t, ok := selectedTile()
	button := func(id uintptr, text string) {
		ctrl, _, _ := user.NewProc("GetDlgItem").Call(h, id)
		setText(ctrl, text)
	}
	if followScreen && ok && t.screen >= 0 {
		send(gallery.target, 0x14e, uintptr(t.screen), 0)
	}
	idx := selected(gallery.target)
	lock := "锁定此屏"
	if wall != nil && wall.locks[idx] != "" {
		lock = "解锁此屏"
	}
	button(gLock, lock)
	if ok {
		item := t.item
		setText(gallery.title, filepath.Base(item.Path))
		description := fmt.Sprintf(tr("%d × %d   ·   %.2f MB   ·   添加 %s   ·   播放 %d 次   ·   %s"), item.Width, item.Height, float64(item.Size)/(1<<20), galleryDisplayDate(item.Added), item.Plays, galleryCategory(item))
		if item.Predicted != "" {
			description += tr("   ·   预测标签 ") + item.Predicted
		}
		if len(item.AutoTags) > 0 {
			description += "   ·   AI " + strings.Join(item.AutoTags, "、")
		}
		if item.DuplicateOf != "" {
			description += tr("   ·   重复于 ") + filepath.Base(item.DuplicateOf)
		} else if item.SimilarTo != "" {
			description += tr("   ·   近似 ") + filepath.Base(item.SimilarTo)
		}
		if len(t.group) > 0 {
			description = fmt.Sprintf(tr("历史组共 %d 张，点击“恢复整组”同时恢复各屏壁纸。首图添加于 %s，单图操作仅针对首图。"), len(t.group), galleryDisplayDate(item.Added))
		}
		setText(gallery.desc, description)
		bindGalleryTags(item)
		if len(gallery.view.sel.paths) > 1 {
			button(gFavorite, "收藏所选")
		} else if pathIndex(prefs.Favorites, item.Path) >= 0 {
			button(gFavorite, "取消收藏")
		} else {
			button(gFavorite, "收藏")
		}
		if pathIndex(prefs.Excluded, item.Path) >= 0 {
			button(gExclude, "恢复显示")
		} else {
			button(gExclude, "不再显示")
		}
		if len(t.group) > 0 {
			button(gApply, "恢复整组")
		} else {
			button(gApply, "设为壁纸")
		}
	} else {
		setText(gallery.title, "暂无匹配项")
		setText(gallery.desc, "可更换筛选条件或等待图库索引完成。")
		bindGalleryTags(CatalogItem{})
	}
	if v := gallery.view; v != nil && v.inDesk() {
		v.workSelection()
	}
	user.NewProc("InvalidateRect").Call(h, 0, 0)
}

func openGallery() error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if gallery.window != 0 {
		displayForm(gallery.window)
		return nil
	}
	if !gallery.registered {
		if err := register(galleryClass, galleryProc, whiteBrush); err != nil {
			return err
		}
		gallery.registered = true
	}
	w, ht := int32(galleryWidth), int32(galleryHeight)
	if t, ok := popupLocation(); ok {
		work := t.work
		w = max(w, min(1280, work.Right-work.Left-96))
		ht = max(ht, min(810, work.Bottom-work.Top-96))
	}
	h, err := centered(galleryClass, "拾景 · 我的图库", w, ht, 0x02cf0000)
	if err != nil {
		return err
	}
	token, err := initGraphics()
	if err != nil {
		user.NewProc("DestroyWindow").Call(h)
		return err
	}
	gallery.token = token
	setupGallery(h)
	gallery.view.resume()
	displayForm(h)
	return nil
}

func galleryAction(id uintptr) error {
	if privateMode() {
		return nil
	}
	switch id {
	case gDeskAdd:
		id = gImport
	case gDeskBasket:
		id = gAddBasket
	case gDeskStar:
		id = gFavorite
	}
	if id == gDeskExtras {
		return gallery.view.workExtras()
	}
	if id >= gPrev95 && id <= gPin95 && gallery.view != nil {
		return gallery.view.browserAction95(id)
	}
	t, ok := selectedTile()
	index := selected(gallery.target)
	switch id {
	case gSide85:
		gallery.view.fold(!gallery.view.folded)
		return nil
	case gBatch85:
		return gallery.view.batchMenu()
	case gManageLibrary:
		return gallery.view.manageLibrary()
	case gWorkBench:
		return gallery.view.workbench()
	case gBasket:
		return basketMenu(gallery.window)
	case gAddBasket:
		return basketAddSelection()
	case gCompare:
		return gallery.view.toggleCompare()
	case gTimeline:
		gallery.view.timeline()
		return nil
	case gTileSize:
		step := 1
		if gallery.view.grid.zoom >= 1 {
			step = -2
		}
		gallery.view.zoom(step)
		return nil
	case gTransferCopy, gTransferMove:
		return galleryTransfer(id == gTransferMove)
	case gRecycle:
		return confirmRecycle(gallery.window, galleryBatch(), nil)
	case gQuickRating:
		return gallery.view.quickRate(gallery.pick)
	case gAlbums:
		return command(idAlbums)
	case gAI:
		return openGalleryAI()
	case gInfo, gBack:
		if gallery.sidebar || ok {
			gallery.view.details(id == gInfo && !gallery.sidebar)
		}
		return nil
	case gZoomOut, gZoomIn, gMode:
		gallery.view.zoom(map[uintptr]int{gZoomOut: -1, gZoomIn: 1}[id])
		return nil
	case gImport:
		if workVisible() {
			return browseFolder()
		}
		showPanel()
		showDeskPage(true)
		return browseFolder()
	case gQuickPicks:
		return galleryQuickViewer()
	case gReset:
		if albumConfirm(gallery.window, tr("重置按时段记录的停留偏好和暂缓推荐？收藏和标签将保留。")) {
			return albumFeedback("", true)
		}
		return nil
	case gHelp:
		help := tr("Ctrl + 滚轮缩放    ·    方向键浏览    ·    Enter 全屏") + "\n" +
			tr("Ctrl 多选   ·   Shift 连选   ·   右键更多") + "\n" +
			tr("F 收藏    ·    W 设为壁纸    ·    I 详情    ·    Ctrl + A 全选") + "\n\n" + tr(galleryHelp)
		if gallery.view.inDesk() {
			photoUI.showInfo(help)
			return nil
		}
		user.NewProc("MessageBoxW").Call(gallery.window, uintptr(unsafe.Pointer(wide(help))), uintptr(unsafe.Pointer(wide(tr("图库筛选说明")))), 0x40)
		return nil
	case gFilter, gOrder, gSearch:
		if gallery.view != nil && gallery.view.browser.restoring {
			return nil
		}
		galleryReload(true)
		return nil
	case gTarget:
		galleryDetails(false)
		return nil
	case gLeft, gRight:
		gallery.view.scrollBar(map[uintptr]uintptr{gLeft: 2, gRight: 3}[id])
		return nil
	case gRefresh:
		rescan()
		galleryReload(false)
		return nil
	case gLock:
		return lockScreen(index)
	case gChange:
		return singleScreen(index, "")
	}
	if !ok {
		return nil
	}
	path := t.item.Path
	switch id {
	case gPhotoStudy:
		return openStudioSequence(path, idPhotoStudio, gallerySequence())
	case gVaultHide:
		paths := []string{path}
		if p := gallery.view.sel.paths; len(p) > 1 && p[path] {
			for _, tile := range gallery.tiles {
				if p[tile.item.Path] && tile.item.Path != path {
					paths = append(paths, tile.item.Path)
				}
			}
		}
		if !albumConfirm(gallery.window, tr("隐藏所选图片？将退出普通图库、推荐和播放历史，原图不变。")) {
			return nil
		}
		return vaultHide(paths)
	case gCopyPath, gCopyFile, gOriginal, gLater, gRelated:
		return galleryExtra(id, t.item)
	case gView:
		return galleryViewer(catFullScreen())
	case gFavorite:
		if paths := gallery.view.sel.paths; len(paths) > 1 {
			next := prefs
			prior := prefs.Favorites
			next.Favorites = galleryFavorites(prefs.Favorites, prefs.Excluded, gallery.tiles, paths)
			if len(next.Favorites) == len(prefs.Favorites) && selected(gallery.filter) == 4 {
				return fmt.Errorf("%s", tr("请先从排除列表恢复此图片。"))
			}
			if err := saveLibraryChange(next); err != nil {
				return err
			}
			for _, p := range next.Favorites {
				if pathIndex(prior, p) < 0 {
					_ = aiPrefer(p, 10)
				}
			}
			gallery.view.sel = gallerySelection{anchor: gallery.pick}
			galleryDetails(false)
			return nil
		}
		return markFavorite(path)
	case gExclude:
		return excludePhoto(path)
	case gLocate:
		return revealPhoto(path)
	case gSafe:
		if err := setSafeImage(path); err != nil {
			return err
		}
		setText(gallery.desc, "已设为安全壁纸。")
	case gTag:
		if path != gallery.tagPath {
			return fmt.Errorf("当前图片已更改，请确认标签后重试。")
		}
		tags := strings.FieldsFunc(editText(gallery.tags), func(r rune) bool { return strings.ContainsRune("，,、;；", r) })
		if err := catalogTags(path, tags); err != nil {
			return err
		}
		delete(gallery.tagDrafts, path)
		gallery.tagPath = ""
		galleryReload(false)
	case gApply:
		if len(t.group) > 0 {
			return restoreSet(t.group)
		}
		return singleScreen(index, path)
	}
	return nil
}

func drawThumb(canvas uintptr, path string, r rect) {
	if path == "" {
		return
	}
	b, err := renderOpen(path, true)
	if err != nil {
		return
	}
	defer b.close()
	img := b.h
	var w, h uint32
	gdip.NewProc("GdipGetImageWidth").Call(img, uintptr(unsafe.Pointer(&w)))
	gdip.NewProc("GdipGetImageHeight").Call(img, uintptr(unsafe.Pointer(&h)))
	x, y, dw, dh := fit(r.Right-r.Left, r.Bottom-r.Top, int32(w), int32(h))
	gdip.NewProc("GdipDrawImageRectI").Call(canvas, img, uintptr(r.Left+x), uintptr(r.Top+y), uintptr(dw), uintptr(dh))
}

func galleryMenu(h uintptr) error {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return nil
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	t, ok := selectedTile()
	if !ok {
		return nil
	}
	for i := 0; i < screenCount(); i++ {
		menuItem(menu, uintptr(1000+i), fmt.Sprintf(tr("设置到屏幕 %d"), i+1), 0)
	}
	menuItem(menu, gAddBasket, iqText("加入临时篮    B", "Add to basket    B"), 0)
	menuItem(menu, gPin95, iqText("加入跨页对比    Ctrl + D", "Pin for comparison    Ctrl + D"), 0)
	menuItem(menu, gQuickRating, "快速评分", 0)
	menuItem(menu, gView, "全屏查看", 0)
	menuItem(menu, gPhotoStudy, tr("摄影解析  P"), 0)
	menuItem(menu, gFavorite, "切换收藏", 0)
	menuItem(menu, gLocate, "打开图片位置", 0)
	menuItem(menu, gInfo, "图片详情与推荐原因", 0)
	menuItem(menu, gOriginal, "打开原图", 0)
	menuItem(menu, gCopyPath, "复制路径", 0)
	menuItem(menu, gCopyFile, "复制文件", 0)
	menuItem(menu, gTransferCopy, tr("复制到文件夹…"), 0)
	menuItem(menu, gTransferMove, tr("移动到文件夹…"), 0)
	menuItem(menu, gAlbums, "加入相册…", 0)
	menuItem(menu, gVaultHide, "加入私密相册…", 0)
	menuItem(menu, gRelated, "查看相似图片", 0)
	menuItem(menu, gLater, "暂停推荐 7 天 / 恢复", 0)
	menuItem(menu, gExclude, "不再显示 / 恢复", 0)
	menuItem(menu, gReset, "重置推荐学习记录…", 0)
	menuItem(menu, gRecycle, "移到拾景回收站…", 0)
	pos, _ := cursorPoint()
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pos.X), uintptr(pos.Y), 0, h, 0)
	if h != gallery.window || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	if id >= 1000 && id < 1000+uintptr(screenCount()) {
		return singleScreen(int(id-1000), t.item.Path)
	}
	if id != 0 {
		return galleryAction(id)
	}
	return nil
}
func galleryProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	var err error
	switch msg {
	case wmPaint:
		paintGallery(h)
	case 0x14:
		return 1
	case 0x2b:
		if photoUI.pages[h] != nil && (w == gDeskExtras || w == gMode || w == gWorkBench || w == gSide85 || w == gTileSize || w == gBatch85 || w == gDeskAdd || w == gDeskBasket || w == gDeskStar) {
			settingAction(*(**drawItem)(unsafe.Pointer(&l)), false, true)
			return 1
		}
		if w >= gPrev95 && w < gPin95 && gallery.view != nil {
			return gallery.view.drawTab95(w, l)
		}
		return drawControl(l)
	case 0x138:
		return formBackground(w)
	case 0x24:
		info := *(**[5]point)(unsafe.Pointer(&l))
		if info != nil {
			info[3] = point{galleryWidth + 16, galleryHeight + 39}
		}
	case 0x87: // WM_GETDLGCODE
		return 0x85
	case wmSize:
		if w != 1 && gallery.window == h && gallery.view != nil {
			gallery.view.resize()
		}
	case 0x201, 0x202, 0x215, 0x204, 0x200, 0x2a3, 0x20a, 0x115, 0x100, wmTimer:
		if gallery.window == h && gallery.view != nil {
			err = gallery.view.event(msg, w, l)
		}
	case wmCommand:
		id, notice := w&0xffff, w>>16
		if id == 2 {
			user.NewProc("DestroyWindow").Call(h)
			return 0
		}
		if gallery.window != 0 && (notice == 0 || notice == 1 || notice == 0x300 && id == gSearch) {
			err = galleryAction(id)
		}
	case wmDestroy:
		closeBoards95()
		if gallery.view != nil && gallery.window == h {
			gallery.view.remember()
		}
		vaultGalleryClosed()
		closePhotoViewer()
		if gallery.view != nil {
			if tips := gallery.view.browserTips.tooltip; tips != 0 {
				user.NewProc("DestroyWindow").Call(tips)
			}
			user.NewProc("KillTimer").Call(h, gThumbTimer)
			close(gallery.view.thumbs.stop)
			gallery.view = nil
		}
		gallery.window = 0
		gallery.sidebar = false
		gallery.tiles = nil
		gallery.targetNames = nil
		gallery.tagPath, gallery.tagSource = "", ""
		gallery.tagDrafts = nil
		lastTileClick = time.Time{}
		if gallery.token != 0 {
			gdip.NewProc("GdiplusShutdown").Call(gallery.token)
			gallery.token = 0
		}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	if err != nil {
		popupText(h, galleryError(err))
	}
	return 0
}

var lastTileClick time.Time
