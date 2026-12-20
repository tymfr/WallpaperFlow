package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

var needsSetup, keysDeferred bool

func firstLaunch(mode string, profileErr error) bool {
	return (mode == "launch" || mode == "startup") && os.IsNotExist(profileErr)
}

func enablePlaybackKeys() {
	keysProblem = startKeys(current.Hotkeys)
	registerSafetyKey()
	vaultRegister(mainWindow)
	keysDeferred = false
}

func welcomeSettings(dirs []string, minutes string, split, independent bool) (settings, error) {
	s := current
	s.Directories = uniquePaths(dirs)
	s.Minutes, _ = strconv.Atoi(strings.TrimSpace(minutes))
	s.Mirror, s.SharedDesktops = !split, !independent
	return s, s.validate()
}

func welcomePlaylist(photos []string) (*playlist, error) {
	paths := albumQueue(availablePaths(photos))
	if len(paths) < 2 {
		return nil, errors.New(tr("至少需要两张符合筛选条件的图片。"))
	}
	// Keep the preview on the first screen, shuffle the remaining screens.
	shuffle(paths[1:], "")
	p := &playlist{dirs: activeDirs(), seed: slices.Clone(paths), queue: paths}
	if (customDisplays() && !slices.Equal(p.dirs, current.Directories)) || len(plan.Dirs) > 0 {
		// Existing per-monitor overrides and scene directories are authoritative.
		actual, err := queueFor(p.dirs, "")
		if err != nil {
			return nil, err
		}
		p.seed, p.queue = nil, actual
	}
	n := screenCount()
	group, err := p.selectSet(n, nil)
	if err != nil {
		return nil, err
	}
	p.record(group)
	next, err := p.reserve(n)
	if err != nil {
		return nil, err
	}
	if slices.Equal(group, next) {
		return nil, errors.New(tr("至少需要两张符合筛选条件的图片。"))
	}
	for _, path := range uniquePaths(append(slices.Clone(group), next...)) {
		if err := decodeSafetyImage(path); err != nil {
			return nil, fmt.Errorf("%s · %w", filepath.Base(path), err)
		}
	}
	return p, nil
}

// Keep the previous settings and running playlist until the selection is
// usable. A failed wallpaper update must not turn a draft into a profile.
func commitWelcome(s settings, photos []string) (err error) {
	if err = s.validate(); err != nil {
		return err
	}
	if privateMode() {
		return errors.New(tr("请先退出安全模式。"))
	}
	if plan.Paused || displays.busy {
		return errors.New(tr("场景已暂停或屏幕忙，请稍后重试。"))
	}
	old, previous, stopped, only := current, wall, paused, configOnly
	current = s
	p, err := welcomePlaylist(photos)
	if err != nil {
		current = old
		return err
	}
	defer func() {
		if err != nil {
			current, wall, paused, configOnly = old, previous, stopped, only
			_ = setRotationTimer()
		}
	}()
	wall, paused, configOnly = p, false, false
	if err = setRotationTimer(); err != nil {
		return err
	}
	if err = s.save(); err != nil {
		return err
	}
	if err = applyCurrentGroup(p.shown); err != nil {
		if needsSetup {
			return errors.Join(err, os.Remove(dataPath("settings.json")))
		}
		return errors.Join(err, old.save())
	}
	clear(displays.saved)
	needsSetup = false
	_ = os.Remove(dataPath(welcomeDraftFile))
	folders = slices.Clone(current.Directories)
	refillFolders(0)
	setText(timeEdit, strconv.Itoa(s.Minutes))
	setText(controlID(idFlowAdd), tr("添加照片"))
	if services && !catalogReady {
		known = nil
		catalogVersion = 0
		startCatalog(appBase)
	} else {
		rescan()
	}
	updateWallpaperStatus()
	afterChange(nil)
	syncControls()
	return nil
}

func startWelcome() error {
	s, err := welcomeSettings(wizard.dirs, editText(hub.minutes), ticked(hub.split), ticked(hub.independent))
	if err != nil {
		return err
	}
	photos := wizard.result.photos
	if len(photos) < 2 {
		return errors.New(tr("至少需要两张可用图片。"))
	}
	if len(photos) < len(displays.screens) && !s.Mirror {
		if !wizard.result.done {
			return errors.New(tr("正在检查更多图片…"))
		}
		s.Mirror = true
	}
	if err = commitWelcome(s, photos); err != nil {
		return err
	}
	if keysDeferred {
		enablePlaybackKeys()
	}
	status = tr("已开始轮换，关闭窗口后可从托盘山景图标找回。")
	if !trayReady {
		status = tr("已开始轮换，请保留窗口。")
	}
	if err = finishWelcome(); err != nil {
		status = err.Error()
	}
	if keysProblem != nil {
		status = tr("快捷键未启用，请打开高级设置。")
	}
	if autoStart != ticked(hub.auto) {
		if e := toggleStartup(); e != nil {
			status = e.Error()
		}
	}
	send(hub.window, wmClose, 0, 0)
	showDeskPage(false)
	if v, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow); v == 0 {
		showPanel()
	}
	refreshPanel()
	return nil
}
