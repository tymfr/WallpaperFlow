package desktop

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestQuickSearchAnalysisAliases(t *testing.T) {
	for term, want := range map[string]uintptr{"AI 工作台": idAIStudio, "智能分析": idAIStudio, "视觉中心": idVisionHub, "模型管理": idVisionHub, "本地影像助理": idAssistant95, "审美模型 6.0": idModel6} {
		rows := quickActions([]string{term})
		if len(rows) != 1 || rows[0].action != want {
			t.Errorf("%q: got %+v, want only %d", term, rows, want)
		}
	}
}

func TestQuickSearchMatches(t *testing.T) {
	c := ratingFixture(t)
	r := c.rows[c.paths[0]]
	r.Tags = []string{"Pastel"}
	list := quickPhotos(context.Background(), c, []string{"星河", "pastel"})
	if len(list) != 1 || list[0].path != r.Path {
		t.Fatal("filename + tag match")
	}
	r.Broken = true
	if len(quickPhotos(context.Background(), c, []string{"星河"})) != 0 {
		t.Fatal("broken photo surfaced")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if len(quickPhotos(ctx, c, []string{"夜"})) != 0 {
		t.Fatal("ignored cancellation")
	}
	if len(quickActions([]string{"任务中心"})) != 1 {
		t.Fatal("command missing")
	}
}

func TestQuickSearchHiddenWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !quickRegistered {
		if err := register(qsClass, quickProc, whiteBrush); err != nil {
			t.Fatal(err)
		}
		quickRegistered = true
	}
	if err := atomicJSON(dataPath("albums.json"), albumBook{Albums: []album{{Name: "夏日小景", Query: "夏日"}}}); err != nil {
		t.Fatal(err)
	}
	h, e := createWindow(0x8000080, qsClass, "", wsPopup, -18000, -18000, 634, 458, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupQuickSearch(h)
	defer closeQuickSearch()
	u := quick
	if len(u.items) == 0 {
		t.Fatal("no actions")
	}
	if !quickSearchMessage(message{ID: 0x100, Window: u.input, WParam: 40}) || send(u.list, 0x188, 0, 0) != 1 {
		t.Fatal("keyboard navigation")
	}
	setText(u.input, "夏日小景")
	if len(u.items) != 1 || u.items[0].name != "夏日小景" {
		t.Fatal("album search")
	}
	setText(u.input, "雪山")
	setText(u.input, "星河入梦")
	deadline := time.Now().Add(3 * time.Second)
	for u.found != nil && time.Now().Before(deadline) {
		send(h, wmTimer, qsTimer, 0)
		time.Sleep(time.Millisecond)
	}
	if len(u.items) != 1 || !strings.Contains(u.items[0].name, "星河入梦") {
		t.Fatal("stale results", len(u.items))
	}
	quickSearchMessage(message{ID: 0x100, Window: u.input, WParam: 27})
	if quick != nil {
		t.Fatal("Esc")
	}
	prefs.Safety = true
	if openQuickSearch() != nil || quick != nil {
		t.Fatal("private search")
	}
}
