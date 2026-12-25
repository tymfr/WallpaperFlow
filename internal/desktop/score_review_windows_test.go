package desktop

import (
	"os"
	"photo-rotator/internal/rotation"
	"strings"
	"testing"
)

func TestScoreGateBounds(t *testing.T) {
	for _, x := range []string{"-1", "101", "2.5", "", "x"} {
		if _, err := scoreNumber(x); err == nil {
			t.Fatal(x)
		}
	}
	for _, c := range []struct {
		ai, mine int
		ok       bool
	}{{59, -1, false}, {60, -1, true}, {100, 0, false}, {0, 60, true}, {-1, -1, true}, {-1, 59, false}} {
		if (scoreGate{Minimum: 60}).allows(reviewScore{c.ai, c.mine}) != c.ok {
			t.Fatal(c)
		}
	}
	if (scoreGate{Minimum: 60, HideUnknown: true}).allows(reviewScore{-1, -1}) {
		t.Fatal("unscored")
	}
}

func TestScoreBatchRotation(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	c := catalogLive.Load()
	old := services
	defer func() { services = old }()
	services = true
	prefs.Recommend = false
	prefs.Rotation = rotation.Default()
	a, b, d := paths[0], paths[1], paths[2]
	c.rows[catKey(a)].AI = &aiMarks{Version: aiVersion, Technical: 5, Fit: 5, Aesthetic: 5, Composition: 5, Color: 5, Clean: 5}
	c.rows[catKey(d)].AI = nil
	prefs.ScoreGate = scoreGate{Minimum: 60, HideUnknown: true}
	if scoreAllowed(a) || !scoreAllowed(b) || scoreAllowed(d) {
		t.Fatal("gate", rowScore(c.rows[catKey(a)]), rowScore(c.rows[catKey(b)]))
	}
	wall.pending = photoSet{a, b}
	wall.forward = []photoSet{{d, b}}
	wall.scoreReservations()
	if len(wall.pending) != 0 || len(wall.forward) != 0 || len(wall.rotationDeck().entries) != 1 {
		t.Fatal("reserved low score", wall.pending, wall.forward, len(wall.rotationDeck().entries))
	}
	low := scoreFilter{mode: byAI, max: 59}
	rows := scoreLibrary(low)
	unknown := scoreLibrary(scoreFilter{mode: unscoredOnly})
	if len(rows) == 0 || len(unknown) != 1 {
		t.Fatal("review", len(rows), len(unknown))
	}
	if err := rateScoreEntries(append(rows, unknown...), 80, false); err != nil {
		t.Fatal(err)
	}
	if !scoreAllowed(a) || !scoreAllowed(d) || len(scoreLibrary(low)) < len(rows) {
		t.Fatal("lost AI score or manual override", scoreAllowed(a), scoreAllowed(d), len(rows), len(scoreLibrary(low)))
	}
	if err := rateScoreEntries(rows, 0, false); err == nil {
		t.Fatal("stale view")
	}
	mine := scoreLibrary(scoreFilter{mode: correctedOnly})
	if len(mine) < 2 || len(scoreLibrary(scoreFilter{mode: byEffective, max: 59})) != 0 {
		t.Fatal("filtered overrides", len(mine))
	}
	prefs.ScoreGate.Basis = scoreManual
	prefs.Rotation.Mode = rotation.Personal
	if !scoreAllowed(a) || scoreAllowed(b) || !scoreAllowed(d) {
		t.Fatal("AI cannot replace a missing personal rating")
	}
	if err := rateScoreEntries(mine[:1], 96, false); err != nil {
		t.Fatal(err)
	}
	mine = scoreLibrary(scoreFilter{mode: byManual85, max: 100, descending: true})
	deck := wall.rotationDeck().decks[rotationFeed(0)]
	if len(mine) < 2 || mine[0].metric != 96 || deck == nil || len(deck.Items) < 2 || deck.Items[0].Affinity != 96 {
		t.Fatal("personal ranking", len(mine), deck)
	}
	prefs.ScoreGate.Basis = scorePersonalFirst
	if err := rateScoreEntries(mine, 0, true); err != nil {
		t.Fatal(err)
	}
	if scoreAllowed(a) || scoreAllowed(d) || len(scoreLibrary(scoreFilter{mode: correctedOnly})) != 0 {
		t.Fatal("reset")
	}
}

