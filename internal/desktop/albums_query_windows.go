package desktop

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type album struct {
	Name, Query string
	Paths       []string
}
type albumBook struct {
	Stages  map[string]string `json:",omitempty"`
	Albums  []album
	Playing string
}

func albumDefaults() albumBook {
	return albumBook{Albums: []album{
		{Name: "我的最爱", Query: "我的收藏"},
		{Name: "最近七天新增", Query: "最近7天"},
		{Name: "4K 高清", Query: "4K"},
		{Name: "从未播放", Query: "plays=0"},
		{Name: "夜间壁纸", Query: "深色"},
		{Name: "高分壁纸", Query: "quality>=90"},
		{Name: "自然风景", Query: "风景"},
		{Name: "人像摄影", Query: "人像"},
		{Name: "城市夜景", Query: "城市 夜景"},
		{Name: "极简壁纸", Query: "极简"},
	}}
}
func loadAlbums() (albumBook, error) {
	b := albumDefaults()
	if err := readJSON("albums.json", &b); err != nil {
		return b, err
	}
	return b, nil
}
func (b *albumBook) save(index int, a album) error {
	a.Name = strings.TrimSpace(a.Name)
	a.Query = strings.TrimSpace(a.Query)
	if a.Name == "" || len([]rune(a.Name)) > 64 || strings.ContainsAny(a.Name, "\r\n\x00") {
		return fmt.Errorf("请填写 1 至 64 个字符的相册名称。")
	}
	if strings.HasPrefix(a.Query, assistPrefix105) {
		if _, e := rule105(a.Query, time.Now()); e != nil {
			return e
		}
	} else if _, _, err := galleryQuery(a.Query); err != nil {
		return err
	}
	next := albumBook{Albums: slices.Clone(b.Albums), Playing: b.Playing, Stages: b.Stages}
	for i, prior := range b.Albums {
		if i != index && strings.EqualFold(prior.Name, a.Name) {
			return fmt.Errorf("已存在同名相册。")
		}
	}
	if index == -1 {
		next.Albums = append(next.Albums, a)
	} else if index >= 0 && index < len(next.Albums) {
		if next.Playing == next.Albums[index].Name {
			next.Playing = a.Name
		}
		next.Albums[index] = a
	} else {
		return fmt.Errorf("请选择相册。")
	}
	if err := atomicJSON(dataPath("albums.json"), next); err != nil {
		return err
	}
	*b = next
	return nil
}
func (b *albumBook) remove(index int) error {
	if index < 0 || index >= len(b.Albums) {
		return fmt.Errorf("请选择相册。")
	}
	next := albumBook{Albums: slices.Delete(slices.Clone(b.Albums), index, index+1), Playing: b.Playing, Stages: b.Stages}
	if next.Playing == b.Albums[index].Name {
		next.Playing = ""
	}
	if err := atomicJSON(dataPath("albums.json"), next); err != nil {
		return err
	}
	*b = next
	return nil
}
func (b *albumBook) toggle(index int, path string) error {
	if index < 0 || index >= len(b.Albums) || path == "" {
		return fmt.Errorf("请先选择相册和图片。")
	}
	a := b.Albums[index]
	if a.Query != "" {
		return fmt.Errorf("智能相册按规则更新，请选择自定义相册。")
	}
	a.Paths = togglePath(a.Paths, path)
	return b.save(index, a)
}
func (a album) filter(items []CatalogItem) []CatalogItem {
	if strings.HasPrefix(a.Query, assistPrefix105) {
		return dynamicFilter105(a.Query, items)
	}
	if peopleAlbum95(a.Query) {
		return peopleFilter95(a.Query, items)
	}
	if id, ok := strings.CutPrefix(a.Query, salonPrefix); ok {
		return curatedAlbum(items, id, time.Now())
	}
	if a.Query != "" {
		tiles := filterItems(items, 2, 0, a.Query)
		out := make([]CatalogItem, 0, len(tiles))
		for _, tile := range tiles {
			out = append(out, tile.item)
		}
		return out
	}
	paths := make(map[string]bool, len(a.Paths))
	for _, p := range a.Paths {
		paths[catKey(p)] = true
	}
	out := make([]CatalogItem, 0, len(a.Paths))
	for _, item := range items {
		if paths[catKey(item.Path)] {
			out = append(out, item)
		}
	}
	return out
}

