package desktop

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

type scoreFacets uint32

const (
	scoreUnrated scoreFacets = 1 << iota
	scoreFavorite
	scorePortrait
	score4K
	scoreWide
	scoreMonth
	scoreUnseen
	scoreUndervalued
	scoreOvervalued
	scoreDisagree
	scoreUncertain
	scoreFit
	scoreLimit
)

func scoreFacetLabels() []string {
	return []string{
		iqText("还没有我评", "No personal rating"), iqText("已收藏", "Favorite"), iqText("人像", "Portrait"), iqText("4K 及以上", "4K or larger"), iqText("横屏", "Landscape"), iqText("最近一个月入库", "Added this month"), iqText("未播放过", "Never shown"),
		iqText("可能低估 · AI < 60 且收藏或我评 ≥ 80", "AI < 60 and favorite or rated 80+"),
		iqText("可能高估 · AI ≥ 80 且排除或负反馈", "AI 80+ and excluded or negative feedback"),
		iqText("分歧 · 我评与 AI 相差至少 20 分", "Rating differs by 20+"),
		iqText("低置信 · 个人模型置信度 < 50", "Trained model confidence < 50"),
		iqText("桌面适配度 ≥ 80", "Desktop fit 80+"),
	}
}
func (flags scoreFacets) matches(r *catalogRow, s reviewScore, now time.Time) bool {
	if flags == 0 {
		return true
	}
	if flags&scoreUnrated != 0 && s.mine >= 0 || flags&scoreUnseen != 0 && r.Plays != 0 {
		return false
	}
	if flags&scoreUndervalued != 0 && (s.ai < 0 || s.ai >= 60 || s.mine < 80 && pathIndex(prefs.Favorites, r.Path) < 0) {
		return false
	}
	if flags&scoreOvervalued != 0 && (s.ai < 80 || pathIndex(prefs.Excluded, r.Path) < 0 && !feedbackBlocked(r.Digest) && !slices.ContainsFunc(r.Feedback[:], func(v int) bool { return v <= -2 })) {
		return false
	}
	if flags&scoreDisagree != 0 && (s.ai < 0 || s.mine < 0 || max(s.ai-s.mine, s.mine-s.ai) < 20) {
		return false
	}
	if flags&scoreUncertain != 0 {
		if r.AI == nil || r.AI.Version != aiVersion {
			return false
		}
		v := taste6Score(r.Digest, r.AutoTags, *r.AI, 50)
		if !v.Trained || v.Confidence >= 50 {
			return false
		}
	}
	if flags&scoreFit != 0 && (r.AI == nil || r.AI.Version != aiVersion || r.AI.Fit < 80) {
		return false
	}
	for i, k := range [...]string{"@fav", "@portrait", "@4k", "@wide", "@month"} {
		if flags&(scoreFavorite<<i) != 0 && !albumFacet(k, r.CatalogItem, now) {
			return false
		}
	}
	return true
}

const scoreAlbumPrefix = "@score:"

func scoreAlbumRule(f scoreFilter, flags scoreFacets) string {
	return fmt.Sprintf("%s%d:%d:%d:%d", scoreAlbumPrefix, f.mode, f.min, f.max, flags)
}
func scoreAlbumMatch(raw string, item CatalogItem, now time.Time) bool {
	p := strings.Split(raw, ":")
	if len(p) != 4 {
		return false
	}
	var n [4]int
	for i, k := range p {
		val, e := strconv.Atoi(k)
		if e != nil || val < 0 {
			return false
		}
		n[i] = val
	}
	if n[0] > byManual85 || n[1] > n[2] || n[2] > 100 || n[3] >= int(scoreLimit) {
		return false
	}
	f := scoreFilter{mode: n[0], min: n[1], max: n[2]}
	r, ok := scoreRow(item.Path)
	if !ok || r.Broken || sensitivePending(r.Digest) || vaultHidden(item.Path) {
		return false
	}
	s := rowScore(&r)
	_, match := f.metric(&r, s)
	return match && scoreFacets(n[3]).matches(&r, s, now)
}