func TestScoreBinLifecycle(t *testing.T) {
	paths, _ := wallpaperFixture(t)
	var rows []scoreEntry
	for _, x := range scoreLibrary(scoreFilter{mode: allScores}) {
		if x.item.Path == paths[0] {
			if n, e := recycleScoreEntries([]scoreEntry{x}, func(string) bool { t.Fatal("active wallpaper"); return true }); n != 0 || e == nil {
				t.Fatal(n, e)
			}
		}
		if x.item.Path == paths[2] || x.item.Path == catalogLive.Load().rows[catalogLive.Load().paths[3]].Path {
			rows = append(rows, x)
		}
	}
	if len(rows) != 2 {
		t.Fatal(len(rows))
	}
	yes := func(string) bool { return true }
	no := func(string) bool { return false }
	if n, e := recycleScoreEntries(rows, no); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if n, e := recycleScoreEntries(rows, yes); n != 2 || e != nil {
		t.Fatal(n, e)
	}
	bin, e := scoreTrash()
	if e != nil || len(bin) != 2 {
		t.Fatal(len(bin), e)
	}
	if n, e := updateScoreBin(bin, true, no); n != 0 || e != nil {
		t.Fatal(n, e)
	}
	if n, e := updateScoreBin(bin[:1], false, yes); n != 1 || e != nil {
		t.Fatal(n, e)
	}
	if n, e := updateScoreBin(bin[:1], true, yes); n != 0 || e == nil {
		t.Fatal("stale recycle entry", n, e)
	}
	r := bin[1].record
	if err := os.WriteFile(r.Path, []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if n, e := updateScoreBin(bin[1:], false, yes); n != 0 || e == nil {
		t.Fatal("overwrite", n, e)
	}
	if n, e := updateScoreBin(bin[1:], true, func(s string) bool { return strings.Contains(s, r.Path) }); n != 1 || e != nil {
		t.Fatal(n, e)
	}
	if _, err := os.Stat(r.Stored); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(r.Path); err != nil || string(b) != "replacement" {
		t.Fatal(err)
	}
}
func TestScoreBinTamper(t *testing.T) {
	viewerFixture(t)
	rows := scoreLibrary(scoreFilter{mode: allScores})
	yes := func(string) bool { return true }
	if n, e := recycleScoreEntries(rows[:1], yes); n != 1 || e != nil {
		t.Fatal(n, e)
	}
	bin, e := scoreTrash()
	if e != nil || len(bin) != 1 {
		t.Fatal(len(bin), e)
	}
	p := bin[0].record.Stored
	if err := os.WriteFile(p, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if n, e := updateScoreBin(bin, true, yes); n != 0 || e == nil {
		t.Fatal(n, e)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal(err)
	}
}

func TestScoreBrowserNative(t *testing.T) {
	viewerFixture(t)
	if !scoresRegistered {
		if e := register(scoreClass, scoreProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		scoresRegistered = true
	}
	h, e := createWindow(0x08000080, scoreClass, "Test", wsPopup|0x02000000, -18000, -18000, 1070, 706, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer closeScoreBrowser()
	setupScoreBrowser(h, 60)
	u := scores
	setSelection(u.mode, allScores)
	send(h, wmCommand, sbApply, 0)
	if len(u.rows) != 7 {
		t.Fatal(len(u.rows))
	}
	u.selectAt(2, false, true)
	if len(u.chosen()) != 3 {
		t.Fatal(len(u.chosen()))
	}
	send(h, wmCommand, sbPage, 0)
	if len(u.chosen()) != 7 {
		t.Fatal(len(u.chosen()))
	}
	dc, _, _ := user.NewProc("GetDC").Call(h)
	u.paint(dc)
	user.NewProc("ReleaseDC").Call(h, dc)
	send(h, wmCommand, sbLow, 0)
	if editText(u.upper) != "59" || selected(u.mode) != byAI {
		t.Fatal("shortcut")
	}
	setText(u.lower, "91")
	if e := u.action(sbApply); e == nil {
		t.Fatal("invalid range")
	}
	for _, view := range []scoreView{scoreBinView, viewCleanup, scoreBinView, viewScores} {
		u.marks = map[int]bool{4: true}
		u.binMode = 2
		if err := u.switchView(view, 75); err != nil {
			t.Fatal(view, err)
		}
		if u.bin != (view == scoreBinView) || u.binMode != 0 || (u.clean == cleanNear) != (view == viewCleanup) || u.marks != nil || u.pick != 0 {
			t.Fatal("stale selection", view)
		}
	}
	if selected(u.mode) != byAI || editText(u.upper) != "74" {
		t.Fatal("wrong score filter")
	}
	if err := u.switchView(viewMyRatings, 75); err != nil || u.applied != (scoreFilter{byManual85, 0, 100, true}) {
		t.Fatal("my ratings", err, u.applied)
	}
	if err := u.switchView(viewScores, 60); err != nil || u.applied != (scoreFilter{byAI, 0, 59, false}) {
		t.Fatal("AI low scores", err, u.applied)
	}
	if err := u.switchView(scoreBinView, 60); err != nil {
		t.Fatal(err)
	}
	library := scoreLibrary(scoreFilter{mode: allScores})
	if len(library) < 2 {
		t.Fatal("fixtures")
	}
	var book recycleBook
	for _, row := range library[:2] {
		r := row.record
		if err := book.move(r.Path, r.Digest, r.Size, activeDirs()); err != nil {
			t.Fatal(err)
		}
		refreshRecycleViews()
		if len(u.rows) != len(book.Records) {
			t.Fatal("stale bin")
		}
		if len(book.Records) == 1 {
			u.selectAt(0, false, false)
		}
	}
	if len(u.chosen()) != 1 || u.chosen()[0].record != book.Records[0] {
		t.Fatal("selection drift")
	}
	if err := book.restore(0, activeDirs()); err != nil {
		t.Fatal(err)
	}
	refreshRecycleViews()
	if len(u.rows) != 1 || len(u.chosen()) != 0 {
		t.Fatal("restored selection reassigned")
	}
	a := recycleRecord{Path: "same.jpg", Stored: "old.wfitem"}
	b := recycleRecord{Path: "same.jpg", Stored: "new.wfitem"}
	u.rows = []scoreEntry{{record: a}, {record: b}}
	if err := u.focusRecord(b); err != nil || u.pick != 1 {
		t.Fatal("wrong transaction", err)
	}
	b.Stored = "gone.wfitem"
	if err := u.focusRecord(b); err == nil || len(u.chosen()) != 0 {
		t.Fatal("stale selection")
	}

}
func TestReviewSources(t *testing.T) {
	for _, s := range []reviewScore{{90, 0}, {-1, 0}, {90, -1}, {-1, -1}} {
		text := s.label()
		if strings.Contains(text, "AI") != (s.ai >= 0) || strings.Contains(text, "0") != (s.mine == 0 || s.ai == 90) || s.mine == 0 && s.effective() != 0 {
			t.Fatal(s, text)
		}
	}
}
