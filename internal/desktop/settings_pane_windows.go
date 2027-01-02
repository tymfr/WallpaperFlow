package desktop

import (
	"unsafe"
)

const (
	idSettingsHost    = 30178
	idSettingsBack    = 30179
	settingsHostClass = "WallpaperFlowSettingsPane"
)

type settingsViewport struct {
	flow                       pageFlow
	host, child, page, opening uintptr
	offset, limit, viewport    point
	drafts                     map[uintptr]func()
}

var pane settingsViewport
var paneRegistered bool

func settingsMenuID(page uintptr) uintptr {
	if page == idWelcome {
		return idWelcome
	}
	if page == hubDaylight {
		page = idAppearance
	}
	for i, item := range settingsButtons {
		if page == item.id {
			return settingsButton + uintptr(i)
		}
	}
	return 0
}

func embeddedSettings(h uintptr) bool {
	if pane.host == 0 || h == 0 {
		return false
	}
	parent, _, _ := user.NewProc("GetParent").Call(h)
	return parent == pane.host
}

// The same page procedures also serve shortcuts outside Settings.
func createSettingsForm(ex uintptr, class, title string, width, height int32, style, owner uintptr) (uintptr, error) {
	if pane.opening == 0 {
		return createCentered(ex, class, title, width, height, style, owner)
	}
	h, err := createWindow(0x10000, class, title, wsChild|0x02000000, 0, 0, width, height, pane.host, 0)
	if err == nil {
		pane.child, pane.page = h, pane.opening
	}
	return h, err
}

func showSettingsControls() {
	detail := pane.child != 0
	p := centerLayout()
	for _, h := range desk.setup {
		id, _, _ := user.NewProc("GetDlgCtrlID").Call(h)
		nav := id == idWelcome || id >= settingsButton && id < settingsButton+uintptr(len(settingsButtons))
		deskShow(h, desk.settings && (nav && p.body != p.left || !nav && (id == idSettingsBack) == detail))
		if nav {
			settingInvalidate(h)
		}
	}
	deskShow(pane.host, desk.settings && detail)
}

func refreshSettingsPane() {
	if !desk.settings || mini.active {
		return
	}
	positionSettings()
	deskShow(pane.child, true)
	showSettingsControls()
	settingInvalidate(mainWindow)
}

func closeSettingsPane() {
	if pane.host == 0 {
		return
	}
	host := pane.host
	pane = settingsViewport{}
	user.NewProc("DestroyWindow").Call(host)
	if desk.settings && !mini.active {
		showSettingsControls()
		settingInvalidate(mainWindow)
	}
}

func leaveSettingsPage() {
	h, page := pane.child, pane.page
	if h == 0 {
		return
	}
	pane.child, pane.page = 0, 0
	pane.offset = point{}
	pane.flow = pageFlow{}
	if page == idLANShare {
		// Keep folder edits and connection state, but never leave a code revealed.
		lanForm.reveal(false)
		deskShow(h, false)
		return
	}
	if restore := settingsDraft(page); restore != nil {
		pane.drafts[page] = restore
	}
	user.NewProc("DestroyWindow").Call(h)
}

func openSettingsPage(page uintptr) error {
	if !desk.settings || mini.active {
		if page != 0 {
			return command(page)
		}
		return nil
	}
	if needsSetup && (page == idRotationHub || page == idAdvanced || page == idDisplaySettings) {
		page = idWelcome
	}
	if pane.page == page {
		return nil
	}
	if !paneRegistered {
		if err := register(settingsHostClass, settingsPaneProc, whiteBrush); err != nil {
			return err
		}
		paneRegistered = true
	}
	if pane.host == 0 {
		h, err := createWindow(0x10000, settingsHostClass, "", wsChild|0x02000000, 0, 0, 1, 1, mainWindow, idSettingsHost)
		if err != nil {
			return err
		}
		pane.host = h
		pane.drafts = make(map[uintptr]func())
	}
	leaveSettingsPage()
	defer refreshSettingsPane()
	if page == 0 {
		return nil
	}
	if page == idLANShare && !privateMode() && !vaultLocked() && embeddedSettings(lanForm.h) {
		pane.child, pane.page = lanForm.h, page
		return nil
	}
	// Reuse a draft if the same editor was already open from a desktop shortcut.
	var old uintptr
	switch page {
	case idOptions:
		old = opts.window
	case idRotationHub:
		old = dashboardRotation.h
	case idLANShare:
		old = lanForm.h
	case idAdvanced:
		old = advanced.window
	default:
		if hub.page == page {
			old = hub.window
		}
	}
	if old != 0 {
		if restore := settingsDraft(page); restore != nil {
			pane.drafts[page] = restore
		}
		send(old, wmClose, 0, 0)
	}
	pane.opening = page
	defer func() { pane.opening = 0 }()
	var err error
	if page == hubDaylight {
		err = openHub(page)
	} else {
		err = command(page)
	}
	if err == nil && pane.child != 0 {
		if restore := pane.drafts[page]; restore != nil {
			delete(pane.drafts, page)
			restore()
		}
	}
	return err
}

