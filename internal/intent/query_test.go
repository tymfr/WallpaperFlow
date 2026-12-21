package intent

import (
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for _, v := range [][2]string{
		{"帮我找出所有穿白色衣服、背景为森林、适合做桌面的横向人像照片。", "@i:white @i:forest @i:desktop @i:wide @i:portrait"},
		{"帮我筛选最近三个月加入图库、评分超过 90 分、还没有展示过的图片。", "@months-3 quality>=91 @i:never"},
		{"把我喜欢的古风摄影作品建立一个虚拟相册。", "@i:liked @i:costume"},
		{"今天我想看一些安静、清新、绿色为主的壁纸。", "@i:quiet @i:fresh @i:green"},
		{"古风人像、暖色调、横向构图、分辨率大于 2560×1440、AI 评分超过 90 分。", "@i:costume @i:portrait @i:warm @i:wide width>2560 height>1440 @ai-91"},
		{"last 3 months quality above 90 never shown", "@months-3 quality>=91 @i:never"},
		{"forest and portrait", "@i:forest @i:portrait"},
	} {
		p, e := Parse(v[0])
		if e != nil || p.Query() != v[1] {
			t.Error(v[0], p, e)
		}
	}
	for _, s := range []string{"删除所有照片", "评分超过109", "最近0天", "高分和未知条件", "森林或者海洋", ""} {
		if _, e := Parse(s); e == nil {
			t.Error(s)
		}
	}
	if p, e := Parse("分析一下我最近喜欢的摄影作品有哪些共同特点。"); e != nil || !p.Report {
		t.Fatal(p, e)
	}
}
func TestMatch(t *testing.T) {
	now := time.Date(2024, 3, 31, 14, 2, 4, 0, time.UTC)
	if v := Since(now, 1); v.Month() != 2 || v.Day() != 29 {
		t.Fatal(v)
	}
	i := Image{W: 3840, H: 2160, Dominant: "#11ae11", Auto: []string{"汉服", "森林"}}
	for _, id := range []string{"forest", "costume", "green", "4k", "wide", "desktop", "nature"} {
		if !i.Has(Lookup[id]) {
			t.Error(id)
		}
	}
	if i.Has(Lookup["lake"]) || i.Has(Lookup["dual"]) {
		t.Error(i)
	}
}
