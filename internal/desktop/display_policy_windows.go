package desktop

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"
)

func loadDisplayPolicy() {
	loadWallLab()
	displayPolicy = displayBook{}
	clear(displayDue)
	var b displayBook
	if err := readJSON("displays.json", &b); err != nil || b.Mode < 0 || b.Mode > 4 {
		return
	}
	displayPolicy = b
}

func panoramaActive() bool {
	return displayPolicy.Mode == 4 && !current.Mirror && !plan.Mirror && len(displays.screens) > 1
}

func customDisplays() bool {
	return !mirrorMode() && len(plan.Dirs) == 0 && len(displayPolicy.Devices) > 0
}
func screenDirectories(base []string) []string {
	if !customDisplays() {
		return base
	}
	dirs := slices.Clone(base)
	for _, m := range displays.screens {
		if dir := displayPolicy.Devices[m.id].Directory; dir != "" && pathIndex(dirs, dir) < 0 {
			dirs = append(dirs, dir)
		}
	}
	return dirs
}
func slotDirectory(i int) []string {
	if screenAlbum(i) != "" {
		return current.Directories
	}
	if !customDisplays() || i >= len(displays.screens) {
		return nil
	}
	if dir := displayPolicy.Devices[displays.screens[i].id].Directory; dir != "" {
		return []string{dir}
	}
	return current.Directories
}

// Prefer the first image that meets a linked-mode constraint without
// forgetting the shuffled order or showing identical files on two screens.
func linkScore(mode int, screen monitor, first, item CatalogItem) int {
	switch mode {
	case 1:
		size := renderDisplay(screen)
		if item.Width <= 0 || item.Height <= 0 || !size.valid() {
			return 0
		}
		ratio := float64(item.Width*size.h) / float64(item.Height*size.w)
		return int(100 * min(ratio, 1/ratio))
	case 2:
		for _, tag := range item.Tags {
			if pathIndex(first.Tags, tag) >= 0 {
				return 100
			}
		}
		if item.Predicted != "" && item.Predicted == first.Predicted {
			return 85
		}
		if item.Category != "" && item.Category == first.Category {
			return 65
		}
	case 3:
		if len(first.Dominant) != 7 || len(item.Dominant) != 7 {
			return 0
		}
		var distance float64
		for i := 1; i <= 5; i += 2 {
			a, e1 := strconv.ParseInt(first.Dominant[i:i+2], 16, 32)
			b, e2 := strconv.ParseInt(item.Dominant[i:i+2], 16, 32)
			if e1 != nil || e2 != nil {
				return 0
			}
			distance += float64((a - b) * (a - b))
		}
		return 100 - int(math.Sqrt(distance)*100/442)
	}
	return 0
}

func linkedChoice(slot int, chosen, shown photoSet, paths []string) int {
	mode := displayPolicy.Mode
	if m := aiPairMode(); m > 0 && mode != 4 && catalogReady && slot < len(displays.screens) {
		if idx := aiPairChoice(m, slot, chosen, shown, paths); idx >= 0 {
			return idx
		}
	}
	if mode < 1 || mode > 3 || slot >= len(displays.screens) || (slot == 0 && mode > 1) || !catalogReady {
		return -1
	}
	first, _ := catalogLookup(chosen[0])
	best, score := -1, 0
	dirs := slotDirectory(slot)
	n := 0
	for i, path := range paths {
		if !allowed(path) || !albumSlotAllows(slot, path) || slices.Contains(chosen, path) || len(dirs) > 0 && !pathUnder(path, dirs) {
			continue
		}
		if slices.Contains(shown, path) {
			continue
		}
		item, ok := catalogLookup(path)
		if !ok || item.Broken {
			continue
		}
		value := linkScore(mode, displays.screens[slot], first, item)
		if value > score {
			score, best = value, i
		}
		n++
		if score == 100 || n >= 96 {
			break
		}
	}
	return best
}

