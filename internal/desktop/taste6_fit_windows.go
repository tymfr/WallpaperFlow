package desktop

import (
	"errors"
	"hash/fnv"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

type taste6Example struct {
	photo     tastePhoto
	marks     aiMarks
	tags      []string
	score     int
	reference bool
}

func taste6Held(d string) bool {
	h := fnv.New32a()
	_, _ = h.Write([]byte(d))
	return h.Sum32()%5 == 0
}

type taste6Point struct {
	features       []int
	values         []float64
	weight, target float64
}

func (r taste6Point) dot(x []float64) float64 {
	sum := 0.
	for i, j := range r.features {
		sum += x[j] * r.values[i]
	}
	return sum
}
func (r taste6Point) add(x []float64, scale float64) {
	for i, j := range r.features {
		x[j] += r.values[i] * scale
	}
}

// Conjugate gradients solve (X'WX + lambda I)b=X'Wy directly from sparse
// rows. No dense pairwise matrix, new runtime, or image decoding.
func taste6Solve(rows []taste6Point, n int) []float64 {
	x := make([]float64, n)
	r := make([]float64, n)
	for _, row := range rows {
		row.add(r, row.target*row.weight)
	}
	p := slices.Clone(r)
	q := make([]float64, n)
	dot := func(a, b []float64) float64 {
		sum := 0.
		for i, v := range a {
			sum += v * b[i]
		}
		return sum
	}
	rr := dot(r, r)
	for step := 0; step < 28 && rr > 1e-7; step++ {
		for i := range q {
			q[i] = p[i] * 3
		}
		q[0] = 0 // do not shrink the intercept
		for _, row := range rows {
			row.add(q, row.dot(p)*row.weight)
		}
		den := dot(p, q)
		if den <= 1e-10 {
			break
		}
		a := rr / den
		for i := range x {
			x[i] += a * p[i]
			r[i] -= a * q[i]
		}
		next := dot(r, r)
		for i := range p {
			p[i] = r[i] + next/rr*p[i]
		}
		rr = next
	}
	return x
}

func taste6Fit(samples []taste6Example, prior *taste6Model) (*taste6Model, error) {
	m := &taste6Model{Version: 1, Date: taste6Date(), Tags: map[string]float64{}, Support: map[string]int{}}
	if prior != nil {
		m.PriorVersion = prior.Version
		m.Version = prior.Version + 1
	}
	index := map[string]int{}
	var rows []taste6Point
	var test []taste6Example
	seen := map[string]bool{}
	lo, hi := 100, 0
	for _, e := range samples {
		d := e.photo.digest
		if d == "" || seen[d] || e.score < 0 || e.score > 100 || !taste6Available(e.marks) {
			continue
		}
		seen[d] = true
		// Split by digest before using scores or collecting feature statistics.
		// Reference-only examples never enter the accuracy denominator.
		if taste6Held(d) {
			if !e.reference {
				test = append(test, e)
			}
			continue
		}
		r := taste6Point{features: []int{0}, values: []float64{1}, target: float64(e.score), weight: 1}
		if e.reference {
			r.weight = .3
			m.References++
		}
		lo = min(lo, e.score)
		hi = max(hi, e.score)
		for i, v := range taste6Factors(e.marks, e.tags) {
			r.features = append(r.features, i+1)
			r.values = append(r.values, v)
		}
		for _, tag := range e.tags {
			if taste4TagFocus(tag) == 0 {
				continue
			}
			j, ok := index[tag]
			if !ok {
				j = len(index) + 8
				index[tag] = j
			}
			if slices.Contains(r.features, j) {
				continue
			}
			m.Support[tag]++
			r.features = append(r.features, j)
			r.values = append(r.values, 1)
		}
		rows = append(rows, r)
	}
	m.Count = len(rows)
	if m.Count < 6 || m.Count-m.References < 2 || hi-lo < 5 {
		return nil, errors.New("训练集需至少 6 张，其中至少 2 张手动评分，分差至少 5 分。约两成图片独立留测。")
	}
	w := taste6Solve(rows, 8+len(index))
	m.Intercept = w[0]
	copy(m.Factors[:], w[1:8])
	for tag, i := range index {
		m.Tags[tag] = w[i]
	}
	for _, e := range test {
		score, _, _ := m.predict(e.marks, e.tags)
		m.Validation.observe(score, e.score)
		m.Baseline.observe(aiMix(e.marks, 50), e.score)
		if prior != nil {
			old, _, _ := prior.predict(e.marks, e.tags)
			m.Prior.observe(old, e.score)
		}
	}
	return m, nil
}

const (
	sixRoot = iota
	sixAdded
	sixRatings
	sixExcluded
	sixOther
	sixTraining
	sixUncertain
)

func taste6Eligible(r *catalogRow, f tasteFile) bool {
	return r != nil && r.AI != nil && r.AI.Version == aiVersion && !f.Blocked[r.Digest] && !f.Removed[r.Digest] && !feedbackHeld(r.Digest) && labEligible(r)
}
func taste6Collect(mode int, query string) []taste6Example {
	if privateMode() || vaultLocked() {
		return nil
	}
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	f := tasteCurrent()
	p := taste6Options(f)
	folder := portraitRoot()
	query = strings.ToLower(strings.TrimSpace(query))
	ratings := make(map[string]photoRating, len(f.Ratings))
	for _, r := range f.Ratings {
		ratings[r.Digest] = r
	}
	seen := map[string]bool{}
	var list []taste6Example
	today := taste6Date()
	eligible := 0
	c.mu.RLock()
	defer c.mu.RUnlock()
	for _, key := range c.paths {
		r := c.rows[key]
		if r == nil || seen[r.Digest] {
			continue
		}
		d := r.Digest
		rated, hasRating := ratings[d]
		_, added := p.Samples[d]
		excluded := p.Excluded[d]
		if query != "" && !strings.Contains(strings.ToLower(r.Path), query) && !slices.ContainsFunc(r.AutoTags, func(s string) bool { return strings.Contains(strings.ToLower(s), query) }) {
			continue
		}
		if mode != sixTraining && mode != sixRatings && mode != sixUncertain && portraitExcluded(r.Path) {
			continue
		}
		switch mode {
		case sixRoot:
			if folder == "" || !pathUnder(r.Path, []string{folder}) {
				continue
			}
		case sixAdded:
			if !added {
				continue
			}
		case sixExcluded:
			if !excluded {
				continue
			}
		case sixRatings:
			if !hasRating {
				continue
			}
		case sixOther:
			if excluded || added {
				continue
			}
		case sixTraining:
			if excluded || !hasRating && (!added || portraitExcluded(r.Path)) || hasRating && taste5Focused(f, rated) {
				continue
			}
		case sixUncertain:
			if hasRating || excluded || added || p.Day == today && slices.Contains(p.Done, d) || f.Reasons[d] != 0 {
				continue
			}
		}
		if !taste6Eligible(r, f) {
			continue
		}
		seen[d] = true
		eligible++
		at := len(list)
		if mode == sixUncertain && at == 512 {
			at = rand.IntN(eligible)
			if at >= 512 {
				continue
			}
		}
		score := p.Samples[d]
		if hasRating {
			score = rated.Score
		}
		x := taste6Example{photo: tastePhoto{r.Path, r.Thumb, d}, marks: *r.AI, tags: slices.Clone(r.AutoTags), score: score, reference: !hasRating}
		if at == len(list) {
			list = append(list, x)
		} else {
			list[at] = x
		}
	}
	return list
}
func taste6Train() error {
	if privateMode() || vaultLocked() {
		return errors.New("当前无法训练")
	}
	p := taste6Options(tasteCurrent())
	m, err := taste6Fit(taste6Collect(sixTraining, ""), p.Current)
	if err != nil {
		return err
	}
	// Commit both snapshots atomically. A write failure keeps the old model
	// and its earlier backup intact.
	if p.Previous != nil {
		m.Version = max(m.Version, p.Previous.Version+1)
	}
	p.Previous, p.Current = p.Current, m
	return taste6Save(p)
}
func taste6Examples(items []taste6Example, remove bool) error {
	if privateMode() || vaultLocked() || len(items) == 0 {
		return errors.New("没有可调整的样本")
	}
	f := tasteCurrent()
	p := taste6Options(f)
	p.Samples = maps.Clone(p.Samples)
	p.Excluded = maps.Clone(p.Excluded)
	if p.Samples == nil {
		p.Samples = map[string]int{}
	}
	if p.Excluded == nil {
		p.Excluded = map[string]bool{}
	}
	c := catalogLive.Load()
	if c == nil {
		return errors.New("图库未启动")
	}
	c.mu.RLock()
	n := 0
	for _, x := range items {
		d := x.photo.digest
		r := c.rows[catKey(x.photo.path)]
		if !taste6Eligible(r, f) || r.Digest != d {
			continue
		}
		if remove {
			delete(p.Samples, d)
			p.Excluded[d] = true
		} else {
			if portraitExcluded(r.Path) {
				continue
			}
			delete(p.Excluded, d)
			p.Samples[d] = 85
		}
		n++
	}
	c.mu.RUnlock()
	if n == 0 {
		return errors.New("没有符合条件的样本，参考图排除甄选与私人目录")
	}
	return taste6Save(p)
}

func taste6Uncertain(limit int) []taste6Example {
	p := taste6Options(tasteCurrent())
	if p.Day == taste6Date() {
		limit -= len(p.Done)
	}
	if limit <= 0 {
		return nil
	}
	pool := taste6Collect(sixUncertain, "")
	type pick struct {
		x        taste6Example
		priority int
	}
	var best []pick
	weights := aiProfile()
	for _, x := range pool {
		base := aiInterest(x.tags, weights)
		pred, confidence := base, 0
		if p.Current != nil {
			pred, confidence, _ = p.Current.predict(x.marks, x.tags)
		}
		other := aiMix(x.marks, 50)
		priority := 2*(100-confidence) + int(math.Abs(float64(pred-other))) - int(math.Abs(float64(pred-60)))
		if len(best) == limit && priority <= best[limit-1].priority {
			continue
		}
		i, _ := slices.BinarySearchFunc(best, priority, func(a pick, b int) int { return b - a.priority })
		best = slices.Insert(best, i, pick{x, priority})
		if len(best) > limit {
			best = best[:limit]
		}
	}
	out := make([]taste6Example, len(best))
	for i, it := range best {
		out[i] = it.x
	}
	return out
}
func taste6DailyDone(d string) error {
	p := taste6Options(tasteCurrent())
	if p.Day != taste6Date() {
		p.Day = taste6Date()
		p.Done = nil
	}
	if len(p.Done) >= p.Limit || slices.Contains(p.Done, d) {
		return errors.New("今天已完成这项学习")
	}
	p.Done = append(slices.Clone(p.Done), d)
	return taste6Save(p)
}
