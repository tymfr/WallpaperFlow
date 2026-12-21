package desktop

import (
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"photo-rotator/internal/intent"
)

func TestRefine76Boundaries(t *testing.T) {
	for _, raw := range []string{"删除所有照片", "前0张", "每1441分钟轮换", "每0分钟轮换", "排除最近0天展示过的", "前五张，前七张", "每3分钟轮换，删除", "前一十百张"} {
		if _, err := parseRefinement(raw); err == nil {
			t.Fatal(raw)
		}
	}
	q, err := parseRefinement("再排除最近一个月展示过的，把评分最高的五十张创建成一个相册，每五分钟随机轮换")
	if err != nil || q.unseen != -1 || q.minutes != 5 || q.top != 50 {
		t.Fatal(q, err)
	}
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.Local)
	q.top = 2
	in := []CatalogItem{{Quality: 70}, {Quality: 90}, {Quality: 92, LastPlayed: now.AddDate(0, -1, 0).Unix()}, {Quality: 81}}
	out := q.narrow(in, now)
	if len(out) != 2 || out[0].Quality != 90 || out[1].Quality != 81 || in[0].Quality != 70 {
		t.Fatal(out)
	}
	p, e := intent.Describe("帮我找出去年收藏的古风人像，横屏")
	if e != nil || !slices.Contains(p.Filter.Terms, "@favyear") {
		t.Fatal(p, e)
	}
	g, e := semanticGate("@favyear")
	if e != nil {
		t.Fatal(e)
	}
	g.now = now
	for _, stamp := range []int64{0, now.Unix(), now.AddDate(-2, 0, 0).Unix()} {
		if g.matches(&catalogRow{}, true, stamp) {
			t.Fatal(stamp)
		}
	}
	if !g.matches(&catalogRow{}, true, now.AddDate(-1, 0, 0).Unix()) {
		t.Fatal("calendar year")
	}
}

func TestProfile76CorrectionRoundtrip(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	r := iqSession(t)
	c := catalogLive.Load()
	d, e := openCatDatabase(filepath.Join(t.TempDir(), "profile.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	c.db = d
	defer d.close()
	old := r.CatalogItem
	if !intentImage(old).Has(intent.Lookup["forest"]) {
		t.Fatal(old)
	}
	if err := changeFacet(old, "forest", iqDenyFacet); err != nil {
		t.Fatal(err)
	}
	if !intentImage(old).Has(intent.Lookup["forest"]) {
		t.Fatal("old preview changed")
	}
	if err := changeFacet(old, "forest", iqConfirmFacet); err == nil {
		t.Fatal("stale write")
	}
	rows := map[string]*catalogRow{}
	if err := d.read(rows); err != nil {
		t.Fatal(err)
	}
	reloaded := rows[catKey(old.Path)]
	if reloaded == nil || intentImage(reloaded.CatalogItem).Has(intent.Lookup["forest"]) {
		t.Fatal("lost correction")
	}
	if err := changeFacet(r.CatalogItem, "forest", iqClearFacet); err != nil || !intentImage(r.CatalogItem).Has(intent.Lookup["forest"]) {
		t.Fatal(err)
	}
	if err := changeFacet(r.CatalogItem, "4k", iqConfirmFacet); err == nil {
		t.Fatal("forged resolution")
	}
	if !strings.Contains(photoProfile(old, nil), "3000") {
		t.Fatal("missing profile")
	}
	p := describeAxes(old, &aiCard{Technical: 80, Composition: 70, Color: 90, Fit: 30, Preference: 65}, &photoRating{Score: 99})
	if !p.manual || p.fit != 30 || p.study != 78 || p.taste != 99 {
		t.Fatal(p)
	}
	if p := describeAxes(old, nil, nil); p.study != -1 || p.taste != -1 || p.fit != -1 {
		t.Fatal(p)
	}
}

func TestRefine76Native(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	iqSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !iqRegistered {
		if e := register(iqClass, intelligenceProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		iqRegistered = true
	}
	h, e := centered(iqClass, "Test", 912, 622, 0x02ca0000)
	if e != nil {
		t.Fatal(e)
	}
	setupIntelligence(h)
	defer closeIntelligence()
	u := iqView
	u.show(0)
	for i := range virtualThemes {
		if err := u.chooseVirtual(i + 1); err != nil {
			t.Fatal(i, err)
		}
		if i < 2 && len(u.items) != 1 {
			t.Fatal("wrong group", i, u.status)
		}
	}
	u.show(2)
	setText(u.controls[iqPhrase], "人像")
	if e = u.action(iqParse, 0); e != nil || len(u.items) != 1 {
		t.Fatal(e, u.status)
	}
	setText(u.controls[iqFollowText], "横屏，前50张，每5分钟轮换")
	if e = u.action(iqFollow, 0); e != nil || !u.snapshot() || len(u.items) != 1 || u.minutes != 5 {
		t.Fatal(e, u.status)
	}
	if paths, err := u.resultPaths(); err != nil || len(paths) != 1 {
		t.Fatal(paths, err)
	}
	setText(u.controls[iqFollowText], "竖屏")
	if e = u.action(iqFollow, 0); e != nil || len(u.items) != 0 {
		t.Fatal(e, u.status)
	}
	if e = u.action(iqBack, 0); e != nil || len(u.items) != 1 || u.minutes != 5 {
		t.Fatal(e)
	}
	if e = u.action(iqBack, 0); e != nil || u.snapshot() || u.minutes != 0 {
		t.Fatal(e)
	}
}
func TestPickPurposes76(t *testing.T) {
	for _, p := range pickPurposes {
		sum := 0
		for _, w := range p.weights {
			sum += w
		}
		if sum != 100 || p.keep < 1 {
			t.Fatal(p)
		}
	}
	if pickPurposes[1].weights[5] <= pickPurposes[3].weights[5] || pickPurposes[4].mode != pickPortrait {
		t.Fatal("preset mismatch")
	}
}