func perScreenPeriods() map[string]time.Duration {
	var out map[string]time.Duration
	if customDisplays() && plan.Minutes == 0 {
		for _, m := range displays.screens {
			if n := displayPolicy.Devices[m.id].Minutes; n > 0 && n <= 1440 {
				if out == nil {
					out = make(map[string]time.Duration)
				}
				out[m.id] = time.Duration(n) * time.Minute
			}
		}
	}
	if len(out) > 0 {
		for _, m := range displays.screens {
			if out[m.id] == 0 {
				out[m.id] = time.Duration(max(1, interval())) * time.Minute
			}
		}
	}
	return out
}
func armDisplayTimer(now time.Time, reset bool) error {
	periods := perScreenPeriods()
	if len(periods) == 0 {
		return setTimer(mainWindow, interval())
	}
	if reset {
		clear(displayDue)
	}
	rotationStart = now
	nextChange = time.Time{}
	for id, period := range periods {
		if displayDue[id].IsZero() {
			displayDue[id] = now.Add(period)
		}
		if nextChange.IsZero() || displayDue[id].Before(nextChange) {
			nextChange = displayDue[id]
		}
	}
	ms := max(int64(100), nextChange.Sub(now).Milliseconds())
	if ok, _, e := user.NewProc("SetTimer").Call(mainWindow, 1, uintptr(ms), 0); ok == 0 {
		return e
	}
	return nil
}
func advanceDueDisplays(now time.Time) error {
	periods := perScreenPeriods()
	if len(periods) == 0 || wall == nil || len(wall.shown) != len(displays.screens) {
		if err := setRotationTimer(); err != nil {
			return err
		}
		return navigate(false)
	}
	keep := make(map[int]string)
	for i, m := range displays.screens {
		due := displayDue[m.id]
		if due.After(now) {
			keep[i] = wall.shown[i]
		} else {
			displayDue[m.id] = now.Add(periods[m.id])
		}
		if pinned := wall.locks[i]; pinned != "" {
			keep[i] = pinned
		}
	}
	if err := armDisplayTimer(now, false); err != nil {
		return err
	}
	if len(keep) == len(displays.screens) {
		return nil
	}
	// All unlocked screens are due. Consume the same group as manual
	// navigation, including forward history and the remaining reservations.
	if len(keep) == 0 || len(keep) == len(wall.locks) {
		return navigate(false)
	}
	before := wall.shown
	trial := *wall
	trial.queue = slices.Clone(wall.queue)
	// Keep the upcoming picture shown in the preview on each due screen.
	// Return any reserved but not-yet-due pictures to the head of the queue.
	if len(wall.pending) == len(before) {
		for i, p := range wall.pending {
			if keep[i] == "" && allowed(p) && !slices.Contains(before, p) {
				keep[i] = p
			} else if p != before[i] && allowed(p) && !slices.Contains(trial.queue, p) {
				trial.queue = append([]string{p}, trial.queue...)
			}
		}
	}
	trial.clearPending()
	set, err := trial.selectSet(len(before), keep)
	if err != nil {
		return err
	}
	if err = applyCurrentGroup(set); err != nil {
		return err
	}
	wall.queue, wall.deck, wall.rounds = trial.queue, trial.deck, trial.rounds
	wall.record(set)
	updateNavigation()
	updateWallpaperStatus()
	afterChange(before)
	return nil
}

func monitorUnion(screens []monitor) (rect, error) {
	if len(screens) == 0 {
		return rect{}, errors.New("没有可用的显示器")
	}
	r := screens[0].bounds
	for _, m := range screens {
		b := m.bounds
		if b.Right <= b.Left || b.Bottom <= b.Top {
			return rect{}, fmt.Errorf("显示器尺寸无效")
		}
		r = rect{min(r.Left, b.Left), min(r.Top, b.Top), max(r.Right, b.Right), max(r.Bottom, b.Bottom)}
	}
	return r, nil
}
func panoramaBox(all, screen rect, crop renderBox) renderBox {
	x := func(n int32) int { return crop.x + int(int64(n-all.Left)*int64(crop.w)/int64(all.Right-all.Left)) }
	y := func(n int32) int { return crop.y + int(int64(n-all.Top)*int64(crop.h)/int64(all.Bottom-all.Top)) }
	return renderBox{x(screen.Left), y(screen.Top), max(1, x(screen.Right)-x(screen.Left)), max(1, y(screen.Bottom)-y(screen.Top))}
}
