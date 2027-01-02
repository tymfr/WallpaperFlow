package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	panelClass = "PhotoRotatorPanel"
	idSave     = 101 + iota
	idStart
	idNext
	idPreview
	idInstall
	idHide
	idBrowse
	idRemove
	idAuto
	idShow
	idQuit
	idFolders
	idPrev
	idPeek
	idDifferent
	idIndependent
	idMini
	idAdvanced
	idLibrary
	idOptions
	idRules
	idSafe
	idCurate
)

var (
	folderList, timeEdit, startBtn, prevBtn, nextBtn, font uintptr
	folders                                                []string
	current                                                settings
	wall                                                   *playlist
	paused                                                 bool
	applyWallpaper                                         = setWallpaper
	status                                                 string
)

func setText(hwnd uintptr, text string) {
	text = localButton(hwnd, text)
	user.NewProc("SetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(wide(text))))
}

func editText(hwnd uintptr) string {
	length, _, _ := user.NewProc("GetWindowTextLengthW").Call(hwnd)
	buf := make([]uint16, length+1)
	user.NewProc("GetWindowTextW").Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func control(class, text string, style uintptr, x, y, w, h int32, id uintptr) uintptr {
	hwnd, err := createWindow(0, class, text, wsChild|wsVisible|style, x, y, w, h, mainWindow, id)
	if err != nil {
		panic(err)
	}
	user.NewProc("SendMessageW").Call(hwnd, 0x30, font, 1)
	return hwnd
}

func runPanel(mode string) error {
	mutex, _, err := kernel.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(wide("Local\\PhotoRotatorPanel"))))
	if mutex == 0 {
		return err
	}
	defer syscall.CloseHandle(syscall.Handle(mutex))
	if errors.Is(err, syscall.ERROR_ALREADY_EXISTS) {
		if shellWallpaperPath != "" {
			return forwardShellWallpaper()
		}
		h, _, _ := user.NewProc("FindWindowW").Call(uintptr(unsafe.Pointer(wide(panelClass))), 0)
		if h != 0 && mode != "startup" {
			user.NewProc("PostMessageW").Call(h, wmTray, 0, 0x202)
		}
		return nil
	}

	// A second instance must never back up or repair a live session.
	base, e := dataDir()
	if e != nil {
		return e
	}
	if err := privacyBoot(base); err != nil {
		return err
	}
	if err := vaultBoot(base); err != nil {
		return err
	}
	defer vaultStop()
	if err := prepareProfile(base); err != nil {
		return err
	}
	if err := applyIndexRestore(base); err != nil {
		loadWarning = err.Error()
	}
	if err := applyScheduledRestore(base); err != nil {
		loadWarning = err.Error()
	}
	loadAppearance()
	logEvent(base, "INFO", "start")
	defer logEvent(base, "INFO", "exit")
	clearMarker := sessionMarker(base)
	defer func() {
		if fault := recover(); fault != nil {
			panic(fault)
		}
		clearMarker()
	}()
	if recovered, err := offerRecovery(base); err != nil || recovered {
		return err
	}
	s, e := readSettings()
	if e != nil {
		alert(fmt.Sprintf(tr("读取设置失败，将使用默认值。\n%v"), e))
		mode = "settings"
	}
	_, profileErr := os.Stat(dataPath("settings.json"))
	needsSetup = firstLaunch(mode, profileErr) && shellWallpaperPath == ""
	if needsSetup {
		s.Directories = nil
		mode = "welcome"
	}
	current = s
	folders = slices.Clone(s.Directories)
	autoStart = startupEnabled()
	taskbarCreated, _, _ = user.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(wide("TaskbarCreated"))))
	if err := register(panelClass, panelProc, 0); err != nil {
		return err
	}
	if err := register(edgeClass, edgeProc, 0); err != nil {
		return err
	}
	const style = 0x02CF0000 // WS_OVERLAPPEDWINDOW | WS_CLIPCHILDREN
	r := rect{Right: panelW, Bottom: panelH}
	user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), style, 0)
	const wsExAppWindow = 0x00040000
	mainWindow, err = createWindow(wsExAppWindow, panelClass, title, style, -2147483648, 0, r.Right-r.Left, r.Bottom-r.Top, 0, 0)
	if err != nil {
		return err
	}
	defer trackNativeDialogs()()
	watchWallpaper = true
	defer func() { watchWallpaper = false; systemPhotos = nil }()
	iconSmall = setWindowIcons(mainWindow)
	closeDisplays := initDisplays()
	defer closeDisplays()
	themeFrame(mainWindow)
	initStyle()
	defer freeStyle()
	buildControls()
	shell.NewProc("DragAcceptFiles").Call(mainWindow, 1)
	ensureTray()
	vaultRegister(mainWindow)
	keysDeferred = needsSetup
	if !needsSetup {
		enablePlaybackKeys()
	}
	defer stopKeys()
	startServices(mode)
	defer shutdownServices()
	if err := startPlayback(mode); err != nil {
		status = tr("下次换图会重试。") + err.Error()
		refreshPanel()
	}
	if keysProblem != nil {
		status = "快捷键未启用，请打开高级设置。"
		refreshPanel()
	}
	if shellWallpaperPath != "" {
		if !vaultLocked() {
			describeError(applyShellWallpaper(shellWallpaperPath))
		}
		shellWallpaperPath = ""
	}
	user.NewProc("SetTimer").Call(mainWindow, idFileSync, 500, 0)
	loop()
	return nil
}

