package vision

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type Device struct {
	CPU                          string
	Threads                      int
	Total, Available, WorkingSet uint64
	GPUs                         []Adapter
}
type Adapter struct {
	Name       string
	Dedicated  uint64
	LocalUsage uint64
	UsageKnown bool
}

const (
	Auto = iota
	Light
	Standard
)

func Recommend(threads int, available uint64) int {
	switch {
	case threads < 4 || available < 2<<30:
		return Light
	case threads < 8 || available < 4<<30:
		return Standard
	default:
		return Auto
	}
}

// Scene holds hard requirements, independent of text-embedding ranking.
type Scene struct {
	Focal                      float64
	Liked, Unseen, LikeCurrent bool
	Tags                       []string
}

var focalPattern = regexp.MustCompile("([0-9]{1,5}(?:[.][0-9]{1,3})?)[ ]*(?:mm|毫米)")
var synonyms = strings.NewReplacer("白色衣服", "白衣", "白色连衣裙", "白衣", "白裙", "白衣", "草地", "草原", "草坪", "草原", "极简主义", "极简", "侧逆光", "逆光", "日落时分", "日落", "三分构图", "三分法", "低饱和度", "低饱和")
var terms = []string{"白衣", "草原", "逆光", "极简", "低饱和", "三分法", "中心构图", "对称构图", "留白构图", "偏置构图", "浅景深", "左侧较亮", "右侧较亮", "环境人像", "自然光", "清新", "日系", "半身", "特写"}

func Parse(text string) Scene {
	s := synonyms.Replace(strings.ToLower(text))
	var q Scene
	if match := focalPattern.FindStringSubmatch(s); len(match) > 1 {
		q.Focal, _ = strconv.ParseFloat(match[1], 64)
		if q.Focal == 0 {
			q.Focal = -1
		}
	}
	q.Liked = strings.Contains(s, "我喜欢") && !strings.Contains(s, "可能喜欢")
	q.Unseen = strings.Contains(s, "没有展示") || strings.Contains(s, "没展示") || strings.Contains(s, "未展示") || strings.Contains(s, "没看过") || strings.Contains(s, "从未展示")
	q.LikeCurrent = strings.Contains(s, "当前壁纸") && (strings.Contains(s, "相似") || strings.Contains(s, "类似") || strings.Contains(s, "像当前壁纸"))
	for _, t := range terms {
		if strings.Contains(s, t) {
			q.Tags = append(q.Tags, t)
		}
	}
	return q
}
func (q Scene) Active() bool {
	return q.Focal != 0 || q.Liked || q.Unseen || q.LikeCurrent || len(q.Tags) > 0
}
func (q Scene) Matches(focal float64, liked bool, manual, automatic []string) bool {
	if q.Liked && !liked || q.Focal != 0 && (q.Focal < 0 || focal <= 0 || math.Abs(q.Focal-focal) > .05) {
		return false
	}
	for _, tag := range q.Tags {
		match := func(t string) bool { return strings.Contains(synonyms.Replace(t), tag) }
		if !slices.ContainsFunc(manual, match) && !slices.ContainsFunc(automatic, match) {
			return false
		}
	}
	return true
}

// Support is a qualitative indication of CLIP image/text alignment, not a
// calibrated probability. The cutoffs follow the app's prompt-selection range.
func Support(cosine float64) string {
	switch {
	case cosine >= .26:
		return "强"
	case cosine >= .205:
		return "中"
	default:
		return "弱"
	}
}
