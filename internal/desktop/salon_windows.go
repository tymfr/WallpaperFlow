package desktop

import (
	"errors"
	"fmt"
	"photo-rotator/internal/intent"
	"slices"
	"strings"
	"time"
	"unsafe"
)

const salonClass = "WallpaperFlow.Salon"
const (
	idSalon = 26601 + iota
	idSalonTaste
	slTheme
	slPrevious
	slNext
	slRefresh
	slBrowse
	slSave
	slPlay
	slFacet
	slMore
	slLess
	slClear
	slUndo
	slManage
	slPortrait
	slTick
)

type salonUI struct {
	h          uintptr
	buttons    map[uintptr]uintptr
	tab, index int
	items      []CatalogItem
	thumbs     *galleryThumbs
	facets     []intent.Facet
	status     string
}

var salon *salonUI
var salonRegistered bool

func salonWindow() uintptr {
	if salon != nil {
		return salon.h
	}
	return 0
}
func closeSalon() {
	if h := salonWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openSalon(tab int) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if salon == nil {
		if !salonRegistered {
			if e := register(salonClass, salonProc, whiteBrush); e != nil {
				return e
			}
			salonRegistered = true
		}
		h, e := centered(salonClass, iqText("拾景 · 私人策展人", "WallpaperFlow · Private curator"), 908, 558, 0x02ca0000)
		if e != nil {
			return e
		}
		setupSalon(h)
	}
	salon.show(tab)
	displayForm(salon.h)
	return nil
}
func setupSalon(h uintptr) {
	u := &salonUI{h: h, buttons: map[uintptr]uintptr{}, thumbs: newGalleryThumbs()}
	salon = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, zh, en string, x, y, w int32) {
		u.buttons[id] = formControl(h, "BUTTON", iqText(zh, en), 0x1000b, x, y, w, 36, id)
	}
	btn(idSalon, "私人策展人", "Private curator", 24, 16, 156)
	btn(idSalonTaste, "审美画像 2.0", "Taste profile 2.0", 190, 16, 168)
	btn(2, "关闭", "Close", 793, 16, 91)
	names := []string{}
	for _, t := range salonThemes {
		names = append(names, iqText(t.zh, t.en))
	}
	u.buttons[slTheme] = formCombo(h, 24, 78, 268, names, slTheme)
	setSelection(u.buttons[slTheme], 0)
	btn(slRefresh, "重新选片", "Refresh", 754, 75, 130)
	btn(slPrevious, "‹", "‹", 24, 455, 51)
	btn(slNext, "›", "›", 82, 455, 51)
	btn(slBrowse, "全屏欣赏", "View full screen", 145, 455, 161)
	btn(slSave, "保存动态影集", "Save smart album", 511, 455, 175)
	btn(slPlay, "保存并轮换", "Save and play", 698, 455, 186)
	names = nil
	for _, set := range intent.Sets[:7] {
		for _, f := range set {
			u.facets = append(u.facets, f)
			names = append(names, iqText(f.ZH, f.EN))
		}
	}
	u.buttons[slFacet] = formCombo(h, 24, 394, 188, names, slFacet)
	setSelection(u.buttons[slFacet], 0)
	btn(slMore, "更喜欢", "More", 224, 391, 116)
	btn(slLess, "少推荐", "Less", 351, 391, 116)
	btn(slClear, "调为中性", "Neutral", 478, 391, 135)
	btn(slUndo, "撤销最近一条记录", "Undo last signal", 627, 391, 257)
	btn(slManage, "行为记录与重置", "Learning controls", 24, 455, 210)
	btn(slPortrait, "评分与训练报告", "Training report", 246, 455, 214)
	user.NewProc("SetTimer").Call(h, slTick, 300, 0)
}
func (u *salonUI) redraw() { user.NewProc("InvalidateRect").Call(u.h, 0, 0) }
func (u *salonUI) theme() salonTheme {
	return salonThemes[max(0, min(len(salonThemes)-1, selected(u.buttons[slTheme])))]
}
func (u *salonUI) show(tab int) {
	u.tab = tab
	u.status = ""
	for id, h := range u.buttons {
		deskShow(h, id <= idSalonTaste || (tab == 0) == (id < slFacet))
	}
	if tab == 0 {
		u.reload()
	} else {
		u.items = nil
		u.thumbs.update(nil)
		u.redraw()
	}
}
func (u *salonUI) reload() {
	u.items = curatedAlbum(catalogItems(), u.theme().id, time.Now())
	u.status = ""
	u.index = 0
	u.preview()
}
func (u *salonUI) preview() {
	var thumbs []string
	for i := 0; i < min(4, len(u.items)); i++ {
		it := u.items[(u.index+i)%len(u.items)]
		if dailyVisible(it.Path) {
			thumbs = append(thumbs, it.Thumb)
		}
	}
	u.thumbs.update(thumbs)
	for _, id := range []uintptr{slPrevious, slNext, slBrowse, slPlay} {
		enabled := uintptr(0)
		if len(u.items) > 0 && (id != slPrevious && id != slNext || len(u.items) > 1) {
			enabled = 1
		}
		user.NewProc("EnableWindow").Call(u.buttons[id], enabled)
	}
	u.redraw()
}
func (u *salonUI) action(id, code uintptr) error {
	if privateMode() || !vaultGalleryAllowed() {
		closeSalon()
		return nil
	}
	defer u.redraw()
	switch id {
	case 2:
		closeSalon()
	case idSalon, idSalonTaste:
		u.show(int(id - idSalon))
	case slTheme:
		if code == 1 {
			u.reload()
		}
	case slRefresh:
		u.reload()
	case slPrevious, slNext:
		if n := len(u.items); n > 0 {
			step := 1
			if id == slPrevious {
				step = -1
			}
			u.index = (u.index + n + step) % n
			u.preview()
		}
	case slBrowse:
		if len(u.items) == 0 {
			return nil
		}
		for _, it := range u.items {
			if !dailyVisible(it.Path) {
				u.reload()
				return errors.New(iqText("图库已变化，请重新确认。", "The library changed. Review the refreshed selection."))
			}
		}
		s := pageSequence(len(u.items), u.index, func(i int) string { return u.items[i].Path })
		s.focus = true
		return s.open(catFullScreen(), u.thumbs)
	case slSave, slPlay:
		if e := saveSalonTheme(u.theme(), id == slPlay); e != nil {
			return e
		}
		u.status = iqText("动态影集已保存，原图仍留在原目录。", "Saved a smart album. Your originals stay in place.")
		if id == slPlay {
			u.status = iqText("已选为轮换来源，单屏绑定和场景规则优先。", "Selected for rotation. Per-screen and scene rules take priority.")
		}
	case slPortrait:
		return openTastePortrait()
	case slManage:
		return openIntelligence(1)
	case slMore, slLess, slClear, slUndo:
		key := tasteCurrent().ProfileKey
		m := adaptiveModel()
		if id == slUndo {
			m = m.Remove(key, false)
		} else {
			index := selected(u.buttons[slFacet])
			if index < 0 || index >= len(u.facets) {
				return nil
			}
			m = m.Correct(key, u.facets[index].ID, intent.Prefer+int(id-slMore))
		}
		if e := adaptiveSave(m); e != nil {
			return e
		}
		for _, p := range allLists() {
			p.deck = nil
			p.clearPending()
		}
		catalogVersion = 0
		u.status = iqText("已更新本档案。个人评分优先于行为推断。", "Updated this profile. Personal ratings override inferred signals.")
		if m.Paused {
			u.status = iqText("已保存。行为学习已暂停，恢复学习后用于推荐。", "Saved. Resume learning to apply your changes.")
		}
	}
	return nil
}
func salonProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := salon; u != nil && h == u.h {
		switch msg {
		case wmDestroy:
			user.NewProc("KillTimer").Call(h, slTick)
			close(u.thumbs.stop)
			<-u.thumbs.done
			salon = nil
			return 0
		case wmTimer:
			if privateMode() || !vaultGalleryAllowed() {
				closeSalon()
				return 0
			}
			if u.thumbs.changed() {
				u.redraw()
			}
			return 0
		case wmCommand:
			if e := u.action(w&0xffff, w>>16); e != nil && salon == u {
				u.status = e.Error()
				u.redraw()
			}
			return 0
		case 0x14:
			return 1
		case 0x135, 0x138:
			return formBackground(w)
		case wmPaint:
			var ps paintStruct
			dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			if dc != 0 {
				u.paint(dc)
			}
			user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			return 0
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d == nil {
				return 0
			}
			id := uintptr(d.ID)
			fill, fg, edge := uintptr(white), uintptr(ink), uintptr(studioLine)
			if id == idSalon+uintptr(u.tab) || id == slPlay || id == slMore || d.State&1 != 0 {
				fill, fg, edge = 0x11675f, 0xffffff, 0x11675f
			}
			if d.State&4 != 0 {
				fill, fg = bg, muted
			}
			if d.State&16 != 0 {
				edge = teal
			}
			box(d.DC, d.Bounds, bg, bg, 0)
			box(d.DC, d.Bounds, fill, edge, 14)
			label(d.DC, d.Bounds, editText(d.Window), smallFont, fg, 1)
			return 1
		}
	}
	res, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return res
}
func (u *salonUI) paint(dc uintptr) {
	box(dc, rect{0, 0, 908, 558}, bg, bg, 0)
	if privateMode() || !vaultGalleryAllowed() {
		return
	}
	status := u.status
	if u.tab == 1 {
		u.paintProfile(dc)
		if status == "" {
			status = iqText("仅使用本档案最近 256 条信号。趋势比较最近两个 30 天时段，旧版未标日期的记录不参与。", "Up to 256 signals. Trends compare two 30-day periods, excluding undated events.")
		}
	} else {
		t := u.theme()
		label(dc, rect{312, 73, 744, 112}, iqText(t.detail, t.detailEN), font, ink, 0x8000)
		blocks := []rect{{24, 131, 541, 434}, {551, 131, 884, 299}, {551, 309, 712, 434}, {722, 309, 884, 434}}
		if len(u.items) == 1 {
			blocks = blocks[:1]
			blocks[0].Right = 884
		}
		if len(u.items) == 2 {
			blocks = blocks[:2]
			blocks[1].Bottom = 434
		}
		if len(u.items) == 3 {
			blocks = blocks[:3]
			blocks[2].Right = 884
		}
		for i, r := range blocks {
			box(dc, r, 0x112738, studioLine, 18)
			if i >= len(u.items) {
				continue
			}
			it := u.items[(u.index+i)%len(u.items)]
			if !dailyVisible(it.Path) {
				continue
			}
			if img := u.thumbs.get(it.Thumb); img != nil {
				flowRound(dc, r, 16, func() { drawGalleryImage(dc, img, r) })
			}
		}
		box(dc, rect{39, 148, 300, 191}, 0x102739, 0x365466, 18)
		label(dc, rect{53, 148, 282, 191}, iqText(t.zh, t.en), boldFont, 0x8ff6e6, 0x8000)
		if n := len(u.items); n > 0 {
			label(dc, rect{317, 455, 496, 492}, fmt.Sprintf("%02d  /  %02d", u.index+1, n), boldFont, teal, 1)
		} else {
			label(dc, rect{43, 222, 516, 307}, iqText("暂无匹配作品，可切换主题或先分析图库。", "No matches. Try a different theme or index the library."), font, 0xb1d5d7, 1)
		}
		if status == "" {
			status = iqText("每周精选至多 30 张。结合本地标签、色彩、评分与偏好，去除近似画面，保存后随图库更新。", "Up to 30 weekly picks from local tags, color, ratings and taste. Smart albums follow the library.")
		}
	}
	label(dc, rect{24, 505, 883, 547}, status, smallFont, muted, 0x8000)
}

