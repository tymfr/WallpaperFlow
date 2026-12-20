package desktop

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"path/filepath"
	"photo-rotator/internal/vision"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var aiScoreTerm = regexp.MustCompile("(?:评分|分数|质量|score|quality)[在 :：]*(?:>=|≥|超过|大于)?[ ]*([0-9]{1,3})[ ]*(?:分)?(?:以上)?")

type aiCriteria struct {
	visual                                                                     vision.Scene
	query                                                                      string
	omitFav, office, liked, current, large, strict, scene, blue, night, people bool
	notPlayedAfter                                                             int64
	exact                                                                      string
	terms                                                                      []string
	minimum                                                                    int
	after                                                                      int64
	favorite, hd, wide, clean                                                  bool
}

func aiParseSearch(text string, now time.Time) aiCriteria {
	s := strings.ToLower(strings.TrimSpace(text))
	out := aiCriteria{query: s, visual: vision.Parse(s)}
	for _, list := range aiGroups() {
		for _, word := range list {
			if strings.EqualFold(word, s) {
				out.exact = word
				return out
			}
		}
	}
	if match := aiScoreTerm.FindStringSubmatch(s); len(match) > 1 {
		out.minimum, _ = strconv.Atoi(match[1])
		s = strings.ReplaceAll(s, match[0], " ")
	}
	out.omitFav = strings.Contains(s, "排除") && strings.Contains(s, "收藏") || strings.Contains(s, "未收藏") || strings.Contains(s, "不要收藏")
	out.favorite = strings.Contains(s, "收藏") && !out.omitFav
	out.liked = strings.Contains(s, "可能喜欢") || strings.Contains(s, "我喜欢") || strings.Contains(s, "符合我的审美")
	out.current = out.visual.LikeCurrent
	out.large = strings.Contains(s, "4k")
	out.strict = strings.Contains(s, "大于4k") || strings.Contains(s, "超过4k") || strings.Contains(s, ">4k")
	out.office = strings.Contains(s, "办公")
	out.scene = strings.Contains(s, "风景")
	out.blue = strings.Contains(s, "蓝色")
	out.night = strings.Contains(s, "夜景")
	out.people = strings.Contains(s, "人像") || strings.Contains(s, "美女") || strings.Contains(s, "写真")
	s = strings.NewReplacer("美女", "人像", "写真", "人像").Replace(s)
	switch {
	case strings.Contains(s, "半年"):
		out.after = now.AddDate(0, -6, 0).Unix()
	case strings.Contains(s, "一个月"):
		out.after = now.AddDate(0, -1, 0).Unix()
	case strings.Contains(s, "七天") || strings.Contains(s, "7天"):
		out.after = now.AddDate(0, 0, -7).Unix()
	}
	if out.visual.Unseen || strings.Contains(s, "没有播放") || strings.Contains(s, "没播放") || strings.Contains(s, "未播放") {
		out.notPlayedAfter = out.after
		if out.notPlayedAfter == 0 {
			out.notPlayedAfter = now.Unix() + 1
		}
		out.after = 0
	}
	out.hd = strings.Contains(s, "高清")
	out.wide = strings.Contains(s, "双屏") || strings.Contains(s, "横屏")
	out.clean = strings.Contains(s, "无水印") || strings.Contains(s, "没有明显水印") || strings.Contains(s, "没有水印")
	if strings.Contains(s, "画面干净") {
		out.clean = true
	}
	if out.clean {
		s = strings.ReplaceAll(s, "水印", "")
	}
	s = strings.NewReplacer("晚上", "夜景", "蓝色系", "蓝色", "安静", "宁静", "海滩", "海边", "双屏", "横屏", "白色衣服", "白衣", "雪地", "雪景", "星河", "银河", "山水", "山川").Replace(s)
	for _, list := range aiGroups() {
		for _, word := range list {
			if len([]rune(word)) > 1 && strings.Contains(s, strings.ToLower(word)) {
				out.terms = append(out.terms, word)
			}
		}
	}
	out.query = strings.TrimSpace(s)
	return out
}

