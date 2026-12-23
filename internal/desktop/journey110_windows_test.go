package desktop

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"photo-rotator/internal/photolab"
	"photo-rotator/internal/rotation"
	"slices"
	"strings"
	"testing"
)

func prepJourney110(t *testing.T) []string {
	paths := rulesFixture95(t)
	old := localProtection.Swap(true)
	was := needsSetup
	needsSetup = false
	t.Cleanup(func() { localProtection.Store(old); needsSetup = was })
	return paths
}
func TestJourney110CrossComputer(t *testing.T) {
	paths := prepJourney110(t)
	row, _ := scoreRow(paths[0])
	d := row.Digest
	prefs.ScoreGate = scoreGate{Basis: scorePureAI, Minimum: 73, HideUnknown: true}
	prefs.Favorites = []string{paths[0]}
	prefs.Excluded = []string{paths[1]}
	prefs.Learning105 = learning105{Enabled: true, Recent: []event105{{d, 100, 1}}}
	book := studyBook{Items: map[string]studyEntry{d: {Path: paths[0], Text: "机位指导 · 先试 85 mm", Saved: true}}}
	if e := book.save(); e != nil {
		t.Fatal(e)
	}
	gear := coachGear{Kits: []photolab.Kit{{Camera: "sample", Lens: "85", Min: 85, Max: 85, Wide: 1.8, Crop: 1}}}
	if e := atomicJSON(dataPath(coachData), gear); e != nil {
		t.Fatal(e)
	}
	a, n, e := collectJourney110(shareAll110)
	if e != nil || n != 0 {
		t.Fatal(n, e)
	}
	// Use a deterministic personal rating. Test a different path and a conflicting rating on the receiver.
	taste, e := sealTaste(tasteFile{Ratings: []photoRating{{Digest: d, Score: 98}}}, [8]int{}, nil)
	if e != nil {
		t.Fatal(e)
	}
	a.Payload.Files = taste.Payload.Files
	a, e = archiveSeal(a.Payload)
	if e != nil {
		t.Fatal(e)
	}
	payload, _ := json.Marshal(a)
	if bytes.Contains(payload, []byte(filepath.Base(paths[0]))) {
		t.Fatal("source path/config")
	}
	pass := []byte("test-pass-110")
	file := filepath.Join(t.TempDir(), "kit.wfbak")
	if e = exportOffline(file, pass, a); e != nil {
		t.Fatal(e)
	}
	if raw, e := os.ReadFile(file); e != nil || bytes.Contains(raw, []byte(d)) || bytes.Contains(raw, []byte("机位指导")) {
		t.Fatal("private data exposed")
	}
	if _, e = importOffline(file, []byte("wrong-pass-110")); e == nil {
		t.Fatal("password")
	}
	a, e = importOffline(file, pass)
	if e != nil {
		t.Fatal(e)
	}
	incoming, e := chooseJourney110(a, shareAll110, 1)
	if e != nil {
		t.Fatal(e)
	}
	appBase = t.TempDir()
	dest := t.TempDir()
	current.Directories = []string{dest}
	current.Minutes = 13
	if e = current.save(); e != nil {
		t.Fatal(e)
	}
	prefs = preferences{Opacity: 78, Rotation: rotation.Default()}
	if e = prefs.save(); e != nil {
		t.Fatal(e)
	}
	if e = atomicJSON(dataPath("taste.json"), tasteFile{Ratings: []photoRating{{Digest: d, Score: 5}}}); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(dataPath("settings.json"))
	if _, stats, e := journeyFiles110(appBase, incoming.Payload); e != nil || stats.ratings != 1 {
		t.Fatal(stats, e)
	}
	if e = stageJourney110(incoming); e != nil {
		t.Fatal(e)
	}
	if e = stageJourney110(incoming); e == nil {
		t.Fatal("overwrote pending import")
	}
	if len(archiveList(appBase)) != 1 {
		t.Fatal("missing rollback")
	}
	if e = applyScheduledRestore(appBase); e != nil {
		t.Fatal(e)
	}
	if data, e := os.ReadFile(dataPath("settings.json")); e != nil || !bytes.Equal(before, data) {
		t.Fatal("device settings changed")
	}
	prefs = preferences{}
	if e = readJSON("preferences.json", &prefs); e != nil || prefs.Opacity != 78 || prefs.ScoreGate.Minimum != 73 || !prefs.ScoreGate.HideUnknown || prefs.ScoreGate.Basis != scorePureAI || prefs.Learning105.Enabled || len(prefs.Learning105.Recent) != 1 || len(prefs.Bind110) != 2 {
		t.Fatalf("%+v %v", prefs, e)
	}
	var f tasteFile
	if e = readJSON("taste.json", &f); e != nil || len(f.Ratings) != 1 || f.Ratings[0].Score != 98 {
		t.Fatal("manual rating", e)
	}
	if g, e := loadCoachGear(); e != nil || !slices.Equal(g.Kits, gear.Kits) {
		t.Fatal(g, e)
	}
	attachJourney110()
	if len(prefs.Bind110) != 2 || len(prefs.Favorites) != 0 {
		t.Fatal("wrong folder matched")
	}
	cat := catalogLive.Load()
	moved := filepath.Join(dest, "new-name.jpg")
	b, e := os.ReadFile(paths[0])
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(moved, b, 0600); e != nil {
		t.Fatal(e)
	}
	row.Path = moved
	cat.mu.Lock()
	cat.rows[catKey(moved)] = &row
	cat.paths = append(cat.paths, catKey(moved))
	cat.mu.Unlock()
	attachJourney110()
	if !slices.Equal(prefs.Favorites, []string{moved}) || len(prefs.Bind110) != 1 {
		t.Fatal("late attachment", prefs.Favorites, prefs.Bind110)
	}
	notes, e := readStudies()
	if e != nil || notes.Items[d].Path != moved || notes.Items[d].Text != book.Items[d].Text {
		t.Fatal(notes, e)
	}
	if e = stageJourney110(incoming); e != nil {
		t.Fatal(e)
	}
	if e = applyScheduledRestore(appBase); e != nil {
		t.Fatal(e)
	}
	prefs = preferences{}
	if e = readJSON("preferences.json", &prefs); e != nil {
		t.Fatal(e)
	}
	attachJourney110()
	if len(prefs.Favorites) != 1 || len(prefs.Learning105.Recent) != 1 {
		t.Fatal("duplicate events or marks")
	}
}
func TestJourney110SelectionAndGuard(t *testing.T) {
	prepJourney110(t)
	a, _, e := collectJourney110(shareRules110 | shareEvents110)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = chooseJourney110(a, shareGear110, 1); e == nil {
		t.Fatal("empty selection")
	}
	sub, e := chooseJourney110(a, shareRules110, 0)
	if e != nil || sub.Payload.Journey.Scope != shareRules110 {
		t.Fatal(e)
	}
	sub.Payload.Journey.Gate.Minimum = 110
	if _, e = archiveSeal(sub.Payload); e == nil {
		t.Fatal("bad rule accepted")
	}
	j := journey110{Scope: shareNotes110, Lessons: map[string]studyEntry{strings.Repeat("a", 64): {Path: "foreign"}}}
	if validJourney110(archivePayload{Version: portable110, Journey: &j}) {
		t.Fatal("foreign path")
	}
	old, e := collectTaste()
	if e != nil {
		t.Fatal(e)
	}
	if upgraded, e := chooseJourney110(old, shareAll110, 0); e != nil || upgraded.Payload.Journey.Scope != shareTaste110 {
		t.Fatal(e)
	}
	prefs.Safety = true
	if _, _, e = collectJourney110(shareAll110); e == nil {
		t.Fatal("private export")
	}
}
func TestJourney110Conflicts(t *testing.T) {
	p := preferences{Favorites: []string{"a.jpg"}, Excluded: []string{"b.jpg"}, SafeImage: "safe.jpg", Bind110: map[string]uint8{"a": skip110, "b": like110 | replace110, "safe": skip110 | replace110}}
	q, ok, _ := resolveMarks110(p, nil, []galleryRef95{{"a.jpg", "a"}, {"b.jpg", "b"}, {"safe.jpg", "safe"}})
	if !ok || len(q.Favorites) != 2 || len(q.Excluded) != 0 || len(p.Bind110) != 3 {
		t.Fatal(q)
	}
	a := []event105{{"D", 30, 2}, {"D", 30, 2}}
	b := []event105{{"D", 30, 2}, {"F", 40, 0}}
	first := mergeEvents110(a, b)
	if len(first) != 3 || !slices.Equal(first, mergeEvents110(first, b)) || first[0].Digest != "F" {
		t.Fatal(first)
	}
}
func TestJourney110AutoExport(t *testing.T) {
	prepJourney110(t)
	old, hash, notice, next := travelSync110, syncHash110, syncNotice110, syncNext110
	defer func() { travelSync110, syncHash110, syncNotice110, syncNext110 = old, hash, notice, next }()
	path := filepath.Join(t.TempDir(), "WF-0123456789abcdef01234567.wfbak")
	pass := []byte("just-a-test-110")
	secret, e := protectLocal(pass)
	if e != nil {
		t.Fatal(e)
	}
	cfg := sync110{path, shareRules110, secret}
	if e = writeSync110(cfg); e != nil {
		t.Fatal(e)
	}
	loadSync110()
	if travelSync110.Path != path {
		t.Fatal("load sync")
	}
	if e = writeSnapshot110(cfg); e != nil {
		t.Fatal(e)
	}
	before, _ := os.ReadFile(path)
	if e = writeSnapshot110(cfg); e != nil {
		t.Fatal(e)
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Fatal("unchanged snapshot rewritten")
	}
	prefs.ScoreGate.Minimum = 81
	if e = writeSnapshot110(cfg); e != nil {
		t.Fatal(e)
	}
	got, e := importOffline(path, pass)
	if e != nil || got.Payload.Journey.Gate.Minimum != 81 {
		t.Fatal("wrong gate", e)
	}
	if e = stopSync110(); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(path); e != nil {
		t.Fatal("stop removed user archive")
	}
	if _, e = os.Stat(dataPath(syncFile110)); !os.IsNotExist(e) {
		t.Fatal("credentials not cleared")
	}
}
func TestJourney110Native(t *testing.T) {
	prepJourney110(t)
	initStyle()
	defer freeStyle()
	defer closeJourney110()
	if ok, e := navCommand(idJourney110); !ok || e != nil {
		t.Fatal(ok, e)
	}
	u := journeyView110
	if u == nil || u.scope() != shareAll110&^shareNotes110 || selected(u.policy) != 0 {
		t.Fatal("default scope")
	}
	if dest := os.Getenv("WF_JOURNEY_CAPTURE"); dest != "" {
		old := mainWindow
		mainWindow = u.h
		defer func() { mainWindow = old }()
		capturePlayer(t, dest, 766, 652)
	}
	setTick(u.checks[5], true)
	if u.scope() != shareAll110 {
		t.Fatal("optional notes")
	}
	if u.action(4) == nil {
		t.Fatal("missing password")
	}
	prefs.Safety = true
	if e := u.action(4); e != nil || journeyView110 != nil {
		t.Fatal("privacy", e)
	}
}
