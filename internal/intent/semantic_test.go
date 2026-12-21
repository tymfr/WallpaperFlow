package intent

import (
	"slices"
	"strings"
	"testing"
)

func TestDescribe(t *testing.T) {
	d, e := Describe("从我最近半年收藏的图片中，找出最适合双屏搭配的二十组。")
	if e != nil || d.Visual != "" || !d.Pairs || d.Filter.Query() != "@fav6" {
		t.Fatal(d, e)
	}
	d, e = Describe("帮我找一些穿着青绿色汉服，站在树林里，光线柔和，背景虚化，适合做横屏壁纸的照片。")
	if e != nil || d.Filter.Query() != "@i:wide" || len(d.Hints) < 3 || !strings.Contains(d.Visual, "虚化") {
		t.Fatal(d, e)
	}
	d, e = Describe("找出与这张照片构图类似，但是色彩更加温暖的图片。")
	if e != nil || !d.Reference || !strings.Contains(d.Visual, "暖色") {
		t.Fatal(d, e)
	}
	d, e = Describe("浮云掠过，近半年评分超过 90 分，至少2560×1440")
	if e != nil || !slices.Equal(d.Filter.Terms, []string{"@months-6", "quality>=91", "width>=2560", "height>=1440"}) {
		t.Fatal(d, e)
	}
	d, e = Describe("最近三个月加入图库、评分超过 90 分、还没有展示过的图片")
	if e != nil || d.Visual != "" || len(d.Filter.Terms) != 3 {
		t.Fatal(d, e)
	}
	for _, x := range []string{"评分超过120分", "删除未收藏图片", "低于80分", "排除红色"} {
		if _, err := Describe(x); err == nil {
			t.Fatal(x)
		}
	}
}
