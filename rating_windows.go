package main

import (
	"errors"
	"os"
	"slices"
)

// Store only the content digest and numbers. The first displayed score
// stays available even as subsequent recommendations change.
type photoRating struct {
	Digest          string
	Score, Original int
	AI, Portrait    bool
}

const recommendMinRating = 60

// A personal veto applies to recommendations, never to explicit library
// access. Use the digest so that copies share the same decision.
func belowRecommendationFloor(digest string) bool {
	r, ok := personalRating(digest)
	return ok && r.Score < recommendMinRating
}

func skipRecommendation(digest string) bool {
	return feedbackBlocked(digest) || belowRecommendationFloor(digest)
}

func personalRating(digest string) (photoRating, bool) {
	if m := activeTaste.Load(); m != nil {
		r, ok := m.ratings[digest]
		return r, ok
	}
	return photoRating{}, false
}

func personalizedScore(digest string, score int) int {
	if r, ok := personalRating(digest); ok {
		return r.Score
	}
	return score
}

// Bound model rebuilds independently of the number of saved scores.
// A correction below the original is negative evidence even above 50.
func (m *tasteModel) indexRatings(ratings []photoRating) error {
	if len(ratings) == 0 {
		return nil
	}
	m.ratings = make(map[string]photoRating, len(ratings))

	for i, r := range ratings {
		if _, dup := m.ratings[r.Digest]; dup || r.Digest == "" || r.Score < 0 || r.Score > 100 || r.Original < 0 || r.Original > 100 {
			return errors.New("评分记录无效。")
		}
		m.ratings[r.Digest] = r
		if i < len(ratings)-96 {
			continue
		}
		delta := r.Score - r.Original
		if delta > 0 {
			m.votes[r.Digest] = min(4, 1+delta/10)
		}
		if delta < 0 {
			m.votes[r.Digest] = max(-4, -1+delta/10)
		}
	}
	m.indexPalettes(ratings)
	return nil
}

// A small in-memory color/structure fallback works when a picture has
// not yet received a CLIP vector. Never copy pixels into the profile.
type ratedPalette struct {
	row   catalogRow
	delta float64
}

func (m *tasteModel) indexPalettes(ratings []photoRating) {
	c := catalogLive.Load()
	if c == nil {
		return
	}
	pending := map[string]float64{}
	for _, r := range ratings[max(0, len(ratings)-16):] {
		if r.Score != r.Original {
			pending[r.Digest] = float64(r.Score-r.Original) / 100
		}
	}
	if len(pending) == 0 {
		return
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, row := range c.rows {
		if delta, ok := pending[row.Digest]; ok && !row.Broken && !vaultHidden(row.Path) && !sensitivePending(row.Digest) && row.Vector != (catVector{}) {
			sample := catalogRow{DHash: row.DHash, Vector: row.Vector}
			sample.Width, sample.Height = row.Width, row.Height
			m.palettes = append(m.palettes, ratedPalette{sample, delta})
			delete(pending, row.Digest)
			if len(pending) == 0 {
				break
			}
		}
	}
}
func personalizedAlbumRank(r *catalogRow, score float64) float64 {
	m := activeTaste.Load()
	if m == nil {
		return score
	}
	if rated, ok := m.ratings[r.Digest]; ok {
		return float64(rated.Score) / 100
	}
	if r.Vector == (catVector{}) {
		return score
	}
	var weight, change float64
	for i := range m.palettes {
		sample := &m.palettes[i]
		if d := catDistance(r, &sample.row); d < .18 {
			w := 1 - d/.18
			weight += w
			change += w * sample.delta
		}
	}
	return score + change/max(1, weight)*.5
}
func ratingSource(path string) (photoRating, bool) {
	if path == "" || privateMode() || vaultLocked() || vaultHidden(path) {
		return photoRating{}, false
	}
	c := catalogLive.Load()
	if c == nil {
		return photoRating{}, false
	}
	c.mu.RLock()
	row := c.rows[catKey(path)]
	if row == nil || row.Broken || row.Digest == "" {
		c.mu.RUnlock()
		return photoRating{}, false
	}
	r := *row
	c.mu.RUnlock()
	if sensitivePending(r.Digest) {
		return photoRating{}, false
	}
	if saved, ok := personalRating(r.Digest); ok {
		return saved, true
	}
	out := photoRating{Digest: r.Digest, Portrait: portraitTag(r.AutoTags) || portraitTag(r.Tags), Original: r.Quality}
	if r.AI != nil && r.AI.Version == aiVersion {
		out.Original = aiMix(*r.AI, aiAffinity(r.AutoTags))
		out.AI = true
	}
	out.Score = out.Original
	return out, true
}

func savePhotoRating(path string, source photoRating, score int, remove bool) error {
	if source.Digest == "" || score < 0 || score > 100 || !privacyLocalPath(path) {
		return errors.New(tr("暂时无法评分"))
	}
	r, ok := ratingSource(path)
	if !ok || r.Digest != source.Digest {
		return errors.New(tr("图片已变化，请重新打开"))
	}
	c := catalogLive.Load()
	c.mu.RLock()
	row := c.rows[catKey(path)]
	if row == nil || row.Digest != source.Digest {
		c.mu.RUnlock()
		return errors.New(tr("图片已变化，请重新打开"))
	}
	size, stamp := row.Size, row.Stamp
	c.mu.RUnlock()
	info, e := os.Stat(path)
	if e != nil || !info.Mode().IsRegular() || size > 0 && size != info.Size() || stamp != 0 && stamp != info.ModTime().UnixNano() {
		return errors.New(tr("图片已变化，请重新打开"))
	}
	f := tasteCurrent()
	f.Ratings = slices.DeleteFunc(slices.Clone(f.Ratings), func(x photoRating) bool { return x.Digest == source.Digest })
	if !remove {
		source.Score = score
		f.Ratings = append(f.Ratings, source)
	}
	if err := tasteStore(f); err != nil {
		return errors.New(tr("保存失败，请重试"))
	}
	c.revision.Add(1)
	if studio != nil && studio.tab <= adSearch && studio.mode != "" {
		studio.ratingChanged(source.Digest)
	}
	if journal != nil && journal.build == nil {
		journal.openPage(journal.section)
	}
	if belowRecommendationFloor(source.Digest) && (aiPlayingMode() != "" || prefs.Recommend) {
		// Remove already reserved previews too. The current wallpaper,
		// manual history and explicit locks stay under the user's control.
		c.mu.RLock()
		low := func(p string) bool {
			row := c.rows[catKey(p)]
			return row != nil && row.Digest == source.Digest
		}
		for _, list := range allLists() {
			list.trimPending(func(set photoSet) bool { return slices.ContainsFunc(set, low) })
			list.queue = slices.DeleteFunc(list.queue, low)
			list.seed = slices.DeleteFunc(list.seed, low)
		}
		c.mu.RUnlock()
	}
	refreshPanel()
	return nil
}
