package desktop

import (
	"errors"
	"fmt"
	"os"

	"reflect"
	"slices"
	"strings"
	"time"
)

const serviceTimer = 6

var (
	lastPlanCheck, lastCatalogCheck time.Time
	rotationStart                   time.Time
	nextChange                      time.Time
	catalogVersion                  uint64
	known                           map[string]bool
	noTransition                    bool
)

func mirrorMode() bool { return current.Mirror || plan.Mirror || panoramaActive() }

var safetyError error
var retrySafetyAt time.Time
var configOnly bool
var wasPaused bool

func showSafety() error {
	safetyError = displaySafety()
	if safetyError != nil {
		retrySafetyAt = time.Now().Add(3 * time.Second)
	}
	refreshPanel()
	return safetyError
}

func safeOverlay(next AutomationPlan) AutomationPlan {
	if !next.Safe {
		return next
	}
	// A meeting must not discard the old multi-screen layout, locks or history.
	return AutomationPlan{Name: next.Name, Safe: true, Paused: true, Dirs: plan.Dirs, Mirror: plan.Mirror, Favorites: plan.Favorites, Brightness: plan.Brightness, Fade: plan.Fade, Minutes: plan.Minutes}
}
func closePrivateViews() {
	photoUI.reset()
	closeSettingsPane()
	closeLANShare()
	closeRotationDashboard()
	closeQuickSearch()
	productPrivate()
	aiPrivate.Store(privateMode())
	closeAIDesk()
	mediaPrivate()
	jobsPrivate()
	albumsPrivate()
	deskPrivate()
	if curateUI.window != 0 {
		user.NewProc("DestroyWindow").Call(curateUI.window)
	}
	hideMiniPreview()
	closePhotoViewer()
	closePeek()
	if opts.window != 0 {
		user.NewProc("DestroyWindow").Call(opts.window)
	}
	if gallery.window != 0 {
		user.NewProc("DestroyWindow").Call(gallery.window)
	}
}

func setRotationTimer() error {
	if !rotating() {
		user.NewProc("KillTimer").Call(mainWindow, 1)
		return nil
	}
	rotationStart = time.Now()
	nextChange = rotationStart.Add(time.Duration(interval()) * time.Minute)
	return armDisplayTimer(rotationStart, true)
}

func syncControls() {
	aiPrivate.Store(privateMode())
	if mainWindow == 0 {
		return
	}
	title := "开始轮换"
	if rotating() {
		title = "暂停轮换"
	} else if wall != nil {
		title = "继续轮换"
	}
	if plan.Paused {
		title = "场景暂停"
	}
	text := "安全壁纸"
	if privateMode() {
		title = "安全模式"
		text = "恢复壁纸"
		status = "安全模式已开启，轮换和预览均已暂停。"
	}
	setText(startBtn, title)
	updatePlayerTip(startBtn)
	setText(controlID(idSafe), text)
	enabled := func(id uintptr, on bool) {
		var f uintptr
		if on {
			f = 1
		}
		if h := controlID(id); h != 0 {
			user.NewProc("EnableWindow").Call(h, f)
		}
	}
	for _, id := range []uintptr{idPhotoStudio, idRotationSource, idSourceAction, idPeek, idLibrary, idAlbums, idHistory, idFavorites, idDedup, idJobs, idHomeRate, idHomeExif, idPickStar, idCurate, idPreview, idDifferent, idIndependent, idBrowse, idRemove, idSave, idOptions, idFolders, idStart, idFlowLock, idFlowExclude, idFlowDelete, idHomeFullscreen, idFlowFocus, idFlowAdd, idFlowLibrary, idAIStudio} {
		enabled(id, !privateMode() && !(id == idStart && plan.Paused))
	}
	updateNavigation()
	refreshPanel()
}

func controlID(id uintptr) uintptr {
	h, _, _ := user.NewProc("GetDlgItem").Call(mainWindow, id)
	return h
}

