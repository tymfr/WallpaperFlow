package desktop

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func portraitMock(t *testing.T, dir, name string, id byte, axis int, tags ...string) (string, string) {
	t.Helper()
	path := catTestPNG(t, dir, name, 128, 240, color.RGBA{id, 112, 70, 255})
	hash, err := curationHash(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", hash)
	db, err := aiDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	v := make([]float32, 512)
	v[axis] = 1
	feat := aiFeature{Vision: aiPack(v), Beauty: 93, Labels: tags, People: 2, HeadChecked: true}
	data, err := json.Marshal(feat)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.query("INSERT OR REPLACE INTO features(hash,data) VALUES(?,?)", nil, aiFeatureKey(digest), string(data)); err != nil {
		t.Fatal(err)
	}
	return path, digest
}

func TestPortraitReferenceJob(t *testing.T) {
	base, s := pickFixture(t)
	portraitStart()
	defer portraitReference.Store(nil)
	root := portraitRoot()
	nested := filepath.Join(root, "参考", "甄选", "子目录")
	if e := os.MkdirAll(nested, 0700); e != nil {
		t.Fatal(e)
	}
	portraitMock(t, root, "a.png", 1, 1, "人像")
	portraitMock(t, root, "b.png", 2, 2, "人物")
	portraitMock(t, root, "c.png", 3, 3, "风景")
	portraitMock(t, nested, "d.png", 4, 4, "人像")
	portraitMock(t, root, "e.png", 5, 5, "人像", "水印")
	portraitMock(t, root, "身份证.png", 6, 6, "人像")
	good, _ := portraitMock(t, s.Source, "保留.png", 7, 1, "人像")
	bad, _ := portraitMock(t, s.Source, "其他风格.png", 8, 4, "人像")
	portraitMock(t, s.Source, "风景.png", 9, 1, "风景")
	portraitMock(t, s.Source, "水印.png", 10, 1, "人像")
	s.AI = pickPortrait
	s.Quality.Weights = personalWeights
	s.Quality.Minimum = 52
	for _, id := range []string{"portraits", "repeat"} {
		stats, e := managedJob(context.Background(), &jobWork{id: id, sample: root}, base, s, []renderSize{{1920, 1080}}, nil)
		if e != nil {
			t.Fatal(e)
		}
		p := portraitReference.Load()
		if p == nil || p.accepted != 2 || len(p.clusters) != 2 || id == "repeat" && p.reused != 4 {
			t.Fatal(p.summary())
		}
		if stats.Review != 1 || stats.Rejected != 3 || stats.Failed != 0 {
			t.Fatal(stats)
		}
		d, e := openJobData(base)
		if e != nil {
			t.Fatal(e)
		}
		yes, e := lookupDecision(d, id, "", good)
		if e != nil {
			t.Fatal(e)
		}
		no, e := lookupDecision(d, id, "", bad)
		if e != nil {
			t.Fatal(e)
		}
		d.close()
		if yes.Reason != resultReview || yes.AI.Reference != 101 || !slices.Contains(yes.AI.Tags, "竖图可虚化填充") || no.Reason != resultReject || no.AI.Reference != 1 {
			t.Fatal(yes, no)
		}
	}
	if portraitFolder(nested) == nil {
		t.Fatal("curated sample root accepted")
	}
	if e := portraitFolder(s.Source); e != nil || portraitRoot() != s.Source || portraitReference.Load() != nil {
		t.Fatal(e)
	}
	if e := portraitFolder(""); e != nil || portraitRoot() != root {
		t.Fatal(e)
	}
}
func TestPortraitBudget(t *testing.T) {
	_, _ = pickFixture(t)
	defer portraitReference.Store(nil)
	dir := t.TempDir()
	for i := range portraitBudget + 3 {
		portraitMock(t, dir, fmt.Sprintf("item%d.png", i), byte(i), i%3, "人像")
	}
	ctx, cancel := context.WithCancel(context.Background())
	p, e := portraitBuild(ctx, dir, nil, nil)
	if e != nil || p.accepted != portraitBudget {
		t.Fatal(p.summary(), e)
	}
	p, e = portraitBuild(ctx, dir, nil, nil)
	if e != nil || p.reused != portraitBudget || p.accepted != portraitBudget+3 {
		t.Fatal(p.summary(), e)
	}
	cancel()
	if _, e = portraitBuild(ctx, dir, nil, nil); e != context.Canceled {
		t.Fatal(e)
	}
}
func TestPortraitPreferenceRatio(t *testing.T) {
	isolatedSession(t)
	portraitStart()
	defer portraitStart()
	if e := portraitSettings([3]int{76, 15, 10}, false); e == nil {
		t.Fatal("invalid allocation")
	}
	if e := portraitSettings(portraitDefaults, true); e != nil {
		t.Fatal(e)
	}
	defer portraitSettings(portraitDefaults, false)
	if portraitRecord([]string{"人像"}, 3, false) || !portraitRecord([]string{"人像"}, 3, true) {
		t.Fatal("learning switch")
	}
	in := make([]int, 100)
	for i := range in {
		in[i] = i
	}
	counts := [3]int{}
	got := portraitMix(in, func(v int) int { return v }, func(v int) int { return 50 - v }, func(_ *int, k int) { counts[k]++ })
	slices.Sort(got)
	if !slices.Equal(in, got) || counts != portraitDefaults {
		t.Fatal(counts)
	}
	tags := portraitLabels([]subjectBox{{x: .41, w: .18, h: .4}})
	if !portraitTag(tags) || !slices.Contains(tags, "居中构图") || !slices.Contains(tags, "近景人像") {
		t.Fatal(tags)
	}
}
func TestPortraitCombinedSearch(t *testing.T) {
	now := time.Now()
	r := &catalogRow{AI: &aiMarks{Clean: 90}, CatalogItem: CatalogItem{Path: "test", Width: 5120, Height: 2880, AutoTags: []string{"蓝色", "雪山", "夜景"}}}
	q := aiParseSearch("找出适合双屏使用的蓝色风景图片，分辨率大于4K，最近一个月没有播放过", now)
	if !q.filter(r, false, 80, 60, now) {
		t.Fatal(q)
	}
	r.LastPlayed = now.Unix()
	if q.filter(r, false, 80, 60, now) {
		t.Fatal(q)
	}
	r.LastPlayed = 0
	r.Width = 3840
	r.Height = 2160
	if q.filter(r, false, 80, 60, now) {
		t.Fatal(q)
	}
	q = aiParseSearch("找出可能喜欢的夜景图片，画面干净，无水印，适合办公", now)
	if !q.liked || !q.filter(r, false, 80, 60, now) {
		t.Fatal(q)
	}
	r.AutoTags = append(r.AutoTags, "水印")
	if q.filter(r, false, 80, 60, now) {
		t.Fatal(q)
	}
	q = aiParseSearch("和当前壁纸风格相似，排除已经收藏的", now)
	if !q.current || q.filter(r, true, 85, 50, now) || !q.filter(r, false, 85, 50, now) {
		t.Fatal(q)
	}
}
func TestPortraitSensitivity(t *testing.T) {
	if flags := sensitiveText("身份证 4111 1111 1111 1111 发票 聊天截图 工作文档 亲子 QR CODE"); flags != riskID|riskCard|riskBill|riskChat|riskWork|riskPersonal|riskQR {
		t.Fatal(flags)
	}
	test := filepath.Join(t.TempDir(), "metadata.jpg")
	data, _ := hex.DecodeString("ffd8ffe1001e45786966000049492a0008000000010025880400010000001a000000")
	if e := os.WriteFile(test, data, 0600); e != nil || !sensitiveGPS(test) {
		t.Fatal("EXIF directory not found", e)
	}
	im := image.NewRGBA(image.Rect(0, 0, 29, 29))
	draw.Draw(im, im.Bounds(), image.White, image.Point{}, draw.Src)
	if sensitiveQR(im) {
		t.Fatal("blank marked QR")
	}
	for _, pt := range []image.Point{{4, 4}, {4, 18}, {18, 4}} {
		for y := range 7 {
			for x := range 7 {
				if m := min(x, y, 6-x, 6-y); m != 1 {
					im.Set(x+pt.X, y+pt.Y, color.Black)
				}
			}
		}
	}
	if !sensitiveQR(im) {
		t.Fatal("QR markers not found")
	}
}
func TestPortraitLocalOCR(t *testing.T) {
	if os.Getenv("WF_TEST_LOCAL_OCR") != "1" {
		t.Skip("optional Windows OCR")
	}
	isolatedSession(t)
	path := catTestPNG(t, t.TempDir(), "图 $ % ' (1).png", 320, 180, color.RGBA{255, 255, 255, 255})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	w, e := riskOCRStart(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer w.close()
	if flags, ok := w.inspect(path); !ok || flags != 0 {
		t.Fatal(flags, ok)
	}
}

func TestPortraitOldCatalogAndTraining(t *testing.T) {
	c := reviewFixture(t)
	oldModel := activePortrait.Swap(nil)
	oldRef := portraitReference.Swap(nil)
	defer activePortrait.Store(oldModel)
	defer portraitReference.Store(oldRef)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	root := filepath.Dir(a.Path)
	excluded := map[string]bool{}
	for i, key := range c.paths {
		if i > 1 {
			excluded[key] = true
			continue
		}
		r := c.rows[key]
		info, e := os.Stat(r.Path)
		if e != nil {
			t.Fatal(e)
		}
		r.Stamp = info.ModTime().UnixNano()
		r.AutoTags = append(r.AutoTags, "人像")
	}
	ref, e := portraitBuild(context.Background(), root, excluded, nil)
	if e != nil || ref.reused != 2 || ref.accepted != 2 {
		t.Fatal(ref.summary(), e)
	}
	if n := len(trainingCandidates(true)); n != 2 {
		t.Fatal(n)
	}
	pair := [2]tastePhoto{{digest: a.Digest}, {digest: b.Digest}}
	for range tasteRounds {
		if e = tasteChooseMode(pair, tasteLeft, true); e != nil {
			t.Fatal(e)
		}
	}
	tasteStop()
	tasteStart()
	f := tasteCurrent()
	if len(f.Portraits) != tasteRounds || len(f.Answers) != 0 {
		t.Fatal("portrait progress lost")
	}
	if tasteFor(a.AutoTags) != activePortrait.Load() || tasteFor([]string{"风景"}) != activeTaste.Load() {
		t.Fatal("mixed profiles")
	}
	hits, e := aiQuery(context.Background(), "portrait", "")
	if e != nil || len(hits) != 2 || hits[0].Item.Path != a.Path || hits[0].Personal <= hits[1].Personal {
		t.Fatal("unexpected ranking", len(hits), e)
	}
	if e = tasteFeedback(b.Path, 2); e != nil {
		t.Fatal(e)
	}
	if e = tasteFeedback(a.Path, -2); e != nil {
		t.Fatal(e)
	}
	hits, e = aiQuery(context.Background(), "portrait", "")
	if e != nil || len(hits) != 2 || hits[0].Item.Path != b.Path {
		t.Fatal("explicit feedback did not change ranking", len(hits), e)
	}
}
func TestPortraitRiskReview(t *testing.T) {
	c := reviewFixture(t)
	prev := sensitiveFlags.Swap(nil)
	defer sensitiveFlags.Store(prev)
	a := c.rows[c.paths[0]]
	a.Tags = []string{"聊天截图"}
	var progress atomic.Int64
	res := riskScan(context.Background(), false, nil, &progress)
	if res.err != nil || res.checked == 0 || len(res.rows) == 0 || res.rows[0].flags&riskChat == 0 {
		t.Fatal(res)
	}
	b, err := loadSensitive()
	if err != nil {
		t.Fatal(err)
	}
	b.Pending[a.Digest] = riskChat
	if err = b.save(); err != nil || !sensitivePending(a.Digest) {
		t.Fatal(err)
	}
	cards, err := aiQuery(context.Background(), "score", "")
	if err != nil || slices.ContainsFunc(cards, func(it aiCard) bool { return it.Item.Path == a.Path }) {
		t.Fatal(err)
	}
	b.Reviewed[a.Digest] = true
	delete(b.Pending, a.Digest)
	if err = b.save(); err != nil || sensitivePending(a.Digest) {
		t.Fatal(err)
	}
	res = riskScan(context.Background(), false, b.Reviewed, &progress)
	if res.err != nil || slices.ContainsFunc(res.rows, func(row riskRow) bool { return row.digest == a.Digest }) {
		t.Fatal(res)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if riskScan(ctx, false, nil, &progress).err != context.Canceled {
		t.Fatal("stop ignored")
	}
}
