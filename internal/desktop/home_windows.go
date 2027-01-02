package desktop

import (
	"fmt"
	"time"
	"unsafe"
)

// Let Windows choose the maximum size for the current monitor.
// The rail and font metrics use logical px. Extra space goes to the photos.
var board = rect{Right: panelW, Bottom: panelH}

var setupBounds map[uintptr]rect

func homeClient() rect {
	var c rect
	if mainWindow != 0 {
		user.NewProc("GetClientRect").Call(mainWindow, uintptr(unsafe.Pointer(&c)))
	}
	c.Right = max(panelW, c.Right)
	c.Bottom = max(panelH, c.Bottom)
	return c
}
func homeResize(msg uint32, w, l uintptr) bool {
	if mini.active || mainWindow == 0 {
		return false
	}
	if msg == 0x24 && l != 0 { // WM_GETMINMAXINFO, include the current non-client frame.
		style, _, _ := user.NewProc("GetWindowLongW").Call(mainWindow, ^uintptr(15))
		if style&0x40000 == 0 {
			return false
		}
		size := rect{Right: panelW, Bottom: panelH}
		user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&size)), style, 0)
		m := *(**[5]point)(unsafe.Pointer(&l))
		m[3] = point{size.Right - size.Left, size.Bottom - size.Top}
		return true
	}
	if msg == wmSize && w != 1 && font != 0 && controlID(idOverview) != 0 {
		if next := homeClient(); next != board {
			board = next
			if flow.focus {
				moveHome(idFlowFocus, board.Right-60, 20, 40, 40)
				immersiveTools(true)
				user.NewProc("InvalidateRect").Call(mainWindow, 0, 0)
				return false
			}
			layoutHome()
			desk.count = 0
			layoutMonitors()
			user.NewProc("InvalidateRect").Call(mainWindow, 0, 0)
		}
	}
	return false
}
func rememberSetupBounds() {
	setupBounds = make(map[uintptr]rect)
	for _, h := range desk.setup {
		setupBounds[h] = flowControlRect(h)
	}
}

// Use the same client coordinates for painting, native children and invalidation.
// Keep comfortable row heights and give the remaining height to the folder list.
type settingsCenterLayout struct {
	left, right, top, bottom                  int32
	navRight, body, gap                       int32
	step, navStep, navHeader, saver, rotation int32
	footer                                    rect
}

func measureSettings(w, h, rail int32) settingsCenterLayout {
	extraW, extraH := max(0, w-rail-(panelW-184)), max(0, h-panelH)
	margin := 28 + min(20, extraW/60)
	left, right := rail+margin, w-margin
	top := int32(103) + min(24, extraH/14)
	bottom := h - 56 - min(16, extraH/18)
	navRight := left + 200 + min(96, extraW/10)
	gap := int32(16) + min(12, extraH/40)
	step := int32(53) + min(39, extraH/12)
	saver := bottom - 78 - min(40, extraH/13)
	footerTop := (bottom + h - 42) / 2
	return settingsCenterLayout{
		left: left, right: right, top: top, bottom: bottom, navRight: navRight,
		body: navRight + 20 + min(16, extraW/54), gap: gap,
		step: step, navStep: 50 + min(30, extraH/12), navHeader: 37 + min(18, extraH/18),
		saver: saver, rotation: saver - gap - 4*step,
		footer: rect{left, footerTop, right, footerTop + 42},
	}
}

