package desktop

import (
	"cmp"
	"errors"
	"hash/crc32"
	"photo-rotator/internal/intent"
	"slices"
	"time"
)

const salonPrefix = "@curator:"

type salonTheme struct {
	id, zh, en, detail, detailEN string
	facets                       []string
}

var salonThemes = []salonTheme{
	{"street", "人间烟火", "Street stories", "街拍、街景与城市日常", "People, streets and city life", []string{"street", "streetview", "skyline"}},
	{"east", "东方美学", "Eastern aesthetics", "古风、民族服饰和传统建筑", "Period dress, folk culture and temples", []string{"costume", "ethnic", "temple"}},
	{"light", "光影之间", "Light and shadow", "侧光、逆光、黑白与黄昏", "Side light, backlight, monochrome and twilight", []string{"sidelit", "backlit", "mono", "gold"}},
	{"jade", "青绿山水", "Blue and green", "山林湖海中的青绿主色", "Landscapes in blue and green", []string{"nature", "mountain", "lake", "forest", "sea"}},
	{"summer", "夏日限定", "Summer light", "明亮的海边、花卉与清新画面", "Bright seascapes, flowers and airy scenes", []string{"sea", "flower", "fresh"}},
	{"heart", "心动时刻", "Personal picks", "收藏、高分和契合你偏好的作品", "Favorites, high ratings and taste matches", nil},
	{"month", "本月值得回看的 30 张", "Month in pictures", "本月入库或播放过的照片", "Added or displayed this month", nil},
}

func salonThemeFor(id string) (salonTheme, bool) {
	for _, v := range salonThemes {
		if v.id == id {
			return v, true
		}
	}
	return salonTheme{}, false
}

func (t salonTheme) match(it CatalogItem, now time.Time, liked bool, score, interest int) bool {
	switch t.id {
	case "heart":
		return liked || score >= 90 || interest >= 65
	case "month":
		start := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location()).Unix()
		in := func(ts int64) bool { return ts >= start && ts <= now.Unix() }
		return in(it.Added) || in(it.LastPlayed)
	}
	im := intentImage(it)
	if t.id == "jade" && !im.Has(intent.Lookup["green"]) && !im.Has(intent.Lookup["blue"]) {
		return false
	}
	if t.id == "summer" && it.Brightness < .42 {
		return false
	}
	for _, f := range t.facets {
		if im.Has(intent.Lookup[f]) {
			return true
		}
	}
	return false
}

type salonCandidate struct {
	item   CatalogItem
	rank   int
	family string
}

// A bounded shortlist gives one place to each burst. A weekly, deterministic
// variation changes discovery picks without reshuffling a set on every repaint.
func curatedAlbum(items []CatalogItem, id string, now time.Time) []CatalogItem {
	t, ok := salonThemeFor(id)
	if !ok || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	profile := aiProfile()
	fav, blocked := map[string]bool{}, map[string]bool{}
	for _, p := range prefs.Favorites {
		fav[catKey(p)] = true
	}
	for _, p := range prefs.Excluded {
		blocked[catKey(p)] = true
	}
	week := uint32((now.Unix()/86400 + 3) / 7)
	list := make([]salonCandidate, 0, 31)
	less := func(a, b salonCandidate) int {
		if a.rank != b.rank {
			return cmp.Compare(b.rank, a.rank)
		}
		return cmp.Compare(a.item.Path, b.item.Path)
	}
	c := catalogLive.Load()
	for _, it := range items {
		key := catKey(it.Path)
		if it.Path == "" || it.Broken || blocked[key] || vaultHidden(it.Path) || favorOnly() && !fav[key] {
			continue
		}
		digest := ""
		quality := it.Quality
		interest := aiInterest(it.AutoTags, profile)
		if len(it.Tags) > 0 {
			interest = max(interest, aiInterest(it.Tags, profile))
		}
		if c != nil {
			c.mu.RLock()
			if r := c.rows[key]; r != nil {
				digest = r.Digest
				if r.AI != nil && r.AI.Version == aiVersion {
					quality = (quality + r.AI.Aesthetic) / 2
				}
			}
			c.mu.RUnlock()
		}
		if digest != "" && (skipRecommendation(digest) || sensitivePending(digest)) {
			continue
		}
		personal := -1
		if r, ok := personalRating(digest); ok {
			personal = r.Score
			quality = personal
			interest = personal
		}
		if !t.match(it, now, fav[key], personal, interest) {
			continue
		}
		base := quality*6 + interest*4
		if fav[key] {
			base += 90
		}
		if it.Plays == 0 {
			base += 25
		}
		x := crc32.ChecksumIEEE([]byte(key)) ^ (week * 0x9e3779b1)
		x = (x ^ (x >> 16)) * 0x45d9f3b
		rank := base + int((x^(x>>16))%80)
		if len(list) == 30 && rank < list[29].rank {
			continue
		}
		family := key
		if it.SimilarTo != "" {
			family = catKey(it.SimilarTo)
		} else if it.DuplicateOf != "" {
			family = catKey(it.DuplicateOf)
		}
		a := salonCandidate{it, rank, family}
		if i := slices.IndexFunc(list, func(b salonCandidate) bool { return a.family == b.family }); i >= 0 {
			if less(list[i], a) <= 0 {
				continue
			}
			list = slices.Delete(list, i, i+1)
		}
		i, _ := slices.BinarySearchFunc(list, a, less)
		if i < 30 {
			list = slices.Insert(list, i, a)
			list = list[:min(len(list), 30)]
		}
	}
	out := make([]CatalogItem, len(list))
	for i, x := range list {
		out[i] = x.item
	}
	return out
}

func saveSalonTheme(theme salonTheme, play bool) error {
	if privateMode() || !vaultGalleryAllowed() {
		return errLocalOnly
	}
	if albumsUI.window != 0 {
		return errors.New(iqText("请先保存并关闭相册编辑器。", "Save and close the album editor first."))
	}
	b, e := loadAlbums()
	if e != nil {
		return e
	}
	query := salonPrefix + theme.id
	i := slices.IndexFunc(b.Albums, func(a album) bool { return a.Query == query })
	if i < 0 {
		if e = b.save(-1, album{Name: iqText("策展 · ", "Curated · ") + iqText(theme.zh, theme.en), Query: query}); e != nil {
			return e
		}
		i = len(b.Albums) - 1
	}
	if play {
		return b.play(i)
	}
	return nil
}
