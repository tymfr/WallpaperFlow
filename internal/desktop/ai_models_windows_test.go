package desktop

import (
	"context"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestAIKitTokenizer(t *testing.T) {
	table := map[string]int64{"[CLS]": 101, "[SEP]": 102, "[UNK]": 100, "中": 2, "文": 3, "wall": 4, "##paper": 5, "，": 6}
	ids, err := cnTokenize(" 中文，WallPaper \t xyz", table)
	want := [52]int64{101, 2, 3, 6, 4, 5, 100, 102}
	if err != nil || ids != want {
		t.Fatal(ids, err)
	}
	ids, err = cnTokenize(strings.Repeat("中", 1000), table)
	if err != nil || ids[50] != 2 || ids[51] != 102 {
		t.Fatal(ids, err)
	}
	if _, err = cnTokenize("\n  ", table); err == nil {
		t.Fatal("empty prompt")
	}
}

func TestAIKitCalibration(t *testing.T) {
	for _, tc := range []struct {
		bins  [10]float32
		score float64
	}{
		{[10]float32{1}, 0}, {[10]float32{9: 1}, 100}, {[10]float32{4: .5, 5: .5}, 50},
	} {
		x, e := nimaRating(tc.bins)
		if e != nil || math.Abs(x-tc.score) > 1e-5 {
			t.Fatal(x, e)
		}
	}
	for _, bins := range [][10]float32{{}, {1, -.2, .2}, {float32(math.NaN())}} {
		if _, e := nimaRating(bins); e == nil {
			t.Fatal("malformed output", bins)
		}
	}
	v := []float32{3, 4}
	if e := normalizeModelVector(v); e != nil || v[0] != .6 || v[1] != .8 {
		t.Fatal(e, v)
	}
	if e := normalizeModelVector([]float32{0}); e == nil {
		t.Fatal("zero norm accepted")
	}
}

func TestAIKitIntegrity(t *testing.T) {
	isolatedSession(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, kitImage.name), []byte("untrusted"), 0600); err != nil {
		t.Fatal(err)
	}
	if e := installAIKit(context.Background(), "chinese", dir, nil); e == nil || aiKitReady("chinese") {
		t.Fatal("bad source accepted")
	}
	if e := uninstallAIKit("../test"); e == nil {
		t.Fatal("bad kit name")
	}
	foreign := filepath.Join(aiKitDir("chinese"), kitVocab.name)
	if err := os.WriteFile(foreign, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if e := uninstallAIKit("chinese"); e == nil {
		t.Fatal("removed unverified model")
	}
	if _, e := os.Stat(foreign); e != nil {
		t.Fatal(e)
	}
	c, cancel := context.WithCancel(context.Background())
	cancel()
	if e := installAIKit(c, "nima", dir, nil); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

// Optional real-model check, using only the application's six built-in
// illustrations and a temporary profile. No downloads, registry or wallpaper.
func TestAIKitNative(t *testing.T) {
	root := os.Getenv("WF_AI_KIT_TEST")
	if root == "" {
		return
	}
	isolatedSession(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, e := initGraphics()
	if e != nil {
		t.Fatal(e)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	for _, kind := range []string{"nima", "chinese"} {
		if e = installAIKit(context.Background(), kind, root, func(s string) { t.Log(s) }); e != nil {
			t.Fatal(e)
		}
		if !aiKitReady(kind) {
			t.Fatal("not ready", kind)
		}
	}
	src := func(i int) string { return fixturePath("internal", "art", "welcome", string(rune('1'+i))+".jpg") }
	start := time.Now()
	func() {
		n, err := newNima(nimaPath())
		if err != nil {
			t.Fatal(err)
		}
		defer n.close()
		for i := range 6 {
			q, err := n.score(src(i))
			if err != nil || math.IsNaN(q) || q <= 0 || q >= 100 {
				t.Fatal(q, err)
			}
			t.Logf("Technical score #%d = %.2f", i+1, q)
		}
	}()
	t.Log("NIMA load plus 6 image scores", time.Since(start))
	start = time.Now()
	var vectors [6][1024]float32
	func() {
		c, err := newChineseImage(aiKitDir("chinese"))
		if err != nil {
			t.Fatal(err)
		}
		defer c.close()
		for i := range vectors {
			vectors[i], err = c.image(src(i))
			if err != nil {
				t.Fatal(err)
			}
		}
	}()
	t.Log("CN-CLIP RN50 load plus 6 images", time.Since(start))
	for _, prompt := range []string{"蓝色星空下的月亮和帆船", "日落夕阳", "森林", "沙漠", "雪山"} {
		start = time.Now()
		text, err := chineseQuery(aiKitDir("chinese"), prompt)
		if err != nil {
			t.Fatal(err)
		}
		var scores [6]float64
		for i, v := range vectors {
			for j, w := range v {
				scores[i] += float64(w) * float64(text[j])
			}
			if math.IsNaN(scores[i]) || scores[i] > 1 || scores[i] < -1 {
				t.Fatal("cosine", scores)
			}
		}
		t.Logf("%s %.4f in %v", prompt, scores, time.Since(start))
	}
	for _, kind := range []string{"nima", "chinese"} {
		if e = uninstallAIKit(kind); e != nil || aiKitReady(kind) {
			t.Fatal(kind, e)
		}
	}
}
