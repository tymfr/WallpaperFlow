package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const (
	orgAll     = "全部照片"
	orgNew     = "新增"
	orgReview  = "待评审"
	orgChosen  = "精选"
	orgFav     = "收藏"
	orgArchive = "归档"
	orgDup     = "重复候选"
	orgBest    = "系列最佳"
	orgSet     = "同系列"
	orgLow     = "画质复核"
	orgCleanup = "建议清理"
)

var orgStages = []string{orgNew, orgReview, orgChosen, orgFav, orgArchive}
var orgBaseGroups = []string{orgAll, orgNew, orgReview, orgChosen, orgFav, orgArchive, orgBest, orgSet, orgDup, orgLow, orgCleanup}

type orgPhoto struct {
	item                                           CatalogItem
	digest, stage, duplicate                       string
	score, keep, ranking                           int
	hash                                           uint64
	vector                                         catVector
	fav, protected, mark, series, best, cleanKnown bool
	issues, folders                                []string
}
type orgReport struct {
	photos                    []orgPhoto
	folders                   []string
	counts                    map[string]int
	duplicateSpace, poorSpace int64
	skipped                   int
	deep                      bool
	generation                uint64
	err                       error
}

func orgKey(path, digest string) string {
	sum := sha256.Sum256([]byte(catKey(path) + "\x00" + digest))
	return hex.EncodeToString(sum[:])
}
func orgSafe(x *orgPhoto) bool {
	return x != nil && x.item.Path != "" && !vaultHidden(x.item.Path) && !sensitivePending(x.digest) && !feedbackHeld(x.digest)
}
func orgStage(x *orgPhoto, stages map[string]string, now time.Time) string {
	if s := stages[orgKey(x.item.Path, x.digest)]; s != "" && s != orgFav && slices.Contains(orgStages, s) {
		return s
	}
	if x.fav {
		return orgFav
	}
	if x.item.Added >= now.AddDate(0, 0, -7).Unix() && x.item.Added <= now.Unix() {
		return orgNew
	}
	return orgReview
}
func orgChange(x *orgPhoto, stage string) error {
	if privateMode() || vaultLocked() || !orgSafe(x) || !slices.Contains(orgStages, stage) {
		return errors.New("请选择可访问的照片。")
	}
	r, ok := ratingSource(x.item.Path)
	if !ok || r.Digest != x.digest {
		return errors.New("索引已更新，请刷新后再试。")
	}
	b, e := loadAlbums()
	if e != nil {
		return e
	}
	if b.Stages == nil {
		b.Stages = map[string]string{}
	}
	key := orgKey(x.item.Path, x.digest)
	if stage == orgFav {
		if pathIndex(prefs.Favorites, x.item.Path) < 0 {
			if e = markFavorite(x.item.Path); e != nil {
				return e
			}
		}
		x.fav, x.protected = true, true
		delete(b.Stages, key)
	} else {
		b.Stages[key] = stage
	}
	if e = atomicJSON(dataPath("albums.json"), b); e != nil {
		return e
	}
	if albumsUI.window != 0 {
		albumsUI.data.Stages = b.Stages
	}
	x.stage = stage
	return nil
}

