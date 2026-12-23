package desktop

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
)

func TestPeople85QualityGuard(t *testing.T) {
	face := facePoints{subjectBox: subjectBox{.1, .1, .5, .5}, confidence: .95, points: [5][2]float64{{40, 20}, {80, 20}, {60, 45}}}
	if n := faceCaution(face, renderSize{200, 200}); n != 0 {
		t.Fatalf("frontal %d", n)
	}
	face.confidence = .85
	face.points[2][0] = 95
	if n := faceCaution(face, renderSize{100, 100}); n != cautionSize|cautionDetection|cautionPose {
		t.Fatalf("quality flags %d", n)
	}
	group := func(rows ...personMember) personMember {
		t.Helper()
		if e := groupPeople(context.Background(), rows); e != nil {
			t.Fatal(e)
		}
		return rows[len(rows)-1]
	}
	a := sampleFace("a", "River", 72, 69, 0)
	q := sampleFace("q", "", 100, 0, 0)
	if got := group(a, q); got.Name != "River" || !got.reviewMatch() {
		t.Fatal("single normal view", got)
	}
	q.caution = cautionPose
	if got := group(a, q); got.Name == "River" || got.Suggest != "River" {
		t.Fatal("uncertain pose merged", got)
	}
	if got := group(a, sampleFace("b", "River", 63, 0, 78), q); got.Name != "River" {
		t.Fatal("two consistent views", got)
	}
	if got := group(a, sampleFace("b", "B", 68, 0, 73), q); got.Name == "River" || got.Suggest != "River" || got.evidence.runner != 1 {
		t.Fatal("rival evidence", got)
	}
	a.preference = -1
	if got := group(a, q); got.Suggest != "" || got.Name == "River" {
		t.Fatal("retired reference used", got)
	}
}

func TestPeople85ReferenceBudget(t *testing.T) {
	var rows []personMember
	for i := range 10 {
		m := sampleFace(fmt.Sprintf("photo%02d", i), "A", 0, 0, 0)
		m.feature[i] = 100
		rows = append(rows, m)
	}
	rows[0].caution = cautionDetection
	rows[9].caution = cautionSize
	rows[9].preference = 1
	q := sampleFace("q", "", 0, 0, 0)
	q.feature[9] = 100
	rows = append(rows, q)
	if e := groupPeople(context.Background(), rows); e != nil {
		t.Fatal(e)
	}
	n := 0
	for _, m := range rows {
		if m.anchor {
			n++
		}
		if m.feature != nil {
			t.Fatal("features retained")
		}
	}
	if n != 8 || rows[0].anchor || !rows[9].anchor || rows[10].Name != "A" {
		t.Fatal("reference order", n, rows)
	}
}

func TestPeople85ReferencePersistence(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	base := t.TempDir()
	p := personFixture(filepath.Join(base, "sample.png"), "", 95, 5)
	p.Faces[0].Caution = cautionDetection
	d, e := peopleDB(base)
	if e != nil {
		t.Fatal(e)
	}
	if e = peopleWrite(d, p); e != nil {
		t.Fatal(e)
	}
	d.close()
	read := func() personMember {
		d, err := peopleDB(base)
		if err != nil {
			t.Fatal(err)
		}
		defer d.close()
		photo, err := peopleRead(d, p.Path)
		if err != nil {
			t.Fatal(err)
		}
		m := photo.entries(true)[0]
		if m.caution != cautionDetection {
			t.Fatal("quality marker lost")
		}
		return m
	}
	edits := personTargets([]personMember{read()}, "River", false)
	edits[0].preference = 1
	reverse, e := applyPersonEdits(base, edits)
	if e != nil || read().preference != 1 || read().Name != "River" {
		t.Fatal("priority", e)
	}
	edits[0].preference = -1
	undo, e := applyPersonEdits(base, edits)
	if e != nil || read().preference != -1 || read().Name != "River" {
		t.Fatal("retire", e)
	}
	if _, e := applyPersonEdits(base, reverse); e == nil {
		t.Fatal("stale preference undo")
	}
	if _, e := applyPersonEdits(base, undo); e != nil || read().preference != 1 {
		t.Fatal("undo", e)
	}
	if _, e := applyPersonEdits(base, reverse); e != nil || read().preference != 0 || read().Name != "" {
		t.Fatal("restore automatic", e)
	}
}