func toggleSafety() error {
	if plan.Safe && !prefs.Safety {
		return errors.New("当前场景要求使用安全壁纸。请先在场景设置中解除。")
	}
	if !prefs.Safety {
		prefs.Safety = true
		closePrivateViews()
		syncControls()
		setRotationTimer()
		err := showSafety()
		checkpoint()
		return errors.Join(err, prefs.save())
	}
	next := prefs
	next.Safety = false
	if err := next.save(); err != nil {
		return err
	}
	prefs = next
	syncControls()
	setRotationTimer()
	if privateMode() {
		return showSafety()
	}
	safetyError = nil
	if wall == nil {
		return nil
	}
	noTransition = true
	defer func() { noTransition = false }()
	return restoreGroup()
}

func updatePlan(next AutomationPlan) {
	next = safeOverlay(next)
	if reflect.DeepEqual(plan, next) {
		return
	}
	priorDirs := activeDirs()
	prevMirror, prevFav, wasSafe, previousOptions := mirrorMode(), favorOnly(), privateMode(), renderOptions()
	plan = next
	change := !slices.Equal(priorDirs, activeDirs()) || prevMirror != mirrorMode() || prevFav != favorOnly()
	if !slices.Equal(priorDirs, activeDirs()) {
		rescan()
	}
	if change {
		resetGroups()
	}
	if privateMode() {
		closePrivateViews()
	}
	syncControls()
	setRotationTimer()
	var err error
	if privateMode() {
		err = showSafety()
	} else if wall != nil && (change || wasSafe || previousOptions != renderOptions()) {
		noTransition = wasSafe
		err = restoreGroup()
		noTransition = false
	}
	if err != nil {
		status = tr("场景应用失败：") + err.Error()
	}
	checkpoint()
	refreshPanel()
}

func rescan() {
	sourceCounts = nil
	known = nil
	catalogVersion = 0
	if catalogReady {
		catalogScan(activeDirs())
		catalogFavorites(prefs.Favorites)
	}
}

func applyPreferences(reset bool) {
	if !services {
		return
	}
	if catalogReady {
		catalogFavorites(prefs.Favorites)
	}
	if reset {
		resetGroups()
		rescan()
	}
	if privateMode() {
		closePrivateViews()
	}
	syncControls()
	setRotationTimer()
	var err error
	if privateMode() {
		err = showSafety()
	} else if wall != nil {
		if reset {
			err = navigate(false)
		} else if len(wall.shown) > 0 {
			err = restoreGroup()
		}
	}
	if err != nil {
		status = err.Error()
	}
	checkpoint()
}

func warmNext() {
	if !services || privateMode() || wall == nil || len(wall.shown) == 0 {
		return
	}
	paths, e := wall.candidate(false, screenCount())
	if e == nil {
		renderPreload(displays.screens, wall.constrain(paths), renderOptions())
	}
}

func afterChange(previous photoSet) {
	if wall != nil && len(wall.shown) > 0 && !privateMode() {
		portraitWallpaper(wall.shown[min(len(wall.shown)-1, max(0, flowSlot()))])
	}
	if !services {
		return
	}
	recordWallVisit()
	if wall != nil && rotationEnabled() && !privateMode() {
		wall.commitRotation(previous)
	}
	if catalogReady {
		var fresh []string
		for i, path := range wall.shown {
			if i >= len(previous) || previous[i] != path {
				fresh = append(fresh, path)
			}
		}
		if len(fresh) > 0 {
			catalogPlayed(fresh)
			albumsRecordPlayback(previous, wall.shown, manualAdvance)
			countPhotosToday(len(fresh))
		}
	}
	warmNext()
	checkpoint()
	if dashboardRotation.h != 0 {
		refreshRotation()
	}
}

func allLists() []*playlist {
	var out []*playlist
	if wall != nil {
		out = append(out, wall)
	}
	for _, p := range displays.saved {
		if p != nil {
			out = append(out, p)
		}
	}
	return out
}

