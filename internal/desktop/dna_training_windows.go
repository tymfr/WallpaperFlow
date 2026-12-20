package desktop

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

func dailySlice(f tasteFile) []tasteAnswer {
	if f.Day != time.Now().Format("2006-01-02") {
		return nil
	}
	return f.Daily[max(0, min(len(f.Daily), f.DailyStart)):]
}

type preferenceEstimate struct {
	score int
	tags  []string
}

func estimatePhoto(p tastePhoto, weights map[string]int) preferenceEstimate {
	c := catalogLive.Load()
	if c == nil {
		return preferenceEstimate{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(p.path)]
	if r == nil || r.Digest != p.digest || r.AI == nil {
		return preferenceEstimate{}
	}
	interest := tasteInterest(tasteFor(r.AutoTags), nil, p.digest, aiInterest(r.AutoTags, weights))
	return preferenceEstimate{dnaMatch(p.digest, r.AutoTags, interest), slices.Clone(r.AutoTags)}
}

// Prefer unfamiliar choices that have similar subject matter and a small
// margin. Never count ties or skip/both/neither votes as correct answers.
func activeCompare(pair [2]tastePhoto, photos []tastePhoto, f tasteFile) [2]tastePhoto {
	return activeCompareFocus(pair, photos, f, 0)
}
func trainingEligible(p tastePhoto, focus int) bool {
	if p.digest == "" || skipRecommendation(p.digest) || feedbackInvalidSample(p.digest) || sensitivePending(p.digest) || vaultHidden(p.path) {
		return false
	}
	if !meshEligible(p.digest, focus) {
		return false
	}
	if p.path == "" {
		return !tagFocus(focus)
	}
	c := catalogLive.Load()
	if c == nil {
		return false
	}
	key := catKey(p.path)
	if skip := aiExcluded.Load(); skip != nil && (*skip)[key] {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[key]
	return r != nil && !r.Broken && r.Digest == p.digest && r.AI != nil && r.AI.Version == aiVersion && (!tagFocus(focus) || taste4Has(r.AutoTags, focus))
}
func trainingCaption(p tastePhoto, focus int) string {
	tags := estimatePhoto(p, nil).tags
	tags = slices.DeleteFunc(tags, func(t string) bool { return taste4TagFocus(t) != focus })
	slices.Sort(tags)
	return strings.Join(tags, "  ·  ")
}
func trainingDistinct(pair [2]tastePhoto, focus int) bool {
	if detailFocus(focus) {
		dna.RLock()
		defer dna.RUnlock()
		axis := focusAxis(focus)
		return dna.cache.Details[pair[0].digest][axis] != dna.cache.Details[pair[1].digest][axis]
	}
	return !tagFocus(focus) || trainingCaption(pair[0], focus) != trainingCaption(pair[1], focus)
}

func validateTrainingFocus(pair [2]tastePhoto, focus int) error {
	if privateMode() || vaultLocked() || focus < 0 || focus >= focusCount {
		return fmt.Errorf("当前不可训练或维度无效")
	}
	if !trainingEligible(pair[0], focus) || !trainingEligible(pair[1], focus) || !trainingDistinct(pair, focus) {
		return fmt.Errorf("图片不可用或缺少该项特征，请更换候选。")
	}
	return nil
}

type trainingOption struct {
	photo    tastePhoto
	estimate preferenceEstimate
	shape    [4]uint8
	used     int
}

func comparePriority(a, b trainingOption, focus int) int {
	common := 0
	for _, tag := range a.estimate.tags {
		if slices.Contains(b.estimate.tags, tag) {
			common++
		}
	}
	// Reward ambiguous predictions and similar contexts, but require
	// differentiation on the axis being corrected.
	distance := 0.
	if detailFocus(focus) {
		for j, x := range a.shape {
			distance += math.Abs(float64(x)-float64(b.shape[j])) / meshScale[focusAxis(focus)][j]
		}
	} else if tagFocus(focus) {
		for _, tag := range a.estimate.tags {
			if taste4TagFocus(tag) == focus && !slices.Contains(b.estimate.tags, tag) {
				distance += 3
			}
		}
		for _, tag := range b.estimate.tags {
			if taste4TagFocus(tag) == focus && !slices.Contains(a.estimate.tags, tag) {
				distance += 3
			}
		}
	}
	if focus != focusOverall && distance == 0 {
		return math.MinInt
	}
	left, right := a.estimate.score, b.estimate.score
	margin := int(math.Abs(float64(left - right)))
	uncertainty := 100 - int(math.Abs(float64(left-50))+math.Abs(float64(right-50)))
	return uncertainty - 3*margin + min(6, common)*3 + int(min(6., distance)*5) - (a.used+b.used)*500
}
func activeCompareFocus(pair [2]tastePhoto, photos []tastePhoto, f tasteFile, focus int) [2]tastePhoto {
	if pair[0].digest == "" {
		return pair
	}
	profile := aiProfile()
	used := map[string]int{}
	for _, v := range f.Answers {
		used[v.Left]++
		used[v.Right]++
	}
	var options []trainingOption
	var result [2]tastePhoto
	best := math.MinInt
	// A fixed reservoir caps comparisons at 3,160. Score each candidate
	// only once, with no image decoding or model inference on the UI thread.
	for _, p := range photos[:min(80, len(photos))] {
		if !trainingEligible(p, focus) {
			continue
		}
		a := trainingOption{photo: p, estimate: estimatePhoto(p, profile), used: used[p.digest]}
		if _, rated := personalRating(p.digest); rated {
			a.used += 2
		}
		if focus != 0 {
			a.estimate.score = taste4AxisScore(p.digest, a.estimate.tags, focus)
		}
		if detailFocus(focus) {
			dna.RLock()
			a.shape = dna.cache.Details[p.digest][focusAxis(focus)]
			dna.RUnlock()
		}
		for _, b := range options {
			if b.photo.digest == p.digest {
				continue
			}
			if score := comparePriority(a, b, focus); score > best {
				best = score
				result = [2]tastePhoto{b.photo, p}
			}
		}
		options = append(options, a)
	}
	return result
}
func recordPrediction(f *tasteFile, mode int, pair [2]tastePhoto, choice, n, focus int) {
	prior := aiProfile()
	a, b := estimatePhoto(pair[0], prior), estimatePhoto(pair[1], prior)
	if focus != focusOverall {
		a.score = taste4AxisScore(pair[0].digest, a.tags, focus)
		b.score = taste4AxisScore(pair[1].digest, b.tags, focus)
	}
	v := 0
	if len(a.tags) > 0 && len(b.tags) > 0 && a.score != b.score && (choice == tasteLeft || choice == tasteRight) {
		v = -1
		if (choice == tasteLeft) == (a.score > b.score) {
			v = 1
		}
	}
	pred := make([]int, n+1)
	copy(pred, f.Predictions[mode])
	pred[n] = v
	f.Predictions[mode] = pred
}
func dailyChoose(pair [2]tastePhoto, choice int) error {
	return dailyChooseFocus(pair, choice, focusOverall)
}
func dailyChooseFocus(pair [2]tastePhoto, choice, focus int) error {
	if err := validateTrainingFocus(pair, focus); err != nil {
		return err
	}
	f := tasteCurrent()
	if len(dailySlice(f)) >= 5 || choice < tasteLeft || choice > tasteSkip || pair[0].digest == "" || pair[1].digest == "" || pair[0].digest == pair[1].digest {
		return fmt.Errorf("今日训练已结束或图片不可用")
	}
	today := time.Now().Format("2006-01-02")
	if f.Day != today {
		f.Day = today
		if n := len(f.Daily) - 35; n > 0 {
			f.Daily = slices.Clone(f.Daily[n:])
			if n <= len(f.Predictions[2]) {
				f.Predictions[2] = slices.Clone(f.Predictions[2][n:])
			}
		}
		f.DailyStart = len(f.Daily)
	}
	recordPrediction(&f, 2, pair, choice, len(f.Daily), focus)
	f.Daily = append(slices.Clone(f.Daily), tasteAnswer{Left: pair[0].digest, Right: pair[1].digest, Choice: choice, Focus: focus})
	return tasteStore(f)
}
func agreement(pred []int) string {
	var votes []int
	for _, p := range pred {
		if p == 1 || p == -1 {
			votes = append(votes, p)
		}
	}
	if len(votes) == 0 {
		return "等待有效对比"
	}
	pct := func(v []int) int {
		n := 0
		for _, x := range v {
			if x == 1 {
				n++
			}
		}
		return (100*n + len(v)/2) / len(v)
	}
	n := len(votes)
	if n >= 10 {
		return fmt.Sprintf("最近 5 次 %d%%  ·  较前 5 次 %+d%%", pct(votes[n-5:]), pct(votes[n-5:])-pct(votes[n-10:n-5]))
	}
	return fmt.Sprintf("一致率 %d%%  ·  有效 %d 次", pct(votes), n)
}
func undoLearning(mode int) error {
	f := tasteCurrent()
	if mode < 3 {
		pairs := []*[]tasteAnswer{&f.Answers, &f.Portraits, &f.Daily}[mode]
		if len(*pairs) == 0 || mode == 2 && len(dailySlice(f)) == 0 {
			return fmt.Errorf("没有可撤销的对比")
		}
		*pairs = slices.Clone((*pairs)[:len(*pairs)-1])
		pred := f.Predictions[mode]
		if len(pred) > 0 {
			f.Predictions[mode] = slices.Clone(pred[:len(pred)-1])
		}
	} else if mode == 3 && len(f.Ratings) > 0 {
		f.Ratings = slices.Clone(f.Ratings[:len(f.Ratings)-1])
	} else if mode == 4 && len(f.Feedback) > 0 {
		f.Feedback = slices.Clone(f.Feedback[:len(f.Feedback)-1])
	} else {
		return fmt.Errorf("没有可撤销的记录")
	}
	return tasteStore(f)
}
