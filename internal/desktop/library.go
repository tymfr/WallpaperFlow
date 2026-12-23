package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"photo-rotator/internal/rotation"
)

type event105 struct {
	Digest string
	When   int64
	Kind   int
}
type learning105 struct {
	Enabled        bool
	Recent, Backup []event105
}
type preferences struct {
	Prints111                                map[string]print111 `json:",omitempty"`
	Links111                                 map[string]string   `json:",omitempty"`
	Rejected111                              map[string]bool     `json:",omitempty"`
	Bind110                                  map[string]uint8    `json:",omitempty"`
	Learning105                              learning105         `json:",omitzero"`
	Director105                              director105         `json:",omitzero"`
	ScoreGate                                scoreGate           `json:",omitempty"`
	FavoriteTimes                            map[string]int64    `json:",omitempty"`
	Rotation                                 rotation.Config     `json:",omitempty"`
	Favorites, Excluded                      []string
	FavoritesOnly, Recommend, Adaptive, Fade bool
	Fit                                      string
	Brightness                               int
	Safety                                   bool
	SafeImage                                string
	PlayerSize, Opacity                      int
	PlayerLayout                             int `json:",omitempty"`
	Light                                    bool
}

var prefs preferences
var plan AutomationPlan
var services, catalogReady bool

func activeDirs() []string {
	if len(plan.Dirs) > 0 {
		return plan.Dirs
	}
	return screenDirectories(current.Directories)
}
func interval() int {
	if plan.Minutes > 0 {
		return plan.Minutes
	}
	return current.Minutes
}
func privateMode() bool { return prefs.Safety || plan.Safe }
func favorOnly() bool   { return prefs.FavoritesOnly || plan.Favorites }
func renderOptions() RenderOptions {
	bright := prefs.Brightness
	if plan.Brightness > 0 {
		bright = plan.Brightness
	}
	mode := prefs.Fit
	if mode == "" {
		mode = "native"
	}
	if panoramaActive() {
		mode = "panorama"
	}
	return RenderOptions{Mode: mode, Subject: prefs.Fit == "subject", Portrait: prefs.Fit == "portrait-blur" && mode == "panorama", Brightness: bright, Fade: prefs.Fade || plan.Fade || daylight.Effect > 0, Effect: daylight.Effect}
}
func pathIndex(list []string, path string) int {
	return slices.IndexFunc(list, func(p string) bool { return strings.EqualFold(path, p) })
}
func togglePath(list []string, path string) []string {
	out := slices.Clone(list)
	i := pathIndex(out, path)
	if i < 0 {
		return append(out, path)
	}
	return slices.Delete(out, i, i+1)
}
func allowed(path string) bool {
	return path != "" && !vaultHidden(path) && pathIndex(prefs.Excluded, path) < 0 && (!favorOnly() || pathIndex(prefs.Favorites, path) >= 0)
}
func availablePaths(paths []string) []string {
	blocked := map[string]bool{}
	fav := map[string]bool{}
	for _, path := range prefs.Excluded {
		blocked[strings.ToLower(path)] = true
	}
	if favorOnly() {
		for _, path := range prefs.Favorites {
			fav[strings.ToLower(path)] = true
		}
	}
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		k := strings.ToLower(path)
		if path != "" && !vaultHidden(path) && !blocked[k] && (!favorOnly() || fav[k]) {
			out = append(out, path)
		}
	}
	return out
}
func queueFor(dirs []string, last string) ([]string, error) {
	paths, err := collectPhotos(dirs)
	if err != nil {
		return nil, err
	}
	paths = availablePaths(paths)
	paths = albumQueue(paths)
	shuffle(paths, last)
	if catalogReady && !rotationEnabled() {
		paths = catalogOrder(paths, prefs.Recommend)
		paths = aiOrder(paths)
		paths = sceneOrder(paths)
	}
	if len(paths) == 0 {
		return nil, errors.New("当前目录没有符合筛选条件的可用图片。")
	}
	return paths, nil
}

func (p *playlist) lock(i int) error {
	p.deck = nil
	if i < 0 || i >= len(p.shown) {
		return errors.New("当前屏幕没有可锁定的图片。")
	}
	if p.locks == nil {
		p.locks = map[int]string{}
	}
	if _, ok := p.locks[i]; ok {
		delete(p.locks, i)
	} else {
		p.locks[i] = p.shown[i]
	}
	p.clearPending()
	return nil
}
func (p *playlist) clearPending() {
	p.requeue(p.pending)
	p.pending = nil
	for _, set := range p.future {
		p.requeue(set)
	}
	p.future = nil
}
func (p *playlist) requeue(set photoSet) {
	for _, path := range set {
		if !slices.Contains(p.shown, path) && !slices.Contains(p.queue, path) && allowed(path) {
			p.queue = append(p.queue, path)
		}
	}
}

