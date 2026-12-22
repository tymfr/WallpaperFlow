package desktop

import (
	"errors"
	"math"
	"math/rand/v2"
	"slices"
	"sync"
	"sync/atomic"
	"time"
)

const tasteRounds = 20
const (
	tasteLeft = iota + 1
	tasteRight
	tasteBoth
	tasteNeither
	tasteSkip
)

type tasteVote struct {
	Aspect   int      `json:",omitempty"`
	Features []string `json:",omitempty"`
	Portrait bool     `json:",omitempty"`
	Digest   string
	Level    int
}
type tasteAnswer struct {
	Focus       int `json:",omitempty"`
	Left, Right string
	Choice      int
}
type tasteFile struct {
	Six         *taste6Prefs         `json:",omitempty"`
	Profile     string               `json:",omitempty"`
	ProfileKey  string               `json:",omitempty"`
	Profiles    map[string]tasteFile `json:",omitempty"`
	Reasons     map[string]int       `json:",omitempty"`
	Weights     [8]int               `json:",omitempty"`
	Stable      bool                 `json:",omitempty"`
	Trend       []tasteSnapshot      `json:",omitempty"`
	TagBoost    map[string]int       `json:",omitempty"`
	Blocked     map[string]bool      `json:",omitempty"`
	Removed     map[string]bool      `json:",omitempty"`
	Audit       preferenceAudit      `json:",omitempty"`
	Daily       []tasteAnswer        `json:",omitempty"`
	Day         string               `json:",omitempty"`
	Predictions [3][]int             `json:",omitempty"`
	DailyStart  int                  `json:",omitempty"`
	Ratings     []photoRating        `json:",omitempty"`
	Portraits   []tasteAnswer        `json:",omitempty"`
	Answers     []tasteAnswer
	Feedback    []tasteVote
}
type taste4Feature struct {
	vector [512]int8
	labels []string
}
type tasteModel struct {
	pairEvidence map[string]int
	memory       taste5Memory
	axes         *taste4Book
	features     map[string]*taste4Feature
	splitImages  map[string]bool
	file         tasteFile
	splits       map[string]int
	ratings      map[string]photoRating
	palettes     []ratedPalette
	weights      [512]float64
	midpoint     float64
	votes        map[string]int
	tags         map[string]int
	mu           sync.RWMutex
	scores       map[string]uint8
}

var activeTaste atomic.Pointer[tasteModel]
var activePortrait atomic.Pointer[tasteModel]

func tasteFor(tags []string) *tasteModel {
	if portraitTag(tags) {
		if p := activePortrait.Load(); p != nil && len(p.votes) > 0 {
			return p
		}
	}
	return activeTaste.Load()
}
func tastePortraitTrain(f tasteFile) (*tasteModel, error) {
	only := tasteFile{Answers: f.Portraits, Reasons: f.Reasons, Stable: f.Stable, Blocked: f.Blocked, Removed: f.Removed}
	for _, v := range f.Feedback {
		if v.Portrait {
			only.Feedback = append(only.Feedback, v)
		}
	}
	for _, r := range f.Ratings {
		if r.Portrait {
			only.Ratings = append(only.Ratings, r)
		}
	}
	if len(only.Answers)+len(only.Feedback)+len(only.Ratings) == 0 {
		return nil, nil
	}
	m, e := tasteTrain(only)
	if e == nil {
		taste5Learn(m)
	}
	return m, e
}