func paneDimensions(page uintptr) (int32, int32, bool) {
	switch page {
	case idLANShare:
		return lanPaneWidth, lanMinH + lanTabHeight, false
	case idWelcome:
		return welcomeW, welcomeH, true
	case hubDaylight:
		return 616, 446, true
	default:
		return sheetW - 48, sheetH, false
	}
}

// A scrollbar on either axis can make the other one necessary.
func paneArea(w, h, minW, minH, barW, barH int32) point {
	a := point{w, h}
	for range 2 {
		if a.X < minW {
			a.Y = h - barH
		}
		if a.Y < minH {
			a.X = w - barW
		}
	}
	return point{max(1, a.X), max(1, a.Y)}
}

func positionSettingsPane(p settingsCenterLayout) {
	if pane.child == 0 {
		return
	}
	w, h := p.right-p.body, p.bottom-p.top
	settingMove(pane.host, p.body, p.top, w, h)
	minW, minH, fixed := paneDimensions(pane.page)
	design := point{minW, minH}
	if p.body == p.left {
		minW, minH = min(minW, panelW-184-24), min(minH, panelH-54)
	}
	bw, _, _ := user.NewProc("GetSystemMetrics").Call(2)
	bh, _, _ := user.NewProc("GetSystemMetrics").Call(3)
	view := paneArea(w, h, minW, minH, int32(bw), int32(bh))
	pane.viewport = view
	pane.limit = point{max(0, minW-view.X), max(0, minH-view.Y)}
	scroll := func(axis uintptr, size, limit, offset int32) int32 {
		s := galleryScrollInfo{mask: 7, high: size + limit - 1, page: uint32(size), position: min(limit, max(0, offset))}
		s.size = uint32(unsafe.Sizeof(s))
		user.NewProc("SetScrollInfo").Call(pane.host, axis, uintptr(unsafe.Pointer(&s)), 1)
		return s.position
	}
	pane.offset.X = scroll(0, view.X, pane.limit.X, pane.offset.X)
	pane.offset.Y = scroll(1, view.Y, pane.limit.Y, pane.offset.Y)
	size := point{max(minW, view.X), max(minH, view.Y)}
	settingMove(pane.child, -pane.offset.X, -pane.offset.Y, size.X, size.Y)
	if fixed {
		pane.flow.resize(pane.child, pane.page, design, size)
	}
}

// Tabbing to an editor outside the viewport should bring its row into view.
func revealSettingsControl(target uintptr) {
	if pane.child == 0 || pane.limit == (point{}) || !belongs(pane.child, target) {
		return
	}
	b := windowBounds(target)
	user.NewProc("MapWindowPoints").Call(0, pane.host, uintptr(unsafe.Pointer(&b)), 2)
	shift := func(start, end, size int32) int32 {
		if start < 0 {
			return start - 8
		}
		if end > size {
			return end - size + 8
		}
		return 0
	}
	dx, dy := shift(b.Left, b.Right, pane.viewport.X), shift(b.Top, b.Bottom, pane.viewport.Y)
	if dx != 0 || dy != 0 {
		pane.offset.X += dx
		pane.offset.Y += dy
		positionSettingsPane(centerLayout())
	}
}

func settingsPaneProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x210: // WM_PARENTNOTIFY, including a page's own Save or Cancel.
		if h == pane.host && uint16(w) == wmDestroy && l == pane.child {
			pane.child, pane.page = 0, 0
			pane.offset = point{}
			pane.flow = pageFlow{}
			refreshSettingsPane()
		}
	case wmDestroy:
		if h == pane.host {
			pane = settingsViewport{}
		}
	case 0x114, 0x115, 0x20a, 0x20e:
		if pane.child == 0 || l != 0 && (msg == 0x114 || msg == 0x115) {
			break
		}
		pos, limit, size := &pane.offset.Y, pane.limit.Y, pane.viewport.Y
		if msg == 0x114 || msg == 0x20e || msg == 0x20a && (w&4 != 0 || limit == 0) {
			pos, limit, size = &pane.offset.X, pane.limit.X, pane.viewport.X
		}
		if msg == 0x20a || msg == 0x20e {
			delta := int32(int16(w>>16)) * 80 / 120
			if msg == 0x20a {
				delta = -delta
			}
			*pos += delta
		} else {
			switch uint16(w) {
			case 0:
				*pos -= 36
			case 1:
				*pos += 36
			case 2:
				*pos -= size
			case 3:
				*pos += size
			case 4, 5:
				*pos = int32(uint16(w >> 16))
			case 6:
				*pos = 0
			case 7:
				*pos = limit
			default:
				return 0
			}
		}
		positionSettingsPane(centerLayout())
		return 0
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
