package desktop

import (
	"fmt"
	"slices"
	"time"
)

// Transient selection owned exclusively by the UI thread, never serialized
// until the user explicitly creates an album. Bound to indexed contents.
var pickBasket []recycleRecord

func clearPickBasket() { pickBasket = nil }

func basketItems(records []recycleRecord) []CatalogItem {
	var items []CatalogItem
	if privateMode() || vaultLocked() {
		return nil
	}
	for _, r := range records {
		if vaultHidden(r.Path) || sensitivePending(r.Digest) || !privacyLocalPath(r.Path) {
			continue
		}
		it := viewerItem(r.Path)
		if now, e := recycleCandidate(it); e == nil && now == r {
			items = append(items, it)
		}
	}
	return items
}
func mergeBasket(b []recycleRecord, incoming []recycleRecord) []recycleRecord {
	indices := map[string]int{}
	for i, r := range b {
		indices[catKey(r.Path)] = i
	}
	for _, r := range incoming {
		k := catKey(r.Path)
		if idx, ok := indices[k]; ok {
			b[idx] = r
		} else {
			indices[k] = len(b)
			b = append(b, r)
		}
	}
	return b
}
func notifyBasket() {
	settingInvalidate(photoUI.controls[workBasket])
	if gallery.window != 0 {
		if selected(gallery.filter) == basketFilter {
			galleryReload(false)
		} else {
			setText(galleryChild(gBasket), fmt.Sprintf(iqText("临时篮 %d ▾", "Basket %d ▾"), len(pickBasket)))
		}
	}
}
func basketAddSelection() error {
	if privateMode() || vaultLocked() {
		return errLocalOnly
	}
	var records []recycleRecord
	for _, it := range galleryBatch() {
		r, e := recycleCandidate(it)
		if e != nil {
			return e
		}
		if vaultHidden(r.Path) || sensitivePending(r.Digest) || !privacyLocalPath(r.Path) {
			return errLocalOnly
		}
		records = append(records, r)
	}
	pickBasket = mergeBasket(pickBasket, records)
	notifyBasket()
	setText(gallery.progress, fmt.Sprintf(iqText("临时篮 · %d 张   Ctrl+B 管理", "Basket · %d   Ctrl+B to manage"), len(pickBasket)))
	return nil
}

