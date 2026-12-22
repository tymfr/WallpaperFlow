package desktop

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const desktopTimer = 4

type virtualDesktop struct {
	id            string
	number, total int
}

// Windows publishes the active desktop GUID and the ordered list in the
// current user's Explorer settings. Only read these values; never change them.
func readDesktop() virtualDesktop {
	key, err := registry.OpenKey(registry.CURRENT_USER, "Software\\Microsoft\\Windows\\CurrentVersion\\Explorer\\VirtualDesktops", registry.QUERY_VALUE)
	if err != nil {
		return virtualDesktop{}
	}
	defer key.Close()
	id, _, err := key.GetBinaryValue("CurrentVirtualDesktop")
	if err != nil || len(id) != 16 {
		return virtualDesktop{}
	}
	ids, _, _ := key.GetBinaryValue("VirtualDesktopIDs")
	d := virtualDesktop{id: hex.EncodeToString(id), total: len(ids) / 16}
	for i := 0; i < d.total; i++ {
		if slices.Equal(id, ids[16*i:16*i+16]) {
			d.number = i + 1
			break
		}
	}
	return d
}

var displays struct {
	screens  []monitor
	desktop  virtualDesktop
	saved    map[string]*playlist
	detectAt time.Time
	busy     bool
	retry    bool
}

func screenCount() int {
	if mirrorMode() {
		return 1
	}
	return max(1, len(displays.screens))
}

func desktopLabel() string {
	label := fmt.Sprintf(tr("%d 块屏幕"), max(1, len(displays.screens)))
	if d := displays.desktop; d.number > 0 {
		label += fmt.Sprintf(tr("   ·   桌面 %d / %d"), d.number, d.total)
	}
	return label
}

func initDisplays() func() {
	err := windows.CoInitializeEx(0, 2)
	if err == nil {
		displays.screens, _ = detectMonitors()
		if len(displays.screens) == 0 {
			displays.detectAt = time.Now().Add(3 * time.Second)
		}
	}
	displays.desktop = readDesktop()
	displays.saved = make(map[string]*playlist)
	user.NewProc("SetTimer").Call(mainWindow, desktopTimer, 600, 0)
	return func() {
		user.NewProc("KillTimer").Call(mainWindow, desktopTimer)
		if err == nil {
			windows.CoUninitialize()
		}
	}
}

func resetGroups() {
	clear(displays.saved)
	if wall != nil {
		wall = &playlist{dirs: activeDirs()}
	}
}

func switchDesktop(d virtualDesktop) bool {
	if d.id == "" || d.id == displays.desktop.id {
		if d.number > 0 {
			displays.desktop = d
		}
		return false
	}
	old := displays.desktop
	displays.desktop = d
	if wall == nil || current.SharedDesktops {
		return true
	}
	displays.saved[old.id] = wall
	wall = displays.saved[d.id]
	if hasRules95() {
		known = nil
		catalogVersion = 0
		if wall != nil {
			wall.deck = nil
			wall.clearPending()
			wall.forward = nil
			wall.queue = nil
			wall.seed = nil
		}
	}
	delete(displays.saved, d.id)
	if wall == nil {
		wall = &playlist{dirs: activeDirs()}
		// Prefer a completely different group on the first visit to a desktop.
		if wall.ensureQueue() == nil {
			used := map[string]bool{}
			for _, p := range displays.saved {
				for _, path := range p.shown {
					used[path] = true
				}
			}
			n := 0
			for i, path := range wall.queue {
				if !used[path] {
					wall.queue[n], wall.queue[i] = wall.queue[i], wall.queue[n]
					n++
				}
			}
			if n == 0 && len(wall.queue) > 1 && slices.Equal(displays.saved[old.id].shown, photoSet(wall.queue)) {
				wall.queue[0], wall.queue[1] = wall.queue[1], wall.queue[0]
			}
		}
	}
	return true
}

func applyCurrentGroup(paths photoSet) error {
	if privateMode() {
		return showSafety()
	}
	displays.busy = true
	defer func() { displays.busy = false }()
	if !services {
		return applyGroup(displays.screens, paths)
	}
	opts := renderOptions()
	if noTransition {
		opts.Fade = false
	}
	err := renderApply(displays.screens, paths, opts, applyGroup)
	if err == nil {
		systemPhotos = nil
	}
	return err
}

func restoreGroup() error {
	if privateMode() {
		return showSafety()
	}
	if wall == nil {
		return nil
	}
	if len(wall.shown) == screenCount() {
		if err := applyCurrentGroup(wall.shown); err == nil {
			updateWallpaperStatus()
			return nil
		} else if !os.IsNotExist(err) && !slices.ContainsFunc(wall.shown, mustSkip) {
			return err
		}
	}
	if slices.ContainsFunc(wall.shown, mustSkip) {
		wall.shown = nil
		wall.last = ""
		wall.locks = nil
	}
	return navigate(false)
}

func checkDisplays() {
	if displays.busy || displays.saved == nil {
		return
	}
	changed := switchDesktop(readDesktop())
	if changed && services {
		// Apply the destination desktop's privacy policy before restoring photos.
		updatePlan(automationPoll(len(displays.screens)))
	}
	if !displays.detectAt.IsZero() && time.Now().After(displays.detectAt) {
		displays.detectAt = time.Time{}
		screens, err := detectMonitors()
		if err != nil {
			displays.detectAt = time.Now().Add(5 * time.Second)
		} else if !slices.Equal(screens, displays.screens) {
			before := screenIDs()
			displays.screens = screens
			if !slices.Equal(before, screenIDs()) || len(displayPolicy.Devices) > 0 {
				resetGroups()
				rescan()
			}
			layoutMonitors()
			if services {
				updatePlan(automationPoll(len(screens)))
			}
			changed = true
		}
	}
	if !changed && !displays.retry {
		return
	}
	displays.retry = false
	noTransition = true
	defer func() { noTransition = false }()
	if err := restoreGroup(); err != nil {
		status = tr("恢复当前桌面壁纸失败：") + err.Error()
		displays.retry = changed
	}
	if rotating() {
		setRotationTimer()
	}
	updateNavigation()
	refreshPanel()
	checkpoint()
}

func updateWallpaperStatus() {
	hideMiniPreview()
	names := make([]string, len(wall.shown))
	for i, path := range wall.shown {
		names[i] = filepath.Base(path)
	}
	status = tr("当前壁纸   /   ") + strings.Join(names, "   ·   ")
	if gallery.window != 0 {
		galleryReload(false)
	}
	refreshPeek()
	refreshPanel()
}

func toggleDisplayMode(id uintptr) error {
	s := current
	if id == idDifferent {
		s.Mirror = !s.Mirror
	} else {
		s.SharedDesktops = !s.SharedDesktops
	}
	if err := s.save(); err != nil {
		return err
	}
	current = s
	defer checkpoint()
	if id == idDifferent {
		resetGroups()
		if services {
			rescan()
		}
	} else {
		clear(displays.saved)
	}
	updateNavigation()
	refreshPanel()
	if wall != nil && id == idDifferent {
		if err := navigate(false); err != nil {
			return err
		}
		if rotating() {
			return setRotationTimer()
		}
	}
	return nil
}
