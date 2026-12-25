package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"
)

const (
	idQuickSearch = 12960 + iota
	qsInput
	qsResults
	qsTimer
	qsPhrase
	qsVisual
	qsClass = "WallpaperFlowQuickSearch"
)

type quickItem struct {
	kind, name, detail, path string
	action                   uintptr
}
type quickUI struct {
	fromGallery            *galleryView
	cache                  quickIndex
	albums                 []quickItem
	h, input, list, status uintptr
	items                  []quickItem
	found                  <-chan []quickItem
	cancel                 context.CancelFunc
}

var quick *quickUI
var quickRegistered bool

func quickMatch(text string, words []string) bool {
	text = strings.ToLower(text)
	for _, part := range words {
		if !strings.Contains(text, strings.ToLower(part)) {
			return false
		}
	}
	return true
}

// Deep links to workbench tabs remain searchable without duplicating
// the entire workbench navigation in the main menu.
var studioLinks = []navItem{{idJourney110, "随身摄影档案"}, {idPhotoMentor, "拍摄"}, {hub18, "项目交付"}, {idPhoto85, "双图点评"}, {idStudy95, "摄影研究室"}, {psInspire, "灵感"}, {psGrowth, "我的"}}

var searchLinks = []navItem{{idAskLibrary, "用一句话找图"}, {idNavSearch, "智能搜索"}}
var tastePractice = []navItem{{idTrain85, "两张对比"}, {tpPortrait, "人像专训"}, {idPersonalLab, "行为学习"}, {tpLab, "样本与评测"}}
var tasteReports = []navItem{{idTaste5, "审美档案"}, {idTaste105, "偏好与推荐依据"}, {idSalonTaste, "审美画像"}, {idTasteReport, "审美报告"}, {tpDNA, "审美 DNA"}}
var batchLinks = []navItem{{idPickRules6, "甄选规则"}, {idPickReview6, "甄选审核台"}}
var toolGroups = []struct {
	name  string
	items []navItem
}{
	{"图库管理", galleryCollections}, {"图库管理", galleryCleanup}, {"设置中心", settingsLinks}, {"显示器设置", displayLinks}, {"摄影工作台", shotTools}, {"摄影工作台", studioLinks}, {"全局搜索", searchLinks}, {"个人审美", []navItem{{tpMine, "我的评分"}, {idScoreBrowser, "AI 评分浏览器"}, {idForYou, "猜你喜欢"}, {idNavTaste, "推荐权重"}}}, {"个人审美", tastePractice}, {"个人审美", tasteReports}, {"批量甄选", batchLinks},
	{"智能分析", []navItem{{idVisionHub, "模型管理"}, {idAssistant95, "本地影像助理"}, {idModel6, "审美模型"}}},
}

func quickActions(words []string) []quickItem {
	var rows []quickItem
	seen := map[uintptr]bool{}
	for _, i := range homeGroups {
		for _, section := range navigation[i] {
			for _, a := range section.items {
				if seen[a.id] || a.id == 0 {
					continue
				}
				seen[a.id] = true
				if a.id == idQuickSearch || !quickMatch(a.label+" "+tr(a.label)+" "+actionAliases(a.id), words) {
					continue
				}
				rows = append(rows, quickItem{kind: "功能", name: tr(a.label), action: a.id})
			}
		}
	}
	for _, group := range toolGroups {
		for _, a := range group.items {
			if !seen[a.id] && quickMatch(a.label+" "+tr(a.label)+" "+actionAliases(a.id), words) {
				rows = append(rows, quickItem{kind: "功能", name: tr(group.name) + " · " + tr(a.label), action: a.id})
			}
		}
	}
	return rows
}

