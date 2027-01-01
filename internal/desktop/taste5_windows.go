package desktop

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"strings"
)

const taste5Default = "默认审美"
const taste5LocalOnly = focusCount

// Only the active profile has a directory. The other entries contain no
// further profiles. Retain the legacy top-level fields for in-place upgrades.
func taste5Name() string {
	if name := tasteCurrent().Profile; name != "" {
		return name
	}
	return taste5Default
}
func taste5Names() []string {
	f := tasteCurrent()
	out := []string{taste5Name()}
	for name := range f.Profiles {
		out = append(out, name)
	}
	slices.Sort(out[1:])
	return out
}
func taste5Valid(f tasteFile) bool {
	if len(f.Profiles) > 7 {
		return false
	}
	for name, p := range f.Profiles {
		if name == "" || name == f.Profile || len(p.Profiles) > 0 || p.Profile != name {
			return false
		}
	}
	return true
}
func taste5Change(name string, create bool) error {
	if catViewer.window != 0 && catViewer.rating.changed() {
		return errors.New("请先保存或撤销全屏中的评分，再切换审美档案")
	}
	name = strings.TrimSpace(name)
	f := tasteCurrent()
	target, ok := f.Profiles[name]
	if privateMode() || vaultLocked() || name == "" || len([]rune(name)) > 18 || strings.ContainsAny(name, "\r\n\t") || create == ok || name == taste5Name() {
		return errors.New("请选择其他档案，或填写不重复的名称（最多 18 字）")
	}
	if create {
		if len(f.Profiles) >= 7 {
			return errors.New("最多保留 8 套审美档案")
		}
		target = tasteFile{Profile: name, ProfileKey: fmt.Sprintf("%016x", rand.Uint64())}
	}
	closeTasteLab()
	closeTaste6()
	closeReport()
	closeDNA()
	if h := tasteWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
	profiles := maps.Clone(f.Profiles)
	if profiles == nil {
		profiles = map[string]tasteFile{}
	}
	delete(profiles, name)
	f.Profile = taste5Name()
	f.Profiles = nil
	profiles[f.Profile] = f
	target.Profiles = profiles
	if err := tasteStoreProfile(target, false); err != nil {
		return err
	}
	pInvalidate20()
	taste5Refresh()
	taste5ResetViewer()
	return nil
}
func taste5Delete(name string) error {
	f := tasteCurrent()
	p, ok := f.Profiles[name]
	if !ok || privateMode() || vaultLocked() || p.ProfileKey == "" {
		return errors.New("只能删除非当前的自建档案")
	}
	f.Profiles = maps.Clone(f.Profiles)
	delete(f.Profiles, name)
	if err := tasteStoreProfile(f, false); err != nil {
		return err
	}
	aiService.Lock()
	defer aiService.Unlock()
	if v := adaptive.Load(); v != nil {
		if err := adaptiveSave(v.model.Remove(p.ProfileKey, true)); err != nil {
			return err
		}
	}
	prefix := taste5Prefix(p)
	maps.DeleteFunc(aiService.conf.Affinity, func(k string, _ int) bool { return strings.HasPrefix(k, prefix) })
	return aiWriteLocked()
}
func taste5Prefix(f tasteFile) string {
	if f.ProfileKey == "" {
		return ""
	}
	return "\x00" + f.ProfileKey + "\x00"
}
func taste5ResetViewer() {
	if catViewer.window != 0 && catViewer.rating.path != "" && catViewer.sequence.review == nil {
		catViewer.sequence.studio = nil
		v := &catViewer.rating
		v.source, v.ready = ratingSource(v.path)
		v.value = v.source.Score
		v.notice = ""
		v.redraw(catViewer.window)
	}
}
func taste5ClearDisplays() {
	closeTaste()
	if studio != nil {
		studio.setTab(adTaste)
	}
	taste5ResetViewer()
	taste5Invalidate()
}
func taste5Invalidate() {
	if c := catalogLive.Load(); c != nil {
		c.revision.Add(1)
	}
	known = nil
	catalogVersion = 0
	if prefs.Recommend || aiPlayingMode() != "" {
		for _, p := range allLists() {
			p.clearPending()
			p.queue = nil
			p.seed = nil
		}
	}
	portraitInvalidate()
}
func taste5Refresh() {
	taste5Invalidate()
	aiService.Lock()
	aiService.conf.Revision++
	aiService.dirty = true
	aiService.Unlock()
	if studio != nil {
		switch {
		case studio.tab == adTaste:
			studio.setTab(adTaste)
		case studio.mode != "" && !studio.editing:
			studio.startQuery(studio.mode, studio.param, false)
		case studio.mode != "":
			studio.ratingChanged("")
		}
	}
	if mainWindow != 0 {
		refreshPanel()
	}
}

