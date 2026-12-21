package desktop

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

type scoreEntry struct {
	item   CatalogItem
	record recycleRecord
	score  reviewScore
}

const (
	byAI = iota
	byEffective
	unscoredOnly
	correctedOnly
	allScores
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
func (f scoreFilter) sort(rows []scoreEntry) {
	slices.SortStableFunc(rows, func(a, b scoreEntry) int {
		x, y := a.score.ai, b.score.ai
		if f.mode == byEffective || f.mode == correctedOnly {
			x, y = a.score.effective(), b.score.effective()
		}
		if x < 0 || y < 0 {
			return cmp.Compare(y, x)
		}
		if f.descending {
			return cmp.Compare(y, x)
		}
		return cmp.Compare(x, y)
	})
}

func scoreLibrary(f scoreFilter) []scoreEntry {
	c := catalogLive.Load()
	if c == nil || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	out := make([]scoreEntry, 0)
	for _, key := range keys {
		r, ok := scoreRow(key)
		if !ok || r.Broken || r.Path == "" || vaultHidden(r.Path) || sensitivePending(r.Digest) {
			continue
		}
		s := rowScore(&r)
		if !f.accepts(s) {
			continue
		}
		out = append(out, scoreEntry{r.CatalogItem, recycleRecord{Path: r.Path, Size: r.Size, Digest: r.Digest}, s})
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
		out = append(out, scoreEntry{item: CatalogItem{Path: r.Path, Size: r.Size}, record: r})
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
	b, e := readRecycle()
	if e != nil {
		return 0, e
	}
	for i, it := range rows {
		if _, e = checkScoreEntry(it); e != nil {
			return i, e
		}
		r := it.record
		if albumProtected(r.Path) || !privacyLocalPath(r.Path) {
			return i, errLocalOnly
		}
		if e = b.move(r.Path, r.Digest, r.Size, activeDirs()); e != nil {
			return i, e
		}
	}
	return len(rows), nil
}
