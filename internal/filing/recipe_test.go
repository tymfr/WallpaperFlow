package filing

import (
	"strings"
	"testing"
	"time"
)

func TestRecipe(t *testing.T) {
	raw := "{\"version\":1,\"name\":\"Demo\",\"rules\":[{\"folder\":\"Lake\",\"anyTag\":[\"Water\"],\"minWidth\":1280,\"shape\":\"wide\"},{\"folder\":\"B\",\"quality\":85}]}"
	p, e := Parse([]byte(raw))
	if e != nil {
		t.Fatal(e)
	}
	a := Item{Width: 1920, Height: 1080, Quality: 90, Auto: []string{"water"}, Date: "2024:02:15", Style: "../x"}
	if Folder(3, p, a) != "Lake" || Folder(0, p, a) != "2024" || Folder(2, p, a) != "未分类" {
		t.Fatal(a)
	}
	a.Date = ""
	a.Modified = time.Date(2021, 1, 3, 12, 0, 0, 0, time.Local).Unix()
	a.Width = 350
	if p.Group(a) != "B" || Folder(0, p, a) != "2021" {
		t.Fatal(a)
	}
	a.Quality = 40
	if p.Group(a) != "" {
		t.Fatal(a)
	}
	for _, s := range []string{"..", "../x", "D:foo", "name.", "\u202ex", "?", ""} {
		if _, e = Parse([]byte(strings.Replace(raw, "Lake", s, 1))); e == nil {
			t.Fatal(s)
		}
	}
	if _, e = Parse([]byte(strings.Replace(raw, "shape", "exec", 1))); e == nil {
		t.Fatal("unexpected directive")
	}
	if _, e = Parse([]byte(raw + "{}")); e == nil {
		t.Fatal("trailing input")
	}
}
