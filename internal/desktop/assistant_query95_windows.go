package desktop

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"photo-rotator/internal/intent"
)

var (
	assistPerson95   = regexp.MustCompile("(?:人物|人名|姓名)(?:为|是)?[「“\"]([^”」\"]{1,40})[」”\"]|(?:人物|人名|姓名)[：:]([^ ，,。]+)")
	assistScore95    = regexp.MustCompile("(ai评分|ai分|我的评分|本人评分|我评分|评分|质量|画质)(大于等于|小于等于|不低于|不高于|低于|少于|小于|高于|大于|超过|至少|达到|在|>=|<=|≥|≤|<|>|=)?([0-9]{1,3})分?(及以上|以上|以下)?")
	assistTime95     = regexp.MustCompile("(?:在)?([12][0-9]{3})年(?:([0-9]{1,2})月)?(?:拍摄|拍的)")
	assistNo95       = errors.New("请只使用已支持的条件。试试「最近30天新增的横屏风景，AI评分至少80」。")
	assistConflict95 = errors.New("这些条件有冲突，请检查评分范围、时间、用途和操作。")
)

type assistRange95 struct {
	low, high int
	set       bool
}
type assistQuery95 struct {
	side, days                   int
	warm                         bool
	person, captured, action     string
	similar, phone, print, learn bool
	score                        [3]assistRange95
	facets                       []string
	rules                        []galleryRule
	labels                       []string
}

