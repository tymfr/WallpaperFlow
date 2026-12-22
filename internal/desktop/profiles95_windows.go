package desktop

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"time"
)

const month95 = 30 * 86400

type displayRule95 struct {
	Gate   scoreGate
	Unseen bool
	Rank   int
}

func (l wallLabSettings) valid95() bool {
	if len(l.Bindings) > 128 || len(l.Rules) > 128 {
		return false
	}
	for k, r := range l.Rules {
		if k == "" || r.Rank < 0 || r.Rank > 4 || r.Gate.Minimum < 0 || r.Gate.Minimum > 100 || r.Gate.Basis < 0 || r.Gate.Basis >= scoreBasisCount {
			return false
		}
	}
	return true
}
func desktopKey95(id string) string {
	if current.SharedDesktops || displays.desktop.id == "" {
		return ""
	}
	return displays.desktop.id + "|" + id
}
func hasRules95() bool { return labRoot == appBase && len(labConfig.Rules) > 0 && !mirrorMode() }
func rule95(slot int) (displayRule95, bool) {
	if hasRules95() && slot >= 0 && slot < len(displays.screens) {
		id := displays.screens[slot].id
		if r, ok := labConfig.Rules[desktopKey95(id)]; ok {
			return r, true
		}
		if r, ok := labConfig.Rules[id]; ok {
			return r, true
		}
	}
	return displayRule95{Gate: prefs.ScoreGate}, false
}
func (r displayRule95) accept95(path string, now int64) bool {
	if !r.Unseen && !r.Gate.active() {
		return true
	}
	row, ok := scoreRow(path)
	if !ok {
		return !r.Unseen && !r.Gate.HideUnknown
	}
	return !row.Broken && (!r.Unseen || row.LastPlayed <= now-month95) && (!r.Gate.active() || r.Gate.acceptsRow(&row))
}
func eligible95(slot int, path string) bool {
	r, _ := rule95(slot)
	return r.accept95(path, time.Now().Unix())
}
func (r displayRule95) order95(paths []string) {
	if r.Rank == 0 || len(paths) < 2 {
		return
	}
	scores := make(map[string]int, len(paths))
	for _, p := range paths {
		v, _ := scoreRow(p)
		switch r.Rank {
		case 1:
			scores[p], _ = photoScore85(&v)
		case 2:
			_, scores[p] = photoScore85(&v)
		case 3:
			if v.Width > v.Height {
				scores[p] = 1
			}
		case 4:
			if v.Height > v.Width {
				scores[p] = 1
			}
		}
	}
	slices.SortStableFunc(paths, func(a, b string) int { return cmp.Compare(scores[b], scores[a]) })
}

const profilesClass95 = "WallpaperFlowDisplayProfiles"

var profilesRegistered95 bool
var profile95 struct {
	h, screen, scope, album, floor, basis, skip, unseen, rank, note uintptr
	names, devices                                                  []string
	desktop                                                         string
}

