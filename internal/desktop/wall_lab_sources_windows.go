package desktop

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"sync/atomic"
	"time"
)

const wallLabFile = "wall-lab.json"

type wallLabSettings struct {
	Bindings map[string]string
	Rules    map[string]displayRule95 `json:",omitempty"`
	Icons    int
}
type wallVisit struct {
	Pair    pairSceneRecord
	Session string
}

var labConfig wallLabSettings
var labRoot string
var labIcons atomic.Int32
var labFeeds map[string]map[string]bool
var labTimeline []wallVisit

func loadWallLab() {
	labConfig = wallLabSettings{}
	labRoot = appBase
	labTimeline = nil
	labFeeds = nil
	if readJSON(wallLabFile, &labConfig) != nil || labConfig.Icons < 0 || labConfig.Icons > 4 || !labConfig.valid95() {
		labConfig = wallLabSettings{}
	}
	labIcons.Store(int32(labConfig.Icons))
	if len(labConfig.Bindings) > 0 {
		refreshScreenAlbums(nil)
	}
}
func hasScreenAlbums() bool {
	return labRoot == appBase && len(labConfig.Bindings) > 0 && len(plan.Dirs) == 0 && !mirrorMode()
}
func screenAlbum(slot int) string {
	if !hasScreenAlbums() || slot < 0 || slot >= len(displays.screens) {
		return ""
	}
	key := displays.screens[slot].id
	if _, ok := labConfig.Rules[desktopKey95(key)]; ok {
		return labConfig.Bindings[desktopKey95(key)]
	}
	return labConfig.Bindings[key]
}
func screenMatches(a album, items []CatalogItem) map[string]bool {
	set := map[string]bool{}
	if a.Query == "" {
		for _, p := range a.Paths {
			set[catKey(p)] = true
		}
	} else {
		for _, r := range a.filter(items) {
			if !r.Broken {
				set[catKey(r.Path)] = true
			}
		}
	}
	return set
}
func refreshScreenAlbums(items []CatalogItem) {
	if labRoot != appBase || len(labConfig.Bindings) == 0 {
		return
	}
	book, e := loadAlbums()
	feeds := map[string]map[string]bool{}
	if e == nil {
		for _, a := range book.Albums {
			for _, name := range labConfig.Bindings {
				if a.Name == name {
					feeds[name] = screenMatches(a, items)
					break
				}
			}
		}
	}
	for _, name := range labConfig.Bindings {
		if !maps.Equal(feeds[name], labFeeds[name]) {
			for _, p := range allLists() {
				p.deck = nil
				p.clearPending()
				p.forward = nil
			}
			known = nil
			break
		}
	}
	labFeeds = feeds
}
func screenQueued(path string) bool {
	if !hasScreenAlbums() {
		return false
	}
	for i := range displays.screens {
		if name := screenAlbum(i); name != "" && labFeeds[name][catKey(path)] {
			return true
		}
	}
	return false
}
func bindScreenAlbum(slot int, name string) error {
	if !vaultGalleryAllowed() || privateMode() || slot < 0 || slot >= len(displays.screens) || displays.screens[slot].id == "" || len(plan.Dirs) > 0 || mirrorMode() {
		return fmt.Errorf("%s", tr("请先使用独立壁纸并退出场景目录。"))
	}
	next := labConfig
	next.Bindings = maps.Clone(labConfig.Bindings)
	if next.Bindings == nil {
		next.Bindings = map[string]string{}
	}
	key := displays.screens[slot].id
	if name != "" {
		book, e := loadAlbums()
		if e != nil {
			return e
		}
		idx := slices.IndexFunc(book.Albums, func(a album) bool { return a.Name == name })
		if idx < 0 {
			return fmt.Errorf("%s", tr("相册已变更，请刷新。"))
		}
		entries := catalogItems()
		active := screenMatches(book.Albums[idx], entries)
		if !slices.ContainsFunc(entries, func(v CatalogItem) bool {
			return !v.Broken && active[catKey(v.Path)] && allowed(v.Path) && pathUnder(v.Path, current.Directories)
		}) {
			return fmt.Errorf("%s", tr("该相册在绑定目录中暂无可用图片。"))
		}
		next.Bindings[key] = name
	} else {
		delete(next.Bindings, key)
	}
	if len(next.Bindings) > 128 {
		return errPrivateData
	}
	if e := atomicJSON(dataPath(wallLabFile), next); e != nil {
		return e
	}
	labConfig = next
	labRoot = appBase
	refreshScreenAlbums(catalogItems())
	return albumPlaylistChanged(playbackAlbum.source, false)
}
func recordWallVisit() {
	if labRoot != appBase || wall == nil || privateMode() || vaultLocked() || mirrorMode() || len(wall.shown) == 0 || len(wall.shown) != len(displays.screens) {
		return
	}
	for _, p := range wall.shown {
		if p == "" || vaultHidden(p) {
			return
		}
	}
	s := wallVisit{Pair: pairSceneRecord{Time: time.Now().Unix(), Paths: slices.Clone(wall.shown), Devices: screenIDs()}, Session: sessionID()}
	if len(labTimeline) > 0 {
		h := labTimeline[0]
		if h.Session == s.Session && slices.Equal(h.Pair.Devices, s.Pair.Devices) && slices.Equal(h.Pair.Paths, s.Pair.Paths) {
			return
		}
	}
	// Keep recent changes at full resolution. Older entries share one
	// slot per desktop per 3-hour block so normal rotation spans a month.
	previous := labTimeline
	labTimeline = make([]wallVisit, 1, min(512, len(previous)+1))
	labTimeline[0] = s
	block := map[string]int64{}
	for _, v := range previous {
		if len(labTimeline) >= 256 {
			stamp := v.Pair.Time / (3 * 3600)
			if block[v.Session] == stamp {
				continue
			}
			block[v.Session] = stamp
		}
		labTimeline = append(labTimeline, v)
		if len(labTimeline) >= 512 {
			break
		}
	}
}
func visitSnapshot(records []wallVisit) []wallVisit {
	if labRoot != appBase {
		return nil
	}
	var out []wallVisit
	for _, v := range records {
		if v.Pair.Time <= 0 || len(v.Pair.Paths) == 0 || len(v.Pair.Devices) != len(v.Pair.Paths) || slices.ContainsFunc(v.Pair.Paths, vaultHidden) {
			continue
		}
		out = append(out, v)
		if len(out) >= 512 {
			break
		}
	}
	return out
}
func visitRestore(v wallVisit) error {
	if wall == nil || displays.busy || len(wall.locks) > 0 || plan.Paused || len(plan.Dirs) > 0 || mirrorMode() || !vaultGalleryAllowed() || privateMode() || sessionID() != v.Session || labRoot != appBase {
		return fmt.Errorf("%s", tr("请返回原桌面并解锁显示器。"))
	}
	set, e := v.Pair.arrange(displays.screens)
	if e != nil {
		return e
	}
	return restoreSet(set)
}
func historyMatches(date, now time.Time, rangeIndex int) bool {
	start := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch rangeIndex {
	case 1:
		return !date.Before(start)
	case 2:
		return !date.Before(start.AddDate(0, 0, -1)) && date.Before(start)
	case 3:
		return !date.Before(start.AddDate(0, 0, -6))
	case 4:
		return !date.Before(start.AddDate(0, 0, -29))
	}
	return true
}

// A user can edit a per-screen album without changing the global album.
// Re-evaluate edits and date predicates without polling while idle.
var labPoll struct {
	next  time.Time
	stamp int64
	day   int
}

func pollScreenAlbums() {
	if !hasScreenAlbums() || privateMode() || vaultLocked() {
		return
	}
	now := time.Now()
	if now.Before(labPoll.next) {
		return
	}
	labPoll.next = now.Add(3 * time.Second)
	var stamp int64
	if s, e := os.Stat(dataPath("albums.json")); e == nil {
		stamp = s.ModTime().UnixNano()
	}
	if labPoll.stamp != stamp || labPoll.day != now.YearDay() {
		labPoll.stamp, labPoll.day = stamp, now.YearDay()
		catalogVersion = 0
	}
}