func parseAssistant95(input string, now time.Time) (assistQuery95, error) {
	var q assistQuery95
	s := strings.ToLower(strings.TrimSpace(input))
	if s == "" || len(s) > 1024 {
		return q, assistNo95
	}
	if m := assistPerson95.FindAllStringSubmatch(s, -1); len(m) > 1 {
		return q, assistConflict95
	} else if len(m) == 1 {
		q.person = strings.TrimSpace(m[0][1] + m[0][2])
		if q.person == "" {
			return q, assistNo95
		}
		q.labels = append(q.labels, "已确认人物「"+q.person+"」")
		s = strings.Replace(s, m[0][0], "", 1)
	}
	s = strings.ReplaceAll(s, " ", "")
	for _, phrase := range []string{"创建相册", "建立相册", "建相册", "开始轮换", "用于轮换", "应用轮换", "清理复核", "智能清理", "清理"} {
		if !strings.Contains(s, phrase) {
			continue
		}
		if q.action != "" {
			return q, assistConflict95
		}
		q.action = phrase
		s = strings.Replace(s, phrase, "", 1)
	}
	var extraErr error
	s, extraErr = q.extras105(s)
	if extraErr != nil {
		return q, extraErr
	}
	for _, phrase := range []string{"与当前壁纸相似", "跟当前壁纸相似", "和当前壁纸相似", "跟这张图相似", "和这张图相似", "相似图片", "相似照片", "相似图"} {
		if strings.Contains(s, phrase) {
			q.similar = true
			q.labels = append(q.labels, "与当前壁纸画面相似")
			s = strings.Replace(s, phrase, "", 1)
			break
		}
	}
	if strings.Contains(s, "摄影学习") {
		q.learn = true
		q.labels = append(q.labels, "摄影学习 · 有机身记录")
		s = strings.NewReplacer("适合摄影学习", "", "摄影学习", "").Replace(s)
	}
	for _, t := range []string{"适合手机壁纸", "适合做手机壁纸", "手机壁纸", "适合手机", "打印收藏", "适合打印"} {
		if !strings.Contains(s, t) {
			continue
		}
		if strings.Contains(t, "手机") {
			q.phone = true
			q.labels = append(q.labels, "手机竖屏 ≥1080×1920")
		} else {
			q.print = true
			q.labels = append(q.labels, "打印 ≥2400×3600")
		}
		s = strings.Replace(s, t, "", 1)
	}
	s = strings.NewReplacer("适合做电脑桌面", "适合桌面", "适合做桌面壁纸", "适合桌面", "适合桌面壁纸", "适合桌面", "桌面壁纸", "适合桌面", "适合双屏", "双屏", "我的收藏", "收藏", "给我找出", "找出", "请帮我找出", "找出", "帮我找出", "找出", "帮我找", "找出", "帮我筛选", "筛选", "找一些", "找出", "找一张", "找出", "新增的", "新增", "高分", "ai评分至少80", "低分", "ai评分低于60").Replace(s)
	for _, m := range assistScore95.FindAllStringSubmatch(s, -1) {
		k := 0
		if strings.HasPrefix(m[1], "我") || m[1] == "本人评分" {
			k = 1
		} else if m[1] == "质量" || m[1] == "画质" {
			k = 2
		}
		a := q.score[k]
		if !a.set {
			a.high = 100
			a.set = true
		}
		n, _ := strconv.Atoi(m[3])
		if n > 100 {
			return q, assistNo95
		}
		op := m[2]
		if m[4] != "" && op != "" && op != "在" {
			return q, assistConflict95
		}
		if m[4] == "以下" {
			op = "<="
		}
		switch op {
		case "低于", "小于", "少于", "<":
			a.high = min(a.high, n-1)
		case "<=", "小于等于", "≤", "不高于":
			a.high = min(a.high, n)
		case ">", "高于", "大于", "超过":
			a.low = max(a.low, n+1)
		case "=":
			a.low = max(a.low, n)
			a.high = min(a.high, n)
		default:
			a.low = max(a.low, n)
		}
		if a.low > a.high {
			return q, assistConflict95
		}
		q.score[k] = a
	}
	s = assistScore95.ReplaceAllString(s, "")
	for i, r := range q.score {
		if r.set {
			q.labels = append(q.labels, fmt.Sprintf("%s %d–%d", []string{"AI 评分", "本人评分", "画质"}[i], r.low, r.high))
		}
	}
	s = strings.NewReplacer("去年拍摄", fmt.Sprintf("%d年拍摄", now.Year()-1), "今年拍摄", fmt.Sprintf("%d年拍摄", now.Year())).Replace(s)
	if m := assistTime95.FindAllStringSubmatch(s, -1); len(m) > 1 {
		return q, assistConflict95
	} else if len(m) == 1 {
		q.captured = m[0][1]
		if m[0][2] != "" {
			n, _ := strconv.Atoi(m[0][2])
			if n < 1 || n > 12 {
				return q, assistNo95
			}
			q.captured += fmt.Sprintf("-%02d", n)
		}
		q.labels = append(q.labels, "拍摄于 "+q.captured)
		s = strings.Replace(s, m[0][0], "", 1)
	}
	// Do not let the generic parser discard commands or the time word 今天.
	if strings.Contains(s, "今天") || strings.Contains(s, "分析") || strings.Contains(s, "创建") || strings.Contains(s, "建立") || strings.Contains(s, "生成") {
		return q, assistNo95
	}
	s = strings.Trim(s, "，。、!！,")
	if q.action != "" {
		s = strings.TrimSuffix(strings.TrimRight(s, "，,。"), "并")
	}
	if len(q.labels) > 0 && strings.Trim(strings.NewReplacer("找出", "", "查找", "", "帮我", "", "筛选", "", "照片", "", "图片", "", "作品", "", "并且", "", "壁纸", "").Replace(s), "和与的，。、,并且") == "" {
		s = ""
	}
	if s != "" {
		plan, e := intent.Parse(s)
		if e != nil || plan.Album || plan.Report {
			return q, assistNo95
		}
		var err error
		q.facets, q.rules, err = galleryQuery(plan.Query())
		if err != nil {
			return q, err
		}
		for _, x := range q.facets {
			if id, ok := strings.CutPrefix(x, "@i:"); ok {
				q.labels = append(q.labels, intent.Lookup[id].ZH)
			} else if n, ok := strings.CutPrefix(x, "@new-"); ok {
				q.labels = append(q.labels, "近"+n+"天入库")
			} else if n, ok := strings.CutPrefix(x, "@months-"); ok {
				q.labels = append(q.labels, "近"+n+"个月入库")
			} else {
				return q, assistNo95
			}
		}
		for _, r := range q.rules {
			label := map[string]string{"width": "宽", "height": "高", "quality": "画质"}[r.field]
			if label == "" {
				return q, assistNo95
			}
			q.labels = append(q.labels, fmt.Sprintf("%s%s%.0f", label, r.op, r.value))
		}
	}
	if len(q.labels) == 0 {
		return q, assistNo95
	}
	if q.phone || slices.Contains(q.facets, "@i:tall") {
		for _, x := range []string{"@i:wide", "@i:desktop", "@i:dual", "@i:ultra"} {
			if slices.Contains(q.facets, x) {
				return q, assistConflict95
			}
		}
	}
	return q, nil
}

