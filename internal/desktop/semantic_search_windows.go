package desktop

import (
	"cmp"
	"container/heap"
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"photo-rotator/internal/intent"
	"photo-rotator/internal/vision"
)

// The timestamp records a real favorite action. Never infer it from the
// capture date or the import date of a library made by an earlier release.
func favoriteDates(before preferences, next []string) map[string]int64 {
	old := make(map[string]bool, len(before.Favorites))
	for _, p := range before.Favorites {
		old[catKey(p)] = true
	}
	dates := map[string]int64{}
	now := time.Now().Unix()
	for _, p := range next {
		key := catKey(p)
		id := rotationPathID(key)
		if !old[key] {
			dates[id] = now
		} else if stamp := before.FavoriteTimes[id]; stamp > 0 {
			dates[id] = stamp
		}
	}
	if len(dates) == 0 {
		return nil
	}
	return dates
}

func semanticTextVector(ctx context.Context, text string) ([1024]float32, error) {
	aiWaiting.Add(1)
	defer aiWaiting.Add(-1)
	select {
	case <-ctx.Done():
		return [1024]float32{}, ctx.Err()
	case aiSlot <- struct{}{}:
	}
	defer func() { <-aiSlot }()
	if ctx.Err() != nil || aiPrivate.Load() {
		return [1024]float32{}, context.Canceled
	}
	return chineseQuery(aiKitDir("chinese"), text)
}

type semanticRequest struct {
	text, reference string
	level, limit    int
	pairs           bool
	dates           map[string]int64
	override        *string
}
type semanticResults struct {
	items                 []CatalogItem
	scores                []int
	ranked, unknown, nima int
	visual, imageVector   bool
	pairs                 bool
	rule                  string
}
type semanticHit struct {
	path, digest string
	rank         float64
}

func compareSemantic(a, b semanticHit) int {
	if c := cmp.Compare(a.rank, b.rank); c != 0 {
		return c
	}
	return strings.Compare(b.path, a.path)
}

type semanticTop []semanticHit

func (h semanticTop) Len() int           { return len(h) }
func (h semanticTop) Less(i, j int) bool { return compareSemantic(h[i], h[j]) < 0 }
func (h semanticTop) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *semanticTop) Push(x any)        { *h = append(*h, x.(semanticHit)) }
func (h *semanticTop) Pop() any          { v := (*h)[len(*h)-1]; *h = (*h)[:len(*h)-1]; return v }

type searchGate struct {
	terms   []string
	rules   []galleryRule
	profile map[string]int
	now     time.Time
}

func semanticGate(q string) (searchGate, error) {
	terms, rules, e := galleryQuery(q)
	if e != nil {
		return searchGate{}, e
	}
	for _, s := range terms {
		if s == "@fav" || s == "@fav6" || s == "@favyear" || s == "@unfav" {
			continue
		}
		if id, ok := strings.CutPrefix(s, "@i:"); ok {
			if _, exists := intent.Lookup[id]; exists {
				continue
			}
		}
		key, val, ok := strings.Cut(s, "-")
		n, err := strconv.Atoi(val)
		if !ok || err != nil || n < 0 || n > 25550 || !slices.Contains([]string{"@ai", "@mine", "@new", "@months"}, key) {
			return searchGate{}, errors.New("无法识别此硬条件，请检查规则。")
		}
	}
	return searchGate{terms, rules, aiProfile(), time.Now()}, nil
}
func (g searchGate) matches(r *catalogRow, fav bool, stamp int64) bool {
	for _, m := range g.rules {
		if !m.matchesProfile(r.CatalogItem, g.profile) {
			return false
		}
	}
	for _, s := range g.terms {
		switch s {
		case "@favyear":
			if !fav || stamp <= 0 || time.Unix(stamp, 0).In(g.now.Location()).Year() != g.now.Year()-1 {
				return false
			}
		case "@fav6":
			if !fav || stamp < intent.Since(g.now, 6).Unix() || stamp > g.now.Unix() {
				return false
			}
		case "@fav":
			if !fav {
				return false
			}
		case "@unfav":
			if fav {
				return false
			}
		case "@i:liked":
			if rating, ok := personalRating(r.Digest); !fav && (!ok || rating.Score < 90) {
				return false
			}
		case "@i:unique":
			if r.SimilarTo != "" || r.DuplicateOf != "" {
				return false
			}
		case "@i:clean":
			if r.HealthMark || r.HealthDetail == 0 && r.AI == nil || r.AI != nil && r.AI.Clean < 55 || slices.Contains(r.Tags, "水印") || slices.Contains(r.AutoTags, "水印") {
				return false
			}
		default:
			if id, ok := strings.CutPrefix(s, "@i:"); ok {
				if !intentImage(r.CatalogItem).Has(intent.Lookup[id]) {
					return false
				}
				continue
			}
			key, v, _ := strings.Cut(s, "-")
			n, _ := strconv.Atoi(v)
			switch key {
			case "@new":
				if r.Added <= 0 || r.Added < g.now.AddDate(0, 0, -n).Unix() || r.Added > g.now.Unix() {
					return false
				}
			case "@months":
				if !intelligenceMonth(n, r.CatalogItem, g.now) {
					return false
				}
			case "@mine":
				if x, ok := personalRating(r.Digest); !ok || x.Score < n {
					return false
				}
			case "@ai":
				if r.AI == nil || r.AI.Version != aiVersion || aiMix(*r.AI, aiAffinity(r.AutoTags)) < n {
					return false
				}
			default:
				return false
			}
		}
	}
	return true
}
func semanticRow(c *localCatalog, key string) (catalogRow, bool, bool) {
	if hidden := aiExcluded.Load(); vaultHidden(key) || hidden != nil && (*hidden)[key] {
		return catalogRow{}, false, false
	}
	c.mu.RLock()
	r := c.rows[key]
	if r == nil || r.Broken {
		c.mu.RUnlock()
		return catalogRow{}, false, false
	}
	item, fav := *r, c.favorites[key]
	c.mu.RUnlock()
	ok := item.Path != "" && !sensitivePending(item.Digest) && !feedbackBlocked(item.Digest)
	return item, fav, ok
}

