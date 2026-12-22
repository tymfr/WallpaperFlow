package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var appBase string
var restoreMini bool
var loadWarning string

func portablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "portable.flag")
}
func dataDir() (string, error) {
	if appBase != "" {
		return appBase, nil
	}
	if marker := portablePath(); marker != "" {
		if _, err := os.Stat(marker); err == nil {
			return filepath.Join(filepath.Dir(marker), "Data"), nil
		}
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "PhotoRotator"), nil
}
func dataPath(name string) string {
	base, err := dataDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, name)
}
func atomicJSON(path string, value any) error { return privateJSON(path, value) }
func readJSON(name string, value any) error {
	b, err := privacyReadFile(dataPath(name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, value)
}
func (pr preferences) save() error { return atomicJSON(dataPath("preferences.json"), pr) }
func (pr preferences) validate() error {
	if !pr.Director105.valid() || pr.ScoreGate.Basis < 0 || pr.ScoreGate.Basis >= scoreBasisCount || pr.ScoreGate.Minimum < 0 || pr.ScoreGate.Minimum > 100 || pr.Brightness < 0 || pr.Brightness > 100 || pr.Opacity < 0 || pr.Opacity > 100 || pr.PlayerSize < 0 || pr.PlayerSize > 200 || pr.PlayerLayout < miniClassic || pr.PlayerLayout > miniFloating {
		return errors.New("配置数值超出范围。")
	}
	switch pr.Fit {
	case "", "native", "center", "fill", "fit", "smart", "blur", "subject", "portrait-blur":
	default:
		return errors.New("未知的适配方式。")
	}
	for _, paths := range [][]string{pr.Favorites, pr.Excluded, {pr.SafeImage}} {
		for _, path := range paths {
			if path != "" && (!filepath.IsAbs(path) || strings.ContainsRune(path, 0)) {
				return errors.New("配置包含无效图片路径。")
			}
		}
	}
	return nil
}

type savedQueue struct {
	Rounds           rotationRounds `json:",omitempty"`
	Shown, Pending   photoSet
	Future           []photoSet `json:",omitempty"`
	History, Forward []photoSet
	Queue            []string
	Locks            map[int]string
}
type playbackState struct {
	Visits                       []wallVisit `json:",omitempty"`
	Dirs, Monitors               []string
	Mirror, Shared, Paused, Mini bool
	Docked                       bool
	Edge                         edgeSide
	MiniBounds, FullBounds       rect
	Desktops                     map[string]savedQueue
}

func snapshot(p *playlist) savedQueue {
	return vaultQueue(savedQueue{Rounds: p.rounds, Shown: p.shown, Pending: p.pending, Future: p.future,
		History: p.history, Forward: p.forward, Queue: p.queue, Locks: p.locks})
}

func screenIDs() []string {
	var out []string
	if !mirrorMode() {
		for _, m := range displays.screens {
			out = append(out, m.id)
		}
	}
	return out
}
func sessionID() string {
	if current.SharedDesktops {
		return "shared"
	}
	return displays.desktop.id
}
func stateSnapshot() playbackState {
	s := playbackState{Dirs: activeDirs(), Monitors: screenIDs(), Mirror: mirrorMode(), Shared: current.SharedDesktops, Paused: paused, Desktops: map[string]savedQueue{}, Mini: mini.active || restoreMini, MiniBounds: mini.last, FullBounds: mini.full}
	s.Visits = visitSnapshot(labTimeline)
	s.Docked = dock.tab != 0
	s.Edge = dock.side
	if configOnly {
		s.Paused = wasPaused
	}
	if mainWindow != 0 {
		r := windowBounds(mainWindow)
		if r.Left > -30000 && r.Right > r.Left {
			if mini.active {
				s.MiniBounds = r
				if mini.expanded && mini.floatingAnchor != (rect{}) {
					s.MiniBounds = mini.floatingAnchor
				}
			} else {
				s.FullBounds = r
			}
		}
	}
	for id, p := range displays.saved {
		if p != nil {
			s.Desktops[id] = snapshot(p)
		}
	}
	if wall != nil {
		s.Desktops[sessionID()] = snapshot(wall)
	}
	return s
}
func checkpoint() {
	if !services || wall == nil {
		return
	}
	if err := atomicJSON(dataPath("playback.json"), stateSnapshot()); err != nil {
		status = tr("保存播放记录失败：") + err.Error()
	}
}

func (s playbackState) playlists(dirs []string, count int) map[string]*playlist {
	out := map[string]*playlist{}
	if !slices.Equal(s.Dirs, dirs) || s.Mirror != mirrorMode() || s.Shared != current.SharedDesktops || !slices.Equal(s.Monitors, screenIDs()) {
		return out
	}
	valid := func(set photoSet) bool {
		if !validSet(set, count) {
			return false
		}
		for _, path := range set {
			if vaultHidden(path) || !pathUnder(path, dirs) {
				return false
			}
		}
		return true
	}
	for id, q := range s.Desktops {
		q = vaultQueue(q)
		p := &playlist{dirs: dirs, locks: q.Locks, rounds: q.Rounds}
		if valid(q.Shown) {
			p.shown = q.Shown
			p.last = q.Shown[0]
		}
		if valid(q.Pending) {
			p.pending = q.Pending
			for _, group := range q.Future {
				if !valid(group) || len(p.future) == flowQueueSize-1 {
					break
				}
				p.future = append(p.future, group)
			}
		}
		for _, list := range q.History {
			if valid(list) {
				p.history = append(p.history, list)
			}
		}
		for _, list := range q.Forward {
			if valid(list) {
				p.forward = append(p.forward, list)
			}
		}
		for _, path := range q.Queue {
			if pathUnder(path, dirs) && allowed(path) {
				p.queue = append(p.queue, path)
			}
		}
		for i, path := range p.locks {
			if i < 0 || i >= len(p.shown) || p.shown[i] != path {
				delete(p.locks, i)
			}
		}
		p.cleanLocks(count)
		out[id] = p
	}
	return out
}

func restoreSession(s playbackState) {
	labTimeline = visitSnapshot(s.Visits)
	mini.last = s.MiniBounds
	if mini.last.Right != 0 {
		w, h := miniDimensions()
		mini.last.Right = mini.last.Left + w
		mini.last.Bottom = mini.last.Top + h
	}
	if s.FullBounds.Right > s.FullBounds.Left {
		r := s.FullBounds
		if work, ok := monitorWork(point{r.Left, r.Top}); ok {
			bounds := windowBounds(mainWindow)
			r.Right, r.Bottom = r.Left+bounds.Right-bounds.Left, r.Top+bounds.Bottom-bounds.Top
			r = fitWindow(r, work)
			user.NewProc("SetWindowPos").Call(mainWindow, 0, uintptr(r.Left), uintptr(r.Top), 0, 0, swpNoSize|swpNoActivate|4)
		}
	}
	restoreMini = s.Mini && !configOnly && !vaultLocked()
	if s.Docked && s.Edge <= edgeBottom && !configOnly && !vaultLocked() {
		r := s.FullBounds
		if s.Mini {
			r = mini.last
		} else if mainWindow != 0 {
			r = windowBounds(mainWindow)
		}
		if work, ok := monitorWork(point{r.Left, r.Top}); ok {
			if target, ok := placeAtEdge(r, work, s.Edge); ok {
				if s.Mini {
					applyPlayerLayout(true, target)
				}
				p, _ := cursorPoint()
				dock.side = s.Edge
				dock.attach(target, p)
				restoreMini = false
			}
		}
	}
	displays.saved = s.playlists(activeDirs(), screenCount())
	wall = displays.saved[sessionID()]
	delete(displays.saved, sessionID())
	if wall == nil {
		wall = &playlist{dirs: activeDirs()}
	}
	paused = s.Paused
}

type backup struct {
	Version     int
	Settings    settings
	Preferences preferences
	Rules       json.RawMessage
}

func makeBackup() backup {
	rules, _ := privacyReadFile(dataPath("rules.json"))
	if len(rules) == 0 {
		rules = nil
	}
	return backup{1, current, prefs, rules}
}
func (b backup) validate() error {
	if b.Version != 1 {
		return errors.New("不支持的备份格式。")
	}
	if err := b.Settings.validate(); err != nil {
		return err
	}
	if err := validateKeys(b.Settings.Hotkeys.effective()); err != nil {
		return err
	}
	if err := b.Preferences.validate(); err != nil {
		return err
	}
	if len(b.Rules) > 0 && string(b.Rules) != "null" {
		return automationValidate(b.Rules)
	}
	return nil
}
func (b backup) write(base string) error {
	if err := b.validate(); err != nil {
		return err
	}
	if len(b.Rules) > 0 && string(b.Rules) != "null" {
		if err := atomicJSON(filepath.Join(base, "rules.json"), b.Rules); err != nil {
			return err
		}
	} else if err := os.Remove(filepath.Join(base, "rules.json")); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := atomicJSON(filepath.Join(base, "preferences.json"), b.Preferences); err != nil {
		return err
	}
	return atomicJSON(filepath.Join(base, "settings.json"), b.Settings)
}

func importBackup(path string) error {
	data, err := privacyReadFile(path)
	if err != nil {
		return err
	}
	var b backup
	if err = json.Unmarshal(data, &b); err != nil {
		return err
	}
	if err = b.validate(); err != nil {
		return err
	}
	old := makeBackup()
	// Never silently exit a currently active privacy mode.
	b.Preferences.Safety = prefs.Safety
	if err = atomicJSON(dataPath("before-import.json"), old); err != nil {
		return err
	}
	unregisterSafetyKeys()
	defer registerSafetyKey()
	stopKeys()
	if err = startKeys(b.Settings.Hotkeys); err != nil {
		keysProblem = startKeys(old.Settings.Hotkeys)
		return err
	}
	if err = b.write(appBase); err == nil {
		err = automationInit(appBase)
	}
	if err != nil {
		stopKeys()
		keysProblem = startKeys(old.Settings.Hotkeys)
		return errors.Join(err, old.write(appBase), automationInit(appBase))
	}
	current, prefs = b.Settings, b.Preferences
	keysProblem = nil

	folders = slices.Clone(current.Directories)
	refillFolders(0)
	setText(timeEdit, fmt.Sprint(current.Minutes))
	plan = safeOverlay(automationPoll(len(displays.screens)))
	configureMini(prefs.PlayerSize, prefs.Opacity, prefs.Light)
	applyPreferences(true)
	return nil
}

func portableToggle() error {
	marker := portablePath()
	if marker == "" {
		return errors.New("未找到程序目录。")
	}
	_, e := os.Stat(marker)
	enabled := e == nil
	dst := filepath.Join(filepath.Dir(marker), "Data")
	if enabled {
		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		dst = filepath.Join(cache, "PhotoRotator")
	}
	if err := makeBackup().write(dst); err != nil {
		return err
	}
	if wall != nil {
		if err := atomicJSON(filepath.Join(dst, "playback.json"), stateSnapshot()); err != nil {
			return err
		}
	}
	if enabled {
		return os.Remove(marker)
	}
	return os.WriteFile(marker, []byte(time.Now().Format(time.RFC3339)), 0644)
}
