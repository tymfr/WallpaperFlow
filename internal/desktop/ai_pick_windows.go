package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"strings"
	"time"
)

const (
	pickOff = iota
	pickScore
	pickA
	pickS
	pickSPlus
	pickPercent
	pickHundred
	pickPortrait
	pickPersonal
	pickStudio

	pickModelMissing = "请先在“AI 模型”安装本地 CLIP。"
	pickBelow        = "AI 综合分低于门槛"
	pickQuota        = "超出本次精选名额"
)

var pickModes = []string{"常规评分", "AI 综合评分", "AI · A 级及以上", "AI · S 级及以上", "AI · S+ 级", "AI · 前 1%", "AI · 前 100 张", "AI · 人像审美", "AI · 我的审美", "智能甄选 4.0"}
var pickCriteria = [7]string{"AI 美学", "技术质量", "屏幕适配", "构图", "色彩", "纯净度", "个人偏好"}
var personalWeights = [7]int{15, 10, 5, 10, 5, 5, 50}
var pickWeights = [7]int{30, 15, 15, 10, 10, 10, 10}

func (s jobSpec) aiEnabled() bool { return s.AI != pickOff && s.Approval == "" }
func (s jobSpec) pickRanked() bool {
	return s.Approval == "" && (s.Pipeline != nil || s.Virtual || s.MaxPicks > 0 || s.Series) || s.aiEnabled() && (s.AI == pickStudio || s.AI == pickPercent || s.AI == pickHundred || s.Quality.Best || s.Kind == jobDuplicates)
}
func (s jobSpec) title() string {
	if s.Pipeline != nil {
		return "规则 · " + s.Pipeline.Name
	}
	if s.Daily {
		return tr("每日甄选")
	}
	if s.AI == pickStudio {
		name := tr("智能甄选 4.0")
		if s.Virtual {
			name += " · " + tr("仅建虚拟相册")
		}
		if s.ScreenW > 0 {
			name += fmt.Sprintf(" · %d × %d", s.ScreenW, s.ScreenH)
		}
		return name
	}
	if s.Virtual {
		return tr("虚拟甄选")
	}
	if s.AI != pickOff {
		return "AI · " + tr(s.Kind)
	}
	return tr(s.Kind)
}

func pickMinimum(mode, minimum int) int {
	switch mode {
	case pickA:
		return max(80, minimum)
	case pickS:
		return max(90, minimum)
	case pickSPlus:
		return max(95, minimum)
	}
	return minimum
}
func pickLimit(mode, total int) int {
	switch mode {
	case pickPercent:
		return (total + 99) / 100
	case pickHundred:
		return min(total, 100)
	}
	return total
}

// Do not duplicate embeddings in reports, exports or incremental decisions.
// The shared AI store already indexes these by digest.
type pickDetail struct {
	Studio    *pickEvidence `json:",omitempty"`
	Reference int           `json:",omitempty"`
	Score     int
	Parts     [7]int
	Tags      []string `json:",omitempty"`
	HasNima   bool
}

