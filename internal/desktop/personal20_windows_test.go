package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"photo-rotator/internal/lanshare"
)

func pFixture20(t *testing.T) *localCatalog {
	t.Helper()
	c := ratingFixture(t)
	old := localProtection.Swap(true)
	t.Cleanup(func() { personalClose20(); localProtection.Store(old) })
	return c
}

func pInbound20(t *testing.T, m map[string]string, n uint64) []byte {
	t.Helper()
	w := pWire20{1, pAll20, map[string]pCell20{}}
	for k, v := range m {
		w.Rows[k] = pCell20{v, pVector20{"12345678abcdef12": n}}
	}
	wire, _ := json.Marshal(w)
	if _, ok := pDecode20(wire); !ok {
		t.Fatal("invalid test packet", m)
	}
	return wire
}
func TestLANPersonal20ScopeAndValidation(t *testing.T) {
	id := strings.Repeat("a", 64)
	rate := pKey20(pRating20, id, "")
	marks := pKey20(pPeople20, id, id)
	raw := pInbound20(t, map[string]string{rate: "0", marks: pValue20(pPerson20{"明月", 1})}, 1)
	if len(personalFilter20(raw, 0)) > 0 || len(personalFilter20(raw, 1<<pStudy20)) > 0 {
		t.Fatal("sent fields to nonparticipating receiver")
	}
	out := personalFilter20(raw, 1<<pRating20)
	w, ok := pDecode20(out)
	if !ok || len(w.Rows) != 1 || w.Rows[rate].V != "0" || bytes.Contains(out, []byte("明月")) {
		t.Fatal("scope intersection")
	}
	for key, value := range map[string]string{
		rate: "101", pKey20(pTags20, id, ""): pValue20([]string{"E:\\private\\photo.jpg"}),
		pKey20(pStudy20, id, ""):       pValue20(studyEntry{Path: "D:/hidden.jpg", Text: "study"}),
		pKey20(pAlbum20, id, "../abc"): "1", marks: pValue20(pPerson20{"x", 5}),
		pKey20(pPeople20, id, "tag/original name"): pValue20(pPerson20{"x", 0}),
		pKey20(pAI20, id, ""):                      pValue20(pMarks20{-1}), pKey20(pFeedback20, id, ""): "{}",
		pRuleKey20: pValue20(scoreGate{Minimum: 101}),
	} {
		if pValid20(key, value) {
			t.Fatalf("bad payload accepted %s", key)
		}
	}
	if _, ok := pDecode20(make([]byte, pMax20+1)); ok {
		t.Fatal("oversize payload")
	}
	if _, ok := pDecode20(bytes.ReplaceAll(raw, []byte("12345678abcdef12"), []byte("abc"))); ok {
		t.Fatal("invalid revision")
	}
}

