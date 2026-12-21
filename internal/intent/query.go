// Package intent compiles a limited local language to inspectable album conditions.
// Unknown input fails closed instead of silently expanding the selected set.
package intent

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Facet struct {
	ID, ZH, EN string
	Tags       []string
}

func facet(key, zh, en, extra string) Facet {
	return Facet{key, zh, en, strings.Fields(zh + " " + extra)}
}

var Groups = []string{"人像摄影", "自然风光", "城市建筑", "摄影风格", "色彩风格", "光影特点", "构图方式", "桌面适配", "收藏与播放"}
var English = []string{"Portraits", "Landscape", "Cities", "Styles", "Colors", "Lighting", "Composition", "Desktop", "Activity"}
var Sets = [][]Facet{
	{facet("portrait", "人像", "Portrait", "人物 写真 单人 合影 美女"), facet("costume", "古风", "Ancient style", "汉服 国风 古装"), facet("street", "街拍", "Street portraits", "街头人像"), facet("ethnic", "民族风", "Folk", "民族服装"), facet("white", "白衣", "White clothes", "白色衣服 白色衣裙 白裙")},
	{facet("mountain", "山川", "Mountains", "雪山 山峰"), facet("lake", "湖泊", "Lake", "湖水"), facet("forest", "森林", "Forest", "树林"), facet("sea", "海洋", "Ocean", "海边 大海"), facet("snow", "雪景", "Snow", "雪山"), facet("flower", "花卉", "Flowers", "樱花"), facet("nature", "风景", "Nature", "自然风景 风光 山川 湖泊 森林 海边 海洋 雪景 花卉 河流 天空")},
	{facet("skyline", "城市", "City", "都市"), facet("night", "夜景", "Night", "城市夜景"), facet("streetview", "街道", "Streets", "街景"), facet("building", "建筑", "Architecture", "现代建筑 古建筑"), facet("temple", "古建筑", "Temples", "古建")},
	{facet("film", "电影感", "Cinematic", "电影风 胶片"), facet("japan", "日系", "Japanese", "日式"), facet("simple", "极简", "Minimal", "简约"), facet("retro", "复古", "Retro", "胶片"), facet("mono", "黑白", "Monochrome", "黑白摄影"), facet("quiet", "宁静", "Quiet", "安静 静谧"), facet("fresh", "清新", "Fresh", "小清新")},
	{facet("warm", "暖色", "Warm", "暖色调"), facet("cool", "冷色", "Cool", "冷色调"), facet("pastel", "低饱和", "Pastel", "低饱和度"), facet("contrast", "高对比", "High contrast", "高反差"), facet("green", "绿色", "Green", "绿色调"), facet("blue", "蓝色", "Blue", "蓝色调"), facet("red", "红色", "Red", "红色调")},
	{facet("backlit", "逆光", "Backlight", "侧逆光"), facet("sidelit", "侧光", "Side light", "侧逆光"), facet("soft", "柔光", "Soft light", "柔和光线"), facet("gold", "黄金时刻", "Golden hour", "日落 日出 黄昏"), facet("dark", "深色", "Dark", "暗调")},
	{facet("thirds", "三分法", "Thirds", "三分构图"), facet("center", "中心构图", "Centered", "居中构图"), facet("symmetry", "对称构图", "Symmetrical", "对称"), facet("space", "留白", "Negative space", "留白构图")},
	{facet("wide", "横向", "Landscape", "横屏 横图 横向构图 横幅"), facet("tall", "竖屏", "Vertical", "竖向 竖图"), facet("dual", "双屏", "Dual screen", "跨屏"), facet("ultra", "超宽屏", "Ultrawide", "带鱼屏"), facet("4k", "4K", "4K", ""), facet("8k", "8K", "8K", ""), facet("desktop", "适合桌面", "Desktop ready", "适合做桌面 适合当壁纸 适合电脑桌面")},
	{facet("liked", "喜欢", "Liked", "我喜欢 收藏 我的最爱"), facet("never", "未播放", "Never shown", "还没有展示过 没有展示过 没有播放过 从未播放过 没播放过 未展示过 从未展示过 未展示 从未播放"), facet("clean", "无水印", "No watermark", "不要水印 没有水印"), facet("unique", "去重", "Unique", "不重复 排除重复")},
}
var Lookup = func() map[string]Facet {
	m := map[string]Facet{}
	for _, set := range Sets {
		for _, f := range set {
			m[f.ID] = f
		}
	}
	return m
}()

