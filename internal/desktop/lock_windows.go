package desktop

import (
	"errors"
	"slices"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const vaultKeyID = 0x5070
const vaultMenuID = 0x5071
const vaultLockID = 0x5072
const (
	vaultManage = iota
	vaultUnlock
	vaultGallery
	vaultPrivate
	vaultFiles
	vaultDisable
	vaultSettings
)

func vaultWindow() uintptr { return vaultState.hwnd }
func closeVault() {
	if h := vaultState.hwnd; h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func vaultPrompt() error { return vaultShow(vaultUnlock) }
func openVault() error {
	if vaultLocked() {
		return vaultPrompt()
	}
	if privateMode() {
		return errors.New("请先退出安全模式。")
	}
	return vaultShow(vaultManage)
}

func vaultGalleryAllowed() bool {
	return !vaultLocked() && (!vaultEnabled() || !vaultState.cfg.Gallery || vaultState.galleryAllowed)
}
func vaultGalleryPrompt() error {
	if vaultLocked() {
		return vaultPrompt()
	}
	return vaultShow(vaultGallery)
}
func vaultGalleryClosed() { vaultState.galleryAllowed = false }

var vaultWTS = windows.NewLazySystemDLL("wtsapi32.dll")

func vaultRegister(h uintptr) {
	if h == 0 || vaultState.base == "" {
		return
	}
	if !vaultState.session {
		ok, _, _ := vaultWTS.NewProc("WTSRegisterSessionNotification").Call(h, 0)
		vaultState.session = ok != 0
	}
	if !vaultState.registered && !needsSetup && !current.Hotkeys.Disabled {
		k := vaultState.cfg.Key
		ok, _, _ := user.NewProc("RegisterHotKey").Call(h, vaultKeyID, uintptr(k.Modifiers)|0x4000, uintptr(k.Key))
		vaultState.registered = ok != 0
	}
}
func vaultUnregister() {
	if vaultState.registered && mainWindow != 0 {
		user.NewProc("UnregisterHotKey").Call(mainWindow, vaultKeyID)
	}
	if vaultState.session && mainWindow != 0 {
		vaultWTS.NewProc("WTSUnRegisterSessionNotification").Call(mainWindow)
	}
	vaultState.registered, vaultState.session = false, false
}
func vaultAutoLock() {
	if !vaultEnabled() {
		return
	}
	vaultState.locked = true
	vaultState.galleryAllowed = false
	vaultConceal()
}
func vaultConceal() {
	closePrivateViews()
	if h := sceneDialogWindow(); h != 0 {
		send(h, wmClose, 0, 0)
	}
	if advanced.window != 0 {
		send(advanced.window, wmClose, 0, 0)
	}
	if h := automationWindow(); h != 0 {
		send(h, wmClose, 0, 0)
	}
	if galleryAI.window != 0 {
		send(galleryAI.window, wmClose, 0, 0)
	}
	if releaseWindow != 0 {
		send(releaseWindow, wmClose, 0, 0)
	}
	flowReset()
	clearSubjectMemo()
	if mainWindow != 0 {
		restoreMini = false
		dock.detach()
		user.NewProc("ShowWindow").Call(mainWindow, 0)
	}
}
func vaultIdleDue(now, last uint32) bool {
	return now-last >= uint32((5*time.Minute)/time.Millisecond)
}
func vaultTick() {
	if !vaultEnabled() || !vaultState.cfg.Idle || (vaultLocked() && vaultWindow() == 0) {
		return
	}
	info := [2]uint32{8}
	if ok, _, _ := user.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&info[0]))); ok != 0 {
		now, _, _ := kernel.NewProc("GetTickCount").Call()
		if vaultIdleDue(uint32(now), info[1]) {
			vaultAutoLock()
		}
	}
}
func privacyLockNow() error {
	if vaultEnabled() {
		vaultState.locked = true
	}
	vaultState.galleryAllowed = false
	prefs.Safety = true
	vaultConceal()
	syncControls()
	_ = setRotationTimer()
	if !services {
		return nil
	}
	e := showSafety()
	checkpoint()
	return errors.Join(e, prefs.save())
}
func vaultPanelMessage(h uintptr, msg uint32, w, l uintptr) bool {
	if h != mainWindow || h == 0 {
		return false
	}
	switch msg {
	case 0x312:
		if w == vaultKeyID {
			describeError(privacyLockNow())
			return true
		}
		if vaultLocked() {
			if w == safeKeyID {
				describeError(privacyLockNow())
			}
			return true
		}
	case 0x2b1: // WM_WTSSESSION_CHANGE
		if w == 7 || w == 8 {
			artSessionLocked = w == 7
		}
		if w == 7 {
			closeArtGallery()
			closeVault()
		}
		if w == 7 && vaultState.cfg.Session {
			vaultAutoLock()
		}
		return true
	case 0x112: // WM_SYSCOMMAND
		if vaultLocked() && w&0xfff0 == 0xf120 {
			describeError(vaultPrompt())
			return true
		}
	case wmDestroy:
		vaultUnregister()
	case wmTray:
		if vaultLocked() && (l == 0x202 || l == 0x205) {
			describeError(vaultPrompt())
			return true
		}
	case wmShortcut, wmShellWallpaper:
		if vaultLocked() {
			return true
		}
	case 0x233:
		if vaultLocked() {
			shell.NewProc("DragFinish").Call(w)
			return true
		}
	}
	return false
}
func vaultEvict(paths []string) error {
	e := vaultPurgeCatalog(paths)
	if !services {
		return e
	}
	var changed bool
	for _, list := range allLists() {
		list.prune()
		list.seed = slices.DeleteFunc(list.seed, vaultHidden)
		if vaultHidden(list.last) {
			list.last = ""
		}
		if slices.ContainsFunc(list.shown, vaultHidden) {
			if list == wall {
				changed = true
			}
			list.shown = nil
			list.locks = nil
			list.clearPending()
		}
	}
	if slices.ContainsFunc(prefs.Favorites, vaultHidden) || slices.ContainsFunc(prefs.Excluded, vaultHidden) {
		prefs.Favorites = slices.DeleteFunc(prefs.Favorites, vaultHidden)
		prefs.Excluded = slices.DeleteFunc(prefs.Excluded, vaultHidden)
		e = errors.Join(e, prefs.save())
	}
	if b, err := loadAlbums(); err == nil {
		dirty := false
		for i, a := range b.Albums {
			if slices.ContainsFunc(a.Paths, vaultHidden) {
				b.Albums[i].Paths = slices.DeleteFunc(a.Paths, vaultHidden)
				dirty = true
			}
		}
		if dirty {
			e = errors.Join(e, atomicJSON(dataPath("albums.json"), b))
			albumPlaybackStart()
		}
	}
	closePeek()
	closeQuickSearch()
	closeRotationDashboard()
	closeV4Windows()
	closePhotoViewer()
	hideMiniPreview()
	closeJournal()
	photoStudioPrivate()
	closeTaste()
	closeHealth()
	closeArtGallery()
	if gallery.window != 0 {
		galleryReload(true)
	}
	closeAIDesk()
	if changed {
		if err := navigate(false); err != nil {
			if err = showSafety(); err != nil {
				e = errors.Join(e, err)
			}
		}
	}
	flowReset()
	flowClearLabels()
	checkpoint()
	rescan()
	refreshPanel()
	return e
}

// Export always creates a distinct local copy after successful verification.
func vaultExport(rec vaultRecord, key []byte, dir string) error {
	if !privacyLocalPath(dir) || safeFolder(dir) != nil {
		return errors.New("请选择本地文件夹。")
	}
	return vaultRestore(rec, key, dir)
}