func openProfiles95() error {
	if privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	u := &profile95
	if u.h != 0 {
		displayForm(u.h)
		return nil
	}
	if len(displays.screens) == 0 || mirrorMode() || len(plan.Dirs) > 0 {
		return fmt.Errorf("%s", tr("请先使用独立壁纸并退出场景目录。"))
	}
	if !profilesRegistered95 {
		if e := register(profilesClass95, profilesProc95, whiteBrush); e != nil {
			return e
		}
		profilesRegistered95 = true
	}
	book, e := loadAlbums()
	if e != nil {
		return e
	}
	h, e := centered(profilesClass95, iqText("拾景 · 分屏规则", "WallpaperFlow · Display rules"), 628, 430, 0x02ca0000)
	if e != nil {
		return e
	}
	u.h = h
	setWindowIcons(h)
	themeFrame(h)
	label := func(s string, x, y, w int32) uintptr { return formControl(h, "STATIC", s, 0x80, x, y, w, 30, 0) }
	btn := func(s string, x, y, w int32, id uintptr) { formControl(h, "BUTTON", s, 0x1000b, x, y, w, 38, id) }
	var devices []string
	u.desktop = desktopKey95("")
	u.devices = screenIDs()
	for i := range u.devices {
		devices = append(devices, fmt.Sprintf(iqText("显示器 %d", "Display %d"), i+1))
	}
	u.screen = formCombo(h, 20, 20, 205, devices, 10)
	setSelection(u.screen, max(0, min(len(devices)-1, flowSlot())))
	scopes := []string{iqText("此屏 · 所有桌面", "This display · All desktops")}
	if u.desktop != "" {
		scopes = append(scopes, fmt.Sprintf(iqText("仅当前虚拟桌面 %d", "Current virtual desktop %d only"), displays.desktop.number))
	}
	u.scope = formCombo(h, 240, 20, 362, scopes, 11)
	setSelection(u.scope, 0)
	if _, ok := labConfig.Rules[desktopKey95(u.devices[selected(u.screen)])]; ok {
		setSelection(u.scope, 1)
	}
	label(iqText("轮换相册", "Album"), 22, 74, 120)
	albums := []string{iqText("使用原轮换来源", "Use the rotation source")}
	u.names = []string{""}
	for _, a := range book.Albums {
		u.names = append(u.names, a.Name)
		albums = append(albums, albumNameForList(a))
	}
	u.album = formCombo(h, 150, 70, 452, albums, 12)
	label(iqText("最低分", "Score floor"), 22, 121, 120)
	u.floor = formControl(h, "EDIT", "", 0x10802000, 150, 116, 64, 30, 13)
	send(u.floor, 0xc5, 3, 0)
	u.basis = formCombo(h, 228, 116, 187, scoreBasisNames(), 14)
	u.skip = formControl(h, "BUTTON", iqText("跳过未评分", "Skip unscored"), 0x10003, 430, 116, 175, 30, 15)
	label(iqText("优先展示", "Preference"), 22, 167, 120)
	u.rank = formCombo(h, 150, 163, 452, []string{iqText("原策略", "Default"), iqText("画质更高", "Quality"), iqText("预测更喜欢", "Personal taste"), iqText("横幅优先", "Landscape"), iqText("竖幅优先", "Portrait")}, 16)
	u.unseen = formControl(h, "BUTTON", iqText("只选过去 30 天未展示的图片", "Only photos not shown in the past 30 days"), 0x10003, 22, 204, 570, 32, 17)
	u.note = label("", 22, 244, 582)
	btn(iqText("今日回顾", "Today"), 20, 286, 170, 20)
	btn(iqText("30 天未展示", "Unseen · 30 days"), 200, 286, 195, 21)
	btn(iqText("搭配与主体避让", "Composition"), 405, 286, 197, 22)
	btn(iqText("恢复继承", "Inherit"), 20, 348, 170, 23)
	btn(tr("关闭"), 316, 348, 130, 2)
	btn(tr("应用策略"), 455, 348, 147, 1)
	loadProfile95()
	displayForm(h)
	return nil
}
func profileKey95() string {
	u := &profile95
	i := selected(u.screen)
	if i < 0 || i >= len(u.devices) || u.desktop != desktopKey95("") || !slices.Equal(u.devices, screenIDs()) {
		return ""
	}
	k := u.devices[i]
	if k != "" && selected(u.scope) == 1 {
		return desktopKey95(k)
	}
	return k
}
func loadProfile95() {
	u := &profile95
	k := profileKey95()
	r, ok := labConfig.Rules[k]
	if !ok {
		if selected(u.scope) == 1 && selected(u.screen) >= 0 && selected(u.screen) < len(u.devices) {
			k = u.devices[selected(u.screen)]
			r, ok = labConfig.Rules[k]
		}
		if !ok {
			r.Gate = prefs.ScoreGate
		}
		setText(u.note, iqText("当前继承上级规则。应用后独立保存。", "Inherited. Apply to save a separate rule."))
	} else {
		setText(u.note, iqText("独立规则 · 来源为空时暂停选图，锁定屏幕不变。", "Custom rule · No fallback when empty. Locks stay in place."))
	}
	i := slices.Index(u.names, labConfig.Bindings[k])
	if i < 0 {
		setText(u.note, iqText("原相册已失效，请重新选择。", "Album missing. Choose a new album."))
	}
	setSelection(u.album, max(i, 0))
	setText(u.floor, strconv.Itoa(r.Gate.Minimum))
	setSelection(u.basis, r.Gate.Basis)
	setTick(u.skip, r.Gate.HideUnknown)
	setTick(u.unseen, r.Unseen)
	setSelection(u.rank, r.Rank)
}
func saveProfile95(k, name string, r displayRule95, reset bool) error {
	if k == "" || privateMode() || !vaultGalleryAllowed() || mirrorMode() || len(plan.Dirs) > 0 {
		return errPrivateData
	}
	next := labConfig
	next.Rules = maps.Clone(next.Rules)
	next.Bindings = maps.Clone(next.Bindings)
	delete(next.Rules, k)
	delete(next.Bindings, k)
	if !reset {
		if next.Rules == nil {
			next.Rules = map[string]displayRule95{}
		}
		next.Rules[k] = r
		if name != "" {
			b, e := loadAlbums()
			if e != nil {
				return e
			}
			if !slices.ContainsFunc(b.Albums, func(a album) bool { return a.Name == name }) {
				return fmt.Errorf("%s", tr("相册已变更，请刷新。"))
			}
			if next.Bindings == nil {
				next.Bindings = map[string]string{}
			}
			next.Bindings[k] = name
		}
	}
	if !next.valid95() {
		return errPrivateData
	}
	if e := atomicJSON(dataPath(wallLabFile), next); e != nil {
		return e
	}
	labRoot = appBase
	labConfig = next
	refreshScreenAlbums(catalogItems())
	return albumPlaylistChanged(playbackAlbum.source, false)
}
func profilesAction95(id uintptr) error {
	u := &profile95
	if id == 2 {
		user.NewProc("DestroyWindow").Call(u.h)
		return nil
	}
	if privateMode() || !vaultGalleryAllowed() || profileKey95() == "" {
		return fmt.Errorf("%s", iqText("桌面已变化，请重新打开。", "Desktop changed. Reopen this window."))
	}
	switch id {
	case 10, 11:
		loadProfile95()
	case 1, 23:
		n, e := scoreNumber(editText(u.floor))
		if e != nil && id == 1 {
			return e
		}
		idx := selected(u.album)
		if idx < 0 || idx >= len(u.names) {
			return errPrivateData
		}
		r := displayRule95{scoreGate{selected(u.basis), n, ticked(u.skip)}, ticked(u.unseen), selected(u.rank)}
		if e := saveProfile95(profileKey95(), u.names[idx], r, id == 23); e != nil {
			return e
		}
		loadProfile95()
		refreshRotation()
		setText(u.note, iqText("已保存，下次轮换生效。", "Saved for the next rotation."))
	case 20, 21:
		now := time.Now()
		var paths []string
		for _, v := range catalogItems() {
			if !v.Broken && !vaultHidden(v.Path) && !viewerPending(v.Path) && ((id == 20 && historyMatches(time.Unix(v.LastPlayed, 0), now, 1)) || (id == 21 && v.LastPlayed <= now.Unix()-month95)) {
				paths = append(paths, v.Path)
			}
		}
		title := iqText("今日回顾", "Today")
		if id == 21 {
			title = iqText("30 天未展示", "Unseen · 30 days")
		}
		return openGalleryPaths95(title, paths)
	case 22:
		return openWallLab(1)
	}
	return nil
}
func profilesProc95(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x2b:
		return drawControl(l)
	case 0x135, 0x138:
		return formBackground(w)
	case wmCommand:
		if w>>16 <= 1 {
			if e := profilesAction95(w & 0xffff); e != nil {
				setText(profile95.note, e.Error())
			}
		}
	case wmClose:
		user.NewProc("DestroyWindow").Call(h)
	case wmDestroy:
		profile95.h = 0
		profile95.names = nil
		profile95.devices = nil
		profile95.desktop = ""
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