func TestPeople85ProfileNative(t *testing.T) {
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
		m := personMember{Name: "River", Path: r.Path, Digest: r.Digest, Key: "face/0", Source: "AI 匹配"}
		switch i {
		case 0:
			m.Source = "手动"
			m.anchor = true
			r.Plays = 1
			r.Tags = []string{"绿衣", "绿衣"}
		case 1:
			m.evidence = personEvidence{best: .70, reference: 0}
		case 2:
			r.AI.Fit = 64
		case 3:
			m.Name = "Pending"
			m.Suggest = "River"
			m.evidence = personEvidence{best: .48, reference: 0}
		case 4:
			m.Name = "Birch"
		case 5:
			m.Name = "Birch"
			m.Path = rows[1].Path
			m.Digest = rows[1].Digest
			m.Key = "face/1"
		}
		rows = append(rows, m)
	}
	// Card choices survive native selector rebuilds. A drag between two
	// people in the same frame must never open the merge confirmation.
	protected := localProtection.Swap(true)
	defer localProtection.Store(protected)
	people.base = t.TempDir()
	people.settings95 = peopleSettings95{Cards: map[string]personCard95{"Birch": {Pinned: true, Alias: "Birk"}, "River": {CoverDigest: rows[2].Digest, CoverKey: rows[2].Key}}}
	u.show(rows)
	if u.albums[0] != "Birch" || u.covers["River"] != 2 {
		t.Fatal("pin or cover", u.albums, u.covers)
	}
	setText(u.search, "Birk")
	send(h, wmTimer, peopleSearchTimer, 0)
	if !slices.Equal(u.albums, []string{"Birch"}) {
		t.Fatal("alias search", u.albums)
	}
	setText(u.search, "")
	send(h, wmTimer, peopleSearchTimer, 0)
	u.jumpTo(0)
	from, to := u.grid.tile(0), u.grid.tile(1)
	u.notice = ""
	if e := u.drop95(&peopleDrag95{0, u.revision, "", point{from.Left + 8, from.Top + 8}}, point{to.Left + 8, to.Top + 8}); e != nil || u.notice == "" || people.result != nil {
		t.Fatal("collision", u.notice, e)
	}
	u.jumpTo(2 + slices.Index(u.albums, "River"))
	if u.profile.total != 3 || u.profile.anchors != 1 || u.profile.manual != 1 || u.profile.check != 1 || u.profile.pending != 1 || u.profile.tags["绿衣"] != 1 || u.profile.companions["Birch"] != 1 {
		t.Fatal(u.profile)
	}
	for _, tc := range []struct {
		mode  int
		value string
		want  []int
	}{
		{personTogether, "Birch", []int{1}},
		{personLabelFilter, "绿衣", []int{0}},
		{personUnplayed, "", []int{1, 2}},
		{personFit, "", []int{0, 1}},
		{personManual, "", []int{0}},
		{personAnchors, "", []int{0}},
		{personSuggested, "", []int{3}},
		{personCheck, "", []int{1}},
	} {
		u.applyHighlights(tc.mode, tc.value)
		if !slices.Equal(u.indexes, tc.want) {
			t.Fatalf("mode %d: %v", tc.mode, u.indexes)
		}
		if tc.mode == personSuggested && len(u.personPlaylist()) != 0 {
			t.Fatal("pending used as source")
		}
	}
	if ref, ok := u.reference(rows[1]); !ok || ref != 0 || u.proposedPerson(rows[1]) != "River" {
		t.Fatal("no verification pair")
	}
	u.applyHighlights(personTop, "")
	if len(u.indexes) != 3 {
		t.Fatal("top")
	}
	u.applyHighlights(personAll, "")
	u.toggleMark(0, false)
	u.toggleMark(1, false)
	if !slices.Equal(u.personPlaylist(), []string{rows[0].Path, rows[1].Path}) {
		t.Fatal("playlist", u.personPlaylist())
	}
	u.stale = map[string]bool{rows[1].Path: true}
	if !slices.Equal(u.personPlaylist(), []string{rows[0].Path}) {
		t.Fatal("stale path")
	}
	u.applyHighlights(personTogether, "Birch")
	u.show(rows)
	if len(u.indexes) != 1 || u.profile.mode != personTogether || len(u.marked) > 0 {
		t.Fatal("refresh or selection leak")
	}
	dc, _, _ := user.NewProc("GetDC").Call(h)
	u.paint(dc)
	user.NewProc("ReleaseDC").Call(h, dc)
	u.jumpTo(2 + slices.Index(u.albums, "Birch"))
	if u.profile.mode != personAll || len(u.indexes) != 2 {
		t.Fatal("leaked filter")
	}
	u.jumpTo(0)
	if u.profileOpen() || u.profile.tags != nil || u.profile.companions != nil {
		t.Fatal("profile was retained")
	}
}

