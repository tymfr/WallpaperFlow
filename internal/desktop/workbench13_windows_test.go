package desktop

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"photo-rotator/internal/culling"
	"photo-rotator/internal/photolab"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReview13(t *testing.T) {
	v := photolab.Vision{Confidence: .6, X: .08, Y: .25, Highlights: .18, Tone: "暖", Light: "逆光"}
	a := review13(v)
	if !strings.Contains(a[0], "左上") || !strings.Contains(a[1], "18%") || !strings.Contains(a[2], "边缘") {
		t.Fatal(a)
	}
	if match13(inspirationShot{Tone: "暖", Light: "逆光"}, v) != 2 || match13(inspirationShot{}, photolab.Vision{}) != 0 {
		t.Fatal("match")
	}
	if !strings.Contains(review13(photolab.Vision{})[0], "没有") {
		t.Fatal("unsupported claim")
	}
	stats := keeperSummary13([]cullInfo{{key: "a", focal13: "85 mm"}, {key: "b", focal13: "85 mm"}}, map[string]int{"a": cullKeep})
	if !strings.Contains(stats[2], "50%") {
		t.Fatal(stats)
	}
}
func TestPair13Integration(t *testing.T) {
	privateTest(t)
	src := journalFixtures(t, 0)[0]
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	jpg := filepath.Join(dir, "IMG.JPG")
	raw := filepath.Join(dir, "img.NEF")
	xmp := filepath.Join(dir, "img.xmp")
	for _, p := range []string{jpg, raw} {
		if err = os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	scan := func() cullSet { return cullScan(ctx, dir, culling.Default(), &atomic.Int64{}) }
	set := scan()
	if set.err != nil || len(set.info) != 1 || set.info[0].raw13 != raw {
		t.Fatal(set.err, len(set.info))
	}
	jobs := []rating13{{set.shots[0], raw, 4}}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	exportRatings13(cancelCtx, jobs)
	if _, err := os.Stat(xmp); !os.IsNotExist(err) {
		t.Fatal("cancelled export")
	}
	msg := exportRatings13(ctx, jobs)
	buf, err := os.ReadFile(xmp)
	var doc struct {
		Description struct {
			Rating int `xml:"http://ns.adobe.com/xap/1.0/ Rating,attr"`
		} `xml:"RDF>Description"`
	}
	if err != nil || xml.Unmarshal(buf, &doc) != nil || doc.Description.Rating != 4 {
		t.Fatal(msg, string(buf), err)
	}
	jobs[0].stars = 1
	exportRatings13(ctx, jobs)
	after, _ := os.ReadFile(xmp)
	if string(after) != string(buf) {
		t.Fatal("overwritten")
	}
	if err = os.WriteFile(filepath.Join(dir, "IMG.ARW"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if next := scan(); len(next.info) != 1 || next.info[0].raw13 != "" {
		t.Fatal("ambiguous raw pair")
	}
	for _, p := range []string{jpg, raw} {
		b, _ := os.ReadFile(p)
		if string(b) != string(data) {
			t.Fatal("modified source")
		}
	}
}
