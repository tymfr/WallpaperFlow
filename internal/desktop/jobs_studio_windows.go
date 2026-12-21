package desktop

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
)

// The seven raw AI parts retain their original meanings for old reports,
// approval, and re-scoring. These are the six photo scores plus a batch signal.
var studioCriteria = [7]string{"审美匹配", "构图", "清晰细节", "光影", "色彩", "桌面适配", "题材多样性"}
var studioWeights = [7]int{30, 20, 15, 10, 10, 10, 5}

const (
	pickShot = "疑似屏幕截图"
	pickSeam = "疑似拼接图"
)

type pickEvidence struct {
	Values, Weights       [7]int
	Topic, Risk           string
	Rank, Pool, Frequency int
	ScreenW, ScreenH      int
	Minimum               int
	Rated                 bool
}

func (p *pickEvidence) score() int {
	var sum, total int
	for i, w := range p.Weights {
		total += w
		sum += p.Values[i] * w
	}
	return (sum + total/2) / max(1, total)
}

// A strong, almost uninterrupted boundary across the interior is evidence
// of a possible collage. A single horizon alone is insufficient.
func pickCollage(img *image.RGBA) bool {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if min(w, h) < 40 {
		return false
	}
	line := func(vertical bool, n, length int) bool {
		stripes, last := 0, -10
		for x := n / 6; x < 5*n/6; x++ {
			matches := 0
			for y := 0; y < length; y++ {
				a, b := x, y
				d := 4
				if !vertical {
					a, b = y, x
					d = img.Stride
				}
				i := a*4 + b*img.Stride
				change := 0
				for k := 0; k < 3; k++ {
					v := int(img.Pix[i+k]) - int(img.Pix[i+k-d])
					change += max(v, -v)
				}
				if change >= 120 {
					matches++
				}
			}
			if matches*100 >= length*84 && x-last >= 4 {
				last = x
				stripes++
				if stripes >= 2 {
					return true
				}
			}
		}
		return false
	}
	return line(true, w, h) || line(false, h, w)
}

func (r *jobRecord) scoreStudio(s jobSpec) {
	p, q := r.AI, r.Quality.Parts
	m := p.Parts
	marks := aiMarks{Version: aiVersion, Aesthetic: m[0], Technical: m[1], Fit: m[2], Composition: m[3], Color: m[4], Clean: m[5], HasNima: p.HasNima}
	taste := taste6Score(r.Digest, p.Tags, marks, m[6])
	if state := adaptive.Load(); !taste.Rated && state != nil && !state.model.Paused {
		scores := state.scores[tasteCurrent().ProfileKey]
		if scores.Samples > 0 {
			boost := map[string]int{}
			scores.Adjust(boost)
			taste.Personal = max(0, min(100, taste.Personal+aiInterest(p.Tags, boost)-50))
		}
	}
	v := &pickEvidence{
		Weights: s.Quality.Weights, Minimum: s.Quality.Minimum, ScreenW: s.ScreenW, ScreenH: s.ScreenH, Rated: taste.Rated,
		Values: [7]int{taste.Personal, m[3], (2*q[1] + m[1] + 1) / 3, q[5], q[4], (q[0] + q[2]*2 + q[6] + 2) / 4, 50},
	}
	for _, tag := range p.Tags {
		switch tag {
		case "", "摄影", "横屏", "竖屏", "超宽屏", "截图", "水印", "文字", "多屏", "留白":
			continue
		}
		v.Topic = tag
		break
	}
	name := strings.ToLower(filepath.Base(r.Source.Path))
	switch {
	case slices.Contains(p.Tags, "截图") || strings.Contains(name, "截图") || strings.HasPrefix(name, "screenshot") || strings.HasPrefix(name, "screen shot"):
		v.Risk = pickShot
	case strings.Contains(r.Quality.Notes, pickSeam) || slices.Contains(p.Tags, "拼接图") || strings.HasPrefix(name, "collage") || strings.Contains(name, "拼接"):
		v.Risk = pickSeam
	case strings.Contains(r.Quality.Notes, "水印") || slices.Contains(p.Tags, "水印"):
		v.Risk = "边缘疑似水印或文字"
	case q[1] < 32:
		v.Risk = "细节不足，疑似虚焦"
	}
	p.Studio = v
	p.Score = v.score()
	if s.Selectivity >= 2 && v.Risk != "" {
		r.Reason, r.Error = resultReject, v.Risk
		return
	}
	r.rejectQuality(s)
}

type rankedCandidate struct {
	path, topic              string
	score, rarity, frequency int
	pixels                   int64
}