func (r *jobRecord) score() int {
	if r.AI != nil {
		return r.AI.Score
	}
	return r.Quality.Score
}
func (r *jobRecord) setPickResult(a aiResult, s jobSpec) {
	if s.QuickPick == quickShoot && a.People > 0 && !portraitTag(a.Tags) {
		a.Tags = append(a.Tags[:len(a.Tags):len(a.Tags)], "人像")
	}
	p := &pickDetail{Score: a.Score, Parts: [7]int{a.Aesthetic, a.Technical, a.Fit, a.Composition, a.Color, a.Clean, a.Preference}, Tags: a.Tags, HasNima: a.HasNima}
	r.AI = p
	r.scorePick(s)
}
func (r *jobRecord) scorePick(s jobSpec) {
	p := r.AI
	if skipRecommendation(r.Digest) {
		p.Studio = nil
		r.Reason, r.Error = resultReject, "已屏蔽推荐"
		if belowRecommendationFloor(r.Digest) {
			r.Error = "个人评分低于 60 分"
			p.Score = personalizedScore(r.Digest, p.Score)
			return
		}
		p.Score = 0
		return
	}
	if s.AI == pickStudio {
		r.scoreStudio(s)
		return
	}
	if s.Pipeline != nil {
		r.evaluatePipeline(s)
		return
	}
	if s.AI == pickPortrait && (portraitRisk(r.Source.Path, p.Tags) || strings.Contains(r.Quality.Notes, "水印")) {
		r.Reason = resultReject
		r.Error = "疑似水印、证件或文档"
		p.Score = 0
		return
	}
	if s.AI == pickPortrait && !portraitTag(p.Tags) {
		r.Reason = resultReject
		r.Error = "没有发现明确的人像线索"
		p.Score = 0
		return
	}
	sum, n := 0, 0
	for i, w := range s.Quality.Weights {
		sum += w * p.Parts[i]
		n += w
	}
	if n > 0 {
		p.Score = (sum + n/2) / n
	}
	if s.AI == pickPortrait || s.AI == pickPersonal {
		p.Score = personalizedScore(r.Digest, p.Score)
	}
	if _, rated := personalRating(r.Digest); !rated && (s.AI == pickPortrait || s.AI == pickPersonal) && p.Parts[6] <= 22 {
		r.Reason = resultReject
		r.Error = "与个人审美反馈不符"
		return
	}
	if r.rejectQuality(s) {
		return
	}
	if p.Score < pickMinimum(s.AI, s.Quality.Minimum) {
		r.Reason = resultReject
		r.Error = pickBelow
	}
}

// Preference updates change the score, never the file contents or the
// expensive six visual metrics. Keep one cache entry per model and ruleset.
func (r *jobRecord) rescorePick(s jobSpec, read *catDatabase, samples *portraitSamples) bool {
	old := r.AI.Score
	r.AI.Parts[6] = tasteInterest(tasteFor(r.AI.Tags), read, r.Digest, aiAffinity(r.AI.Tags))
	if samples != nil && samples.accepted > 0 && read != nil {
		if f, e := aiRead(read, r.Digest); e == nil {
			var vec [512]int8
			if aiUnpack(f.Vision, vec[:]) {
				sim := samples.similarity(vec)
				r.AI.Reference = sim + 1
				r.AI.Parts[6] = portraitBlend(r.Digest, r.AI.Tags, r.AI.Parts[6], sim)
			}
		}
	} else {
		r.AI.Reference = 0
	}
	r.AI.Parts[6] = dnaMatch(r.Digest, r.AI.Tags, r.AI.Parts[6])
	r.Reason, r.Error, r.Similar = resultCandidate, "", ""
	r.scorePick(s)
	return s.AI != pickStudio && old != r.AI.Score
}
func (p *pickDetail) explanation() []string {
	parts := make([]string, 0, len(p.Parts))
	for i, v := range p.Parts {
		parts = append(parts, fmt.Sprintf("%s %d", tr(pickCriteria[i]), v))
	}
	model := tr("技术分使用基础规则")
	if p.HasNima {
		model = tr("技术分含 NIMA")
	}
	lines := []string{fmt.Sprintf("AI · %s  %d/100    %s", aiGrade(p.Score), p.Score, model), strings.Join(parts, "   ")}
	if p.Studio != nil {
		lines = p.Studio.explain(p.Score, model)
	}
	if p.Reference > 0 {
		lines = append(lines, fmt.Sprintf(tr("与样本风格契合度 %d/100"), p.Reference-1))
	}
	if len(p.Tags) > 0 {
		tags := make([]string, len(p.Tags))
		for i, t := range p.Tags {
			tags[i] = tr(t)
		}
		lines = append(lines, strings.Join(tags, "  ·  "))
	}
	return lines
}

