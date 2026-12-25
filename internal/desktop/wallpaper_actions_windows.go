package desktop

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

func changedPhotoError() error {
	return errors.New(iqText("图片或屏幕已切换，请重新选择。", "The photo or display changed. Select it again."))
}

// A rendered wallpaper can be a temporary crop. Target the original of the
// selected panel and reject the transition while the old frame is visible.
func homePhotoAction(id uintptr, confirm func(uintptr, string) bool) error {
	if mini.active || desk.settings || flow.hidden || privateMode() || vaultLocked() {
		return nil
	}
	slot := desk.selected
	path, err := selectedPreviewPath(slot)
	if err != nil || path == "" {
		return err
	}
	return manageWallpaper(mainWindow, path, slot, id == idFlowDelete, confirm)
}

func selectedPreviewPath(slot int) (string, error) {
	if mini.active || desk.settings || privateMode() || vaultLocked() {
		return "", nil
	}
	if slot != desk.selected || slot < 0 || slot >= len(displays.screens) {
		return "", changedPhotoError()
	}
	path := flowPath(slot)
	if vaultHidden(path) || viewerPending(path) {
		return "", errLocalOnly
	}
	for i := range flowPanels() {
		if flowPanelIndex(i) != slot {
			continue
		}
		c := &desk.previews[i]
		if path == "" || c.file != wallpaperImage(slot) || len(c.pixels) == 0 || len(c.old) > 0 {
			return "", errors.New(iqText("请等待选中屏幕的预览加载完成。", "Wait for the selected preview to finish loading."))
		}
		return path, nil
	}
	return "", changedPhotoError()
}

// slot == -1 is the viewer: browsing may have moved beyond the current desktop.
func manageWallpaper(h uintptr, path string, slot int, remove bool, confirm func(uintptr, string) bool) error {
	return manageWallpaperFor(h, path, slot, remove, confirm, 0)
}

func screenTarget(id uintptr) (int, string) {
	if (id != deleteLeftID && id != deleteRightID) || mirrorMode() || len(displays.screens) < 2 || wall == nil || !displays.detectAt.IsZero() {
		return -1, ""
	}
	slot := 0
	for i, m := range displays.screens {
		x := displays.screens[slot].bounds.Left
		if id == deleteLeftID && m.bounds.Left < x || id == deleteRightID && m.bounds.Left > x {
			slot = i
		}
	}
	path := playlistPhoto(slot)
	if path == "" || systemPhoto(slot) != "" {
		return -1, ""
	}
	for i, m := range displays.screens {
		if i != slot && (m.bounds.Left == displays.screens[slot].bounds.Left || strings.EqualFold(path, flowPath(i))) {
			return -1, ""
		}
	}
	return slot, path
}

func recycleScreen(id uintptr) error {
	slot, path := screenTarget(id)
	if slot < 0 {
		return changedPhotoError()
	}
	return manageWallpaperFor(mainWindow, path, slot, true, nil, id)
}

