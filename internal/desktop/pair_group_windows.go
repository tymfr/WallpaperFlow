package desktop

import (
	"errors"
	"fmt"
	"math"
	"os"
	"slices"
	"strings"
	"time"
)

const pairPalette = pairExplore + 1

// Called with the catalog read lock held. Keep the weakest color match
// relevant on the third (or later) display instead of pairing to #1 only.
func pairGroupScore(mode, slot int, chosen photoSet, c *localCatalog, first, item *catalogRow) int {
	if item == nil || skipRecommendation(item.Digest) || sensitivePending(item.Digest) {
		return 0
	}
	if mode >= pairPerson105 {
		return pairNew105(mode, slot, first, item)
	}
	if mode != pairPalette && mode != pairExhibit {
		return aiPairScore(mode, slot, len(chosen), first, item)
	}
	lowest, sum, n := 100, 0, 0
	for i, p := range chosen {
		if i == slot || p == "" {
			continue
		}
		r := c.rows[catKey(p)]
		if r == nil {
			continue
		}
		if item.Digest != "" && r.Digest == item.Digest {
			return 0
		}
		v := smartPairScore(pairHarmony, 1, r, item)
		if mode == pairExhibit {
			v = exhibitPair(r, item)
		}
		lowest = min(lowest, v)
		sum += v
		n++
	}
	if n == 0 {
		return 0
	}
	score := (lowest + sum/n) / 2
	if slot < len(displays.screens) && item.Width > 0 && item.Height > 0 {
		size := renderDisplay(displays.screens[slot])
		if size.valid() {
			aspect := float64(size.w) / float64(size.h)
			ratio := aspect * float64(item.Height) / float64(item.Width)
			score = (score*4 + int(math.Round(100*min(ratio, 1/ratio)))) / 5
		}
	}
	return score
}

type pairSceneRecord struct {
	Time    int64
	Devices []string
	Paths   photoSet
}

func sceneFromCurrent() (pairSceneRecord, error) {
	var s pairSceneRecord
	if wall == nil || len(displays.screens) < 2 || len(wall.shown) != len(displays.screens) || privateMode() || vaultLocked() || panoramaActive() || mirrorMode() {
		return s, errors.New("请连接多屏并使用每屏独立壁纸。")
	}
	s.Time = time.Now().Unix()
	s.Paths = slices.Clone(wall.shown)
	for _, m := range displays.screens {
		s.Devices = append(s.Devices, m.id)
	}
	_, err := s.arrange(displays.screens)
	return s, err
}
func (s pairSceneRecord) arrange(monitors []monitor) (photoSet, error) {
	if privateMode() || vaultLocked() || len(monitors) < 1 || len(s.Paths) != len(monitors) || len(s.Devices) != len(monitors) {
		return nil, errors.New("当前屏幕与保存的组合不一致。")
	}
	out := make(photoSet, len(s.Paths))
	for i, m := range monitors {
		j := slices.Index(s.Devices, m.id)
		if j < 0 || m.id == "" {
			return nil, errors.New("找不到原显示器。")
		}
		p := s.Paths[j]
		if !allowed(p) || !privacyLocalPath(p) || !albumSlotAllows(i, p) || len(slotDirectory(i)) > 0 && !pathUnder(p, slotDirectory(i)) || !pathUnder(p, activeDirs()) || !dailyVisible(p) {
			return nil, errors.New("组合中含有已隐藏、移出或不符合当前规则的图片。")
		}
		if info, e := os.Stat(p); e != nil || !info.Mode().IsRegular() || !photoFile(p) {
			return nil, errors.New("找不到组合中的原图。")
		}
		out[i] = p
	}
	return out, nil
}
func savePairScene() error {
	s, e := sceneFromCurrent()
	if e != nil {
		return e
	}
	var b journalBook
	if e = readJSON(journalArchiveFile, &b); e != nil {
		return e
	}
	b.Scenes = slices.DeleteFunc(b.Scenes, func(o pairSceneRecord) bool {
		return slices.Equal(o.Paths, s.Paths) && slices.Equal(o.Devices, s.Devices)
	})
	b.Scenes = append([]pairSceneRecord{s}, b.Scenes[:min(len(b.Scenes), 11)]...)
	return storeScenes(b)
}
func storeScenes(b journalBook) error {
	if e := atomicJSON(dataPath(journalArchiveFile), b); e != nil {
		return e
	}
	if journal != nil {
		journal.book.Scenes = b.Scenes
	}
	return nil
}
func restorePairMenu(remove bool) error {
	var book journalBook
	if e := readJSON(journalArchiveFile, &book); e != nil {
		return e
	}
	if len(book.Scenes) == 0 {
		return errors.New("还没有已收藏的组合。")
	}
	var items []navItem
	for i, s := range book.Scenes[:min(12, len(book.Scenes))] {
		label := fmt.Sprintf("%02d   ·   %s   ·   %d 屏", i+1, time.Unix(s.Time, 0).Format("01-02 15:04"), len(s.Paths))
		if remove {
			label = "删除   " + label
		} else if _, err := s.arrange(displays.screens); err != nil {
			label += "   ·   不可用"
		}
		items = append(items, navItem{uintptr(i + 1), strings.TrimSpace(label)})
	}
	action := navPopup(idPairSettings, items, nil)
	if action == 0 || action > uintptr(len(items)) || privateMode() || vaultLocked() {
		return nil
	}
	index := int(action) - 1
	if remove {
		book.Scenes = slices.Delete(book.Scenes, index, index+1)
		return storeScenes(book)
	}
	if wall == nil || displays.busy || len(wall.locks) > 0 || plan.Paused || len(plan.Dirs) > 0 || mirrorMode() || panoramaActive() {
		return errors.New("请先退出特殊场景并解锁各屏。")
	}
	set, e := book.Scenes[index].arrange(displays.screens)
	if e != nil {
		return e
	}
	return restoreSet(set)
}