// The fast path is shared with cache hits and ranking. Poll Windows at a
// bounded rate instead of once per file on an incremental scan.
func (e *jobEngine) awaitAI() error {
	if !e.spec.aiEnabled() || time.Now().Before(e.nextProbe) {
		return e.ctx.Err()
	}
	e.nextProbe = time.Now().Add(500 * time.Millisecond)
	old := e.stats.Message
	defer func() { e.stats.Message = old }()
	notify := func(msg string) { e.stats.Message = msg; e.pulse() }
	if e.ai != nil {
		if time.Since(e.lastAnalysis) > 3*time.Second && e.ai.held {
			e.ai.release()
		}
		return e.ai.wait(false, notify)
	}
	for {
		reason := aiWaitReason(aiStatus())
		if reason == "" {
			return e.ctx.Err()
		}
		notify(reason)
		select {
		case <-e.ctx.Done():
			return e.ctx.Err()
		case <-time.After(time.Second):
		}
	}
}
func (e *jobEngine) analyzeAI(r *jobRecord) error {
	if e.ai == nil {
		a, err := newAIAnalyzer(e.ctx)
		if err != nil {
			return err
		}
		e.ai = a
	}
	e.ai.checkHead = e.spec.Pipeline != nil || e.spec.AI == pickPortrait || e.spec.Selectivity > 0
	e.ai.people = e.spec.AI == pickPortrait || e.spec.AI == pickPersonal || e.spec.AI == pickStudio || e.spec.Selectivity > 0
	a, err := e.ai.analyze(r.Source.Path, r.Digest, r.Quality)
	if err != nil {
		return err
	}
	e.lastAnalysis = time.Now()
	sim := e.samples.similarity(a.Vector)
	if e.spec.AI == pickPortrait {
		a.Preference = portraitBlend(r.Digest, a.Tags, a.Preference, sim)
		if r.Height > r.Width {
			a.Tags = append(a.Tags, "竖图可虚化填充")
		}
	}
	a.Preference = dnaMatch(r.Digest, a.Tags, a.Preference)
	r.setPickResult(a, e.spec)
	r.AI.Reference = sim + 1
	if e.spec.Pipeline != nil && sim >= 0 && !skipRecommendation(r.Digest) {
		r.evaluatePipeline(e.spec)
	}
	return nil
}

// Only compact representatives are retained. A perceptual near match is
// confirmed by cosine similarity when both cached vectors are available.
// Related subjects alone must not collapse distinct photos into one group.
type pickRep struct {
	path, digest  string
	width, height int
	hash          uint64
	vector        catVector
}
type pickGroups struct {
	db     *catDatabase
	exact  map[string]string
	bands  map[uint32][]*pickRep
	series map[string][]pickRep
}

func (g *pickGroups) vector(digest string) (v [512]int8, ok bool) {
	if g.db == nil {
		return v, false
	}
	f, err := aiRead(g.db, digest)
	return v, err == nil && aiUnpack(f.Vision, v[:])
}
func (g *pickGroups) match(r *jobRecord) string {
	if g.exact == nil {
		g.exact = map[string]string{}
		g.bands = map[uint32][]*pickRep{}
	}
	if same := g.exact[r.Digest]; same != "" {
		return same
	}
	row := &catalogRow{Vector: r.Vector, DHash: r.DHash, CatalogItem: CatalogItem{Width: r.Width, Height: r.Height}}
	var a [512]int8
	var found, loaded bool
	var keys [4]uint32
	for i := range keys {
		key := uint32(i)<<16 | uint32(uint16(r.DHash>>(16*i)))
		keys[i] = key
		for _, rep := range g.bands[key] {
			diff := rep.hash ^ r.DHash
			// A pair may collide in several bands. Compare it only once.
			if i > 0 && uint16(diff) == 0 || i > 1 && uint16(diff>>16) == 0 || i > 2 && uint16(diff>>32) == 0 {
				continue
			}
			h := bits.OnesCount64(diff)
			if h > 12 {
				continue
			}
			other := &catalogRow{Vector: rep.vector, DHash: rep.hash, CatalogItem: CatalogItem{Width: rep.width, Height: rep.height}}
			d := catDistance(row, other)
			if d > .16 {
				continue
			}
			if !loaded {
				a, found = g.vector(r.Digest)
				loaded = true
			}
			if found {
				if b, ok := g.vector(rep.digest); ok {
					if aiSimilarity(a, b) >= .97 {
						return rep.path
					}
					continue
				}
			}
			if h <= 7 && d < .075 {
				return rep.path
			}
		}
	}
	g.exact[r.Digest] = r.Source.Path
	rep := &pickRep{r.Source.Path, r.Digest, r.Width, r.Height, r.DHash, r.Vector}
	for _, k := range keys {
		if len(g.bands[k]) < 192 {
			g.bands[k] = append(g.bands[k], rep)
		}
	}
	return ""
}

