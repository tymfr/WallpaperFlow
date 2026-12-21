package desktop

import (
	"syscall"
	"time"
	"unsafe"

	"photo-rotator/internal/art"
)

const (
	miniW          = art.PlayerWidth
	miniH          = art.PlayerHeight
	miniSize       = art.KeySize
	miniHoverTimer = 5
)

type playerButton struct {
	id   uintptr
	left int32
	icon int
}

var playerKeys = []playerButton{
	{idPrev, 17, art.Previous},
	{idStart, art.PlayerPlayCenter - miniSize/2, art.Pause},
	{idNext, 125, art.Next},
	{idPeek, 179, art.Preview},
}

var mini struct {
	expanded, popup, maximized bool
	floatingAnchor             rect
	changeAt                   time.Time
	actions                    [2]uintptr
	active                     bool
	full, last                 rect
	style                      uintptr
	normalControls             map[uintptr]rect
	hot                        uintptr
	buttonTips
	skin   art.PlayerSkin
	pixels map[playerDrawing][]uint32
}

func windowBounds(h uintptr) rect {
	var r rect
	user.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&r)))
	return r
}

func fitWindow(r, work rect) rect {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	x := max(work.Left, min(r.Left, work.Right-w))
	y := max(work.Top, min(r.Top, work.Bottom-h))
	return rect{x, y, x + w, y + h}
}

func playerKey(id uintptr) (playerButton, bool) {
	if mini.active && prefs.PlayerLayout != miniClassic {
		for _, k := range miniActions {
			if k.id == id {
				return k, true
			}
		}
	}
	for _, k := range playerKeys {
		if k.id == id {
			return k, true
		}
	}
	return playerButton{}, false
}

func childID(h uintptr) uintptr {
	id, _, _ := user.NewProc("GetDlgCtrlID").Call(h)
	return id
}

func rememberControls() {
	mini.normalControls = make(map[uintptr]rect)
	child, _, _ := user.NewProc("GetWindow").Call(mainWindow, 5)
	for child != 0 {
		r := windowBounds(child)
		user.NewProc("MapWindowPoints").Call(0, mainWindow, uintptr(unsafe.Pointer(&r)), 2)
		mini.normalControls[child] = r
		child, _, _ = user.NewProc("GetWindow").Call(child, 2)
	}
}

func placeControls() {
	for child, r := range mini.normalControls {
		if mini.active {
			k, ok := playerKey(childID(child))
			if !ok || miniCollapsed() {
				user.NewProc("ShowWindow").Call(child, 0)
				continue
			}
			r = miniKeyBounds(k)
		}
		user.NewProc("SetWindowPos").Call(child, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 4|swpNoActivate|swpShow)
	}
	miniActionControls()
}

func setMiniMode(active bool) {
	if mini.active == active {
		return
	}
	dock.detach()
	if iconic, _, _ := user.NewProc("IsIconic").Call(mainWindow); iconic != 0 {
		user.NewProc("ShowWindow").Call(mainWindow, 9)
	}
	if active {
		mini.maximized = homeMaximized()
		if mini.maximized {
			user.NewProc("ShowWindow").Call(mainWindow, 9)
		}
	}
	wasVisible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow)
	r := windowBounds(mainWindow)
	center := point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2}
	if wasVisible == 0 && active {
		if p, ok := cursorPoint(); ok {
			center = p
		}
	}
	work, ok := monitorWork(center)
	if !ok {
		return
	}
	if active {
		r = mini.last
		mini.expanded = false
		w, h := miniDimensions()
		if r.Right > r.Left {
			saved := point{r.Left, r.Top}
			if savedWork, ok := monitorWork(saved); ok && savedWork.contains(saved) {
				work = savedWork
			}
		}
		if r.Right == r.Left || !work.contains(point{r.Left, r.Top}) {
			x, y := center.X-w/2, center.Y-h/2
			if wasVisible == 0 {
				x, y = work.Right-w-24, work.Bottom-h-24
			}
			r = rect{x, y, x + w, y + h}
		}
		r.Right, r.Bottom = r.Left+w, r.Top+h
	} else {
		mini.last = r
		if mini.expanded && mini.floatingAnchor != (rect{}) {
			mini.last = mini.floatingAnchor
		}
		r = mini.full
		if !work.contains(point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2}) {
			w, h := r.Right-r.Left, r.Bottom-r.Top
			r = rect{center.X - w/2, center.Y - h/2, center.X - w/2 + w, center.Y - h/2 + h}
		}
	}
	applyPlayerLayout(active, fitWindow(r, work))
	show := uintptr(5)
	if !active && mini.maximized {
		show = 3
		mini.maximized = false
	}
	user.NewProc("ShowWindow").Call(mainWindow, show)
	user.NewProc("SetForegroundWindow").Call(mainWindow)
	user.NewProc("SetFocus").Call(mainWindow)
	refreshPanel()
}

