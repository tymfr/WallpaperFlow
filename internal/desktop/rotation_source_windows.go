package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"
)

const (
	idRotationSource = 13958
	idSourceAction   = 13959
)

// Counts describe indexed files in the source, never the shrinking shuffle
// queue or the length of the five reserved groups. Updated by syncCatalog.
var sourceCounts map[string]int
var sharedFolderFiles int

func countSourceFiles(items []playRef, latest map[string]bool) {
	counts := map[string]int{"": 0}
	sharedFolderFiles = 0
	if customDisplays() {
		for slot := range displays.screens {
			counts[albumDedicated(slot)] = 0
		}
	}
	for _, it := range items {
		if !latest[it.Path] || (favorOnly() || len(prefs.Excluded) > 0) && !allowed(it.Path) {
			continue
		}
		if len(counts) == 1 || pathUnder(it.Path, current.Directories) {
			sharedFolderFiles++
			if !albumSharedMode() || playbackAlbum.fallback || playbackAlbum.matches[catKey(it.Path)] {
				counts[""]++
			}
		}
		for dir := range counts {
			if dir != "" && pathUnder(it.Path, []string{dir}) {
				counts[dir]++
			}
		}
	}
	sourceCounts = counts
}

type rotationSource struct {
	kind, name, detail, action string
	dirs                       []string
	album, override, hidden    bool
}

func currentSource(slot int) rotationSource {
	if privateMode() || vaultLocked() {
		return rotationSource{kind: tr("安全模式"), action: tr("已隐藏"), hidden: true}
	}
	s := rotationSource{kind: tr("绑定目录"), dirs: current.Directories, action: tr("管理目录")}
	dedicated := albumDedicated(slot)
	switch {
	case len(plan.Dirs) > 0:
		s.kind, s.dirs, s.action, s.override = tr("场景目录"), plan.Dirs, tr("智能场景"), true
	case screenAlbum(slot) != "":
		s.kind, s.name, s.action, s.override = tr("本屏相册"), screenAlbum(slot), tr("配置本屏"), true
	case dedicated != "":
		s.kind, s.dirs, s.action, s.override = tr("专属目录"), []string{dedicated}, tr("显示器设置"), true
	case albumSharedMode():
		s.album = true
		s.kind, s.name, s.action = tr("相册"), albumNameForList(playbackAlbum.source), tr("切回目录")
		if playbackAlbum.fallback {
			s.kind = tr("相册无匹配，暂用目录")
			s.name = ""
		}
	}
	if s.name == "" {
		switch len(s.dirs) {
		case 0:
			s.name = tr("未选择目录")
		case 1:
			s.name = filepath.Base(s.dirs[0])
		default:
			s.name = fmt.Sprintf(tr("%d 个目录"), len(s.dirs))
		}
	}
	var notes []string
	if wall != nil && wall.locks[slot] != "" {
		notes = append(notes, tr("已锁定"))
	}
	if favorOnly() {
		notes = append(notes, tr("仅收藏"))
	}
	if play := aiPlayingMode(); play != "" {
		if i := slices.Index(studioModes[:3], play); i >= 0 {
			notes = append(notes, "AI "+tr(studioRotation[i+1]))
		}
	}
	if rotationEnabled() {
		notes = append(notes, tr(rotationModes[prefs.Rotation.Mode-1]))
	}
	if a := screenAlbum(slot); a != "" {
		notes = append(notes, fmt.Sprintf(tr("相册匹配 %d 张"), len(labFeeds[a])))
	} else if n, ok := sourceCounts[dedicated]; ok && catalogReady && catalogVersion != 0 {
		if s.album && !playbackAlbum.fallback && sharedFolderFiles > n {
			notes = append(notes, fmt.Sprintf(tr("相册 %d / 目录 %d 张"), n, sharedFolderFiles))
		} else {
			notes = append(notes, fmt.Sprintf(tr("匹配 %d 张"), n))
		}
	} else if s.album && !playbackAlbum.fallback && playbackAlbum.source.Query == "" {
		notes = append(notes, fmt.Sprintf(tr("相册共 %d 张"), len(playbackAlbum.source.Paths)))
	} else if catalogReady {
		notes = append(notes, tr("统计中…"))
	}
	s.detail = strings.Join(notes, " · ")
	return s
}

func (s rotationSource) caption() string {
	if s.hidden {
		return s.kind
	}
	parts := []string{tr("轮换来源"), s.kind, s.name}
	if s.detail != "" {
		parts = append(parts, s.detail)
	}
	return strings.Join(append(parts, tr("切换")), "  ·  ")
}

