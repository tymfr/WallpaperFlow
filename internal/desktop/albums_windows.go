package desktop

import (
	"fmt"
	"math"
	"strings"
	"time"
)

var albumsUI struct {
	window, list, name, rule, kind, notice, playback uintptr
	registered                                       bool
	pick                                             int
	candidate                                        string
	data                                             albumBook
}
var duplicatesUI struct {
	window, mode, groups, list, summary, detail, detail2, notice, token uintptr
	registered                                                          bool
	data                                                                []dupeGroup
	group, pick, keep                                                   int
	history                                                             recycleBook
}

type dupeGroup struct{ members []CatalogItem }
type recycleBook struct{ Records []recycleRecord }
type recycleRecord struct {
	Path, Stored, Digest string
	Size, At, Restored   int64
	Batch                int64  `json:",omitempty"`
	Reason               string `json:",omitempty"`
	AIPlus, MinePlus     int    `json:",omitempty"`
}

func openAlbums() error     { return openAlbumTool(false) }
func openDuplicates() error { return openAlbumTool(true) }
func albumsPrivate() {
	stopGalleryAI()
	activeAlbum = album{}
	for _, h := range []uintptr{albumsUI.window, duplicatesUI.window} {
		if h != 0 {
			user.NewProc("DestroyWindow").Call(h)
		}
	}
	albumStarted = nil
}
func albumsStop() { albumsPrivate() }
func albumsTick() {
	galleryAITick()
	albumCalendarTick()
	if albumsUI.window != 0 {
		s := albumPlaybackStatus()
		if editText(albumsUI.playback) != s {
			setText(albumsUI.playback, s)
		}
	}
}

var albumStarted map[string]time.Time

// Only observe images actually presented. Locked screens retain their start
// stamp when another display advances.
func albumsPlayback(previous, current photoSet) { albumsRecordPlayback(previous, current, true) }
func albumsRecordPlayback(previous, current photoSet, manual bool) {
	if privateMode() {
		albumStarted = nil
		return
	}
	c := catalogLive.Load()
	if c == nil {
		return
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return
	}
	next := make(map[string]time.Time, len(current))
	for _, p := range current {
		key := catKey(p)
		if started, ok := albumStarted[key]; ok {
			next[key] = started
		} else {
			next[key] = now
		}
	}
	for _, p := range uniquePaths(previous) {
		key := catKey(p)
		started, ok := albumStarted[key]
		r := c.rows[key]
		if _, remains := next[key]; !ok || remains || r == nil {
			continue
		}
		// Keep per-image time-band feedback separate from the reversible category model.
		adaptiveActive := adaptiveDwell(r, manual, now.Sub(started))
		if adaptiveActive && (!manual || adaptiveModel().Paused || !adaptiveUsable(r)) {
			continue
		}
		old := r.Feedback
		if !manual && now.Sub(started) < 15*time.Second {
			continue
		}
		updateFeedback(r, started, now.Sub(started))
		if old != r.Feedback {
			if !adaptiveActive {
				aiLearn(r.AutoTags, r.Feedback[started.Hour()/6]-old[started.Hour()/6])
			}
			if err := c.db.save(r); err != nil {
				c.lastError = err
			}
			c.revision.Add(1)
		}
	}
	albumStarted = next
}
func updateFeedback(r *catalogRow, start time.Time, elapsed time.Duration) {
	slot := start.Hour() / 6
	change := 0
	switch {
	case elapsed >= 0 && elapsed < 15*time.Second:
		change = -2
	case elapsed >= 2*time.Minute && elapsed < 24*time.Hour:
		change = 1
	}
	r.Feedback[slot] = min(8, max(-8, r.Feedback[slot]+change))
}

func recommendation(r *catalogRow, now time.Time) (float64, string) {
	reasons := make([]string, 0, 4)
	if r.Score >= .7 {
		reasons = append(reasons, "与收藏相近")
	}
	if r.Quality > 0 {
		if r.Quality >= 80 {
			reasons = append(reasons, "画质优秀")
		}
	}
	if n := r.Feedback[now.Hour()/6]; n != 0 {
		if n > 0 {
			reasons = append(reasons, "本时段停留较久")
		} else {
			reasons = append(reasons, "本时段快速跳过")
		}
	}
	if r.Snooze > now.Unix() {
		reasons = append(reasons, "暂缓至 "+time.Unix(r.Snooze, 0).Format(time.DateOnly))
	}
	if r.SimilarTo != "" {
		reasons = append(reasons, "相似画面分散播放")
	}
	if r.LastPlayed > now.Add(-24*time.Hour).Unix() {
		reasons = append(reasons, "最近已播放")
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "按画质与收藏相似度排序")
	}
	return albumRank(r, now), strings.Join(reasons, " · ")
}

func albumRank(r *catalogRow, now time.Time) float64 {
	if r.Snooze > now.Unix() {
		return 0
	}
	score := r.Score
	if r.Quality > 0 {
		score = .7*score + .3*float64(r.Quality)/100
	}
	score += float64(r.Feedback[now.Hour()/6]) * .06
	return math.Min(1, math.Max(0, personalizedAlbumRank(r, score)))
}

func albumFeedback(path string, reset bool) error {
	c := catalogLive.Load()
	if c == nil {
		return fmt.Errorf("图库未就绪")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return fmt.Errorf("图库已停止")
	}
	if !reset && c.rows[catKey(path)] == nil {
		return fmt.Errorf("图片尚未完成索引")
	}
	rows := c.rows
	if !reset {
		key := catKey(path)
		rows = map[string]*catalogRow{key: c.rows[key]}
	}
	for _, r := range rows {
		updated := *r
		if reset {
			updated.Feedback = [4]int{}
			updated.Snooze = 0
		} else if updated.Snooze > time.Now().Unix() {
			updated.Snooze = 0
		} else {
			updated.Snooze = time.Now().AddDate(0, 0, 7).Unix()
		}
		if updated.Feedback == r.Feedback && updated.Snooze == r.Snooze {
			continue
		}
		if err := c.db.save(&updated); err != nil {
			return err
		}
		*r = updated
	}
	if reset {
		albumStarted = nil
	}
	c.revision.Add(1)
	return nil
}