// A reason is optional. With one, a low rating still vetoes this digest,
// but only the chosen dimension gets negative evidence for other photos.
func taste5Reason(img labImage, focus int) error {
	if privateMode() || vaultLocked() || feedbackInvalidSample(img.digest) || focus < 0 || focus > taste5LocalOnly {
		return errors.New("当前图片不可反馈")
	}
	item, ok := labLookup(img.path, img.digest)
	if !ok {
		return errors.New("图片已变化，请重新打开")
	}
	if detailFocus(focus) && !meshEligible(img.digest, focus) || tagFocus(focus) && !taste4Has(item.tags, focus) {
		return errors.New("没有该维度的可用特征")
	}
	f := tasteCurrent()
	f.Reasons = maps.Clone(f.Reasons)
	if focus == 0 {
		delete(f.Reasons, img.digest)
	} else {
		if f.Reasons == nil {
			f.Reasons = map[string]int{}
		}
		f.Reasons[img.digest] = focus
	}
	if e := tasteStore(f); e != nil {
		return e
	}
	taste5Refresh()
	return nil
}
func taste5Focused(f tasteFile, r photoRating) bool {
	return f.Reasons[r.Digest] != 0 && (r.Score < 60 || r.Score < r.Original)
}
func taste5MeshFile(f tasteFile) tasteFile {
	if len(f.Reasons) == 0 {
		return f
	}
	f.Ratings = slices.DeleteFunc(slices.Clone(f.Ratings), func(r photoRating) bool { return taste5Focused(f, r) })
	f.Answers = slices.Clone(f.Answers)
	for d, i := range f.Reasons {
		if detailFocus(i) {
			f.Answers = append(f.Answers, tasteAnswer{Left: d, Choice: tasteNeither, Focus: i})
		}
	}
	return f
}

// Keep long-term tag evidence intact. Recent corrections are derived from
// the ordered rating log; editing or forgetting a rating undoes its effect.
// Require several observations before applying drift, then cap its influence.
type taste5Memory struct {
	shift                map[string]int
	samples, corrections int
	anchors              []taste5Anchor
}
type taste5Anchor struct {
	feature *taste4Feature
	weight  int
}

func taste5Learn(m *tasteModel) {
	f := m.file
	var memory taste5Memory
	recent := map[string]int{}
	counts := map[string]int{}
	for i := len(f.Ratings) - 1; i >= 0; i-- {
		r := f.Ratings[i]
		if f.Removed[r.Digest] || f.Blocked[r.Digest] || feedbackHeld(r.Digest) || sensitivePending(r.Digest) || taste5Focused(f, r) {
			continue
		}
		if feature := m.features[r.Digest]; feature != nil && len(memory.anchors) < 12 && max(m.votes[r.Digest], -m.votes[r.Digest]) >= 2 {
			memory.anchors = append(memory.anchors, taste5Anchor{feature, m.votes[r.Digest]})
		}
		if m.axes == nil || f.Stable || memory.samples >= 24 {
			continue
		}
		x := m.axes.examples[r.Digest]
		if len(x.tags) == 0 {
			continue
		}
		memory.samples++
		err := r.Score - r.Original
		signal := taste4Vote(r)
		if err >= 15 || err <= -15 {
			memory.corrections++
			signal += max(-3, min(3, err/10))
		}
		for _, tag := range x.tags {
			recent[tag] += signal
			counts[tag]++
		}
	}
	if m.axes != nil {
		memory.shift = map[string]int{}
		for t, w := range recent {
			if counts[t] < 2 {
				continue
			}
			base := m.axes.weights[t]
			if base*w < 0 {
				w *= 2
			}
			if n := max(-5, min(5, w/(counts[t]+1))); n != 0 {
				memory.shift[t] = n
			}
		}
	}
	m.memory = memory
}
func taste5Recent(tags []string) int {
	m := activeTaste.Load()
	if m == nil || len(m.memory.shift) == 0 {
		return 0
	}
	n := 0
	for _, t := range tags {
		n += m.memory.shift[t]
	}
	return max(-7, min(7, n))
}

// A bounded local-neighbour correction can recover preferences for several
// different styles that a single mean embedding cannot represent.
func taste5Local(m *tasteModel, v [512]int8) int {
	if m == nil {
		return 0
	}
	pos, neg := 0., 0.
	for _, a := range m.memory.anchors {
		sim := aiCos(v[:], a.feature.vector[:])
		if sim <= .55 {
			continue
		}
		s := (sim - .55) * 4 * float64(a.weight)
		pos = max(pos, s)
		neg = min(neg, s)
	}
	return int(math.Round(pos + neg))
}

func taste5DNA(cfg dnaConfig) dnaConfig {
	if f := tasteCurrent(); f.ProfileKey != "" {
		cfg.Weights = f.Weights
	}
	return cfg
}
func taste5Prune(f tasteFile) tasteFile {
	old := activeTaste.Load()
	if old == nil || old.file.ProfileKey != f.ProfileKey || len(f.Reasons) == 0 {
		return f
	}
	f.Reasons = maps.Clone(f.Reasons)
	seen := map[string]bool{}
	for _, r := range f.Ratings {
		if f.Reasons[r.Digest] != 0 {
			seen[r.Digest] = true
			if prev, ok := old.ratings[r.Digest]; ok && prev.Score != r.Score && r.Score >= 60 && r.Score >= r.Original {
				delete(f.Reasons, r.Digest)
			}
		}
	}
	for d := range f.Reasons {
		if _, rated := old.ratings[d]; rated && !seen[d] {
			delete(f.Reasons, d)
		}
	}
	return f
}