func TestPeople85FilterCorrectReloadAndUndo(t *testing.T) {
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
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	defer peopleStop()
	setupPeople(h)
	u := peopleView
	people.base = t.TempDir()
	people.mode = 2
	u.reset()

	// A confirmed River and an incorrect automatic River in a group photo.
	// Keep the other face, Lake, independent throughout the correction.
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	ref := personFixture(a.Path, "", 100, 0)
	ref.Digest = a.Digest
	ref.Manual = map[string]string{"face/0": "River"}
	frame := personFixture(b.Path, "", 70, 71)
	frame.Digest = b.Digest
	second := personFixture(b.Path, "", 0, 0).Faces[0]
	second.Vector[2] = 100
	frame.Faces = append(frame.Faces, second)
	frame.Manual = map[string]string{"face/1": "Lake"}
	db, e := peopleDB(people.base)
	if e != nil {
		t.Fatal(e)
	}
	for _, row := range []personPhoto{ref, frame} {
		if e := peopleWrite(db, row); e != nil {
			t.Fatal(e)
		}
	}
	db.close()
	reload := func() []personMember {
		t.Helper()
		if people.result == nil {
			t.Fatal("no reload", u.notice)
		}
		result := <-people.result
		people.cancel()
		people.result = nil
		people.cancel = nil
		if result.err != nil {
			t.Fatal(result.err)
		}
		u.show(result.members)
		return result.members
	}
	peopleRun(false, false)
	original := reload()
	u.jumpTo(2 + slices.Index(u.albums, "River"))
	u.applyHighlights(personCheck, "")
	if len(u.indexes) != 1 || u.entries[u.indexes[0]].Path != b.Path || u.profile.companions["Lake"] != 1 {
		t.Fatal(u.indexes, u.profile)
	}
	setText(u.edit, "Brook")
	send(h, wmCommand, pmAssign, 0)
	reload()
	if u.profile.mode != personCheck || len(u.indexes) != 0 || u.counts["River"] != 1 || u.counts["Lake"] != 1 || u.counts["Brook"] != 1 || u.profile.companions["Lake"] != 0 {
		t.Fatal("cross-person edit", u.counts, u.profile)
	}
	peopleRun(false, false)
	reload()
	if u.counts["Brook"] != 1 || u.counts["Lake"] != 1 {
		t.Fatal("lost correction on reload")
	}
	send(h, wmCommand, pmUndo, 0)
	reload()
	if len(u.indexes) != 1 || u.counts["Brook"] != 0 || u.counts["River"] != 2 || u.counts["Lake"] != 1 || u.profile.companions["Lake"] != 1 {
		t.Fatal("undo", u.counts, u.profile)
	}

	// Even a late, previously completed result must not disclose the name or
	// reference of a now-hidden face through the other person's profile.
	hidden := map[string]int{a.Digest: 1}
	prior := sensitiveFlags.Swap(&hidden)
	defer sensitiveFlags.Store(prior)
	u.show(original)
	u.jumpTo(2 + slices.Index(u.albums, "Lake"))
	if u.counts["River"] != 0 || len(u.profile.companions) != 0 || len(u.entries) != 1 || u.entries[0].Name != "Lake" {
		t.Fatal("hidden reference leaked", u.profile, u.counts)
	}
}
