package desktop

import (
	"errors"
	"slices"
	"strconv"
	"strings"
)

type scoreGate struct {
	Basis       int `json:",omitempty"`
	Minimum     int
	HideUnknown bool
}

func (g scoreGate) active() bool { return g.Minimum > 0 || g.HideUnknown }
func (g scoreGate) allows(v reviewScore) bool {
	s := v.effective()
	if s < 0 {
		return !g.HideUnknown
	}
	return s >= g.Minimum
}

func scoreNumber(text string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil || n < 0 || n > 100 {
		return 0, errors.New(iqText("请填写 0–100 的整数。", "Enter an integer from 0 to 100."))
	}
	return n, nil
}

// Missing and zero have distinct meanings. Use the same AI score as the
// desktop badge, retaining the pre-correction value when a rating exists.
type reviewScore struct{ ai, mine int }

func (s reviewScore) effective() int {
	if s.mine >= 0 {
		return s.mine
	}
	return s.ai
}

// A saved zero is a real rating. Missing ratings alone fall back to AI.
func (s reviewScore) label() string {
	if s.mine >= 0 {
		text := iqText("我评 ", "Mine ") + strconv.Itoa(s.mine)
		if s.ai >= 0 {
			text += " · AI " + strconv.Itoa(s.ai)
		}
		return text
	}
	if s.ai >= 0 {
		return "AI " + strconv.Itoa(s.ai)
	}
	return iqText("未评分", "Unrated")
}
func photoReview(path string) reviewScore {
	if !privateMode() && vaultGalleryAllowed() && !vaultHidden(path) {
		if r, ok := scoreRow(path); ok && !r.Broken && !sensitivePending(r.Digest) {
			return rowScore(&r)
		}
	}
	return reviewScore{-1, -1}
}
func originalAI(r *catalogRow) int {
	r = withSharedScores20(r)
	if r == nil || r.AI == nil || r.AI.Version != aiVersion {
		return -1
	}
	base := dnaMatch(r.Digest, r.AutoTags, tasteInterest(tasteFor(r.AutoTags), nil, r.Digest, aiAffinity(r.AutoTags)))
	return taste6Score(r.Digest, r.AutoTags, *r.AI, base).Total
}
func rowScore(r *catalogRow) reviewScore {
	r = withSharedScores20(r)
	v := reviewScore{-1, -1}
	if r == nil || r.Broken {
		return v
	}
	if rating, ok := personalRating(r.Digest); ok {
		v.mine = rating.Score
		if rating.AI {
			v.ai = rating.Original
		} else if r.AI != nil && r.AI.Version == aiVersion {
			v.ai = aiMix(*r.AI, aiAffinity(r.AutoTags))
		}
	} else {
		v.ai = originalAI(r)
	}
	return v
}

// Release the catalog lock before consulting taste and AI state.
func scoreRow(path string) (catalogRow, bool) {
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		r := c.rows[catKey(path)]
		if r != nil {
			copy := *r
			c.mu.RUnlock()
			return copy, true
		}
		c.mu.RUnlock()
	}
	return catalogRow{}, false
}
func scoreAllowed(path string) bool {
	g := prefs.ScoreGate
	if !g.active() {
		return true
	}
	row, ok := scoreRow(path)
	if !ok {
		return !g.HideUnknown
	}
	return !row.Broken && g.acceptsRow(&row)
}
func (p *playlist) scoreReservations() {
	if !prefs.ScoreGate.active() && !hasRules95() {
		return
	}
	blocked := func(set photoSet) bool {
		for i, path := range set {
			if p.locks[i] == "" && !eligible95(i, path) {
				return true
			}
		}
		return false
	}
	p.trimPending(blocked)
	p.forward = slices.DeleteFunc(p.forward, blocked)
}
func refreshScoreQueues() {
	if !prefs.ScoreGate.active() && !hasRules95() {
		return
	}
	for _, p := range allLists() {
		p.deck = nil
		p.scoreReservations()
	}
	catalogVersion = 0
	syncPlaybackCatalog(true)
	refreshRotation()
	refreshPeek()
}
