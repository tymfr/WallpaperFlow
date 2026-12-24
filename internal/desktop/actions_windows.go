package desktop

import (
	"errors"
	"fmt"

	"slices"
	"strings"
	"unsafe"
)

const (
	screenBase = 2000
	safeKeyID  = 0x5030
	screenNext = iota
	screenLock
	screenStar
	screenExclude
	screenLocate
	screenSafe
)

const restoreKeyID = safeKeyID + 1
const lockKeyID = safeKeyID + 2

var safeKeyAvailable, restoreKeyAvailable, lockKeyAvailable bool

func unregisterSafetyKeys() {
	if mainWindow != 0 {
		for _, id := range []uintptr{safeKeyID, restoreKeyID, lockKeyID} {
			user.NewProc("UnregisterHotKey").Call(mainWindow, id)
		}
	}
	safeKeyAvailable, restoreKeyAvailable, lockKeyAvailable = false, false, false
}
func registerSafetyKey() {
	if mainWindow == 0 || current.Hotkeys.Disabled {
		return
	}
	register := func(id uintptr, k shortcut) bool {
		ok, _, _ := user.NewProc("RegisterHotKey").Call(mainWindow, id, uintptr(k.Modifiers)|0x4000, uintptr(k.Key))
		return ok != 0
	}
	k := current.Hotkeys.full()
	safeKeyAvailable = register(safeKeyID, k.Safe)
	restoreKeyAvailable = register(restoreKeyID, k.Restore)
	lockKeyAvailable = register(lockKeyID, k.Lock)
}
func safetyCommand(id uintptr) error {
	switch id {
	case safeKeyID:
		if !privateMode() {
			return toggleSafety()
		}
	case restoreKeyID:
		if prefs.Safety {
			return toggleSafety()
		}
	case lockKeyID:
		if privateMode() {
			return nil
		}
		checkDisplays()
		if mirrorMode() || len(displays.screens) <= 1 {
			return lockScreen(0)
		}
		if pos, ok := cursorPoint(); ok {
			work, found := monitorWork(pos)
			center := point{(work.Left + work.Right) / 2, (work.Top + work.Bottom) / 2}
			for i, m := range displays.screens {
				if m.bounds.contains(pos) || (found && m.bounds.contains(center)) {
					return lockScreen(i)
				}
			}
		}
	}
	return nil
}
func saveLibraryChange(next preferences) error {
	next.FavoriteTimes = favoriteDates(prefs, next.Favorites)
	if next.FavoritesOnly || plan.Favorites {
		files, err := collectPhotos(activeDirs())
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(files, func(v string) bool { return pathIndex(next.Favorites, v) >= 0 && pathIndex(next.Excluded, v) < 0 }) {
			return errors.New("请先收藏至少一张当前目录中的图片，或关闭仅收藏模式。")
		}
	}
	if err := next.save(); err != nil {
		return err
	}
	prefs = next
	if catalogReady {
		catalogFavorites(prefs.Favorites)
	}
	for _, p := range allLists() {
		p.prune()
	}
	checkpoint()
	if gallery.window != 0 {
		galleryReload(false)
	}
	return nil
}

func markFavorite(path string) error {
	if pathIndex(prefs.Excluded, path) >= 0 {
		return errors.New("请先从排除列表恢复此图片。")
	}
	next := prefs
	next.Favorites = togglePath(next.Favorites, path)
	if err := saveLibraryChange(next); err != nil {
		return err
	}
	if pathIndex(next.Favorites, path) >= 0 {
		_ = aiPrefer(path, 10)
		record105(path, 0)
	} else {
		_ = aiPrefer(path, -4)
		record105(path, 1)
	}
	if favorOnly() {
		return replaceInvalid()
	}
	return nil
}
func replaceInvalid() error {
	for _, p := range allLists() {
		if p == wall {
			continue
		}
		if p.replaceFiltered(nil) != nil {
			p.shown = nil
			p.last = ""
			p.locks = nil
		}
	}
	if wall != nil {
		previous := wall.shown
		if err := wall.replaceFiltered(applyCurrentGroup); err != nil {
			return err
		}
		updateWallpaperStatus()
		afterChange(previous)
	}
	updateNavigation()
	checkpoint()
	return nil
}
func excludePhoto(path string) error {
	idx := pathIndex(prefs.Excluded, path)
	next := prefs
	next.Excluded = togglePath(next.Excluded, path)
	if idx < 0 {
		if strings.EqualFold(path, safePath()) {
			return errors.New("这张图片正在用作安全壁纸，请先更换安全壁纸。")
		}
		if i := pathIndex(next.Favorites, path); i >= 0 {
			next.Favorites = togglePath(next.Favorites, path)
		}
		if wall != nil && pathIndex(wall.shown, path) >= 0 {
			files, err := queueFor(activeDirs(), "")
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(files, func(p string) bool { return !strings.EqualFold(p, path) }) {
				return errors.New("这是最后一张可用壁纸，请先添加图片。")
			}
		}
	}
	if err := saveLibraryChange(next); err != nil {
		return err
	}
	closePeek()
	hideMiniPreview()
	if !catViewer.sequence.quick || catViewer.rating.path != path {
		closePhotoViewer()
	}
	if idx < 0 {
		// Excluding a wallpaper is not an aesthetic rating.
		return replaceInvalid()
	}
	for _, p := range allLists() {
		if allowed(path) && pathUnder(path, p.dirs) && !slices.Contains(p.queue, path) {
			p.queue = append(p.queue, path)
		}
	}
	return nil
}