// Recompute ranks over this pass only, including unchanged files and existing
// copies. A rescan must not copy another 1% on each run.
func (e *jobEngine) selectAI() error {
	paths, err := e.rankCandidates()
	if err != nil {
		return err
	}
	limit := pickLimit(e.spec.AI, len(paths))
	if e.spec.MaxPicks > 0 {
		limit = min(limit, e.spec.MaxPicks)
	}
	best := e.spec.Quality.Best || e.spec.Series || e.spec.Kind == jobDuplicates
	var groups pickGroups
	if best && e.spec.aiEnabled() && len(paths) > 1 {
		d, err := aiDB()
		if err != nil {
			return err
		}
		defer d.close()
		groups.db = d
	}
	chosen := 0
	virtualSeen := map[string]string{}
	seriesCount := map[string]int{}
	e.stats.Total += len(paths)
	for rank, entry := range paths {
		path := entry.path
		if err := e.awaitAI(); err != nil {
			return err
		}
		start := time.Now()
		r, err := lookupDecision(e.data, e.w.id, "", path)
		if err != nil {
			return err
		}
		if r.Reason != resultCandidate || e.spec.aiEnabled() && r.AI == nil {
			return errors.New("AI 候选记录不完整，请重新运行。")
		}
		if e.spec.AI == pickStudio {
			v := r.AI.Studio
			if v == nil {
				return errors.New("智能甄选缺少评分依据")
			}
			v.Rank, v.Pool, v.Frequency, v.Values[6] = rank+1, len(paths), entry.frequency, entry.rarity
			r.AI.Score = entry.score
		}
		below := e.spec.AI == pickStudio && r.score() < e.spec.Quality.Minimum
		leader := ""
		if !below && best && chosen < limit {
			if e.spec.Series {
				leader = groups.matchSeries(&r)
			}
			// The top member anchors each series. Permit near matches
			// within its quota, but never keep an exact copy twice.
			switch {
			case leader == "":
				r.Similar = groups.match(&r)
			case seriesCount[leader] >= e.spec.seriesLimit():
				r.Similar = leader
			default:
				r.Similar = groups.exact[r.Digest]
			}
		}
		switch {
		case below:
			r.Reason, r.Error = resultReject, pickBelow
		case e.spec.AI == pickStudio && virtualSeen[r.Digest] != "":
			r.Reason, r.Similar = resultWeak, virtualSeen[r.Digest]
		case (e.spec.Virtual || e.spec.Pipeline != nil) && virtualSeen[r.Digest] != "":
			r.Reason = resultDuplicate
		case chosen >= limit:
			r.Reason, r.Error = resultReject, pickQuota
		case r.Similar != "":
			r.Reason = resultWeak
		default:
			err = e.publish(&r)
			if err == nil && r.Reason != resultReject {
				if e.spec.Series {
					if leader == "" {
						leader = r.Source.Path
						groups.keepSeries(r)
					}
					seriesCount[leader]++
					groups.exact[r.Digest] = r.Source.Path
				}
				if e.spec.Virtual || e.spec.Pipeline != nil || e.spec.AI == pickStudio {
					virtualSeen[r.Digest] = r.Source.Path
				}
				chosen++
			}
		}
		if writeErr := e.record(r, err); writeErr != nil {
			return writeErr
		}
		e.stats.Scanned++
		e.pulse()
		var size int64
		if r.Reason == resultCopy {
			size = r.Source.Size
		}
		if err := e.throttle(start, size); err != nil {
			return err
		}
	}
	return nil
}