func manageWallpaperFor(h uintptr, path string, slot int, remove bool, confirm func(uintptr, string) bool, hotkey uintptr) error {
	valid := func() bool {
		if privateMode() || vaultLocked() || displays.busy || path == "" || vaultHidden(path) || !privacyLocalPath(path) {
			return false
		}
		if hotkey != 0 {
			i, p := screenTarget(hotkey)
			return remove && i >= 0 && slot == i && path == p
		}
		if slot >= 0 {
			return h == mainWindow && slot == desk.selected && path == flowPath(slot) && !mini.active && !desk.settings
		}
		return h != 0 && h == catViewer.window && path == catViewer.rating.path && catViewer.sequence.review == nil && catViewer.comparison == nil
	}
	if !valid() {
		return changedPhotoError()
	}
	if slot < 0 {
		catViewer.deck.stop(h)
		if catViewer.loading != nil || catViewer.image == 0 {
			return errors.New(tr("正在载入原图…"))
		}
		if !mayLeaveViewer(h, true) || !valid() {
			return nil
		}
	}
	if err := checkWallpaperAction(path, remove); err != nil {
		return err
	}
	if !remove {
		if pathIndex(prefs.Excluded, path) >= 0 {
			return errors.New(iqText("已排除，可在「图库 → 已排除」恢复。", "Already excluded. Restore in Library → Excluded."))
		}
		if pathIndex(prefs.Favorites, path) >= 0 && !confirm(h, iqText("排除这张照片会同时取消收藏。保留原图并继续吗？", "Exclude this photo and remove it from Favorites? The file will be kept.")+"\n\n"+path) {
			return nil
		}
		if !valid() || pathIndex(prefs.Excluded, path) >= 0 {
			return changedPhotoError()
		}
		if err := checkWallpaperAction(path, false); err != nil {
			return err
		}
		if err := excludePhoto(path); err != nil {
			return err
		}
		status = iqText("已排除，原图保留。可在「图库 → 已排除」恢复。", "Excluded. File kept. Restore in Library → Excluded.")
		refreshPanel()
		return nil
	}
	item := viewerItem(path)
	record, err := recycleCandidate(item)
	if err != nil {
		return err
	}
	if slot < 0 && catViewer.rating.ready && catViewer.rating.source.Digest != "" && catViewer.rating.source.Digest != record.Digest {
		return changedPhotoError()
	}
	if err = validateAlbumPath(path, activeDirs()); err != nil {
		return err
	}
	prompt := iqText("将这张图片移到拾景回收站？", "Move this photo to the WallpaperFlow recycle bin?")
	if slot >= 0 {
		prompt += fmt.Sprintf(iqText("\n显示器 %d", "\nDisplay %d"), slot+1)
	}
	prompt += "\n\n" + path + "\n\n" + iqText("正在使用时会先更换壁纸。可在「图库 → 拾景回收站」恢复。", "If in use, the wallpaper will be replaced first. Restore from Library → Recycle bin.")
	if hotkey == 0 && !confirm(h, prompt) {
		return nil
	}
	// Modal dialogs pump messages, including timers, navigation and privacy locks.
	if !valid() {
		return changedPhotoError()
	}
	if err = checkWallpaperAction(path, true); err != nil {
		return err
	}
	if now, e := recycleCandidate(item); e != nil || now != record {
		return changedPhotoError()
	}
	if err = checkAlbumFile(path, record.Digest, record.Size); err != nil {
		return err
	}
	book, err := readRecycle()
	if err != nil {
		return err
	}
	if slot < 0 {
		// GDI+ holds an open file handle. Release it only after confirmation.
		detachViewerOriginal()
	}
	verifySlot := -1
	if hotkey != 0 && services {
		verifySlot = slot
	}
	err = recycleWallpaper(&book, record, verifySlot)
	if slot < 0 && catViewer.window == h && catViewer.rating.path == path {
		if err != nil {
			return errors.Join(err, startViewerLoad(path, item, nil))
		}
		aiViewed.path = ""
		if catViewer.sequence.quick && len(book.Records) > 0 {
			advanceRecycledPick(h, book.Records[len(book.Records)-1])
		} else {
			closePhotoViewer()
		}
	}
	if err == nil {
		status = iqText("已移入拾景回收站。可在「图库 → 拾景回收站」恢复。", "Moved to the recycle bin. Restore from Library → Recycle bin.")
		refreshPanel()
	}
	return err
}

func checkWallpaperAction(path string, remove bool) error {
	for i := range displays.screens {
		if strings.EqualFold(path, systemPhoto(i)) {
			return errors.New(iqText("这是由 Windows 设置的壁纸。请先在拾景中切换壁纸。", "Change the wallpaper set by Windows before managing this file."))
		}
	}
	if strings.EqualFold(path, prefs.SafeImage) || strings.EqualFold(path, systemSafetyImage()) {
		return errors.New(iqText("这是安全壁纸，请先更换安全壁纸。", "Change the safety wallpaper first."))
	}
	if remove && pathIndex(prefs.Favorites, path) >= 0 {
		return errors.New(iqText("这是收藏图片，请先取消收藏。", "Remove this photo from Favorites first."))
	}
	for _, p := range allLists() {
		for _, v := range p.locks {
			if strings.EqualFold(v, path) {
				return errors.New(iqText("这张壁纸已锁定，请先解锁。", "Unlock the wallpaper first."))
			}
		}
		if remove && p != wall && pathIndex(p.shown, path) >= 0 {
			return errors.New(iqText("其他虚拟桌面仍在使用此图，请先切换该桌面的壁纸。", "Another virtual desktop is using this wallpaper. Change it first."))
		}
	}
	return nil
}

