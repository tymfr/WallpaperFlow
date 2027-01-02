package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"
)

const (
	resultsFilter95 = untaggedFilter + 1
	maxTabs95       = 12
	visibleTabs95   = 6
	historyLimit95  = 32
)
const (
	gPrev95 = 18120 + iota
	gNext95
	gNew95
	gClose95
	gTabs95
	gDetach95
	gCompare95
	gTab95
	gPin95 = gTab95 + visibleTabs95
)

// Only stable identifiers survive a change of tab. Never keep a second
// catalog, thumbnail cache or set of batch selections per tab.
type galleryRef95 struct{ path, digest string }
type gallerySource95 struct {
	title string
	refs  []galleryRef95
}

func galleryRefs95(paths []string) []galleryRef95 {
	c := catalogLive.Load()
	if c == nil || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	refs := make([]galleryRef95, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, path := range paths {
		key := catKey(path)
		r := c.rows[key]
		if r == nil || seen[key] || r.Path == "" || r.Broken || r.Digest == "" || vaultHidden(r.Path) || sensitivePending(r.Digest) {
			continue
		}
		refs = append(refs, galleryRef95{r.Path, r.Digest})
		seen[key] = true
	}
	return refs
}

func (s *gallerySource95) items() []CatalogItem {
	c := catalogLive.Load()
	if s == nil || c == nil || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	out := make([]CatalogItem, 0, len(s.refs))
	now := time.Now()
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, ref := range s.refs {
		r := c.rows[catKey(ref.path)]
		if r == nil || r.Broken || r.Digest != ref.digest || vaultHidden(r.Path) || sensitivePending(r.Digest) {
			continue
		}
		item := catItem(r)
		item.Score = albumRank(r, now)
		out = append(out, item)
	}
	return out
}

type tab95 struct {
	workRoute     uintptr // Dedicated folder and selection-result tabs have independent history.
	page          galleryPosition
	source        *gallerySource95
	back, forward []galleryPosition
	typed         time.Time
}
type browser95 struct {
	tabs                 []tab95
	active, first, slots int
	restoring            bool
	pins                 []galleryRef95
	lastAlbum            album
}

func (b *browser95) current() *tab95 { return &b.tabs[b.active] }

func (t *tab95) title() string {
	p := t.page
	name := ""
	switch p.filter {
	case albumFilter:
		name = p.album
	case basketFilter:
		name = iqText("临时篮", "Basket")
	case untaggedFilter:
		name = iqText("尚无标签", "Untagged")
	case resultsFilter95:
		if t.source != nil {
			name = t.source.title
		}
	default:
		if p.filter >= 0 && p.filter < len(galleryFilters) {
			name = tr(galleryFilters[p.filter])
		}
	}
	if name == "" {
		name = iqText("空结果", "Empty results")
	}
	if p.scope.folder != "" {
		name = filepath.Base(p.scope.folder) + " · " + name
	}
	if p.scope.month != 0 {
		name = monthLabel(p.scope.month) + " · " + name
	}
	if strings.TrimSpace(p.query) != "" {
		name = p.query + " · " + name
	}
	return name
}
func pushPage95(stack []galleryPosition, p galleryPosition) []galleryPosition {
	if len(stack) >= historyLimit95 {
		stack = slices.Delete(stack, 0, 1)
	}
	return append(stack, p)
}

func (t *tab95) visit(p galleryPosition, now time.Time) {
	old := t.page
	same := old.filter == p.filter && old.sort == p.sort && old.album == p.album && old.transient == p.transient && old.scope == p.scope
	if same && old.query == p.query {
		return
	}
	if !same || t.typed.IsZero() || now.Sub(t.typed) > 900*time.Millisecond {
		t.back = pushPage95(t.back, old)
	}
	t.typed = time.Time{}
	if same {
		t.typed = now
	}
	t.forward = nil
	t.page = p
}
func (t *tab95) navigate(next bool) bool {
	from, to := &t.back, &t.forward
	if next {
		from, to = to, from
	}
	if len(*from) == 0 {
		return false
	}
	i := len(*from) - 1
	*to = pushPage95(*to, t.page)
	t.page = (*from)[i]
	*from = slices.Delete(*from, i, i+1)
	t.typed = time.Time{}
	return true
}

func (v *galleryView) savePage95() {
	if len(v.browser.tabs) == 0 {
		return
	}
	p := &v.browser.current().page
	p.waterfall, p.list, p.zoom, p.folded = v.grid.waterfall, v.grid.list, v.grid.zoom, v.folded
	p.anchor, p.pick = "", ""
	if i, d := v.grid.anchor(); i >= 0 && i < len(gallery.tiles) {
		p.anchor, p.delta = gallery.tiles[i].item.Path, d
	}
	if t, ok := selectedTile(); ok {
		p.pick = t.item.Path
	}
}

// Query previews and "similar images" have no saved album. Preserve that
// transient definition without overwriting a same-named saved album.
func (b *browser95) transientAlbum95(a album) *album {
	equal := func(other album) bool {
		return a.Name == other.Name && a.Query == other.Query && slices.Equal(a.Paths, other.Paths)
	}
	if len(b.tabs) > 0 {
		if prior := b.current().page.transient; prior != nil && equal(*prior) {
			return prior
		}
		if b.current().page.filter == albumFilter && equal(b.lastAlbum) {
			return nil
		}
	}
	b.lastAlbum = a
	if book, err := loadAlbums(); err != nil || slices.ContainsFunc(book.Albums, equal) {
		return nil
	}
	a.Paths = slices.Clone(a.Paths)
	return &a
}

func (v *galleryView) recordPage95() {
	b := &v.browser
	if b.restoring {
		return
	}
	p := galleryPosition{filter: selected(gallery.filter), sort: selected(gallery.sort), query: editText(gallery.query), scope: v.scope}
	if p.filter == albumFilter {
		p.album = activeAlbum.Name
		p.transient = b.transientAlbum95(activeAlbum)
	}
	if len(b.tabs) == 0 {
		b.tabs = []tab95{{page: p}}
	} else {
		v.savePage95()
		b.current().visit(p, time.Now())
	}
	v.updateTabs95()
}

func (v *galleryView) restorePage95() {
	b := &v.browser
	p := b.current().page
	b.restoring = true
	defer func() { b.restoring = false }()
	if p.filter == albumFilter && p.transient != nil {
		activeAlbum = *p.transient
	} else if p.filter == albumFilter {
		activeAlbum = album{Name: p.album}
		// Never resurrect deleted album entries from browser history.
		if book, err := loadAlbums(); err == nil {
			for _, a := range book.Albums {
				if a.Name == p.album {
					activeAlbum = a
					break
				}
			}
		}
	}
	// The extra filter exists only in tabs that have an explicit source.
	hasResults := send(gallery.filter, 0x146, 0, 0) > resultsFilter95
	if b.current().source != nil && !hasResults {
		label := wide(iqText("本页结果集", "Tab results"))
		user.NewProc("SendMessageW").Call(gallery.filter, 0x143, 0, uintptr(unsafe.Pointer(label)))
	} else if b.current().source == nil && hasResults {
		send(gallery.filter, 0x144, resultsFilter95, 0)
	}
	setSelection(gallery.filter, p.filter)
	setSelection(gallery.sort, p.sort)
	setText(gallery.query, p.query)
	v.scope = p.scope
	v.grid.waterfall, v.grid.list, v.grid.zoom = p.waterfall, p.list, p.zoom
	v.modeLabel()
	setText(galleryChild(gTileSize), tr([]string{"小图", "中图", "大图"}[p.zoom+1]))
	if gallery.sidebar {
		v.details(false)
	}
	if v.folded != p.folded {
		v.fold(p.folded)
	}
	lastTileClick = time.Time{}
	galleryReload(true)
	anchor := 0
	for i := range gallery.tiles {
		path := gallery.tiles[i].item.Path
		if path == p.anchor {
			anchor = i
		}
		if path == p.pick {
			gallery.pick = i
		}
	}
	if p.anchor != "" && anchor < len(v.grid.boxes) {
		v.scrollTo(v.grid.boxes[anchor].Top - p.delta)
	}
	gallery.page = gallery.pick / galleryPageSize
	galleryDetails(true)
	v.updateTabs95()
	user.NewProc("SetFocus").Call(gallery.window)
}

func (v *galleryView) newTab95(t tab95) error {
	b := &v.browser
	if len(b.tabs) >= maxTabs95 {
		return fmt.Errorf("%s", iqText("已打开 12 个标签页，请先关闭一个。", "Close a tab before opening more than 12."))
	}
	v.savePage95()
	b.tabs = append(b.tabs, t)
	b.active = len(b.tabs) - 1
	v.restorePage95()
	return nil
}

func openGalleryPaths95(title string, paths []string) error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	refs := galleryRefs95(paths)
	if len(refs) == 0 {
		return noResults95()
	}
	if err := openGallery(); err != nil {
		return err
	}
	if gallery.view == nil || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	return gallery.view.openResults95(title, refs)
}
func (v *galleryView) openResults95(title string, refs []galleryRef95) error {
	title = strings.Join(strings.Fields(title), " ")
	for i, t := range v.browser.tabs {
		if t.source != nil && t.source.title == title && t.page.filter == resultsFilter95 && t.page.query == "" && t.page.scope == (galleryScope{}) && slices.Equal(t.source.refs, refs) {
			v.switchTab95(i)
			return nil
		}
	}
	return v.newTab95(tab95{page: galleryPosition{filter: resultsFilter95, folded: v.folded}, source: &gallerySource95{title, slices.Clone(refs)}})
}

