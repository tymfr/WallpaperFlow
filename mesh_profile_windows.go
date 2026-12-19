package main

import (
	"errors"
	"math"
	"slices"
)

const (
	focusOverall = iota
	focusContour
	focusEyes
	focusBalance
	focusExpression
	focusMood
)

var focusNames = []string{"整体感觉", "脸型轮廓", "眉眼", "五官比例", "神态表情", "气质氛围"}

func detailFocus(f int) bool { return f >= focusContour && f <= focusExpression }

type meshCluster struct {
	center [4]float64
	mass   float64
}
type meshModes []meshCluster
type meshProfile struct {
	references, like, avoid [4]meshModes
	samples                 int
}

// Different scales keep mouth opening from swamping small eye ratios.
// All numbers are in quantized units. Model is rebuilt from encrypted
// observations, never serialized as a second source of private data.
var meshScale = [4][4]float64{{3, 2, 3, 2}, {1, 1.5, 5, 3}, {2, 1.5, 2, 2}, {3, 6, 3, 5}}

func (m meshModes) nearest(axis int, v [4]uint8) (int, float64) {
	k, best := -1, math.Inf(1)
	for i, c := range m {
		d := 0.
		for j, b := range v {
			z := (float64(b) - c.center[j]) / meshScale[axis][j]
			d += z * z
		}
		if d < best {
			k, best = i, d
		}
	}
	return k, best
}
func (m *meshModes) add(axis int, v [4]uint8, mass float64) {
	k, d := m.nearest(axis, v)
	if d > 5 && len(*m) < 8 {
		k = len(*m)
		*m = append(*m, meshCluster{})
	}
	if d > 32 && len(*m) == 8 && (*m)[k].mass > 0 {
		return
	}
	c := &(*m)[k]
	c.mass += mass
	for j, x := range v {
		c.center[j] += (float64(x) - c.center[j]) * mass / c.mass
	}
}
func (m meshModes) match(axis int, v [4]uint8) float64 {
	k, d := m.nearest(axis, v)
	if k < 0 {
		return 0
	}
	return math.Exp(-d/6) * min(1, .5+.25*m[k].mass)
}

func (p *meshProfile) train(cache contourCache, f tasteFile) {
	*p = meshProfile{}
	if !cache.Advanced {
		return
	}
	var ids []string
	for d, ref := range cache.References {
		if ref && cache.Details[d] != (meshShape{}) {
			ids = append(ids, d)
		}
	}
	slices.Sort(ids)
	p.samples = len(ids)
	for _, d := range ids {
		for i, v := range cache.Details[d] {
			p.references[i].add(i, v, 1)
		}
	}
	vote := func(d string, focus, level int) {
		shape := cache.Details[d]
		if level == 0 || shape == (meshShape{}) || focus == focusMood {
			return
		}
		for i, v := range shape {
			if focus != focusOverall && focus != i+1 {
				continue
			}
			dst := &p.like[i]
			if level < 0 {
				dst = &p.avoid[i]
			}
			mass := math.Abs(float64(level))
			if detailFocus(focus) {
				mass *= 2
			}
			dst.add(i, v, mass)
		}
	}
	for _, pairs := range [][]tasteAnswer{f.Answers, f.Daily, f.Portraits} {
		for _, pair := range pairs {
			l, r := tasteLevels(pair.Choice)
			vote(pair.Left, pair.Focus, l)
			vote(pair.Right, pair.Focus, r)
		}
	}
	for _, feedback := range f.Feedback {
		vote(feedback.Digest, 0, feedback.Level)
	}
	for _, rating := range f.Ratings {
		delta := rating.Score - rating.Original
		if delta != 0 {
			vote(rating.Digest, 0, delta/10+int(math.Copysign(1, float64(delta))))
		}
	}
}

// A small reference prior, plus stronger evidence from explicit choices.
// Compare positive and negative modes separately; distant negatives have
// no effect. Several different preferred shapes can coexist.
func (p *meshProfile) adjust(shape meshShape, focus int) (int, string) {
	if shape == (meshShape{}) {
		return 0, ""
	}
	sum, weight, strongest := 0., 0., 0.
	why := ""
	for i, v := range shape {
		if focus != 0 && focus != i+1 {
			continue
		}
		prior := 0.
		if p.samples >= 4 {
			prior = 7*p.references[i].match(i, v) - 3
		}
		explicit := len(p.like[i])+len(p.avoid[i]) != 0
		if !explicit && p.samples < 4 {
			continue
		}
		scale := 1.
		if explicit {
			scale = 3
		}
		value := prior + 10*(p.like[i].match(i, v)-p.avoid[i].match(i, v))
		sum += value * scale
		weight += scale
		if math.Abs(value) > strongest {
			strongest = math.Abs(value)
			why = focusNames[i+1] + "接近偏好"
			if value < 0 {
				why = focusNames[i+1] + "匹配偏低"
			}
		}
	}
	n := int(math.Round(sum / max(1, weight)))
	if n < 2 && n > -2 {
		why = ""
	}
	return n, why
}
func meshAvailable(d string) bool {
	dna.RLock()
	defer dna.RUnlock()
	return dna.cfg.Enabled && dna.cache.Advanced && dna.cache.Details[d] != (meshShape{})
}
func meshAxisScore(d string, focus int) int {
	dna.RLock()
	defer dna.RUnlock()
	if !dna.cfg.Enabled || !dna.cache.Advanced || !detailFocus(focus) {
		return 50
	}
	n, _ := dna.profile.adjust(dna.cache.Details[d], focus)
	return 50 + n
}
func meshSet(on bool) error {
	dna.Lock()
	defer dna.Unlock()
	if !dna.cfg.Enabled || !localProtection.Load() {
		return errors.New("请先启用本机加密轮廓学习")
	}
	old := dna.cache.Advanced
	dna.cache.Advanced = on
	dna.dirty++
	if err := dnaSaveLocked(); err != nil {
		dna.cache.Advanced = old
		return err
	}
	dna.generation++
	dnaLearnLocked()
	return nil
}
func meshStatus() (bool, int, int) {
	dna.RLock()
	defer dna.RUnlock()
	return dna.cfg.Enabled && dna.cache.Advanced, dna.profile.samples, dna.usable
}

// Process existing personal examples first on upgrade, keeping catalog
// order stable within each group. Caller holds the catalog read lock.
func prioritizedAnalysis(keys []string, rows map[string]*catalogRow) []string {
	dna.RLock()
	defer dna.RUnlock()
	if !dna.cfg.Enabled || !dna.cache.Advanced {
		return slices.Clone(keys)
	}
	priority := func(key string) bool {
		r := rows[key]
		return r != nil && (dna.cache.References[r.Digest] || dna.training[r.Digest])
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if priority(k) {
			out = append(out, k)
		}
	}
	for _, k := range keys {
		if !priority(k) {
			out = append(out, k)
		}
	}
	return out
}
