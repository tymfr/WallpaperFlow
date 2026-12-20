//go:build recoverycheck

package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the production schema, SQLite WAL, DPAPI and restore with synthetic
// records. No source images, user indexes or model weights are opened.
func TestPrivacyUpgradeScale(t *testing.T) {
	privateTest(t)
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	localProtection.Store(false)
	mainPath := dataPath("catalog.sqlite3")
	d, e := openCatDatabase(mainPath)
	must(e)
	job, e := openJobData(appBase)
	must(e)
	ai, e := openCatDatabase(dataPath("ai-features.sqlite3"))
	must(e)
	must(ai.query("CREATE TABLE features(hash TEXT PRIMARY KEY,data TEXT NOT NULL) WITHOUT ROWID", nil))
	for _, db := range []*catDatabase{d, job, ai} {
		must(db.query("BEGIN", nil))
	}
	const n = 20000
	for i := 0; i < n; i++ {
		file := filepath.Join(appBase, "模拟桌面", "壁纸", fmt.Sprintf("测试图%08d.jpg", i))
		digest := fmt.Sprintf("%064x", i+1)
		row := catalogRow{CatalogItem: CatalogItem{Path: file, Tags: []string{"自动化测试", "夏日风景"}, AutoTags: []string{"海滩", "山脉"}, Thumb: filepath.Join(appBase, "thumbs-v1", digest+".jpg"), Width: 1920, Height: 1080, Plays: i + 1, Quality: 72}, Digest: digest, Stamp: 20000000000, Version: catVersion}
		must(d.save(&row))
		f := aiFeature{Vision: strings.Repeat("A", 684), Chinese: strings.Repeat("B", 684), Labels: row.Tags, Beauty: 77}
		b, e := json.Marshal(f)
		must(e)
		must(ai.query("INSERT INTO features VALUES(?,?)", nil, aiFeatureKey(digest), string(b)))
		must(saveDecision(job, "sample", jobRecord{Source: jobFile{Path: file}, Rules: "test", Digest: digest, Reason: resultReject}))
	}
	for _, db := range []*catDatabase{d, job, ai} {
		must(db.query("COMMIT", nil))
		db.close()
	}
	localProtection.Store(true)
	for _, name := range []string{"catalog.sqlite3", "ai-features.sqlite3", "curation.sqlite3"} {
		path := dataPath(name)
		before, e := os.Stat(path)
		must(e)
		start := time.Now()
		db, e := openCatDatabase(path)
		must(e)
		elapsed := time.Since(start)
		after, e := os.Stat(path)
		must(e)
		t.Logf("%s %d rows: migrate %s / %d -> %d MiB", name, n, elapsed, before.Size()>>20, after.Size()>>20)
		var state string
		must(db.query("PRAGMA integrity_check", func(s string) { state = s }))
		if state != "ok" {
			t.Fatal(state)
		}
		db.close()
	}
	start := time.Now()
	db, e := openCatDatabase(mainPath)
	must(e)
	rows := map[string]*catalogRow{}
	must(db.read(rows))
	db.close()
	if len(rows) != n {
		t.Fatal(len(rows))
	}
	t.Log("catalog read", time.Since(start))
	start = time.Now()
	c := &localCatalog{rows: rows}
	a, e := archiveCollect(appBase, c)
	must(e)
	if len(a.Payload.Notes) != n {
		t.Fatal(len(a.Payload.Notes))
	}
	must(atomicJSON(dataPath("pending-restore.json"), a))
	must(applyScheduledRestore(appBase))
	t.Log("backup and restore", time.Since(start))
	db, e = openCatDatabase(mainPath)
	must(e)
	defer db.close()
	rows = map[string]*catalogRow{}
	must(db.read(rows))
	if len(rows) != n {
		t.Fatal(len(rows))
	}
	for i := 0; i < n; i++ {
		file := filepath.Join(appBase, "模拟桌面", "壁纸", fmt.Sprintf("测试图%08d.jpg", i))
		row := rows[catKey(file)]
		if row == nil || row.Plays != i+1 || len(row.Tags) != 2 || row.Tags[0] != "自动化测试" {
			t.Fatal("lost record", i)
		}
	}
}
