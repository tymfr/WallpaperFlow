package desktop

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResourceProgressClock(t *testing.T) {
	deskSession(t)
	var p progressClock
	now := time.Unix(100, 0)
	tick := func(dt int, n, total int, paused bool) {
		p.sample(now.Add(time.Duration(dt)*time.Second), "本地 AI", n, total, true, paused)
	}
	tick(0, 20, 100, false)
	if p.status() != tr("估算中…") {
		t.Fatal(p)
	}
	tick(2, 24, 100, false)
	if !strings.Contains(p.status(), "00:38") {
		t.Fatal(p, p.status())
	}
	tick(4, 25, 100, true)
	if p.status() != tr("已暂停") || p.speed != 0 {
		t.Fatal(p)
	}
	tick(10, 25, 100, false)
	tick(12, 29, 100, false)
	if p.speed != 2 {
		t.Fatal(p)
	}
	tick(14, 31, 160, false)
	if p.speed != 0 {
		t.Fatal("phase transition retained stale ETA", p)
	}
	tick(15, 33, 160, false)
	tick(62, 33, 160, false)
	if p.speed != 0 {
		t.Fatal("stalled ETA", p)
	}
	tick(64, 160, 160, false)
	if p.status() != tr("已完成") {
		t.Fatal(p)
	}
}

