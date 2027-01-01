package desktop

import (
	"errors"
	"os"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"photo-rotator/internal/photolab"
)

func TestBrief20Layout(t *testing.T) {
	for w := int32(206); w <= 4000; w++ {
		search, sizes := briefWidths20(w, false)
		if search < 40 || sizes[0] < 75 || sizes[1] < 40 {
			t.Fatal(w, search, sizes)
		}
		for _, size := range sizes {
			if size > 0 {
				search += size + 8
			}
		}
		if search != w {
			t.Fatal("header overflow", w, search)
		}
		s, hidden := briefWidths20(w, true)
		if s != w || hidden != [6]int32{} {
			t.Fatal("minimal layout", w)
		}
	}
}

func TestBrief20DayAndScoreBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 30, 0, 0, time.FixedZone("home", 8*3600))
	report := newBrief20(now, 0, []string{"a", "b"}, []string{"b"})
	if report.floor != 60 || report.midnight != time.Date(2026, 12, 24, 0, 0, 0, 0, now.Location()).UnixNano() {
		t.Fatal(report)
	}
	add := func(path string, stamp int64, ai, mine, pref int, dup, broken bool) {
		r := catalogRow{Ingested95: stamp, Digest: path, CatalogItem: CatalogItem{Path: path, Broken: broken}}
		if dup {
			r.DuplicateOf = "other"
		}
		report.add(r, reviewScore{ai, mine}, pref, true)
	}
	add("a", report.midnight, 0, 99, 80, false, false)
	add("b", report.midnight-1, 60, 96, 86, false, false)
	add("c", now.UnixNano(), -1, -1, -1, false, false)
	add("d", now.UnixNano()+1, 59, -1, 80, true, false)
	add("x", report.midnight, 1, 100, 100, false, true)
	if !slices.Equal(report.fresh, []string{"c", "a"}) || report.low != 2 || report.scores != 3 || report.duplicates != 1 || !slices.Equal(report.study, []string{"a"}) || !slices.Equal(report.matches, []string{"a"}) {
		t.Fatal(report)
	}
}

func TestBrief20Lighting(t *testing.T) {
	if !strings.Contains(frameAdvice20(photolab.Vision{}), "未识别") {
		t.Fatal("invented subject")
	}
	for _, side := range []int{-1, 0, 1} {
		light := light20{side: side, manual: true}
		if recallLight20(light.stamp()[2:]) != light || !strings.Contains(light.guidance(""), "缺少亮度分析") || !strings.Contains(light.html(), light.direction()) {
			t.Fatal(light)
		}
		if strings.Contains(light.html(), "反光板") != (side != 0) {
			t.Fatal("fill placement", side)
		}
		light.scenic = true
		if strings.Contains(light.html(), "反光板") {
			t.Fatal("incompatible light")
		}
	}
	l := light20{side: 1}
	for _, want := range []int{-1, 1, 0} {
		l.cycle()
		if !l.manual || l.side != want {
			t.Fatal("lamp cycle", l)
		}
	}
	l.cycle()
	if l.manual || recallLight20("试拍主光   unknown").manual {
		t.Fatal("invalid light retained")
	}
}

func TestBrief20Native(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	pics := journalFixtures(t, 0)
	prefs.Favorites = pics[2:4]
	prefs.Excluded = pics[3:4]
	prefs.ScoreGate = scoreGate{Minimum: 100}
	oldModel := activeTaste.Swap(&tasteModel{file: tasteFile{Six: &taste6Prefs{Current: &taste6Model{Intercept: 92}}}})
	defer activeTaste.Store(oldModel)
	c := catalogLive.Load()
	c.mu.Lock()
	for _, key := range c.paths {
		c.rows[key].Ingested95 = time.Now().UnixNano()
	}
	r := c.rows[catKey(pics[1])]
	r.AI = &aiMarks{Version: aiVersion, Technical: 30, Color: 40, Clean: 45, Composition: 40}
	c.mu.Unlock()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if err := renderInit(appBase); err != nil {
		t.Fatal(err)
	}
	defer renderStop()
	if err := register(briefClass20, briefProc20, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	briefRegistered20 = true
	h, e := createWindow(0x08000080, briefClass20, title, wsPopup|0x02000000, -18000, -18000, 824, 500, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupBrief20(h)
	user.NewProc("ShowWindow").Call(h, 4)
	send(h, wmCommand, 10, 0)
	settle := func() {
		waitPhotoLibrary(t, func() bool {
			send(h, wmTimer, 1, 0)
			return brief20.done && !slices.ContainsFunc(brief20.pictures[:], func(p deskPreview) bool { return p.waiting })
		})
	}
	settle()
	if brief20.data.low != 1 || len(brief20.data.matches) != 0 || len(brief20.data.study) != 1 || len(brief20.data.fresh) != len(pics) {
		t.Fatal("wrong counters", brief20.data)
	}
	prefs.ScoreGate = scoreGate{}
	send(h, wmCommand, 10, 0)
	settle()
	if !slices.Equal(brief20.data.matches, []string{pics[1]}) || brief20.pictures[1].file != pics[1] || len(brief20.pictures[1].pixels) == 0 {
		t.Fatal("missing prediction or thumbnail", brief20.data)
	}
	if name := os.Getenv("WF_BRIEF20_PREVIEW"); name != "" {
		previous := mainWindow
		mainWindow = h
		defer func() { mainWindow = previous }()
		capturePlayer(t, name, 824, 500)
	}
	prefs.Safety = true
	if brief20.action(briefLearn20) == nil {
		t.Fatal("private action")
	}
	send(h, wmTimer, 1, 0)
	if brief20.h != 0 || len(brief20.data.fresh) > 0 || brief20.pictures[1].pixels != nil {
		t.Fatal("privacy cleanup")
	}
}
