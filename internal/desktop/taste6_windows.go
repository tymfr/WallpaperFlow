package desktop

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var taste6Defaults = [5]int{35, 15, 25, 15, 10}
var taste6Names = [5]string{"个人偏好", "人像风格", "画面美感", "技术质量", "屏幕适配"}

type taste6Prefs struct {
	Configured        bool
	Weights           [5]int
	Current, Previous *taste6Model
	Samples           map[string]int  `json:",omitempty"`
	Excluded          map[string]bool `json:",omitempty"`
	Day               string          `json:",omitempty"`
	Done              []string        `json:",omitempty"`
	Limit             int             `json:",omitempty"`
}
type taste6Scores struct {
	Personal, Portrait, Quality, Technical, Fit, Total, Confidence, Predicted int
	HasPortrait, Rated, Trained                                               bool
	Reason                                                                    string
}
type taste6Metric struct {
	Count, Within10, Error int
}

func (s *taste6Metric) observe(prediction, truth int) {
	distance := max(prediction-truth, truth-prediction)
	s.Count++
	s.Error += distance
	if distance <= 10 {
		s.Within10++
	}
}
func (s taste6Metric) mae() float64 {
	if s.Count == 0 {
		return 0
	}
	return float64(s.Error) / float64(s.Count)
}
func (s taste6Metric) report() string {
	if s.Count == 0 {
		return "未评估"
	}
	return fmt.Sprintf("MAE %.1f   ·   误差 ≤10 分  %s", s.mae(), auditRate(s.Within10, s.Count))
}

// This snapshot contains coefficients and counts only. The existing
// per-photo marks and descriptive tags stay in the local catalog.
type taste6Model struct {
	Version, Count, References, PriorVersion int
	Date                                     string
	Intercept                                float64
	Factors                                  [7]float64
	Tags                                     map[string]float64
	Support                                  map[string]int
	Validation, Baseline, Prior              taste6Metric
}

func taste6Options(f tasteFile) taste6Prefs {
	var p taste6Prefs
	if f.Six != nil {
		p = *f.Six
	}
	if !taste6WeightsValid(p.Weights) {
		p.Weights = taste6Defaults
	}
	if p.Limit < 5 || p.Limit > 10 {
		p.Limit = 5
	}
	return p
}
func taste6WeightsValid(w [5]int) bool {
	sum := 0
	for _, n := range w {
		if n < 0 || n > 100 {
			return false
		}
		sum += n
	}
	return sum == 100 && w[1] != 100
}
func taste6Save(p taste6Prefs) error {
	if privateMode() || vaultLocked() || !taste6WeightsValid(p.Weights) || p.Limit < 5 || p.Limit > 10 {
		return errors.New("五项权重需合计 100，且人像权重不能独占")
	}
	f := tasteCurrent()
	f.Six = &p
	if e := tasteStoreProfile(f, false); e != nil {
		return e
	}
	taste5Refresh()
	return nil
}
func taste6Restore() error {
	p := taste6Options(tasteCurrent())
	if p.Previous == nil {
		return errors.New("没有可回退的训练版本")
	}
	p.Current, p.Previous = p.Previous, p.Current
	return taste6Save(p)
}
func taste6Clear() error {
	p := taste6Options(tasteCurrent())
	p.Current, p.Previous = nil, nil
	p.Weights = taste6Defaults
	p.Configured = false
	return taste6Save(p)
}
func taste6Factors(m aiMarks, tags []string) [7]float64 {
	v := [7]float64{}
	for i, n := range []int{m.Aesthetic, m.Technical, m.Fit, m.Composition, m.Color, m.Clean} {
		v[i] = (float64(n) - 50) / 50
	}
	if portraitTag(tags) {
		v[6] = 1
	}
	return v
}
func taste6Available(m aiMarks) bool {
	return m.Version == aiVersion || m.Version == 0 && m != (aiMarks{})
}
func (m *taste6Model) predict(marks aiMarks, tags []string) (int, int, string) {
	value := m.Intercept
	largest, term := 0., ""
	for i, v := range taste6Factors(marks, tags) {
		delta := m.Factors[i] * v
		value += delta
		if math.Abs(delta) > math.Abs(largest) {
			largest, term = delta, [7]string{"美感", "画质", "屏幕适配", "构图", "色彩", "画面简洁度", "人像"}[i]
		}
	}
	evidence, known := 0, 0
	for _, tag := range tags {
		if taste4TagFocus(tag) == 0 {
			continue
		}
		known++
		evidence += min(8, m.Support[tag])
		delta := m.Tags[tag]
		value += delta
		if math.Abs(delta) > math.Abs(largest) {
			largest, term = delta, tag
		}
	}
	// A coverage indicator, not a probability. An unvalidated model never
	// earns a high confidence rating just because it saw many examples.
	confidence := min(36, m.Count*2) + evidence*32/max(1, known*8)
	if m.Validation.Count >= 3 {
		confidence += min(27, max(0, 33-int(m.Validation.mae())))
	}
	why := "接近训练样本均值"
	if math.Abs(largest) >= 1 {
		why = fmt.Sprintf("%s %+d", term, int(math.Round(largest)))
	}
	return aiBound(value), confidence, why
}