func tasteTop(rank, total, percent int) bool {
	return rank > 0 && total > 0 && rank <= (total*percent+99)/100
}
func tasteGrade(rank, total int) string {
	for i, n := range []int{1, 5, 20, 50, 80} {
		if tasteTop(rank, total, n) {
			return []string{"S+", "S", "A", "B", "C"}[i]
		}
	}
	return "D"
}
func tasteStart() {
	activeTaste.Store(nil)
	activePortrait.Store(nil)
	var f tasteFile
	if readJSON("taste.json", &f) != nil || !taste5Valid(f) || f.Six == nil && f.Profile == "" && !f.Stable && len(f.Reasons)+len(f.Answers)+len(f.Feedback)+len(f.Portraits)+len(f.Ratings)+len(f.Daily)+len(f.Blocked)+len(f.Removed)+len(f.Audit.Days)+len(f.TagBoost)+len(f.Trend) == 0 {
		return
	}
	if m, err := tasteTrain(f); err == nil {
		if auditExpire(&f, time.Now()) {
			m.file = f
			if e := atomicJSON(dataPath("taste.json"), f); e != nil {
				loadWarning = "未能清理过期评测记录，请检查本机存储。"
			}
		}
		m.axes = taste4Build(f)
		taste5Learn(m)
		activeTaste.Store(m)
		if portrait, e := tastePortraitTrain(f); e == nil {
			activePortrait.Store(portrait)
		}
	}
}
func tasteStop() {
	adaptive.Store(nil)
	auditHold.Store(nil)
	activeTaste.Store(nil)
	activePortrait.Store(nil)
}
func tasteCurrent() tasteFile {
	if m := activeTaste.Load(); m != nil {
		return m.file
	}
	return tasteFile{}
}
func tasteLevels(choice int) (int, int) {
	switch choice {
	case tasteLeft:
		return 2, -1
	case tasteRight:
		return -1, 2
	case tasteBoth:
		return 1, 1
	case tasteNeither:
		return -1, -1
	}
	return 0, 0
}

// The saved profile keeps digest references only. Positive and negative
// centroids are rebuilt from at most 40 comparisons and 96 explicit votes.
func tasteTrain(f tasteFile) (*tasteModel, error) {
	if len(f.Answers) > tasteRounds || len(f.Feedback) > 96 || len(f.Daily) > 40 {
		return nil, errors.New("审美记录超出范围。")
	}
	m := &tasteModel{pairEvidence: pairEvidence85(f), file: f, votes: map[string]int{}, tags: map[string]int{}, scores: map[string]uint8{}}
	for _, pair := range append(slices.Clone(f.Answers), f.Daily...) {
		if pair.Focus != focusOverall {
			continue
		}
		l, r := tasteLevels(pair.Choice)
		m.votes[pair.Left] += l
		m.votes[pair.Right] += r
	}
	m.splits = feedbackTerms(f.Feedback)
	m.splitImages = map[string]bool{}
	for _, vote := range f.Feedback {
		if vote.Aspect != 0 {
			m.splitImages[vote.Digest] = true
			continue
		}
		if vote.Level == 0 {
			delete(m.votes, vote.Digest)
		} else {
			m.votes[vote.Digest] = vote.Level * 2
		}
	}
	if e := m.indexRatings(f.Ratings); e != nil {
		return nil, e
	}
	if len(f.Reasons) > 0 {
		// The palette fallback also generalizes to other images. Keep
		// direct scores available but exclude localized corrections.
		m.palettes = nil
		m.indexPalettes(slices.DeleteFunc(slices.Clone(f.Ratings), func(r photoRating) bool { return taste5Focused(f, r) }))
		for d, r := range m.ratings {
			if taste5Focused(f, r) {
				delete(m.votes, d)
			}
		}
	}
	for k, v := range m.votes {
		if v == 0 || feedbackHeld(k) || f.Blocked[k] || f.Removed[k] || sensitivePending(k) {
			delete(m.votes, k)
		}
	}
	if len(m.votes) == 0 {
		return m, nil
	}
	var d *catDatabase
	defer func() {
		if d != nil {
			d.close()
		}
	}()
	m.features = make(map[string]*taste4Feature, len(m.votes))
	var means [2][512]float64
	var totals [2]float64
	for digest, vote := range m.votes {
		if vote == 0 {
			continue
		}
		var cached *taste4Feature
		for _, prior := range []*tasteModel{activeTaste.Load(), activePortrait.Load()} {
			if prior != nil && prior.features[digest] != nil {
				cached = prior.features[digest]
				break
			}
		}
		if cached == nil {
			if d == nil {
				var err error
				if d, err = aiDB(); err != nil {
					return nil, err
				}
			}
			feature, e := aiRead(d, digest)
			if e != nil {
				return nil, e
			}
			cached = &taste4Feature{labels: feature.Labels}
			if !aiUnpack(feature.Vision, cached.vector[:]) {
				continue
			}
		}
		m.features[digest] = cached
		vec := cached.vector
		vote = max(-5, min(5, vote))
		for _, tag := range cached.labels {
			m.tags[tag] += vote * 3
		}
		side := 0
		if vote < 0 {
			side = 1
			vote = -vote
		}
		len2 := float64(0)
		for _, x := range vec {
			len2 += float64(x) * float64(x)
		}
		if len2 == 0 {
			continue
		}
		scale := float64(vote) / math.Sqrt(len2)
		for i, x := range vec {
			means[side][i] += float64(x) * scale
		}
		totals[side] += float64(vote)
	}
	var length float64
	for i := range m.weights {
		p, n := means[0][i]/max(1, totals[0]), means[1][i]/max(1, totals[1])
		diff := p - n
		m.weights[i] = diff
		m.midpoint += diff * (p + n) / 2
		length += diff * diff
	}
	scale := 1 / math.Sqrt(max(.0001, length))
	for i := range m.weights {
		m.weights[i] *= scale
	}
	m.midpoint *= scale
	return m, nil
}

