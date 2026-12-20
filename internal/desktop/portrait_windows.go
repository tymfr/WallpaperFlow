package desktop

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var portraitCurrent atomic.Pointer[string]

func portraitWallpaper(path string) { portraitCurrent.Store(&path) }

type portraitConfig struct {
	Folder           string
	Mix              [3]int
	LearnOff         bool
	Month, Previous  string
	Signals, History map[string]int
}

var portraitPrefs struct {
	sync.Mutex
	portraitConfig
	dirty bool
}
var portraitDefaults = [3]int{75, 15, 10}

func portraitValidate(mix [3]int) bool {
	return mix[0] >= 0 && mix[1] >= 0 && mix[2] >= 0 && mix[0] <= 100 && mix[1] <= 100 && mix[2] <= 100 && mix[0]+mix[1]+mix[2] == 100
}
func portraitStart() {
	portraitInvalidate()
	var c portraitConfig
	if readJSON("portrait.json", &c) != nil {
		c = portraitConfig{}
	}
	if !portraitValidate(c.Mix) {
		c.Mix = portraitDefaults
	}
	portraitPrefs.Lock()
	portraitPrefs.portraitConfig = c
	portraitPrefs.dirty = false
	portraitPrefs.Unlock()
}
func portraitSave() error {
	portraitPrefs.Lock()
	defer portraitPrefs.Unlock()
	if !portraitPrefs.dirty {
		return nil
	}
	if e := atomicJSON(dataPath("portrait.json"), portraitPrefs.portraitConfig); e != nil {
		return e
	}
	portraitPrefs.dirty = false
	return nil
}
func portraitSettings(mix [3]int, off bool) error {
	if !portraitValidate(mix) {
		return errors.New("三项比例请填写 0 到 100 的整数，合计应为 100。")
	}
	portraitPrefs.Lock()
	old := portraitPrefs.portraitConfig
	portraitPrefs.LearnOff, portraitPrefs.Mix = off, mix
	portraitPrefs.dirty = true
	portraitPrefs.Unlock()
	if err := portraitSave(); err != nil {
		portraitPrefs.Lock()
		portraitPrefs.portraitConfig = old
		portraitPrefs.Unlock()
		return err
	}
	return nil
}
func portraitReset() error {
	if e := portraitForgetSeed(); e != nil {
		return e
	}
	portraitPrefs.Lock()
	portraitPrefs.Signals = nil
	portraitPrefs.History = nil
	portraitPrefs.Month = ""
	portraitPrefs.Previous = ""
	portraitPrefs.dirty = true
	portraitPrefs.Unlock()
	return portraitSave()
}
func portraitPolicy() ([3]int, bool) {
	portraitPrefs.Lock()
	defer portraitPrefs.Unlock()
	mix := portraitPrefs.Mix
	if !portraitValidate(mix) {
		mix = portraitDefaults
	}
	return mix, portraitPrefs.LearnOff
}
func portraitRecord(tags []string, delta int, explicit bool) bool {
	portraitPrefs.Lock()
	defer portraitPrefs.Unlock()
	if portraitPrefs.LearnOff && !explicit {
		return false
	}
	now := time.Now().Format("2006-01")
	if portraitPrefs.Month != now {
		portraitPrefs.Previous, portraitPrefs.Month = portraitPrefs.Month, now
		portraitPrefs.History, portraitPrefs.Signals = portraitPrefs.Signals, nil
	}
	if portraitPrefs.Signals == nil {
		portraitPrefs.Signals = map[string]int{}
	}
	for _, t := range tags {
		if t != "" {
			portraitPrefs.Signals[t] += delta
		}
	}
	portraitPrefs.dirty = true
	return true
}
func portraitMonthly() string {
	portraitPrefs.Lock()
	defer portraitPrefs.Unlock()
	today := time.Now()
	now := today.Format("2006-01")
	m := portraitPrefs.Signals
	if now != portraitPrefs.Month || len(m) == 0 {
		return tr("本月暂无新的偏好反馈")
	}
	var labels []string
	for k := range m {
		labels = append(labels, k)
	}
	slices.Sort(labels)
	slices.SortStableFunc(labels, func(a, b string) int { return m[b] - m[a] })
	var terms []string
	for _, tag := range labels[:min(4, len(labels))] {
		terms = append(terms, fmt.Sprintf("%s %+d", studioTag(tag), m[tag]))
	}
	out := now + "    " + strings.Join(terms, "    ")
	if portraitPrefs.Previous == today.AddDate(0, -1, 1-today.Day()).Format("2006-01") && len(portraitPrefs.History) > 0 {
		tag := labels[0]
		out += fmt.Sprintf(tr("    ·    %s 较上月 %+d"), studioTag(tag), m[tag]-portraitPrefs.History[tag])
	}
	return out
}
func portraitTag(tags []string) bool {
	return slices.ContainsFunc(tags, func(tag string) bool {
		return slices.Contains([]string{"人像", "人物", "合影", "单人", "自拍", "肖像", "人像摄影", "美女", "写真", "portrait"}, tag)
	})
}
func portraitLabels(faces []subjectBox) []string {
	if len(faces) == 0 {
		return nil
	}
	tags := []string{"人像", "人物"}
	for _, f := range faces {
		// A touching boundary is a review hint only. Do not reject close-ups.
		if f.y < .45*f.h || f.x < .18*f.w || f.x+1.18*f.w > 1 || f.y+1.12*f.h > 1 {
			tags = append(tags, "头部贴边，请核对原图")
			break
		}
	}
	if len(faces) > 1 {
		return append(tags, "合影")
	}
	x := faces[0]
	tags = append(tags, "单人")
	if x.h > .29 {
		tags = append(tags, "近景人像")
	} else {
		tags = append(tags, "环境人像")
	}
	if x.x+x.w/2 > .38 && x.x+x.w/2 < .62 {
		tags = append(tags, "居中构图")
	} else {
		tags = append(tags, "偏侧构图")
	}
	if x.x > .28 {
		tags = append(tags, "左侧留白")
	}
	return tags
}
func portraitExtend(tags []string, extra []string) []string {
	for _, t := range extra {
		if !slices.Contains(tags, t) {
			tags = append(tags, t)
		}
	}
	return tags
}