func mustSkip(path string) bool {
	if vaultHidden(path) || privateInput(path) != nil {
		return true
	}
	if item, ok := catalogLookup(path); ok && item.Broken {
		return true
	}
	_, err := os.Stat(path)
	return os.IsNotExist(err)
}
func syncCatalog() { syncPlaybackCatalog(false) }
func syncPlaybackCatalog(sourceChanged bool) {
	if !catalogReady {
		return
	}
	version := catalogRevision()
	if version == catalogVersion {
		return
	}
	catalogVersion = version
	attachJourney110()
	items := catalogPlayRefs(albumSharedMode() || hasScreenAlbums())
	dirs := activeDirs()
	latest := make(map[string]bool, len(items))
	for _, item := range items {
		if !item.Broken && pathUnder(item.Path, dirs) {
			latest[item.Path] = true
		}
	}
	if len(latest) == 0 && len(items) > 0 && !slices.ContainsFunc(items, func(item playRef) bool { return pathUnder(item.Path, dirs) }) {
		return
	}
	countSourceFiles(items, latest)
	active := rotationEnabled()
	for _, p := range allLists() {
		if active && len(latest) > 0 {
			p.syncRotation(latest)
			continue
		}
		if len(latest) >= len(p.seed) {
			p.seed = nil
		}
		members := make(map[string]bool)
		for _, v := range p.queue {
			members[v] = true
		}
		for _, v := range p.shown {
			members[v] = true
		}
		for _, v := range p.pending {
			members[v] = true
		}
		for _, set := range p.future {
			for _, v := range set {
				members[v] = true
			}
		}
		if known == nil && !sourceChanged {
			for _, set := range p.history {
				for _, v := range set {
					members[v] = true
				}
			}
		}
		for _, item := range items {
			if latest[item.Path] && !known[item.Path] && !members[item.Path] && allowed(item.Path) && albumQueueAllows(CatalogItem{Path: item.Path}) {
				p.queue = append(p.queue, item.Path)
			}
		}
		missing := func(path string) bool { return !latest[path] && mustSkip(path) }
		removed := func(set photoSet) bool { return slices.ContainsFunc(set, missing) }
		p.trimPending(removed)
		p.queue = slices.DeleteFunc(p.queue, missing)
		if sourceChanged {
			shuffle(p.queue, p.last)
		}
		p.queue = sceneOrder(aiOrder(catalogOrder(p.queue, prefs.Recommend)))
		p.history = slices.DeleteFunc(p.history, removed)
		p.forward = slices.DeleteFunc(p.forward, removed)
	}
	known = latest
	updateNavigation()
	if gallery.window != 0 {
		galleryReload(false)
	}
}

func serviceTick() {
	if !services || displays.busy {
		return
	}
	vaultTick()
	scenesTick()
	jobsTick()
	productTick()
	aiRuntimeTick()
	mediaTick()
	lanTick()
	albumsTick()
	deskTick()
	now := time.Now()
	if privateMode() && safetyError != nil && now.After(retrySafetyAt) {
		showSafety()
	}
	if now.Sub(lastPlanCheck) >= time.Second {
		lastPlanCheck = now
		updatePlan(automationPoll(len(displays.screens)))
		updateColor()
	}
	if now.Sub(lastCatalogCheck) >= 2500*time.Millisecond {
		lastCatalogCheck = now
		syncCatalog()
	}
	if mini.active {
		fraction := -1.0
		if rotating() && !rotationStart.IsZero() {
			fraction = float64(now.Sub(rotationStart)) / float64(nextChange.Sub(rotationStart))
		}
		miniProgress(fraction)
	}
}