func sourceCaptions() {
	s := currentSource(flowSlot())
	flowSetCaption(idRotationSource, s.caption())
	flowSetCaption(idSourceAction, s.action)
}

func drawSourceButton(d drawItem) {
	dc, r := d.DC, d.Bounds
	s := currentSource(flowSlot())
	glassButtonBase(d, bg)
	fill, edge, fg := glassSurface(d, flowWash(), 128), glassLine(), flowInk()
	if d.State&0x210 == 0x10 {
		defer flowFocusRing(dc, r)
	}
	if flowHot(d) && !s.hidden {
		fill, edge = flowWash(), fg
	}
	if uintptr(d.ID) == idSourceAction {
		if s.album {
			fill, edge = flowWash(), fg
		}
		box(dc, r, fill, edge, 12)
		label(dc, r, s.action, smallFont, fg, 1|0x8000)
		return
	}
	box(dc, r, fill, edge, 12)
	if s.hidden {
		label(dc, r, s.kind, smallFont, glassText(), 1)
		return
	}
	w := r.Right
	// Give the album title all space left after the measured count and filters.
	var measured rect
	gdi.NewProc("SelectObject").Call(dc, smallFont)
	user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(s.detail))), 0xffffffff, uintptr(unsafe.Pointer(&measured)), 0xc20)
	split := w - 81 - min(int32(255), measured.Right+10)
	// A small outline folder remains clear when symbol fonts are missing.
	box(dc, rect{14, 11, 25, 18}, fg, fg, 2)
	box(dc, rect{14, 14, 33, 27}, fg, fg, 2)
	box(dc, rect{16, 16, 31, 25}, fill, fill, 1)
	label(dc, rect{42, 0, 116, r.Bottom}, tr("轮换来源"), smallFont, glassText(), 0)
	label(dc, rect{116, 0, split - 6, r.Bottom}, s.kind+"  ·  "+s.name, boldFont, ink, 0x8000)
	label(dc, rect{split, 0, w - 81, r.Bottom}, s.detail, smallFont, glassText(), 2|0x8000)
	label(dc, rect{w - 78, 0, w - 6, r.Bottom}, tr("切换")+"  ⌄", smallFont, fg, 1)
}

// Fetch the book again after the popup closes. A modeless editor or an
// automatic curation task may have changed the album list in the meantime.
func changeSource(name string) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if currentSource(flowSlot()).override {
		return fmt.Errorf("%s", tr("当前屏幕使用场景或专属目录，请先调整对应设置。"))
	}
	book, err := loadAlbums()
	if err != nil {
		return err
	}
	idx := -1
	if name != "" {
		idx = slices.IndexFunc(book.Albums, func(a album) bool { return a.Name == name })
		if idx < 0 {
			return fmt.Errorf("%s", tr("请选择相册。"))
		}
	}
	if err = book.play(idx); err != nil {
		return err
	}
	status = tr("已切回绑定目录，下一次换图时生效。")
	if idx >= 0 {
		status = tr("轮换相册") + " · " + name
	}
	if flowLocked() {
		status = tr("当前屏幕已锁定，解锁后参加轮换。")
	}
	refreshPanel()
	return nil
}