func restoreSet(paths photoSet) error {
	if privateMode() || wall == nil || !validSet(paths, screenCount()) {
		return errors.New("这组图片与当前屏幕或筛选条件不匹配。")
	}
	set := wall.constrain(paths)
	if err := applyCurrentGroup(set); err != nil {
		return err
	}
	old := wall.shown
	wall.record(set)
	afterChange(old)
	updateNavigation()
	updateWallpaperStatus()
	return setRotationTimer()
}

func singleScreen(i int, path string) error {
	if privateMode() || wall == nil {
		return errors.New("请先恢复普通轮换。")
	}
	old := wall.shown
	if err := wall.single(i, path, applyCurrentGroup); err != nil {
		return err
	}
	if path != "" {
		_ = aiPrefer(path, 8)
		record105(path, 2)
	}
	updateNavigation()
	updateWallpaperStatus()
	afterChange(old)
	return setRotationTimer()
}

func lockScreen(i int) error {
	if privateMode() || wall == nil {
		return nil
	}
	if err := wall.lock(i); err != nil {
		return err
	}
	if p := wall.locks[i]; p != "" {
		_ = aiPrefer(p, 5)
		record105(p, 3)
	}
	checkpoint()
	refreshPeek()
	updateWallpaperStatus()
	return nil
}

func setSafeImage(path string) error {
	if path != "" {
		if err := validateSafeImage(path); err != nil {
			return err
		}
		if pathIndex(prefs.Excluded, path) >= 0 {
			return errors.New("请先从排除列表恢复这张图。")
		}
	}
	next := prefs
	next.SafeImage = path
	if err := next.save(); err != nil {
		return err
	}
	prefs = next
	if privateMode() {
		return showSafety()
	}
	return nil
}

func screenCommand(id uintptr) error {
	checkDisplays()
	i := int((id - screenBase) / 10)
	if wall == nil || privateMode() || i >= len(wall.shown) {
		return nil
	}
	path := wall.shown[i]
	switch (id - screenBase) % 10 {
	case screenNext:
		return singleScreen(i, "")
	case screenStar:
		return markFavorite(path)
	case screenLock:
		return lockScreen(i)
	case screenLocate:
		return revealPhoto(path)
	case screenSafe:
		return setSafeImage(path)
	case screenExclude:
		return excludePhoto(path)
	}
	return nil
}

func menuItem(menu, id uintptr, label string, flags uintptr) {
	label = tr(label)
	user.NewProc("AppendMenuW").Call(menu, flags, id, uintptr(unsafe.Pointer(wide(label))))
}
func screenMenus(menu uintptr) {
	if privateMode() || wall == nil {
		return
	}
	for i, path := range wall.shown {
		popup, _, _ := user.NewProc("CreatePopupMenu").Call()
		if popup == 0 {
			continue
		}
		base := uintptr(screenBase + 10*i)
		text := fmt.Sprintf(tr("屏幕 %d"), i+1)
		if mirrorMode() {
			text = tr("全部屏幕")
		}
		lock := "锁定此屏"
		var disabled uintptr
		if wall.locks[i] != "" {
			text += tr("   ·   已锁定")
			lock = "解除锁定"
			disabled = 1
		}
		star := "收藏此图"
		if pathIndex(prefs.Favorites, path) >= 0 {
			star = "取消收藏"
		}
		menuItem(popup, base+screenNext, "只换此屏", disabled)
		menuItem(popup, base+screenLock, lock, 0)
		menuItem(popup, base+screenStar, star, 0)
		menuItem(popup, base+screenLocate, "打开图片位置", 0)
		menuItem(popup, base+screenSafe, "用作安全壁纸", 0)
		menuItem(popup, base+screenExclude, "不再显示", 0)
		menuItem(menu, popup, text, 0x10)
	}
}

func belongs(parent, h uintptr) bool {
	if parent == h {
		return true
	}
	ok, _, _ := user.NewProc("IsChild").Call(parent, h)
	return ok != 0
}
func popupText(h uintptr, text string) {
	user.NewProc("MessageBoxW").Call(h, uintptr(unsafe.Pointer(wide(text))), uintptr(unsafe.Pointer(wide(title))), 0x30)
}
func formControl(owner uintptr, class, text string, flags uintptr, x, y, w, h int32, id uintptr) uintptr {
	child, err := createWindow(0, class, text, wsChild|wsVisible|flags, x, y, w, h, owner, id)
	if err != nil {
		panic(err)
	}
	send(child, 0x30, font, 1)
	return child
}
func formCombo(owner uintptr, x, y, width int32, items []string, id uintptr) uintptr {
	cb := formControl(owner, "COMBOBOX", "", 0x210003, x, y, width, 300, id)
	setChoices(cb, items)
	return cb
}
func setChoices(cb uintptr, items []string) {
	labels := make([]string, len(items))
	for i, item := range items {
		labels[i] = tr(item)
	}
	setRawChoices(cb, labels)
}

// User names and file paths are data, even if they match a translated caption.
func setRawChoices(cb uintptr, items []string) {
	send(cb, 0x14b, 0, 0)
	for _, s := range items {
		user.NewProc("SendMessageW").Call(cb, 0x143, 0, uintptr(unsafe.Pointer(wide(s))))
	}
	send(cb, 0x14e, 0, 0)
}
func selected(cb uintptr) int {
	return max(0, int(int32(send(cb, 0x147, 0, 0))))
}
func formBackground(dc uintptr) uintptr {
	gdi.NewProc("SetTextColor").Call(dc, rgb(ink))
	gdi.NewProc("SetBkColor").Call(dc, rgb(white))
	return whiteBrush
}