func facetSummary(s intent.Scores, positive bool) string {
	var ids []string
	for id, x := range s.Factors {
		if positive && x > 0 || !positive && x < 0 {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b string) int {
		x := s.Factors[b] - s.Factors[a]
		if x == 0 {
			return strings.Compare(a, b)
		}
		if !positive {
			return -x
		}
		return x
	})
	var parts []string
	for _, id := range ids[:min(4, len(ids))] {
		f := intent.Lookup[id]
		parts = append(parts, iqText(f.ZH, f.EN))
	}
	if len(parts) == 0 {
		return iqText("暂无足够记录", "More signals needed")
	}
	return strings.Join(parts, "  ·  ")
}
func (u *salonUI) paintProfile(dc uintptr) {
	m := adaptiveModel()
	key := tasteCurrent().ProfileKey
	s := m.Train(key)
	recent, prior := m.Recent(key, time.Now())
	line := func(x, y, w int32, text string, face, color uintptr) {
		label(dc, rect{x, y, x + w, y + 31}, text, face, color, 0x8000)
	}
	box(dc, rect{24, 74, 884, 210}, 0x102837, 0x294b5d, 18)
	state := iqText("学习中", "Learning")
	if m.Paused {
		state = iqText("已暂停", "Paused")
	}
	line(46, 86, 800, fmt.Sprintf(iqText("%s   /   %d 条信号", "%s   /   %d signals"), state, s.Samples), boldFont, 0x7be8d9)
	line(46, 124, 813, iqText("偏好    ", "More    ")+facetSummary(s, true), desk.title, 0xf4fbff)
	line(46, 164, 813, iqText("少推荐    ", "Less    ")+facetSummary(s, false), smallFont, 0xb3ccdc)
	line(29, 224, 845, fmt.Sprintf(iqText("放大 %d     回看 %d     停留 %d     跳过 %d     收藏 %d     设为壁纸 %d     评分 %d", "Zoom %d    Revisit %d    Dwell %d    Skip %d    Favorite %d    Wallpaper %d    Rating %d"), s.Counts[intent.Zoom], s.Counts[intent.Revisit], s.Counts[intent.Pause]+s.Counts[intent.View], s.Counts[intent.Skip], s.Counts[intent.Favorite]+s.Counts[intent.Saved], s.Counts[intent.Wallpaper], s.Counts[intent.HighRating]+s.Counts[intent.Negative]+s.Counts[intent.Rated]), smallFont, ink)
	line(29, 269, 830, iqText("近 30 天    ", "Last 30 days    ")+facetSummary(recent, true), font, teal)
	line(29, 303, 830, iqText("此前 30 天    ", "Prior 30 days    ")+facetSummary(prior, true), font, muted)
	line(29, 349, 818, iqText("校正一个偏好 · 选择标签后调整，同一标签以最近一次校正为准。", "Adjust a preference. Your latest correction for that category takes priority."), smallFont, muted)
}
