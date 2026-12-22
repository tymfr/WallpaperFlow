package desktop

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

const assistMore105 = 28231
const assistPrefix105 = "助理规则·"

func (q *assistQuery95) extras105(s string) (string, error) {
	for _, f := range []struct {
		words      []string
		side, days int
		label      string
	}{
		{[]string{"左侧留白较多", "左侧留白", "左边留白"}, 1, 0, "左侧留白（估计）"},
		{[]string{"右侧留白较多", "右侧留白", "右边留白"}, 2, 0, "右侧留白（估计）"},
		{[]string{"最近半年没有做过壁纸", "最近半年未展示", "半年未播放", "半年未展示"}, 0, 180, "180 天未展示"},
		{[]string{"过去30天未展示", "最近30天未播放", "最近30天未展示", "30天未展示"}, 0, 30, "30 天未展示"},
		{[]string{"色调偏暖", "偏暖色调", "暖色调"}, 0, 0, "暖色调（估计）"},
	} {
		for _, w := range f.words {
			if !strings.Contains(s, w) {
				continue
			}
			if f.side > 0 {
				if q.side != 0 {
					return "", assistConflict95
				}
				q.side = f.side
			} else if f.days > 0 {
				if q.days != 0 {
					return "", assistConflict95
				}
				q.days = f.days
			} else {
				q.warm = true
			}
			q.labels = append(q.labels, f.label)
			s = strings.Replace(s, w, "", 1)
			break
		}
	}
	return s, nil
}

func space105(v catVector, side int) bool {
	if side == 0 {
		return true
	}
	if v == (catVector{}) {
		return false
	}
	start := 9 * (side - 1)
	diff := 0
	for y := start + 12; y < 48; y += 12 {
		for j := y; j < y+3; j++ {
			d := int(v[j]) - int(v[j-12])
			diff += d * d
		}
	}
	return diff <= 9*24*24
}
func strictAlbum105(s string) bool { return peopleAlbum95(s) || strings.HasPrefix(s, assistPrefix105) }
func rule105(s string, now time.Time) (assistQuery95, error) {
	q, e := parseAssistant95(strings.TrimPrefix(s, assistPrefix105), now)
	if e != nil || q.similar || q.person != "" || q.action != "" {
		return q, errors.New("动态条件仅支持可重复查询。人物、当前壁纸或含操作的搜索可保存为固定相册。")
	}
	return q, nil
}
func dynamicFilter105(s string, items []CatalogItem) []CatalogItem {
	q, e := rule105(s, time.Now())
	if e != nil {
		return nil
	}
	u := assistantUI95{query: q}
	a, e := u.snapshot()
	if e != nil {
		return nil
	}
	var out []CatalogItem
	for _, it := range items {
		if r, ok := scoreRow(it.Path); ok && a.matches(&r) {
			out = append(out, it)
		}
	}
	return out
}

func (u *assistantUI95) remember105() {
	s := editText(u.input)
	u.history = append([]string{s}, slices.DeleteFunc(u.history, func(prev string) bool { return prev == s })...)
	u.history = u.history[:min(12, len(u.history))]
}

func (u *assistantUI95) more105() error {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return nil
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	labels := append([]string{"保存为动态相册", "清空本窗口搜索记录", "左侧留白，最近30天未展示", "色调偏暖，AI评分至少80"}, u.history...)
	for i, l := range labels {
		menuItem(menu, uintptr(i+1), strings.ReplaceAll(l, "&", "&&"), 0)
	}
	button, _, _ := user.NewProc("GetDlgItem").Call(u.h, assistMore105)
	b := windowBounds(button)
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(b.Left), uintptr(b.Bottom), 0, u.h, 0)
	if id == 0 || int(id) > len(labels) || assistantForm95 != u || privateMode() || !vaultGalleryAllowed() {
		return nil
	}
	switch id {
	case 1:
		if !u.viewed {
			return errors.New("请先查找并在图库预览结果。")
		}
		s := editText(u.input)
		if _, e := rule105(s, time.Now()); e != nil {
			return e
		}
		name := strings.TrimSpace(editText(u.name))
		if !albumConfirm(u.h, fmt.Sprintf("保存动态相册「%s」？下次加载相册时将按以下条件重新筛选。\r\n%s", name, s)) || assistantForm95 != u || !u.viewed || s != editText(u.input) {
			return nil
		}
		if _, e := u.validated(); e != nil {
			return e
		}
		book, e := loadAlbums()
		if e != nil {
			return e
		}
		if e = book.save(-1, album{Name: name, Query: assistPrefix105 + s}); e != nil {
			return e
		}
		u.viewed = false
		setText(u.status, "已保存动态相册 · "+name)
	case 2:
		u.history = nil
	default:
		setText(u.input, labels[id-1])
	}
	return nil
}
