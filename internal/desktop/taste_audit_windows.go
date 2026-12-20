package desktop

import (
	"errors"
	"fmt"
	"maps"
	"math/bits"
	"math/rand/v2"
	"slices"
	"time"
)

type labImage struct {
	previousLow      bool
	previousNegative bool
	baseline         int
	tastePhoto
	score     int
	hash      uint64
	tags      []string
	reference bool
	marks     *aiMarks
}

func labEligible(r *catalogRow) bool {
	if r == nil || r.Digest == "" || r.Broken || r.Thumb == "" || vaultHidden(r.Path) || sensitivePending(r.Digest) || r.HealthMark || portraitRisk(r.Path, r.AutoTags) || portraitRisk(r.Path, r.Tags) {
		return false
	}
	skip := aiExcluded.Load()
	return skip == nil || !(*skip)[catKey(r.Path)]
}
func labLookup(path, digest string) (labImage, bool) {
	c := catalogLive.Load()
	if c == nil {
		return labImage{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(path)]
	if !labEligible(r) || digest != "" && r.Digest != digest {
		return labImage{}, false
	}
	return labImage{tastePhoto: tastePhoto{r.Path, r.Thumb, r.Digest}, hash: r.DHash, tags: slices.Clone(r.AutoTags), marks: r.AI}, true
}
func labSamples(axis int, blind bool) []labImage {
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	profile := aiProfile()
	dna.RLock()
	ref := make(map[string]bool, len(dna.cache.References))
	for d, ok := range dna.cache.References {
		ref[d] = ok
	}
	dna.RUnlock()
	f := tasteCurrent()
	seen := map[string]bool{}
	if blind {
		for d := range taste6Options(f).Samples {
			seen[d] = true
		}
		for d := range f.Reasons {
			seen[d] = true
		}
		for _, v := range f.Ratings {
			seen[v.Digest] = true
		}
		for _, v := range f.Feedback {
			seen[v.Digest] = true
		}
		for _, list := range [][]tasteAnswer{f.Answers, f.Daily, f.Portraits} {
			for _, a := range list {
				seen[a.Left] = true
				seen[a.Right] = true
			}
		}
	}
	var out, refs []labImage
	seenRef, seenOther := 0, 0
	// Cap working memory independently of library size. At most 20
	// reference photos and 40 other candidates enter a blind round.
	sample := func(bucket *[]labImage, n, capacity int, item labImage) {
		if len(*bucket) < capacity {
			*bucket = append(*bucket, item)
		} else if j := rand.IntN(n); j < capacity {
			(*bucket)[j] = item
		}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	// A second path for a previously seen digest is not an unseen sample.
	if blind {
		for _, key := range c.paths {
			if r := c.rows[key]; r != nil && (c.favorites[key] || r.Plays != 0 || r.Feedback != ([4]int{})) {
				seen[r.Digest] = true
			}
		}
	}
	for _, key := range c.paths {
		r := c.rows[key]
		if r == nil || seen[r.Digest] || r.Digest == "" {
			continue
		}
		d := r.Digest
		if blind {
			if r.AI == nil || r.AI.Version != aiVersion || f.Removed[d] || f.Blocked[d] || c.favorites[key] || r.Plays != 0 || r.Feedback != ([4]int{}) {
				continue
			}
		} else {
			if axis == 1 && !f.Removed[d] || axis == 2 && !f.Blocked[d] || axis != 1 && axis != 2 && (f.Blocked[d] || f.Removed[d]) {
				continue
			}
			if axis == 0 && !ref[d] {
				continue
			}
			if axis >= 3 {
				isRelevant := false
				for _, t := range r.AutoTags {
					if a, ok := dnaTerms()[t]; ok && a == axis-3 {
						isRelevant = true
						break
					}
				}
				if axis-3 == 7 {
					isRelevant = ref[d] || meshAvailable(d)
				}
				if !isRelevant {
					continue
				}
			}
		}
		if !labEligible(r) {
			continue
		}
		seen[d] = true
		score := aiInterest(r.AutoTags, profile)
		if a, ok := personalRating(d); ok {
			score = a.Score
		}
		img := labImage{tastePhoto: tastePhoto{r.Path, r.Thumb, d}, tags: r.AutoTags, score: score, reference: ref[d], hash: r.DHash, marks: r.AI}
		if blind {
			if ref[d] {
				seenRef++
				sample(&refs, seenRef, 100, img)
			} else {
				seenOther++
				sample(&out, seenOther, 40, img)
			}
		} else {
			out = append(out, img)
		}

	}
	if blind {
		return append(refs, out...)
	}
	if !blind {
		slices.SortStableFunc(out, func(a, b labImage) int { return b.score - a.score })
	}
	return out
}

// Hold back 20% of eligible hand picks, augment with unseen candidates,
// deduplicate by digest, and freeze predictions before collecting labels.
func blindPlan(rows []labImage) []labImage {
	rand.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
	var refs, others []labImage
	for _, r := range rows {
		if r.reference {
			refs = append(refs, r)
		} else {
			others = append(others, r)
		}
	}
	n := min(20, (len(refs)+4)/5)
	picks := append(slices.Clone(refs[:n]), others[:min(40-n, len(others))]...)
	picks = picks[:len(picks)/2*2]
	rand.Shuffle(len(picks), func(i, j int) { picks[i], picks[j] = picks[j], picks[i] })
	return picks
}
func holdBlind(rows []labImage) {
	if len(rows) == 0 {
		if auditHold.Swap(nil) != nil {
			dnaLearn()
		}
		return
	}
	held := map[string]bool{}
	for _, it := range rows {
		held[it.digest] = true
	}
	auditHold.Store(&held)
	dnaLearn()
	profile := aiProfile()
	var db *catDatabase
	if m := activeTaste.Load(); m != nil && len(m.votes) > 0 || activePortrait.Load() != nil {
		if d, e := aiDB(); e == nil {
			db = d
			defer d.close()
		}
	}
	for i, it := range rows {
		if it.marks == nil {
			continue
		}
		interest := tasteInterest(tasteFor(it.tags), db, it.digest, aiInterest(it.tags, profile))
		interest = dnaMatch(it.digest, it.tags, interest)
		prediction := taste6Score(it.digest, it.tags, *it.marks, interest)
		rows[i].score = prediction.rank("like", it.path, "", 0)
		rows[i].baseline = aiRank("like", it.path, "", aiMix(*it.marks, 50), 50, 0)
	}
}
func auditVote(a, b int, choice int) preferenceDay {
	var out preferenceDay
	if a != b && (choice == tasteLeft || choice == tasteRight) {
		out.Decisive = 1
		if (a > b) == (choice == tasteLeft) {
			out.Correct = 1
		}
	}
	return out
}
func taste5BlindVote(a, b labImage, choice int) preferenceDay {
	v := auditVote(a.score, b.score, choice)
	base := auditVote(a.baseline, b.baseline, choice)
	if v.Decisive != 0 && base.Decisive != 0 {
		v.Paired = 1
		v.ModelHits = v.Correct
		v.BaseHits = base.Correct
	}
	return v
}
func auditRecs(items []labImage, f tasteFile) (out preferenceDay) {
	negative := map[string]bool{}
	for _, v := range f.Feedback {
		if v.Level < 0 || v.Aspect != 0 {
			negative[v.Digest] = true
		}
	}
	for _, v := range f.Ratings {
		if v.Score < recommendMinRating {
			negative[v.Digest] = true
		}
	}
	for i, it := range items {
		out.Recommendations++
		if negative[it.digest] || f.Blocked[it.digest] {
			out.Reappeared++
		}
		for _, prior := range items[:i] {
			if it.digest == prior.digest || it.hash != 0 && prior.hash != 0 && bits.OnesCount64(it.hash^prior.hash) <= 4 {
				out.Repeated++
				break
			}
		}
	}
	return
}
func auditRecord(delta preferenceDay) error { return auditSave(delta, "") }
func auditSave(delta preferenceDay, low string) error {
	if privateMode() || vaultLocked() {
		return errors.New("安全模式下暂停评测")
	}
	f := tasteCurrent()
	now := time.Now()
	delta.Day = now.Format(time.DateOnly)
	days := []preferenceDay{}
	for _, d := range f.Audit.Days {
		if d.Day == delta.Day {
			delta.addGrades(d)
			delta.Correct += d.Correct
			delta.Decisive += d.Decisive
			delta.Paired += d.Paired
			delta.ModelHits += d.ModelHits
			delta.BaseHits += d.BaseHits
			delta.Liked += d.Liked
			delta.Reviewed += d.Reviewed
			delta.Repeated += d.Repeated
			delta.Reappeared += d.Reappeared
			delta.Recommendations += d.Recommendations
		} else if d.Day >= now.AddDate(0, 0, -29).Format(time.DateOnly) && d.Day < delta.Day {
			days = append(days, d)
		}
	}
	f.Audit.Days = append(days, delta)
	f.Audit.Low = recentAuditLow(f.Audit.Low, now, low)
	// Only aggregate counters and prior low digests are recorded. Neither
	// is input to ranking, even when loading a saved taste profile.
	if err := atomicJSON(dataPath("taste.json"), f); err != nil {
		return err
	}
	m := activeTaste.Load()
	next := &tasteModel{file: f, votes: map[string]int{}, tags: map[string]int{}, scores: map[string]uint8{}}
	if m != nil {
		m.mu.RLock()
		next.memory = m.memory
		next.axes = m.axes
		next.features = m.features
		next.ratings = m.ratings
		next.palettes = m.palettes
		next.weights = m.weights
		next.midpoint = m.midpoint
		next.votes = m.votes
		next.tags = m.tags
		next.splits = m.splits
		next.splitImages = m.splitImages
		next.scores = make(map[string]uint8, len(m.scores))
		for k, v := range m.scores {
			next.scores[k] = v
		}
		m.mu.RUnlock()
	}
	activeTaste.Store(next)
	return nil
}

func recentAuditLow(old []auditLow, now time.Time, low string) []auditLow {
	first, last := now.AddDate(0, 0, -29).Format(time.DateOnly), now.Format(time.DateOnly)
	out := make([]auditLow, 0, min(3000, len(old)+1))
	if low != "" {
		out = append(out, auditLow{last, low})
	}
	for _, row := range old {
		if len(out) == 3000 {
			break
		}
		if row.Day >= first && row.Day <= last && row.Digest != "" && row.Digest != low {
			out = append(out, row)
		}
	}
	return out
}
func auditExpire(f *tasteFile, now time.Time) bool {
	prune := func(p *tasteFile) bool {
		keep := recentAuditLow(p.Audit.Low, now, "")
		if len(keep) == len(p.Audit.Low) {
			return false
		}
		p.Audit.Low = keep
		return true
	}
	changed := prune(f)
	cloned := false
	for name, p := range f.Profiles {
		if prune(&p) {
			if !cloned {
				f.Profiles = maps.Clone(f.Profiles)
				cloned = true
			}
			f.Profiles[name] = p
			changed = true
		}
	}
	return changed
}

// Freeze prior feedback before the first answer. A duplicate in this round
// must not count as the return of a low score from a previous round.
func auditPrior(items []labImage, f tasteFile, now time.Time) {
	low, negative := map[string]bool{}, map[string]bool{}
	for _, v := range recentAuditLow(f.Audit.Low, now, "") {
		low[v.Digest] = true
	}
	for _, v := range f.Ratings {
		if v.Score < recommendMinRating {
			low[v.Digest] = true
		}
	}
	for _, v := range f.Feedback {
		if v.Level < 0 || v.Aspect != 0 {
			negative[v.Digest] = true
		}
	}
	for i, x := range items {
		items[i].previousLow = low[x.digest]
		items[i].previousNegative = negative[x.digest] || f.Blocked[x.digest] || f.Reasons[x.digest] != 0 || low[x.digest]
	}
}

func auditGrade(item labImage, previous []labImage, id uintptr) (preferenceDay, string) {
	d := preferenceDay{Graded: 1, Reviewed: 1, Recommendations: 1}
	low := ""
	switch id {
	case labLeft:
		d.At90 = 1
		fallthrough
	case labHigh:
		d.At80 = 1
		d.Liked = 1
	case labMid:
	case labRight:
		d.Below60 = 1
		low = item.digest
	default:
		return preferenceDay{}, ""
	}
	if item.previousLow {
		d.LowAgain = 1
	}
	if item.previousNegative {
		d.Reappeared = 1
	}
	for _, p := range previous {
		if p.digest == item.digest || p.hash != 0 && item.hash != 0 && bits.OnesCount64(p.hash^item.hash) <= 4 {
			d.SimilarAgain = 1
			d.Repeated = 1
			break
		}
	}
	return d, low
}
func auditRate(n, total int) string {
	if total == 0 {
		return "未评估"
	}
	return fmt.Sprintf("%.1f%% (%d/%d)", 100*float64(n)/float64(total), n, total)
}
func labMark(img labImage, axis int) error {
	if _, ok := labLookup(img.path, img.digest); !ok || privateMode() {
		return errors.New("图片已变化，请重新加载。")
	}
	f := tasteCurrent()
	if axis == 2 {
		f.Blocked = copyFlag(f.Blocked, img.digest, false)
	} else {
		f.Removed = copyFlag(f.Removed, img.digest, axis != 1)
		if axis != 1 {
			f.Feedback = slices.DeleteFunc(slices.Clone(f.Feedback), func(v tasteVote) bool { return v.Digest == img.digest })
		}
	}
	if e := tasteStore(f); e != nil {
		return e
	}
	portraitInvalidate()
	return nil
}
