package desktop

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

type scoreEntry struct {
	item   CatalogItem
	record recycleRecord
	score  reviewScore
	metric int
}

const (
	byAI = iota
	byEffective
	unscoredOnly
	correctedOnly
	allScores
	byQuality85
	byPreference85
	byManual85
)

type scoreFilter struct {
	mode, min, max int
	descending     bool
}

func (f scoreFilter) accepts(s reviewScore) bool {
	n := s.ai
	switch f.mode {
	case byEffective:
		n = s.effective()
	case unscoredOnly:
		return n < 0
	case correctedOnly:
		return s.mine >= 0
	case allScores:
		return true
	}
	return n >= f.min && n <= f.max
}
func (f scoreFilter) ranged() bool {
	return f.mode == byAI || f.mode == byEffective || f.mode >= byQuality85
}
func (f scoreFilter) metric(r *catalogRow, s reviewScore) (int, bool) {
	var n int
	switch f.mode {
	case byQuality85:
		n, _ = photoScore85(r)
	case byPreference85:
		_, n = photoScore85(r)
	case byManual85:
		n = s.mine
	default:
		n = s.ai
		if f.mode == byEffective || f.mode == correctedOnly {
			n = s.effective()
		}
		return n, f.accepts(s)
	}
	return n, n >= f.min && n <= f.max
}

// Counting sort on small integer scores avoids repeatedly moving full catalog
// entries. Equal scores stay in library order. Unknown values always go last.
func (f scoreFilter) sort(rows []scoreEntry) {
	if len(rows) < 2 {
		return
	}
	bucket := func(i int) int {
		n := rows[i].metric
		if n < 0 || n > 100 {
			return 101
		}
		if f.descending {
			return 100 - n
		}
		return n
	}
	var next [102]int
	for i := range rows {
		next[bucket(i)]++
	}
	total := 0
	for i, n := range next {
		next[i] = total
		total += n
	}
	to := make([]int, len(rows))
	for i := range rows {
		b := bucket(i)
		to[i] = next[b]
		next[b]++
	}
	for i := range rows {
		for to[i] != i {
			j := to[i]
			rows[i], rows[j] = rows[j], rows[i]
			to[i], to[j] = to[j], to[i]
		}
	}
}

func scoreLibrary(f scoreFilter) []scoreEntry {
	return scoreScan(f, 0, 0, nil)
}

func scoreScan(f scoreFilter, facets scoreFacets, mode int, dist *[7]int) []scoreEntry {
	c := catalogLive.Load()
	if c == nil || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	now := time.Now()
	capacity := min(len(keys), 2048)
	if f.mode == allScores && facets == 0 && mode <= cleanExact {
		capacity = len(keys)
	}
	out := make([]scoreEntry, 0, capacity)
	for _, key := range keys {
		r, ok := scoreRow(key)
		if !ok || r.Broken && mode != cleanBroken || r.Path == "" || vaultHidden(r.Path) || sensitivePending(r.Digest) {
			continue
		}
		s := rowScore(&r)
		if !r.Broken && dist != nil {
			dist[scoreBand(s.ai)]++
		}
		metric, match := f.metric(&r, s)
		if !match || !facets.matches(&r, s, now) || !cleanMatches(&r, mode) {
			continue
		}
		out = append(out, scoreEntry{r.CatalogItem, recycleRecord{Path: r.Path, Size: r.Size, Digest: r.Digest}, s, metric})
	}
	if mode == cleanExact || mode == cleanNear {
		return scoreGroups(out, mode)
	}
	f.sort(out)
	return out
}
func scoreTrash() ([]scoreEntry, error) {
	b, e := readRecycle()
	if e != nil {
		return nil, e
	}
	dirs := activeDirs()
	var out []scoreEntry
	for i := len(b.Records) - 1; i >= 0; i-- {
		r := b.Records[i]
		if r.Restored != 0 || vaultHidden(r.Path) || sensitivePending(r.Digest) || !pathUnder(r.Path, dirs) {
			continue
		}
		// Validate on each visible page before sending a path to the decoder.
		out = append(out, scoreEntry{item: CatalogItem{Path: r.Path, Size: r.Size}, record: r, score: reviewScore{r.AIPlus - 1, r.MinePlus - 1}})
	}
	return out, nil
}

func checkScoreEntry(it scoreEntry) (photoRating, error) {
	if privateMode() || !vaultGalleryAllowed() || viewerPending(it.item.Path) || sensitivePending(it.record.Digest) {
		return photoRating{}, errLocalOnly
	}
	record, err := recycleCandidate(it.item)
	if err != nil || record != it.record {
		return photoRating{}, errPrivateData
	}
	src, ok := ratingSource(record.Path)
	if !ok || src.Digest != record.Digest {
		return photoRating{}, errPrivateData
	}
	saved, has := personalRating(src.Digest)
	if has != (it.score.mine >= 0) || has && saved.Score != it.score.mine {
		return photoRating{}, errors.New(iqText("评分已变化，请刷新。", "Ratings changed. Refresh first."))
	}
	return src, nil
}

