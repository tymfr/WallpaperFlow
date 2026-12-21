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
func settingsOrigin() (int32, int32) {
	return (board.Right - panelW + railWidth() - 184) / 2, (board.Bottom - panelH) / 2
}
func positionSettings() {
	dx, dy := settingsOrigin()
	for _, h := range desk.setup {
		if r, ok := setupBounds[h]; ok {
			user.NewProc("SetWindowPos").Call(h, 0, uintptr(r.Left+dx), uintptr(r.Top+dy), 0, 0, 4|swpNoActivate|swpNoSize)
		}
	}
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
