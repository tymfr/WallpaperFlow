package desktop

import (
	"fmt"
	"slices"
	"time"
)

// Playback selection lives in albums.json beside the album definitions.
// The gallery's currently browsed album is independent from this state.
var playbackAlbum struct {
	source   album
	matches  map[string]bool
	fallback bool
	day      int
}

func (book albumBook) playingAlbum() album {
	if book.Playing != "" {
		for _, a := range book.Albums {
			if a.Name == book.Playing {
				return a
			}
		}
	}
	return album{}
}
func albumPlaybackStart() {
	albumPlaybackStop()
	book, err := loadAlbums()
	if err != nil {
		loadWarning = "相册配置无法读取，暂用全部图片。"
		return
	}
	a := book.playingAlbum()
	if a.Name == "" {
		return
	}
	if _, _, err := galleryQuery(a.Query); err != nil {
		loadWarning = "当前相册筛选条件无效，暂用全部图片。"
		return
	}
	setPlaybackAlbum(a)
}
func albumPlaybackStop() {
	sourceCounts = nil
	playbackAlbum.source = album{}
	playbackAlbum.matches = nil
	playbackAlbum.day = 0
	playbackAlbum.fallback = false
}
func setPlaybackAlbum(a album) {
	albumPlaybackStop()
	if a.Name == "" {
		return
	}
	playbackAlbum.source = a
	playbackAlbum.day = time.Now().YearDay()
	// A restored manual album does not have to wait for a cold index.
	if a.Query == "" {
		playbackAlbum.matches = make(map[string]bool, len(a.Paths))
		for _, path := range a.Paths {
			playbackAlbum.matches[catKey(path)] = true
		}
	} else {
		albumMatchItems(catalogItems())
	}
}
func albumSharedMode() bool {
	return playbackAlbum.source.Name != "" && len(plan.Dirs) == 0
}
func albumDedicated(slot int) string {
	if !customDisplays() || slot < 0 || slot >= len(displays.screens) {
		return ""
	}
	return displayPolicy.Devices[displays.screens[slot].id].Directory
}
func albumPlayingName() string {
	if privateMode() || !albumSharedMode() || playbackAlbum.fallback {
		return ""
	}
	if len(displays.screens) > 0 {
		for i := range displays.screens {
			if albumDedicated(i) == "" {
				return playbackAlbum.source.Name
			}
		}
		return ""
	}
	return playbackAlbum.source.Name
}

// Dedicated feeds may overlap the base library. Keep those paths in the
// shared working queue, then enforce album membership per shared display.
func albumSlotAllows(slot int, path string) bool {
	if a := screenAlbum(slot); a != "" {
		return labFeeds[a][catKey(path)]
	}
	if !albumSharedMode() || playbackAlbum.fallback || albumDedicated(slot) != "" {
		return true
	}
	return playbackAlbum.matches[catKey(path)]
}
func albumQueueAllows(item CatalogItem) bool {
	if !albumSharedMode() || playbackAlbum.fallback {
		return true
	}
	if playbackAlbum.matches[catKey(item.Path)] || screenQueued(item.Path) {
		return true
	}
	if customDisplays() {
		for i := range displays.screens {
			if dir := albumDedicated(i); dir != "" && pathUnder(item.Path, []string{dir}) {
				return true
			}
		}
	}
	return false
}
func albumMatchItems(items []CatalogItem) {
	a := playbackAlbum.source
	matches := make(map[string]bool)
	for _, item := range a.filter(items) {
		if !item.Broken && allowed(item.Path) && pathUnder(item.Path, current.Directories) {
			matches[catKey(item.Path)] = true
		}
	}
	// Changes to tags, scores and favorite flags can make an already indexed
	// image newly eligible. Let syncCatalog enqueue those images again.
	if playbackAlbum.fallback && len(matches) != 0 || !playbackAlbum.fallback && len(matches) == 0 {
		known = nil
	} else if len(known) > 0 {
		for _, item := range items {
			k := catKey(item.Path)
			if matches[k] && !playbackAlbum.matches[k] {
				delete(known, item.Path)
			}
		}
	}
	playbackAlbum.matches = matches
	playbackAlbum.fallback = len(matches) == 0 && !strictAlbum105(a.Query)
	playbackAlbum.day = time.Now().YearDay()
}

