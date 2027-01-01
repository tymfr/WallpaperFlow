package desktop

import (
	"time"
	"unsafe"
)

// Keep the changing parts of the home page independent from its photo surfaces.
type homeUpdate struct {
	day         int
	revision    uint64
	note        string
	ink, accent uintptr
	clock       string
	faded, low  bool
}

func homeUpdateState() homeUpdate {
	s := homeUpdate{day: time.Now().YearDay(), revision: catalogRevision(), accent: flowAccent(), low: productLowEffects()}
	if flow.focus {
		s.faded = flowFocusFade() == 0
	} else if showHomeQueue() && !desk.settings {
		s.note, s.ink = homeQueueNote()
	}
	if !desk.settings && (flow.focus && !s.faded || !flow.focus && !flow.hidden && !flowLocked()) {
		s.clock, _ = flowProgress()
	}
	return s
}

func homeDamage(r rect) {
	// RDW_INVALIDATE | RDW_NOCHILDREN. The Win32 buttons have independent surfaces.
	user.NewProc("RedrawWindow").Call(mainWindow, uintptr(unsafe.Pointer(&r)), 0, 0x41)
}

func homeButtonDamage(h uintptr) {
	if h != 0 && belongs(mainWindow, h) && h != mainWindow {
		user.NewProc("InvalidateRect").Call(h, 0, 0)
	}
}

func homeNoteBounds() rect {
	return rect{hero.Left + 89, hero.Bottom + 5, hero.Right - 246, hero.Bottom + 39}
}

// A regular clock tick must never invalidate the whole window and all child HWNDs.
// Wallpaper changes, transitions, appearance changes and layout have their own events.
func refreshHomeTick() {
	flowCheckHover()
	if desk.settings {
		sx, sy := settingsOrigin()
		homeDamage(rect{sx + 211, sy + 601, sx + 932, sy + 646})
		return
	}
	if !flow.focus {
		flowSetCaption(idBriefCloud20, briefCloudLabel20())
		flowPrepare()
	}
	prev := flow.update
	now := homeUpdateState()
	flow.update = now
	if prev.day != now.day {
		homeButtonDamage(controlID(idHomeMode))
	}
	if prev.accent != now.accent || prev.low != now.low || prev.faded != now.faded || (len(veil.pixels) > 0) != popupInFront() {
		redrawBehindPopup()
		return
	}
	if len(veil.pixels) > 0 {
		return
	}
	for i, r := range flowPanels() {
		if desk.previews[i].file != wallpaperImage(flowPanelIndex(i)) {
			redrawBehindPopup()
			return
		}
		if prev.revision != now.revision {
			if flow.focus && !now.faded {
				homeDamage(rect{20, 20, 160, 65})
			} else if !flow.focus && !flow.hidden && !appearance.Home.Simple {
				homeDamage(homeExposureArea(r))
			}
			if desk.previews[i].pixels == nil {
				homeDamage(r)
			}
		}
	}
	if prev.note != now.note || prev.ink != now.ink {
		homeDamage(homeNoteBounds())
	}
	if prev.clock != now.clock {
		if flow.focus {
			homeDamage(rect{board.Right - 196, board.Bottom - 95, board.Right - 26, board.Bottom - 48})
		} else if !flow.hidden {
			homeDamage(rect{homeCenter() + deckHalf + 7, hero.Bottom - 88, hero.Right - 22, hero.Bottom - 17})
			homeDamage(rect{hero.Left + 19, hero.Bottom - 12, hero.Right - 19, hero.Bottom - 5})
		}
	}
}

// Owner-drawn buttons can receive WM_DRAWITEM independently of WM_PAINT.
// Compose the backdrop, photo, text and focus indicator before showing any of them.
func paintHomeButton(d drawItem) bool {
	draw := func(item drawItem) bool { return veilButton(item) || drawDeskControl(item) }
	w, h := d.Bounds.Right, d.Bounds.Bottom
	if veil.composing || d.Type != 4 || d.Bounds.Left != 0 || d.Bounds.Top != 0 || w <= 0 || h <= 0 {
		return draw(d)
	}
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(d.DC)
	if mem == 0 {
		return draw(d)
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(d.DC, uintptr(w), uintptr(h))
	if bmp == 0 {
		return draw(d)
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	if old == 0 {
		return draw(d)
	}
	defer gdi.NewProc("SelectObject").Call(mem, old)
	target := d.DC
	d.DC = mem
	if !draw(d) {
		return false
	}
	gdi.NewProc("BitBlt").Call(target, 0, 0, uintptr(w), uintptr(h), mem, 0, 0, 0xcc0020)
	return true
}

// Poll the buffered decoder results without repainting placeholders every 24 ms.
// Requests that could not get a decoder slot retry here too.
func pollHomeImages() {
	if !desk.settings && !flow.focus && !flow.hidden && !appearance.Home.Simple && !privateMode() && !vaultLocked() {
		for i, panel := range flowPanels() {
			shot := &flow.shots[i]
			if shot.path != "" && (appearance.ExposureMode == 2 || appearance.HideExposure == 15 || vaultHidden(shot.path) || viewerPending(shot.path) || shot.path != flowPath(flowPanelIndex(i))) {
				*shot = homeShot{}
				homeDamage(homeExposureArea(panel))
				continue
			}
			if shot.poll() && (appearance.ExposureMode != 1 || panel == flow.exposureHover) {
				homeDamage(homeExposureArea(panel))
			}
		}
	}
	for i := range desk.previews {
		c := &desk.previews[i]
		if c.waiting {
			flowLoad(c, c.file, c.w, c.h, false)
			if !c.waiting {
				flow.panelFrame = true
			}
		}
	}
	if desk.settings || flow.focus || !showHomeQueue() {
		return
	}
	for i := range flow.queue {
		c := &flow.queue[i]
		if c.waiting {
			flowLoad(c, c.file, c.w, c.h, true)
			if !c.waiting {
				homeButtonDamage(controlID(idFlowTile + uintptr(i)))
			}
		}
	}
}
