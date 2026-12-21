package desktop

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"photo-rotator/internal/intent"
)

// Follow-ups narrow the existing preview. A ranked search must not silently
// turn into an unrestricted dynamic album when saved.
type refineStep struct {
	text    string
	items   []CatalogItem
	minutes int
}
type searchRefinement struct {
	filter               string
	unseen, top, minutes int
}

var followNumber = regexp.MustCompile("[零〇一二两三四五六七八九十百千]+")
var followTop = regexp.MustCompile("^(?:只保留|只要|选出|取|把)?(?:评分最高的?|画质最高的?|前|top ?)([0-9]+)张?(?:创建成1个相册|创建相册|建相册)?$")
var followTime = regexp.MustCompile("^每([0-9]+)分钟(?:随机)?轮换$")
var followUnseen = regexp.MustCompile("^排除(?:最近|近)([0-9]+)(天|个月|月)(?:展示过|展示|播放过|看过)的?$")

func cnCount(raw string) string {
	result, n, unit := 0, 0, 10000
	for _, r := range raw {
		if r == '两' {
			r = '二'
		}
		if i := strings.IndexRune("十百千", r); i >= 0 {
			k := []int{10, 100, 1000}[i/3]
			if k >= unit || n == 0 && (k != 10 || result != 0) {
				return raw
			}
			result += max(n, 1) * k
			n, unit = 0, k
		} else {
			if n > 0 {
				return raw
			}
			if r != '〇' {
				n = strings.IndexRune("零一二三四五六七八九", r) / 3
			}
		}
	}
	return strconv.Itoa(result + n)
}

func parseRefinement(raw string) (searchRefinement, error) {
	var r searchRefinement
	bad := errors.New(iqText("请用明确条件，如「横屏，排除最近30天展示过的，前50张，每5分钟轮换」。", "Try landscape, top 50."))
	for _, token := range strings.Split(strings.ReplaceAll(raw, "，", ","), ",") {
		s := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "再"))
		if s == "" {
			return r, bad
		}
		q := followNumber.ReplaceAllStringFunc(strings.ToLower(s), cnCount)
		if m := followUnseen.FindStringSubmatch(q); m != nil {
			n, e := strconv.Atoi(m[1])
			if e != nil || n < 1 || n > 3650 || r.unseen != 0 {
				return r, bad
			}
			if m[2] != "天" {
				n = -n
				if n < -120 {
					return r, bad
				}
			}
			r.unseen = n
		} else if m := followTime.FindStringSubmatch(q); m != nil {
			n, e := strconv.Atoi(m[1])
			if e != nil || n < 1 || n > 1440 || r.minutes != 0 {
				return r, bad
			}
			r.minutes = n
		} else if m := followTop.FindStringSubmatch(q); m != nil {
			n, e := strconv.Atoi(m[1])
			if e != nil || n < 1 || n > 100000 || r.top != 0 {
				return r, bad
			}
			r.top = n
		} else {
			p, e := intent.Parse(s)
			if e != nil || p.Report || p.Album || len(p.Terms) == 0 {
				return r, bad
			}
			r.filter = strings.TrimSpace(r.filter + " " + p.Query())
		}
	}
	return r, nil
}
func (r searchRefinement) narrow(src []CatalogItem, now time.Time) []CatalogItem {
	limit := now.AddDate(0, 0, -r.unseen)
	if r.unseen < 0 {
		limit = intent.Since(now, -r.unseen)
	}
	var matches map[string]bool
	if r.filter != "" {
		matches = map[string]bool{}
		for _, it := range (album{Query: r.filter}).filter(src) {
			matches[catKey(it.Path)] = true
		}
	}
	out := make([]CatalogItem, 0, len(src))
	for _, it := range src {
		if matches != nil && !matches[catKey(it.Path)] || r.unseen != 0 && it.LastPlayed >= limit.Unix() {
			continue
		}
		out = append(out, it)
	}
	if r.top != 0 {
		slices.SortStableFunc(out, func(a, b CatalogItem) int { return b.Quality - a.Quality })
		out = slices.Clone(out[:min(r.top, len(out))])
	}
	return out
}

func (u *intelligenceUI) follow(undo bool) error {
	if !u.previewCurrent() || u.search.result.pairs {
		return errors.New(iqText("请先更新单图搜索预览。", "Refresh the single-photo preview first."))
	}
	if undo {
		if len(u.steps) == 0 {
			return nil
		}
		last := u.steps[len(u.steps)-1]
		u.steps = slices.Delete(u.steps, len(u.steps)-1, len(u.steps))
		u.items, u.minutes = last.items, last.minutes
	} else {
		if len(u.steps) >= 8 {
			return errors.New(iqText("已追问 8 次，请撤回或重新搜索。", "Undo a step or start a new search."))
		}
		raw := strings.TrimSpace(editText(u.controls[iqFollowText]))
		r, e := parseRefinement(raw)
		if e != nil {
			return e
		}
		out := r.narrow(u.items, time.Now())
		u.steps = append(u.steps, refineStep{raw, u.items, u.minutes})
		u.items = out
		if r.minutes != 0 {
			u.minutes = r.minutes
		}
		setText(u.controls[iqFollowText], "")
	}
	u.pos = 0
	u.detail()
	u.status = fmt.Sprintf(iqText("预览 %d 张 · 保存为当前结果快照 · 仅「保存并轮换」会更改桌面。", "%d previews · Save as snapshot. Only Save + play changes rotation."), len(u.items))
	return nil
}
func (u *intelligenceUI) clearFollow() {
	u.minutes = 0
	u.steps = nil
	setText(u.controls[iqFollowText], "")
}
func (u *intelligenceUI) snapshot() bool { return u.search.active || len(u.steps) > 0 }
func applySearchMinutes(minutes int) error {
	if minutes == 0 || current.Minutes == minutes {
		return nil
	}
	next := current
	next.Minutes = minutes
	if err := next.save(); err != nil {
		return err
	}
	current = next
	if timeEdit != 0 {
		setText(timeEdit, strconv.Itoa(minutes))
	}
	return setRotationTimer()
}