func (q aiCriteria) filter(it *catalogRow, fav bool, score, pref int, now time.Time) bool {
	if q.visual.Active() {
		liked := fav
		if !liked && q.visual.Liked {
			if rating, ok := personalRating(it.Digest); ok {
				liked = rating.Score >= 90
			}
		}
		if it.AI == nil || !q.visual.Matches(it.AI.Focal, liked, it.Tags, it.AutoTags) {
			return false
		}
	}
	if q.current && it.Path == "" || q.omitFav && fav || q.notPlayedAfter != 0 && it.LastPlayed > 0 && (q.notPlayedAfter > now.Unix() || it.LastPlayed >= q.notPlayedAfter) {
		return false
	}
	if q.large && (max(it.Width, it.Height) < 3840 || min(it.Width, it.Height) < 2160 || q.strict && it.Width*it.Height <= 3840*2160) {
		return false
	}
	has := func(tag string) bool { return slices.Contains(it.AutoTags, tag) || slices.Contains(it.Tags, tag) }
	if q.scene && !slices.ContainsFunc([]string{"风景", "雪山", "山川", "湖泊", "海边", "森林", "草原", "自然", "星空", "山峰", "海洋", "瀑布", "花海", "沙漠", "雪景"}, has) || q.blue && !has("蓝色") || q.night && !has("夜景") || q.people && !portraitTag(it.AutoTags) && !portraitTag(it.Tags) || q.office && (!has("办公") && it.AI.Clean < 75 || it.AI.Clean < 55) {
		return false
	}
	if score < q.minimum || q.favorite && !fav || it.Added < q.after || q.hd && max(it.Width, it.Height) < 1920 || q.wide && it.Width <= it.Height || q.clean && (it.AI.Clean < 55 || it.HealthMark || has("水印")) {
		return false
	}
	switch q.exact {
	case "":
		return true
	case "我的最爱":
		return fav
	case "猜你喜欢":
		return pref > 50
	case "很久没看":
		return it.LastPlayed < now.AddDate(0, -1, 0).Unix()
	case "潜在喜欢":
		return !fav && pref > 50
	case "S+", "S", "A", "B", "C", "D":
		return aiGrade(score) == q.exact
	default:
		return slices.Contains(it.AutoTags, q.exact) || slices.Contains(it.Tags, q.exact)
	}
}

func aiMakeCard(r *catalogRow, interest int) aiCard {
	m := r.AI
	v := aiCard{Item: catItem(r), Aesthetic: m.Aesthetic, Technical: m.Technical, Fit: m.Fit, Composition: m.Composition, Color: m.Color, Clean: m.Clean, Preference: interest, HasNima: m.HasNima}
	v.digest = r.Digest
	prediction := taste6Score(r.Digest, r.AutoTags, *m, interest)
	v.Score = prediction.Total
	v.Preference = prediction.Personal
	if rating, ok := personalRating(r.Digest); ok {
		v.Score = rating.Score
		v.Original = rating.Original
		v.Rated = true
	}
	v.Absolute = (30*m.Aesthetic + 15*m.Technical + 15*m.Fit + 10*(m.Composition+m.Color+m.Clean) + 45) / 90
	v.Personal = prediction.Personal
	v.Tags = slices.Clone(r.AutoTags)
	var reasons []string
	if prediction.Trained && !prediction.Rated {
		reasons = append(reasons, taste6Reason(prediction))
	}
	if reason := feedbackExplain(r); reason != "" {
		reasons = append(reasons, reason)
	}
	if _, why := dnaAdjustment(r.Digest, r.AutoTags); why != "" {
		reasons = append(reasons, why)
	}
	if prediction.Personal >= 68 {
		reasons = append(reasons, "贴合审美训练")
	}
	if m.Aesthetic >= 75 {
		reasons = append(reasons, "美感突出")
	}
	if m.Fit >= 86 {
		reasons = append(reasons, "适合当前屏幕")
	}
	if prediction.Personal > 55 && prediction.Personal < 68 {
		reasons = append(reasons, "接近你的喜好")
	}
	if m.Technical < 50 {
		reasons = append(reasons, "细节较少")
	}
	if m.Clean < 50 {
		reasons = append(reasons, "图标区域复杂或有文字")
	}
	if len(reasons) == 0 {
		reasons = append(reasons, "按美感、画质与屏幕适配综合评分")
	}
	v.Reason = strings.Join(reasons, " · ")
	return v
}

type aiHit struct {
	key                  string
	similarity           float64
	group                int
	digest               string
	hash                 uint64
	rank                 float64
	preference           int
	match, fresh, source int
}

