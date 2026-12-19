package main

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

var hero = rect{201, 66, 939, 434}

type flowView struct {
	pair, focus, timing    bool
	hot                    uintptr
	pulse, hover, lastMove time.Time
	queue                  [flowQueueSize]deskPreview
	labels                 [flowQueueSize]string
}

var flow flowView

func flowReset() {
	if flow.timing && mainWindow != 0 {
		user.NewProc("KillTimer").Call(mainWindow, flowTimer)
	}
	glass.clear()
	systemPhotos = nil
	clearVeil()
	flow = flowView{}
	desk.previews = [3]deskPreview{}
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
}
func flowWake() {
	if !flow.timing && mainWindow != 0 && !mini.active {
		user.NewProc("SetTimer").Call(mainWindow, flowTimer, 24, 0)
		flow.timing = true
	}
}
func flowEvent(msg uint32, w, l uintptr) bool {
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
		glass.clear()
		systemPhotos = nil
		clearVeil()
	} // WM_SHOWWINDOW
	if msg == wmTimer && w == flowTimer {
		user.NewProc("KillTimer").Call(mainWindow, flowTimer)
		flow.timing = false
		visible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow)
		iconic, _, _ := user.NewProc("IsIconic").Call(mainWindow)
		if visible != 0 && iconic == 0 && !mini.active {
			user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x81)
		}
		return true
	}
	if mini.active {
		return false
	}
	if msg == 0x203 {
		p := point{int32(int16(l)), int32(int16(l >> 16))}
		if path := overviewPhotoAt(p); path != "" {
			refreshPanel()
			describeError(viewPhoto(path))
			return true
		}
	}
	if msg == 0x201 && !desk.settings && flow.pair && !flow.focus {
		x, y := int32(int16(l)), int32(int16(l>>16))
		for i, r := range flowPanels() {
			if x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom {
				desk.selected = flowPanelIndex(i)
				refreshPanel()
				return true
			}
		}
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
		if flow.hot != target || flow.focus && time.Since(flow.lastMove) > time.Second {
			flow.hot = target
			flow.hover = time.Now()
			user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x81)
		}
		flow.lastMove = time.Now()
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
	flow.lastMove = time.Now()
	for _, n := range deskLinks {
		deskShow(controlID(n.id), !on)
	}
	for _, id := range []uintptr{idHide, idMini} {
		deskShow(controlID(id), !on)
	}
	h := controlID(idFlowFocus)
	x, y := uintptr(882), uintptr(81)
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
		x, y = 900, 20
		setText(h, tr("退出沉浸"))
	} else {
		setText(h, tr("沉浸查看"))
		showDeskPage(false)
	}
	user.NewProc("SetWindowPos").Call(h, 0, x, y, 40, 40, 4|swpNoActivate|swpShow)
	immersiveTools(on)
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
	case idFlowAdd:
		if !privateMode() {
			return true, browseFolder()
		}
	case idFlowLibrary:
		return deskCommand(idLibrary)
	case idFlowTheme:
		next := appearance
		if darkUI {
			next.Theme = 1
		} else {
			next.Theme = 2
		}
		// Preserve a pending language change until the next launch.
		var saved appearanceSettings
		if readJSON("appearance.json", &saved) == nil {
			next.Language = saved.Language
		}
		if err := atomicJSON(dataPath("appearance.json"), next); err != nil {
			return true, err
		}
		appearance.Theme = next.Theme
		repaintTheme()
	case idFlowPair:
		flow.pair = !flow.pair && len(displays.screens) > 1
		refreshPanel()
	case idFlowFocus:
		if !privateMode() {
			flowFocus(!flow.focus)
		}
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
	}
}
func flowPrepare() {
	paths := flowUpcoming()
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
}
func flowPanels() []rect {
	if flow.focus {
		return []rect{{0, 0, panelW, panelH}}
	}
	if !flow.pair {
		return []rect{hero}
	}
	n := min(3, len(displays.screens)-desk.offset)
	if n < 2 {
		return []rect{hero}
	}
	r := make([]rect, n)
	for i := range r {
		r[i] = rect{hero.Left + int32(i*744/n), hero.Top, hero.Left + int32((i+1)*744/n) - 6, hero.Bottom}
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
	if flow.hot != 0 {
		if p, ok := cursorPoint(); !ok || !windowBounds(flow.hot).contains(p) {
			flow.hot = 0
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
	r = flowInset(r, 3)
	user.NewProc("DrawFocusRect").Call(dc, uintptr(unsafe.Pointer(&r)))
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