type Image struct {
	Overrides                     map[string]bool
	Tags, Auto                    []string
	Category, Predicted, Dominant string
	W, H, Plays                   int
	Added                         int64
	Brightness                    float64
}

func (i Image) Has(f Facet) bool {
	if value, ok := i.Overrides[f.ID]; ok {
		return value
	}
	switch f.ID {
	case "wide":
		return i.W > i.H && i.H > 0
	case "tall":
		return i.H > i.W && i.W > 0
	case "dual":
		return i.W >= 2*i.H && i.H > 0
	case "ultra":
		return i.W*9 >= 21*i.H && i.H > 0
	case "4k":
		return i.W >= 3840 && i.H >= 2160
	case "8k":
		return i.W >= 7680 && i.H >= 4320
	case "desktop":
		return i.W >= 1920 && i.H >= 1080 && i.W > i.H
	case "never":
		return i.Plays == 0
	case "dark":
		if i.W > 0 && i.Brightness < .32 {
			return true
		}
	case "red", "green", "blue", "warm", "cool":
		if n, e := strconv.ParseUint(strings.TrimPrefix(i.Dominant, "#"), 16, 24); e == nil {
			r, g, b := int(n>>16), int(n>>8&255), int(n&255)
			if f.ID == "red" && r > max(g, b)+6 || f.ID == "green" && g > max(r, b)+6 || f.ID == "blue" && b > max(g, r)+6 || f.ID == "warm" && r > b+6 || f.ID == "cool" && b > r+6 {
				return true
			}
		}
	}
	for _, tag := range f.Tags {
		if i.Category == tag || i.Predicted == tag {
			return true
		}
		for _, list := range [][]string{i.Tags, i.Auto} {
			for _, v := range list {
				if v == tag {
					return true
				}
			}
		}
	}
	return false
}
func Since(now time.Time, months int) time.Time {
	first := time.Date(now.Year(), now.Month(), 1, now.Hour(), now.Minute(), now.Second(), now.Nanosecond(), now.Location()).AddDate(0, -months, 0)
	last := first.AddDate(0, 1, -1).Day()
	return first.AddDate(0, 0, min(now.Day(), last)-1)
}

type Plan struct {
	Terms         []string
	Report, Album bool
}

func (p Plan) Query() string { return strings.Join(p.Terms, " ") }
func (p *Plan) add(t string) {
	for _, v := range p.Terms {
		if t == v {
			return
		}
	}
	p.Terms = append(p.Terms, t)
}

var score = regexp.MustCompile("^(ai评分|ai分|我的评分|质量|画质|评分|匹配度|ai score|rating|quality)(超过|高于|大于|至少|不低于|达到|>=|≥|>| above | at least | )?([0-9]{1,3})分?(以上|及以上)?")
var recent = regexp.MustCompile("^(?:最近|过去|近|last )([0-9]{1,4}|[一二三四五六七八九十两])(?:个)?(月|天|周| months?| days?| weeks?)")
var resolution = regexp.MustCompile("^(?:分辨率)?(超过|大于|高于|至少|不低于|达到|>=|≥|>)?([0-9]{2,5})[x×*]([0-9]{2,5})")
var ignore = []string{"请帮我", "帮我", "给我", "筛选出", "筛选", "找出", "查找", "推荐", "全部", "所有", "这些", "一些", "照片", "壁纸", "图片", "作品", "的", "还有", "和", "与", "并且", "且", "中", "加入图库", "入库", "新增", "添加", "今天", "我想看", "我想要", "想看", "以", "为主", "穿着", "穿", "背景为", "背景是", "背景", "把", "摄影", "相片", "建立一个", "创建一个", "建立", "创建", "生成", "智能相册", "虚拟相册", "相册", "show me ", "find ", "photos", "pictures", " and ", "and ", "create an album"}

