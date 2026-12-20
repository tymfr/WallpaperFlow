package main

import (
	"fmt"
	"math"
	"slices"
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
func activeCompareFocus(pair [2]tastePhoto, photos []tastePhoto, f tasteFile, focus int) [2]tastePhoto {
	if pair[0].digest == "" {
		return pair
	}
	profile := aiProfile()
	a := estimatePhoto(pair[0], profile)
	if len(a.tags) == 0 {
		return pair
	}
	used := map[string]int{}
	for _, v := range f.Answers {
		used[v.Left]++
		used[v.Right]++
	}
	best := math.MinInt
	for _, p := range photos {
		if p.digest == pair[0].digest {
			continue
		}
		b := estimatePhoto(p, profile)
		if len(b.tags) == 0 {
			continue
		}
		common := 0
		for _, tag := range a.tags {
			if slices.Contains(b.tags, tag) {
				common++
			}
		}
		score := min(6, common)*9 - int(math.Abs(float64(a.score-b.score))) - used[p.digest]*160
		if detailFocus(focus) {
			dna.RLock()
			left, right := dna.cache.Details[pair[0].digest], dna.cache.Details[p.digest]
			dna.RUnlock()
			distance := 0.
			for j, x := range left[focusAxis(focus)] {
				distance += math.Abs(float64(x)-float64(right[focusAxis(focus)][j])) / meshScale[focusAxis(focus)][j]
			}
			score += int(min(6., distance) * 10)
		}
		if score > best {
			pair[1] = p
			best = score
		}
	}
	return pair
}
func recordPrediction(f *tasteFile, mode int, pair [2]tastePhoto, choice, n, focus int) {
	prior := aiProfile()
	a, b := estimatePhoto(pair[0], prior), estimatePhoto(pair[1], prior)
	if detailFocus(focus) {
		a.score = meshAxisScore(pair[0].digest, focus)
		b.score = meshAxisScore(pair[1].digest, focus)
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
	recordPrediction(&f, 2, pair, choice, len(f.Daily), 0)
	f.Daily = append(slices.Clone(f.Daily), tasteAnswer{Left: pair[0].digest, Right: pair[1].digest, Choice: choice})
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