// Commit a whole rating edit once. Never overwrite the AI score or duplicate
// the learned signal when several paths refer to the same content.
func rateScoreEntries(rows []scoreEntry, n int, reset bool) error {
	if n < 0 || n > 100 || len(rows) == 0 {
		return errPrivateData
	}
	c := catalogLive.Load()
	if c == nil {
		return errLocalOnly
	}
	f := tasteCurrent()
	changed := map[string]bool{}
	var edits []photoRating
	for _, it := range rows {
		src, e := checkScoreEntry(it)
		if e != nil {
			return e
		}
		if !privacyLocalPath(it.item.Path) {
			return errLocalOnly
		}
		fi, e := os.Stat(it.item.Path)
		if e != nil || !fi.Mode().IsRegular() || fi.Size() != it.record.Size || it.item.Modified != 0 && it.item.Modified != fi.ModTime().Unix() {
			return errPrivateData
		}
		if changed[src.Digest] {
			continue
		}
		changed[src.Digest] = true
		if !reset {
			if it.score.ai >= 0 {
				src.Original = it.score.ai
				src.AI = true
			}
			src.Score = n
			edits = append(edits, src)
		}
	}
	f.Ratings = slices.DeleteFunc(slices.Clone(f.Ratings), func(r photoRating) bool { return changed[r.Digest] })
	f.Ratings = append(f.Ratings, edits...)
	if err := tasteStore(f); err != nil {
		return err
	}
	c.revision.Add(1)
	if studio != nil && studio.tab <= adSearch && studio.mode != "" {
		if studio.editing {
			studio.ratingDirty = true
		} else {
			studio.refreshRatings()
		}
	}
	if journal != nil && journal.build == nil {
		journal.openPage(journal.section)
	}
	for _, p := range allLists() {
		p.deck = nil
		p.clearPending()
	}
	refreshScoreQueues()
	refreshPanel()
	return nil
}

func recycleScoreEntries(rows []scoreEntry, ask func(string) bool) (int, error) {
	return recycleReviewed(rows, ask, "review")
}

// Consecutive confirmations can share a Windows clock tick. Check persisted
// records as well, so restarts and clock changes cannot merge two batches.
func (b recycleBook) nextBatch(stamp int64) int64 {
	used := make(map[int64]bool)
	for _, r := range b.Records {
		used[r.Batch] = true
	}
	for stamp <= 0 || used[stamp] {
		if stamp <= 0 {
			stamp = 1
		} else {
			stamp++
		}
	}
	return stamp
}

func recycleReviewed(rows []scoreEntry, ask func(string) bool, reason string) (int, error) {
	if len(rows) == 0 || len(rows) > 50 {
		return 0, errors.New(iqText("请每批选择 1–50 张图片。", "Select 1–50 photos per batch."))
	}
	var names []string
	var total int64
	for i, it := range rows {
		if _, err := checkScoreEntry(it); err != nil {
			return 0, err
		}
		if albumProtected(it.item.Path) {
			return 0, fmt.Errorf(iqText("含收藏、正在显示、锁定或安全壁纸，未移动。%s", "Protected or in use. No files moved. %s"), it.item.Path)
		}
		total += it.item.Size
		if i < 6 {
			names = append(names, it.item.Path)
		}
	}
	if len(rows) > 6 {
		names = append(names, "…")
	}
	if !ask(fmt.Sprintf(iqText("将选中的 %d 张照片移入拾景回收站？可恢复，仍占用 %.2f MB 空间。", "Move %d photos to the app recycle bin? Recoverable, still using %.2f MB."), len(rows), float64(total)/(1<<20)) + "\n\n" + strings.Join(names, "\n")) {
		return 0, nil
	}
	releaseScorePreviews()
	b, e := readRecycle()
	if e != nil {
		return 0, e
	}
	batch := b.nextBatch(time.Now().UnixNano())
	for i, it := range rows {
		if _, e = checkScoreEntry(it); e != nil {
			return i, e
		}
		r := it.record
		if albumProtected(r.Path) || !privacyLocalPath(r.Path) {
			return i, errLocalOnly
		}
		if e = b.moveMarked(r.Path, r.Digest, r.Size, activeDirs(), batch, reason, it.score); e != nil {
			return i, e
		}
	}
	return len(rows), nil
}