func proactiveQuery(mode string) bool {
	switch mode {
	case "daily", "like", "explore", "portrait", "elite", "top1", "top100", "best", "best5", "best20":
		return true
	}
	return false
}

func aiQuery(ctx context.Context, mode, text string) ([]aiCard, error) {
	auditTop := mode == "audit100"
	if auditTop {
		mode = "like"
	}
	if aiPrivate.Load() {
		return nil, errors.New("安全模式已暂停 AI。")
	}
	c := catalogLive.Load()
	if c == nil {
		return nil, errors.New("请先添加图片目录。")
	}
	now := time.Now()
	day := now.Format(time.DateOnly)
	weights := aiProfile()
	taste := activeTaste.Load()
	var scores [101]int
	total := 0
	exclude := aiExcluded.Load()
	var q aiCriteria
	if mode == "search" {
		q = aiParseSearch(text, now)
	}
	if q.current {
		path := portraitCurrent.Load()
		if path == nil || *path == "" || vaultHidden(*path) {
			return nil, errors.New("没有可供对比的当前壁纸。")
		}
		mode = "similar"
		text = *path
	}
	semantic := mode == "search" && q.exact == "" && q.query != "" && visionMode() == vision.Auto && aiModelReady("chinese")
	var target [512]int8
	var zh []int8
	if mode == "similar" {
		c.mu.RLock()
		var digest string
		if row := c.rows[catKey(text)]; row != nil {
			digest = row.Digest
		}
		c.mu.RUnlock()
		var ok bool
		if target, ok = aiPickVector(digest); !ok {
			return nil, errors.New("图片尚未分析，请先建立 AI 索引。")
		}
	} else if semantic {
		v, err := func() ([1024]float32, error) {
			aiWaiting.Add(1)
			defer aiWaiting.Add(-1)
			select {
			case <-ctx.Done():
				return [1024]float32{}, ctx.Err()
			case aiSlot <- struct{}{}:
			}
			defer func() { <-aiSlot }()
			return chineseQuery(aiKitDir("chinese"), text)
		}()
		if err != nil {
			return nil, err
		}
		zh = aiQuantize(v[:])
	}
	var db *catDatabase
	if mode == "portrait" || semantic || mode == "similar" || mode == "best" || taste != nil && len(taste.votes) > 0 || activePortrait.Load() != nil {
		d, e := aiDB()
		if e != nil {
			return nil, e
		}
		db = d
		defer d.close()
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	var hits []aiHit
	proactive := proactiveQuery(mode)
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if vaultHidden(key) || exclude != nil && (*exclude)[key] {
			continue
		}
		c.mu.RLock()
		row := c.rows[key]
		if row == nil || row.Broken || row.AI == nil || row.AI.Version != aiVersion {
			c.mu.RUnlock()
			continue
		}
		r, fav := *row, c.favorites[key]
		c.mu.RUnlock()
		if feedbackBlocked(r.Digest) || sensitivePending(r.Digest) || mode == "portrait" && (r.HealthMark || portraitRisk(r.Path, r.AutoTags) || portraitRisk(r.Path, r.Tags)) {
			continue
		}
		p := tasteInterest(tasteFor(r.AutoTags), db, r.Digest, aiInterest(r.AutoTags, weights))
		if mode == "portrait" && portraitTag(r.AutoTags) {
			if ref := portraitReference.Load(); ref != nil {
				f, e := aiRead(db, r.Digest)
				var v [512]int8
				if e == nil && aiUnpack(f.Vision, v[:]) {
					p = portraitBlend(r.Digest, r.AutoTags, p, ref.similarity(v))
				}
			}
		}
		p = dnaMatch(r.Digest, r.AutoTags, p)
		basePreference := p
		prediction := taste6Score(r.Digest, r.AutoTags, *r.AI, p)
		score := prediction.Total
		p = prediction.Personal
		scores[max(0, min(100, score))]++
		total++
		if proactive && belowRecommendationFloor(r.Digest) {
			continue
		}
		if mode == "portrait" && !portraitTag(r.AutoTags) && !portraitTag(r.Tags) {
			continue
		}
		if !q.filter(&r, fav, score, p, now) {
			continue
		}
		if (mode == "like" || mode == "daily" || mode == "explore") && r.Snooze > now.Unix() {
			continue
		}
		switch mode {
		case "S+", "S", "A", "B", "C", "D":
			if aiGrade(score) != mode {
				continue
			}
		}
		var similarity float64
		rank := float64(prediction.rank(mode, r.Path, day, r.Plays))
		if mode == "portrait" {
			rank = float64(p*6 + score*3 + min(1, max(0, int(r.AI.People)-1))*10)
		}
		if mode == "similar" {
			if strings.EqualFold(text, r.Path) {
				continue
			}
			f, err := aiRead(db, r.Digest)
			if err != nil {
				return nil, err
			}
			var vec [512]int8
			if !aiUnpack(f.Vision, vec[:]) {
				continue
			}
			similarity = aiSimilarity(target, vec)
			rank = similarity
		} else if mode == "search" && q.exact == "" {
			matches := 0
			hay := strings.ToLower(filepath.Base(r.Path) + " " + strings.Join(r.Tags, " ") + " " + strings.Join(r.AutoTags, " "))
			for _, t := range q.terms {
				if strings.Contains(hay, strings.ToLower(t)) {
					matches++
				}
			}
			if strings.Contains(hay, q.query) && q.query != "" {
				matches += 2
			}
			if semantic && r.AI.HasChinese {
				f, e := aiRead(db, r.Digest)
				if e != nil {
					return nil, e
				}
				var vec [1024]int8
				if aiUnpack(f.Chinese, vec[:]) {
					similarity = aiCos(zh, vec[:])
				}
			} else if matches == 0 && q.query != "" && !q.visual.Active() && !(q.large || q.omitFav || q.notPlayedAfter != 0 || q.people || q.scene || q.liked || q.office || q.night || q.blue) && (len(q.terms) > 0 || !(q.clean || q.favorite || q.hd || q.wide || q.minimum > 0 || q.after != 0)) {
				continue
			}
			rank = similarity*1000 + float64(matches*14) + float64(score)/8
		}
		if q.liked {
			rank += float64(p) * 2
		}
		hits = append(hits, aiHit{match: portraitMatch(r.AutoTags, weights, p), fresh: portraitNovel(r.Plays, score, p), key: key, preference: basePreference, digest: r.Digest, hash: r.DHash, rank: rank, similarity: similarity})
	}
	slices.SortStableFunc(hits, func(a, b aiHit) int {
		if a.rank > b.rank {
			return -1
		}
		if a.rank < b.rank {
			return 1
		}
		return strings.Compare(a.key, b.key)
	})
	if mode == "like" || mode == "daily" {
		hits = portraitMix(hits, func(h aiHit) int { return h.match }, func(h aiHit) int { return h.fresh }, func(h *aiHit, source int) { h.source = source })
	}
	if auditTop {
		hits = hits[:min(100, len(hits))]
	}
	if mode == "best" {
		var err error
		hits, err = aiBest(ctx, db, hits)
		if err != nil {
			return nil, err
		}
	}
	switch mode {
	case "top1":
		hits = hits[:(len(hits)+99)/100]
	case "top100":
		hits = hits[:min(100, len(hits))]
	case "daily":
		hits = hits[:min(20, len(hits))]
	case "similar":
		hits = hits[:min(100, len(hits))]
	}
	// Materialize cards only after applying the requested rank cutoff.
	out := make([]aiCard, 0, len(hits))
	var ranks [101]int
	above := 0
	for i := 100; i >= 0; i-- {
		ranks[i] = 1 + above
		above += scores[i]
	}
	for _, hit := range hits {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		c.mu.RLock()
		r := c.rows[hit.key]
		if r == nil || r.AI == nil || r.Digest != hit.digest || feedbackBlocked(hit.digest) || proactive && belowRecommendationFloor(hit.digest) {
			c.mu.RUnlock()
			continue
		}
		snapshot := *r
		c.mu.RUnlock()
		card := aiMakeCard(&snapshot, hit.preference)
		card.Rank = ranks[min(100, max(0, card.Score))]
		card.Total = total
		card.TopPercent = float64((1000*card.Rank+max(1, total)-1)/max(1, total)) / 10
		card.Selection = tasteGrade(card.Rank, total)
		if mode == "elite" && !tasteTop(card.Rank, total, 1) || mode == "best5" && !tasteTop(card.Rank, total, 5) || mode == "best20" && !tasteTop(card.Rank, total, 20) {
			continue
		}
		if mode == "like" && card.Personal > 55 {
			if taste != nil && taste.votes[hit.digest] > 0 {
				card.Reason = "你曾选中过这张图 · " + card.Reason
			}
		}
		if mode == "explore" && snapshot.Plays == 0 {
			card.Reason = "还未播放 · " + card.Reason
		}
		if hit.source == 1 {
			card.Reason = "相近风格 · " + card.Reason
		} else if hit.source == 2 {
			card.Reason = "探索推荐 · " + card.Reason
		}
		if mode == "portrait" {
			card.Reason = "人像偏好优先 · " + card.Reason
		}
		if mode == "daily" {
			card.Reason = "今日精选 · " + card.Reason
		}
		card.Similarity = hit.similarity
		if hit.group > 1 {
			card.Reason = fmt.Sprintf("相似组 %d 张 · 评分最高", hit.group)
		}
		out = append(out, card)
	}
	return out, nil
}

