package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"photo-rotator/internal/photolab"
	"photo-rotator/internal/preference"
	"photo-rotator/internal/rotation"
	"photo-rotator/internal/spaces"
)

func TestTastePortraitSignals(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	cfg := rotation.Default()
	cfg.Mode = rotation.Aesthetic
	items := rotationItems([]string{a.Path, b.Path}, cfg, time.Now().Unix(), map[string]int{a.Digest: 18, b.Digest: -18})
	if len(items) != 2 || items[a.Path].Discovery != items[a.Path].Quality-36 || items[b.Path].Discovery != items[b.Path].Quality+36 {
		t.Fatal(items)
	}
	src, ok := ratingSource(a.Path)
	if !ok {
		t.Fatal("no rating")
	}
	if err := savePhotoRating(a.Path, src, 30, false); err != nil {
		t.Fatal(err)
	}
	if _, ok := rotationItems([]string{a.Path}, cfg, time.Now().Unix(), nil)[a.Path]; ok {
		t.Fatal("low-rated work entered discovery")
	}
}

func TestTastePortraitSpaceOrder(t *testing.T) {
	c := ratingFixture(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	a.Tags = []string{"暖色"}
	old, oldMood, oldMode := photoServiceUI, spaceMood, sceneRuntime.mode
	defer func() { photoServiceUI, spaceMood, sceneRuntime.mode = old, oldMood, oldMode }()
	sceneRuntime.mode, spaceMood = 0, 0
	prefs.Adaptive = false
	prefs.Rotation = rotation.Config{Mode: rotation.Aesthetic, Ratio: [3]int{0, 100, 0}}
	photoServiceUI = &photoService{report: photoReport{Axes: []preference.Axis{{}}, Signals: map[string]int{a.Digest: 18, b.Digest: -18}}}
	p := &playlist{dirs: current.Directories, queue: []string{a.Path, b.Path}}
	pick := func(want string, prev ...flowStep) photoSet {
		t.Helper()
		got, err := p.chooseRotation(make(photoSet, 1), prev)
		if err != nil || len(got) != 1 || got[0] != want {
			t.Fatalf("mood %d: got %v, %v, want %s", spaceMood, got, err, want)
		}
		return got
	}
	pick(b.Path)
	spaceMood = spaces.Warm
	warm := pick(a.Path)
	pick(b.Path, flowStep{paths: warm})
	p.shown = warm
	p.commitRotation(nil)
	pick(b.Path)
	spaceMood = 0
	p.shown = nil
	// Worker completion must change unreserved choices while retaining history.
	photoServiceUI.report = photoReport{Axes: []preference.Axis{{}}, Signals: map[string]int{a.Digest: -18, b.Digest: 18}}
	pick(b.Path)
	if p.deck.entries[a.Path].Discovery != p.deck.entries[a.Path].Quality+36 || !p.rounds[0][a.Digest] {
		t.Fatal("stale profile or lost history")
	}
}

func TestTastePortraitNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	defer closeTastePortrait()
	services = true
	defer func() { services = false }()
	wall = &playlist{dirs: current.Directories}
	prefs.Rotation = rotation.Default()
	prefs.Rotation.Days = 7
	old := photoServiceUI
	defer func() { photoServiceUI = old }()
	l := &photoService{ctx: context.Background(), summaries: map[string]photoSample{}}
	photoServiceUI = l
	now := time.Now()
	for i := range 100 {
		key := fmt.Sprintf("%064d", i+1)
		age := -30
		if i >= 11 && i < 26 {
			age = -111
		}
		comp := "三分法"
		switch {
		case i >= 70:
			comp = "多重重心"
		case i >= 64 || i == 29:
			comp = "对称构图"
		case i >= 57 || i >= 27 && i < 29:
			comp = "偏置构图"
		case i >= 35 || i >= 23 && i < 27:
			comp = "留白构图"
		case i >= 32 || i >= 16 && i < 23:
			comp = "中心构图"
		}
		l.rows = append(l.rows, photoMember{digest: key, added: now.AddDate(0, 0, age).Unix(), liked: i < 30})
		l.summaries[key] = photoSample{Composition: comp, EXIF: photolab.EXIF{Focal: float64(i + 1)}}
	}
	l.makeReport()
	if err := openTastePortrait(); err != nil {
		t.Fatal(err)
	}
	u := personalPortrait
	if u == nil || u.current().Favorite != 0 || u.current().Suggestion != 5 || len(u.report.Signals) != 100 {
		t.Fatal("profile not available")
	}
	for term, want := range map[string]uintptr{"审美学习": idNavTaste, "推荐权重": idNavTaste, "审美训练营": idTrain85, "两张对比": idTrain85, "个性化学习": idPersonalLab, "我的审美 DNA": tpDNA, "审美画像 2.0": idSalonTaste} {
		rows := quickActions([]string{term})
		if len(rows) != 1 || rows[0].action != want {
			t.Errorf("%s: %v", term, rows)
		}
	}
	if h, _, _ := user.NewProc("GetDlgItem").Call(u.h, idNavTaste); h == 0 {
		t.Fatal("missing weights shortcut")
	}
	for i, items := range [][]navItem{tastePractice, tasteReports} {
		h, _, _ := user.NewProc("GetDlgItem").Call(u.h, tpPractice+uintptr(i))
		if h == 0 || int(send(h, 0x146, 0, 0)) != len(items)+1 {
			t.Fatal("missing taste tools", i)
		}
	}
	if dest := os.Getenv("WF_TASTE40_CAPTURE"); dest != "" {
		prior := mainWindow
		mainWindow = u.h
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x181)
		capturePlayer(t, filepath.Join(dest, "taste40.png"), portraitW, portraitH)
		mainWindow = prior
	}
	setSelection(u.group, 4)
	send(u.h, wmCommand, tpGroup|1<<16, u.group)
	send(u.h, wmCommand, tpNext, 0)
	if u.axis != 4 || u.index != portraitPage {
		t.Fatal("pager", u.axis, u.index)
	}
	if err := openRotationDashboard(mainWindow); err != nil {
		t.Fatal(err)
	}
	defer closeRotationDashboard()
	d := &dashboardRotation
	setSelection(d.mode, int(rotation.Aesthetic-1))
	setText(d.ratio[0], "73")
	setText(d.ratio[1], "111")
	setText(d.ratio[2], "0")
	send(u.h, wmCommand, tpRotation, 0)
	if editText(d.ratio[1]) != "111" || rotationAction(1) == nil || prefs.Rotation.Mode != rotation.Once {
		t.Fatal("strategy draft lost or invalid share accepted")
	}
	setText(d.ratio[1], "27")
	if err := rotationAction(1); err != nil {
		t.Fatal(err)
	}
	if u.strategy != activeRotationLabel() {
		t.Fatal("stale strategy")
	}
	var saved preferences
	if err := readJSON("preferences.json", &saved); err != nil || saved.Rotation.Mode != rotation.Aesthetic || saved.Rotation.Ratio != [3]int{73, 27, 0} || saved.Rotation.Days != 7 {
		t.Fatal(saved, err)
	}
	if selected(dashboardRotation.mode) != int(rotation.Aesthetic-1) || editText(dashboardRotation.ratio[1]) != "27" {
		t.Fatal("dashboard out of sync")
	}
	if !slices.Equal(wall.dirs, current.Directories) {
		t.Fatal("changed source")
	}
	prefs.Safety = true
	send(u.h, wmTimer, tpTimer, 0)
	if tastePortraitWindow() != 0 {
		t.Fatal("stale private view")
	}
}