func portraitOnly(tags []string) []string {
	return slices.DeleteFunc(slices.Clone(tags), func(t string) bool {
		return !slices.Contains([]string{"人像", "人物", "头部贴边，请核对原图", "单人", "合影", "近景人像", "环境人像", "居中构图", "偏侧构图", "左侧留白"}, t)
	})
}

// Position allocation uses the largest running deficit. Every source
// participates in the same deduplicated queue, even on short pages.
func portraitMix[T any](items []T, similar, fresh func(T) int, annotate func(*T, int)) []T {
	if len(items) < 2 {
		return items
	}
	ratios, _ := portraitPolicy()
	indexes := make([]int, len(items))
	for i := range items {
		indexes[i] = i
	}
	order := [3][]int{indexes, slices.Clone(indexes), slices.Clone(indexes)}
	for i, rank := range []func(T) int{similar, fresh} {
		slices.SortStableFunc(order[i+1], func(a, b int) int { return rank(items[b]) - rank(items[a]) })
	}
	out := make([]T, 0, len(items))
	used := make([]bool, len(items))
	var offsets, deficit [3]int
	for range items {
		slot := 0
		for j, weight := range ratios {
			deficit[j] += weight
			if deficit[j] > deficit[slot] {
				slot = j
			}
		}
		deficit[slot] -= 100
		list := order[slot]
		for used[list[offsets[slot]]] {
			offsets[slot]++
		}
		idx := list[offsets[slot]]
		used[idx] = true
		item := items[idx]
		if annotate != nil {
			annotate(&item, slot)
		}
		out = append(out, item)
	}
	return out
}
func portraitNovel(plays, score, pref int) int {
	return score*3 + 100 - pref - min(250, plays*35)
}
func portraitMatch(tags []string, profile map[string]int, pref int) int {
	best := 50
	for _, tag := range tags {
		best = max(best, profile[tag])
	}
	return best*3 + pref
}