// A small local lexicon translates supported Chinese phrases into the same
// predicates as the structured query. Preserve literal paths and filenames.
var albumScoreTerm = regexp.MustCompile(`(ai评分|我的评分|我的打分|我打分|评分|画质|质量|ai分|匹配度)(?:至少|不低于|在|达到|≥)?([0-9]{1,3})分?(?:及以上|以上)?`)
var albumDateTerm = regexp.MustCompile(`(?:最近|近)([0-9]{1,4})天(没播放过|没有播放|未播放过|未播放|没看过|没看|新增|加入)?`)

func albumNatural(token string) string {
	token = albumDateTerm.ReplaceAllStringFunc(token, func(match string) string {
		m := albumDateTerm.FindStringSubmatch(match)
		kind := "new"
		if strings.ContainsAny(m[2], "没未") {
			kind = "unseen"
		}
		return " @" + kind + "-" + m[1] + " "
	})
	return albumScoreTerm.ReplaceAllStringFunc(token, func(match string) string {
		m := albumScoreTerm.FindStringSubmatch(match)
		switch m[1] {
		case "ai评分", "ai分":
			return " @ai-" + m[2] + " "
		case "我的评分", "我的打分", "我打分":
			return " @mine-" + m[2] + " "
		case "匹配度":
			return " @match-" + m[2] + " "
		}
		return " quality>=" + m[2] + " "
	})
}

var albumLanguage = strings.NewReplacer(
	"不要水印", " @clean ", "没有明显水印", " @clean ", "没有水印", " @clean ", "无水印", " @clean ", "画面干净", " @clean ",
	"排除收藏", " @unfav ", "未收藏", " @unfav ", "排除重复", " @unique ", "去重", " @unique ", "不重复", " @unique ",
	"符合我的审美", " @match-70 ", "我可能喜欢", " @match-70 ", "猜你喜欢", " @match-70 ",
	"古风", " 古风 ", "汉服", " 汉服 ", "写真", " @portrait ", "美女", " @portrait ", "人像", " @portrait ", "单人", " 单人 ", "头部完整", " @head ",
	"高分", " quality>=80 ", "并且", " ", "且", " ", "但是", " ", "、", " ", "和", " ", "，", " ",
	"给我推荐一些", " ", "帮我找出", " ", "请帮我找", " ", "找出", " ", "我想要", " ", "我想找", " ",
	"适合晚上使用的", " @dark ", "适合晚上使用", " @dark ", "适合晚上", " @dark ",
	"适合双屏使用的", " @wide ", "适合双屏使用", " @wide ", "适合双屏", " @wide ",
	"最近一个月新增的", " @month ", "最近一个月", " @month ", "近一个月", " @month ",
	"最近七天新增", " @week ", "最近七天", " @week ", "最近7天", " @week ", "近7天", " @week ",
	"从未播放过的", " plays=0 ", "从未播放", " plays=0 ", "未播放", " plays=0 ",
	"我的收藏", " @fav ", "收藏的", " @fav ", "已收藏", " @fav ",
	"4k", " @4k ", "高清", " @hd ", "横屏", " @wide ", "横图", " @wide ", "竖屏", " @tall ", "竖图", " @tall ",
	"深色", " @dark ", "暗调", " @dark ", "亮色", " @light ", "蓝色调", " @blue ", "蓝色", " @blue ", "暖色调", " @warm ", "冷色调", " @cool ",
	"绿色调", " @green ", "红色调", " @red ", "极简", " @simple ",
	"自然风景", " 风景 ", "城市", " 城市 ", "夜景", " 夜景 ", "风景", " 风景 ", "海边", " 海边 ", "雪景", " 雪景 ", "建筑", " 建筑 ", "动物", " 动物 ", "汽车", " 汽车 ",
	"的图片", " ", "的壁纸", " ", "桌面壁纸", " ", "壁纸", " ", "图片", " ", "照片", " ", "。", " ", "的", " ",
)