// A change near the tail shouldn't invalidate an already displayed preview.
func (p *playlist) trimPending(remove func(photoSet) bool) {
	if remove(p.pending) {
		p.clearPending()
		return
	}
	if i := slices.IndexFunc(p.future, remove); i >= 0 {
		for _, group := range p.future[i:] {
			p.requeue(group)
		}
		p.future = p.future[:i]
	}
}
func (p *playlist) cleanLocks(count int) {
	before := len(p.locks)
	for i, path := range p.locks {
		if i < 0 || i >= count || !allowed(path) {
			delete(p.locks, i)
			continue
		}
		if _, err := os.Stat(path); os.IsNotExist(err) {
			delete(p.locks, i)
		}
	}
	if len(p.locks) != before {
		p.deck = nil
		p.clearPending()
	}
}

// On a round boundary, prefer images not already in the visible preview.
// Never discard a candidate: short albums and per-display feeds need them.
func deferPreviewRepeats(paths []string, previews []flowStep) {
	if len(previews) == 0 || len(paths) < 2 {
		return
	}
	seen := make(map[string]bool)
	for _, step := range previews {
		for _, path := range step.paths {
			seen[path] = true
		}
	}
	var tail []string
	n := 0
	for _, path := range paths {
		if seen[path] {
			tail = append(tail, path)
			continue
		}
		paths[n] = path
		n++
	}
	copy(paths[n:], tail)
}

func (p *playlist) selectSet(count int, keep map[int]string, previews ...flowStep) (photoSet, error) {
	if count < 1 {
		return nil, errors.New("没有显示器。")
	}
	chosen := make(photoSet, count)
	var free []monitor
	for i := range chosen {
		chosen[i] = keep[i]
		if chosen[i] == "" && i < len(displays.screens) {
			free = append(free, displays.screens[i])
		}
	}
	if !slices.Contains(chosen, "") {
		return chosen, nil
	}
	refilling := len(p.queue) == 0
	if err := p.ensureQueue(); err != nil {
		return nil, err
	}
	if rotationEnabled() {
		return p.chooseRotation(chosen, previews)
	}
	if prefs.ScoreGate.active() && !hasRules95() {
		p.queue = slices.DeleteFunc(p.queue, func(path string) bool { return !scoreAllowed(path) })
	}
	if services && prefs.Adaptive && len(free) > 0 {
		p.queue = renderOrder(p.queue, p.shown, free)
	}
	if refilling {
		deferPreviewRepeats(p.queue, previews)
	}
	rescanned := false
	for slot := range chosen {
		if chosen[slot] != "" {
			continue
		}
		best, score := -1, -1
		dirs := slotDirectory(slot)
		for {
			if preferred := linkedChoice(slot, chosen, p.shown, p.queue); preferred >= 0 && (!hasRules95() || eligible95(slot, p.queue[preferred])) {
				best = preferred
				break
			}
			for j, path := range p.queue {
				if !allowed(path) || hasRules95() && !eligible95(slot, path) || !albumSlotAllows(slot, path) || len(dirs) > 0 && !pathUnder(path, dirs) {
					continue
				}
				rank := 3
				if slices.Contains(chosen, path) {
					rank = 0
				} else if slot < len(p.shown) && p.shown[slot] == path {
					rank = 1
				} else if slices.Contains(p.shown, path) {
					rank = 2
				}
				if rank > score {
					best, score = j, rank
				}
				if score == 3 {
					break
				}
			}
			if score > 1 || rescanned || score == 1 && len(p.shown) == 0 {
				break
			}
			// A new round may be needed to avoid reusing a pinned or selected image.
			paths, err := p.refill()
			if err != nil {
				return nil, err
			}
			deferPreviewRepeats(paths, previews)
			p.queue = paths
			if prefs.ScoreGate.active() && !hasRules95() {
				p.queue = slices.DeleteFunc(p.queue, func(path string) bool { return !scoreAllowed(path) })
			}
			rescanned = true
			best, score = -1, -1
		}
		if best < 0 {
			if len(dirs) > 0 {
				return nil, fmt.Errorf("显示器 %d 的图库没有可用图片，请检查目录与筛选。", slot+1)
			}
			for _, v := range chosen {
				if v != "" && albumSlotAllows(slot, v) && eligible95(slot, v) {
					chosen[slot] = v
					break
				}
			}
			if chosen[slot] == "" {
				return nil, errors.New("目录中没有可用的图片。")
			}
			continue
		}
		chosen[slot] = p.queue[best]
		p.queue = append(p.queue[:best], p.queue[best+1:]...)
	}
	if customDisplays() || displayPolicy.Mode != 0 || hasRules95() || hasScreenAlbums() {
		return chosen, nil
	}
	for i, path := range chosen {
		if keep[i] != "" || i >= len(p.shown) || path != p.shown[i] {
			continue
		}
		for j, other := range chosen {
			if keep[j] == "" && other != path && (j >= len(p.shown) || p.shown[j] != path) {
				chosen[i], chosen[j] = chosen[j], chosen[i]
				break
			}
		}
	}
	return chosen, nil
}

