package desktop

import (
	"fmt"
	"photo-rotator/internal/art"
	"strconv"
	"time"
)

const (
	miniClassic = iota
	miniHorizontal
	miniVertical
	miniFloating
)
const (
	miniFavorite = 17240 + iota
	miniRate
	miniMouseTimer = 17249
)

var miniActions = []playerButton{{miniFavorite, 0, 101}, {miniRate, 0, 102}}

func miniCollapsed() bool { return prefs.PlayerLayout == miniFloating && !mini.expanded }
func miniDimensions() (int32, int32) {
	switch {
	case miniCollapsed():
		return scaled(58), scaled(58)
	case prefs.PlayerLayout == miniVertical:
		return scaled(110), scaled(398)
	case prefs.PlayerLayout != miniClassic:
		return scaled(348), scaled(100)
	}
	return scaled(miniW), scaled(miniH)
}
func miniBounds(k playerButton) rect {
	index := 0
	for i, x := range playerKeys {
		if x.id == k.id {
			index = i
		}
	}
	if k.id == miniFavorite {
		index = 4
	}
	if k.id == miniRate {
		index = 5
	}
	x, y := scaled(15+54*index), scaled(39)
	if prefs.PlayerLayout == miniVertical {
		x, y = scaled(31), scaled(63+54*index)
	}
	size := scaled(miniSize)
	return rect{x, y, x + size, y + size}
}
func miniActionControls() {
	for i, k := range miniActions {
		h := mini.actions[i]
		if !mini.active {
			if h != 0 {
				user.NewProc("DestroyWindow").Call(h)
			}
			mini.actions[i] = 0
			continue
		}
		if prefs.PlayerLayout == miniClassic || miniCollapsed() {
			if h != 0 {
				deskShow(h, false)
			}
			continue
		}
		r := miniBounds(k)
		if h == 0 {
			name := []string{"收藏当前壁纸", "给当前壁纸评分"}[i]
			h = formControl(mainWindow, "BUTTON", tr(name), 0x1000b, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, k.id)
			mini.actions[i] = h
			updatePlayerTip(h)
		}
		user.NewProc("SetWindowPos").Call(h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 4|swpNoActivate|swpShow)
	}
	user.NewProc("KillTimer").Call(mainWindow, miniMouseTimer)
	if mini.active && prefs.PlayerLayout == miniFloating {
		user.NewProc("SetTimer").Call(mainWindow, miniMouseTimer, 120, 0)
	}
}

func miniChangeLayout(layout int) error {
	if layout < miniClassic || layout > miniFloating {
		return fmt.Errorf("迷你视图布局无效")
	}
	next := prefs
	next.PlayerLayout = layout
	if err := next.save(); err != nil {
		return err
	}
	prefs = next
	mini.expanded = false
	mini.floatingAnchor = rect{}
	mini.changeAt = time.Time{}
	if mini.active {
		miniResize()
		checkpoint()
	}
	return nil
}
func miniWatch(p point, now time.Time) bool {
	if !mini.active || prefs.PlayerLayout != miniFloating || mini.popup || dock.moving || dock.folded {
		return false
	}
	r := windowBounds(mainWindow)
	padding := scaled(10)
	if mini.expanded {
		padding = scaled(18)
	}
	near := (rect{r.Left - padding, r.Top - padding, r.Right + padding, r.Bottom + padding}).contains(p)
	if near == mini.expanded {
		mini.changeAt = time.Time{}
		return false
	}
	delay := 120 * time.Millisecond
	if mini.expanded {
		delay = 620 * time.Millisecond
	}
	if mini.changeAt.IsZero() {
		mini.changeAt = now
		return false
	}
	if now.Sub(mini.changeAt) < delay {
		return false
	}
	mini.changeAt = time.Time{}
	if near {
		mini.floatingAnchor = r
	}
	mini.expanded = near
	return true
}
func miniPoll() {
	if privateMode() || vaultLocked() {
		if mini.expanded {
			mini.expanded = false
			miniResize()
		}
		return
	}
	if v, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow); v == 0 {
		return
	}
	if captured, _, _ := user.NewProc("GetCapture").Call(); captured != 0 {
		return
	}
	if p, ok := cursorPoint(); ok && miniWatch(p, time.Now()) {
		miniResize()
	}
}