func sourceCommand(id uintptr) error {
	s := currentSource(flowSlot())
	if s.hidden {
		return nil
	}
	if needsSetup {
		return openHub(idWelcome)
	}
	if id == idSourceAction {
		switch {
		case len(plan.Dirs) > 0:
			return command(idRules)
		case screenAlbum(flowSlot()) != "":
			return openWallLab(1)
		case s.override:
			return command(idDisplaySettings)
		case s.album:
			return changeSource("")
		default:
			return command(idLayout)
		}
	}
	book, err := loadAlbums()
	if err != nil {
		return err
	}
	const first = 100
	checked := map[uintptr]bool{}
	var menu []navItem
	info := func(name string) {
		menu = append(menu, navItem{sourceMenuInfo, strings.ReplaceAll(strings.ReplaceAll(name, "&", "&&"), "\t", " ")})
	}
	info(strings.TrimSuffix(s.caption(), "  ·  "+tr("切换")))
	if s.album && !playbackAlbum.fallback {
		info(tr("仅轮换相册内的匹配图片"))
	}
	if aiPlayingMode() != "" {
		info(tr("AI 播放从匹配图片中继续挑选"))
	}
	for _, dir := range s.dirs {
		info(dir)
	}
	if s.override {
		if book.Playing != "" {
			info(tr("暂未使用的相册") + " · " + book.Playing)
		}
		menu = append(menu, navItem{2, s.action})
	} else {
		menu = append(menu, navItem{1, "按绑定目录轮换"})
		checked[1] = !s.album
	}
	menu = append(menu, navItem{9, "轮换管理…"}, navItem{3, "管理目录"}, navItem{4, "管理相册…"})
	if flowLocked() {
		menu = append(menu, navItem{5, "解锁此屏"})
	}
	if plan.Favorites {
		menu = append(menu, navItem{6, "场景限制为仅收藏…"})
	} else if prefs.FavoritesOnly {
		menu = append(menu, navItem{7, "关闭仅收藏"})
	}
	if aiPlayingMode() != "" {
		menu = append(menu, navItem{8, "关闭 AI 播放排序"})
	}
	if !s.override && len(book.Albums) > 0 {
		menu = append(menu, navItem{})
		info(tr("选择相册轮换 · 影响所有共用目录的屏幕"))
		for i, a := range book.Albums {
			if i >= 14 {
				menu = append(menu, navItem{4, "更多相册…"})
				break
			}
			label := strings.ReplaceAll(strings.ReplaceAll(albumNameForList(a), "&", "&&"), "\t", " ")
			if a.Query == "" {
				label += fmt.Sprintf(tr("   (%d 张)"), len(a.Paths))
			}
			key := uintptr(first + i)
			checked[key] = a.Name == book.Playing
			menu = append(menu, navItem{key, label})
		}
	}
	choice := navPopup(id, menu, checked)
	if privateMode() || vaultLocked() {
		return nil
	}
	switch choice {
	case 1:
		return changeSource("")
	case 2:
		return sourceCommand(idSourceAction)
	case 3:
		return command(idLayout)
	case 4:
		return command(idAlbums)
	case 5:
		if flowLocked() {
			return command(idFlowLock)
		}
	case 6:
		return command(idRules)
	case 7:
		if !prefs.FavoritesOnly || plan.Favorites {
			return nil
		}
		p := prefs
		p.FavoritesOnly = false
		if err := saveLibraryChange(p); err != nil {
			return err
		}
		if opts.window != 0 {
			setTick(opts.favorites, false)
		}
		return albumPlaylistChanged(playbackAlbum.source, false)
	case 8:
		return aiPlayMode("")
	case 9:
		return openRotationDashboard(mainWindow)
	default:
		if choice >= first && choice < first+uintptr(len(book.Albums)) {
			return changeSource(book.Albums[choice-first].Name)
		}
	}
	return nil
}

const sourceMenuInfo = 65534

func init() {
	for zh, en := range map[string]string{
		"相册 %d / 目录 %d 张": "Album %d / Folders %d", "只轮换此相册": "Play only this", "只轮换本栏": "Play section", "已设为轮换相册（%d 张），可在桌面总览切回目录。": "Playing this album (%d photos). Switch back to folders on Overview.",
		"仅轮换相册内的匹配图片": "Only matching album photos rotate", "AI 播放从匹配图片中继续挑选": "AI playback selects from these matches",
		"轮换来源": "Source", "绑定目录": "Folders", "场景目录": "Scene", "专属目录": "Display folder", "相册": "Album", "切回目录": "Use folders", "管理目录": "Edit folders", "未选择目录": "No folder", "切换": "Switch", "已隐藏": "Hidden", "相册无匹配，暂用目录": "Empty album · folders", "%d 个目录": "%d folders", "匹配 %d 张": "%d matches", "相册共 %d 张": "%d in album", "统计中…": "Counting…", "仅收藏": "Favorites only",
		"当前屏幕使用场景或专属目录，请先调整对应设置。": "Change the scene or per-display folder first.",
		"已切回绑定目录，下一次换图时生效。":       "Using folders from the next change.",
		"当前屏幕已锁定，解锁后参加轮换。":        "Unlock this display to resume rotation.",
		"暂未使用的相册":                 "Overridden album", "按绑定目录轮换": "Rotate from configured folders", "管理相册…": "Manage albums…", "场景限制为仅收藏…": "Scene uses favorites only…", "关闭仅收藏": "Turn off favorites only", "关闭 AI 播放排序": "Disable AI playback mode", "选择相册轮换 · 影响所有共用目录的屏幕": "Choose an album for all shared displays", "   (%d 张)": "   (%d photos)", "更多相册…": "More albums…",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