func (p *playlist) constrain(paths photoSet) photoSet {
	if len(p.locks) == 0 {
		return paths
	}
	out := slices.Clone(paths)
	for i, pinned := range p.locks {
		if i >= len(out) || i < 0 {
			continue
		}
		if j := slices.Index(out, pinned); j >= 0 && j != i {
			out[j] = out[i]
		}
		out[i] = pinned
	}
	return out
}
func (p *playlist) remember(paths photoSet) {
	if len(p.shown) > 0 && !slices.Equal(p.shown, paths) {
		p.history = append(p.history, p.shown)
		if len(p.history) > 1000 {
			p.history = p.history[1:]
		}
	}
	p.shown = paths
	p.last = paths[0]
}
func (p *playlist) record(paths photoSet) {
	p.remember(paths)
	p.forward = nil
	p.clearPending()
}

func (p *playlist) single(i int, path string, apply func(photoSet) error) error {
	if i < 0 || i >= len(p.shown) {
		return errors.New("请选择一块正在显示壁纸的屏幕。")
	}
	if p.locks[i] != "" {
		return fmt.Errorf("屏幕 %d 已锁定，请先解锁。", i+1)
	}
	trial := *p
	trial.queue = slices.Clone(p.queue)
	trial.clearPending()
	set := slices.Clone(p.shown)
	if path == "" {
		keep := map[int]string{}
		for j, v := range set {
			if i != j {
				keep[j] = v
			}
		}
		var err error
		set, err = trial.selectSet(len(set), keep)
		if err != nil {
			return err
		}
	} else {
		if !allowed(path) || !pathUnder(path, p.dirs) {
			return errors.New("请先解除排除或收藏筛选，并确认图片在当前绑定目录中。")
		}
		set[i] = path
	}
	if set[i] == p.shown[i] {
		return errors.New("没有其他可换图片。")
	}
	if err := apply(set); err != nil {
		return err
	}
	p.pending = nil
	p.future = nil
	p.queue, p.deck, p.rounds = trial.queue, trial.deck, trial.rounds
	p.record(set)
	return nil
}

func validSet(set photoSet, count int) bool {
	if len(set) != count || count == 0 {
		return false
	}
	for _, path := range set {
		if !allowed(path) {
			return false
		}
	}
	return true
}
func (p *playlist) prune() {
	p.deck = nil
	p.queue = availablePaths(p.queue)
	trim := func(set photoSet) bool { return !validSet(set, len(p.shown)) }
	p.trimPending(trim)
	p.history = slices.DeleteFunc(p.history, trim)
	p.forward = slices.DeleteFunc(p.forward, trim)
	p.cleanLocks(len(p.shown))
}
func (p *playlist) replaceFiltered(apply func(photoSet) error) error {
	if len(p.shown) == 0 || validSet(p.shown, len(p.shown)) {
		return nil
	}
	keep := map[int]string{}
	for i, v := range p.shown {
		if allowed(v) {
			keep[i] = v
		}
	}
	set, err := p.selectSet(len(p.shown), keep)
	if err != nil {
		return err
	}
	if apply != nil {
		if err := apply(set); err != nil {
			return err
		}
	}
	p.shown = set
	p.last = set[0]
	return nil
}

func pathUnder(path string, dirs []string) bool {
	if strings.ContainsRune(path, 0) || !filepath.IsAbs(path) {
		return false
	}
	for _, dir := range dirs {
		rel, err := filepath.Rel(dir, path)
		if err == nil && filepath.IsLocal(rel) {
			return true
		}
	}
	return false
}
