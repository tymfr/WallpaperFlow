package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (u *healthUI) refreshRoots() {
	u.roots = slices.Clone(current.Directories)
	labels := slices.Clone(u.roots)
	first := -1
	for i, path := range u.roots {
		if !privacyLocalPath(path) || vaultHidden(path) {
			labels[i] = tr("不可用目录")
		} else if info, err := os.Stat(path); err != nil || !info.IsDir() {
			labels[i] = tr("失效 · ") + path
		} else {
			continue
		}
		if first < 0 {
			first = i
		}
	}
	setRawChoices(u.root, labels)
	if len(labels) > 0 {
		setSelection(u.root, max(0, first))
	}
}

// Rebinding is metadata-only. Personal safety wallpaper, background jobs,
// screen overrides and the private vault are deliberately not redirected.
func healthReplace(paths []string, from, to string) []string {
	next := slices.Clone(paths)
	for i, p := range paths {
		rel, err := filepath.Rel(from, p)
		if err != nil || !filepath.IsLocal(rel) || vaultHidden(p) {
			continue
		}
		candidate := filepath.Join(to, rel)
		if privacyLocalPath(candidate) && !vaultHidden(candidate) {
			next[i] = candidate
		}
	}
	return uniquePaths(next)
}
func healthRebind(from, to string) error {
	if privateMode() || vaultLocked() || vaultHidden(from) || vaultHidden(to) || !privacyLocalPath(to) {
		return errLocalOnly
	}
	if info, err := os.Stat(to); err != nil || !info.IsDir() {
		return errors.New("新目录不可用。")
	}
	if !slices.Equal(folders, current.Directories) {
		return errors.New("请先保存主窗口中的目录更改。")
	}
	if v := vaultProtected.Load(); v != nil {
		for path := range v.paths {
			if pathUnder(path, []string{from}) {
				return errors.New("此目录含隐藏项目，请先在隐私中心处理。")
			}
		}
	}
	idx := pathIndex(current.Directories, from)
	if idx < 0 || pathIndex(current.Directories, to) >= 0 || strings.EqualFold(from, to) {
		return errors.New("请确认原目录仍已绑定，且新目录尚未绑定。")
	}
	oldBook, err := loadAlbums()
	if err != nil {
		return err
	}
	next := current
	next.Directories = slices.Clone(current.Directories)
	next.Directories[idx] = to
	if err = next.validate(); err != nil {
		return err
	}
	nextPrefs := prefs
	nextPrefs.Favorites = healthReplace(prefs.Favorites, from, to)
	nextPrefs.Excluded = healthReplace(prefs.Excluded, from, to)
	book := oldBook
	book.Albums = slices.Clone(oldBook.Albums)
	for i, a := range book.Albums {
		book.Albums[i].Paths = healthReplace(a.Paths, from, to)
	}
	if err = nextPrefs.save(); err != nil {
		return err
	}
	if err = atomicJSON(dataPath("albums.json"), book); err != nil {
		return errors.Join(err, prefs.save())
	}
	if err = next.save(); err != nil {
		return errors.Join(err, prefs.save(), atomicJSON(dataPath("albums.json"), oldBook))
	}
	current, prefs, folders = next, nextPrefs, slices.Clone(next.Directories)
	if albumsUI.window != 0 {
		albumsUI.data = book
	}
	activeAlbum.Paths = healthReplace(activeAlbum.Paths, from, to)
	setPlaybackAlbum(book.playingAlbum())
	if mainWindow != 0 {
		refillFolders(idx)
	}
	resetGroups()
	rescan()
	return nil
}
func (u *healthUI) rebind() error {
	idx := selected(u.root)
	if u.done != nil || idx < 0 || idx >= len(u.roots) {
		return errors.New("请在扫描结束后选择目录。")
	}
	from := u.roots[idx]
	to, err := chooseFolder(u.h, tr("重新定位已移动的图库目录"))
	if err != nil || to == "" || healthView != u || privateMode() {
		return err
	}
	note := fmt.Sprintf(tr("原目录\n%s\n新目录\n%s\n\n按相对路径更新图库、收藏、排除项和手动相册，不移动文件。请确认新目录内容与原目录一致。"), from, to)
	if !albumConfirm(u.h, note) || healthView != u {
		return nil
	}
	if err = healthRebind(from, to); err != nil {
		return err
	}
	u.refreshRoots()
	u.notice = tr("目录引用已更新。请检查独立屏幕、监听目录和安全壁纸设置。")
	u.invalidateReport()
	return nil
}