func switchPickMode(reset bool) {
	mode := selected(jobView.ai)
	on := mode != 0
	criteria, weights := qualityCriteria, qualityDefaults
	if on {
		criteria, weights = pickCriteria, pickWeights
		if mode == pickStudio {
			criteria, weights = studioCriteria, studioWeights
		}
		if mode == pickPortrait || mode == pickPersonal {
			weights = personalWeights
		}
	}
	hint := "计划按本机时间增量甄选，错过后启动补跑一次。"
	if mode == pickStudio {
		hint = "仅建相册不复制。关闭后可选先复核，或直接复制到甄选目录。"
	}
	setText(jobView.pickHint, tr(hint))
	refreshPickHelp()
	for i, h := range jobView.criteria {
		setText(h, tr(criteria[i]))
		if reset || on != jobView.aiSelected {
			setText(jobView.weights[i], fmt.Sprint(weights[i]))
		}
	}
	jobView.aiSelected = on
}

func refreshPickHelp() {
	help := "无需安装模型"
	if selected(jobView.ai) != pickOff {
		help = "本地评分 · 先按最低分筛选"
		if selected(jobView.ai) == pickPortrait {
			help = "自动参考自选人像 · 保留竖图"
		}
		if selected(jobView.ai) == pickStudio {
			help = "六维评分 + 题材多样性"
		}
		if !aiModelReady("clip") {
			help = "请先安装 CLIP 模型"
		}
	}
	if text := tr(help); editText(jobView.aiHelp) != text {
		setText(jobView.aiHelp, text)
	}
}
func (m *jobsState) startAlbum(j *diskJob) error {
	if m.maintenance != nil {
		return errors.New("正在处理上一份报告，请稍候。")
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &jobMaintenance{id: j.ID, album: tr("甄选结果") + " " + j.Created.Format("20060102-150405"), done: make(chan struct{}), cancel: cancel}
	m.maintenance = w
	m.notice = "正在后台处理报告…"
	base := m.base
	go func() {
		defer close(w.done)
		w.paths, w.err = pickAlbumPaths(ctx, base, w.id)
	}()
	return nil
}
func pickAlbumPaths(ctx context.Context, base, id string) ([]string, error) {
	d, err := openJobData(base)
	if err != nil {
		return nil, err
	}
	defer d.close()
	var paths []string
	seen := map[string]bool{}
	var invalid error
	err = d.query("SELECT record FROM reports WHERE job=? AND reason IN (?,?,?,?,?) ORDER BY score DESC,path", func(row string) {
		if ctx.Err() != nil || invalid != nil {
			return
		}
		var r jobRecord
		if invalid = json.Unmarshal([]byte(row), &r); invalid != nil {
			return
		}
		path := r.Source.Path
		if r.Target.Path != "" {
			path = r.Target.Path
		}
		if skipRecommendation(r.Digest) || path == "" || vaultHidden(path) || vaultHidden(r.Source.Path) || sensitivePending(r.Digest) || !privacyLocalPath(path) || seen[catKey(path)] {
			return
		}
		seen[catKey(path)] = true
		paths = append(paths, path)
	}, id, resultCopy, resultDuplicate, resultReview, "已分析", resultAccepted)
	if err = errors.Join(ctx.Err(), err, invalid); err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, errors.New("本次任务没有可加入相册的图片。")
	}
	return paths, nil
}
