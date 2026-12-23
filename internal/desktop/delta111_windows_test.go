package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"photo-rotator/internal/intent"
	"photo-rotator/internal/photolab"
	"slices"
	"strings"
	"testing"
)

func fixtureDelta111(t *testing.T, scope uint, f tasteFile, j journey110) archiveEnvelope {
	t.Helper()
	j.Scope = scope
	p := archivePayload{Version: portable110, Journey: &j}
	if scope&shareTaste110 != 0 {
		a, err := sealTaste(f, [8]int{1}, map[string]int{"warm": 3})
		if err != nil {
			t.Fatal(err)
		}
		p.Files = a.Payload.Files
	}
	a, err := archiveSeal(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func TestDelta111Sections(t *testing.T) {
	d0, d1, d2 := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	e := event105{Digest: d0, When: 123}
	g := photolab.Kit{Camera: "A", Lens: "B", Crop: 1, Min: 50, Max: 50, Wide: 1.8}
	g2 := g
	g2.Lens = "C"
	same := studyEntry{Text: "unchanged"}
	before := journey110{
		Events: []event105{e}, Marks: map[string]uint8{d0: like110, d1: like110, d2: skip110},
		Lessons: map[string]studyEntry{d0: same, d1: {Text: "old"}, d2: {Text: "removed"}}, Gear: coachGear{Kits: []photolab.Kit{g}},
	}
	after := journey110{
		Events: []event105{e, e}, Marks: map[string]uint8{d0: like110, d1: skip110}, Gate: scoreGate{Minimum: 75},
		Lessons: map[string]studyEntry{d0: same, d1: {Text: "new"}}, Gear: coachGear{Kits: []photolab.Kit{g, g2}},
		Prints: map[string]print111{d0: {Width: 300, Height: 200}, d1: {Width: 500, Height: 400}},
	}
	base := fixtureDelta111(t, shareAll110, tasteFile{}, before)
	full := fixtureDelta111(t, shareAll110, tasteFile{}, after)
	a, err := delta111(base, full)
	if err != nil {
		t.Fatal(err)
	}
	j := a.Payload.Journey
	if j.Scope != shareAll110&^shareTaste110 || len(a.Payload.Files) != 0 || j.Base111 != base.Digest || len(j.Events) != 2 || len(j.Marks) != 1 || j.Marks[d1] != skip110 || len(j.Lessons) != 1 || j.Lessons[d1].Text != "new" || len(j.Prints) != 1 || j.Prints[d1].Width != 500 || !slices.Equal(j.Gear.Kits, []photolab.Kit{g2}) || j.Gate.Minimum != 75 {
		t.Fatalf("delta %+v", j)
	}
	if _, err = delta111(a, full); err == nil {
		t.Fatal("delta accepted as baseline")
	}
	if _, err = chooseJourney110(a, shareAll110, 2); err == nil {
		t.Fatal("destructive restore accepted")
	}
	if part, err := chooseJourney110(a, shareRules110, 0); err != nil || len(part.Payload.Journey.Prints) != 0 || len(part.Payload.Journey.Lessons) != 0 {
		t.Fatal("scope leaked")
	}
	if _, err = delta111(full, full); !errors.Is(err, errNoDelta111) {
		t.Fatal("no-op", err)
	}
	if _, err = delta111(fixtureDelta111(t, shareMarks110, tasteFile{}, before), full); err == nil {
		t.Fatal("missing baseline scope")
	}
	if _, err = delta111(base, fixtureDelta111(t, shareNotes110|shareMarks110, tasteFile{}, journey110{})); !errors.Is(err, errNoDelta111) {
		t.Fatal("propagated deletion", err)
	}
}
func TestDelta111CrossComputer(t *testing.T) {
	prepJourney110(t)
	same, changed, removed := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64)
	before := tasteFile{Ratings: []photoRating{{Digest: same, Score: 35}, {Digest: changed, Score: 48}, {Digest: removed, Score: 65}}}
	now := tasteFile{Ratings: []photoRating{{Digest: same, Score: 35}, {Digest: changed, Score: 99}}}
	old := fixtureDelta111(t, shareTaste110, before, journey110{})
	full := fixtureDelta111(t, shareTaste110, now, journey110{Prints: map[string]print111{changed: {Width: 300, Height: 400}, same: {Width: 222, Height: 333}}})
	pass := []byte("test-account")
	dir := t.TempDir()
	basePath := filepath.Join(dir, "shared.wfbak")
	deltaPath := filepath.Join(dir, "delta.wfbak")
	if err := exportOffline(basePath, pass, old); err != nil {
		t.Fatal(err)
	}
	if checkDeltaPath111(basePath, basePath) == nil || checkDeltaPath111(basePath, deltaPath) != nil {
		t.Fatal("path guard")
	}
	base, err := importOffline(basePath, pass)
	if err != nil {
		t.Fatal(err)
	}
	a, err := delta111(base, full)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(a)
	if bytes.Contains(raw, []byte(removed)) || bytes.Contains(raw, []byte(same)) || !bytes.Contains(raw, []byte(changed)) {
		t.Fatal("not sparse")
	}
	if err = exportOffline(deltaPath, pass, a); err != nil {
		t.Fatal(err)
	}
	if b, e := os.ReadFile(deltaPath); e != nil || bytes.Contains(b, []byte(changed)) {
		t.Fatal("cleartext")
	}
	a, err = importOffline(deltaPath, pass)
	if err != nil {
		t.Fatal(err)
	}

	appBase = t.TempDir()
	current.Directories = []string{t.TempDir()}
	if err = current.save(); err != nil {
		t.Fatal(err)
	}
	local := before
	local.Ratings[0].Score = 87
	local.Ratings[1].Score = 56
	local.Weights[0] = 2
	local.Stable = true
	if err = atomicJSON(dataPath("taste.json"), local); err != nil {
		t.Fatal(err)
	}
	if err = atomicJSON(dataPath("dna.json"), dnaConfig{Weights: [8]int{2}}); err != nil {
		t.Fatal(err)
	}
	preview, stats, err := journeyFiles110(appBase, a.Payload)
	if err != nil || stats.ratings != 1 || preview["dna.json"] != nil {
		t.Fatal(err, stats)
	}
	var kept tasteFile
	if json.Unmarshal(preview["taste.json"], &kept) != nil || !slices.Equal(kept.Ratings, local.Ratings) {
		t.Fatal("did not retain local")
	}
	incoming, err := chooseJourney110(a, shareAll110, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = stageJourney110(incoming); err != nil {
			t.Fatal(err)
		}
		if err = applyScheduledRestore(appBase); err != nil {
			t.Fatal(err)
		}
		var got tasteFile
		if err = readJSON("taste.json", &got); err != nil {
			t.Fatal(err)
		}
		scores := map[string]int{}
		for _, r := range got.Ratings {
			scores[r.Digest] = r.Score
		}
		if len(got.Ratings) != 3 || scores[same] != 87 || scores[removed] != 65 || scores[changed] != 99 || !got.Stable || got.Weights[0] != 2 {
			t.Fatal("merge", i, got)
		}
		var p preferences
		if err = readJSON("preferences.json", &p); err != nil || len(p.Prints111) != 1 || p.Prints111[changed].Height != 400 {
			t.Fatal("descriptor", i, err)
		}
	}
}
func TestDelta111LegacyAndProfiles(t *testing.T) {
	name := "风光"
	d := strings.Repeat("f", 64)
	prior := tasteFile{Profiles: map[string]tasteFile{name: {Profile: name, ProfileKey: "0011223344556677", Ratings: []photoRating{{Digest: d, Score: 80}}}}}
	legacy, err := sealTaste(prior, [8]int{1}, map[string]int{"warm": 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, e := delta111(legacy, fixtureDelta111(t, shareTaste110, prior, journey110{})); !errors.Is(e, errNoDelta111) {
		t.Fatal("legacy", e)
	}
	prior.Profiles[name].Ratings[0].Score = 93
	a, err := delta111(legacy, fixtureDelta111(t, shareTaste110, prior, journey110{}))
	if err != nil {
		t.Fatal(err)
	}
	var got tasteFile
	if json.Unmarshal(a.Payload.Files["taste.json"], &got) != nil || len(got.Profiles[name].Ratings) != 1 || got.Profiles[name].Ratings[0].Score != 93 {
		t.Fatal("profile")
	}
}

func TestDelta111Learning(t *testing.T) {
	prepJourney110(t)
	ev := intent.Event{Features: []string{"forest"}, Day: 22000, Kind: intent.View}
	second := ev
	second.Day++
	makeArchive := func(newer bool) archiveEnvelope {
		m := intent.Model{Events: []intent.Event{ev, second}}
		f := tasteFile{TagBoost: map[string]int{"blue": 5}, Audit: preferenceAudit{Days: []preferenceDay{{Day: "2026-12-18", Graded: 5}}}}
		dna := [8]int{1}
		if newer {
			m.Events = append(m.Events, second)
			f.TagBoost["red"] = 4
			f.Audit.Days = append(f.Audit.Days, preferenceDay{Day: "2026-12-19", Graded: 9})
			dna[0] = 2
		}
		a, e := sealTaste(f, dna, nil)
		if e != nil {
			t.Fatal(e)
		}
		a.Payload.Files[adaptiveFile], e = json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		payload := archivePayload{Version: portable110, Journey: &journey110{Scope: shareTaste110}, Files: a.Payload.Files}
		a, e = archiveSeal(payload)
		if e != nil {
			t.Fatal(e)
		}
		return a
	}
	base, next := makeArchive(false), makeArchive(true)
	a, e := delta111(base, next)
	if e != nil {
		t.Fatal(e)
	}
	var patch tasteFile
	if !a.Payload.Journey.DNA111 || json.Unmarshal(a.Payload.Files["taste.json"], &patch) != nil || len(patch.TagBoost) != 1 || patch.TagBoost["red"] != 4 || len(patch.Audit.Days) != 1 || patch.Audit.Days[0].Graded != 9 {
		t.Fatal("changed options only", patch)
	}
	var delta intent.Model
	if json.Unmarshal(a.Payload.Files[adaptiveFile], &delta) != nil || len(delta.Events) != 2 || delta.Events[0].Day != second.Day {
		t.Fatal("event multiplicity", delta)
	}
	a, e = chooseJourney110(a, shareTaste110, 1)
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	if e = atomicJSON(filepath.Join(dir, adaptiveFile), intent.Model{Paused: true, Events: []intent.Event{ev, second}}); e != nil {
		t.Fatal(e)
	}
	for i := 0; i < 2; i++ {
		files, _, e := journeyFiles110(dir, a.Payload)
		if e != nil {
			t.Fatal(e)
		}
		var model intent.Model
		var cfg dnaConfig
		if json.Unmarshal(files[adaptiveFile], &model) != nil || len(model.Events) != 3 || !model.Paused || json.Unmarshal(files["dna.json"], &cfg) != nil || cfg.Weights[0] != 2 {
			t.Fatal("merge", model, cfg)
		}
		if e = atomicJSON(filepath.Join(dir, adaptiveFile), model); e != nil {
			t.Fatal(e)
		}
	}
}