var scoreBands = [7][2]int{{90, 100}, {80, 89}, {70, 79}, {60, 69}, {40, 59}, {0, 39}, {-1, -1}}

func scoreBand(n int) int {
	for i, ab := range scoreBands {
		if n >= ab[0] && n <= ab[1] {
			return i
		}
	}
	return len(scoreBands) - 1
}

const (
	cleanOff = iota
	cleanNear
	cleanExact
	cleanBlur
	cleanExposure
	cleanLow
	cleanWatermark
	cleanPoster
	cleanBroken
)

func cleanLabels() []string {
	return []string{iqText("退出清理", "Leave cleanup"), iqText("相似组 · 含重复", "Similar sets"), iqText("完全重复组", "Identical copies"), iqText("疑似模糊", "Possible blur"), iqText("整体过亮或过暗", "Very bright or dark"), iqText("不足 1080p", "Below 1080p"), iqText("疑似水印", "Possible watermark"), iqText("截图、广告或海报标签", "Screenshots, ads or posters"), iqText("无法解码 · 只读", "Unreadable · read-only")}
}

func cleanMatches(r *catalogRow, mode int) bool {
	switch mode {
	case cleanNear, cleanExact, cleanOff:
		return !r.Broken
	case cleanBroken:
		return r.Broken
	case cleanBlur:
		return r.HealthDetail > 0 && r.HealthDetail <= 40 || r.AI != nil && r.AI.Version == aiVersion && r.AI.Technical < 35
	case cleanExposure:
		return r.Width > 0 && r.Height > 0 && (r.Brightness < .09 || r.Brightness > .91)
	case cleanLow:
		return r.Width > 0 && r.Height > 0 && !albumFacet("@hd", r.CatalogItem, time.Time{})
	case cleanWatermark:
		return r.HealthMark || slices.Contains(r.Tags, "水印") || slices.Contains(r.AutoTags, "水印")
	case cleanPoster:
		t := strings.ToLower(strings.Join(r.Tags, " ") + " " + strings.Join(r.AutoTags, " ") + " " + r.Category)
		for _, s := range []string{"截图", "截屏", "海报", "广告", "screenshot", "poster", "advertisement"} {
			if strings.Contains(t, s) {
				return true
			}
		}
	}
	return false
}
func groupKey(it scoreEntry, mode int) string {
	if mode == cleanExact {
		return it.record.Digest
	}
	if it.item.SimilarTo != "" {
		return it.item.SimilarTo
	}
	if it.item.DuplicateOf != "" {
		return it.item.DuplicateOf
	}
	return it.item.Path
}

// Group edges come from the library's perceptual index. Only include visible
// members. Prefer explicit ratings, then desktop quality, then resolution.
func scoreGroups(rows []scoreEntry, mode int) []scoreEntry {
	groups := make(map[string][]int)
	for i, it := range rows {
		if key := groupKey(it, mode); key != "" {
			groups[key] = append(groups[key], i)
		}
	}
	var out []scoreEntry
	for _, it := range rows {
		k := groupKey(it, mode)
		idx := groups[k]
		if len(idx) < 2 {
			continue
		}
		delete(groups, k)
		rank := func(it scoreEntry) int {
			v := it.score.effective()
			if v < 0 {
				v = it.item.Quality
			}
			return 4*v + it.item.Quality
		}
		slices.SortStableFunc(idx, func(a, b int) int {
			if d := rank(rows[b]) - rank(rows[a]); d != 0 {
				return d
			}
			x, y := rows[a].item, rows[b].item
			if x.Width*x.Height > y.Width*y.Height {
				return -1
			}
			if x.Width*x.Height < y.Width*y.Height {
				return 1
			}
			return strings.Compare(x.Path, y.Path)
		})
		for _, i := range idx {
			out = append(out, rows[i])
		}
	}
	return out
}