func tasteStore(f tasteFile) error { return tasteStoreProfile(f, true) }
func tasteStoreProfile(f tasteFile, record bool) error {
	if !taste5Valid(f) {
		return errors.New("无效的审美档案")
	}
	f = taste5Prune(f)
	auditExpire(&f, time.Now())
	m, e := tasteTrain(f)
	if e != nil {
		return e
	}
	p, e := tastePortraitTrain(f)
	if e != nil {
		return e
	}
	m.axes = taste4Build(f)
	taste5Learn(m)
	if record {
		f.Trend = reportRecord(f, m.axes, time.Now())
		m.file.Trend = f.Trend
	}
	if e = atomicJSON(dataPath("taste.json"), f); e != nil {
		return e
	}
	activePortrait.Store(p)
	activeTaste.Store(m)
	dnaLearn()
	return nil
}

func tasteFeedback(path string, level int) error {
	if privateMode() || vaultHidden(path) || level > 2 || level < -2 {
		return errors.New("请选择一档反馈。")
	}
	c := catalogLive.Load()
	if c == nil {
		return errors.New("图库未启动")
	}
	c.mu.RLock()
	var key string
	var tags []string
	if r := c.rows[catKey(path)]; r != nil && r.AI != nil && !r.Broken && !sensitivePending(r.Digest) && !feedbackHeld(r.Digest) {
		key = r.Digest
		tags = slices.Clone(r.AutoTags)
	}
	c.mu.RUnlock()
	if _, ok := aiPickVector(key); !ok || key == "" {
		return errors.New("请先分析此图。")
	}
	f := tasteCurrent()
	f.Blocked = copyFlag(f.Blocked, key, false)
	f.Feedback = slices.DeleteFunc(slices.Clone(f.Feedback), func(v tasteVote) bool { return v.Digest == key })
	f.Feedback = append(f.Feedback, tasteVote{Digest: key, Level: level, Portrait: portraitTag(tags)})
	if len(f.Feedback) > 96 {
		f.Feedback = f.Feedback[1:]
	}
	if err := tasteStore(f); err != nil {
		return err
	}
	portraitRecord(tags, level*4, true)
	return nil
}
func tasteVectorScore(m *tasteModel, digest string, v [512]int8, prior int) int {
	if rating, ok := personalRating(digest); ok {
		return rating.Score
	}
	if m == nil || len(m.votes) == 0 {
		return prior
	}
	dot, norm := 0., 0.
	for i, x := range v {
		dot += m.weights[i] * float64(x)
		norm += float64(x) * float64(x)
	}
	if norm == 0 {
		return prior
	}
	delta := dot/math.Sqrt(norm) - m.midpoint
	score := aiBound(50 + 46*math.Tanh(3*delta) + float64(taste5Local(m, v)))
	m.mu.Lock()
	m.scores[digest] = uint8(score)
	m.mu.Unlock()
	return tasteBlend(m, digest, prior, score)
}
func tasteBlend(m *tasteModel, digest string, prior, score int) int {
	if m == nil {
		return prior
	}
	boost := min(18, max(-18, m.votes[digest]*5))
	return max(0, min(100, (prior*2+score*3+2)/5+boost))
}
func tasteInterest(m *tasteModel, d *catDatabase, digest string, prior int) int {
	if rating, ok := personalRating(digest); ok {
		return rating.Score
	}
	if m == nil || len(m.votes) == 0 {
		return prior
	}
	m.mu.RLock()
	cached, ok := m.scores[digest]
	m.mu.RUnlock()
	if ok {
		return tasteBlend(m, digest, prior, int(cached))
	}
	if d != nil {
		f, e := aiRead(d, digest)
		var v [512]int8
		if e == nil && aiUnpack(f.Vision, v[:]) {
			return tasteVectorScore(m, digest, v, prior)
		}
	}
	// On the playback thread, use direct votes and learned labels without I/O.
	return tasteBlend(m, digest, prior, prior)
}