type assistantScan95 struct {
	query            assistQuery95
	reference        *catalogRow
	names, favorites map[string]bool
	now              time.Time
}

func (a assistantScan95) matches(r *catalogRow) bool {
	q := a.query
	if r == nil || r.Path == "" || r.Broken || r.Digest == "" || vaultHidden(r.Path) || sensitivePending(r.Digest) {
		return false
	}
	if !space105(r.Vector, q.side) || q.warm && directorRank105(r, 3) < 12 || q.days > 0 && r.LastPlayed > a.now.Unix()-int64(q.days)*86400 {
		return false
	}
	if q.person != "" && !a.names[catKey(r.Path)] {
		return false
	}
	if q.similar && (a.reference == nil || r.Digest == a.reference.Digest || r.Width <= 0 || r.Height <= 0 || catDistance(a.reference, r) > .18) {
		return false
	}
	if q.learn && strings.TrimSpace(r.Camera) == "" {
		return false
	}
	if q.phone && (r.Width < 1080 || r.Height < 1920 || r.Width >= r.Height) || q.print && (min(r.Width, r.Height) < 2400 || max(r.Width, r.Height) < 3600) {
		return false
	}
	if q.captured != "" {
		month, _ := shotMonth95(r.Captured)
		if !strings.HasPrefix(month, q.captured) {
			return false
		}
	}
	var score reviewScore
	if q.score[0].set || q.score[1].set {
		score = rowScore(r)
	}
	for i, n := range [...]int{score.ai, score.mine, r.Quality} {
		band := q.score[i]
		if band.set && (n < band.low || n > band.high) {
			return false
		}
	}
	for _, rule := range q.rules {
		if !rule.matches(r.CatalogItem) {
			return false
		}
	}
	for _, f := range q.facets {
		id, ok := strings.CutPrefix(f, "@i:")
		if !ok {
			if !albumFacet(f, r.CatalogItem, a.now) {
				return false
			}
			continue
		}
		if answer, exists := r.FacetEdits[id]; exists {
			if !answer {
				return false
			}
			continue
		}
		switch id {
		case "liked":
			if !a.favorites[catKey(r.Path)] {
				if mark, ok := personalRating(r.Digest); !ok || mark.Score < 90 {
					return false
				}
			}
		case "clean":
			if slices.Contains(r.Tags, "水印") || slices.Contains(r.AutoTags, "水印") || r.HealthMark || r.HealthDetail == 0 && r.AI == nil || r.AI != nil && r.AI.Clean < 55 {
				return false
			}
		case "unique":
			if r.DuplicateOf != "" || r.SimilarTo != "" {
				return false
			}
		case "portrait":
			if !albumFacet("@portrait", r.CatalogItem, a.now) && !intentImage(r.CatalogItem).Has(intent.Lookup[id]) {
				return false
			}
		default:
			if !intentImage(r.CatalogItem).Has(intent.Lookup[id]) {
				return false
			}
		}
	}
	return true
}

// Snapshot the UI-owned person and favorite lists before scanning. The
// catalog lock never spans preference scoring or disk access.
func (a assistantScan95) search(ctx context.Context, c *localCatalog) []galleryRef95 {
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	var refs []galleryRef95
	distance := map[string]float64{}
	for _, k := range keys {
		if ctx.Err() != nil {
			return nil
		}
		c.mu.RLock()
		r := c.rows[k]
		if r == nil {
			c.mu.RUnlock()
			continue
		}
		row := *r
		c.mu.RUnlock()
		if a.matches(&row) {
			if a.query.similar {
				distance[row.Path] = catDistance(a.reference, &row)
			}
			refs = append(refs, galleryRef95{row.Path, row.Digest})
		}
	}
	if a.query.similar {
		slices.SortStableFunc(refs, func(x, y galleryRef95) int {
			if distance[x.path] < distance[y.path] {
				return -1
			}
			if distance[x.path] > distance[y.path] {
				return 1
			}
			return 0
		})
	}
	return refs
}