func albumQueue(paths []string) []string {
	if hasScreenAlbums() {
		refreshScreenAlbums(catalogItems())
	}
	if !albumSharedMode() || len(paths) == 0 {
		return paths
	}
	a := playbackAlbum.source
	if a.Query == "" {
		playbackAlbum.matches = make(map[string]bool, len(a.Paths))
		for _, p := range a.Paths {
			playbackAlbum.matches[catKey(p)] = true
		}
	} else {
		// Re-evaluate at round boundaries, including fresh play counters.
		items := catalogItems()
		if len(items) == 0 {
			for _, path := range paths {
				if it, ok := catalogLookup(path); ok {
					items = append(items, it)
				}
			}
		}
		albumMatchItems(items)
	}
	playbackAlbum.fallback = !strictAlbum105(a.Query) && !slices.ContainsFunc(paths, func(p string) bool {
		return playbackAlbum.matches[catKey(p)] && allowed(p) && pathUnder(p, current.Directories)
	})
	if playbackAlbum.fallback {
		return paths
	}
	out := make([]string, 0, min(len(paths), len(playbackAlbum.matches)))
	for _, p := range paths {
		if albumQueueAllows(CatalogItem{Path: p}) {
			out = append(out, p)
		}
	}
	return out
}
func albumPrepare(items []CatalogItem) {
	if hasScreenAlbums() {
		refreshScreenAlbums(items)
	}
	if !albumSharedMode() {
		return
	}
	if len(items) == 0 {
		return
	}
	albumMatchItems(items)
	albumReconcile()
}
func albumReconcile() {
	if !albumSharedMode() && !hasScreenAlbums() {
		return
	}
	for _, p := range allLists() {
		valid := func(set photoSet) bool {
			for slot, path := range set {
				if p.locks[slot] != path && !albumSlotAllows(slot, path) {
					return false
				}
			}
			return true
		}
		invalid := func(set photoSet) bool { return !valid(set) }
		p.trimPending(invalid)
		p.forward = slices.DeleteFunc(p.forward, invalid)
		p.queue = slices.DeleteFunc(p.queue, func(path string) bool { return !albumQueueAllows(CatalogItem{Path: path}) })
	}
}
func albumCalendarTick() {
	pollScreenAlbums()
	if !albumSharedMode() || privateMode() || playbackAlbum.source.Query == "" || playbackAlbum.day == time.Now().YearDay() {
		return
	}
	playbackAlbum.day = time.Now().YearDay()
	catalogVersion = 0
}
func albumPlaylistChanged(a album, advance bool) error {
	setPlaybackAlbum(a)
	for _, p := range allLists() {
		p.pending = nil
		p.future = nil
		p.seed = nil
		p.forward = nil
		p.queue = nil
		p.deck, p.rounds = nil, nil
	}
	known = nil
	catalogVersion = 0
	if services {
		// Reuse the active index so changing a ten-photo album back to a large
		// directory need not walk that directory while painting the next queue.
		if catalogReady && catalogRevision() != 0 {
			syncPlaybackCatalog(true)
		}
		if advance && rotating() && len(plan.Dirs) == 0 {
			if err := navigate(false); err != nil {
				return err
			}
			if err := setRotationTimer(); err != nil {
				return err
			}
		}
		refreshPeek()
		checkpoint()
		refreshPanel()
	}
	return nil
}
func (book *albumBook) play(index int) error {
	if privateMode() {
		return fmt.Errorf("请先退出安全模式。")
	}
	name := ""
	if index >= 0 {
		if index >= len(book.Albums) {
			return fmt.Errorf("请选择相册。")
		}
		a := book.Albums[index]
		if _, _, err := galleryQuery(a.Query); err != nil {
			return err
		}
		if a.Query == "" && len(a.Paths) == 0 {
			return fmt.Errorf("请先为自定义相册添加图片。")
		}
		if len(plan.Dirs) == 0 {
			items := catalogItems()
			if len(items) == 0 && a.Query == "" {
				for _, path := range a.Paths {
					items = append(items, CatalogItem{Path: path})
				}
			}
			if !slices.ContainsFunc(a.filter(items), func(it CatalogItem) bool {
				return !it.Broken && pathUnder(it.Path, current.Directories) && allowed(it.Path)
			}) {
				return fmt.Errorf("当前相册没有可用图片，请检查索引和筛选条件。")
			}
		}
		name = a.Name
	}
	next := *book
	next.Playing = name
	if err := atomicJSON(dataPath("albums.json"), next); err != nil {
		return err
	}
	*book = next
	if albumsUI.window != 0 && book != &albumsUI.data {
		albumsUI.data.Playing = name
	}
	return albumPlaylistChanged(next.playingAlbum(), index >= 0)
}

func albumPlaybackStatus() string {
	switch {
	case privateMode():
		return tr("安全模式")
	case len(plan.Dirs) > 0 && playbackAlbum.source.Name == "":
		return tr("轮换来源") + " · " + tr("场景目录")
	case playbackAlbum.source.Name == "":
		src := currentSource(flowSlot())
		return src.kind + " · " + src.name
	case len(plan.Dirs) > 0:
		return tr("场景目录优先 · ") + playbackAlbum.source.Name
	case peopleAlbum95(playbackAlbum.source.Query) && len(playbackAlbum.matches) == 0:
		return iqText("动态相册暂无可用项 · 等待授权或确认", "Live album empty · waiting for consent or confirmations")
	case playbackAlbum.fallback:
		return tr("相册暂无匹配 · 暂用全部")
	case albumPlayingName() == "":
		return tr("专属目录优先 · ") + playbackAlbum.source.Name
	default:
		return tr("正在轮换") + " · " + playbackAlbum.source.Name
	}
}

func init() {
	for zh, en := range map[string]string{
		"轮换相册": "Play album", "恢复全部": "Use all", "当前轮换 · 全部图片": "All images",
		"场景目录优先 · ": "Scene overrides · ", "专属目录优先 · ": "Per-screen folders · ", "相册暂无匹配 · 暂用全部": "No matches · using all",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