func galleryQuickViewer() error {
	if gallery.view == nil || len(gallery.tiles) == 0 {
		return nil
	}
	seq := pageSequence(len(gallery.tiles), gallery.pick, func(i int) string { return gallery.tiles[i].item.Path })
	if len(gallery.view.sel.paths) > 1 {
		seq = viewerSequence{}
		for _, it := range galleryBatch() {
			seq.paths = append(seq.paths, it.Path)
		}
	}
	seq.quick = true
	return seq.open(catFullScreen(), gallery.view.thumbs)
}
func basketMenu(h uintptr) error {
	if privateMode() || vaultLocked() {
		return errLocalOnly
	}
	snapshot := slices.Clone(pickBasket)
	count := len(snapshot)
	id := pickMenu(h, []string{
		iqText("所选图片加入临时篮    B", "Add selection    B"),
		iqText("所选图片移出临时篮", "Remove selection"),
		fmt.Sprintf(iqText("查看临时篮 · %d 张", "View basket · %d"), count), "",
		iqText("加入已有相册…", "Add to existing album…"),
		iqText("保存为新相册…", "Create album…"),
		iqText("保存并轮换…", "Create and rotate…"),
		iqText("复制到文件夹…", "Copy to folder…"),
		iqText("移动到文件夹…", "Move to folder…"),
		iqText("批量评星…", "Set star rating…"),
		iqText("清空临时篮…", "Clear basket…"),
		iqText("批量排除壁纸…", "Exclude from rotation…"),
		iqText("清理失效项…", "Remove stale entries…")})
	if h != gallery.window || !slices.Equal(snapshot, pickBasket) {
		return nil
	}
	switch id {
	case 0:
		return nil
	case 1:
		return basketAddSelection()
	case 2:
		remove := map[string]bool{}
		for _, it := range galleryBatch() {
			remove[catKey(it.Path)] = true
		}
		pickBasket = slices.DeleteFunc(pickBasket, func(r recycleRecord) bool { return remove[catKey(r.Path)] })
		notifyBasket()
		return nil
	case 3:
		gallery.view.scope = galleryScope{}
		setSelection(gallery.filter, basketFilter)
		setSelection(gallery.sort, 0)
		setText(gallery.query, "")
		galleryReload(true)
		return nil
	case 12:
		if count > 0 && albumConfirm(h, fmt.Sprintf(iqText("将临时篮 %d 张照片排除出轮换？原图保留。若含收藏或正在使用的壁纸，将取消整批操作。", "Exclude %d photos from rotation? Files are kept. Favorites and active wallpapers block the batch."), count)) {
			if h != gallery.window || !slices.Equal(snapshot, pickBasket) {
				return changedPhotoError()
			}
			if err := excludeBasket(snapshot); err != nil {
				return err
			}
			setText(gallery.progress, iqText("已排除，原图保留", "Excluded. Files kept."))
		}
		return nil
	case 13:
		if albumConfirm(h, iqText("移除已不在索引、不可用或内容已变的临时篮项目？", "Drop unindexed, unavailable and changed entries from the basket?")) && h == gallery.window && slices.Equal(snapshot, pickBasket) {
			pickBasket = slices.DeleteFunc(pickBasket, func(r recycleRecord) bool { return len(basketItems([]recycleRecord{r})) == 0 || missingPick(r.Path) })
			notifyBasket()
		}
		return nil
	case 11:
		if albumConfirm(h, iqText("清空临时临时篮？原图和收藏保留。", "Clear the basket? Photos and favorites are kept.")) {
			clearPickBasket()
			notifyBasket()
		}
		return nil
	}
	items := basketItems(snapshot)
	if count == 0 || len(items) != count {
		return fmt.Errorf("%s", iqText("临时篮为空或含已更改的图片，请核对。", "Empty basket or changed photos. Check selection."))
	}
	if id == 8 || id == 9 {
		n, err := transferPhotos(h, items, id == 9)
		if h == gallery.window && n > 0 {
			if id == 9 {
				pickBasket = slices.DeleteFunc(pickBasket, func(r recycleRecord) bool { return missingPick(r.Path) })
				notifyBasket()
			}
			setText(gallery.progress, fmt.Sprintf(tr("已处理 %d 张图片"), n))
		}
		return err
	}
	if id == 10 {
		return basketStars(h, snapshot)
	}
	var paths []string
	for _, it := range items {
		paths = append(paths, it.Path)
	}
	name := iqText("临时篮 ", "Basket ") + time.Now().Format("20060102-150405")
	var target string
	if id == 5 {
		b, err := loadAlbums()
		if err != nil {
			return err
		}
		var choices []string
		for _, a := range b.Albums {
			if a.Query == "" {
				choices = append(choices, a.Name)
			}
		}
		if len(choices) == 0 {
			return fmt.Errorf("%s", iqText("请先新建普通相册。", "Create a regular album first."))
		}
		n := pickMenu(h, choices)
		if n == 0 {
			return nil
		}
		target = choices[n-1]
		name = target
	}
	prompt := fmt.Sprintf(iqText("将 %d 张图片加入「%s」？原图不变。", "Add %d photos to “%s”? Files are kept."), count, name)
	if id == 7 {
		prompt += "\n" + iqText("同时切换壁纸轮换来源。", "Also change the rotation source.")
	}
	if !albumConfirm(h, prompt) {
		return nil
	}
	if h != gallery.window || !slices.Equal(snapshot, pickBasket) || len(basketItems(snapshot)) != count {
		return changedPhotoError()
	}
	if target != "" {
		if err := appendBasketAlbum(target, paths); err != nil {
			return err
		}
	} else if err := aiSaveAlbum(name, paths, id == 7); err != nil {
		return err
	}
	setText(gallery.progress, iqText("已保存相册 · ", "Saved album · ")+name)
	return nil
}
func excludeBasket(records []recycleRecord) error {
	if len(records) == 0 || privateMode() || vaultLocked() || len(basketItems(records)) != len(records) {
		return changedPhotoError()
	}
	next := prefs
	next.Excluded = slices.Clone(prefs.Excluded)
	for _, r := range records {
		if err := checkWallpaperAction(r.Path, true); err != nil {
			return err
		}
		if albumProtected(r.Path) {
			return fmt.Errorf("%s", iqText("临时篮中含正在使用或收藏的壁纸，未更改排除列表。", "Basket includes an active or favorite wallpaper. Nothing excluded."))
		}
		if err := checkAlbumFile(r.Path, r.Digest, r.Size); err != nil {
			return err
		}
		next.Excluded = append(next.Excluded, r.Path)
	}
	next.Excluded = uniquePaths(next.Excluded)
	if err := saveLibraryChange(next); err != nil {
		return err
	}
	closePeek()
	hideMiniPreview()
	refreshPanel()
	return nil
}

func appendBasketAlbum(name string, paths []string) error {
	b, err := loadAlbums()
	if err != nil {
		return err
	}
	for i, a := range b.Albums {
		if a.Name != name || a.Query != "" {
			continue
		}
		a.Paths = uniquePaths(append(slices.Clone(a.Paths), paths...))
		if err := b.save(i, a); err != nil {
			return err
		}
		if albumsUI.window != 0 {
			albumsUI.data = b
			refreshAlbumChoices(i)
		}
		if activeAlbum.Name == name {
			activeAlbum = a
			galleryReload(false)
		}
		if playbackAlbum.source.Name == name {
			return albumPlaylistChanged(b.playingAlbum(), false)
		}
		return nil
	}
	return changedPhotoError()
}