func centerLayout() settingsCenterLayout {
	p := measureSettings(board.Right, board.Bottom, railWidth())
	if pane.child != 0 {
		w, h, _ := paneDimensions(pane.page)
		if p.right-p.body < w || p.bottom-p.top < h {
			// Keep the main rail and the path back to General. Give the
			// remaining width to the active settings sheet.
			p.left, p.right = railWidth()+12, board.Right-12
			p.body, p.top, p.bottom = p.left, 54, board.Bottom
		}
	}
	return p
}
func (p settingsCenterLayout) navTop(i int32) int32 {
	y := p.top + p.navHeader + i*p.navStep
	if i >= 3 {
		y += p.navHeader + 5
	}
	return y
}
func (p settingsCenterLayout) folderBottom() int32 { return p.rotation - p.gap }
func (p settingsCenterLayout) intervalY() int32    { return p.rotation + p.step/2 }
func positionSettings() {
	if !desk.settings {
		return
	}
	p := centerLayout()
	if p.body == p.left {
		moveHome(idSettingsBack, p.right-242, 12, 136, 36)
		showSettingsControls()
		positionSettingsPane(p)
		return
	}
	if pane.child != 0 {
		showSettingsControls()
	}
	width := p.navRight - p.left - 16
	for i := range settingsButtons {
		moveHome(settingsButton+uintptr(i), p.left+8, p.navTop(int32(i)), width, p.navStep-5)
	}
	moveHome(idWelcome, p.left+8, p.bottom-p.navStep-1, width, p.navStep-5)
	moveHome(idSave, p.right-136, p.top/2+5, 136, 36)
	moveHome(idSettingsBack, p.right-136, p.top/2+5, 136, 36)
	positionSettingsPane(p)
	moveHome(idBrowse, p.right-222, p.top+17, 134, 35)
	moveHome(idRemove, p.right-88, p.top+17, 72, 35)
	settingMove(folderList, p.body+20, p.top+61, p.right-p.body-41, p.folderBottom()-p.top-73)
	settingMove(timeEdit, p.right-137, p.intervalY()-11, 52, 23)
	for i, id := range []uintptr{idAuto, idDifferent, idIndependent} {
		moveHome(id, p.body+20, p.rotation+int32(i+1)*p.step+5, p.right-p.body-41, p.step-10)
	}
	middle := (p.saver + p.bottom) / 2
	moveHome(idPreview, p.right-243, middle-18, 108, 36)
	moveHome(idInstall, p.right-126, middle-18, 111, 36)
}
func homeGreeting(now time.Time) string {
	if now.Hour() < 5 || now.Hour() >= 18 {
		return tr("晚上好")
	}
	if now.Hour() < 12 {
		return tr("早上好")
	}
	return tr("下午好")
}
func homeHeader(dc uintptr) {
	now := time.Now()
	left := int32(2)
	date := fmt.Sprintf("%d 月 %d 日  ·  %s", now.Month(), now.Day(), tr([...]string{"周日", "周一", "周二", "周三", "周四", "周五", "周六"}[now.Weekday()]))
	if appearance.Language == 2 {
		date = now.Format("Mon, Jan 2")
	}
	label(dc, rect{left, 0, left + 25, 27}, "\ue8a9", desk.symbol, flowInk(), 1)
	label(dc, rect{left + 32, 0, left + 125, 28}, homeModeLabel(), boldFont, ink, 0x8000)
	label(dc, rect{left + 123, 0, left + 148, 27}, "⌄", font, flowInk(), 1)
	label(dc, rect{left + 4, 27, left + 156, 49}, date, smallFont, glassText(), 0x8000)
}
func homeCenter() int32 { return (hero.Left + hero.Right) / 2 }

// Copy only the part of the selected preview under a floating tab. Reuse
// the composited frame so controls and wallpaper crossfade together.
func homeOverlay(r rect) []byte {
	w, h := r.Right-r.Left, r.Bottom-r.Top
	if w < 1 || h < 1 || w*h > 10000 {
		return nil
	}
	p := make([]byte, w*h*4)
	for i := 0; i < len(p); i += 4 {
		p[i], p[i+1], p[i+2] = 56, 38, 24
	}
	if !privateMode() && !vaultLocked() {
		for i, area := range flowPanels() {
			c := &desk.previews[i]
			src := c.pixels
			if len(c.old) > 0 {
				src = c.blend
				if len(src) == 0 {
					src = c.old
				}
			}
			if c.w != area.Right-area.Left || c.h != area.Bottom-area.Top || len(src) != int(c.w*c.h*4) {
				continue
			}
			x0, x1 := max(r.Left, area.Left), min(r.Right, area.Right)
			if x1 <= x0 {
				continue
			}
			for y := max(r.Top, area.Top); y < min(r.Bottom, area.Bottom); y++ {
				k := 4 * ((y-area.Top)*c.w + x0 - area.Left)
				j := 4 * ((y-r.Top)*w + x0 - r.Left)
				copy(p[j:j+(x1-x0)*4], src[k:k+(x1-x0)*4])
			}
		}
	}
	return p
}

// A short tint transition acknowledges pointer entry without moving the
// control. Keyboard navigation and reduced-motion modes update immediately.
func homeHover(d drawItem, weight uintptr) uintptr {
	if flow.hot != d.Window || d.State&1 != 0 || flow.hover.IsZero() {
		return weight
	}
	elapsed := time.Since(flow.hover)
	if elapsed >= 150*time.Millisecond || !flowMotion() {
		return weight
	}
	flowWakeButton(d.Window)
	return weight * uintptr(transitionAmount(int(elapsed*320/(150*time.Millisecond)))) / 256
}
