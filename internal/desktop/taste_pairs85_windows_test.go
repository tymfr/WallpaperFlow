package desktop

import (
	"errors"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"photo-rotator/internal/photolab"
)

func TestPairSignals85(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	a.AutoTags = []string{"汉服"}
	b.AutoTags = []string{"旗袍"}
	if x, y := photoScore85(nil); x != -1 || y != -1 {
		t.Fatal("missing scores", x, y)
	}
	q, base := photoScore85(a)
	if base != -1 || q != 86 {
		t.Fatal(q, base)
	}
	pair := [2]tastePhoto{{a.Path, a.Thumb, a.Digest}, {b.Path, b.Thumb, b.Digest}}
	if err := tasteStore(tasteFile{Answers: []tasteAnswer{{Left: a.Digest, Right: b.Digest, Choice: tasteLeft}}, Predictions: [3][]int{{1}}}); err != nil {
		t.Fatal(err)
	}
	_, before := photoScore85(a)
	_, other := photoScore85(b)
	if before <= other {
		t.Fatal("missing preference", before, other)
	}
	v := pairReview85{at: 1, snapshot: activeTaste.Load()}
	if err := v.replace(pair, tasteRight); err != nil {
		t.Fatal(err)
	}
	if v.replace(pair, tasteLeft) == nil {
		t.Fatal("stale view")
	}
	if got := tasteCurrent(); got.Answers[0].Choice != tasteRight || got.Predictions[0][0] != 0 {
		t.Fatal("outdated prediction")
	}
	if _, now := photoScore85(a); now >= before {
		t.Fatal("correction ignored")
	}
	tasteStop()
	tasteStart()
	if got := tasteCurrent(); len(got.Answers) != 1 || got.Answers[0].Choice != tasteRight {
		t.Fatal("correction not retained")
	}
	f := tasteCurrent()
	f.Ratings = []photoRating{{Digest: a.Digest, Score: 100, Original: q, AI: true}}
	if err := tasteStore(f); err != nil {
		t.Fatal(err)
	}
	if quality, p := photoScore85(a); quality != q || p == 100 {
		t.Fatal("manual override leaked into quality or prediction", quality, p)
	}
	if x, ok := personalRating(a.Digest); !ok || x.Score != 100 {
		t.Fatal("lost rating")
	}
}

func TestPairFeedbackAcrossModes85(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	pair := [2]tastePhoto{{a.Path, a.Thumb, a.Digest}, {b.Path, b.Thumb, b.Digest}}
	entry := tasteAnswer{Left: a.Digest, Right: b.Digest, Choice: tasteRight}
	f := tasteFile{Day: time.Now().Format(time.DateOnly), DailyStart: 1, Daily: []tasteAnswer{entry, entry}, Portraits: []tasteAnswer{entry}}
	if err := tasteStore(f); err != nil {
		t.Fatal(err)
	}
	for mode := 1; mode <= 2; mode++ {
		v := pairReview85{at: 1, mode: mode, snapshot: activeTaste.Load()}
		if err := v.replace(pair, tasteSkip); err != nil {
			t.Fatal(err)
		}
	}
	got := tasteCurrent()
	if got.Daily[0] != entry || got.Daily[1].Choice != tasteSkip || got.Portraits[0].Choice != tasteSkip {
		t.Fatal("wrong correction")
	}
	if v := pairEvidence85(got); v[a.Digest] != -1 || v[b.Digest] != 2 {
		t.Fatal(v)
	}
	v := pairReview85{at: 1, mode: 2, snapshot: activeTaste.Load()}
	prefs.Safety = true
	if v.replace(pair, tasteLeft) == nil {
		t.Fatal("private correction")
	}
}

func TestPairNative85(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if err := register(tasteClass, tasteProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	tasteRegistered = true
	h, e := createWindow(0x08000080, tasteClass, title, wsPopup|0x02000000, -18000, -18000, tasteWidth, tasteHeight, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupTaste(h)
	defer closeTaste()
	u := tasteView
	before := u.pair
	if before[0].digest == "" {
		t.Fatal("no candidates")
	}
	send(h, wmCommand, trainReveal85, 0)
	if !u.review.reveal {
		t.Fatal("hidden")
	}
	dc, _, _ := user.NewProc("GetDC").Call(h)
	u.paint(dc)
	user.NewProc("ReleaseDC").Call(h, dc)
	send(h, wmCommand, trainA, 0)
	setSelection(u.review.combo, 1)
	send(h, wmCommand, trainHistory85|1<<16, u.review.combo)
	if u.review.at != 1 || before[0].digest != u.pair[0].digest || before[1].digest != u.pair[1].digest {
		t.Fatal("missing review", u.notice)
	}
	send(h, wmCommand, trainB, 0)
	if f := tasteCurrent(); len(f.Answers) != 1 || f.Answers[0].Choice != tasteRight {
		t.Fatal("failed to correct", u.notice)
	}
}

func TestPhotoChecklist85(t *testing.T) {
	privateTest(t)
	paths := journalFixtures(t, 0)
	u := studyUI{}
	u.shot = studyShot{ready: true, path: paths[0], rec: photoRecord{Digest: "x", Vision: photolab.Vision{Confidence: 0, Highlights: .05, Shadows: .12}}}
	if u.critiqueReady85() || !strings.Contains(u.critiqueLines85()[0][0], "不明确") {
		t.Fatal("false certainty")
	}
	p, err := u.makeChecklist85(time.Now())
	if err != nil || !strings.Contains(p.Fields[5], "未记录") || !strings.Contains(p.Fields[5], "示例器材") {
		t.Fatal("invented metadata", p, err)
	}
	u.other = studyShot{ready: true, path: paths[1], rec: photoRecord{Digest: "y", Vision: photolab.Vision{Brightness: .9}}}
	if !u.critiqueReady85() || !strings.Contains(u.priority85(), "光影") {
		t.Fatal(u.priority85())
	}
	p, err = u.makeChecklist85(time.Now())
	if err != nil || len(p.Shots) != 1 || p.Shots[0].Own || !strings.Contains(p.Fields[7], "对照图") {
		t.Fatal(err, p)
	}
	prefs.Safety = true
	if _, e := u.makeChecklist85(time.Now()); e == nil {
		t.Fatal("private checklist")
	}
}