// Snapshot keys, then hold the index read lock for short batches only.
// Search never decodes photos or opens a network or model session.
func quickPhotos(ctx context.Context, c *localCatalog, words []string) []quickItem {
	if c == nil || len(words) == 0 {
		return nil
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	var rows []quickItem
	for len(keys) > 0 && len(rows) < 100 {
		if ctx.Err() != nil {
			return nil
		}
		n := min(128, len(keys))
		c.mu.RLock()
		for _, key := range keys[:n] {
			r := c.rows[key]
			if r == nil || r.Broken || vaultHidden(r.Path) || sensitivePending(r.Digest) {
				continue
			}
			name := filepath.Base(r.Path)
			tags := strings.Join(r.Tags, " ") + " " + strings.Join(r.AutoTags, " ")
			parent := filepath.Base(filepath.Dir(r.Path))
			if !quickMatch(name+" "+parent+" "+tags+" "+r.Category, words) {
				continue
			}
			rows = append(rows, quickItem{kind: "图片", name: name, detail: parent + "    " + strings.TrimSpace(tags), path: r.Path})
			if len(rows) == 100 {
				break
			}
		}
		c.mu.RUnlock()
		keys = keys[n:]
	}
	return rows
}

func quickSearchMessage(m message) bool {
	if m.ID != 0x100 {
		return false
	}
	if m.WParam == 'K' && keyPressed(17) && !keyPressed(18) {
		if m.LParam&(1<<30) == 0 {
			fromGallery := gallery.window != 0 && belongs(gallery.window, m.Window)
			describeError(openQuickSearch())
			if quick != nil && !belongs(quick.h, m.Window) {
				quick.fromGallery = nil
				if fromGallery {
					quick.fromGallery = gallery.view
				}
			}
		}
		return true
	}
	if quick == nil || !belongs(quick.h, m.Window) {
		return false
	}
	u := quick
	switch m.WParam {
	case 27:
		closeQuickSearch()
	case 13:
		id, _, _ := user.NewProc("GetDlgCtrlID").Call(m.Window)
		if id == qsPhrase || id == qsVisual {
			u.routeSearch(id)
		} else {
			u.accept()
		}
	case 38, 40:
		if len(u.items) > 0 {
			i := int(send(u.list, 0x188, 0, 0))
			if m.WParam == 38 {
				i--
			} else {
				i++
			}
			send(u.list, 0x186, uintptr(max(0, min(len(u.items)-1, i))), 0)
		}
	default:
		return false
	}
	return true
}
func openQuickSearch() error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if quick == nil {
		if !quickRegistered {
			if e := register(qsClass, quickProc, whiteBrush); e != nil {
				return e
			}
			quickRegistered = true
		}
		ex := uintptr(0x80)
		if catViewer.window != 0 {
			ex |= 8
		}
		h, e := createCentered(ex, qsClass, tr("拾景 · 全局搜索"), 634, 458, 0x02c80000, 0)
		if e != nil {
			return e
		}
		setupQuickSearch(h)
	}
	displayForm(quick.h)
	user.NewProc("SetFocus").Call(quick.input)
	send(quick.input, 0xb1, 0, ^uintptr(0))
	return nil
}
func setupQuickSearch(h uintptr) {
	u := &quickUI{h: h}
	quick = u
	setWindowIcons(h)
	albumText(h, "搜索图片、相册和功能", 22, 13, 286, true)
	formControl(h, "BUTTON", iqText("一句话找图", "By description"), 0x10000, 316, 7, 148, 34, qsPhrase)
	formControl(h, "BUTTON", iqText("智能搜索", "AI search"), 0x10000, 472, 7, 140, 34, qsVisual)
	u.input = formControl(h, "EDIT", "", 0x810080, 22, 48, 590, 34, qsInput)
	send(u.input, 0xc5, 120, 0)
	u.list = formControl(h, "LISTBOX", "", 0xa10151, 22, 98, 590, 304, qsResults)
	send(u.list, 0x1a0, 0, 43)
	u.status = albumText(h, "", 22, 414, 590, false)
	if book, e := loadAlbums(); e == nil && vaultGalleryAllowed() {
		for _, a := range book.Albums {
			u.albums = append(u.albums, quickItem{kind: "相册", name: a.Name, detail: a.Query})
		}
	}
	u.find()
}
func closeQuickSearch() {
	if quick != nil {
		user.NewProc("DestroyWindow").Call(quick.h)
	}
}
func (u *quickUI) stop() {
	if u.cancel != nil {
		u.cancel()
		u.cancel = nil
	}
	u.found = nil
	user.NewProc("KillTimer").Call(u.h, qsTimer)
}
func (u *quickUI) find() {
	u.stop()
	words := strings.Fields(strings.ToLower(editText(u.input)))
	rows := quickActions(words)
	for _, a := range u.albums {
		if quickMatch(a.name, words) {
			rows = append(rows, a)
		}
	}
	u.show(rows)
	if len(words) == 0 {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan []quickItem, 1)
	u.cancel, u.found = cancel, ch
	c := catalogLive.Load()
	if !vaultGalleryAllowed() {
		u.stop()
		return
	}
	go func() { ch <- u.cache.find(ctx, c, words) }()
	user.NewProc("SetTimer").Call(u.h, qsTimer, 40, 0)
}
func (u *quickUI) show(rows []quickItem) {
	u.items = rows
	send(u.list, 0xb, 0, 0)
	send(u.list, 0x184, 0, 0)
	for _, row := range rows {
		send(u.list, 0x180, 0, uintptr(unsafe.Pointer(wide(row.name))))
	}
	if len(rows) > 0 {
		send(u.list, 0x186, 0, 0)
	}
	send(u.list, 0xb, 1, 0)
	user.NewProc("InvalidateRect").Call(u.list, 0, 1)
	setText(u.status, fmt.Sprintf(tr("%d 项    ·    最多列出 100 张图片    ·    ↑ ↓ 选择    Enter 打开    Esc 返回"), len(rows)))
}
func (u *quickUI) accept() {
	i := int(send(u.list, 0x188, 0, 0))
	if i < 0 || i >= len(u.items) || privateMode() || vaultLocked() {
		return
	}
	row := u.items[i]
	var paths []string
	for _, r := range u.items {
		if r.path != "" {
			paths = append(paths, r.path)
		}
	}
	closeQuickSearch()
	if row.path != "" {
		if !vaultGalleryAllowed() {
			return
		}
		if _, ok := catalogLookup(row.path); !ok || vaultHidden(row.path) {
			return
		}
		describeError(photoSequence(paths, slices.Index(paths, row.path)).open(catFullScreen(), nil))
		return
	}
	if row.action == idPhotoStudio || slices.ContainsFunc(shotTools, func(t navItem) bool { return t.id == row.action }) {
		if h := catViewer.window; h != 0 {
			describeError(viewerStudy(h, row.action))
			return
		}
		if u.fromGallery != nil {
			if gallery.view == u.fromGallery && vaultGalleryAllowed() {
				if tile, ok := selectedTile(); ok && tile.item.Path != "" {
					describeError(openStudioSequence(tile.item.Path, row.action, gallerySequence()))
					return
				}
			}
			describeError(errLocalOnly)
			return
		}
	}
	if h := catViewer.window; h != 0 {
		if !mayExitViewer(h) {
			return
		}
		closePhotoViewer()
	}
	if row.action != 0 {
		if row.action == idOverview || row.action == idLayout {
			showPanel()
		}
		describeError(command(row.action))
	} else if b, e := loadAlbums(); e == nil {
		for _, a := range b.Albums {
			if a.Name == row.name {
				describeError(showAlbum(a))
				return
			}
		}
	}
}
func (u *quickUI) routeSearch(id uintptr) {
	if privateMode() || vaultLocked() {
		return
	}
	if id == qsVisual && studio != nil && (studio.editing || studio.ratingDirty) {
		setText(u.status, iqText("请先在智能分析保存当前编辑，再搜索。", "Save the current AI workspace edit before searching."))
		return
	}
	query := strings.TrimSpace(editText(u.input))
	if h := catViewer.window; h != 0 {
		if !mayExitViewer(h) {
			return
		}
		closePhotoViewer()
	}
	if quick != u || privateMode() || vaultLocked() {
		return
	}
	closeQuickSearch()
	if id == qsPhrase {
		describeError(openPhraseSearch(query))
		return
	}
	if err := command(idNavSearch); err != nil {
		describeError(err)
		return
	}
	if query != "" && studio != nil && studio.tab == adSearch && !studio.editing && !studio.ratingDirty && vaultGalleryAllowed() && !privateMode() {
		setText(studio.controls[adText], query)
		describeError(studio.action(adFind))
	}
}
func quickProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := quick; u != nil && u.h == h {
		switch msg {
		case wmDestroy:
			u.stop()
			quick = nil
			return 0
		case wmCommand:
			switch w & 0xffff {
			case 1:
				u.accept()
			case 2:
				closeQuickSearch()
			case qsPhrase, qsVisual:
				if w>>16 == 0 {
					u.routeSearch(w & 0xffff)
				}
			case qsResults:
				if w>>16 == 2 {
					u.accept()
				}
			case qsInput:
				if w>>16 == 0x300 && u.list != 0 {
					u.find()
				}
			}
			return 0
		case wmTimer:
			if w == qsTimer {
				if privateMode() || vaultLocked() {
					closeQuickSearch()
					return 0
				}
				select {
				case photos := <-u.found:
					i := send(u.list, 0x188, 0, 0)
					u.stop()
					u.show(append(u.items, photos...))
					if i < uintptr(len(u.items)) {
						send(u.list, 0x186, i, 0)
					}
				default:
				}
				return 0
			}
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d == nil || int(d.Index) >= len(u.items) {
				return 1
			}
			row := u.items[d.Index]
			fill := uintptr(white)
			if d.State&1 != 0 {
				fill = pale
			}
			r := d.Bounds
			box(d.DC, r, fill, fill, 0)
			label(d.DC, rect{r.Left + 9, r.Top, r.Left + 76, r.Bottom}, tr(row.kind), smallFont, teal, 1)
			label(d.DC, rect{r.Left + 85, r.Top, r.Right - 196, r.Bottom}, row.name, font, ink, 0x8000)
			label(d.DC, rect{r.Right - 186, r.Top, r.Right - 12, r.Bottom}, row.detail, smallFont, muted, 2|0x8000)
			return 1
		}
	}
	result, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return result
}
func init() {
	english["全局搜索    Ctrl+K"] = "Quick search    Ctrl+K"
	english["拾景 · 全局搜索"] = "WallpaperFlow · Quick search"
	english["搜索图片、相册和功能"] = "Search photos, albums and actions"
	english["功能"] = "Action"
	english["%d 项    ·    最多列出 100 张图片    ·    ↑ ↓ 选择    Enter 打开    Esc 返回"] = "%d results    ·    Up to 100 photos    ·    ↑ ↓ Select    Enter Open    Esc Back"
}
