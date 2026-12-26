package desktop

import "errors"

const (
	idHomeFullscreen = 4628
	vkFullscreen     = 0x7a // F11
)

func homeMaximized() bool {
	zoomed, _, _ := user.NewProc("IsZoomed").Call(mainWindow)
	return zoomed != 0
}

// Handle the key before IsDialogMessage, including focus on a child button.
// The viewer handles its own F11, so unsaved edits still get a prompt.
func fullscreenMessage(m message) bool {
	if studio != nil && m.ID == 0x100 && (m.WParam == vkFullscreen || m.WParam == 27 && studio.savedStyle != 0) && belongs(studio.h, m.Window) && !keyPressed(17) && !keyPressed(18) && !keyPressed(16) {
		if m.LParam&(1<<30) == 0 {
			studio.toggleFullscreen()
		}
		return true
	}
	if m.ID != 0x100 || m.WParam != vkFullscreen || mini.active || desk.settings ||
		!belongs(mainWindow, m.Window) || keyPressed(17) || keyPressed(18) || keyPressed(16) {
		return false
	}
	if m.LParam&(1<<30) == 0 {
		describeError(command(idHomeFullscreen))
	}
	return true
}

func openHomeFullscreen() error {
	if privateMode() || vaultLocked() || mini.active {
		return nil
	}
	area := windowBounds(mainWindow)
	screen := fullScreenAt(point{(area.Left + area.Right) / 2, (area.Top + area.Bottom) / 2})
	s := homeSequence(flowPath(desk.selected), flowSlot())
	if len(s.paths) == 0 {
		return errors.New(tr("暂无可浏览的照片，请先检查轮换来源。"))
	}
	s.focus = true
	return s.open(screen, nil)
}

// Build a path-only snapshot without asking the rotation engine to reserve
// new groups. The preview strip is only the start of the selected feed.
func homeSequence(path string, slot int) viewerSequence {
	if privateMode() || vaultLocked() || slot < 0 {
		return viewerSequence{}
	}
	var s viewerSequence
	seen := make(map[string]bool)
	if path != "" && !vaultHidden(path) && !viewerPending(path) {
		seen[catKey(path)] = true
		s.paths = append(s.paths, path)
	}
	if wall == nil {
		return s
	}
	dirs := slotDirectory(slot)
	add := func(p string) {
		k := catKey(p)
		if seen[k] || !albumSlotAllows(slot, p) || len(dirs) > 0 && !pathUnder(p, dirs) {
			return
		}
		seen[k] = true
		if dailyVisible(p) {
			s.paths = append(s.paths, p)
		}
	}
	// Read reservations by slot. Labels may still belong to another monitor
	// when a double click changes the selection before the next repaint.
	group := func(set photoSet) {
		if slot < len(set) && allowed(set[slot]) {
			add(set[slot])
		}
	}
	for i := len(wall.forward) - 1; i >= 0; i-- {
		group(wall.forward[i])
	}
	group(wall.pending)
	for _, set := range wall.future {
		group(set)
	}
	for _, p := range availablePaths(wall.queue) {
		add(p)
	}
	return s
}
