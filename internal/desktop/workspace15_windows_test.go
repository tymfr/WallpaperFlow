package desktop

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"photo-rotator/internal/culling"
	"photo-rotator/internal/photolab"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRaw15Integration(t *testing.T) {
	privateTest(t)
	var data bytes.Buffer
	data.WriteString("camera header")
	for _, size := range []int{96, 256} {
		if e := jpeg.Encode(&data, image.NewRGBA(image.Rect(0, 0, size, size)), nil); e != nil {
			t.Fatal(e)
		}
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "demo.NEF")
	if e := os.WriteFile(path, data.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if e := writeRating13(path, 5); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	set := cullScan(ctx, dir, culling.Default(), &atomic.Int64{})
	if set.err != nil || len(set.info) != 1 || set.info[0].external15 != 5 || set.info[0].width != 256 || set.info[0].raw13 != path {
		t.Fatal("scan", set.err, set.info)
	}
	frame := cullFrameFor(ctx, set.shots[0], renderSize{100, 80}, 1, .5, .5)
	if len(frame.pixels) != 100*80*4 || frame.crop.x != 78 {
		t.Fatal(frame.note, frame.crop)
	}
	saved, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(saved, data.Bytes()) {
		t.Fatal("original modified")
	}
	if _, err := embedded15(ctx, strings.NewReader("incomplete\xff\xd8\xff")); err == nil {
		t.Fatal("accepted invalid preview")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := embedded15(cancelCtx, &data); err != context.Canceled {
		t.Fatal(err)
	}
}
func TestXMP15(t *testing.T) {
	for _, test := range []struct {
		x string
		n int
	}{
		{"<x:Rating>4</x:Rating>", 4}, {"<x:Rating>7</x:Rating>", 0}, {"<Rating>3</Rating>", 0}, {"<x:Rating>3", 0}, {"<x:Rating>3</x:Rating><x:Rating>4</x:Rating>", 0},
	} {
		if got := parseXMP15(strings.NewReader(`<r xmlns:x="http://ns.adobe.com/xap/1.0/">` + test.x + "</r>")); got != test.n {
			t.Fatal(test, got)
		}
	}
}
func TestPhoto15(t *testing.T) {
	src := []byte{0, 0, 0, 255, 255, 255, 255, 255, 40, 40, 40, 255}
	old := bytes.Clone(src)
	a := exposure15(src, 1)
	if a[0] != 255 || a[6] != 255 || exposure15(src, 2)[8] <= 40 || exposure15(src, 3)[8] >= 40 || !bytes.Equal(src, old) {
		t.Fatal("tone preview")
	}
	p := inspirationProject{}
	p.Fields[0] = "杭州人像"
	s := inspirationShot{Focal: 85, Tone: "暖调"}
	if !boardMatches15("找一些暖色的长焦人像", p, s) || boardMatches15("冷色", p, s) {
		t.Fatal("search")
	}
	m := months15{}
	m.add(202512, "暖")
	m.add(202512, "暖")
	if m.top(202512) != "" {
		t.Fatal("small sample")
	}
	m.add(202512, "冷")
	if !strings.Contains(m.top(202512), "2/3") {
		t.Fatal(m)
	}
	v := photolab.Vision{Cols: 3, Rows: 3, Tone: "暖调", Highlights: .2}
	if !strings.Contains(evidence15(v), "20.0%") || !strings.Contains(localAdvice15("曝光", v), "20%") || threads15() < 1 || threads15() > 4 {
		t.Fatal("context")
	}
}
func BenchmarkPreview15(b *testing.B) {
	src := make([]byte, 1920*1080*4)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = exposure15(src, 2)
	}
}
