package desktop

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

func openTastePairs85() error   { return openTaste() }
func openPhotoCompare85() error { return openPhotoStudio("", psCritique85) }

func init() {
	english["审美对练"] = "Taste pairs"
	english["双图点评"] = "Photo critique"
}

// Keep the image-only assessment independent from personalization. Both
// are optional, and neither reads the manual rating as the output.
func photoScore85(r *catalogRow) (quality, preference int) {
	if r == nil || r.Broken || r.AI == nil || r.AI.Version != aiVersion {
		return -1, -1
	}
	m := r.AI
	quality = (m.Technical*4 + m.Aesthetic*2 + m.Color + m.Composition*2 + m.Clean + 5) / 10
	preference = -1
	model := activeTaste.Load()
	if model == nil {
		return
	}
	p := taste6Options(model.file)
	if p.Current != nil {
		preference, _, _ = p.Current.predict(*m, r.AutoTags)
	}
	// Embedding models need not be available. The learned axis table
	// aggregates tagged pairs, ratings and explicit tag adjustments.
	sum, count := 0, 0
	for _, tag := range r.AutoTags {
		if w := taste4Weight(model, tag); w != 0 {
			sum += taste4Signal(w)
			count++
		}
	}
	if count > 0 {
		if preference < 0 {
			preference = 50 + sum/count
		} else {
			preference = max(0, preference+sum/count/4)
		}
	}
	if vote, ok := model.pairEvidence[r.Digest]; ok {
		if preference < 0 {
			preference = 50
		}
		preference = max(0, preference+max(-12, min(12, vote*4)))
	}
	return quality, min(100, max(-1, preference))
}

// A stable lookup keeps score filtering O(number of tags), independent of
// gallery size. The source votes remain in the normal per-profile store.
func pairEvidence85(f tasteFile) map[string]int {
	out := map[string]int{}
	for _, list := range [][]tasteAnswer{f.Answers, f.Portraits, f.Daily} {
		for _, v := range list {
			if v.Focus != focusOverall || v.Choice < tasteLeft || v.Choice >= tasteSkip {
				continue
			}
			left, right := tasteLevels(v.Choice)
			for i, d := range [2]string{v.Left, v.Right} {
				if d != "" && !f.Blocked[d] && !f.Removed[d] && !feedbackHeld(d) && !sensitivePending(d) {
					out[d] += [2]int{left, right}[i]
				}
			}
		}
	}
	return out
}

type pairReview85 struct {
	combo    uintptr
	reveal   bool
	at       int // one-based. Zero resumes normal training.
	snapshot *tasteModel
	mode     int
	summary  string
}

func pairChoice85(n int) string {
	switch n {
	case tasteLeft:
		return iqText("左图", "Left")
	case tasteRight:
		return iqText("右图", "Right")
	case tasteBoth:
		return iqText("都喜欢", "Both")
	case tasteNeither:
		return iqText("都不喜欢", "Neither")
	default:
		return iqText("跳过", "Skip")
	}
}
func (u *tasteUI) trainingHistory() {
	u.review.at = 0
	u.review.snapshot = activeTaste.Load()
	u.review.mode = selected(u.scope)
	u.review.summary = pairSummary85(u.review.snapshot)
	items := []string{iqText("继续训练 · 展开复核历史", "Train / review a past choice")}
	for i, a := range u.training().Answers {
		focus := "—"
		if a.Focus >= 0 && a.Focus < len(focusNames) {
			focus = tr(focusNames[a.Focus])
		}
		items = append(items, fmt.Sprintf("%02d   %s   ·   %s", i+1, focus, pairChoice85(a.Choice)))
	}
	setRawChoices(u.review.combo, items)
	user.NewProc("EnableWindow").Call(u.focus, 1)
}
func historyPair85(a tasteAnswer) (pair [2]tastePhoto, err error) {
	c := catalogLive.Load()
	if c == nil || privateMode() || !vaultGalleryAllowed() {
		return pair, errLocalOnly
	}
	c.mu.RLock()
	for _, key := range c.paths {
		r := c.rows[key]
		if r == nil || r.Broken || r.Path == "" || r.Thumb == "" || r.AI == nil || r.AI.Version != aiVersion {
			continue
		}
		if r.Digest != a.Left && r.Digest != a.Right {
			continue
		}
		if vaultHidden(r.Path) || sensitivePending(r.Digest) {
			continue
		}
		if skip := aiExcluded.Load(); skip != nil && (*skip)[key] {
			continue
		}
		i := 0
		if r.Digest == a.Right {
			i = 1
		}
		pair[i] = tastePhoto{r.Path, r.Thumb, r.Digest}
		if pair[0].path != "" && pair[1].path != "" {
			break
		}
	}
	c.mu.RUnlock()
	if pair[0].path == "" || pair[1].path == "" {
		return pair, errors.New(iqText("原图已离线或不可见。", "Photos offline or unavailable."))
	}
	return pair, validateTrainingFocus(pair, a.Focus)
}

