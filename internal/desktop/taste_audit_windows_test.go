package desktop

import (
	"bytes"
	"context"
	"errors"
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestFeedbackSplitAndBlocking(t *testing.T) {
	c := ratingFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	a := c.rows[c.paths[0]]
	a.AutoTags = []string{"人像", "汉服", "居中构图"}
	for _, level := range []int{2, 1, 0, -2, feedbackPerson, feedbackComposition} {
		if e := recordFeedback(a.Path, level); e != nil {
			t.Fatal(level, e)
		}
		if level <= 2 {
			if len(tasteCurrent().Feedback) != 1 || tasteCurrent().Feedback[0].Level != level {
				t.Fatal("vote")
			}
			continue
		}
		person, _ := feedbackAdjustment("other", []string{"汉服"})
		comp, _ := feedbackAdjustment("other", []string{"居中构图"})
		exact, _ := feedbackAdjustment(a.Digest, a.AutoTags)
		if exact >= 0 || level == feedbackPerson && (person <= 0 || comp != 0) || level == feedbackComposition && (person >= 0 || comp <= 0) {
			t.Fatal("unexpected inference", level, person, comp, exact)
		}
	}
	if e := recordFeedback(a.Path, feedbackNever); e != nil {
		t.Fatal(e)
	}
	if !feedbackBlocked(a.Digest) {
		t.Fatal("not blocked")
	}
	raw, e := os.ReadFile(dataPath("taste.json"))
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte(a.Digest)) {
		t.Fatal("protection")
	}
	tasteStop()
	tasteStart()
	if !feedbackBlocked(a.Digest) {
		t.Fatal("restart")
	}
	for _, mode := range []string{"like", "portrait", "daily", "audit100"} {
		list, e := aiQuery(context.Background(), mode, "")
		if e != nil {
			t.Fatal(e)
		}
		for _, hit := range list {
			if hit.Item.Path == a.Path || hit.Item.Path == c.rows[c.paths[6]].Path {
				t.Fatal("blocked digest", mode)
			}
		}
	}
	rows := labSamples(2, false)
	if len(rows) != 1 || labMark(rows[0], 2) != nil || feedbackBlocked(a.Digest) {
		t.Fatal("unblock", len(rows))
	}
}
func TestTasteAuditStatistics(t *testing.T) {
	if auditVote(50, 50, tasteRight).Decisive != 0 || auditVote(75, 10, tasteSkip).Decisive != 0 || auditVote(26, 50, tasteRight).Correct != 1 || auditVote(26, 50, tasteLeft).Correct != 0 {
		t.Fatal("blind denominator")
	}
	rows := []labImage{{tastePhoto: tastePhoto{digest: "a"}, hash: 1}, {tastePhoto: tastePhoto{digest: "b"}, hash: 7}, {tastePhoto: tastePhoto{digest: "c"}, hash: 0xeeeeeeee}}
	stats := auditRecs(rows, tasteFile{Feedback: []tasteVote{{Digest: "b", Level: -1}}})
	if stats.Reappeared != 1 || stats.Repeated != 1 || stats.Recommendations != 3 {
		t.Fatal(stats)
	}
	now := time.Now()
	f := tasteFile{}
	for _, n := range []int{-30, -29, 0, 1} {
		f.Audit.Days = append(f.Audit.Days, preferenceDay{Day: now.AddDate(0, 0, n).Format(time.DateOnly), Reviewed: 1})
	}
	if auditSummary(f, now).Reviewed != 2 || auditPct(0, 0) != "—" {
		t.Fatal("rolling window")
	}
}
func TestTasteAuditHeldAndRestart(t *testing.T) {
	c := ratingFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	dnaStart()
	defer dnaStop()
	if e := dnaConfigure(dnaConfig{Enabled: true}, false); e != nil {
		t.Fatal(e)
	}
	a := c.rows[c.paths[0]]
	dna.Lock()
	dna.cache.Shapes = map[string]contourShape{a.Digest: {40, 40, 22, 14}}
	dna.Unlock()
	dnaReferences(map[string]bool{a.Digest: true})
	plan := blindPlan(labSamples(0, true))
	if len(plan) < 2 || len(plan)%2 != 0 {
		t.Fatal("empty plan")
	}
	holdBlind(plan)
	defer holdBlind(nil)
	if !feedbackHeld(a.Digest) || !feedbackInvalidSample(a.Digest) || recordFeedback(a.Path, 1) == nil {
		t.Fatal("training leakage")
	}
	if e := auditRecord(preferenceDay{Decisive: 1, Correct: 1}); e != nil {
		t.Fatal(e)
	}
	if e := auditRecord(preferenceDay{Reviewed: 1, Liked: 1}); e != nil {
		t.Fatal(e)
	}
	holdBlind(nil)
	tasteStop()
	tasteStart()
	stats := auditSummary(tasteCurrent(), time.Now())
	if stats.Decisive != 1 || stats.Correct != 1 || stats.Reviewed != 1 || stats.Liked != 1 || len(tasteCurrent().Feedback) != 0 || feedbackInvalidSample(a.Digest) {
		t.Fatal("persistence", stats)
	}
	rows := labSamples(0, false)
	if len(rows) != 1 || labMark(rows[0], 0) != nil || !feedbackInvalidSample(a.Digest) || len(labSamples(0, false)) != 0 {
		t.Fatal("bad sample")
	}
	if labMark(rows[0], 1) != nil || feedbackInvalidSample(a.Digest) {
		t.Fatal("undo sample")
	}
}
func TestTasteLabNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if e := register(labClass, tasteLabProc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
		t.Fatal(e)
	}
	labRegistered = true
	h, e := createWindow(0x08000080, labClass, title, wsPopup|0x02000000, -18000, -18000, 898, 576, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupTasteLab(h)
	defer closeTasteLab()
	send(h, wmCommand, labBlind, 0)
	send(h, wmCommand, labRestart, 0)
	if lab.mode != labBlind || len(lab.rows) < 2 {
		t.Fatal("blind")
	}
	send(h, wmCommand, labRight, 0)
	if lab.position != 2 {
		t.Fatal("vote")
	}
	send(h, wmCommand, labTop, 0)
	send(h, wmCommand, labRestart, 0)
	deadline := time.Now().Add(5 * time.Second)
	for lab.result != nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		lab.poll()
	}
	if len(lab.rows) == 0 {
		t.Fatal(lab.notice)
	}
	if stats := auditSummary(tasteCurrent(), time.Now()); stats.Graded+stats.Recommendations != 0 {
		t.Fatal("opening a batch counted as feedback")
	}
	send(h, wmCommand, labLeft, 0)
	if auditSummary(tasteCurrent(), time.Now()).Liked != 1 {
		t.Fatal("review")
	}
	for _, id := range []uintptr{labHigh, labMid, labRight, labSkip} {
		send(h, wmCommand, id, 0)
	}
	if stats := auditSummary(tasteCurrent(), time.Now()); stats.Graded != 4 || stats.At80 != 2 || stats.At90 != 1 || stats.Below60 != 1 || len(lab.graded) != 4 {
		t.Fatal("grade controls or denominator", stats, lab.notice)
	}
	closeTasteLab()
	if auditHold.Load() != nil || tasteLabWindow() != 0 {
		t.Fatal("session leaked")
	}
}
