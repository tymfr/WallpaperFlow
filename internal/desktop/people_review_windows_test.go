package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// These synthetic vectors test decisions; they are not a measure of
// recognition accuracy on real people.
func sampleFace(path, name string, x, y, z byte) personMember {
	f := personFixture(path, "", x, y)
	f.Faces[0].Vector[2] = z
	if name != "" {
		f.Manual = map[string]string{"face/0": name}
	}
	return f.entries(true)[0]
}
func TestPeopleIndependentReferences(t *testing.T) {
	group := func(rows ...personMember) personMember {
		t.Helper()
		if e := groupPeople(context.Background(), rows); e != nil {
			t.Fatal(e)
		}
		for _, m := range rows {
			if m.feature != nil {
				t.Fatal("retained feature")
			}
		}
		return rows[len(rows)-1]
	}
	a := sampleFace("a", "A", 60, 80, 0)
	b := sampleFace("b", "A", 58, 0, 80)
	q := sampleFace("q", "", 100, 0, 0)
	if got := group(a, q); got.Suggest != "A" || got.Name == "A" {
		t.Fatal("weak singleton", got)
	}
	if got := group(b, a, q); got.Name != "A" || got.evidence.support < .51 || got.evidence.reference != 1 {
		t.Fatal("two poses", got)
	}
	b.Digest = a.Digest
	if got := group(a, b, q); got.Suggest != "A" || got.evidence.support != 0 {
		t.Fatal("copy voted twice", got)
	}
	if got := group(a, sampleFace("z", "A", 61, 81, 0), q); got.Suggest != "A" {
		t.Fatal("burst voted twice", got)
	}
	if got := group(sampleFace("a", "A", 84, 54, 0), sampleFace("b", "B", 79, 0, 60), q); got.Suggest != "A" || got.Name == "A" || got.evidence.rival < .75 {
		t.Fatal("similar identities", got)
	}
	other := sampleFace("manual", "Anna", 100, 0, 0)
	q.Hint = "Alice"
	if got := group(other, q); got.Suggest != "Anna" || got.Source != "姓名冲突" || got.Name == "Anna" {
		t.Fatal("manual mismatch", got)
	}
	// B looks like A and C looks like B. C is dissimilar to the actual A anchor.
	if got := group(sampleFace("a", "A", 100, 0, 0), sampleFace("b", "", 71, 70, 0), sampleFace("c", "", 0, 100, 0)); got.Name == "A" || got.Suggest != "" {
		t.Fatal("propagation", got)
	}
}
func TestPeoplePhotoCompetition(t *testing.T) {
	a := sampleFace("known", "A", 100, 0, 0)
	q := sampleFace("group", "", 72, 69, 0)
	r := sampleFace("group", "", 99, 2, 0)
	r.Key = "face/1"
	rows := []personMember{q, r, a}
	if err := groupPeople(context.Background(), rows); err != nil {
		t.Fatal(err)
	}
	if rows[0].Name == "A" || rows[1].Name != "A" || !hasPeopleCollision(rows, rows[:1], "A") || !hasPeopleCollision(nil, rows[:2], "A") {
		t.Fatal(rows)
	}
	if hasPeopleCollision(rows, rows[1:2], "A") {
		t.Fatal("self collision")
	}
}
func TestPeopleLargeCandidateIndex(t *testing.T) {
	rows := make([]personMember, 0, 1801)
	for i := range 1800 {
		name := fmt.Sprintf("person%04d", i)
		rows = append(rows, sampleFace(name, name, 0, 100, 0))
	}
	rows = append(rows, sampleFace("zz", "Z", 95, 0, 0), sampleFace("query", "", 100, 0, 0))
	if e := groupPeople(context.Background(), rows); e != nil {
		t.Fatal(e)
	}
	if m := rows[len(rows)-1]; m.Name != "Z" || m.evidence.support != 0 {
		t.Fatal("late identity, duplicate LSH votes", m)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if e := groupPeople(ctx, rows); e != context.Canceled {
		t.Fatal("cancel", e)
	}
}

func TestPeopleAtomicBatchAndUndo(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	base := t.TempDir()
	a := personFixture(filepath.Join(base, "a.png"), "", 100, 0)
	b := personFixture(filepath.Join(base, "b.png"), "", 0, 100)
	a.Manual = map[string]string{"face/0": "A"}
	db, e := peopleDB(base)
	if e != nil {
		t.Fatal(e)
	}
	for _, p := range []personPhoto{a, b} {
		if err := peopleWrite(db, p); err != nil {
			t.Fatal(err)
		}
	}
	db.close()
	read := func(path string) string {
		d, err := peopleDB(base)
		if err != nil {
			t.Fatal(err)
		}
		defer d.close()
		p, err := peopleRead(d, path)
		if err != nil {
			t.Fatal(err)
		}
		if s, ok := p.Manual["face/0"]; ok {
			return s
		}
		return "(automatic)"
	}
	rows := append(a.entries(true), b.entries(true)...)
	batch := personTargets(rows, "B", false)
	undo, err := applyPersonEdits(base, batch)
	if err != nil || read(a.Path) != "B" || read(b.Path) != "B" {
		t.Fatal(err)
	}
	if _, err = applyPersonEdits(base, undo); err != nil || read(a.Path) != "A" || read(b.Path) != "(automatic)" {
		t.Fatal("undo", err)
	}
	undo, err = applyPersonEdits(base, personTargets(rows, "", true))
	if err != nil || !strings.HasPrefix(read(a.Path), "单独 · ") || read(a.Path) == read(b.Path) {
		t.Fatal("separation", err)
	}
	if err = peopleEdit(base, rows[1:], "New"); err != nil {
		t.Fatal(err)
	}
	if _, err = applyPersonEdits(base, undo); err == nil || read(b.Path) != "New" || read(a.Path) == "A" {
		t.Fatal("overwrote newer correction or partial rollback")
	}
	batch[1].member.Digest = "replaced"
	if _, err = applyPersonEdits(base, batch); err == nil || read(a.Path) == "B" {
		t.Fatal("stale digest accepted")
	}
}

func TestPeopleReviewControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !peopleRegistered {
		if e := register(peopleClass, peopleProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		peopleRegistered = true
	}
	h, e := createWindow(0x08000080, peopleClass, "", wsPopup|0x02000000, -18000, -18000, 962, 608, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer peopleStop()
	setupPeople(h)
	u := peopleView
	people.mode = 2
	u.reset()
	var rows []personMember
	for i, k := range c.paths[:6] {
		r := c.rows[k]
		p := personMember{Path: r.Path, Digest: r.Digest, Key: "face/0", Name: "Anna", Source: "手动"}
		if i >= 3 {
			p.Name = fmt.Sprintf("Candidate%d", i)
			p.Suggest = "Anna"
			p.Source = "待确认"
			p.evidence = personEvidence{reference: 2, best: .48}
		}
		rows = append(rows, p)
	}
	u.show(rows)
	setText(u.search, "aNN")
	send(h, wmTimer, peopleSearchTimer, 0)
	if len(u.albums) != 1 || u.albums[0] != "Anna" {
		t.Fatal("search", u.albums)
	}
	send(u.h, wmCommand, pmReview, 0)
	if len(u.indexes) != 3 || u.focus != pendingPeople {
		t.Fatal("review", u.indexes)
	}
	if ref, ok := u.reference(u.entries[u.indexes[0]]); !ok || ref != 2 {
		t.Fatal("not the actual reference")
	}
	u.toggleMark(0, false)
	u.toggleMark(2, true)
	if len(u.selectedPeople(false)) != 3 {
		t.Fatal("range")
	}
	rows[3], rows[5] = rows[5], rows[3]
	u.show(rows)
	if len(u.marked) != 3 || len(u.selectedPeople(false)) != 3 {
		t.Fatal("marks lost after reorder")
	}
	u.jumpTo(2)
	if len(u.marked) != 0 || len(u.selectedPeople(false)) != 1 {
		t.Fatal("marks leaked into another album")
	}
	if u.quickKey(message{Window: u.edit, WParam: 'N'}, false) {
		t.Fatal("edit intercepted")
	}
	for i := range 540 {
		p := rows[0]
		p.Name = fmt.Sprintf("Synthetic %d", i)
		rows = append(rows, p)
	}
	setText(u.search, "")
	u.show(rows)
	i := len(u.albums) - 1
	u.jumpTo(i + 2)
	if u.focus != u.albums[i] || selected(u.choice) != 514 {
		t.Fatal("late album", u.focus, selected(u.choice))
	}
	// Drive the same Y/N commands as the review keyboard, reload from
	// encrypted storage and verify the previous correction can be undone.
	oldProtection := localProtection.Swap(true)
	defer localProtection.Store(oldProtection)
	people.base = t.TempDir()
	db, err := peopleDB(people.base)
	if err != nil {
		t.Fatal(err)
	}
	for i, m := range rows[:6] {
		p := personFixture(m.Path, "", 100, 0)
		p.Digest = m.Digest
		if i < 3 {
			p.Manual = map[string]string{"face/0": "Anna"}
		} else {
			p.Faces[0].Vector[0] = 48
			p.Faces[0].Vector[i] = 90
		}
		if e := peopleWrite(db, p); e != nil {
			t.Fatal(e)
		}
	}
	db.close()
	u.show(rows[:6])
	u.jumpTo(1)
	act := func(ch uintptr) {
		ctrl := ch == 'Z' || ch == 'y'
		if ch == 'y' {
			ch = 'Y'
		}
		if !u.quickKey(message{Window: u.h, WParam: ch}, ctrl) || people.result == nil {
			t.Fatal("command", ch, u.notice)
		}
		res := <-people.result
		people.cancel()
		people.result = nil
		people.cancel = nil
		if res.err != nil {
			t.Fatal(res.err)
		}
		u.show(res.members)
	}
	act('Y')
	if u.focus != pendingPeople || len(u.indexes) != 2 || u.counts["Anna"] != 4 {
		t.Fatal("approve", u.focus, u.indexes, u.counts)
	}
	act('N')
	if len(u.indexes) != 1 || u.counts["Anna"] != 4 {
		t.Fatal("reject", u.indexes, u.counts)
	}
	act('Z')
	if len(u.indexes) != 2 || len(u.undo) == 0 || len(u.redo95) != 1 {
		t.Fatal("rollback lost earlier command", u.indexes)
	}
	act('Z')
	if len(u.indexes) != 3 || len(u.undo) != 0 || len(u.redo95) != 2 || u.counts["Anna"] != 3 {
		t.Fatal("second undo", u.indexes, u.counts)
	}
	act('y')
	act('y')
	if len(u.indexes) != 1 || u.counts["Anna"] != 4 || len(u.redo95) != 0 {
		t.Fatal("redo batch", u.indexes, u.counts)
	}
	act('Z')
	act('Y')
	if len(u.redo95) != 0 || u.counts["Anna"] != 5 {
		t.Fatal("redo branch survived divergent edit")
	}

	people.mode = 0
	u.reset()
	if len(u.entries)+len(u.undo)+len(u.redo95)+len(u.history95)+len(u.covers)+len(u.counts) != 0 || editText(u.search) != "" {
		t.Fatal("privacy")
	}
}