// Only the second pass knows how common each theme really is. Count each
// distinct image once, including any already copied on a previous run.
func (e *jobEngine) rankCandidates() ([]rankedCandidate, error) {
	var rows []rankedCandidate
	if e.spec.AI != pickStudio {
		err := e.data.query("SELECT path FROM reports WHERE job=? AND reason=? ORDER BY score DESC,path", func(path string) { rows = append(rows, rankedCandidate{path: path}) }, e.w.id, resultCandidate)
		return rows, err
	}
	freq := map[string]int{}
	seen := map[string]bool{}
	var invalid error
	err := e.data.query("SELECT record FROM reports WHERE job=? AND reason=?", func(line string) {
		if invalid != nil || e.ctx.Err() != nil {
			return
		}
		var r jobRecord
		if json.Unmarshal([]byte(line), &r) != nil || r.AI == nil || r.AI.Studio == nil || r.Digest == "" {
			invalid = errors.New("智能甄选缺少评分依据")
			return
		}
		v := r.AI.Studio
		if !seen[r.Digest] {
			seen[r.Digest] = true
			freq[v.Topic]++
		}
		base := 0
		for i, w := range e.spec.Quality.Weights[:6] {
			base += v.Values[i] * w
		}
		rows = append(rows, rankedCandidate{path: catKey(r.Source.Path), score: base, topic: v.Topic, pixels: int64(r.Width) * int64(r.Height)})
	}, e.w.id, resultCandidate)
	if err = errors.Join(err, invalid, e.ctx.Err()); err != nil {
		return nil, err
	}
	total := 0
	for _, w := range e.spec.Quality.Weights {
		total += w
	}
	for i := range rows {
		r := &rows[i]
		r.frequency = freq[r.topic]
		r.rarity = 50
		if r.topic != "" && len(seen) > 1 {
			r.rarity = 100 * (len(seen) - r.frequency) / (len(seen) - 1)
		}
		r.score = (r.score + r.rarity*e.spec.Quality.Weights[6] + total/2) / max(1, total)
	}
	slices.SortFunc(rows, func(a, b rankedCandidate) int {
		if a.score != b.score {
			return cmp.Compare(b.score, a.score)
		}
		if a.pixels != b.pixels {
			return cmp.Compare(b.pixels, a.pixels)
		}
		return cmp.Compare(a.path, b.path)
	})
	return rows, nil
}

func (p pickEvidence) explain(score int, model string) []string {
	line := fmt.Sprintf(tr("智能甄选 4.0  ·  %d 分  ·  门槛 %d"), score, p.Minimum)
	if p.ScreenW > 0 {
		line += fmt.Sprintf("  ·  %d × %d", p.ScreenW, p.ScreenH)
	}
	if p.Rank > 0 {
		line += fmt.Sprintf(tr("  ·  去重前排名 %d / %d"), p.Rank, p.Pool)
	}
	lines := []string{line}
	if p.Risk != "" {
		lines = append(lines, tr(p.Risk))
	}
	parts := []string{}
	for i, v := range p.Values {
		name := tr(studioCriteria[i])
		if i == 0 && p.Rated {
			name = tr("我的评分")
		}
		parts = append(parts, fmt.Sprintf("%s %d × %d", name, v, p.Weights[i]))
		if i == 3 || i == 6 {
			lines = append(lines, strings.Join(parts, "    "))
			parts = nil
		}
	}
	lines = append(lines, tr("各项分数乘权重后取加权平均")+"  ·  "+model)
	if p.Topic != "" && p.Rank > 0 {
		lines = append(lines, fmt.Sprintf(tr("同题材「%s」共 %d 张不同图片，题材越少见，多样性分越高。"), tr(p.Topic), p.Frequency))
	} else {
		lines = append(lines, tr("未参与题材统计时，多样性按 50 分计算。"))
	}
	return lines
}

func studioPreset() {
	switchPickMode(true)
	setSelection(jobView.kind, 0)
	setSelection(jobView.mode, 0)
	setSelection(jobView.level, 2)
	setText(jobView.cutoff, "60")
	setText(jobView.maxPicks, "100")
	setTick(jobView.best, true)
	setTick(jobView.series, true)
	setText(jobView.seriesN, "1")
	setTick(jobView.review, false)
	setTick(jobView.virtual, true)
}

// Store the resolution in the job, not a mutable monitor index. Saved rules
// can still target the original display if a laptop has been undocked.
func showPickTargets(s jobSpec) {
	jobView.targets = []renderSize{{}}
	names := []string{tr("任意屏幕")}
	target := renderSize{s.ScreenW, s.ScreenH}
	for i, m := range displays.screens {
		r := m.bounds
		d := renderSize{int(r.Right - r.Left), int(r.Bottom - r.Top)}
		if !d.valid() {
			continue
		}
		jobView.targets = append(jobView.targets, d)
		names = append(names, fmt.Sprintf(tr("显示器 %d")+"  ·  %d × %d", i+1, d.w, d.h))
	}
	i := slices.Index(jobView.targets, target)
	if i < 0 && target.valid() {
		i = len(jobView.targets)
		jobView.targets = append(jobView.targets, target)
		names = append(names, fmt.Sprintf(tr("已保存")+"  ·  %d × %d", target.w, target.h))
	}
	setRawChoices(jobView.target, names)
	setSelection(jobView.target, max(0, i))
}

func init() {
	for zh, en := range map[string]string{
		"智能甄选 4.0": "Smart picks 4.0", "适配屏幕": "Target", "任意屏幕": "Any display", "请重新选择目标屏幕。": "Choose a display again.", "已保存": "Saved",
		"仅建相册不复制。关闭后可选先复核，或直接复制到甄选目录。": "Album only skips copying. Otherwise review first or copy directly.",
		"六维评分 + 题材多样性": "6 scores + diversity", "审美匹配": "Taste", "清晰细节": "Detail", "光影": "Light", "桌面适配": "Display", "题材多样性": "Diversity",
		pickShot: "Possible screenshot", pickSeam: "Possible collage", "智能甄选缺少评分依据": "Incomplete scoring data",
		"智能甄选 4.0  ·  %d 分  ·  门槛 %d": "Smart picks 4.0  ·  %d points  ·  Minimum %d", "  ·  去重前排名 %d / %d": "  ·  Rank before grouping %d / %d",
		"各项分数乘权重后取加权平均": "Weighted average of scores", "同题材「%s」共 %d 张不同图片，题材越少见，多样性分越高。": "%s · %d distinct photos share this theme. Uncommon themes earn a higher diversity score.",
		"未参与题材统计时，多样性按 50 分计算。": "Diversity defaults to 50 without a theme comparison.",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}