func semanticLibrary(ctx context.Context, q semanticRequest) (semanticResults, error) {
	var out semanticResults
	if ctx.Err() != nil || aiPrivate.Load() {
		return out, context.Canceled
	}
	c := catalogLive.Load()
	if c == nil {
		return out, errors.New("还没有图库，请先添加图片目录。")
	}
	parsed, e := intent.Describe(q.text)
	if e != nil {
		return out, errors.New("请只输入想找的画面和筛选条件。")
	}
	out.rule = parsed.Filter.Query()
	if q.override != nil {
		out.rule = strings.TrimSpace(*q.override)
	}
	out.pairs = q.pairs || parsed.Pairs
	out.visual = parsed.Visual != ""
	if parsed.Visual == "" && q.reference == "" && out.rule == "" && !out.pairs {
		return out, errors.New("请输入画面描述，或选择参考图。")
	}
	g, e := semanticGate(out.rule)
	if e != nil {
		return out, e
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	if len(keys) == 0 {
		return out, errors.New("图库索引尚未就绪，请稍后重试。")
	}
	var ref catalogRow
	var vec [512]int8
	var haveRef bool
	if q.reference != "" {
		var ok bool
		ref, _, ok = semanticRow(c, catKey(q.reference))
		if !ok {
			return out, errors.New("参考图不可用，请先从图库选择。")
		}
		if q.level > 0 && ref.AI != nil {
			vec, haveRef = aiPickVector(ref.Digest)
		}
	}
	var zh []int8
	if q.level > 0 && parsed.Visual != "" && visionMode() == vision.Auto && aiModelReady("chinese") {
		v, err := semanticTextVector(ctx, parsed.Visual)
		if err != nil {
			return out, err
		}
		zh = aiQuantize(v[:])
	}
	var db *catDatabase
	if zh != nil || haveRef {
		db, e = aiDB()
		if e != nil {
			return out, e
		}
		defer db.close()
	}
	var words []string
	if parsed.Visual != "" {
		for _, list := range aiGroups() {
			for _, w := range list {
				if len([]rune(w)) > 1 && strings.Contains(parsed.Visual, strings.ToLower(w)) {
					words = append(words, w)
				}
			}
		}
	}
	limit := q.limit
	if limit < 1 {
		limit = 200
	}
	limit = min(limit, 2000)
	if out.pairs {
		limit = max(limit, 400)
	}
	top := make(semanticTop, 0, limit)
	recent := slices.Contains(g.terms, "@fav6") || slices.Contains(g.terms, "@favyear")
	for _, key := range keys {
		if ctx.Err() != nil || aiPrivate.Load() || catalogLive.Load() != c {
			return semanticResults{}, context.Canceled
		}
		r, fav, ok := semanticRow(c, key)
		if !ok || q.reference != "" && (strings.EqualFold(q.reference, r.Path) || ref.Digest != "" && ref.Digest == r.Digest) {
			continue
		}
		var stamp int64
		if recent && fav {
			stamp = q.dates[rotationPathID(key)]
			if stamp == 0 {
				out.unknown++
			}
		}
		if !g.matches(&r, fav, stamp) {
			continue
		}
		// Lightweight mode never opens a model or the feature database.
		matches := 0
		if parsed.Visual != "" {
			im := intentImage(r.CatalogItem)
			for _, hint := range parsed.Hints {
				if im.Has(hint) {
					matches++
				}
			}
			for _, w := range words {
				if r.Category == w || r.Predicted == w || slices.Contains(r.AutoTags, w) || slices.Contains(r.Tags, w) {
					matches++
				}
			}
			if strings.Contains(strings.ToLower(filepath.Base(r.Path)), parsed.Visual) {
				matches += 2
			}
			for _, tags := range [][]string{r.Tags, r.AutoTags} {
				for _, tag := range tags {
					if tag != "" && strings.Contains(parsed.Visual, strings.ToLower(tag)) {
						matches++
						break
					}
				}
			}
		}
		var textScore, imgScore float64
		if q.reference != "" {
			imgScore = 1 - catDistance(&ref, &r)
		}
		if db != nil && r.AI != nil && r.AI.Version == aiVersion && (haveRef || zh != nil && r.AI.HasChinese) {
			f, err := aiRead(db, r.Digest)
			if err != nil {
				return out, err
			}
			var v [1024]int8
			if zh != nil && aiUnpack(f.Chinese, v[:]) {
				textScore = aiCos(zh, v[:])
				out.ranked++
			}
			if haveRef && aiUnpack(f.Vision, v[:512]) {
				imgScore = 0.25*imgScore + 0.75*aiCos(vec[:], v[:512])
				out.imageVector = true
			}
		}
		if parsed.Visual != "" && matches == 0 && textScore <= 0 {
			continue
		}
		rank := textScore*1000 + imgScore*240 + float64(min(5, matches)*14) + float64(r.Quality)/10
		if q.level == 2 && r.AI != nil && r.AI.Version == aiVersion {
			m := r.AI
			if m.HasNima {
				out.nima++
			}
			rank += float64(m.Technical+m.Fit+m.Composition+aiInterest(r.AutoTags, g.profile)) / 10
		}
		hit := semanticHit{key, r.Digest, rank}
		if len(top) < limit {
			heap.Push(&top, hit)
		} else if compareSemantic(hit, top[0]) > 0 {
			top[0] = hit
			heap.Fix(&top, 0)
		}
	}
	slices.SortFunc(top, func(a, b semanticHit) int { return compareSemantic(b, a) })
	var rows []catalogRow
	for _, hit := range top {
		if ctx.Err() != nil || aiPrivate.Load() || catalogLive.Load() != c {
			return semanticResults{}, context.Canceled
		}
		r, _, ok := semanticRow(c, hit.path)
		if ok && r.Digest == hit.digest {
			if !out.pairs {
				out.items = append(out.items, catItem(&r))
			} else {
				rows = append(rows, r)
			}
		}
	}
	if out.pairs {
		if err := out.pairRows(ctx, rows); err != nil {
			return semanticResults{}, err
		}
	}
	return out, nil
}

// Find complementary partners only in a bounded shortlist. Ratings determine
// anchor order, color and brightness determine its best unused partner.
func (out *semanticResults) pairRows(ctx context.Context, rows []catalogRow) error {
	used := map[string]bool{}
	identity := func(r catalogRow) string {
		if r.Digest != "" {
			return r.Digest
		}
		return r.Path
	}
	for i, a := range rows {
		if ctx.Err() != nil || aiPrivate.Load() {
			return context.Canceled
		}
		if used[identity(a)] {
			continue
		}
		pos, best := -1, -1
		for j := i + 1; j < len(rows); j++ {
			b := rows[j]
			if used[identity(b)] || identity(a) == identity(b) {
				continue
			}
			harmony := smartPairScore(pairHarmony, 1, &a, &b)
			score := (harmony*6 + a.Quality + b.Quality + linkScore(2, monitor{}, a.CatalogItem, b.CatalogItem)*2) / 10
			if score > best {
				pos, best = j, score
			}
		}
		if pos < 0 {
			break
		}
		used[identity(a)], used[identity(rows[pos])] = true, true
		out.items = append(out.items, catItem(&a), catItem(&rows[pos]))
		out.scores = append(out.scores, best)
		if len(out.scores) >= 20 {
			break
		}
	}
	return nil
}