func Parse(input string) (Plan, error) {
	var p Plan
	if len(input) > 2048 {
		return p, errors.New("too long")
	}
	s := strings.ToLower(strings.TrimSpace(input))
	if strings.Contains(s, "分析") && (strings.Contains(s, "共同") || strings.Contains(s, "审美") || strings.Contains(s, "偏好")) && !strings.ContainsAny(s, "删除移动") {
		p.Report = true
		return p, nil
	}
	if strings.ContainsFunc(s, func(c rune) bool { return c >= 0x4e00 && c <= 0x9fff }) {
		s = strings.ReplaceAll(s, " ", "")
	}
	p.Album = strings.Contains(s, "相册") || strings.Contains(s, "album")
	for s != "" {
		s = strings.TrimLeft(s, " \r\n\t、，。!！?？,.:：；;")
		if s == "" {
			break
		}
		if m := score.FindStringSubmatch(s); len(m) > 0 {
			n, _ := strconv.Atoi(m[3])
			if n > 100 {
				return Plan{}, errors.New("score")
			}
			if strict(m[2]) {
				n++
			}
			switch m[1] {
			case "ai评分", "ai分", "ai score":
				p.add(fmt.Sprintf("@ai-%d", n))
			case "我的评分", "rating":
				p.add(fmt.Sprintf("@mine-%d", n))
			case "匹配度":
				p.add(fmt.Sprintf("match>=%d", n))
			default:
				p.add(fmt.Sprintf("quality>=%d", n))
			}
			s = s[len(m[0]):]
			continue
		}
		if m := recent.FindStringSubmatch(s); len(m) > 0 {
			n, _ := strconv.Atoi(m[1])
			if m[1] == "两" {
				n = 2
			} else if x := strings.Index("一二三四五六七八九十", m[1]); x >= 0 {
				n = x/3 + 1
			}
			if n < 1 || n > 3650 {
				return Plan{}, errors.New("range")
			}
			switch strings.TrimSpace(m[2]) {
			case "月", "month", "months":
				p.add(fmt.Sprintf("@months-%d", n))
			case "周", "week", "weeks":
				p.add(fmt.Sprintf("@new-%d", n*7))
			default:
				p.add(fmt.Sprintf("@new-%d", n))
			}
			s = s[len(m[0]):]
			continue
		}
		if m := resolution.FindStringSubmatch(s); len(m) > 0 {
			op := ">="
			if strict(m[1]) {
				op = ">"
			}
			p.add("width" + op + m[2])
			p.add("height" + op + m[3])
			s = s[len(m[0]):]
			continue
		}
		var token, id string
		for _, set := range Sets {
			for _, f := range set {
				check := func(t string) {
					if len(t) > len(token) && strings.HasPrefix(s, t) {
						token, id = t, f.ID
					}
				}
				check(strings.ToLower(f.EN))
				for _, term := range f.Tags {
					check(strings.ToLower(term))
				}
			}
		}
		for _, t := range ignore {
			if len(t) > len(token) && strings.HasPrefix(s, t) {
				token, id = t, ""
			}
		}
		if token == "" {
			return Plan{}, fmt.Errorf("unknown %q", s)
		}
		if id != "" {
			p.add("@i:" + id)
		}
		s = s[len(token):]
	}
	if len(p.Terms) == 0 {
		return Plan{}, errors.New("empty")
	}
	return p, nil
}
func strict(word string) bool {
	switch word {
	case "超过", "高于", "大于", ">", " above ":
		return true
	}
	return false
}