// Portrait style has a separate score. Only already-authorized shape
// ratios may contribute; neither geometry nor identity enters regression.
func taste6Portrait(d string, tags []string) (int, bool) {
	if !portraitTag(tags) {
		return 0, false
	}
	m := activeTaste.Load()
	n, have := 0, false
	for _, tag := range tags {
		switch taste4TagFocus(tag) {
		case focusMakeup, focusHair, focusClothes, focusPose:
			if w := taste4Weight(m, tag); w != 0 {
				n += w
				have = true
			}
		}
	}
	score := 50 + taste4Signal(n)
	dna.RLock()
	if dna.cfg.Enabled && dna.cache.Advanced && dna.cache.Details[d] != (meshShape{}) && taste5DNA(dna.cfg).Weights[7] > -3 {
		v, _ := dna.profile.adjust(dna.cache.Details[d], focusOverall)
		if v != 0 {
			score += v * 2
			have = true
		}
	}
	dna.RUnlock()
	return max(0, min(100, score)), have
}
func taste6Score(digest string, tags []string, marks aiMarks, preference int) taste6Scores {
	f := tasteCurrent()
	p := taste6Options(f)
	s := taste6Scores{Personal: preference, Predicted: preference, Quality: 50, Technical: 50, Fit: 50, Reason: "沿用现有偏好，尚无独立模型预测"}
	s.Portrait, s.HasPortrait = taste6Portrait(digest, tags)
	if taste6Available(marks) {
		s.Quality = (marks.Aesthetic*5 + marks.Color*2 + marks.Composition*2 + marks.Clean + 5) / 10
		s.Technical = marks.Technical
		s.Fit = marks.Fit
		if p.Current != nil {
			s.Trained = true
			s.Predicted, s.Confidence, s.Reason = p.Current.predict(marks, tags)
			s.Personal = s.Predicted
			// Explicit corrections stay live between retraining runs. They
			// never change the independent validation prediction.
			manual, _ := feedbackAdjustment(digest, tags)
			for _, tag := range tags {
				manual += f.TagBoost[tag]
			}
			if manual != 0 {
				s.Personal = max(0, min(100, s.Personal+max(-15, min(15, manual))))
			}
		}
	}
	if !p.weighted() {
		s.Total = preference
		if taste6Available(marks) {
			s.Total = aiMix(marks, preference)
		}
	} else {
		s.mix(p.Weights)
	}
	if r, ok := personalRating(digest); ok {
		s.Rated = true
		s.Total, s.Personal = r.Score, r.Score
	}
	return s
}
func (p taste6Prefs) weighted() bool {
	return p.Current != nil || p.Configured || p.Weights != taste6Defaults
}
func (s *taste6Scores) mix(weights [5]int) {
	if !s.HasPortrait {
		weights[1] = 0
	}
	sum, den := 0, 0
	for i, v := range [5]int{s.Personal, s.Portrait, s.Quality, s.Technical, s.Fit} {
		sum += v * weights[i]
		den += weights[i]
	}
	s.Total = (sum + den/2) / max(1, den)
}
func (s *taste6Scores) reweight() {
	if p := taste6Options(tasteCurrent()); !s.Rated && p.weighted() {
		s.mix(p.Weights)
	}
}
func (s taste6Scores) rank(mode, path, day string, plays int) int {
	interest := s.Personal
	// If the user set independent weights, do not count the personal
	// component a second time in the legacy recommendation formula.
	if (mode == "like" || mode == "daily") && taste6Options(tasteCurrent()).weighted() {
		interest = s.Total
	}
	return aiRank(mode, path, day, s.Total, interest, plays)
}
func taste6CurrentVersion() int {
	if p := taste6Options(tasteCurrent()); p.Current != nil {
		return p.Current.Version
	}
	return 0
}
func taste6Date() string { return time.Now().Format(time.DateOnly) }
func taste6Reason(s taste6Scores) string {
	if !s.Trained {
		return s.Reason
	}
	return strings.TrimSpace(fmt.Sprintf("预测 %d · 置信 %d/100 · %s", s.Predicted, s.Confidence, s.Reason))
}