func albumTerms(s string) []string {
	var out []string
	for _, token := range strings.Fields(strings.ToLower(s)) {
		if strings.HasPrefix(token, "@") || strings.ContainsAny(token, "=<>\\/:.") {
			out = append(out, token)
			continue
		}
		parts := strings.Fields(albumLanguage.Replace(albumNatural(token)))
		if len(parts) == 0 {
			if len(strings.Fields(s)) == 1 {
				out = append(out, token)
			}
			continue
		}
		out = append(out, parts...)
	}
	return out
}
func albumFacet(word string, item CatalogItem, now time.Time) bool {
	if raw, ok := strings.CutPrefix(word, scoreAlbumPrefix); ok {
		return scoreAlbumMatch(raw, item, now)
	}
	if id, ok := strings.CutPrefix(word, "@i:"); ok {
		return intentFacet(id, item, now)
	}
	if name, raw, found := strings.Cut(word, "-"); found {
		minimum, err := strconv.Atoi(raw)
		if err != nil || minimum < 0 {
			return false
		}
		switch name {
		case "@months":
			return intelligenceMonth(minimum, item, now)
		case "@new":
			return item.Added > 0 && item.Added >= now.AddDate(0, 0, -minimum).Unix() && item.Added <= now.Unix()
		case "@unseen":
			return item.LastPlayed == 0 || item.LastPlayed < now.AddDate(0, 0, -minimum).Unix()
		case "@match":
			return item.Score*100 >= float64(minimum)
		case "@mine", "@ai":
			src, ok := ratingSource(item.Path)
			if !ok {
				return false
			}
			if name == "@ai" {
				return src.AI && src.Original >= minimum
			}
			user, rated := personalRating(src.Digest)
			return rated && user.Score >= minimum
		}
	}
	switch word {
	case "@portrait":
		return portraitTag(item.Tags) || portraitTag(item.AutoTags) || strings.Contains(item.Category+item.Predicted, "人像")
	case "@head":
		return (slices.Contains(item.AutoTags, "单人") || slices.Contains(item.AutoTags, "合影")) && !slices.Contains(item.AutoTags, "头部贴边，请核对原图")
	case "@unfav":
		return pathIndex(prefs.Favorites, item.Path) < 0
	case "@unique":
		return item.DuplicateOf == "" && item.SimilarTo == ""
	case "@clean":
		if slices.Contains(item.Tags, "水印") || slices.Contains(item.AutoTags, "水印") {
			return false
		}
		c := catalogLive.Load()
		if c == nil {
			return false
		}
		c.mu.RLock()
		r := c.rows[catKey(item.Path)]
		clean := r != nil && !r.Broken && !r.HealthMark && (r.HealthDetail != 0 || r.AI != nil) && (r.AI == nil || r.AI.Clean >= 55)
		c.mu.RUnlock()
		return clean
	case "@wide":
		return item.Width > item.Height
	case "@tall":
		return item.Height > item.Width
	case "@fav":
		return pathIndex(prefs.Favorites, item.Path) >= 0
	case "@month":
		return item.Added >= now.AddDate(0, -1, 0).Unix() && item.Added <= now.Unix()
	case "@week":
		return item.Added >= now.AddDate(0, 0, -7).Unix() && item.Added <= now.Unix()
	case "@dark":
		return item.Width > 0 && item.Brightness < .32
	case "@light":
		return item.Brightness > .65
	case "@hd":
		return max(item.Width, item.Height) >= 1920 && min(item.Width, item.Height) >= 1080
	case "@4k":
		return max(item.Width, item.Height) >= 3840 && min(item.Width, item.Height) >= 2160
	case "@simple":
		return item.Category == "简约" || strings.Contains(strings.Join(item.Tags, " "), "极简")
	}
	rgb, err := strconv.ParseUint(strings.TrimPrefix(item.Dominant, "#"), 16, 24)
	if err != nil {
		return false
	}
	r, g, b := int(rgb>>16), int(rgb>>8&255), int(rgb&255)
	switch word {
	case "@blue":
		return b > max(r, g)+6
	case "@warm":
		return r > b+6
	case "@cool":
		return b > r+6
	case "@green":
		return g > max(r, b)+6
	case "@red":
		return r > max(g, b)+6
	}
	return false
}
