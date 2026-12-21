package desktop

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAIModelContract(t *testing.T) {
	if len(aiB32) != 2052 || len(aiLabels()) < 100 || len(aiCategories()) != 8 {
		t.Fatal("incomplete model bank")
	}
	seen := map[string]bool{}
	for _, prompt := range aiLabels() {
		if seen[prompt.label] || prompt.group == "" {
			t.Fatal(prompt.label)
		}
		seen[prompt.label] = true
		var vec [512]int8
		if !aiUnpack(aiPack(prompt.unit[:]), vec[:]) || math.Abs(aiSimilarity(vec, vec)-1) > 1e-6 {
			t.Fatal(prompt.label)
		}
		if prompt.label == "雪山" && !slices.Contains(aiClassify(prompt.unit), "雪山") {
			t.Fatal("missing exact match")
		}
	}
	for n, g := range map[int]string{0: "D", 59: "D", 60: "C", 70: "B", 80: "A", 90: "S", 95: "S+", 100: "S+"} {
		if aiGrade(n) != g {
			t.Fatal(n, g)
		}
	}
	f := aiFeature{Beauty: 80, Nima: 90, HasNima: true}
	q := qualityResult{Parts: [7]int{100, 60, 100, 80, 80, 80, 95}}
	m := aiMetrics(f, q)
	if m.Technical != 80 || m.Fit != 100 || aiMix(m, 50) != 82 {
		t.Fatal(m, aiMix(m, 50))
	}
	q.Notes = "疑似文字水印"
	if aiMetrics(f, q).Clean >= m.Clean {
		t.Fatal("missed warning")
	}
}
func TestAITasteAndPair(t *testing.T) {
	deskSession(t)
	aiRuntimeStart()
	defer aiRuntimeStop()
	s := aiStatus()
	if !s.Economy || !s.Fullscreen || !s.Battery || s.Auto {
		t.Fatal("unsafe defaults", s)
	}
	tags := []string{"雪山", "水彩", "治愈"}
	aiLearn(tags, 10)
	if aiAffinity(tags) != 60 || aiAffinity([]string{"城市"}) != 50 {
		t.Fatal(aiProfile())
	}
	if err := aiSetPair(6); err != nil {
		t.Fatal(err)
	}
	aiRuntimeStop()
	aiRuntimeStart()
	if aiProfile()["治愈"] != 60 || aiPairMode() != 6 {
		t.Fatal("lost preferences")
	}
	if err := aiResetProfile(); err != nil || len(aiProfile()) != 0 {
		t.Fatal(err)
	}
	first := &catalogRow{AI: &aiMarks{}, CatalogItem: CatalogItem{AutoTags: tags, Dominant: "#113355", Brightness: .88}}
	second := &catalogRow{AI: &aiMarks{}, Balance: 30, CatalogItem: CatalogItem{AutoTags: []string{"雪山", "水彩", "治愈", "夜景"}, Dominant: "#113355", Brightness: .09}}
	for mode := 1; mode <= 6; mode++ {
		if v := aiPairScore(mode, 1, 2, first, second); v < 95 {
			t.Fatal(mode, v)
		}
	}
	if aiRank("explore", "x", "today", 75, 50, 0) <= aiRank("explore", "x", "today", 75, 50, 5) {
		t.Fatal("explore repeats")
	}
	if aiRank("like", "x", "today", 75, 80, 0) <= aiRank("like", "x", "today", 75, 20, 0) {
		t.Fatal("likes not ranked")
	}
}
func TestAISearchIntent(t *testing.T) {
	now := time.Now()
	r := &catalogRow{AI: &aiMarks{Clean: 90}, CatalogItem: CatalogItem{Width: 3840, Height: 2160, Added: now.Unix(), AutoTags: []string{"雪山", "星空", "湖泊"}}}
	for _, s := range []string{"雪山", "找出最近半年收藏的图片中，最适合双屏显示的风景图片", "找出评分在 90 分以上，没有明显水印的动漫壁纸"} {
		q := aiParseSearch(s, now)
		if !q.filter(r, true, 95, 65, now) {
			t.Fatal(s, q)
		}
		if strings.Contains(s, "半年") && (q.after == 0 || q.filter(r, false, 95, 65, now)) {
			t.Fatal(s, q)
		}
		if strings.Contains(s, "评分") && (!q.clean || q.filter(r, true, 85, 65, now)) {
			t.Fatal(s, q)
		}
	}
}