func clearGallery95() {
	lastGallery = galleryPosition{}
	closeBoards95()
	if v := gallery.view; v != nil {
		v.browser = browser95{}
		v.sel = gallerySelection{}
		v.compare = nil
		v.updateTabs95()
	}
}

func (v *galleryView) setupBrowser95(btn func(uintptr, string, int32, int32, int32) uintptr) {
	for i, text := range []string{iqText("后退   Alt + ←", "Back   Alt + ←"), iqText("前进   Alt + →", "Forward   Alt + →"), iqText("新标签页   Ctrl + T", "New tab   Ctrl + T"), iqText("关闭标签页   Ctrl + W", "Close tab   Ctrl + W"), iqText("所有标签页和快捷键", "Tabs and shortcuts"), iqText("独立窗口", "Pop out"), iqText("跨页对比", "Compare")} {
		btn(gPrev95+uintptr(i), text, 0, 107, 32)
	}
	for i := range visibleTabs95 {
		deskShow(btn(gTab95+uintptr(i), "", 0, 107, 100), false)
	}
}

func (v *galleryView) resizeBrowser95(right int32, move func(uintptr, int32, int32, int32, int32)) {
	x := int32(18)
	add := func(id uintptr, width int32) { move(galleryChild(id), x, 107, width, 34); x += width + 5 }
	add(gPrev95, 32)
	add(gNext95, 32)
	gap := max(100, right-x-18-334)
	v.browser.slots = min(visibleTabs95, max(1, int(gap/108)))
	for i := range v.browser.slots {
		add(gTab95+uintptr(i), gap/int32(v.browser.slots)-5)
	}
	add(gNew95, 32)
	add(gClose95, 32)
	add(gTabs95, 42)
	add(gDetach95, 92)
	add(gCompare95, 116)
	v.updateTabs95()
}
func (v *galleryView) updateTabs95() {
	b := &v.browser
	if gallery.window == 0 || b.slots < 1 {
		return
	}
	b.first = max(0, min(b.active-1, len(b.tabs)-b.slots))
	for i := range visibleTabs95 {
		h := galleryChild(gTab95 + uintptr(i))
		visible := !v.inDesk() && i < b.slots && b.first+i < len(b.tabs)
		if visible {
			tab := &b.tabs[b.first+i]
			name := tab.title()
			if tab.page.filter == 3 && name == tr(galleryFilters[3]) {
				name += fmt.Sprintf(" %d", len(v.favorites))
			}
			if b.first+i == b.active {
				name = "●  " + name
			}
			if editText(h) != name {
				setText(h, name)
			}
		} else if editText(h) != "" {
			setText(h, "")
		}
		deskShow(h, visible)
	}
	if len(b.tabs) == 0 {
		return
	}
	b.prunePins95()
	enable := func(id uintptr, on bool) {
		val := uintptr(0)
		if on {
			val = 1
		}
		user.NewProc("EnableWindow").Call(galleryChild(id), val)
	}
	enable(gPrev95, len(b.current().back) > 0)
	enable(gNext95, len(b.current().forward) > 0)
	enable(gClose95, len(b.tabs) > 1)
	enable(gNew95, len(b.tabs) < maxTabs95)
	setText(galleryChild(gCompare95), fmt.Sprintf(iqText("跨页对比 %d ▾", "Pins %d ▾"), len(b.pins)))
}
func (v *galleryView) drawTab95(id, l uintptr) uintptr {
	d := *(**drawItem)(unsafe.Pointer(&l))
	if d == nil {
		return 0
	}
	b := &v.browser
	active := id >= gTab95 && int(id-gTab95)+b.first == b.active
	fg, fill, edge := uintptr(ink), uintptr(white), uintptr(studioLine)
	typeface := smallFont
	if id < gDetach95 {
		typeface = font
	}
	if active || d.State&1 != 0 {
		fill, edge = flowMix(themeColor(white), themeColor(teal), 38), teal
		typeface = boldFont
	}
	if d.State&4 != 0 {
		fg, fill = muted, bg
	}
	if d.State&0x210 == 0x10 {
		edge = teal
	}
	box(d.DC, d.Bounds, bg, bg, 0)
	box(d.DC, d.Bounds, fill, edge, 10)
	text := editText(d.Window)
	if id >= gPrev95 && id < gDetach95 {
		text = []string{"←", "→", "＋", "×", "⋯"}[id-gPrev95]
	}
	label(d.DC, flowInset(d.Bounds, 4), text, typeface, readable95(fg, fill), 1|0x8000|0x800)
	return 1
}

