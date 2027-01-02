package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

const (
	idFlowAdd = 4600 + iota
	idFlowTheme
	idFlowFocus
	idFlowLock
	idFlowPair
	idFlowLibrary
	idFlowTile
	flowTimer = 7753
)

const (
	idFlowExclude = 4625
	idFlowDelete  = 4626
	idHomeRate    = 30180
	idHomeExif    = 30181
)

var hero = rect{201, 112, 939, 480}

type flowView struct {
	toolOrigin             point
	exposureHover          rect
	update                 homeUpdate
	shots                  [3]homeShot
	pointer                point
	pointerKnown           bool
	panelFrame             bool
	buttonFrames           map[uintptr]bool
	press                  overviewPress
	hidden                 bool
	pair, focus, timing    bool
	hot                    uintptr
	pulse, hover, lastMove time.Time
	queue                  [flowQueueSize]deskPreview
	labels                 [flowQueueSize]string
}

var flow flowView

// Only the UI goroutine owns these frames. In-flight decoders publish to
// their own buffered channels, so dropping a view never blocks a worker.
func flowDropFrames() {
	flow.press = overviewPress{}
	flow.update = homeUpdate{}
	flow.shots = [3]homeShot{}
	flow.exposureHover = rect{}
	clear(flow.buttonFrames)
	flow.panelFrame = false
	glass.clear()
	systemPhotos = nil
	clearVeil()
	desk.previews = [3]deskPreview{}
	flow.queue = [flowQueueSize]deskPreview{}
}
func flowReset() {
	if flow.timing && mainWindow != 0 {
		user.NewProc("KillTimer").Call(mainWindow, flowTimer)
	}
	flowDropFrames()
	flow = flowView{}
}
func flowClearLabels() {
	if mainWindow == 0 {
		return
	}
	for i := range flow.labels {
		c := controlID(idFlowTile + uintptr(i))
		user.NewProc("EnableWindow").Call(c, 0)
		setText(c, tr("等待壁纸"))
	}
	setText(controlID(idPickStar), tr("收藏此屏"))
	flowSetCaption(idRotationSource, tr("轮换来源"))
	flowSetCaption(idSourceAction, tr("已隐藏"))
}
func flowWake() {
	flow.panelFrame = true
	flowSchedule()
}
func flowWakeButton(h uintptr) {
	if flow.buttonFrames == nil {
		flow.buttonFrames = make(map[uintptr]bool)
	}
	flow.buttonFrames[h] = true
	flowSchedule()
}
func flowSchedule() {
	if !flow.timing && mainWindow != 0 && !mini.active {
		user.NewProc("SetTimer").Call(mainWindow, flowTimer, 24, 0)
		flow.timing = true
	}
}
func flowEvent(msg uint32, w, l uintptr) bool {
	if homeResize(msg, w, l) {
		return true
	}
	// Commands, WM_CANCELMODE, a title-bar press, right-click or deactivation
	// end the two-press fallback before another photo can be selected.
	if msg == wmCommand || msg == 0x1f || msg == 0xa1 || msg == 0x204 || msg == 6 && w&0xffff == 0 {
		flow.press = overviewPress{}
	}
	if msg == immersiveTheme {
		if appearance.Theme == 3 && immersiveDark() != darkUI {
			repaintTheme()
		}
		return true
	}
	if msg == wmTimer && w == wallpaperTimer {
		checkSystemPhotos()
		return true
	}
	if msg == 6 && w&0xffff != 0 || msg == 0x18 && w != 0 || msg == 0x1a && w == 20 || msg == 0x7e {
		wallpaperChanged()
	}
	if msg == 6 {
		redrawBehindPopup()
	} // WM_ACTIVATE
	if msg == 0x18 && w == 0 {
		flowDropFrames()
		reclaimPanelMemory()
	} // WM_SHOWWINDOW
	if msg == wmTimer && w == flowTimer {
		user.NewProc("KillTimer").Call(mainWindow, flowTimer)
		flow.timing = false
		visible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow)
		iconic, _, _ := user.NewProc("IsIconic").Call(mainWindow)
		if visible != 0 && iconic == 0 && !mini.active {
			pollHomeImages()
			if flow.panelFrame {
				redrawBehindPopup()
			} else {
				for h := range flow.buttonFrames {
					homeButtonDamage(h)
				}
			}
		}
		flow.panelFrame = false
		clear(flow.buttonFrames)
		return true
	}
	if mini.active {
		return false
	}
	if msg == wmCommand && l != 0 && !vaultLocked() && w>>16 == 0 {
		if w == idAskLibrary {
			describeError(openQuickSearch())
			return true
		}
		for i, link := range deskLinks[:len(homeGroups)] {
			if w == link.id && (i == 1 || i == 3) {
				section := i / 2
				id := []uintptr{idLibrary, idCullHub}[section]
				if photoUI.last[section] != 0 {
					id = photoUI.last[section]
				}
				describeError(photoUI.show(id, true))
				return true
			}
			if w == link.id && primarySlot(i) && appearance.CompactRail {
				if picked := homePopup(link.id, i); picked != 0 {
					describeError(command(picked))
				}
				return true
			}
		}
	}
	// Windows can send synthetic mouse moves after a control hides under
	// the pointer. Only genuine movement should wake the player again.
	moved := false
	if msg == 0x200 || msg == 0x20 && l&0xffff == 1 {
		p, ok := cursorPoint()
		moved = !ok || !flow.pointerKnown || p != flow.pointer
		flow.pointer, flow.pointerKnown = p, ok
	}
	if !flow.focus && (moved || msg == 0x100 || msg == 0x201 || msg == 0x18 && w != 0) {
		flow.lastMove = time.Now()
		setDeckHidden(false)
	}
	if moved && appearance.ExposureMode == 1 {
		checkExposureHover()
	}
	if msg == 0x201 || msg == 0x203 {
		p := point{int32(int16(l)), int32(int16(l >> 16))}
		// Use input timestamps, even if painting or decoding delayed dispatch.
		tick, _, _ := user.NewProc("GetMessageTime").Call()
		return overviewClick(p, uint32(tick), msg == 0x203, viewPhotoAt)
	}
	if msg == 0x100 && w == 27 && flow.focus {
		flowFocus(false)
		return true
	}
	if msg == 0x20 && l&0xffff == 1 {
		target := w
		if target == mainWindow {
			target = 0
		}
		if flow.hot != target || flow.focus && moved && time.Since(flow.lastMove) > time.Second {
			homeButtonDamage(flow.hot)
			flow.hot = target
			flow.hover = time.Now()
			homeButtonDamage(target)
			if flow.focus || desk.settings {
				redrawBehindPopup()
			} else if showHomeQueue() {
				homeDamage(homeNoteBounds())
			}
		}
		if moved {
			flow.lastMove = time.Now()
		}
	}
	return false
}
func flowHot(d drawItem) bool {
	return d.State&1 != 0 || d.State&0x210 == 0x10 || (flow.hot != 0 && flow.hot == d.Window)
}
func flowFocus(on bool) {
	if flow.focus == on {
		return
	}
	flow.focus = on
	flow.toolOrigin = point{}
	flow.lastMove = time.Now()
	appearance.Home.Rail.place(!on && !hideHomeRail())
	deskShow(controlID(idRailToggle), !on && !hideHomeRail())
	for _, id := range []uintptr{idHide, idMini} {
		deskShow(controlID(id), !on)
	}
	h := controlID(idFlowFocus)
	x, y := uintptr(hero.Right-56), uintptr(hero.Top+12)
	if on {
		for _, c := range desk.overview {
			if c != h {
				deskShow(c, false)
			}
		}
		for _, c := range desk.cards {
			deskShow(c, false)
		}
		for _, id := range []uintptr{idPrevScreen, idMoreScreen, idFlowPair} {
			deskShow(controlID(id), false)
		}
		x, y = uintptr(board.Right-60), 20
		setText(h, tr("退出沉浸"))
	} else {
		setText(h, tr("沉浸查看"))
		showDeskPage(false)
	}
	user.NewProc("SetWindowPos").Call(h, 0, x, y, 40, 40, 4|swpNoActivate|swpShow)
	immersiveTools(on)
	if !on {
		flow.toolOrigin = point{}
		layoutPhotoTools(flowPanels())
		layoutTransport()
	}
	if on {
		user.NewProc("SetFocus").Call(mainWindow)
	} else {
		user.NewProc("SetFocus").Call(h)
	}
	refreshPanel()
}
func flowSlot() int {
	if mirrorMode() {
		return 0
	}
	return desk.selected
}
func flowLocked() bool { return !privateMode() && wall != nil && wall.locks[flowSlot()] != "" }
func flowCommand(id uintptr) (bool, error) {
	if handled, err := navCommand(id); handled {
		return true, err
	}
	if flow.focus && (id == 2 || id == idMini) {
		flowFocus(false)
		return id == 2, nil
	}
	if id == idFlowPair && len(displays.screens)-desk.offset < 2 {
		return true, nil
	}
	if id >= idFlowTile && id < idFlowTile+flowQueueSize {
		if privateMode() {
			return true, nil
		}
		idx := int(id - idFlowTile)
		paths := flowUpcoming()
		if idx >= len(paths) || paths[idx] != flow.labels[idx] {
			refreshPanel()
			return true, nil
		}
		if err := flowJump(idx); err != nil {
			return true, err
		}
		if rotating() {
			return true, setRotationTimer()
		}
		return true, nil
	}
	switch id {
	case idHomeFullscreen:
		return true, openHomeFullscreen()
	case idFlowAdd:
		if !privateMode() {
			return true, browseFolder()
		}
	case idFlowLibrary:
		return deskCommand(idLibrary)
	case idFlowTheme:
		next := appearance
		next.Minimal = false
		if darkUI {
			next.choosePreset(1)
		} else {
			next.choosePreset(0)
		}
		// Preserve a pending language change until the next launch.
		var saved appearanceSettings
		if readJSON("appearance.json", &saved) == nil {
			next.Language = saved.Language
		}
		if err := atomicJSON(dataPath("appearance.json"), next); err != nil {
			return true, err
		}
		appearance.Theme, appearance.Preset = next.Theme, next.Preset
		glass.clear()
		appearance.Minimal = false
		repaintTheme()
	case idFlowPair:
		flow.pair = !flow.pair && len(displays.screens) > 1
		layoutPairActions()
		refreshPanel()
	case idFlowFocus:
		if !privateMode() {
			flowFocus(!flow.focus)
		}
	case idHomeRate:
		return true, rateSelectedPreview(pickRating)
	case idHomeExif:
		path, err := selectedPreviewPath(desk.selected)
		if err != nil || path == "" {
			return true, err
		}
		return true, openStudioSequence(path, idPhotoData, homeSequence(path, flowSlot()))
	case idFlowExclude, idFlowDelete:
		return true, homePhotoAction(id, albumConfirm)
	case idFlowLock:
		if !privateMode() {
			return true, lockScreen(flowSlot())
		}
	default:
		return false, nil
	}
	return true, nil
}
func flowCaption(path string) string {
	return strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
}
func flowSetCaption(id uintptr, value string) {
	if h := controlID(id); h != 0 && editText(h) != value {
		setText(h, value)
		if id == idFlowExclude || id == idFlowDelete || id == idHomeRate || id == idHomeExif {
			desk.actionTips.update(h)
		}
		homeButtonDamage(h)
	}
}
func flowPrepare() {
	sourceCaptions()
	var paths []string
	if showHomeQueue() {
		paths = flowUpcoming()
	}
	for i := range flow.labels {
		path := ""
		if i < len(paths) {
			path = paths[i]
		}
		if path != flow.labels[i] {
			var enable uintptr
			if path != "" {
				enable = 1
			}
			user.NewProc("EnableWindow").Call(controlID(idFlowTile+uintptr(i)), enable)
			flow.labels[i] = path
			homeButtonDamage(controlID(idFlowTile + uintptr(i)))
			text := tr("等待壁纸")
			if path != "" {
				text = fmt.Sprintf("%d · %s", i+1, flowCaption(path))
			}
			flowSetCaption(idFlowTile+uintptr(i), text)
		}
	}
	star := tr("收藏此屏")
	if p := flowPath(desk.selected); p != "" && pathIndex(prefs.Favorites, p) >= 0 {
		star = tr("移除收藏")
	}
	flowSetCaption(idPickStar, star)
	lock := tr("锁定此屏")
	if flowLocked() {
		lock = tr("解锁此屏")
	}
	flowSetCaption(idFlowLock, lock)
	screen := desk.selected + 1
	flowSetCaption(idHomeRate, fmt.Sprintf(iqText("给显示器 %d 的照片评分", "Rate photo on display %d"), screen))
	flowSetCaption(idHomeExif, fmt.Sprintf(iqText("查看显示器 %d 的拍摄参数", "View EXIF on display %d"), screen))
	flowSetCaption(idFlowExclude, fmt.Sprintf(iqText("排除显示器 %d 的壁纸 · 保留原图", "Exclude wallpaper on display %d · Keep file"), screen))
	flowSetCaption(idFlowDelete, fmt.Sprintf(iqText("删除显示器 %d 的壁纸 · 移到拾景回收站", "Delete wallpaper on display %d · Move to app recycle bin"), screen))
}
func flowPanels() []rect {
	if flow.focus {
		return []rect{board}
	}
	if !flow.pair {
		return []rect{hero}
	}
	n := min(3, len(displays.screens)-desk.offset)
	if n < 2 {
		return []rect{hero}
	}
	r := make([]rect, n)
	weights := [3]int32{100, 100, 100}
	var sum int32
	for i := range r {
		slot := flowPanelIndex(i)
		if appearance.PanelRatio == 1 && slot == desk.selected {
			weights[i] = 170
		}
		if appearance.PanelRatio == 2 {
			size := renderDisplay(displays.screens[slot])
			if size.valid() {
				weights[i] = min(220, max(50, int32(100*size.w/size.h)))
			}
		}
		sum += weights[i]
	}
	const floor = 230
	left := hero.Left
	for i := range r {
		room := hero.Right + 6 - left - int32(n-i)*floor
		width := floor + room*weights[i]/sum
		r[i] = rect{left, hero.Top, left + width - 6, hero.Bottom}
		left += width
		sum -= weights[i]
	}
	return r
}
func flowPanelIndex(i int) int {
	if flow.pair && !flow.focus && len(displays.screens)-desk.offset > 1 {
		return desk.offset + i
	}
	return desk.selected
}
func flowInset(r rect, n int32) rect { return rect{r.Left + n, r.Top + n, r.Right - n, r.Bottom - n} }
func flowCheckHover() {
	if appearance.ExposureMode == 1 {
		checkExposureHover()
	}
	if flow.hot != 0 {
		if p, ok := cursorPoint(); !ok || !windowBounds(flow.hot).contains(p) {
			homeButtonDamage(flow.hot)
			flow.hot = 0
			if !flow.focus && !desk.settings && showHomeQueue() {
				homeDamage(homeNoteBounds())
			}
		}
	}
}
func flowProgress() (string, float64) {
	if !rotating() || nextChange.IsZero() || !nextChange.After(rotationStart) {
		return "—", 0
	}
	left := max(0, int(time.Until(nextChange).Seconds()+0.999))
	return fmt.Sprintf("%02d:%02d", left/60, left%60), min(1, max(0, float64(time.Until(nextChange))/float64(nextChange.Sub(rotationStart))))
}
func flowFocusFade() int {
	if !flow.focus || time.Since(flow.lastMove) < 2*time.Second {
		return 255
	}
	if !flowMotion() {
		return 0
	}
	return max(0, 255-int((time.Since(flow.lastMove)-2*time.Second)/time.Millisecond))
}
func flowFocusRing(dc uintptr, r rect) {
	// A light and a dark contour keep keyboard focus visible on both
	// filled and outline buttons, including controls over a photograph.
	if min(r.Right-r.Left, r.Bottom-r.Top) >= 16 && drawSmooth(dc, func(g uintptr) bool {
		return fillRoundPath(g, flowInset(r, 2), 7, 0xfefefe, true) &&
			fillRoundPath(g, flowInset(r, 3), 6, 0x2259ac, true)
	}) {
		return
	}
	r = flowInset(r, 3)
	user.NewProc("DrawFocusRect").Call(dc, uintptr(unsafe.Pointer(&r)))
}