func waitAIJob(t *testing.T) aiState {
	t.Helper()
	aiService.Lock()
	done := aiService.done
	aiService.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(time.Minute):
			aiCancel()
			t.Fatal("AI timeout")
		}
	}
	return aiStatus()
}
func TestAIPipeline(t *testing.T) {
	src := os.Getenv("WALLPAPERFLOW_CLIP_TEST")
	kit := os.Getenv("WF_AI_KIT_TEST")
	if src == "" || kit == "" {
		return
	}
	deskSession(t)
	aiRuntimeStart()
	defer aiRuntimeStop()
	pack := t.TempDir()
	for src, name := range map[string]string{src: "vision_model_quantized.onnx", filepath.Join(kit, kitNima.name): kitNima.name} {
		if e := copyLocalClip(src, filepath.Join(pack, name)); e != nil {
			t.Fatal(e)
		}
	}
	for _, test := range []struct{ kind, path string }{{"standard", pack}, {"chinese", kit}} {
		if e := aiInstall(test.kind, test.path); e != nil {
			t.Fatal(e)
		}
		t.Log(test.kind, waitAIJob(t).Message)
	}
	if !aiModelReady("clip") || !aiModelReady("nima") || !aiModelReady("chinese") {
		t.Fatal("failed to import kit")
	}
	photos, e := exampleFolder(0)
	if e != nil {
		t.Fatal(e)
	}
	first := filepath.Join(photos, "1.jpg")
	b, e := os.ReadFile(first)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(photos, "duplicate.jpg"), b, 0600); e != nil {
		t.Fatal(e)
	}
	current.Directories = []string{photos}
	if e = catalogStart(appBase, current.Directories); e != nil {
		t.Fatal(e)
	}
	defer catalogStop()
	catalogReady = true
	catTestWait(t, 15, func(items []CatalogItem) bool {
		return len(items) == 4 && !slices.ContainsFunc(items, func(it CatalogItem) bool { return it.Thumb == "" })
	})
	if e = catalogTags(first, []string{"手动"}); e != nil {
		t.Fatal(e)
	}
	if e = aiOptions(aiState{}); e != nil {
		t.Fatal(e)
	}
	if e = aiStart(); e != nil {
		t.Fatal(e)
	}
	aiPause(true)
	time.Sleep(120 * time.Millisecond)
	if !aiStatus().Paused || !aiStatus().Running {
		t.Fatal(aiStatus())
	}
	aiCancel()
	waitAIJob(t)
	if len(aiSlot) != 0 {
		t.Fatal("cancel held inference")
	}
	if e = aiStart(); e != nil {
		t.Fatal(e)
	}
	state := waitAIJob(t)
	if state.Failed != 0 || state.Indexed != 4 || state.Done != state.Total || len(aiSlot) != 0 {
		t.Fatal(state)
	}
	t.Log("index", state)
	c := catalogLive.Load()
	c.mu.RLock()
	scene := c.rows[catKey(first)].AI.SceneIndexed
	c.mu.RUnlock()
	if !scene {
		t.Fatal("missing scene analysis")
	}
	if e = setVisionMode(1); e != nil {
		t.Fatal(e)
	}
	a, err := newAIAnalyzer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	needNima := a.needNima
	a.close()
	if needNima {
		t.Fatal("light mode unexpectedly enabled NIMA")
	}
	if e = setVisionMode(0); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	query := func(mode, text string) []aiCard {
		t.Helper()
		v, e := aiQuery(ctx, mode, text)
		if e != nil {
			t.Fatal(mode, e)
		}
		return v
	}
	for _, mode := range []string{"score", "daily", "like", "explore", "top100"} {
		if total := len(query(mode, "")); total != 4 {
			t.Fatal(mode, total)
		}
	}
	if len(query("top1", "")) != 1 || len(query("best", "")) == 0 {
		t.Fatal("missing ranked group")
	}
	same := query("similar", first)
	if len(same) == 0 || same[0].Similarity < .999 {
		t.Fatal("duplicate similarity")
	}
	if got := query("search", "蓝色夜空下一只帆船"); len(got) < 1 || got[0].Similarity <= 0 || !got[0].HasNima {
		t.Fatal("semantic result")
	}
	ranked, e := semanticLibrary(ctx, semanticRequest{text: "蓝色夜空下一只帆船", level: 2, limit: 2})
	if e != nil || len(ranked.items) != 2 || ranked.ranked != 4 || ranked.nima < 2 {
		t.Fatal("semantic ranking", e, len(ranked.items), ranked.ranked, ranked.nima)
	}
	similar, e := semanticLibrary(ctx, semanticRequest{text: "蓝色夜空", level: 1, reference: first})
	if e != nil || len(similar.items) != 2 || similar.ranked != 2 {
		t.Fatal("image and text", e, len(similar.items), similar.ranked)
	}
	if e = aiSetTags(first, []string{"海边", "星空"}); e != nil {
		t.Fatal(e)
	}
	if e = aiPrefer(first, 10); e != nil || aiProfile()["海边"] != 60 {
		t.Fatal(e, aiProfile())
	}
	if e = aiStart(); e != nil {
		t.Fatal(e)
	}
	if st := waitAIJob(t); st.Failed != 0 || st.Done != 4 {
		t.Fatal(st)
	}
	if row, _ := catalogLookup(first); !slices.Equal(row.AutoTags, []string{"海边", "星空"}) {
		t.Fatal("correction lost")
	}
	if e = aiClearCache(); e != nil {
		t.Fatal(e)
	}
	st := waitAIJob(t)
	if st.Indexed != 0 || st.Auto || len(query("score", "")) != 0 {
		t.Fatal("clear", st)
	}
	if row, _ := catalogLookup(first); len(row.AutoTags) != 0 || !slices.Equal(row.Tags, []string{"手动"}) {
		t.Fatal("tags")
	}
	if contents, err := os.ReadFile(first); err != nil || !slices.Equal(contents, b) {
		t.Fatal("original changed")
	}
}
