package desktop

import (
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
)

// Scores are absolute signals. In the neutral band only, preserve a clear
// downward correction as weak negative evidence for older profiles.
func taste4RatingWeight(score int) int {
	switch {
	case score >= 95:
		return 5
	case score >= 90:
		return 3
	case score >= 80:
		return 2
	case score >= 70:
		return 1
	case score >= 60:
		return 0
	case score >= 40:
		return -2
	default:
		return -5
	}
}
func taste4Vote(r photoRating) int {
	v := taste4RatingWeight(r.Score)
	if v == 0 && r.Original-r.Score >= 10 {
		return -1
	}
	return v
}

func tagFocus(axis int) bool { return axis == focusMood || axis >= focusClothes && axis < focusCount }

var taste4Terms = sync.OnceValue(func() map[string]int {
	out := map[string]int{}
	for k, i := range dnaTerms() {
		out[k] = [...]int{focusPhotography, focusClothes, focusPose, focusLayout, focusScene, focusColor, focusLight}[i]
	}
	for _, tag := range aiGroups()["情绪氛围"] {
		out[tag] = focusMood
	}
	for _, p := range stylePrompts() {
		if p.label == "" {
			continue
		}
		switch p.axis {
		case "服饰", "服装":
			out[p.label] = focusClothes
		case "妆容":
			out[p.label] = focusMakeup
		case "发型":
			out[p.label] = focusHair
		case "画面氛围":
			out[p.label] = focusMood
		case "摄影风格":
			out[p.label] = focusPhotography
		}
	}
	for axis, terms := range map[int]string{
		focusScene:   "春天 夏天 秋天 冬天 雪景 雨天 雾景 晴天 闪电 彩虹",
		focusClothes: "白衣 服饰",
		focusLayout:  "三分构图 对称构图 右侧留白 全景 中景 特写",
		focusLight:   "侧光 暗调 明亮",
	} {
		for _, k := range strings.Fields(terms) {
			out[k] = axis
		}
	}
	for _, k := range strings.Fields("人像 人物 单人 肖像 写真") {
		delete(out, k)
	}
	return out
})

func taste4TagFocus(tag string) int { return taste4Terms()[tag] }
func taste4Has(tags []string, focus int) bool {
	for _, t := range tags {
		if taste4TagFocus(t) == focus {
			return true
		}
	}
	return false
}

type taste4Dimension struct {
	Name            string
	Score, Evidence int
	Tags            []string
}

type taste4Example struct {
	tags  []string
	votes [focusCount]int
}

type taste4Book struct {
	examples map[string]taste4Example
	weights  map[string]int
	evidence [focusCount]int
}

// Apply only the changed examples to an immutable snapshot. Neither the
// snapshot nor the label cache is written to disk. Removals and undo use
// the exact inverse of the previous contribution.
func (b *taste4Book) apply(x taste4Example, sign int) {
	var seen [focusCount]bool
	for _, tag := range x.tags {
		i := taste4TagFocus(tag)
		v := x.votes[i]
		if i == 0 || v == 0 {
			continue
		}
		b.weights[tag] += sign * v
		if b.weights[tag] == 0 {
			delete(b.weights, tag)
		}
		if !seen[i] {
			seen[i] = true
			b.evidence[i] += sign
		}
	}
}

