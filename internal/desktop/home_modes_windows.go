package desktop

import "fmt"

const idHomeMode = 4627

// The zero value preserves the previous dashboard and its shortcuts.
type homeLayout struct {
	Space105                                   int        `json:",omitempty"`
	Rail                                       railLayout `json:",omitzero"`
	Simple, HideRail, HideQueue, HideShortcuts bool
	Order                                      [6]uint8
}

func (h homeLayout) order() [6]uint8 {
	var seen [6]bool
	for _, pos := range h.Order {
		if pos >= 6 || seen[pos] {
			return [6]uint8{0, 1, 2, 3, 4, 5}
		}
		seen[pos] = true
	}
	return h.Order
}
func (h *homeLayout) promote(n uint8) {
	order := h.order()
	for i, slot := range order {
		if slot == n {
			copy(order[1:i+1], order[:i])
			order[0] = n
			h.Order = order
			return
		}
	}
}
func hideHomeRail() bool {
	return !desk.settings && (appearance.Home.Simple || appearance.Home.HideRail)
}
func showHomeQueue() bool     { return !appearance.Home.Simple && !appearance.Home.HideQueue }
func showHomeShortcuts() bool { return !appearance.Home.Simple && !appearance.Home.HideShortcuts }
func homeModeLabel() string {
	if appearance.Home.Simple {
		return iqText("极简视图", "Minimal")
	}
	if n := appearance.Home.Space105; n > 0 && n < 4 {
		return spaceNames105()[n]
	}
	return iqText("专业视图", "Pro view")
}
func homeModeMenu() error {
	h := appearance.Home
	list := []navItem{{idDeskSet105, iqText("工作空间与布局…", "Workspaces and layouts…")}, {1, iqText("专业视图", "Pro view")}, {2, iqText("极简视图", "Minimal view")}, {idHomeFullscreen, iqText("沉浸全屏    F11", "Immersive    F11")}, {0, ""}, {idSalon, "私人策展人"}, {idSalonTaste, "审美画像 2.0"}, {0, ""}}
	if !h.Simple {
		list = append(list, navItem{3, iqText("左侧导航", "Sidebar")}, navItem{4, iqText("接下来 · 缩略图", "Up next · thumbnails")}, navItem{5, iqText("底部快捷栏", "Shortcut bar")}, navItem{8, iqText("自定义侧栏…", "Customize sidebar…")}, navItem{6, iqText("调整快捷栏顺序…", "Reorder shortcuts…")}, navItem{0, ""})
	}
	list = append(list, navItem{7, iqText("还原首页布局", "Reset layout")}, navItem{idAppearance, "外观与语言"})
	selected := navPopup(idHomeMode, list, map[uintptr]bool{1: !h.Simple, 2: h.Simple, 3: !h.HideRail, 4: !h.HideQueue, 5: !h.HideShortcuts})
	if selected == 6 {
		var entries []navItem
		for _, slot := range h.order() {
			entries = append(entries, navItem{10 + uintptr(slot), iqText("移至首位  ·  ", "Move to front  ·  ") + tr(homeShortcuts[slot].name)})
		}
		selected = navPopup(idHomeMode, entries, nil)
	}
	switch selected {
	case 0:
		return nil
	case idSalon, idSalonTaste, idHomeFullscreen, idAppearance:
		return command(selected)
	case idDeskSet105:
		return workspaceMenu105()
	case 1, 2:
		if selected == 1 {
			h.Space105 = 0
		}
		h.Simple = selected == 2
	case 3:
		h.HideRail = !h.HideRail
	case 4:
		h.HideQueue = !h.HideQueue
	case 5:
		h.HideShortcuts = !h.HideShortcuts
	case 8:
		customizeRail()
		return nil
	case 7:
		h = homeLayout{}
	default:
		if selected < 10 || selected >= 16 {
			return nil
		}
		h.promote(uint8(selected - 10))
		h.HideShortcuts = false
	}
	a := appearance
	a.Home = h
	return saveHome(a)
}

// Keep all file access off the paint thread, even during rapid resize or rotation.
func drawHomeMetadata(dc uintptr, panel rect, path string, shot *homeShot) {
	if appearance.Home.Simple || path == "" || privateMode() || vaultLocked() || vaultHidden(path) || viewerPending(path) {
		*shot = homeShot{}
		return
	}
	it := viewerItem(path)
	if appearance.ExposureMode == 2 || appearance.HideExposure == 15 {
		*shot = homeShot{}
	} else if appearance.ExposureMode != 1 || panel == flow.exposureHover {
		shot.load(path, it.Modified)
	} else if shot.path != path || shot.modified != it.Modified {
		*shot = homeShot{}
	}
	badge := overviewScoreBounds(panel)
	if panel.Right-panel.Left < 466 || it.Width <= 0 || it.Height <= 0 {
		drawHomeExposure(dc, panel, badge.Right, *shot)
		return
	}
	badge.Left = badge.Right + 9
	badge.Right = min(panel.Right-100, badge.Left+258)
	text := fmt.Sprintf("%d × %d", it.Width, it.Height)
	for _, detail := range []string{it.Camera, it.Category, it.Predicted} {
		if detail != "" {
			text += "   ·   " + detail
			break
		}
	}
	drawHomeExposure(dc, panel, badge.Right, *shot)
	box(dc, badge, 0x102335, 0x334959, 16)
	badge.Left += 13
	badge.Right -= 12
	label(dc, badge, text, smallFont, 0xe6f7ff, 0x8000)
}
