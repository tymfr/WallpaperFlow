package desktop

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	feedbackNever       = 3
	feedbackPerson      = 4
	feedbackComposition = 5
)

var feedbackChoices = []struct {
	name  string
	level int
}{
	{"非常喜欢", 2}, {"喜欢", 1}, {"一般", 0}, {"不喜欢", -2}, {"永远不要推荐", feedbackNever},
	{"喜欢人物，不喜欢这张照片", feedbackPerson},
	{"喜欢构图，不喜欢人物风格", feedbackComposition},
}

type preferenceDay struct {
	Graded, At80, At90, Below60, LowAgain, SimilarAgain                       int
	Paired, ModelHits, BaseHits                                               int
	Day                                                                       string
	Correct, Decisive, Reviewed, Liked, Repeated, Reappeared, Recommendations int
}
type preferenceAudit struct {
	Days []preferenceDay `json:",omitempty"`
	Low  []auditLow      `json:",omitempty"`
}

type auditLow struct{ Day, Digest string }

func (d *preferenceDay) addGrades(other preferenceDay) {
	d.Graded += other.Graded
	d.At80 += other.At80
	d.At90 += other.At90
	d.Below60 += other.Below60
	d.LowAgain += other.LowAgain
	d.SimilarAgain += other.SimilarAgain
}

func copyFlag(m map[string]bool, d string, on bool) map[string]bool {
	m = maps.Clone(m)
	if on {
		if m == nil {
			m = map[string]bool{}
		}
		m[d] = true
	} else {
		delete(m, d)
	}
	return m
}
func feedbackBlocked(d string) bool { return tasteCurrent().Blocked[d] }

var auditHold atomic.Pointer[map[string]bool]

func feedbackHeld(d string) bool { m := auditHold.Load(); return m != nil && (*m)[d] }
func feedbackInvalidSample(d string) bool {
	f := tasteCurrent()
	return f.Removed[d] || f.Blocked[d] || feedbackHeld(d)
}
func feedbackTerms(votes []tasteVote) map[string]int {
	m := map[string]int{}
	for _, v := range votes {
		if v.Aspect == feedbackPerson || v.Aspect == feedbackComposition {
			for _, t := range v.Features {
				i, ok := dnaTerms()[t]
				if !ok {
					continue
				}
				switch {
				case i <= 2:
					if v.Aspect == feedbackPerson {
						m[t] += 4
					} else {
						m[t] -= 4
					}
				case i == 3:
					if v.Aspect == feedbackComposition {
						m[t] += 5
					}
				}
			}
		}
	}
	return m
}
func feedbackAdjustment(d string, tags []string) (delta int, blocked bool) {
	m := activeTaste.Load()
	if m == nil {
		return
	}
	if m.file.Blocked[d] {
		return -100, true
	}
	if len(m.file.Feedback) == 0 {
		return
	}
	for _, t := range tags {
		delta += m.splits[t]
	}
	delta = max(-12, min(12, delta))
	if m.splitImages[d] {
		return -8, false
	}
	return
}

// Keep labels for targeted feedback separate from whole-image CLIP and
// geometric preferences. Never train against a withheld example.
func recordFeedback(path string, level int) error {
	if level <= 2 {
		return tasteFeedback(path, level)
	}
	if privateMode() || level > feedbackComposition || vaultHidden(path) {
		return errors.New("图片暂不可用")
	}
	c := catalogLive.Load()
	if c == nil {
		return errors.New("图库未启动")
	}
	c.mu.RLock()
	r := c.rows[catKey(path)]
	if r == nil || r.Broken || r.Digest == "" || sensitivePending(r.Digest) || feedbackHeld(r.Digest) {
		c.mu.RUnlock()
		return errors.New("图片不可用或已留作盲测")
	}
	d, tags := r.Digest, slices.Clone(r.AutoTags)
	c.mu.RUnlock()
	if level != feedbackNever && !portraitTag(tags) {
		return errors.New("请先分析或标注人像标签")
	}
	f := tasteCurrent()
	f.Blocked = copyFlag(f.Blocked, d, level == feedbackNever)
	f.Feedback = slices.DeleteFunc(slices.Clone(f.Feedback), func(v tasteVote) bool { return v.Digest == d })
	if level != feedbackNever {
		f.Feedback = append(f.Feedback, tasteVote{Digest: d, Portrait: true, Aspect: level, Features: tags})
		if len(f.Feedback) > 96 {
			f.Feedback = f.Feedback[1:]
		}
	}
	if err := tasteStore(f); err != nil {
		return err
	}
	c.revision.Add(1)
	if level == feedbackNever {
		portraitInvalidate()
	}
	return nil
}
func feedbackExplain(r *catalogRow) string {
	if _, rated := personalRating(r.Digest); rated {
		return "采用你的个人评分"
	}
	if delta, _ := feedbackAdjustment(r.Digest, r.AutoTags); delta > 0 {
		return "符合分项反馈"
	} else if delta < 0 {
		return "已减少此类推荐"
	}
	if slices.Contains(r.AutoTags, "头部贴边，请核对原图") {
		return "头部贴边，请核对原图"
	}
	m := tasteFor(r.AutoTags)
	if m != nil {
		for _, tag := range r.AutoTags {
			if m.tags[tag] > 0 && strings.TrimSpace(tag) != "" {
				return "偏好标签 · " + tag
			}
		}
	}
	return ""
}
func auditSummary(f tasteFile, now time.Time) preferenceDay {
	first := now.AddDate(0, 0, -29).Format("2006-01-02")
	last := now.Format("2006-01-02")
	var total preferenceDay
	for _, d := range f.Audit.Days {
		if d.Day >= first && d.Day <= last {
			total.addGrades(d)
			total.Correct += d.Correct
			total.Paired += d.Paired
			total.ModelHits += d.ModelHits
			total.BaseHits += d.BaseHits
			total.Decisive += d.Decisive
			total.Reviewed += d.Reviewed
			total.Liked += d.Liked
			total.Reappeared += d.Reappeared
			total.Repeated += d.Repeated
			total.Recommendations += d.Recommendations
		}
	}
	return total
}

func feedbackMenu(owner uintptr) (int, bool) {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return 0, false
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	for i, item := range feedbackChoices {
		menuItem(menu, uintptr(i+1), item.name, 0)
	}
	pt, ok := cursorPoint()
	if !ok {
		return 0, false
	}
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pt.X), uintptr(pt.Y), 0, owner, 0)
	if id < 1 || int(id) > len(feedbackChoices) {
		return 0, false
	}
	return feedbackChoices[id-1].level, true
}