func applyPlayerLayout(active bool, r rect) {
	hideMiniPreview()
	miniExtra.wheel = 0
	miniExtra.lastPress = time.Time{}
	if active {
		if flow.focus {
			flowFocus(false)
		}
		mini.full = windowBounds(mainWindow)
		mini.style, _, _ = user.NewProc("GetWindowLongW").Call(mainWindow, ^uintptr(15))
		rememberControls()
	}
	user.NewProc("ShowWindow").Call(mainWindow, 0)
	mini.active = active
	mini.expanded = false
	mini.floatingAnchor = rect{}
	mini.changeAt = time.Time{}
	mini.hot = 0
	style, order := mini.style&^wsVisible, notTopMost
	if active {
		style, order = wsPopup|0x02000000, topMost
		mini.pixels = make(map[playerDrawing][]uint32)
		mini.skin = miniSkin()
		installPlayerTips()
	} else {
		mini.pixels = nil
		user.NewProc("KillTimer").Call(mainWindow, miniHoverTimer)
		if mini.tooltip != 0 {
			user.NewProc("DestroyWindow").Call(mini.tooltip)
			mini.tooltip = 0
			mini.tips = nil
		}
	}
	user.NewProc("SetWindowLongW").Call(mainWindow, ^uintptr(15), style)
	placeControls()
	if !active {
		showDeskPage(desk.settings)
	}
	user.NewProc("SetWindowPos").Call(mainWindow, order, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x20|swpNoActivate)
	applyMiniFrame()
}

// The button names remain available to screen readers, and hovering shows a tooltip.
type tipInfo struct {
	size, flags    uint32
	owner, id      uintptr
	bounds         rect
	instance       uintptr
	text           *uint16
	data, reserved uintptr
}

type buttonTips struct {
	tooltip uintptr
	tips    map[uintptr]*uint16
}

// Keep the UTF-16 labels alive for the lifetime of the owned tooltip HWND.
func newButtonTips() buttonTips {
	syscall.NewLazyDLL("comctl32.dll").NewProc("InitCommonControls").Call()
	h, err := createWindow(0x88, "tooltips_class32", "", wsPopup|3, 0, 0, 0, 0, mainWindow, 0)
	if err != nil {
		return buttonTips{}
	}
	return buttonTips{tooltip: h, tips: map[uintptr]*uint16{}}
}

func installPlayerTips() {
	mini.buttonTips = newButtonTips()
	for child := range mini.normalControls {
		if _, ok := playerKey(childID(child)); ok {
			updatePlayerTip(child)
		}
	}
}

func updatePlayerTip(child uintptr) { mini.buttonTips.update(child) }

func (b buttonTips) update(child uintptr) {
	if b.tooltip == 0 || child == 0 {
		return
	}
	text := wide(editText(child))
	msg := uintptr(0x432) // TTM_ADDTOOLW
	if b.tips[child] != nil {
		msg = 0x439 // TTM_UPDATETIPTEXTW
	}
	b.tips[child] = text
	t := tipInfo{owner: mainWindow, id: child, flags: 0x11, text: text}
	// The v2 structure works with both classic and themed common controls.
	t.size = uint32(unsafe.Offsetof(t.reserved))
	user.NewProc("SendMessageW").Call(b.tooltip, msg, 0, uintptr(unsafe.Pointer(&t)))
}

func setHotPlayerButton(child uintptr) {
	if child == mini.hot {
		return
	}
	if mini.hot != 0 {
		user.NewProc("InvalidateRect").Call(mini.hot, 0, 0)
	}
	hideMiniPreview()
	mini.hot = child
	if child != 0 {
		if childID(child) == idPeek {
			miniExtra.hoverAt = time.Now()
		}
		user.NewProc("InvalidateRect").Call(child, 0, 0)
		user.NewProc("SetTimer").Call(mainWindow, miniHoverTimer, 70, 0)
	} else {
		user.NewProc("KillTimer").Call(mainWindow, miniHoverTimer)
	}
}

type playerDrawing struct {
	icon                       int
	hot, down, disabled, focus bool
}

func miniSkin() art.PlayerSkin {
	return art.PlayerSkin{
		Size: miniExtra.size, Light: miniExtra.light,
		Glow: !appearance.NoGlow && !privateMode(), Accent: uint32(flowAccent()),
	}
}

// Color may change even while paused. Keep at most one palette cached and
// invalidate all five HWNDs together when its shared background changes.
func syncMiniSkin() {
	next := miniSkin()
	if mini.skin == next {
		return
	}
	clear(mini.pixels)
	mini.skin = next
	if mainWindow != 0 && mini.active {
		user.NewProc("RedrawWindow").Call(mainWindow, 0, 0, 0x81)
	}
}

func drawPlayer(dc uintptr, k playerButton, state uint32, hot bool) {
	syncMiniSkin()
	if prefs.PlayerLayout != miniClassic {
		paintMiniModern(dc, k, state, hot)
		return
	}
	icon := k.icon
	if icon == art.Pause && !rotating() {
		icon = art.Play
	}
	key := playerDrawing{
		icon: icon, hot: hot, down: state&1 != 0, disabled: state&4 != 0,
		focus: state&0x10 != 0 && state&0x200 == 0, // ODS_FOCUS without ODS_NOFOCUSRECT
	}
	data := mini.pixels[key]
	r := miniKeyBounds(k)
	x, y, w, h := int(r.Left), int(r.Top), int(r.Right-r.Left), int(r.Bottom-r.Top)
	if icon == 0 {
		x, y, w, h = 0, 0, int(scaled(miniW)), int(scaled(miniH))
	}
	if data == nil {
		data = mini.skin.Pixels(x, y, w, h, icon, key.hot, key.down, key.disabled, key.focus)
		mini.pixels[key] = data
	}
	info := [10]int32{40, int32(w), -int32(h), 1 | 32<<16}
	gdi.NewProc("SetDIBitsToDevice").Call(dc, 0, 0, uintptr(w), uintptr(h), 0, 0, 0, uintptr(h), uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&info)), 0)
	if icon == 0 {
		paintMiniProgress(dc)
	}
}
