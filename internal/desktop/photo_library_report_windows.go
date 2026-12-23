package desktop

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"photo-rotator/internal/photolab"
	"photo-rotator/internal/preference"
)

type photoSample struct {
	Digest                   string
	EXIF                     photolab.EXIF
	Composition, Light, Tone string
}
type photoMember struct {
	path, digest, theme         string
	framing, environment, style string
	liked                       bool
	score                       int
	added                       int64
}
type photoReport struct {
	personal95   studyStats95
	Axes         []preference.Axis
	Signals      map[string]int
	Eligible     int
	Count, Liked int
	Stats        []photoStat
	Examples     []string
	Trend        []string
	examples     map[[2]string][]string
}
type photoStat struct {
	Group, Name                     string
	Count, Liked, Total, LikedTotal int
}

// Reports are immutable once published. Recompute on the worker when the
// user's explicit labels change, even if the catalogue files do not.
func photoLibraryReport() photoReport {
	l := photoServiceUI
	if privateMode() || !vaultGalleryAllowed() || l == nil {
		return photoReport{}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if !slices.Equal(l.favorites, prefs.Favorites) || !slices.Equal(l.excluded, prefs.Excluded) {
		l.favorites = slices.Clone(prefs.Favorites)
		l.excluded = slices.Clone(prefs.Excluded)
		l.refresh = true
		l.signal()
	}
	return l.report
}

// Only use actual labels, never substitute file names, EXIF exposure
// programs or an estimated subject box for a human or AI annotation.
var photoTags = sync.OnceValue(func() map[string]int {
	out := make(map[string]int)
	for _, s := range strings.Fields("近景人像 环境人像 特写 近景 半身 全身 中景 全景 远景 大远景") {
		out[s] = 1
	}
	for _, s := range strings.Fields("室内 户外 室外 棚拍 外景 街景 自然 山川 雪山 湖泊 河流 瀑布 海洋 海边 森林 草原 沙漠 田园 城市 街道 建筑 古建筑 城堡") {
		out[s] = 2
	}
	for _, s := range aiGroups()["艺术风格"] {
		if s != "摄影" {
			out[s] = 3
		}
	}
	return out
})

func (m *photoMember) readLabels(r *catalogRow) {
	groups := photoTags()
	for _, tags := range [][]string{r.Tags, r.AutoTags} {
		for _, tag := range tags {
			switch groups[tag] {
			case 1:
				if m.framing == "" {
					m.framing = tag
				}
			case 2:
				if m.environment == "" {
					m.environment = tag
				}
			case 3:
				if m.style == "" {
					m.style = tag
				}
			}
		}
	}
}
func photoLibraryExamples(group, name string) []string {
	report := photoLibraryReport()
	paths := report.Examples
	if group != "" {
		paths = report.examples[[2]string{group, name}]
	}
	return slices.DeleteFunc(slices.Clone(paths), vaultHidden)
}
func photoTheme(r *catalogRow) string {
	switch {
	case sceneHas(r, "人物", "人像", "肖像", "写真", "近景人像", "环境人像", "portrait"):
		return "人像"
	case sceneHas(r, "街头", "街拍", "纪实", "street"):
		return "街头纪实"
	case sceneHas(r, "风光", "自然", "山川", "海洋", "风景", "森林", "湖泊", "风景摄影", "landscape"):
		return "自然风光"
	case sceneHas(r, "城市", "建筑", "都市", "city"):
		return "城市建筑"
	case sceneHas(r, "星空", "夜景", "夜色", "日落", "晚霞", "night"):
		return "夜色暮光"
	case sceneHas(r, "动物", "宠物", "猫", "狗"):
		return "动物"
	case sceneHas(r, "花卉", "植物", "花朵", "花草", "微距"):
		return "花卉微距"
	case sceneHas(r, "美食", "静物"):
		return "静物美食"
	}
	return ""
}
func (l *photoService) collect(c *localCatalog) {
	l.catalog = c
	l.generation = 0
	l.indexReady = false
	clear(l.members)
	clear(l.rows)
	l.rows = l.rows[:0]
	if c == nil {
		return
	}
	l.mu.Lock()
	favorites, excluded := l.favorites, l.excluded
	l.mu.Unlock()
	stars, denied := make(map[string]bool, len(favorites)), make(map[string]bool, len(excluded))
	for _, p := range favorites {
		stars[catKey(p)] = true
	}
	for _, p := range excluded {
		denied[catKey(p)] = true
	}
	c.mu.RLock()
	l.generation = c.revision.Load()
	l.indexReady = l.generation != 0 && c.indexed >= c.total
	paths := slices.Clone(c.paths)
	c.mu.RUnlock()
	if l.members == nil {
		l.members = make(map[string]int, len(paths))
	}
	l.rows = slices.Grow(l.rows, len(paths))
	for i, k := range paths {
		if i%128 == 0 && l.ctx.Err() != nil {
			return
		}
		c.mu.RLock()
		r := c.rows[k]
		if r == nil || r.Broken || len(r.Digest) != 64 || denied[k] || vaultHidden(r.Path) || sensitivePending(r.Digest) {
			c.mu.RUnlock()
			continue
		}
		m := photoMember{path: r.Path, digest: r.Digest, liked: stars[k] || c.favorites[k], added: r.Added, theme: photoTheme(r)}
		m.readLabels(r)
		c.mu.RUnlock()
		if score, ok := personalRating(m.digest); ok {
			m.score = score.Score
			m.liked = m.liked || m.score >= 90
		}
		if index, ok := l.members[m.digest]; !ok {
			l.members[m.digest] = len(l.rows)
			l.rows = append(l.rows, m)
		} else if m.liked && !l.rows[index].liked {
			l.rows[index] = m
		}
	}
	slices.SortFunc(l.rows, func(a, b photoMember) int {
		if a.liked != b.liked {
			if a.liked {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(b.added, a.added), cmp.Compare(a.path, b.path))
	})
	for i := range l.rows {
		l.members[l.rows[i].digest] = i
	}
}

var photoGroups = []string{"构图", "光线", "色调", "题材", "焦距", "光圈", "机身", "镜头", "ISO", "快门", "景别", "环境", "风格"}

// Group identical numerical measurements before formatting; in a large
// catalogue most photos share a small set of focal lengths and exposures.
type photoNumeric struct{ values [4]map[float64]string }

func (n *photoNumeric) text(i int, v float64) string {
	if v <= 0 {
		return ""
	}
	if n.values[i] == nil {
		n.values[i] = map[float64]string{}
	}
	if s := n.values[i][v]; s != "" {
		return s
	}
	var s string
	switch i {
	case 0:
		s = fmt.Sprintf("%.4g mm", v)
	case 1:
		s = fmt.Sprintf("F%.3g", v)
	case 2:
		s = fmt.Sprintf("ISO %d", int(v))
	case 3:
		s = photolab.EXIF{Shutter: v}.ShutterText()
	}
	n.values[i][v] = s
	return s
}
func (s photoSample) labels(m photoMember, n *photoNumeric) [13]string {
	e := s.EXIF
	comp := s.Composition
	if comp == "特征不足" {
		comp = ""
	}
	return [13]string{comp, s.Light, s.Tone, m.theme, n.text(0, e.Focal), n.text(1, e.Aperture), e.Camera, e.Lens, n.text(2, float64(e.ISO)), n.text(3, e.Shutter), m.framing, m.environment, m.style}
}
func (l *photoService) makeReport() {
	out := photoReport{examples: map[[2]string][]string{}, Eligible: len(l.rows)}
	survey := preference.New(len(photoGroups), time.Now())
	var numbers photoNumeric
	months := map[int]photoStat{}
	tones := months15{}
	for _, m := range l.rows {
		if l.ctx.Err() != nil {
			return
		}
		row, ok := l.summaries[m.digest]
		if !ok || vaultHidden(m.path) || sensitivePending(m.digest) {
			continue
		}
		out.Count++
		if m.liked {
			out.Liked++
			if len(out.Examples) < 12 {
				out.Examples = append(out.Examples, m.path)
			}
		}
		if m.added > 0 {
			y, mm, _ := time.Unix(m.added, 0).Date()
			month := y*100 + int(mm)
			v := months[month]
			v.Count++
			if m.liked {
				v.Liked++
			}
			months[month] = v
			tones.add(month, row.Tone)
		}
		labels := row.labels(m, &numbers)
		if m.score > 90 {
			out.personal95.add(labels)
			if len(out.personal95.paths) < 12 {
				out.personal95.paths = append(out.personal95.paths, m.path)
			}
		}
		for i, name := range labels {
			if name == "" {
				continue
			}
			survey.Observe(i, name, m.liked, m.added)
			k := [2]string{photoGroups[i], name}
			if len(out.examples[k]) < 12 {
				out.examples[k] = append(out.examples[k], m.path)
			}
		}
	}
	for i, group := range photoGroups {
		a := survey.Axis(i)
		out.Axes = append(out.Axes, a)
		for _, e := range a.Entries {
			out.Stats = append(out.Stats, photoStat{Group: group, Name: e.Name, Count: e.N.All, Liked: e.N.Likes, Total: e.Total.All, LikedTotal: e.Total.Likes})
		}
	}
	if out.Liked >= 3 && out.Count-out.Liked >= 3 {
		out.Signals = make(map[string]int, out.Count)
		for _, m := range l.rows {
			if l.ctx.Err() != nil {
				return
			}
			row, ok := l.summaries[m.digest]
			if !ok || vaultHidden(m.path) || sensitivePending(m.digest) {
				continue
			}
			labels := row.labels(m, &numbers)
			out.Signals[m.digest] = survey.Signal(labels[:], []int{0, 1, 2, 3, 10, 11, 12})
		}
	}
	for month, stats := range months {
		out.Trend = append(out.Trend, fmt.Sprintf("%04d-%02d 入库 · 喜欢 %d / %d 张 · %.0f%%", month/100, month%100, stats.Liked, stats.Count, float64(stats.Liked)*100/float64(stats.Count))+tones.top(month))
	}
	slices.Sort(out.Trend)
	slices.Reverse(out.Trend)
	out.Trend = out.Trend[:min(12, len(out.Trend))]
	l.mu.Lock()
	l.report = out
	l.mu.Unlock()
}