type overviewPress struct {
	at   point
	tick uint32
	slot int
	path string
}

func (first overviewPress) matches(next overviewPress, native bool) bool {
	if first.path == "" {
		return native
	}
	// A rotation or a change of tile must not turn two different photos
	// into one gesture, even when Windows recognized a double-click.
	if first.path != next.path || first.slot != next.slot {
		return false
	}
	if native {
		return true
	}
	interval, _, _ := user.NewProc("GetDoubleClickTime").Call()
	// Two ordinary presses can be delivered instead of WM_LBUTTONDBLCLK
	// when the pointer moves a few pixels between clicks on a large photo.
	within := func(delta int32, metric uintptr) bool {
		size, _, _ := user.NewProc("GetSystemMetrics").Call(metric)
		return absMini(delta) <= max(6, int32(size)/2)
	}
	return next.tick-first.tick <= uint32(interval) &&
		within(next.at.X-first.at.X, 36) && within(next.at.Y-first.at.Y, 37)
}

func overviewClick(p point, tick uint32, native bool, open func(string, rect) error) bool {
	first, selected := flow.press, desk.selected
	flow.press = overviewPress{}
	path := overviewPhotoAt(p)
	if path == "" {
		return false
	}
	next := overviewPress{p, tick, desk.selected, path}
	if selected != desk.selected && mainWindow != 0 {
		user.NewProc("InvalidateRect").Call(mainWindow, 0, 0)
	}
	if !first.matches(next, native) {
		flow.press = next
		return true
	}
	// The tile identifies the photo, not the monitor to cover. Translate
	// the event position before opening, without following later mouse moves.
	describeError(open(path, clickScreen(mainWindow, p)))
	return true
}

func clickScreen(h uintptr, p point) rect {
	if ok, _, _ := user.NewProc("ClientToScreen").Call(h, uintptr(unsafe.Pointer(&p))); ok == 0 {
		p, _ = cursorPoint()
	}
	return fullScreenAt(p)
}

func overviewPhotoAt(p point) string {
	if desk.settings || mini.active || privateMode() || vaultLocked() {
		return ""
	}
	for i, r := range flowPanels() {
		if !r.contains(p) {
			continue
		}
		idx := flowPanelIndex(i)
		path := flowPath(idx)
		if path == "" || vaultHidden(path) {
			return ""
		}
		desk.selected = idx
		return path
	}
	return ""
}