func miniSensitive(path string) bool {
	c := catalogLive.Load()
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(path)]
	return r != nil && sensitivePending(r.Digest)
}
func miniPhoto() string {
	if privateMode() || vaultLocked() {
		return ""
	}
	path := flowPath(flowSlot())
	if vaultHidden(path) || miniSensitive(path) {
		return ""
	}
	return path
}
func miniScoreText(path string) (string, string) {
	if path == "" || privateMode() || vaultLocked() || vaultHidden(path) {
		return "—", "—"
	}
	c := catalogLive.Load()
	if c == nil {
		return "—", "—"
	}
	c.mu.RLock()
	r := c.rows[catKey(path)]
	if r == nil || r.Broken || sensitivePending(r.Digest) {
		c.mu.RUnlock()
		return "—", "—"
	}
	d, tags, m := r.Digest, r.AutoTags, r.AI
	c.mu.RUnlock()
	if m == nil || m.Version != aiVersion {
		if r, ok := personalRating(d); ok {
			return strconv.Itoa(r.Score), "—"
		}
		return "—", "—"
	}
	p := dnaMatch(d, tags, tasteInterest(tasteFor(tags), nil, d, aiAffinity(tags)))
	s := taste6Score(d, tags, *m, p)
	match := s.Personal
	if s.Trained {
		match = s.Predicted
	}
	return strconv.Itoa(s.Total), strconv.Itoa(match)
}
func miniSurface() (uintptr, uintptr, uintptr) {
	bg, fg, accent := uintptr(0x101b2e), uintptr(0xf5f9ff), flowAccent()
	if miniExtra.light {
		bg = 0xf5f8fd
		fg = 0x13213b
		accent = flowMix(accent, 0x062136, 138)
	}
	return flowMix(bg, accent, 10), fg, accent
}
func paintMiniModern(dc uintptr, k playerButton, state uint32, hot bool) {
	surface, fg, accent := miniSurface()
	if k.id == 0 {
		w, h := miniDimensions()
		box(dc, rect{0, 0, w, h}, surface, surface, 0)
		if miniCollapsed() {
			size := scaled(38)
			x := (w - size) / 2
			if headerIcon != 0 {
				user.NewProc("DrawIconEx").Call(dc, uintptr(x), uintptr(x), headerIcon, uintptr(size), uintptr(size), 0, 0, 3)
			} else {
				label(dc, rect{0, 0, w, h}, "景", headingFont, accent, 1)
			}
			return
		}
		score, match := miniScoreText(miniPhoto())
		if prefs.PlayerLayout == miniVertical {
			label(dc, rect{0, scaled(7), w, scaled(33)}, "评分 "+score, smallFont, fg, 1)
			label(dc, rect{0, scaled(31), w, scaled(57)}, "匹配 "+match, smallFont, accent, 1)
		} else {
			label(dc, rect{scaled(22), scaled(6), scaled(165), scaled(36)}, "评分  "+score, smallFont, fg, 0)
			label(dc, rect{scaled(165), scaled(6), w - scaled(22), scaled(36)}, "偏好匹配  "+match, smallFont, accent, 2)
		}
		paintMiniProgress(dc)
		return
	}
	side := scaled(miniSize)
	r := rect{0, 0, side, side}
	box(dc, r, surface, surface, 0)
	bg := surface
	if hot || state&16 != 0 {
		bg = flowMix(surface, fg, 34)
	}
	if state&1 != 0 {
		bg = flowMix(surface, fg, 60)
	}
	if k.id == idStart {
		bg = accent
		fg = 0x0e1c2c
		if miniExtra.light {
			fg = white
		}
	}
	if state&4 != 0 {
		fg = flowMix(surface, fg, 95)
	}
	glyph := map[int]string{art.Previous: "\ue892", art.Pause: "\ue769", art.Next: "\ue893", art.Preview: "\ue7b3", 101: "\ueb51", 102: "\ue70f"}[k.icon]
	if k.id == idStart && !rotating() {
		glyph = "\ue768"
	}
	if k.id == miniFavorite && pathIndex(prefs.Favorites, miniPhoto()) >= 0 {
		glyph = "\ueb52"
		fg = 0xeb5c80
	}
	if (k.id == miniFavorite || k.id == miniRate) && miniPhoto() == "" {
		fg = flowMix(surface, fg, 95)
	}
	box(dc, rect{2, 2, side - 2, side - 2}, bg, bg, side-4)
	label(dc, r, glyph, desk.symbol, fg, 1)
}

func miniMenu(rate bool) error {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return nil
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	path := miniPhoto()
	scores := []int{100, 95, 90, 85, 80, 70, 60, 59, 40, 20, 0}
	var rating photoRating
	if rate {
		var ok bool
		rating, ok = ratingSource(path)
		if !ok {
			return fmt.Errorf("当前图片无法评分，请先完成图库索引")
		}
		for i, v := range scores {
			var flag uintptr
			if rating.Score == v {
				flag = 8
			}
			menuItem(menu, uintptr(i+1), fmt.Sprintf("%d 分", v), flag)
		}
		menuItem(menu, 20, "恢复原分", 0)
		menuItem(menu, 21, "全屏精确评分…", 0)
	} else {
		menuItem(menu, 10, "返回主窗口", 0)
		menuItem(menu, 0, "", 0x800)
		for i, s := range []string{"经典四键", "横向播放器", "竖向播放器", "悬浮图标 · 靠近展开"} {
			var flags uintptr
			if i == prefs.PlayerLayout {
				flags = 8
			}
			menuItem(menu, uintptr(i+1), s, flags)
		}
		if path != "" {
			menuItem(menu, 0, "", 0x800)
			fav := "收藏当前壁纸"
			if pathIndex(prefs.Favorites, path) >= 0 {
				fav = "取消收藏"
			}
			menuItem(menu, 11, fav, 0)
			menuItem(menu, 12, "快速评分…", 0)
			menuItem(menu, 13, "查看推荐解释…", 0)
		}
	}
	p, _ := cursorPoint()
	mini.popup = true
	defer func() { mini.popup = false }()
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(p.X), uintptr(p.Y), 0, mainWindow, 0)
	if id == 0 || !mini.active {
		return nil
	}
	if !rate && id <= 4 {
		return miniChangeLayout(int(id) - 1)
	}
	if !rate && id == 10 {
		showPanel()
		return nil
	}
	if path == "" || path != miniPhoto() {
		return nil
	}
	if rate {
		if id == 21 {
			return viewPhoto(path)
		}
		score := 0
		if id != 20 {
			if int(id) > len(scores) {
				return nil
			}
			score = scores[id-1]
		}
		return savePhotoRating(path, rating, score, id == 20)
	}
	switch id {
	case 11:
		return markFavorite(path)
	case 12:
		return miniMenu(true)
	case 13:
		return openTaste5(path)
	}
	return nil
}
