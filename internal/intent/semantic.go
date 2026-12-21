package intent

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Semantic separates non-negotiable metadata from visual ranking. The original
// description, including unfamiliar words, stays available to the local encoder.
type Semantic struct {
	Filter           Plan
	Visual           string
	Hints            []Facet
	Pairs, Reference bool
}

var pairRequest = regexp.MustCompile("双屏(?:组合|搭配|配对)|两屏搭配|pairs? for two screens|dual screen pairs?")
var previousYear = regexp.MustCompile("去年(?:的|内)?收藏|last year(?:'s)? favorites?")
var favWindow = regexp.MustCompile("(?:最近|过去|近)?(?:半年|六个月|6个月)(?:内)?(?:的)?收藏|last (?:six|6) months? favorites?")
var semIgnore = strings.NewReplacer("找出最适合", "", "最适合", "", "二十组", "", "20组", "", "从我", "", "帮我找一些", "", "帮我找", "", "跟这张图相似", "", "与这张照片构图类似", "", "构图类似", "", "但是", "", "的图片", "", "的照片", "", "的壁纸", "", "照片中", "", "的，", "", "请找", "", "图片中", "", "里，", "里", "加入图库", "", "新增", "", "入库", "", "桌面壁纸", "", "还没有展示过", "", "找出", "", "找一张", "", "我的", "")
var semReject = regexp.MustCompile("删除|移除|移动|复制|上传|清空|覆盖文件|格式化|delete |remove |upload ")

func Describe(text string) (Semantic, error) {
	var out Semantic
	s := strings.ToLower(strings.TrimSpace(text))
	if len(s) > 2048 || semReject.MatchString(s) {
		return out, errors.New("invalid description")
	}
	if strings.ContainsFunc(s, func(r rune) bool { return r >= 0x4e00 && r <= 0x9fff }) {
		s = strings.ReplaceAll(s, " ", "")
	}
	out.Reference = strings.Contains(s, "这张") || strings.Contains(s, "当前壁纸") || strings.Contains(s, "like this photo")
	out.Pairs = pairRequest.MatchString(s)
	s = pairRequest.ReplaceAllString(s, " ")
	if previousYear.MatchString(s) {
		s = previousYear.ReplaceAllString(s, " ")
		out.Filter.add("@favyear")
	}
	if favWindow.MatchString(s) {
		s = favWindow.ReplaceAllString(s, " ")
		out.Filter.add("@fav6")
	}
	s = strings.NewReplacer("光线柔和", "柔光", "比较温暖", "暖色", "更加温暖", "暖色", "更温暖", "暖色", "近半年", "近6个月", "最近半年", "最近6个月").Replace(s)
	hard := []struct{ word, tag string }{
		{"未收藏", "@unfav"}, {"排除收藏", "@unfav"}, {"收藏", "@fav"}, {"favorites", "@fav"}, {"不要水印", "@i:clean"}, {"无水印", "@i:clean"}, {"去重", "@i:unique"}, {"还没有展示过", "@i:never"}, {"从未展示过", "@i:never"}, {"没有展示过", "@i:never"}, {"从未播放", "@i:never"}, {"未展示", "@i:never"}, {"未播放", "@i:never"}, {"never shown", "@i:never"}, {"横屏", "@i:wide"}, {"横向", "@i:wide"}, {"横图", "@i:wide"}, {"landscape", "@i:wide"}, {"竖屏", "@i:tall"}, {"竖向", "@i:tall"}, {"竖图", "@i:tall"}, {"vertical", "@i:tall"}, {"4k", "@i:4k"}, {"8k", "@i:8k"}, {"适合做桌面", "@i:desktop"}, {"适合桌面", "@i:desktop"},
	}
	for _, t := range hard {
		if strings.Contains(s, t.word) {
			s = strings.ReplaceAll(s, t.word, " ")
			out.Filter.add(t.tag)
		}
	}
	var b strings.Builder
	for len(s) > 0 {
		token := score.FindString(s)
		if token == "" {
			token = resolution.FindString(s)
		}
		if token == "" {
			token = recent.FindString(s)
		}
		if token != "" {
			p, e := Parse(token)
			if e != nil {
				return out, e
			}
			for _, w := range p.Terms {
				out.Filter.add(w)
			}
			s = s[len(token):]
			continue
		}
		r, n := utf8.DecodeRuneInString(s)
		b.WriteRune(r)
		s = s[n:]
	}
	s = strings.Trim(semIgnore.Replace(b.String()), " 、，。,.的中")
	if s == "照片" || s == "图片" || s == "壁纸" {
		s = ""
	}
	if strings.Contains(s, "不要") || strings.Contains(s, "排除") || strings.Contains(s, "低于") || strings.Contains(s, "小于") || strings.Contains(s, "以下") {
		return out, errors.New("unsupported constraint")
	}
	out.Visual = s
	for _, set := range Sets[:7] {
		for _, f := range set {
			if strings.Contains(s, strings.ToLower(f.EN)) {
				out.Hints = append(out.Hints, f)
				continue
			}
			for _, t := range f.Tags {
				if strings.Contains(s, t) {
					out.Hints = append(out.Hints, f)
					break
				}
			}
		}
	}
	return out, nil
}