func TestLANPersonal20CrossPathImport(t *testing.T) {
	c := pFixture20(t)
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	db, e := openCatDatabase(filepath.Join(appBase, "personal-index.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	c.db = db
	defer db.close()
	id := a.Digest
	files := map[string]string{id: a.Path, b.Digest: b.Path}
	a.AI = nil
	const group = "synthetic group"
	if personalEnabled20(group) {
		t.Fatal("implicit consent")
	}
	book := pLocal20(group)
	if book == nil {
		t.Fatal("private storage")
	}
	if e := book.options(pAll20 &^ (1 << pPeople20)); e != nil {
		t.Fatal(e)
	}
	if personalEnabled20("other-group") {
		t.Fatal("global permission")
	}
	book = pLocal20(group)
	tag := pKey20(pTags20, id, "")
	pair, choice := pPair20(tasteAnswer{Left: id, Right: b.Digest, Choice: tasteLeft}, 'a')
	raw := pInbound20(t, map[string]string{
		pKey20(pRating20, id, ""): "0", pKey20(pFavorite20, id, ""): "1", tag: pValue20([]string{"城市", "夜景"}),
		pKey20(pAlbum20, id, "旅行"): "1", pKey20(pAI20, id, ""): pValue20(pMarks20{91, 83, 91, 93, 84, 86}),
		pKey20(pStudy20, id, ""):    pValue20(studyEntry{Text: "光线从主体左侧照进来", Saved: true}),
		pKey20(pFeedback20, id, ""): pValue20(pVote20{Level: 2}),
		pRuleKey20:                  pValue20(scoreGate{Minimum: 65}), pair: choice, pWeightKey20: pValue20([5]int{25, 25, 20, 15, 15}),
	}, 1)
	if msg := personalImport20(group, "deviceB", nil, raw); len(book.History) != 2 || !strings.Contains(msg, "2 项") {
		t.Fatal("only the global rule and weights can match before photos arrive", msg)
	}
	msg := personalImport20(group, "deviceB", files, raw)
	if len(book.History) != 10 {
		t.Fatalf("expected 10 fields, got %d, %s", len(book.History), msg)
	}
	if !slices.Equal(a.Tags, []string{"城市", "夜景"}) || a.AI != nil || a.SharedAI20 == nil || rowScore(a).ai <= 0 || rowScore(a).effective() != 0 {
		t.Fatal("scores or tags", rowScore(a))
	}
	if !slices.Equal(prefs.Favorites, []string{a.Path}) || prefs.ScoreGate.Minimum != 65 || len(prefs.Excluded) > 0 {
		t.Fatal("preferences", prefs)
	}
	album, e := loadAlbums()
	if e != nil || !slices.Equal(album.Albums[len(album.Albums)-1].Paths, []string{a.Path}) {
		t.Fatal("album", e)
	}
	notes, e := readStudies()
	if e != nil || notes.Items[id].Path != a.Path || !notes.Items[id].Saved {
		t.Fatal("study", e)
	}
	f := tasteCurrent()
	if len(f.Answers) != 1 || len(f.Feedback) != 1 || len(f.Ratings) != 1 || f.Six == nil || f.Six.Weights[0] != 25 {
		t.Fatal("learning", f)
	}
	exported := personalExport20(group, files)
	if len(exported) == 0 || bytes.Contains(exported, []byte(filepath.Base(a.Path))) || bytes.Contains(exported, []byte(appBase)) {
		t.Fatal("private filename or missing transfer")
	}
	personalImport20(group, "deviceB", files, raw)
	if len(book.History) != 10 || len(book.Conflicts) != 0 || len(tasteCurrent().Answers) != 1 {
		t.Fatalf("replay duplicated data: %d, %d", len(book.History), len(book.Conflicts))
	}
	encrypted, e := os.ReadFile(book.name)
	if e != nil || !bytes.HasPrefix(encrypted, []byte(privateHeader)) || bytes.Contains(encrypted, []byte(id)) {
		t.Fatal("unencrypted ledger")
	}
	personalClose20()
	if !personalEnabled20(group) || len(pLocal20(group).History) != 10 {
		t.Fatal("restart")
	}
	prefs.Safety = true
	if personalEnabled20(group) || len(personalExport20(group, files)) != 0 {
		t.Fatal("safety mode")
	}
}

func TestLANPersonal20CausalConflictRecovery(t *testing.T) {
	c := pFixture20(t)
	row := c.rows[c.paths[0]]
	id := row.Digest
	files := map[string]string{id: row.Path}
	k := pKey20(pRating20, id, "")
	b := pLocal20("cohort")
	if e := b.options(1 << pRating20); e != nil {
		t.Fatal(e)
	}
	remote := func(v string, n uint64) []byte { return pInbound20(t, map[string]string{k: v}, n) }
	send := func(v string, n uint64) { personalImport20("cohort", "peer", files, remote(v, n)) }
	send("76", 1)
	send("85", 2)
	send("76", 1)
	if b.Cells[k].V != "85" || len(b.History) != 2 {
		t.Fatal("stale update applied")
	}
	f := tasteCurrent()
	f.Ratings = slices.Clone(f.Ratings)
	f.Ratings[0].Score = 95
	if e := tasteStoreProfile(f, false); e != nil {
		t.Fatal(e)
	}
	send("67", 3)
	send("67", 3)
	if b.Cells[k].V != "95" || len(b.Conflicts) != 1 {
		t.Fatal("offline overwrite")
	}
	read := func() *pSnapshot20 { return pRead20(b.Mask, files) }
	decision := b.Conflicts["peer|"+k]
	b.resolve(read(), decision, false, false)
	if b.Cells[k].V != "67" || len(b.Conflicts) != 0 {
		t.Fatal("adopt remote")
	}
	saved := b.History[len(b.History)-1]
	b.resolve(read(), saved, false, true)
	if b.Cells[k].V != "95" {
		t.Fatal("restore")
	}
	after := maps.Clone(b.Cells[k].C)
	send("67", 3)
	if b.Cells[k].V != "95" || !maps.Equal(after, b.Cells[k].C) {
		t.Fatal("replay after restore")
	}
	send("57", 4)
	b.resolve(read(), b.Conflicts["peer|"+k], true, false)
	if b.Cells[k].V != "95" || len(b.Conflicts) != 0 {
		t.Fatal("keep local")
	}
	if e := b.options(0); e != nil || personalEnabled20("cohort") || len(b.History) != 0 || len(b.Cells) != 0 {
		t.Fatal("revoke", e)
	}
}

func TestLANPersonal20PeopleMarks(t *testing.T) {
	c := pFixture20(t)
	row := c.rows[c.paths[0]]
	previous := people
	people = peopleService{base: appBase, mode: 2}
	defer func() { people = previous }()
	p := personPhoto{Path: row.Path, Digest: row.Digest, Manual: map[string]string{"face/0": "旧姓名"}, Faces: []indexedFace{{Vector: bytes.Repeat([]byte{17}, 128), Area: [4]float64{.2, .2, .1, .1}}}}
	db, e := peopleDB(appBase)
	if e != nil {
		t.Fatal(e)
	}
	defer db.close()
	if e = peopleWrite(db, p); e != nil {
		t.Fatal(e)
	}
	group := "people"
	b := pLocal20(group)
	files := map[string]string{row.Digest: row.Path}
	if e = b.options(1 << pPeople20); e != nil {
		t.Fatal(e)
	}
	pCache20 = pPeopleScan20(appBase, 2, pEpoch20.Load())
	raw := personalExport20(group, files)
	w, ok := pDecode20(raw)
	if !ok || len(w.Rows) != 1 || bytes.Contains(raw, []byte("face/0")) || bytes.Contains(raw, []byte("Vector")) || bytes.Contains(raw, []byte(filepath.Base(row.Path))) {
		t.Fatal("unsafe slot")
	}
	for k, cell := range w.Rows {
		cell.C["12345678abcdef12"] = 1
		cell.V = pValue20(pPerson20{"新姓名", 1})
		w.Rows[k] = cell
	}
	data, _ := json.Marshal(w)
	personalImport20(group, "other", files, data)
	updated, e := peopleRead(db, row.Path)
	if e != nil || updated.Manual["face/0"] != "新姓名" || updated.Reference["face/0"] != 1 || !bytes.Equal(updated.Faces[0].Vector, p.Faces[0].Vector) {
		t.Fatal("manual correction", e)
	}
	people.mode = 0
	if personalEnabled20(group) || len(personalExport20(group, files)) > 0 {
		t.Fatal("missing people permission")
	}
}

func TestLANPersonal20Native(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	autoFixture(t)
	initStyle()
	defer freeStyle()
	defer closeLANShare()
	defer personalClose20()
	if e := openLANShare(); e != nil {
		t.Fatal(e)
	}
	personalOpen20(lanForm.h, "synthetic")
	if pForm20 == nil || len(pForm20.checks) != pKinds20 {
		t.Fatal("personal panel not shown")
	}
	for _, h := range pForm20.checks {
		if h == 0 || ticked(h) {
			t.Fatal("invalid initial scope")
		}
	}
	send(pForm20.h, wmCommand, pHistory20, 0)
	if !pForm20.history {
		t.Fatal("history")
	}
	send(pForm20.h, wmCommand, 2, 0)
	if pForm20 != nil {
		t.Fatal("close")
	}
}

func TestLANPersonal20ClearAndRecovery(t *testing.T) {
	c := pFixture20(t)
	id := c.rows[c.paths[0]].Digest
	rate, person := pKey20(pRating20, id, ""), pKey20(pPeople20, id, id)
	for _, group := range []string{"first", "second"} {
		book := pLocal20(group)
		if e := book.options(pAll20); e != nil {
			t.Fatal(e)
		}
		book.set(rate, "66", nil)
		book.set(person, pValue20(pPerson20{Name: "姓名"}), nil)
		book.History = []pChange20{{Key: person, Before: "before", Cell: book.Cells[person]}}
		book.Conflicts[person] = book.History[0]
		if e := book.save(); e != nil {
			t.Fatal(e)
		}
	}
	personalClose20()
	if e := pDiscard20(appBase, 1<<pPeople20); e != nil {
		t.Fatal(e)
	}
	for _, group := range []string{"first", "second"} {
		book := pLocal20(group)
		if book.Mask&(1<<pPeople20) != 0 || len(book.History)+len(book.Conflicts) > 0 || book.Cells[rate].V != "66" || len(book.Cells) != 1 {
			t.Fatal("residual people data or unrelated preferences lost")
		}
	}
	personalClose20()
	if e := pDiscard20(appBase, pAll20); e != nil {
		t.Fatal(e)
	}
	if personalEnabled20("first") || personalEnabled20("second") {
		t.Fatal("reset retained group policy")
	}
}
func TestLANPersonal20LargeScope(t *testing.T) {
	const count = 20351
	s := &pSnapshot20{mask: pAll20, files: map[string]string{}, values: map[string]string{}, indexed: map[string]bool{}}
	for i := range count {
		id := fmt.Sprintf("%064x", i+1)
		s.files[id] = "sample.jpg"
		s.indexed[id] = true
		s.values[pKey20(pAI20, id, "")] = pValue20(pMarks20{92, 90, 87, 78, 93, 71})
		s.values[pKey20(pRating20, id, "")] = "76"
	}
	b := pBook20{Node: "0123456789abcdef", Cells: map[string]pCell20{}}
	b.reconcile(s)
	data := b.encode(s)
	if len(data) == 0 || len(data) > pMax20 {
		t.Fatal("scope size")
	}
	r := personalFilter20(data, 1<<pRating20)
	profile, ok := pDecode20(r)
	if !ok || len(profile.Rows) != count || profile.Mask != 1<<pRating20 {
		t.Fatal("filtering large scope")
	}
	if len(b.merge("peer", profile, s)) != 0 {
		t.Fatal("identical large snapshot re-applied")
	}
	t.Logf("%d shared metadata items in %d bytes", len(b.Cells), len(data))
}

func TestLANPersonal20NegotiatedRenamedFile(t *testing.T) {
	cfg := autoFixture(t)
	defer personalClose20()
	code := lanshare.NewCode()
	src := lanNewDisk(cfg.Dirs)
	if e := src.initCloud20(code); e != nil {
		t.Fatal(e)
	}
	id := strings.Repeat("d", 64)
	from := filepath.Join(cfg.Dirs[0], "only-on-source.jpg")
	src.cloud.files = map[string]string{id: from}
	prefs.Favorites = []string{from}
	prefs.ScoreGate = scoreGate{Minimum: 79}
	if e := pLocal20(src.cloud.group).options(1<<pFavorite20 | 1<<pRule20); e != nil {
		t.Fatal(e)
	}
	src.cloud.publish()
	a, b := lanshare.NewCode(), lanshare.NewCode()
	var before cloudEnvelope20
	if e := json.Unmarshal(src.CloudData(b), &before); e != nil || len(before.Profile) != 0 {
		t.Fatal("first handshake disclosed metadata")
	}
	personalClose20()
	// The receiver has a separate DPAPI ledger and the same content under
	// another path. It grants favorites only, not the source's scoring rule.
	oldBase := appBase
	appBase = t.TempDir()
	defer func() { appBase = oldBase }()
	to := filepath.Join(appBase, "renamed.jpg")
	prefs = preferences{}
	dst := lanNewDisk([]string{appBase})
	if e := dst.initCloud20(code); e != nil {
		t.Fatal(e)
	}
	dst.cloud.files = map[string]string{id: to}
	if e := pLocal20(dst.cloud.group).options(1 << pFavorite20); e != nil {
		t.Fatal(e)
	}
	dst.cloud.publish()
	src.cloudReceive20(b, dst.CloudData(a))
	dst.cloudReceive20(a, src.CloudData(b))
	select {
	case item := <-dst.cloud.incoming:
		w, ok := pDecode20(item.data.Profile)
		if !ok || w.Mask != 1<<pFavorite20 || len(w.Rows) != 1 || bytes.Contains(item.data.Profile, []byte(filepath.Base(from))) {
			t.Fatal("wire mask mismatch")
		}
		dst.cloud.process(dst, item)
	default:
		t.Fatal("second handshake did not deliver personal data")
	}
	if !slices.Equal(prefs.Favorites, []string{to}) || prefs.ScoreGate.active() {
		t.Fatal("path mapping or remote rule leaked")
	}
	if e := pLocal20(dst.cloud.group).options(0); e != nil {
		t.Fatal(e)
	}
	dst.cloud.publish()
	src.cloudReceive20(b, dst.CloudData(a))
	var after cloudEnvelope20
	if e := json.Unmarshal(src.CloudData(b), &after); e != nil || len(after.Profile) != 0 {
		t.Fatal("remote revocation ignored")
	}
}