func TestResourceDatabaseRecovery(t *testing.T) {
	privateTest(t)
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	source := filepath.Join(current.Directories[0], "test.png")
	must(os.WriteFile(source, []byte("original"), 0600))
	must(atomicJSON(dataPath("taste.json"), map[string]int{"rating": 89}))
	must(atomicJSON(dataPath("preferences.json"), preferences{Favorites: []string{source}}))
	read := func(p string) []byte { t.Helper(); b, e := os.ReadFile(p); must(e); return b }
	keep := map[string][]byte{}
	for _, p := range []string{source, dataPath("taste.json"), dataPath("preferences.json")} {
		keep[p] = read(p)
	}
	cat, e := openCatDatabase(dataPath("catalog.sqlite3"))
	must(e)
	defer cat.close()
	must(cat.save(&catalogRow{CatalogItem: CatalogItem{Path: source, Tags: []string{"tag-one"}}, AI: &aiMarks{Aesthetic: 83}}))
	jobs, e := openJobData(appBase)
	must(e)
	defer jobs.close()
	rec := jobRecord{Source: jobFile{Path: source}, Rules: "rules", Reason: resultReview}
	must(saveDecision(jobs, "report", rec))
	features, e := aiDB()
	must(e)
	defer features.close()
	must(features.query("INSERT INTO features VALUES(?,?)", nil, aiFeatureKey("good"), `{"Beauty":81}`))
	must(features.query("INSERT INTO features VALUES(?,?)", nil, aiFeatureKey("bad"), `{"Beauty":75}`))
	ctx := context.Background()
	check := databaseCheck(ctx, appBase)
	if check.Checked != 3 || check.Repaired != 0 || len(check.Warnings) != 0 {
		t.Fatal(check)
	}
	// Damage derived data only. Keep live handles open to exercise WAL backup.
	key := features.crypt.token("features", aiFeatureKey("bad"))
	must(features.walk("UPDATE features SET data='bad' WHERE hash=?", nil, key))
	must(jobs.walk("DROP INDEX report_kind", nil))
	must(jobs.walk("UPDATE decisions SET record='bad'", nil))
	check = databaseCheck(ctx, appBase)
	if check.Checked != 3 || check.Repaired != 3 || len(check.Warnings) != 0 {
		t.Fatal(check)
	}
	if !featureRepairQueue(features)[key] {
		t.Fatal("missing reanalysis token")
	}
	v, e := aiRead(features, "good")
	must(e)
	if v.Beauty != 81 {
		t.Fatal("valid feature lost")
	}
	v, e = aiRead(features, "bad")
	must(e)
	if v.Beauty != 0 {
		t.Fatal("corrupt feature retained")
	}
	rr, e := lookupDecision(jobs, "report", "", source)
	must(e)
	if rr.Reason != resultReview || rr.Source.Path != source {
		t.Fatal("report changed", rr)
	}
	rows := map[string]*catalogRow{}
	must(cat.read(rows))
	if r := rows[catKey(source)]; r == nil || r.AI.Aesthetic != 83 || r.Tags[0] != "tag-one" {
		t.Fatal("catalog changed")
	}
	for p, b := range keep {
		if !bytes.Equal(read(p), b) {
			t.Fatal("source or profile changed")
		}
	}
	snapshots, e := filepath.Glob(filepath.Join(appBase, "IndexRecovery", "*", "*.sqlite3"))
	must(e)
	if len(snapshots) != 2 {
		t.Fatal(snapshots)
	}
	for _, p := range snapshots {
		if bytes.Contains(read(p), []byte("test.png")) {
			t.Fatal("plaintext backup")
		}
		if filepath.Base(p) != "ai-features.sqlite3" {
			continue
		}
		d, e := maintenanceDB(p, false)
		must(e)
		var raw string
		must(d.query("SELECT data FROM features WHERE hash=?", func(s string) { raw = s }, key))
		d.close()
		if raw != "bad" {
			t.Fatal("backup not taken before repair")
		}
	}
	check = databaseCheck(ctx, appBase)
	if check.Checked != 3 || check.Repaired != 0 || len(check.Warnings) != 0 {
		t.Fatal("not idempotent", check)
	}
}
func TestResourceDatabaseRefusesUnsafeRepair(t *testing.T) {
	privateTest(t)
	d, e := openJobData(appBase)
	if e != nil {
		t.Fatal(e)
	}
	defer d.close()
	for _, q := range []string{"DROP INDEX report_kind", "INSERT INTO decisions VALUES('r','k','bad')"} {
		if e = d.walk(q, nil); e != nil {
			t.Fatal(e)
		}
	}
	root := dataPath("IndexRecovery")
	if e = os.WriteFile(root, []byte("occupied"), 0600); e != nil {
		t.Fatal(e)
	}
	r := databaseCheck(context.Background(), appBase)
	if len(r.Warnings) != 1 || r.Repaired != 0 {
		t.Fatal(r)
	}
	var raw string
	if e = d.walk("SELECT record FROM decisions", func(get func(int) string) error { raw = get(0); return nil }); e != nil || raw != "bad" {
		t.Fatal("changed on backup failure", e, raw)
	}
	if e = os.Remove(root); e != nil {
		t.Fatal(e)
	}
	if e = d.walk("INSERT INTO reports VALUES('j','p','x','damaged user report',1)", nil); e != nil {
		t.Fatal(e)
	}
	r = databaseCheck(context.Background(), appBase)
	if len(r.Warnings) != 1 || r.Repaired != 0 {
		t.Fatal(r)
	}
	if _, e = os.Lstat(root); !os.IsNotExist(e) {
		t.Fatal("unexpected backup or write", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r = databaseCheck(ctx, appBase); !r.When.IsZero() {
		t.Fatal("cancelled check published")
	}
}

func TestResourceDatabaseSchedule(t *testing.T) {
	privateTest(t)
	old, setup := databaseRecoveryPending, needsSetup
	databaseRecoveryPending, needsSetup = true, false
	defer func() { databaseRecoveryPending, needsSetup = old, setup }()
	productStart()
	defer productStop()
	product.nextInspect = time.Now().Add(-time.Minute)
	productTick()
	if product.inspecting == nil {
		t.Fatal("missed scheduled check")
	}
	end := time.Now().Add(5 * time.Second)
	for product.inspecting != nil && time.Now().Before(end) {
		time.Sleep(5 * time.Millisecond)
		productTick()
	}
	if product.report.When.IsZero() || product.inspecting != nil {
		t.Fatal(product.report)
	}
	productStop()
	databaseRecoveryPending = false
	productStart()
	if time.Until(product.nextInspect) < 6*24*time.Hour {
		t.Fatal("schedule not persisted")
	}
}

func TestResourceRollbackSlots(t *testing.T) {
	privateTest(t)
	if e := rememberVersion(); e != nil {
		t.Fatal(e)
	}
	old, e := previousRecord()
	if e != nil || !old.Staged {
		t.Fatal(old, e)
	}
	old.Version = "1.8.0"
	if e = atomicJSON(dataPath("previous-build.json"), old); e != nil {
		t.Fatal(e)
	}
	before, _, e := verifiedPrevious()
	if e != nil {
		t.Fatal(e)
	}
	root, e := previousPath(appBase)
	if e != nil {
		t.Fatal(e)
	}
	marker := filepath.Join(root, "portable.flag")
	if e = os.WriteFile(marker, []byte("occupied"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = rememberVersion(); e == nil {
		t.Fatal("nonempty marker overwritten")
	}
	if p, _, err := verifiedPrevious(); err != nil || p != before {
		t.Fatal("lost old version", err)
	}
	if e = os.Remove(marker); e != nil {
		t.Fatal(e)
	}
	if e = rememberVersion(); e != nil {
		t.Fatal(e)
	}
	item, e := previousRecord()
	if e != nil || item.Staged {
		t.Fatal("failed to switch slots", e)
	}
	// Legacy descriptors omit the slot and retain the original path.
	item.Version = "1.9.0"
	if e = atomicJSON(dataPath("previous-build.json"), item); e != nil {
		t.Fatal(e)
	}
	if p, _, err := verifiedPrevious(); err != nil || p != filepath.Join(root, "PhotoRotator.exe") {
		t.Fatal("legacy fallback", err)
	}
	for _, v := range []string{"200.1.1", "../old", "invalid", productVersion} {
		item.Version = v
		if e = atomicJSON(dataPath("previous-build.json"), item); e != nil {
			t.Fatal(e)
		}
		if _, _, e = verifiedPrevious(); e == nil {
			t.Fatal("invalid rollback", v)
		}
	}
}

func TestResourceClearDropsRepairQueue(t *testing.T) {
	privateTest(t)
	aiRuntimeStart()
	defer aiRuntimeStop()
	cat, e := openCatDatabase(dataPath("catalog.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	defer cat.close()
	if !catalogLive.CompareAndSwap(nil, &localCatalog{db: cat}) {
		t.Fatal("catalog in use")
	}
	defer catalogLive.Store(nil)
	d, e := aiDB()
	if e != nil {
		t.Fatal(e)
	}
	defer d.close()
	if e = d.walk("CREATE TABLE wf_rebuild(hash TEXT PRIMARY KEY) WITHOUT ROWID", nil); e != nil {
		t.Fatal(e)
	}
	if e = d.walk("INSERT INTO wf_rebuild VALUES(?)", nil, d.crypt.token("features", aiFeatureKey("synthetic"))); e != nil {
		t.Fatal(e)
	}
	if len(featureRepairQueue(d)) != 1 {
		t.Fatal("missing fixture")
	}
	if e = aiClearCache(); e != nil {
		t.Fatal(e)
	}
	st := waitAIJob(t)
	if len(featureRepairQueue(d)) != 0 {
		t.Fatal(st.Message)
	}
	if e = d.query("SELECT name FROM sqlite_master WHERE name='wf_rebuild'", func(string) { t.Error("stale rebuild table") }); e != nil {
		t.Fatal(e)
	}
}