func startCatalog(base string) {
	if err := catalogStart(base, activeDirs()); err != nil {
		loadWarning = err.Error()
	} else {
		catalogReady = true
		catalogFavorites(prefs.Favorites)
	}
}
func startServices(mode string) {

	base, err := dataDir()
	if err != nil {
		loadWarning = err.Error()
		return
	}
	appBase = base
	productStart()
	loadDisplayPolicy()
	loadDaylight()
	if err = os.MkdirAll(base, 0755); err != nil {
		loadWarning = err.Error()
		return
	}
	if err = readJSON("preferences.json", &prefs); err != nil || prefs.validate() != nil {
		prefs = preferences{Safety: true}
		loadWarning = "偏好文件异常，已进入安全模式。"
	}
	defaultRotation()
	portraitPrepared.Store(0)
	if localProtection.Load() {
		portraitPrepared.Store(int64(len(readPortraitSeed())))
	}
	if prefs.Fit == "" && portraitPrepared.Load() > 0 {
		prefs.Fit = "portrait-blur"
	}
	if err = automationInit(base); err != nil {
		loadWarning = err.Error()
	}
	plan = safeOverlay(automationPoll(len(displays.screens)))
	configureMini(prefs.PlayerSize, prefs.Opacity, prefs.Light)
	miniPreviewAllowed = func() bool { return !privateMode() }
	if err = renderInit(base); err != nil {
		loadWarning = err.Error()
	}
	if mode != "welcome" {
		startCatalog(base)
	}
	services = true
	initLANAuto(mode)
	if _, e := os.Stat(dataPath(lanJournalName)); e == nil {
		lanHistory()
		lanHistoryTick(time.Now())
	}
	albumPlaybackStart()
	aiRuntimeStart()
	jobsStart()
	mediaStart()
	configOnly = mode == "settings"
	deskStart()
	if mode == "welcome" {
		wall = nil
		paused = true
		setText(controlID(idFlowAdd), tr("继续设置"))
		status = tr("请选择图片目录并设置轮换间隔。")
		syncControls()
		user.NewProc("SetTimer").Call(mainWindow, serviceTimer, 500, 0)
		return
	}
	var snap playbackState
	if err = readJSON("playback.json", &snap); err != nil {
		snap = playbackState{}
		loadWarning = "上一份播放记录损坏，将新建记录。"
	}
	restoreSession(snap)
	albumReconcile()
	wasPaused = paused
	if configOnly {
		paused = true
	}
	if mode != "settings" && len(wall.shown) == 0 && !privateMode() && len(displays.screens) > 0 && !snap.Paused {
		// An upgrade can adopt the wallpapers already on screen if they belong to this collection.
		if d, e := connectWallpaper(); e == nil {
			var paths photoSet
			for _, m := range displays.screens {
				path, e := d.get(m.id)
				if e != nil || !pathUnder(path, activeDirs()) || !allowed(path) {
					break
				}
				paths = append(paths, path)
				if mirrorMode() {
					break
				}
			}
			d.close()
			if len(paths) == screenCount() && len(uniquePaths(paths)) == len(paths) {
				wall.record(paths)
			}
		}
	}
	syncControls()
	user.NewProc("SetTimer").Call(mainWindow, serviceTimer, 500, 0)
}

func startPlayback(mode string) error {
	if services && (mode == "settings" || mode == "welcome") && privateMode() {
		if e := showSafety(); e != nil {
			return e
		}
	}
	if vaultLocked() && (mode == "settings" || mode == "welcome") {
		return vaultPrompt()
	}
	if !services {
		return errors.New("无法初始化配置目录。")
	}
	if mode == "welcome" {
		showPanel()
		if privateMode() {
			return nil
		}
		return openHub(idWelcome)
	}
	if mode == "settings" {
		displayForm(mainWindow)
		return nil
	}
	if err := setRotationTimer(); err != nil {
		return err
	}
	if privateMode() {
		if e := showSafety(); e != nil {
			return e
		}
		if vaultLocked() && mode != "startup" {
			return vaultPrompt()
		}
		return nil
	}
	if plan.Paused && len(wall.shown) == 0 {
		return nil
	}
	if err := restoreGroup(); err != nil {
		return err
	}
	warmNext()
	checkpoint()
	if vaultLocked() && mode != "startup" {
		return vaultPrompt()
	}
	return nil
}

func shutdownServices() {
	lanAuto = lanAutoState{}
	closeLANShare()
	if recentLAN != nil {
		_ = recentLAN.flush(time.Now())
		recentLAN = nil
	}
	closeQuickSearch()
	scenesStop()
	productStop()
	closeAIDesk()
	albumPlaybackStop()
	restoreTheme()
	daylight = daylightOptions{}
	accentColor = 0
	mediaStop()
	jobsStop()
	albumsStop()
	aiRuntimeStop()
	deskStop()
	stopCuration()
	if !services {
		return
	}
	closePrivateViews()
	services = false
	if catalogReady {
		catalogStop()
		catalogReady = false
	}
	renderStop()
}

func timerSummary() string {
	state := "已暂停"
	if rotating() {
		state = "正在轮换"
	}
	if privateMode() {
		state = "安全模式"
	}
	if plan.Name != "" {
		state += " · " + plan.Name
	}
	return fmt.Sprintf("%s  ·  %d 分钟  ·  %d 个文件夹", state, interval(), len(activeDirs()))
}

func describeError(err error) {
	if err != nil {
		logEvent(appBase, "ERROR", "ui.action")
		status = strings.TrimSpace(err.Error())
		refreshPanel()
	}
}