// A dHash band only proposes candidates. Require agreement of visual
// embeddings before calling a non-identical image a variant.
func aiBest(ctx context.Context, db *catDatabase, hits []aiHit) ([]aiHit, error) {
	bins := map[uint32][]int{}
	exact := map[string]int{}
	counts := make([]int, len(hits))
	for i, h := range hits {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if j, ok := exact[h.digest]; ok {
			counts[j]++
			continue
		}
		rep := -1
		var query [512]int8
		loaded := false
		for b := uint32(0); b < 4 && rep < 0; b++ {
			k := b<<16 | uint32(uint16(h.hash>>(16*b)))
			for _, j := range bins[k] {
				if bits.OnesCount64(h.hash^hits[j].hash) > 8 {
					continue
				}
				if !loaded {
					f, e := aiRead(db, h.digest)
					if e != nil {
						return nil, e
					}
					loaded = aiUnpack(f.Vision, query[:])
					if !loaded {
						break
					}
				}
				var ref [512]int8
				f, e := aiRead(db, hits[j].digest)
				if e != nil {
					return nil, e
				}
				if aiUnpack(f.Vision, ref[:]) && aiSimilarity(query, ref) > .945 {
					rep = j
					break
				}
			}
		}
		if rep < 0 {
			rep = i
			for b := uint32(0); b < 4; b++ {
				k := b<<16 | uint32(uint16(h.hash>>(16*b)))
				if len(bins[k]) < 12 {
					bins[k] = append(bins[k], i)
				}
			}
		}
		exact[h.digest] = rep
		counts[rep]++
	}
	var out []aiHit
	for i, n := range counts {
		if n > 1 {
			hits[i].group = n
			out = append(out, hits[i])
		}
	}
	return out, nil
}