func (u *tasteUI) showHistory() error {
	n := selected(u.review.combo)
	f := u.training()
	if n == 0 {
		u.advance()
		return nil
	}
	if n < 1 || n > len(f.Answers) || u.review.mode != selected(u.scope) || u.review.snapshot != activeTaste.Load() {
		u.advance()
		return errLocalOnly
	}
	a := f.Answers[n-1]
	pair, e := historyPair85(a)
	if e != nil {
		u.advance()
		return e
	}
	u.review.at = n
	u.pair = pair
	user.NewProc("EnableWindow").Call(u.focus, 0)
	setSelection(u.focus, a.Focus)
	u.notice = fmt.Sprintf(iqText("复核第 %d 组 · 原选「%s」 · 重新选择即可修正，跳过可取消这组反馈。", "Review %d · Was %s · Choose again to correct, or Skip to clear."), n, pairChoice85(a.Choice))
	for _, id := range []uintptr{trainA, trainB, trainViewA, trainViewB, trainBoth, trainNeither, trainSkip, trainCompare85} {
		user.NewProc("EnableWindow").Call(u.buttons[id], 1)
	}
	u.preview(pair[0].thumb, pair[1].thumb)
	return nil
}

func (v pairReview85) replace(pair [2]tastePhoto, choice int) error {
	if v.mode < 0 || v.mode > 2 || v.at <= 0 || v.snapshot == nil || activeTaste.Load() != v.snapshot || choice < tasteLeft || choice > tasteSkip || !vaultGalleryAllowed() {
		return errLocalOnly
	}
	f := v.snapshot.file
	list := []*[]tasteAnswer{&f.Answers, &f.Portraits, &f.Daily}[v.mode]
	i := v.at - 1
	if v.mode == 2 {
		if v.at > len(dailySlice(f)) {
			return errLocalOnly
		}
		i += len(f.Daily) - len(dailySlice(f))
	}
	if i >= len(*list) {
		return errLocalOnly
	}
	a := (*list)[i]
	if a.Left != pair[0].digest || a.Right != pair[1].digest {
		return errLocalOnly
	}
	if err := validateTrainingFocus(pair, a.Focus); err != nil {
		return err
	}
	if a.Choice == choice {
		return nil
	}
	*list = slices.Clone(*list)
	(*list)[i].Choice = choice
	// A corrected answer is no longer an untouched prediction test.
	if i < len(f.Predictions[v.mode]) {
		f.Predictions[v.mode] = slices.Clone(f.Predictions[v.mode])
		f.Predictions[v.mode][i] = 0
	}
	return tasteStore(f)
}

func (u *tasteUI) paintEvidence(dc uintptr) {
	if u.review.reveal {
		for i, p := range u.pair {
			if p.path == "" || !trainingEligible(p, u.axis()) {
				continue
			}
			row, ok := scoreRow(p.path)
			if !ok || p.digest != row.Digest {
				continue
			}
			q, pred := photoScore85(&row)
			me := -1
			if r, ok := personalRating(row.Digest); ok {
				me = r.Score
			}
			render := func(n int) string {
				if n < 0 {
					return "—"
				}
				return strconv.Itoa(n)
			}
			t := fmt.Sprintf(iqText("画质 %s     喜爱预测 %s     我评 %s", "Quality %s    Predicted %s    Mine %s"), render(q), render(pred), render(me))
			x := int32(24 + i*446)
			box(dc, rect{x + 16, 279, x + 410, 313}, studioNavy, studioNavy, 10)
			label(dc, rect{x + 18, 279, x + 408, 313}, t, smallFont, studioTeal, 1|0x8000)
		}
	}
	if u.review.snapshot == activeTaste.Load() {
		label(dc, rect{24, 601, 897, 638}, u.review.summary, smallFont, teal, 0x8000)
	}
}

func pairSummary85(m *tasteModel) string {
	note := iqText("对练会影响喜爱预测。画质与我评单独保留，— 表示证据不足。", "Pairs affect predictions. Quality and your ratings stay separate. — means insufficient data.")
	if m != nil && m.axes != nil {
		// Count distinct photos supporting each learned direction. Never
		// call a single observation a personal preference.
		var labels []string
		counts := map[string]int{}
		for _, x := range m.axes.examples {
			for _, t := range x.tags {
				if x.votes[taste4TagFocus(t)] != 0 {
					counts[t]++
				}
			}
		}
		for t, n := range counts {
			if n >= 2 && m.axes.weights[t] > 0 {
				labels = append(labels, t)
			}
		}
		slices.Sort(labels)
		slices.SortStableFunc(labels, func(a, b string) int { return m.axes.weights[b] - m.axes.weights[a] })
		for i, t := range labels[:min(4, len(labels))] {
			labels[i] = fmt.Sprintf(iqText("%s · %d 张", "%s · %d photos"), studioTag(t), counts[t])
		}
		if len(labels) > 0 {
			note = iqText("正向偏好与样本量    ", "Preference evidence    ") + strings.Join(labels[:min(4, len(labels))], "     /     ")
		}
	}
	return note
}

func compareTastePair85(pair [2]tastePhoto) error {
	if pair[0].path == "" {
		return errLocalOnly
	}
	if !trainingEligible(pair[0], focusOverall) || !trainingEligible(pair[1], focusOverall) || !studyAllowed(pair[1].path) {
		return errLocalOnly
	}
	if err := openPhotoStudio(pair[0].path, psCritique85); err != nil {
		return err
	}
	if u := photoStudio; u != nil && u.tab == psCritique85 && u.shot.path == pair[0].path {
		u.other = studyShot{path: pair[1].path}
		u.tick()
	}
	return nil
}
