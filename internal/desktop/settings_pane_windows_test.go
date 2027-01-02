package desktop

import (
	"fmt"
	"runtime"
	"syscall"
	"testing"
)

func TestSettingsPaneArea(t *testing.T) {
	for _, tc := range []struct {
		w, h int32
		want point
	}{
		{800, 616, point{800, 616}}, {799, 620, point{782, 603}}, {804, 615, point{787, 598}},
		{960, 420, point{943, 420}}, {510, 780, point{510, 763}},
	} {
		if got := paneArea(tc.w, tc.h, 800, 616, 17, 17); got != tc.want {
			t.Errorf("%dx%d: %v, want %v", tc.w, tc.h, got, tc.want)
		}
	}
}
func TestSettingsPaneNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, oldBoard, oldHero, oldBounds, oldFlow := mainWindow, board, hero, setupBounds, flow
	defer func() { mainWindow, board, hero, setupBounds, flow = old, oldBoard, oldHero, oldBounds, oldFlow }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const cls = "WallpaperFlowSettingsPaneTest"
	if e := register(cls, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(h, msg, w, l)
	}, 0); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	h, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, 1920, 1009, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mainWindow = h
	initStyle()
	defer freeStyle()
	defer user.NewProc("DestroyWindow").Call(h)
	displays.screens = []monitor{{"1", rect{0, 0, 1920, 1080}}, {"2", rect{1920, 0, 3840, 1080}}}
	wall, err = newPlaylist(current)
	if err != nil {
		t.Fatal(err)
	}
	buildControls()
	deskShow(h, true)
	showDeskPage(true)
	setText(timeEdit, "16")
	visible := func(c uintptr) bool { v, _, _ := user.NewProc("IsWindowVisible").Call(c); return v != 0 }
	click := func(id uintptr) { send(controlID(id), 0xf5, 0, 0) }
	open := func(page uintptr) {
		t.Helper()
		click(settingsMenuID(page))
		root, _, _ := user.NewProc("GetAncestor").Call(pane.child, 2)
		enabled, _, _ := user.NewProc("IsWindowEnabled").Call(h)
		if root != h || !embeddedSettings(pane.child) || pane.page != page || enabled == 0 || !visible(pane.child) || visible(folderList) || visible(controlID(idSave)) || !visible(controlID(idSettingsBack)) {
			t.Fatalf("page %d: active %d, root %d want %d, child %d, host %d, enabled %d", page, pane.page, root, h, pane.child, pane.host, enabled)
		}
	}
	resize := func(w, hgt uintptr) { user.NewProc("SetWindowPos").Call(h, 0, 0, 0, w, hgt, 2|4|swpNoActivate) }
	for i, item := range append([]navItem{{idWelcome, "初始向导"}}, settingsButtons...) {
		open(item.id)
		if pane.limit != (point{}) {
			t.Fatal(item.label, pane.limit)
		}
		if b := windowBounds(pane.child); b != windowBounds(pane.host) {
			t.Fatalf("settings %s not filling host: %v %v", item.label, b, windowBounds(pane.host))
		}
		captureSettings(t, h, fmt.Sprintf("%02d-%s", 18+i, item.label))
		resize(panelW, panelH)
		if pane.limit != (point{}) || windowBounds(pane.child) != windowBounds(pane.host) || !visible(controlID(idSettingsBack)) || visible(controlID(settingsButton)) {
			t.Fatalf("compact settings %s %v", item.label, pane.limit)
		}
		captureSettings(t, h, fmt.Sprintf("设置小窗口-%s", item.label))
		resize(1920, 1009)
		if !visible(controlID(settingsButton)) {
			t.Fatal("missing settings navigation after maximize")
		}
		switch item.id {
		case idOptions:
			setText(opts.brightness, "83")
		case idDisplaySettings:
			setText(hub.minutes, "23")
		case idLANShare:
			lanForm.reveal(true)
		case idRotationHub:
			setText(dashboardRotation.minimum, "72")
		}
	}
	open(idOptions)
	if editText(opts.brightness) != "83" {
		t.Fatal("lost preferences draft")
	}
	open(idDisplaySettings)
	if editText(hub.minutes) != "23" {
		t.Fatal("lost screen draft")
	}
	open(idRotationHub)
	if editText(dashboardRotation.minimum) != "72" {
		t.Fatal("lost rotation draft")
	}
	open(idLANShare)
	if lanForm.revealed {
		t.Fatal("shared code visible on return")
	}
	for _, section := range lanSections {
		send(lanForm.buttons[section.id], 0xf5, 0, 0)
		if lanForm.page != section.id || pane.page != idLANShare || !visible(lanForm.buttons[section.id]) {
			t.Fatal("LAN tab", section.title)
		}
	}
	lanForm.navigate(lanHub20)
	if lanForm.revealed {
		t.Fatal("LAN code remained visible")
	}
	resize(panelW, panelH)
	send(pane.host, 0x114, 7, 0)
	send(pane.host, 0x115, 7, 0)
	if pane.offset != pane.limit || pane.limit != (point{}) {
		t.Fatal(pane.offset, pane.limit)
	}
	revealSettingsControl(lanForm.buttons[lanHub20])
	focused, view := windowBounds(lanForm.buttons[lanHub20]), windowBounds(pane.host)
	if focused.Left < view.Left || focused.Right > view.Left+pane.viewport.X || focused.Top < view.Top || focused.Bottom > view.Top+pane.viewport.Y {
		t.Fatal("keyboard focus outside viewport", pane.offset)
	}
	captureSettings(t, h, "26-小窗口")
	resize(1920, 1009)
	if pane.offset != (point{}) || pane.limit != (point{}) {
		t.Fatal("maximized with stale scroll position")
	}
	open(idAdvanced)
	send(advanced.window, wmClose, 0, 0)
	if pane.child != 0 || !visible(folderList) || editText(timeEdit) != "16" {
		t.Fatal("close did not restore general page")
	}
	open(idAppearance)
	send(hub.window, wmCommand, hubDaylight, 0)
	if pane.page != hubDaylight || !embeddedSettings(hub.window) {
		t.Fatal("daylight should stay inline")
	}
	open(idAppearance)
	click(idSettingsBack)
	if pane.child != 0 || visible(pane.host) || !visible(controlID(idSave)) {
		t.Fatal("back")
	}
	open(idOptions)
	send(opts.window, wmCommand, 2, 0)
	open(idOptions)
	if editText(opts.brightness) == "83" {
		t.Fatal("cancelled changes persisted")
	}
	showDeskPage(false)
	if pane.host != 0 || lanForm.h != 0 || opts.window != 0 || pane.drafts != nil {
		t.Fatal("stale state outside settings")
	}
}