func taste4Learn(f tasteFile, prev *taste4Book, labels func(string, map[string]taste4Example) []string) *taste4Book {
	b := &taste4Book{examples: map[string]taste4Example{}, weights: map[string]int{}}
	if prev != nil {
		b.weights = maps.Clone(prev.weights)
		b.evidence = prev.evidence
	}
	vote := func(d string, focus, level int) {
		if d == "" || level == 0 || f.Blocked[d] || f.Removed[d] || feedbackHeld(d) || sensitivePending(d) {
			return
		}
		if focus != 0 && !tagFocus(focus) {
			return
		}
		x := b.examples[d]
		for i := 1; i < focusCount; i++ {
			if tagFocus(i) && (focus == 0 || focus == i) {
				x.votes[i] += level
			}
		}
		b.examples[d] = x
	}
	for _, pairs := range [][]tasteAnswer{f.Answers, f.Daily, f.Portraits} {
		for _, a := range pairs {
			l, r := tasteLevels(a.Choice)
			if tagFocus(a.Focus) {
				l *= 2
				r *= 2
			}
			vote(a.Left, a.Focus, l)
			vote(a.Right, a.Focus, r)
		}
	}
	for _, v := range f.Feedback {
		if v.Aspect == 0 {
			vote(v.Digest, 0, v.Level*2)
		}
	}
	for _, r := range f.Ratings {
		if !taste5Focused(f, r) {
			vote(r.Digest, 0, taste4Vote(r))
		}
	}
	for d, axis := range f.Reasons {
		if tagFocus(axis) {
			vote(d, axis, -5)
		}
	}
	if prev != nil {
		for d, x := range prev.examples {
			if _, ok := b.examples[d]; !ok {
				b.apply(x, -1)
			}
		}
	}
	for d, x := range b.examples {
		if prev != nil {
			if old, ok := prev.examples[d]; ok {
				if len(old.tags) > 0 && old.votes == x.votes {
					b.examples[d] = old
					continue
				}
				b.apply(old, -1)
			}
		}
		if len(x.tags) == 0 {
			for _, tag := range labels(d, b.examples) {
				if taste4TagFocus(tag) != 0 && !slices.Contains(x.tags, tag) {
					x.tags = append(x.tags, tag)
				}
			}
		}
		b.examples[d] = x
		b.apply(x, 1)
	}
	return b
}

// Use only existing analysis. Prefer live tags, including composition
// labels added after inference. Fall back to indexed labels at startup.
func taste4Build(f tasteFile) *taste4Book {
	var prev *taste4Book
	if m := activeTaste.Load(); m != nil {
		prev = m.axes
	}
	var byDigest map[string][]string
	var db *catDatabase
	var tried bool
	defer func() {
		if db != nil {
			db.close()
		}
	}()
	return taste4Learn(f, prev, func(d string, examples map[string]taste4Example) []string {
		if byDigest == nil {
			byDigest = map[string][]string{}
			pending := map[string]bool{}
			for key, v := range examples {
				if prev == nil || len(prev.examples[key].tags) == 0 || v.votes != prev.examples[key].votes {
					pending[key] = true
				}
			}
			if c := catalogLive.Load(); c != nil {
				c.mu.RLock()
				for _, key := range c.paths {
					r := c.rows[key]
					if r != nil && pending[r.Digest] && !r.Broken && len(r.AutoTags) > 0 && !vaultHidden(r.Path) {
						byDigest[r.Digest] = slices.Clone(r.AutoTags)
						delete(pending, r.Digest)
						if len(pending) == 0 {
							break
						}
					}
				}
				c.mu.RUnlock()
			}
		}
		if tags := byDigest[d]; len(tags) > 0 {
			return tags
		}
		if !tried {
			db, _ = aiDB()
			tried = true
		}
		if db != nil {
			feature, _ := aiRead(db, d)
			return feature.Labels
		}
		return nil
	})
}