func orgFolders(r *catalogRow) []string {
	var names []string
	push := func(s string) {
		if !slices.Contains(names, s) {
			names = append(names, s)
		}
	}
	for _, tags := range [][]string{r.Tags, r.AutoTags} {
		for _, t := range tags {
			for _, g := range []string{"艺术风格", "内容主体", "色彩风格", "情绪氛围", "时间季节", "桌面用途"} {
				if !slices.Contains(aiGroups()[g], t) {
					continue
				}
				if g == "内容主体" {
					g = "场景与主体"
				}
				push(g + " · " + t)
				break
			}
		}
	}
	if r.Base != "" {
		push("色彩风格 · " + r.Base)
	}
	if r.Dominant != "" {
		for _, pair := range [][2]string{{"@blue", "蓝色"}, {"@green", "绿色"}, {"@red", "红色"}, {"@warm", "暖色"}, {"@cool", "冷色"}} {
			if albumFacet(pair[0], r.CatalogItem, time.Time{}) {
				push("色彩风格 · " + pair[1])
			}
		}
	}
	if r.Width > r.Height {
		push("画幅 · 横屏")
	} else if r.Height > r.Width {
		push("画幅 · 竖屏")
	}
	if len(r.AutoTags) == 0 {
		push("待补充标签")
	}
	return names
}
func (x *orgPhoto) groups() []string {
	out := []string{orgAll, x.stage}
	if x.fav && x.stage != orgFav {
		out = append(out, orgFav)
	}
	if x.best {
		out = append(out, orgBest)
	}
	if x.best || x.series {
		out = append(out, orgSet)
	}
	if x.duplicate != "" {
		out = append(out, orgDup, x.duplicate)
	}
	if len(x.issues) > 0 {
		out = append(out, orgLow)
		out = append(out, x.issues...)
	}
	if x.cleanable() {
		out = append(out, orgCleanup)
	}
	return append(out, x.folders...)
}
func (x *orgPhoto) cleanable() bool {
	return !x.protected && !x.fav && !x.best && x.stage != orgChosen && x.stage != orgArchive && (x.duplicate != "" || len(x.issues) > 0)
}
func (r *orgReport) summarize() {
	r.counts = map[string]int{}
	r.folders = slices.Clone(orgBaseGroups)
	r.duplicateSpace, r.poorSpace = 0, 0
	for i := range r.photos {
		x := &r.photos[i]
		for _, name := range x.groups() {
			r.counts[name]++
		}
		if x.cleanable() {
			if x.duplicate != "" {
				r.duplicateSpace += x.item.Size
			} else {
				r.poorSpace += x.item.Size
			}
		}
	}
	for name := range r.counts {
		if !slices.Contains(orgBaseGroups, name) {
			r.folders = append(r.folders, name)
		}
	}
	slices.Sort(r.folders[len(orgBaseGroups):])
}
func (x orgPhoto) rank() int {
	s := x.score
	if x.mark {
		s -= 15
	}
	if x.stage == orgChosen {
		s += 12
	}
	if x.stage == orgArchive || skipRecommendation(x.digest) {
		s -= 100
	}
	if x.protected || x.fav {
		s += 250
	}
	return s - 4*len(x.issues)
}
func orgInspect(ctx context.Context, c *localCatalog, deep bool, protected map[string]bool, stages map[string]string, progress *atomic.Int64) (report orgReport) {
	if c == nil {
		return orgReport{err: errors.New("图库未启动")}
	}
	report.deep = deep
	dna.RLock()
	report.generation = dna.generation
	dna.RUnlock()
	if deep {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		token, e := initGraphics()
		if e != nil {
			return orgReport{err: e}
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	now := time.Now()
	report.photos = make([]orgPhoto, 0, len(keys))
	for i, key := range keys {
		if e := ctx.Err(); e != nil {
			return orgReport{err: e}
		}
		progress.Store(int64(i))
		c.mu.RLock()
		row := c.rows[key]
		if row == nil || row.Broken || row.Digest == "" || row.Thumb == "" || vaultHidden(row.Path) || sensitivePending(row.Digest) || feedbackHeld(row.Digest) {
			c.mu.RUnlock()
			continue
		}
		r := *row
		x := orgPhoto{item: catItem(&r), vector: r.Vector, hash: r.DHash, digest: r.Digest, protected: protected[key], fav: c.favorites[key], score: r.Quality, keep: -1}
		c.mu.RUnlock()
		x.stage = orgStage(&x, stages, now)
		x.cleanKnown = r.HealthDetail != 0 || r.AI != nil
		if r.AI != nil {
			x.score = aiMix(*r.AI, aiAffinity(r.AutoTags))
		}
		x.score = personalizedScore(r.Digest, x.score)
		x.item.Score = float64(x.score) / 100
		x.folders = orgFolders(&r)
		x.mark = r.HealthMark || slices.Contains(r.AutoTags, "水印") || slices.Contains(r.Tags, "水印")
		if x.mark {
			x.issues = append(x.issues, "疑似水印")
		}
		if r.HealthDetail > 0 && r.HealthDetail <= 40 {
			x.issues = append(x.issues, "疑似模糊")
		}
		if portraitTag(r.Tags) || portraitTag(r.AutoTags) {
			if issue := orgEyeIssue(r.Digest, styleMerge(r.AutoTags, r.Tags)); issue != "" {
				x.issues = append(x.issues, issue)
			}
		}
		x.ranking = x.rank()
		report.photos = append(report.photos, x)
	}
	slices.SortStableFunc(report.photos, func(a, b orgPhoto) int {
		if d := b.ranking - a.ranking; d != 0 {
			return d
		}
		if d := b.item.Width*b.item.Height - a.item.Width*a.item.Height; d != 0 {
			return d
		}
		return strings.Compare(a.item.Path, b.item.Path)
	})
	var prints []orgPrint
	if deep {
		prints = make([]orgPrint, len(report.photos))
		for i := range report.photos {
			if e := ctx.Err(); e != nil {
				return orgReport{err: e}
			}
			x := &report.photos[i]
			progress.Store(int64(i + 1))
			if !orgSafe(x) || !privacyLocalPath(x.item.Thumb) {
				report.skipped++
				continue
			}
			im, _, _, e := catThumbnail(x.item.Thumb)
			if e != nil {
				report.skipped++
				continue
			}
			var clipped bool
			prints[i], clipped = orgFingerprint(im)
			if clipped {
				x.issues = append(x.issues, "疑似过曝")
			}
			if !x.cleanKnown {
				q := qualityAnalyze(im, renderSize{x.item.Width, x.item.Height}, nil, qualityDefaults)
				if q.Parts[1] < 40 {
					x.issues = append(x.issues, "疑似模糊")
				}
				if !x.mark && strings.Contains(q.Notes, "水印") {
					x.mark = true
					x.issues = append(x.issues, "疑似水印")
				}
				x.cleanKnown = true
			}
			if i%16 == 0 {
				time.Sleep(time.Duration(1+productLimit()*2) * time.Millisecond)
			}
		}
	}
	if e := orgGroups(ctx, report.photos, prints); e != nil {
		return orgReport{err: e}
	}
	report.summarize()
	return
}

type orgQuery struct {
	words []string
	rules []galleryRule
}

var orgNatural = strings.NewReplacer(
	"未归档", " @active ", "排除归档", " @active ", "未评分", " @unrated ", "已评分", " @rated ", "无重复", " @unique ", "未加收藏", " @unfav ",
	"无明显水印", " @clean ", "不要模糊", " @sharp ", "未播放过", "未播放", "收藏夹", "我的收藏", "只看", "", "帮我找一下", "", "帮我找", "", "搜索", "", "筛选出", "", "适合做桌面", "",
	"同组最佳", " @best ", "系列最佳", " @best ", "只留最佳", " @best ", "人像摄影", "人像", "人像写真", "人像", "汉服", " 汉服 ", "白衣", " 白衣 ", "水墨", " 水墨 ", "蓝色系", " 蓝色 ", "暖色系", " 暖色调 ", "冷色系", " 冷色调 ", "4K", "4k", "最近一周", "最近7天", "近一周", "最近7天", "最近一个月", "最近30天", "近一个月", "最近30天", "最近半年", "最近180天", "没有播过", "没播放过", "未播过", "未播放过", "不带水印", "无水印", "不含水印", "无水印", "分以上", "分以上 ", "且", " ", "、", " ", "，", " ", "并且", " ", "并", " ", "当中", " ")

func parseOrgQuery(text string) (orgQuery, error) {
	s := orgNatural.Replace(strings.TrimSpace(text))
	words, rules, e := galleryQuery(s)
	return orgQuery{words, rules}, e
}
func (q orgQuery) match(x *orgPhoto, now time.Time) bool {
	for _, r := range q.rules {
		if !r.matches(x.item) {
			return false
		}
	}
	var hay string
	for _, w := range q.words {
		var matched bool
		switch w {
		case "@active":
			matched = x.stage != orgArchive
		case "@unique":
			matched = x.duplicate == ""
		case "@clean":
			matched = x.cleanKnown && !x.mark
		case "@sharp":
			matched = x.cleanKnown && !slices.Contains(x.issues, "疑似模糊")
		case "@best":
			matched = x.best
		case "@rated", "@unrated":
			_, rated := personalRating(x.digest)
			matched = rated == (w == "@rated")
		case "@fav", "@unfav":
			matched = x.fav == (w == "@fav")
		case "@simple":
			matched = albumFacet(w, x.item, now) || slices.Contains(x.item.AutoTags, "极简")
		default:
			if strings.HasPrefix(w, "@") {
				matched = albumFacet(w, x.item, now)
			} else {
				if hay == "" {
					hay = strings.ToLower(filepath.Base(x.item.Path) + " " + strings.Join(x.groups(), " ") + " " + strings.Join(x.item.AutoTags, " ") + " " + strings.Join(x.item.Tags, " ") + " " + x.item.Category)
				}
				matched = strings.Contains(hay, w)
			}
		}
		if !matched {
			return false
		}
	}
	return true
}
func (x orgPhoto) explain() string {
	labels := []string{x.stage}
	if x.best {
		labels = append(labels, "系列最佳")
	}
	if x.duplicate != "" {
		labels = append(labels, x.duplicate)
	} else if x.series {
		labels = append(labels, "同系列次选")
	}
	labels = append(labels, x.issues...)
	if portraitTag(x.item.AutoTags) || portraitTag(x.item.Tags) {
		if !orgEyesAvailable(x.digest) {
			labels = append(labels, "未授权或无眼睑数据，无法判断闭眼")
		}
	}
	if x.protected {
		labels = append(labels, "已保护")
	}
	return strings.Join(labels, " · ")
}
func (r orgReport) stats() string {
	return fmt.Sprintf("共 %d 张    重复候选 %d 张 · %s    画质复核 %d 张 · %s", len(r.photos), r.counts[orgDup], mib(r.duplicateSpace), r.counts[orgLow], mib(r.poorSpace))
}