func buildControls() {
	const tab = 0x10000
	button := func(id uintptr, text string, x, y, w, h int32) uintptr {
		return control("BUTTON", text, tab|0xb, x, y, w, h, id)
	}
	buildDashboard(button)
	updateNavigation()
}

func send(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	v, _, _ := user.NewProc("SendMessageW").Call(hwnd, uintptr(msg), w, l)
	return v
}

func refillFolders(selected int) {
	send(folderList, 0x184, 0, 0)
	for _, dir := range folders {
		user.NewProc("SendMessageW").Call(folderList, 0x180, 0, uintptr(unsafe.Pointer(wide(dir))))
	}
	if len(folders) > 0 {
		send(folderList, 0x186, uintptr(min(selected, len(folders)-1)), 0)
	}
	refreshPanel()
}

func addFolders(paths ...string) {
	if mainWindow != 0 && !mini.active {
		showDeskPage(true)
	}
	old := len(folders)
	folders = uniquePaths(append(folders, paths...))
	if len(folders) == old {
		status = "请添加尚未绑定的文件夹。"
	} else {
		status = "文件夹列表已更改，请保存设置。"
	}
	refillFolders(old)
}

func dropFolders(drop uintptr) {
	defer shell.NewProc("DragFinish").Call(drop)
	if privateMode() {
		return
	}
	query := shell.NewProc("DragQueryFileW")
	count, _, _ := query.Call(drop, 0xffffffff, 0, 0)
	var paths []string
	buf := make([]uint16, 32768)
	for i := uintptr(0); i < count; i++ {
		n, _, _ := query.Call(drop, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		path := syscall.UTF16ToString(buf[:n])
		if info, err := os.Stat(path); err == nil && info.IsDir() {
			paths = append(paths, path)
		} else if count == 1 && photoFile(path) && !needsSetup && !welcomeOpen() {
			photo, e := shellImagePath(path)
			if e == nil {
				e = applyShellWallpaper(photo)
			}
			describeError(e)
			return
		}
	}
	if needsSetup || welcomeOpen() {
		if !welcomeOpen() {
			describeError(openHub(idWelcome))
		}
		if welcomeOpen() {
			welcomeAdd(paths...)
		}
		return
	}
	addFolders(paths...)
}

func browseFolder() error {
	path, err := chooseFolder(mainWindow, tr("选择图片文件夹"))
	if path != "" {
		addFolders(path)
	}
	return err
}

func chooseFolder(owner uintptr, caption string) (string, error) {
	ole := syscall.NewLazyDLL("ole32.dll")
	result, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if int32(result) < 0 {
		return "", errors.New("无法打开文件夹选择器。")
	}
	defer ole.NewProc("CoUninitialize").Call()
	var display, path [260]uint16
	// BROWSEINFOW with BIF_RETURNONLYFSDIRS and BIF_USENEWUI.
	info := struct {
		owner, root        uintptr
		displayName, title *uint16
		flags              uint32
		callback, param    uintptr
		image              int32
	}{owner: owner, displayName: &display[0], title: wide(caption), flags: 0x51}
	item, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	if item == 0 {
		return "", nil
	}
	defer ole.NewProc("CoTaskMemFree").Call(item)
	ok, _, _ := shell.NewProc("SHGetPathFromIDListW").Call(item, uintptr(unsafe.Pointer(&path[0])))
	if ok == 0 {
		return "", errors.New("无法读取所选路径。")
	}
	return syscall.UTF16ToString(path[:]), nil
}

func configure() (settings, *playlist, error) {
	minutes, _ := strconv.Atoi(editText(timeEdit))
	s := current
	s.Directories, s.Minutes = slices.Clone(folders), minutes
	effective := s
	effective.Directories = screenDirectories(s.Directories)
	if len(plan.Dirs) > 0 {
		effective.Directories = plan.Dirs
	}
	p, err := newPlaylist(effective)
	if err != nil {
		return s, nil, err
	}
	if err = s.save(); err != nil {
		return s, nil, err
	}
	if rotating() {
		if err = setRotationTimer(); err != nil {
			return s, nil, err
		}
	}
	if wall != nil && !slices.Equal(wall.dirs, p.dirs) {
		clear(displays.saved)
		wall = p
		updateNavigation()
		refreshPeek()
	}
	current = s
	if services {
		rescan()
		setRotationTimer()
		checkpoint()
	}
	status = fmt.Sprintf(tr("已保存 · 共 %d 张图片，壁纸与屏保共用此设置"), len(p.queue))
	refreshPanel()
	return s, p, nil
}

func setWallpaper(path string) error {
	if _, err := os.Stat(path); err != nil {
		return err
	}
	// SPI_SETDESKWALLPAPER, persist and notify the desktop.
	ok, _, err := user.NewProc("SystemParametersInfoW").Call(20, 0, uintptr(unsafe.Pointer(wide(path))), 3)
	if ok == 0 {
		return fmt.Errorf("Windows 设置壁纸失败：%w", err)
	}
	return nil
}

func rotating() bool { return wall != nil && !paused && !privateMode() && !plan.Paused }

func canGoBack() bool { return wall != nil && len(wall.history) > 0 }

func updateNavigation() {
	enable := func(h uintptr, on bool) {
		var flag uintptr
		if on {
			flag = 1
		}
		user.NewProc("EnableWindow").Call(h, flag)
	}
	enable(prevBtn, canGoBack() && !privateMode())
	enable(nextBtn, wall != nil && !privateMode())
}

func navigate(back bool) error {
	if wall == nil || (back && !canGoBack()) {
		return nil
	}
	if privateMode() {
		return nil
	}
	previous := wall.shown
	priorPath := flowPath(flowSlot())
	_, err := wall.visit(back, false, screenCount(), applyCurrentGroup)
	updateNavigation()
	if err != nil {
		return err
	}
	updateWallpaperStatus()
	afterChange(previous)
	if next := flowPath(flowSlot()); back && next != priorPath {
		record105(next, 4)
	}
	return nil
}

func startWallpaper(s settings, p *playlist) error {
	configOnly = false
	if err := setTimer(mainWindow, interval()); err != nil {
		return err
	}
	if wall == nil {
		wall = p
	}
	paused = false
	if services {
		setRotationTimer()
		checkpoint()
	}
	setText(startBtn, "暂停轮换")
	updatePlayerTip(startBtn)
	updateNavigation()
	refreshPanel()
	if wall.last != "" {
		return nil
	}
	return navigate(false)
}

func stopWall() {
	user.NewProc("KillTimer").Call(mainWindow, 1)
	paused = true
	checkpoint()
	setText(startBtn, "继续轮换")
	updatePlayerTip(startBtn)
	status = "已暂停，当前壁纸会保留。"
	refreshPanel()
}

func command(id uintptr) error {
	if mainWindow != 0 && !mini.active && !vaultLocked() && !privateMode() && photoUI.opening == 0 && !photoUI.changing {
		if _, _, ok := workLookup(id); ok && (workVisible() || id == idLibrary || id == idCullHub || id == idFavorites || id == idCurate || id == idFileSync || id == idRetouch) {
			if !workVisible() {
				showPanel()
			}
			return photoUI.show(id, true)
		}
	}
	if id >= idSmartShelf && id <= idExtensions {
		return experienceCommand(id)
	}
	if vaultLocked() {
		return vaultPrompt()
	}
	if id == vaultMenuID {
		return openVault()
	}
	if id == vaultLockID {
		return privacyLockNow()
	}
	if needsSetup && !privateMode() {
		switch id {
		case idStart, idAIStudio, idFlowExclude, idFlowDelete, idHomeFullscreen, idFlowAdd, idSave, idNext, idPrev, idPeek, idPreview, idInstall, idBrowse, idDifferent, idIndependent, idAdvanced, idAuto,
			idFlowLibrary, idLibrary, idCurate, idMini, idDisplaySettings, idPickStar, idFavorites, idHistory, idDedup, idAlbums:

			return openHub(idWelcome)
		}
	}
	if handled, err := deskCommand(id); handled {
		return err
	}
	if id >= screenBase && id < screenBase+1000 {
		return screenCommand(id)
	}
	if privateMode() {
		switch id {
		case idPeek, idPreview, idLibrary, idCurate, idOptions, idNext, idPrev, idStart, idSave, idBrowse, idRemove, idDifferent, idIndependent:
			return nil
		}
	}
	switch id {
	case idSafe:
		if sceneRuntime.held != "" {
			return openSmartScenes()
		}
		return toggleSafety()
	case idRules:
		return openSmartScenes()
	case idCurate:
		return openCuration()
	case idOptions:
		return openOptions()
	case idAdvanced:
		return openAdvanced()
	case idMini:
		restoreMini = false
		setMiniMode(true)
		checkpoint()
		return nil
	case 2: // IDCANCEL (Esc)
		if mini.active {
			showPanel()
		}
		return nil
	case idDifferent, idIndependent:
		return toggleDisplayMode(id)
	case idBrowse:
		return browseFolder()
	case idRemove:
		idx := int32(send(folderList, 0x188, 0, 0))
		if idx < 0 || int(idx) >= len(folders) {
			return errors.New("请先选择要移除的文件夹。")
		}
		folders = slices.Delete(folders, int(idx), int(idx)+1)
		status = "仅从列表移除，原图不受影响。请保存设置。"
		refillFolders(int(idx))
		return nil
	case idAuto:
		return toggleStartup()
	case idShow:
		checkDisplays()
		showPanel()
		return nil
	case idPeek:
		checkDisplays()
		return openPeek()
	case idHide:
		return hidePanel()
	case idQuit:
		user.NewProc("DestroyWindow").Call(mainWindow)
		return nil
	case idPrev, idNext:
		checkDisplays()
		if err := manualNavigate(id == idPrev); err != nil {
			return err
		}
		if rotating() {
			return setRotationTimer()
		}
		return nil
	case idStart:
		if plan.Paused {
			return nil
		}
		if rotating() {
			stopWall()
			return nil
		}
	case idSave, idPreview, idInstall:
	default:
		return nil
	}
	s, p, err := configure()
	if err != nil {
		return err
	}
	switch id {
	case idStart:
		return startWallpaper(s, p)
	case idPreview, idInstall:
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if id == idPreview {
			return exec.Command(exe, "/s").Start()
		}
		scr := filepath.Join(filepath.Dir(exe), "PhotoRotator.scr")
		if _, err = os.Stat(scr); err != nil {
			return err
		}
		// Invoke the same shell action as right-clicking the .scr file and choosing Install.
		result, _, _ := shell.NewProc("ShellExecuteW").Call(mainWindow,
			uintptr(unsafe.Pointer(wide("install"))), uintptr(unsafe.Pointer(wide(scr))), 0, 0, 1)
		if result <= 32 {
			return fmt.Errorf("无法打开系统安装窗口（%d）。请右键选择“安装”：\n%s", result, scr)
		}
		status = "请在系统窗口设置空闲等待时间，选择 PhotoRotator，点击“确定”。"
		refreshPanel()
	}
	return nil
}

func panelProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	if vaultPanelMessage(hwnd, msg, w, l) {
		return 0
	}
	if msg == wmShellWallpaper {
		return receiveShellWallpaper(l)
	}
	if hwnd == mainWindow && flowEvent(msg, w, l) {
		return 0
	}
	if mini.active && miniEvent(msg, w, l) {
		return 0
	}
	if mini.active {
		switch msg {
		case 0x7b, 0xa5: // WM_CONTEXTMENU, WM_NCRBUTTONUP
			hideMiniPreview()
			describeError(miniMenu(false))
			refreshPanel()
			return 0
		case 0x100:
			if w == 27 {
				showPanel()
				return 0
			}
		case 0x20: // WM_SETCURSOR
			if _, ok := playerKey(childID(w)); ok && w != hwnd {
				setHotPlayerButton(w)
				cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32649)
				user.NewProc("SetCursor").Call(cursor)
				return 1
			}
		}
	}
	if msg == 0x7e || msg == 0x219 || (taskbarCreated != 0 && uintptr(msg) == taskbarCreated) {
		displays.detectAt = time.Now().Add(time.Second)
		if msg == 0x7e && services {
			n, _, _ := user.NewProc("GetSystemMetrics").Call(80)
			p := automationPoll(int(n))
			if p.Safe {
				updatePlan(p)
			}
		}
	}
	if taskbarCreated != 0 && uintptr(msg) == taskbarCreated {
		trayReady = false
		ensureTray()
		return 0
	}
	switch msg {
	case 0x312:
		describeError(safetyCommand(w))
	case wmShortcut:
		if advanced.window == 0 && l != 0 && l == keysRunning.thread && (w == deleteLeftID || w == deleteRightID) {
			handleScreenRecycle(w)
			return 0
		}
		if l != 0 && l == keysRunning.thread && (w == idPrev || w == idNext) && !displays.busy && advanced.window == 0 {
			checkDisplays()
			if wall == nil || (w == idPrev && !canGoBack()) {
				return 0
			}
			if err := command(w); err != nil {
				status = err.Error()
				refreshPanel()
			}
		}
	case 0x84: // WM_NCHITTEST
		return panelHitTest(hwnd, w, l)
	case 0x216: // WM_MOVING
		mini.floatingAnchor = rect{}
		dock.moving = true
		return 1
	case 0x232: // WM_EXITSIZEMOVE
		dock.finishMove()
		checkpoint()
	case wmSize:
		if w != 1 && hwnd == mainWindow {
			defer photoUI.resize()
		}
		if w == 1 && dock.tab != 0 {
			dock.detach()
		}
	case 0x218: // WM_POWERBROADCAST
		if w == 18 { // PBT_APMRESUMEAUTOMATIC
			lanWake()
		}
		return 1
	case 0x7e, 0x1a: // WM_DISPLAYCHANGE, WM_SETTINGCHANGE (SPI_SETWORKAREA)
		if msg == 0x1a && appearance.Theme == 0 {
			repaintTheme()
		}
		if dock.tab != 0 && (msg == 0x7e || w == 0x2f) {
			dock.reposition()
		}
	case wmClose:
		if err := hidePanel(); err != nil {
			user.NewProc("DestroyWindow").Call(hwnd)
		}
	case wmPaint:
		paintPanel(hwnd)
	case 0x2b:
		return drawControl(l)
	case 0x14:
		return 1
	case 0x133, 0x134:
		gdi.NewProc("SetTextColor").Call(w, rgb(ink))
		gdi.NewProc("SetBkColor").Call(w, rgb(white))
		if darkUI {
			return nightBrush
		}
		return whiteBrush
	case 0x233:
		dropFolders(w)
	case wmCommand:
		if err := command(w & 0xffff); err != nil {
			alert(err.Error())
		}
	case wmTimer:
		if w == idFileSync {
			syncManager.tick()
			return 0
		}
		if w == screenNoticeTimer {
			dismissScreenNotice()
			return 0
		}
		if w == serviceTimer {
			serviceTick()
			return 0
		}
		if w == miniHoverTimer {
			p, ok := cursorPoint()
			if !ok || mini.hot == 0 || !windowBounds(mini.hot).contains(p) {
				setHotPlayerButton(0)
			}
			return 0
		}
		if w == desktopTimer {
			checkDisplays()
			return 0
		}
		if w == edgeTimer {
			dock.tick()
			return 0
		}
		if w == trayTimer {
			ensureTray()
			return 0
		}
		if w == 1 && rotating() && !displays.busy {
			previousDesktop := displays.desktop.id
			checkDisplays()
			if previousDesktop != displays.desktop.id {
				return 0
			}
			if !rotating() {
				return 0
			}
			if err := advanceDueDisplays(time.Now()); err != nil {
				status = tr("下次换图会重试。") + err.Error()
				refreshPanel()
			}
		}
	case wmTray:
		switch l {
		case 0x202:
			if needsSetup && !privateMode() {
				describeError(openHub(idWelcome))
				return 0
			}
			if restoreMini && !mini.active {
				restoreMini = false
				setMiniMode(true)
			} else {
				showPanel()
			}
		case 0x205:
			trayMenu()
		}
	case 0x11:
		checkpoint()
		return 1
	case wmDestroy:
		syncManager.stop()
		dismissScreenNotice()
		checkpoint()
		unregisterSafetyKeys()
		stopKeys()
		dock.detach()
		closePeek()
		if trayReady {
			notifyIcon(2)
			trayReady = false
		}
		user.NewProc("PostQuitMessage").Call(0)
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return v
	}
	return 0
}

