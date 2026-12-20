package desktop

import (
	"context"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestTasteReportRetention(t *testing.T) {
	now := time.Date(2026, 1, 1, 18, 0, 0, 0, time.Local)
	a := &taste4Book{weights: map[string]int{"汉服": 6, "森林": -5, "风景": 0}, examples: map[string]taste4Example{"x": {tags: []string{"汉服"}}}}
	f := tasteFile{Ratings: []photoRating{{Score: 98, Digest: "x"}}}
	for i := range 37 {
		for range 2 {
			f.Trend = reportRecord(f, a, now.AddDate(0, 0, i))
		}
	}
	if len(f.Trend) != 30 || f.Trend[0].Day != "2026-02-06" || f.Trend[29].Day != "2026-01-08" || f.Trend[0].High != 1 || !slices.Equal(f.Trend[0].Like, []string{"汉服"}) || !slices.Equal(f.Trend[0].Avoid, []string{"森林"}) {
		t.Fatal("daily snapshot")
	}
	if n, counts := reportHigh(f, a); n != 1 || counts["汉服"] != 1 {
		t.Fatal("common features")
	}
	f.Blocked = map[string]bool{"x": true}
	if n, _ := reportHigh(f, a); n != 0 {
		t.Fatal("blocked sample")
	}
	if pts := radarPoints([]taste4Dimension{{Evidence: 4}, {Evidence: 0}}, 100, true); pts[0].Y != 183 || pts[1].Y != 283 {
		t.Fatal("radar scale")
	}
}
func TestTasteReportNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	prior := mainWindow
	defer func() { mainWindow = prior }()
	if !reportRegistered {
		if e := register(reportClass, reportProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		reportRegistered = true
	}
	h, e := createWindow(0x08000080, reportClass, "", wsPopup|0x02000000, -18000, -18000, 908, 590, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	setupReport(h)
	defer closeReport()
	u := report
	if len(u.dimensions) != 16 {
		t.Fatal("axes")
	}
	r := c.rows[c.paths[0]]
	r.AutoTags = []string{"汉服", "古典", "森林", "逆光"}
	src, _ := ratingSource(r.Path)
	if e := savePhotoRating(r.Path, src, 96, false); e != nil {
		t.Fatal(e)
	}
	i := slices.Index(u.tags, "汉服")
	if i < 0 {
		t.Fatal("missing control")
	}
	setSelection(u.selector, i)
	for _, id := range []uintptr{reportMore, reportMore, reportLess} {
		send(u.controls[id], 0xf5, 0, 0)
	}
	if tasteCurrent().TagBoost["汉服"] != 2 || u.high != 1 || len(tasteCurrent().Trend) != 1 {
		t.Fatal("tag correction or snapshots")
	}
	if _, err := aiQuery(context.Background(), "daily", ""); err != nil {
		t.Fatal(err)
	}
	if out := os.Getenv("WF_REPORT_CAPTURE"); out != "" {
		user.NewProc("ShowWindow").Call(h, 4)
		capturePlayer(t, out, 908, 590)
	}
	send(u.controls[reportDefault], 0xf5, 0, 0)
	if tasteCurrent().TagBoost["汉服"] != 0 || len(tasteCurrent().Ratings) != 1 {
		t.Fatal("reset changed ratings")
	}
	send(u.controls[reportHistory], 0xf5, 0, 0)
	if !u.history {
		t.Fatal("trend tab")
	}
	f := tasteCurrent()
	f.Trend = nil
	if err := tasteStoreProfile(f, false); err != nil {
		t.Fatal(err)
	}
	tasteStop()
	tasteStart()
	if len(tasteCurrent().Trend) != 0 || len(tasteCurrent().Ratings) != 1 {
		t.Fatal("clear trends failed")
	}
	if err := taste4SetTag("汉服", 4); err != nil || len(tasteCurrent().Trend) != 1 {
		t.Fatal("expected new local feedback")
	}
	if err := clearRatingsAndTrend(); err != nil {
		t.Fatal(err)
	}
	tasteStop()
	tasteStart()
	if f := tasteCurrent(); len(f.Trend) != 0 || len(f.Ratings) != 0 || f.TagBoost["汉服"] != 4 {
		t.Fatal("ratings purge retained trends or removed independent adjustments")
	}
	prefs.Safety = true
	closeTaste()
	if report != nil {
		t.Fatal("private report")
	}
}