// Reuse clean library tabs without overwriting a search, saved album or result set.
func openLibrarySection(filter int) error {
	if err := openGallery(); err != nil {
		return err
	}
	v := gallery.view
	if v == nil || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	for i, t := range v.browser.tabs {
		if t.workRoute == 0 && t.source == nil && t.page.filter == filter && t.page.query == "" && t.page.scope == (galleryScope{}) {
			if i == v.browser.active {
				galleryReload(false)
			} else {
				v.switchTab95(i)
			}
			return nil
		}
	}
	return v.newTab95(tab95{page: galleryPosition{filter: filter, folded: v.folded, sort: selected(gallery.sort), zoom: v.grid.zoom, list: v.grid.list, waterfall: v.grid.waterfall}})
}
func (v *galleryView) openAlbumTab(a album) error {
	// Saved albums follow their current definition. Preview tabs own a snapshot.
	book, err := loadAlbums()
	if err != nil {
		return err
	}
	same := func(other album) bool {
		return a.Name == other.Name && a.Query == other.Query && slices.Equal(a.Paths, other.Paths)
	}
	saved := slices.ContainsFunc(book.Albums, same)
	for i, t := range v.browser.tabs {
		p := t.page
		if p.filter != albumFilter || p.album != a.Name || p.query != "" || p.scope != (galleryScope{}) {
			continue
		}
		if (saved && p.transient == nil) || (!saved && p.transient != nil && same(*p.transient)) {
			if v.browser.active == i {
				v.savePage95()
				v.restorePage95()
			} else {
				v.switchTab95(i)
			}
			return nil
		}
	}
	p := galleryPosition{filter: albumFilter, album: a.Name, folded: v.folded, sort: selected(gallery.sort), zoom: v.grid.zoom, list: v.grid.list, waterfall: v.grid.waterfall}
	if !saved {
		a.Paths = slices.Clone(a.Paths)
		p.transient = &a
	}
	return v.newTab95(tab95{page: p})
}