// Pick a replacement using the normal album, monitor and rotation rules.
// Work on separate slices, so cancellation or a failed apply cannot consume a turn.
func replacementSet(p *playlist, path string) (photoSet, error) {
	trial := *p
	trial.queue = slices.Clone(p.queue)
	trial.clearPending()
	omit := func(v string) bool { return strings.EqualFold(v, path) }
	trial.queue = slices.DeleteFunc(trial.queue, omit)
	trial.seed = slices.DeleteFunc(slices.Clone(p.seed), omit)
	trial.deck = nil
	trial.rounds = rotationRounds{}
	for i, r := range p.rounds {
		trial.rounds[i] = maps.Clone(r)
	}
	keep := map[int]string{}
	for i, v := range p.shown {
		if !omit(v) {
			keep[i] = v
		}
	}
	trial.queue = availablePaths(trial.queue)
	if len(trial.queue) == 0 {
		files, err := trial.refill()
		if err != nil {
			return nil, err
		}
		trial.queue = slices.DeleteFunc(availablePaths(files), omit)
	}
	if len(trial.queue) == 0 {
		return nil, errors.New(iqText("没有可替换的壁纸，请先添加图片。", "Add another wallpaper first."))
	}
	set, err := trial.selectSet(len(p.shown), keep)
	if err != nil {
		return nil, err
	}
	if pathIndex(set, path) >= 0 || !validSet(set, len(p.shown)) {
		return nil, errors.New(iqText("没有可替换的壁纸，请先添加图片。", "Add another wallpaper first."))
	}
	return set, nil
}

func verifyDesktopPhoto(slot int, previous string) error {
	if slot < 0 || slot >= len(displays.screens) {
		return changedPhotoError()
	}
	expected := renderedWallpaper(slot)
	if expected == "" || strings.EqualFold(previous, expected) {
		return changedPhotoError()
	}
	d, err := connectWallpaper()
	if err != nil {
		return err
	}
	defer d.close()
	actual, err := d.get(displays.screens[slot].id)
	if err != nil || !strings.EqualFold(actual, expected) {
		return errors.New(iqText("Windows 壁纸与拾景不同步，已停止回收。", "Windows wallpaper is out of sync. Recycling stopped."))
	}
	return nil
}

func recycleWallpaper(book *recycleBook, r recycleRecord, verifySlot int) error {
	previous := ""
	if verifySlot >= 0 {
		if playlistPhoto(verifySlot) != r.Path {
			return changedPhotoError()
		}
		previous = renderedWallpaper(verifySlot)
	}
	var old photoSet
	if wall != nil && pathIndex(wall.shown, r.Path) >= 0 {
		set, err := replacementSet(wall, r.Path)
		if err != nil {
			return err
		}
		if verifySlot >= 0 {
			if err = verifyDesktopPhoto(verifySlot, ""); err != nil {
				return err
			}
		}
		if err = applyCurrentGroup(set); err != nil {
			return err
		}
		old = wall.shown
		wall.shown, wall.last = set, set[0]
	}
	var err error
	if verifySlot >= 0 {
		err = verifyDesktopPhoto(verifySlot, previous)
	}
	if err == nil {
		if albumProtected(r.Path) || privateMode() || vaultLocked() {
			err = changedPhotoError()
		} else {
			err = book.move(r.Path, r.Digest, r.Size, activeDirs())
		}
	}
	if err != nil {
		if old != nil && !privateMode() && !vaultLocked() {
			if rollback := applyCurrentGroup(old); rollback != nil {
				updateWallpaperStatus()
				checkpoint()
				return errors.Join(err, rollback)
			}
			wall.shown, wall.last = old, old[0]
		}
		return err
	}
	closePeek()
	hideMiniPreview()
	for _, p := range allLists() {
		contains := func(set photoSet) bool { return pathIndex(set, r.Path) >= 0 }
		match := func(v string) bool { return strings.EqualFold(v, r.Path) }
		p.trimPending(contains)
		p.queue = slices.DeleteFunc(p.queue, match)
		p.seed = slices.DeleteFunc(p.seed, match)
		p.history = slices.DeleteFunc(p.history, contains)
		p.forward = slices.DeleteFunc(p.forward, contains)
		p.deck = nil
	}
	if old != nil {
		afterChange(old)
		updateWallpaperStatus()
	}
	updateNavigation()
	checkpoint()
	rescan()
	refreshRecycleViews()
	return nil
}
func rateSelectedPreview(pick func(uintptr) uintptr) error {
	slot := desk.selected
	path, err := selectedPreviewPath(slot)
	if err != nil || path == "" {
		return err
	}
	device := displays.screens[slot].id
	return ratePhotoMenu(mainWindow, path, func() bool {
		now, err := selectedPreviewPath(slot)
		return err == nil && now == path && displays.screens[slot].id == device
	}, pick, nil)
}