func aiSetTags(path string, tags []string) error {
	c := catalogLive.Load()
	if c == nil {
		return errors.New("图库未启动")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	row := c.rows[catKey(path)]
	if row == nil || c.db == nil || row.AI == nil {
		return errors.New("请先分析此图。")
	}
	next := *row
	next.AutoTags = nil
	for _, name := range tags {
		t := strings.TrimSpace(name)
		if t != "" && !slices.Contains(next.AutoTags, t) {
			next.AutoTags = append(next.AutoTags, t)
		}
	}
	if err := c.db.save(&next); err != nil {
		return err
	}
	*row = next
	c.revision.Add(1)
	return nil
}
func aiClearCache() error {
	return aiBegin(false, func(ctx context.Context, progress func(string)) (string, error) {
		select {
		case aiSlot <- struct{}{}:
			defer func() { <-aiSlot }()
		default:
			return "", errors.New("请先结束正在使用模型的任务。")
		}
		d, e := aiDB()
		if e != nil {
			return "", e
		}
		defer d.close()
		if err := clearClipTags(ctx); err != nil {
			return "", err
		}
		if e = d.query("DELETE FROM features", nil); e != nil {
			return "", e
		}
		if e = d.query("DROP TABLE IF EXISTS wf_rebuild", nil); e != nil {
			return "", e
		}
		if e = d.query("DROP TABLE IF EXISTS portrait_paths", nil); e != nil {
			return "", e
		}
		if e = portraitForgetSeed(); e != nil {
			return "", e
		}
		if e = d.query("VACUUM", nil); e != nil {
			return "", e
		}
		aiService.Lock()
		aiService.state.Indexed = 0
		aiService.conf.Auto = false
		aiService.conf.Resume = false
		aiService.dirty = true
		aiService.Unlock()
		return "已清理 AI 索引并关闭自动分析，原图和手动标签已保留。", nil
	})
}
