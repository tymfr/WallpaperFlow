package desktop

import (
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

func init() { english["AI 工作台"] = "AI Studio" }

var aiExcluded atomic.Pointer[map[string]bool]

func aiExclusions(paths []string) {
	out := make(map[string]bool, len(paths))
	for _, p := range paths {
		out[catKey(p)] = true
	}
	aiExcluded.Store(&out)
}
func aiDesktopLabels(labels []string, w, h int, m *aiMarks) []string {
	tags := slices.Clone(labels)
	if w > h {
		tags = append(tags, "横屏")
	} else if h > w {
		tags = append(tags, "竖屏")
	}
	if w >= 2*h && h > 0 {
		tags = append(tags, "超宽屏", "多屏")
	}
	if w >= 3840 && h >= 2160 {
		tags = append(tags, "4K")
	}
	if slices.Contains(tags, "夜景") || slices.Contains(tags, "深色") {
		tags = append(tags, "夜间桌面")
	}
	if m.Clean > 83 && m.Fit > 80 && !slices.Contains(tags, "办公") {
		tags = append(tags, "办公")
	}
	return tags
}
func aiCacheKey() string {
	aiService.Lock()
	v := aiService.conf.Revision
	aiService.Unlock()
	return fmt.Sprintf("ai-style3-v%d-%t-%d", aiVersion, aiModelReady("nima"), v)
}
func aiLearn(tags []string, change int) {
	if change == 0 || len(tags) == 0 || !portraitRecord(tags, change, false) {
		return
	}
	aiService.Lock()
	defer aiService.Unlock()
	c := &aiService.conf
	if c.Affinity == nil {
		c.Affinity = map[string]int{}
	}
	prefix := taste5Prefix(tasteCurrent())
	for _, t := range tags {
		if t == "" || t == "横屏" || t == "竖屏" || t == "4K" {
			continue
		}
		c.Affinity[prefix+t] = min(50, max(-50, c.Affinity[prefix+t]+change))
	}
	c.Revision++
	aiService.dirty = true
}
func aiPrefer(path string, change int) error {
	if path == "" || vaultHidden(path) {
		return nil
	}
	if adaptivePrefer(path, change) {
		return nil
	}
	item, ok := catalogLookup(path)
	if !ok {
		return nil
	}
	tags := slices.Clone(item.AutoTags)
	if len(tags) == 0 {
		tags = append(tags, item.Tags...)
		if item.Category != "" {
			tags = append(tags, item.Category)
		}
	}
	if item.Width > item.Height {
		tags = append(tags, "横屏构图")
	} else if item.Height > 0 {
		tags = append(tags, "竖屏构图")
	}
	if item.Brightness > 0 && item.Brightness < .35 {
		tags = append(tags, "深色")
	} else if item.Brightness > .65 {
		tags = append(tags, "明亮")
	}
	aiLearn(tags, min(10, max(-10, change)))
	return nil
}
func aiProfile() map[string]int {
	aiService.Lock()
	defer aiService.Unlock()
	out := map[string]int{}
	prefix := taste5Prefix(tasteCurrent())
	for tag, v := range aiService.conf.Affinity {
		if !strings.HasPrefix(tag, prefix) || prefix == "" && strings.HasPrefix(tag, "\x00") {
			continue
		}
		tag = strings.TrimPrefix(tag, prefix)
		if v != 0 {
			out[tag] = 50 + v
		}
	}
	for _, model := range []*tasteModel{activeTaste.Load(), activePortrait.Load()} {
		if model == nil {
			continue
		}
		for tag, x := range model.tags {
			if x == 0 {
				continue
			}
			out[tag] = min(100, max(0, 50+aiService.conf.Affinity[prefix+tag]+x))
		}
	}
	if s := adaptive.Load(); s != nil && !s.model.Paused {
		s.scores[tasteCurrent().ProfileKey].Adjust(out)
	}
	return out
}
func aiResetProfile() error {
	if err := adaptiveReset(); err != nil {
		return err
	}
	if err := dnaReset(); err != nil {
		return err
	}
	if err := portraitReset(); err != nil {
		return err
	}
	if err := tasteStore(tasteFile{}); err != nil {
		return err
	}
	aiService.Lock()
	aiService.conf.Affinity = nil
	aiService.conf.Revision++
	err := aiWriteLocked()
	aiService.Unlock()
	taste5ClearDisplays()
	return err
}
func aiInterest(tags []string, p map[string]int) int {
	sum, count := 0, 0
	for _, t := range tags {
		if val, ok := p[t]; ok {
			sum += val - 50
			count++
		}
	}
	return 50 + sum/max(1, count)
}
func aiAffinity(tags []string) int {
	aiService.Lock()
	defer aiService.Unlock()
	sum, n := 0, 0
	prefix := taste5Prefix(tasteCurrent())
	for _, t := range tags {
		x := aiService.conf.Affinity[prefix+t]
		if m := tasteFor(tags); m != nil {
			x = min(50, max(-50, x+m.tags[t]))
		}
		if x != 0 {
			sum += x
			n++
		}
	}
	return 50 + sum/max(1, n)
}
func aiPairMode() int       { aiService.Lock(); defer aiService.Unlock(); return aiService.conf.Pair }
func aiPlayingMode() string { aiService.Lock(); defer aiService.Unlock(); return aiService.conf.Play }
func aiSetPair(mode int) error {
	if mode < 0 || mode >= len(studioPairs) {
		return errors.New("未知多屏策略")
	}
	aiService.Lock()
	old := aiService.conf.Pair
	aiService.conf.Pair = mode
	err := aiWriteLocked()
	if err != nil {
		aiService.conf.Pair = old
	}
	aiService.Unlock()
	if err == nil {
		for _, p := range allLists() {
			p.clearPending()
		}
		refreshPanel()
	}
	return err
}
func aiPlayMode(mode string) error {
	if !slices.Contains([]string{"", "daily", "like", "explore"}, mode) {
		return errors.New("未知播放模式")
	}
	if mode != "" {
		c := catalogLive.Load()
		if c == nil {
			return errors.New("请先开始分析。")
		}
		c.mu.RLock()
		any := slices.ContainsFunc(c.paths, func(k string) bool { return c.rows[k].AI != nil })
		c.mu.RUnlock()
		if !any {
			return errors.New("请先开始分析。")
		}
	}
	aiService.Lock()
	old := aiService.conf.Play
	aiService.conf.Play = mode
	err := aiWriteLocked()
	if err != nil {
		aiService.conf.Play = old
	}
	aiService.Unlock()
	if err != nil {
		return err
	}
	for _, p := range allLists() {
		p.clearPending()
		// Rebuild from indexed members rather than walking the filesystem on the UI thread.
		var paths []string
		if catalogReady {
			for _, it := range catalogItems() {
				if !it.Broken && it.Thumb != "" && pathUnder(it.Path, p.dirs) && allowed(it.Path) && albumQueueAllows(it) {
					paths = append(paths, it.Path)
				}
			}
		}
		shuffle(paths, p.last)
		p.queue = aiOrder(paths)
		p.seed = nil
	}
	known = nil
	catalogVersion = 0
	refreshPanel()
	return nil
}
func aiSaveAlbum(name string, paths []string, play bool) error {
	if len(paths) == 0 {
		return errors.New("没有可保存的图片。")
	}
	for _, path := range paths {
		if !filepath.IsAbs(path) || vaultHidden(path) || !privacyLocalPath(path) {
			return errors.New("无效的图片路径。")
		}
	}
	b, e := loadAlbums()
	if e != nil {
		return e
	}
	if e = b.save(-1, album{Name: name, Paths: uniquePaths(paths)}); e != nil {
		return e
	}
	idx := len(b.Albums) - 1
	if albumsUI.window != 0 {
		albumsUI.data = b
		refreshAlbumChoices(idx)
	}
	if play {
		if plan.Paused || privateMode() || len(plan.Dirs) > 0 {
			return errors.New("相册已保存。当前场景限制播放，请在退出场景后从相册开始轮换。")
		}
		if err := b.play(idx); err != nil {
			return err
		}
		if services && !rotating() && wall != nil {
			if err := navigate(false); err != nil {
				return err
			}
			paused = false
			configOnly = false
			if err := setRotationTimer(); err != nil {
				paused = true
				return err
			}
			syncControls()
			checkpoint()
		}
	}
	return nil
}

func aiBalance(img *image.RGBA) int {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	var sum, weight float64
	for y := 1; y < h; y += 2 {
		for x := 1; x < w; x += 2 {
			i := img.PixOffset(x, y)
			value := func(j int) int { return int(img.Pix[j]) + 2*int(img.Pix[j+1]) + int(img.Pix[j+2]) }
			edge := math.Abs(float64(value(i)-value(i-4))) + math.Abs(float64(value(i)-value(i-img.Stride)))
			weight += edge
			sum += edge * (2*float64(x)/float64(w) - 1)
		}
	}
	if weight == 0 {
		return 0
	}
	return int(math.Round(sum * 100 / weight))
}
func aiPairScore(mode, slot, n int, first, item *catalogRow) int {
	if item == nil || first != nil && slot != 0 && item.Digest != "" && first.Digest == item.Digest {
		return 0
	}
	if mode >= pairSeries {
		return smartPairScore(mode, slot, first, item)
	}
	if item.AI == nil && mode != 1 {
		return 0
	}
	if mode == 6 {
		target := float64(slot)*60/float64(max(1, n-1)) - 30
		return max(1, 100-int(2*math.Abs(float64(item.Balance)-target)))
	}
	if first == nil || slot == 0 {
		return 0
	}
	if mode == 1 {
		return linkScore(3, monitor{}, first.CatalogItem, item.CatalogItem)
	}
	if mode == 4 {
		v := int(100 * math.Abs(first.Brightness-item.Brightness))
		if slices.Contains(first.AutoTags, "夜景") != slices.Contains(item.AutoTags, "夜景") {
			v += 25
		}
		return min(100, v)
	}
	axis := map[int]string{2: "内容主体", 3: "艺术风格", 5: "情绪氛围"}[mode]
	for _, t := range first.AutoTags {
		if slices.Contains(aiGroups()[axis], t) && slices.Contains(item.AutoTags, t) {
			return 100
		}
	}
	return 0
}
func aiPairChoice(mode, slot int, chosen, shown photoSet, paths []string) int {
	if slot == 0 && mode != 6 && mode < pairPortrait {
		return -1
	}
	c := catalogLive.Load()
	if c == nil || len(chosen) == 0 {
		return -1
	}
	dirs := slotDirectory(slot)
	c.mu.RLock()
	defer c.mu.RUnlock()
	first := c.rows[catKey(chosen[0])]
	best, value := -1, 0
	limit := min(96, len(paths))
	favorite := mode == pairExplore && slot == pairPrimary()
	var favorites map[string]bool
	if favorite {
		if len(prefs.Favorites) == 0 {
			return -1
		}
		favorites = make(map[string]bool, len(prefs.Favorites))
		for _, p := range prefs.Favorites {
			favorites[strings.ToLower(p)] = true
		}
		limit = len(paths)
	}
	for i, p := range paths[:limit] {
		if favorite && !favorites[strings.ToLower(p)] {
			continue
		}
		if slices.Contains(shown, p) || slices.Contains(chosen, p) || !allowed(p) || !albumSlotAllows(slot, p) || len(dirs) > 0 && !pathUnder(p, dirs) {
			continue
		}
		it := c.rows[catKey(p)]
		if it == nil || it.Broken || skipRecommendation(it.Digest) {
			continue
		}
		if it.Digest != "" && slices.ContainsFunc(chosen, func(other string) bool {
			if other == "" {
				return false
			}
			row := c.rows[catKey(other)]
			return row != nil && row.Digest == it.Digest
		}) {
			continue
		}
		if score := pairGroupScore(mode, slot, chosen, c, first, it); score > value {
			value, best = score, i
		}
		if value == 100 {
			break
		}
	}
	return best
}
func aiRank(mode, path, day string, score, interest, plays int) int {
	switch mode {
	case "like":
		return score*3 + interest*4
	case "explore":
		return score*4 + 100 - interest - min(80, plays*5)
	case "daily":
		h := fnv.New32a()
		_, _ = h.Write([]byte(day))
		_, _ = h.Write([]byte(strings.ToLower(path)))
		return 4*score + interest + int(h.Sum32()%120)
	}
	return score
}
func aiOrder(paths []string) []string {
	mode := aiPlayingMode()
	c := catalogLive.Load()
	if c == nil || mode == "" && !prefs.Recommend {
		return paths
	}
	if f := tasteCurrent(); len(f.Blocked) > 0 || len(f.Ratings) > 0 {
		c.mu.RLock()
		paths = slices.DeleteFunc(slices.Clone(paths), func(p string) bool { r := c.rows[catKey(p)]; return r != nil && skipRecommendation(r.Digest) })
		c.mu.RUnlock()
	}
	if mode == "" {
		return paths
	}
	weights := aiProfile()
	day := time.Now().Format(time.DateOnly)
	type ranked struct {
		path         string
		value        int
		match, fresh int
	}
	rank := make([]ranked, 0, len(paths))
	c.mu.RLock()
	for _, path := range paths {
		r := c.rows[catKey(path)]
		if r == nil || r.AI == nil || vaultHidden(path) || sensitivePending(r.Digest) || r.Snooze > time.Now().Unix() {
			continue
		}
		p := tasteInterest(tasteFor(r.AutoTags), nil, r.Digest, aiInterest(r.AutoTags, weights))
		p = dnaMatch(r.Digest, r.AutoTags, p)
		prediction := taste6Score(r.Digest, r.AutoTags, *r.AI, p)
		score := prediction.Total
		p = prediction.Personal
		rank = append(rank, ranked{path, prediction.rank(mode, path, day, r.Plays), portraitMatch(r.AutoTags, weights, p), portraitNovel(r.Plays, score, p)})
	}
	c.mu.RUnlock()
	if len(rank) < max(2, screenCount()) || customDisplays() {
		return paths
	}
	slices.SortStableFunc(rank, func(a, b ranked) int { return b.value - a.value })
	if mode == "daily" || mode == "like" {
		rank = portraitMix(rank, func(r ranked) int { return r.match }, func(r ranked) int { return r.fresh }, nil)
	}

	out := make([]string, len(rank))
	for i, it := range rank {
		out[i] = it.path
	}
	if mode == "daily" {
		return dailyPrivateOrder(out)
	}
	return out
}
