package desktop

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"
)

// A menu location is not a new browser tab on each visit. Store path keys,
// never tile indexes, since background indexing may change the order.
type workLocation struct {
	page    galleryPosition
	source  *gallerySource95
	checked map[string]bool
}

func (v *galleryView) rememberWork(id uintptr) {
	if id == 0 || len(v.browser.tabs) == 0 {
		return
	}
	if v.locations == nil {
		v.locations = map[uintptr]workLocation{}
	}
	v.savePage95()
	t := v.browser.current()
	v.locations[id] = workLocation{t.page, t.source, maps.Clone(v.sel.paths)}
}
func (v *galleryView) recallWork(id uintptr) bool {
	loc, ok := v.locations[id]
	if !ok {
		return false
	}
	for i, t := range v.browser.tabs {
		if (id == workFolders || id == workKept || t.workRoute != 0) && t.workRoute != id {
			continue
		}
		if t.source != loc.source || t.page.filter != loc.page.filter || t.page.query != loc.page.query || t.page.scope != loc.page.scope || t.page.album != loc.page.album {
			continue
		}
		v.savePage95()
		v.browser.active = i
		v.browser.current().page = loc.page
		v.restorePage95()
		if len(loc.checked) > 0 {
			for i, tile := range gallery.tiles {
				if loc.checked[tile.item.Path] {
					if v.sel.paths == nil {
						v.sel = gallerySelection{anchor: i, paths: map[string]bool{}}
					}
					v.sel.paths[tile.item.Path] = true
				}
			}
			if v.sel.paths != nil && !v.sel.paths[loc.page.pick] {
				gallery.pick = v.sel.anchor
			}
			galleryDetails(true)
			v.redraw()
		}
		return true
	}
	delete(v.locations, id)
	return false
}
func (u *photoDesk) openGrid(id uintptr) error {
	v := gallery.view
	if v != nil && v.inDesk() {
		u.active = gallery.window
		if u.galleryPage == id {
			return nil
		}
		v.rememberWork(u.galleryPage)
		if v.recallWork(id) {
			u.galleryPage = id
			if id == workFolders {
				u.loadFolders()
			}
			return nil
		}
	}
	first := gallery.window == 0
	if id == workKept || id == workFolders {
		if err := openGallery(); err != nil {
			return err
		}
		v = gallery.view
		if v == nil {
			return noResults95()
		}
		tab := tab95{workRoute: id, page: galleryPosition{filter: 2, folded: first || v.folded, sort: selected(gallery.sort), zoom: v.grid.zoom, list: v.grid.list, waterfall: v.grid.waterfall}}
		if id == workKept {
			refs := galleryRefs95(u.keptPaths)
			if len(refs) == 0 {
				return noResults95()
			}
			tab.page.filter = resultsFilter95
			tab.source = &gallerySource95{iqText("本轮保留", "Kept photos"), refs}
		}
		// Refresh this transient view in place even after many keep/review cycles.
		if i := slices.IndexFunc(v.browser.tabs, func(t tab95) bool { return t.workRoute == id }); i >= 0 {
			v.savePage95()
			v.browser.tabs[i] = tab
			v.browser.active = i
			v.restorePage95()
		} else if err := v.newTab95(tab); err != nil {
			return err
		}
	} else {
		filter := map[uintptr]int{idLibrary: 2, idFavorites: 3, workExcluded: 4, workBasket: basketFilter}[id]
		if err := openLibrarySection(filter); err != nil {
			return err
		}
	}
	if gallery.view != nil {
		if first {
			gallery.view.fold(true)
		}
		if id == workFolders {
			u.loadFolders()
		}
		u.galleryPage = id
	}
	return nil
}
func (u *photoDesk) folderNames() ([]string, int) {
	u.folders = []string{""}
	counts := map[string]bool{}
	for _, it := range catalogItems() {
		if it.Path != "" && !vaultHidden(it.Path) {
			counts[filepath.Dir(it.Path)] = true
		}
	}
	for d := range counts {
		u.folders = append(u.folders, d)
	}
	slices.Sort(u.folders)
	names := slices.Clone(u.folders)
	names[0] = tr("全部文件夹")
	return names, max(0, slices.Index(u.folders, gallery.view.scope.folder))
}
func (u *photoDesk) loadFolders() {
	names, idx := u.folderNames()
	setChoices(u.controls[workFolderList], names)
	setSelection(u.controls[workFolderList], idx)
}

// Reveal a control reached by Tab in a fixed-size editor on small monitors.
func (u *photoDesk) reveal(target uintptr) {
	p := u.pages[u.active]
	if p == nil || target == u.active || !belongs(u.active, target) || u.limit == (point{}) {
		return
	}
	b := windowBounds(target)
	user.NewProc("MapWindowPoints").Call(0, u.view, uintptr(unsafe.Pointer(&b)), 2)
	adjust := func(near, far, size int32) int32 {
		if near < 0 {
			return near - 6
		}
		return max(0, far-size+6)
	}
	x, y := adjust(b.Left, b.Right, u.viewport.X), adjust(b.Top, b.Bottom, u.viewport.Y)
	if x != 0 || y != 0 {
		p.offset.X += x
		p.offset.Y += y
		u.position()
	}
}

func (u *photoDesk) showInfo(text string) {
	if u.info == 0 {
		u.info = formControl(u.view, "EDIT", "", 0x210844, 0, 0, 1, 1, workInfo)
		u.pages[u.info] = &workPage{h: u.info, route: workInfo, min: point{400, 300}, grow: true}
	}
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", "\r\n")
	setText(u.info, "\r\n"+text)
	send(u.info, 0xb1, 0, 0)
	describeError(u.show(workInfo, true))
}