func taste4Tags() map[string]int {
	out := map[string]int{}
	if m := activeTaste.Load(); m != nil {
		if m.axes != nil {
			maps.Copy(out, m.axes.weights)
		}
		for tag, boost := range m.file.TagBoost {
			if taste4TagFocus(tag) != 0 {
				out[tag] += boost
			}
		}
	}
	return out
}
func taste4SetTag(tag string, boost int) error {
	if privateMode() || vaultLocked() || taste4TagFocus(tag) == 0 || boost < -10 || boost > 10 {
		return errors.New("标签或权重不可用")
	}
	f := tasteCurrent()
	f.TagBoost = maps.Clone(f.TagBoost)
	if boost == 0 {
		delete(f.TagBoost, tag)
	} else {
		if f.TagBoost == nil {
			f.TagBoost = map[string]int{}
		}
		f.TagBoost[tag] = boost
	}
	return tasteStore(f)
}
func taste4Weight(m *tasteModel, tag string) int {
	if m == nil {
		return 0
	}
	w := m.file.TagBoost[tag]
	if m.axes != nil {
		w += m.axes.weights[tag]
	}
	return w
}
func taste4Signal(weight int) int {
	return int(math.Round(50 * float64(weight) / (4 + math.Abs(float64(weight)))))
}
func taste4Adjustment(tags []string) (int, string) {
	m := activeTaste.Load()
	if m == nil {
		return 0, ""
	}
	var signal [focusCount]int
	var why string
	peak := 0
	for _, t := range tags {
		w := taste4Weight(m, t)
		if w == 0 {
			continue
		}
		i := taste4TagFocus(t)
		if i == 0 {
			continue
		}
		signal[i] += w
		if max(w, -w) > peak {
			peak = max(w, -w)
			why = t + "符合偏好"
			if w < 0 {
				why = t + "偏好较低"
			}
		}
	}
	if peak == 0 {
		return 0, ""
	}
	sum := 0
	for _, v := range signal {
		if v != 0 {
			sum += taste4Signal(v)
		}
	}
	delta := max(-12, min(12, int(math.Round(float64(sum)/5))))
	if delta == 0 {
		return 0, ""
	}
	return delta, why
}

func taste4AxisScore(d string, tags []string, i int) int {
	if detailFocus(i) {
		return meshAxisScore(d, i)
	}
	w := 0
	m := activeTaste.Load()
	for _, tag := range tags {
		if taste4TagFocus(tag) == i {
			w += taste4Weight(m, tag)
		}
	}
	return 50 + taste4Signal(w)
}

func taste4Dimensions(digest string, tags []string) []taste4Dimension {
	out := make([]taste4Dimension, 0, focusCount-1)
	m := activeTaste.Load()
	dna.RLock()
	defer dna.RUnlock()
	for i := 1; i < focusCount; i++ {
		a := taste4Dimension{Name: focusNames[i], Score: 50}
		if detailFocus(i) {
			if dna.cfg.Enabled && dna.cache.Advanced {
				axis := focusAxis(i)
				shape := dna.cache.Details[digest]
				if digest == "" || shape[axis] != ([4]uint8{}) {
					a.Evidence = dna.profile.evidence[axis]
					n, _ := dna.profile.adjust(shape, i)
					a.Score += n
				}
			}
		} else {
			if m != nil && m.axes != nil {
				a.Evidence = m.axes.evidence[i]
			}
			w := 0
			for _, tag := range tags {
				if taste4TagFocus(tag) == i && !slices.Contains(a.Tags, tag) {
					a.Tags = append(a.Tags, tag)
					w += taste4Weight(m, tag)
				}
			}
			a.Score += taste4Signal(w)
		}
		out = append(out, a)
	}
	return out
}

func taste4Summary() []taste4Dimension {
	out := taste4Dimensions("", nil)
	weights := taste4Tags()
	for t, w := range weights {
		i := taste4TagFocus(t)
		if i == 0 || w <= 0 {
			continue
		}
		out[i-1].Tags = append(out[i-1].Tags, t)
	}
	for i := range out {
		a := &out[i]
		slices.SortFunc(a.Tags, func(x, y string) int {
			if n := weights[y] - weights[x]; n != 0 {
				return n
			}
			return strings.Compare(x, y)
		})
		if len(a.Tags) > 0 {
			a.Tags = a.Tags[:min(len(a.Tags), 5)]
			a.Score += taste4Signal(weights[a.Tags[0]])
		}
	}
	return out
}