const screenNoticeTimer = 0x5372

var screenNotice uintptr
var recycleAfter [2]time.Time

func dismissScreenNotice() {
	user.NewProc("KillTimer").Call(mainWindow, screenNoticeTimer)
	if screenNotice != 0 {
		user.NewProc("DestroyWindow").Call(screenNotice)
		screenNotice = 0
	}
}

func showScreenNotice(slot int, text string) {
	dismissScreenNotice()
	if len(displays.screens) == 0 {
		return
	}
	area := displays.screens[max(0, min(slot, len(displays.screens)-1))].bounds
	width := min(int32(490), area.Right-area.Left)
	// Non-activating, topmost STATIC, with centered text and no taskbar button.
	h, err := createWindow(0x08000088, "STATIC", text, wsPopup|0x201, (area.Left+area.Right-width)/2, area.Bottom-160, width, 56, 0, 0)
	if err != nil {
		return
	}
	screenNotice = h
	send(h, 0x30, font, 1)
	user.NewProc("ShowWindow").Call(h, 4)
	user.NewProc("UpdateWindow").Call(h)
	user.NewProc("SetTimer").Call(mainWindow, screenNoticeTimer, 2200, 0)
}

func handleScreenRecycle(id uintptr) {
	side := iqText("左屏", "Left")
	if id == deleteRightID {
		side = iqText("右屏", "Right")
	}
	index := id - deleteLeftID
	// Discard queued presses from before the last replacement completed.
	tick, _, _ := kernel.NewProc("GetTickCount").Call()
	stamp, _, _ := user.NewProc("GetMessageTime").Call()
	age := time.Duration(uint32(tick-stamp)) * time.Millisecond
	if age > 2*time.Second || time.Now().Add(-age).Before(recycleAfter[index]) {
		return
	}
	if !displays.busy {
		checkDisplays()
	}
	slot, _ := screenTarget(id)
	if slot < 0 || displays.busy || privateMode() || vaultLocked() {
		showScreenNotice(slot, side+iqText(" · 当前无法回收，请检查屏幕或保护状态", " · Recycling unavailable"))
		return
	}
	showScreenNotice(slot, side+iqText(" · 正在换图…", " · Changing wallpaper…"))
	err := recycleScreen(id)
	if err != nil {
		describeError(err)
		showScreenNotice(slot, side+iqText(" · 未回收，请查看拾景状态", " · Not recycled. See status."))
		return
	}
	recycleAfter[index] = time.Now().Add(2 * time.Second)
	shellWindow, _, _ := user.NewProc("GetShellWindow").Call()
	if shellWindow != 0 {
		user.NewProc("RedrawWindow").Call(shellWindow, 0, 0, 0x85)
	}
	showScreenNotice(slot, side+iqText(" · 已换图，原图已移入拾景回收站", " · Changed. Previous photo recycled."))
}