type tastePhoto struct{ path, thumb, digest string }

func tasteCandidates() []tastePhoto             { return trainingCandidates(false) }
func trainingCandidates(only bool) []tastePhoto { return candidatesByFocus(only, 0) }
func candidatesByFocus(only bool, focus int) []tastePhoto {
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	skip := aiExcluded.Load()
	c.mu.RLock()
	defer c.mu.RUnlock()
	// Sample across the whole library without copying it into the GUI.
	out := make([]tastePhoto, 0, 80)
	n := 0
	for _, key := range c.paths {
		r := c.rows[key]
		if r == nil || skipRecommendation(r.Digest) || tasteCurrent().Removed[r.Digest] || feedbackHeld(r.Digest) || vaultHidden(r.Path) || sensitivePending(r.Digest) || only && (!portraitTag(r.AutoTags) || r.HealthMark || portraitRisk(r.Path, r.AutoTags)) || r.AI == nil || r.AI.Version != aiVersion || r.Broken || r.Digest == "" || r.Thumb == "" || skip != nil && (*skip)[key] {
			continue
		}
		if !meshEligible(r.Digest, focus) || tagFocus(focus) && !taste4Has(r.AutoTags, focus) {
			continue
		}
		n++
		photo := tastePhoto{r.Path, r.Thumb, r.Digest}
		if n <= cap(out) {
			out = append(out, photo)
		} else if i := rand.IntN(n); i < len(out) {
			out[i] = photo
		}
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	seen := map[string]bool{}
	return slices.DeleteFunc(out, func(it tastePhoto) bool { old := seen[it.digest]; seen[it.digest] = true; return old })
}
func tasteNext(photos []tastePhoto, f tasteFile) (pair [2]tastePhoto) {
	if len(photos) < 2 || len(f.Answers) >= tasteRounds {
		return
	}
	used := map[string]int{}
	for _, a := range f.Answers {
		used[a.Left]++
		used[a.Right]++
	}
	rand.Shuffle(len(photos), func(i, j int) { photos[i], photos[j] = photos[j], photos[i] })
	slices.SortStableFunc(photos, func(a, b tastePhoto) int { return used[a.digest] - used[b.digest] })
	pair[0], pair[1] = photos[0], photos[1]
	return
}
func tasteChoose(pair [2]tastePhoto, choice int) error { return tasteChooseMode(pair, choice, false) }
func tasteChooseMode(pair [2]tastePhoto, choice int, portrait bool) error {
	return tasteChooseFocus(pair, choice, portrait, 0)
}
func tasteChooseFocus(pair [2]tastePhoto, choice int, portrait bool, focus int) error {
	if err := validateTrainingFocus(pair, focus); err != nil {
		return err
	}
	f := tasteCurrent()
	if portrait {
		f.Answers, f.Portraits = f.Portraits, f.Answers
	}
	if choice < tasteLeft || choice > tasteSkip || pair[0].digest == "" || pair[1].digest == "" || pair[0].digest == pair[1].digest || len(f.Answers) >= tasteRounds {
		return errors.New("请选择两张已分析的不同图片。")
	}
	mode := 0
	if portrait {
		mode = 1
	}
	recordPrediction(&f, mode, pair, choice, len(f.Answers), focus)
	f.Answers = append(slices.Clone(f.Answers), tasteAnswer{Left: pair[0].digest, Right: pair[1].digest, Choice: choice, Focus: focus})
	if portrait {
		f.Answers, f.Portraits = f.Portraits, f.Answers
	}
	if err := tasteStore(f); err != nil {
		return err
	}
	if focus != focusOverall {
		return nil
	}
	l, r := tasteLevels(choice)
	for i, delta := range []int{l, r} {
		if delta != 0 && pair[i].path != "" {
			if item, ok := catalogLookup(pair[i].path); ok {
				portraitRecord(item.AutoTags, delta*3, true)
			}
		}
	}
	return nil
}
