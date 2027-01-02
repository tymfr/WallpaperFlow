package desktop

import (
	"errors"
	"syscall"
	"unsafe"
)

// Both rectangles are in virtual desktop coordinates. MonitorFromRect selects
// the display containing the largest part of a straddling main window.
type popupTarget struct{ anchor, work rect }

func popupLocation() (popupTarget, bool) {
	if mainWindow != 0 {
		visible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow)
		minimized, _, _ := user.NewProc("IsIconic").Call(mainWindow)
		if visible != 0 && minimized == 0 {
			anchor := windowBounds(mainWindow)
			if anchor.Right > anchor.Left && anchor.Bottom > anchor.Top {
				if work, ok := workForRect(anchor); ok {
					return popupTarget{anchor, work}, true
				}
			}
		}
	}
	// Tray commands have no visible panel to anchor to.
	p, _ := cursorPoint()
	work, ok := monitorWork(p)
	return popupTarget{work, work}, ok
}

func (t popupTarget) place(width, height int32) rect {
	a := t.anchor
	x := a.Left + (a.Right-a.Left-width)/2
	y := a.Top + (a.Bottom-a.Top-height)/2
	return fitWindow(rect{x, y, x + width, y + height}, t.work)
}

func centered(class, title string, width, height int32, style uintptr) (uintptr, error) {
	return createCentered(0, class, title, width, height, style, 0)
}

func createCentered(ex uintptr, class, title string, width, height int32, style, owner uintptr) (uintptr, error) {
	if photoUI.opening != 0 && photoUI.active == 0 && owner == 0 {
		return workCreate(class, title, width, height, style)
	}
	target, ok := popupLocation()
	if !ok {
		return 0, errors.New("无法获取桌面工作区。")
	}
	r := rect{Right: width, Bottom: height}
	if ok, _, err := user.NewProc("AdjustWindowRectEx").Call(uintptr(unsafe.Pointer(&r)), style, 0, ex); ok == 0 {
		return 0, err
	}
	w, h := r.Right-r.Left, r.Bottom-r.Top
	pos := target.place(w, h)
	return createWindow(ex, class, title, style, pos.Left, pos.Top, w, h, owner, 0)
}

// Recompute on explicit open, including windows brought back from background.
// Do not move the panel itself or reposition a maximized gallery.
func centerPopup(hwnd uintptr) {
	if hwnd == 0 || hwnd == mainWindow {
		return
	}
	if zoomed, _, _ := user.NewProc("IsZoomed").Call(hwnd); zoomed != 0 {
		return
	}
	r := windowBounds(hwnd)
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	target, ok := popupLocation()
	if !ok {
		return
	}
	pos := target.place(r.Right-r.Left, r.Bottom-r.Top)
	if pos.Left != r.Left || pos.Top != r.Top {
		user.NewProc("SetWindowPos").Call(hwnd, 0, uintptr(pos.Left), uintptr(pos.Top), 0, 0, swpNoSize|swpNoActivate|4)
	}
}

func displayForm(hwnd uintptr) {
	if workDisplay(hwnd) || embeddedSettings(hwnd) {
		return
	}
	iconic, _, _ := user.NewProc("IsIconic").Call(hwnd)
	if iconic != 0 {
		user.NewProc("ShowWindow").Call(hwnd, 9)
	}
	centerPopup(hwnd)
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(hwnd); visible == 0 {
		user.NewProc("ShowWindow").Call(hwnd, 5)
		if v, _, _ := user.NewProc("IsWindowVisible").Call(hwnd); v == 0 {
			user.NewProc("ShowWindow").Call(hwnd, 5)
		}
	}
	user.NewProc("SetForegroundWindow").Call(hwnd)
	if hwnd != mainWindow {
		redrawBehindPopup()
	}
}

// Message boxes and common file dialogs are created by Windows. Only observe
// this application's locked UI thread, and place each dialog once. Reactivating
// a dialog the user has dragged must not make it jump back.
var dialogPlacementCallback = syscall.NewCallback(placeNativeDialog)
var placedDialogs = map[uintptr]bool{}

func trackNativeDialogs() func() {
	tid, _, _ := kernel.NewProc("GetCurrentThreadId").Call()
	hook, _, _ := user.NewProc("SetWindowsHookExW").Call(5, dialogPlacementCallback, 0, tid) // WH_CBT
	return func() {
		if hook != 0 {
			user.NewProc("UnhookWindowsHookEx").Call(hook)
		}
		clear(placedDialogs)
	}
}
func placeNativeDialog(code int32, hwnd, data uintptr) uintptr {
	switch code {
	case 4: // HCBT_DESTROYWND
		if placedDialogs[hwnd] {
			delete(placedDialogs, hwnd)
			redrawBehindPopup()
		}
	case 5: // HCBT_ACTIVATE
		if !placedDialogs[hwnd] {
			var name [32]uint16
			user.NewProc("GetClassNameW").Call(hwnd, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
			if syscall.UTF16ToString(name[:]) == "#32770" {
				placedDialogs[hwnd] = true
				centerPopup(hwnd)
				redrawBehindPopup()
			}
		}
	}
	result, _, _ := user.NewProc("CallNextHookEx").Call(0, uintptr(code), hwnd, data)
	return result
}
