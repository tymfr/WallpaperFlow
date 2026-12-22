package desktop

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestStudio105References(t *testing.T) {
	rows := []personMember{sampleFace("a", "A", 100, 0, 0), sampleFace("b", "A", 0, 100, 0), sampleFace("c", "B", 100, 0, 0)}
	for i := range rows {
		rows[i].Digest = rows[i].Path
	}
	m := map[string][]int{"A": {0, 1}, "B": {2}}
	if e := auditFaces105(context.Background(), rows, []int{0, 1, 2}, m); e != nil || rows[0].flags105&refConflict105 == 0 || rows[0].outcome105 != 2 || rows[1].outcome105 != 3 {
		t.Fatal(e, rows[0].flags105, rows[0].outcome105, rows[1].outcome105)
	}
	rows[0].flags105 = 0
	rows[2].Digest = rows[0].Digest
	if e := auditFaces105(context.Background(), rows, []int{0}, m); e != nil || rows[0].flags105&refConflict105 != 0 {
		t.Fatal("same file was used as a rival")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if auditFaces105(ctx, rows, []int{0}, m) == nil {
		t.Fatal("cancellation")
	}
}
func TestStudio105Rules(t *testing.T) {
	ps := rulesFixture95(t)
	c := catalogLive.Load()
	r := c.rows[catKey(ps[0])]
	for i := 0; i < 48; i += 3 {
		r.Vector[i] = 128
	}
	a := album{Name: "留白", Query: assistPrefix105 + "左侧留白，色调偏暖，最近30天未展示，AI评分至少10"}
	b := albumBook{}
	if e := b.save(-1, a); e != nil {
		t.Fatal(e)
	}
	items := []CatalogItem{r.CatalogItem}
	if len(a.filter(items)) != 1 {
		t.Fatal("compound search")
	}
	r.LastPlayed = time.Now().Unix()
	if len(a.filter(items)) != 0 || !strictAlbum105(a.Query) {
		t.Fatal("stale rule")
	}
	r.LastPlayed = 0
	r.Vector[12] = 0
	if len(a.filter(items)) != 0 {
		t.Fatal("edge variance")
	}
	for _, s := range []string{"左侧留白右侧留白", "人物「小王」", "相似图片", "清理"} {
		if _, e := rule105(s, time.Now()); e == nil {
			t.Fatal(s)
		}
	}
}
func TestStudio105Learning(t *testing.T) {
	ps := rulesFixture95(t)
	protected := localProtection.Swap(true)
	defer localProtection.Store(protected)
	if record105(ps[0], 0) == nil {
		t.Fatal("default tracking")
	}
	prefs.Learning105.Enabled = true
	for i := 0; i < 3; i++ {
		if e := record105(ps[0], 5); e != nil {
			t.Fatal(e)
		}
	}
	r, _ := scoreRow(ps[0])
	l := prefs.Learning105
	if l.bias105()[r.Digest] != 10 || !strings.Contains(explain105(r, l), "构图") {
		t.Fatal(l)
	}
	if len(l.change105(2).bias105()) != 0 || len(l.change105(3).Recent) != 0 || l.change105(3).change105(4).bias105()[r.Digest] != 10 {
		t.Fatal("pause or restore")
	}
	prefs.Safety = true
	if record105(ps[0], 0) == nil {
		t.Fatal("private mode")
	}
}
func TestStudio105Director(t *testing.T) {
	var a appearanceSettings
	if a.workspace105(40) || !a.workspace105(52) || !a.workspace105(30) || !a.workspace105(51) || !a.workspace105(40) || a.Home.Space105 != 2 {
		t.Fatal(a)
	}
	ps := rulesFixture95(t)
	d := director105{[6]int{6, 9, 12, 14, 18, 22}, [6]int{1, 2, 3, 4, 5, 6}, true}
	if d.style(0) != 6 || d.style(12) != 3 {
		t.Fatal(d)
	}
	d.Hours[3] = 12
	if d.valid() {
		t.Fatal("overlap")
	}
	now := time.Now()
	c := catalogLive.Load()
	c.rows[catKey(ps[0])].LastPlayed = now.Unix()
	pair := slices.Clone(ps[:2])
	director105{Unseen: true}.order(pair, now)
	if !slices.Equal(pair, []string{ps[1], ps[0]}) {
		t.Fatal(pair)
	}
}
func TestStudio105Files(t *testing.T) {
	ps := rulesFixture95(t)
	r, _ := scoreRow(ps[0])
	if e := checkAsset105(r.Path, r.Digest, current.Directories); e != nil {
		t.Fatal(e)
	}
	if checkAsset105(r.Path, r.Digest, []string{t.TempDir()}) == nil || checkAsset105(r.Path, "changed", current.Directories) == nil {
		t.Fatal("stale asset")
	}
	tags := []string{"云 & 水", "<入选>"}
	p := filepath.Join(t.TempDir(), "sample.xmp")
	if e := writeXMP105(p, tags); e != nil {
		t.Fatal(e)
	}
	if writeXMP105(p, []string{"other"}) == nil {
		t.Fatal("overwrite")
	}
	if v, e := readXMP105(p); e != nil || !slices.Equal(v, tags) {
		t.Fatal(v, e)
	}
	for _, bad := range [][]byte{[]byte("<!DOCTYPE a><a/>"), make([]byte, 1<<20+1), []byte("<li>foo</li>")} {
		if _, e := decodeTags105(bad); e == nil {
			t.Fatal("invalid sidecar")
		}
	}
	twin := r
	twin.DuplicateOf = r.Path
	twin.Path = ps[1]
	twin.HealthMark = true
	groups := versions105([]catalogRow{twin, r}, r.Path)
	if len(groups) != 1 || groups[0].refs[0].path != r.Path || !strings.Contains(groups[0].info, "内容重复") {
		t.Fatal(groups)
	}
	l := &exportList{rename: true, entries: []exportPhoto{{path: r.Path}}}
	if l.name105(0) != "WF-000001.jpg" {
		t.Fatal(l.name105(0))
	}
	raw, e := curationHash(context.Background(), r.Path)
	if e != nil {
		t.Fatal(e)
	}
	dest := t.TempDir()
	if _, e = copyNamed105(context.Background(), r.Path, dest, raw, r.Size, nil, "../bad.jpg"); e == nil {
		t.Fatal("escape")
	}
	if ok, e := copyNamed105(context.Background(), r.Path, dest, raw, r.Size, nil, l.name105(0)); !ok || e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(filepath.Join(dest, l.name105(0))); e != nil {
		t.Fatal(e)
	}
}
func TestStudio105SeriesAndLessons(t *testing.T) {
	ps := rulesFixture95(t)
	r, _ := scoreRow(ps[0])
	r.AI = nil
	r.Quality = 12
	other := r
	other.Path = ps[2]
	other.Quality = 89
	groups := seriesGroups105([]catalogRow{other, r}, "")
	if len(groups) != 1 || groups[0].refs[0].path != ps[2] {
		t.Fatal(groups)
	}
	rec := photoRecord{Digest: r.Digest}
	rec.EXIF.Focal = 85
	text := lesson105(rec, studyBook{}, photoReport{}, time.Now())
	for _, s := range []string{"85 mm", "画面估计", "练习建议", "暂无有效样本"} {
		if !strings.Contains(text, s) {
			t.Fatal(text)
		}
	}
	bins, lo, hi := exposureBins105([]byte{0, 0, 0, 255, 255, 255, 255, 255})
	if lo != 1 || hi != 1 || bins[0] != 1 || bins[7] != 1 {
		t.Fatal(bins)
	}
}
func TestStudio105Native(t *testing.T) {
	rulesFixture95(t)
	initStyle()
	defer freeStyle()
	defer closeReport105()
	defer photoLibraryClose()
	defer dirUI105.action(2)
	for _, id := range []uintptr{idDirector105, idTaste105, idAsset105, idMentor105} {
		if ok, e := navCommand(id); !ok || e != nil {
			t.Fatal(id, e)
		}
		if id != idDirector105 && (reportUI105.h == 0 || editText(reportUI105.detail) == "") {
			t.Fatal("missing report", id)
		}
	}
	if dirUI105.h == 0 {
		t.Fatal("missing director")
	}
	setText(dirUI105.hours[0], "42")
	if dirUI105.action(1) == nil {
		t.Fatal("bad hour")
	}
	prefs.Safety = true
	if e := reportAction105(11); e != nil || reportUI105.h != 0 {
		t.Fatal("private report", e)
	}
}
func TestStudio105RateLimit(t *testing.T) {
	c := &http.Client{Transport: kitTestTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"65"}}, Body: io.NopCloser(strings.NewReader("ignored"))}, nil
	})}
	if _, e := githubRead(context.Background(), c, "https://example.invalid", io.Discard, 10); e == nil || !strings.Contains(e.Error(), "2 分钟") {
		t.Fatal(e)
	}
}
