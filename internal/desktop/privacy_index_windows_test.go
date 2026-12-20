package desktop

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivacyProtectedIntegration(t *testing.T) {
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	t.Run("LegacyUTF16", TestCatalogExistingUTF16)
	t.Run("Pagination", TestJobReportPagingExportAndCleanup)
	t.Run("Archive", TestScheduledArchiveRoundTrip)
}

func TestPrivacyMigrationRollbackAndRetry(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, "catalog.sqlite3")
	old := localProtection.Swap(false)
	defer localProtection.Store(old)
	db, e := openCatDatabase(path)
	if e != nil {
		t.Fatal(e)
	}
	defer db.close()
	row := catalogRow{CatalogItem: CatalogItem{Path: "保持原始数据.png", Tags: []string{strings.Repeat("no-data-loss", 6000)}}}
	if e = db.save(&row); e != nil {
		t.Fatal(e)
	}
	// SQLite cannot grow the database, reproducing SQLITE_FULL without
	// exhausting the device or changing any persistent user settings.
	if e = db.query("PRAGMA max_page_count=1", nil); e != nil {
		t.Fatal(e)
	}
	localProtection.Store(true)
	if e = db.secure(path); e == nil || !strings.Contains(e.Error(), "(13)") {
		t.Fatalf("expected SQLITE_FULL: %v", e)
	}
	check := func() {
		t.Helper()
		rows := map[string]*catalogRow{}
		if err := db.read(rows); err != nil {
			t.Fatal(err)
		}
		got := rows[catKey(row.Path)]
		if got == nil || len(got.Tags) != 1 || got.Tags[0] != row.Tags[0] {
			t.Fatal("lost source data")
		}
	}
	check()
	db.close()
	db, e = openCatDatabase(path)
	if e != nil {
		t.Fatal(e)
	}
	defer db.close()
	check()
	// Interrupted after commit but before journal cleanup.
	if e = db.walk("CREATE TABLE wf_cleanup(compact INTEGER)", nil); e != nil {
		t.Fatal(e)
	}
	if e = db.walk("INSERT INTO wf_cleanup VALUES(1)", nil); e != nil {
		t.Fatal(e)
	}
	db.close()
	db, e = openCatDatabase(path)
	if e != nil {
		t.Fatal(e)
	}
	defer db.close()
	check()
	if e = db.query("SELECT name FROM sqlite_master WHERE name='wf_cleanup'", func(string) { t.Error("cleanup still pending") }); e != nil {
		t.Fatal(e)
	}
}

func TestPrivacyIndexUpgrade(t *testing.T) {
	base := t.TempDir()
	old := localProtection.Swap(false)
	defer localProtection.Store(old)
	path := filepath.Join(base, "catalog.sqlite3")
	file := "do-not-leak-private-path.png"
	rawFeature := "feature-data-sentinel"
	row := catalogRow{CatalogItem: CatalogItem{Path: file, Tags: []string{"example"}}}
	db, e := openCatDatabase(path)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.save(&row); e != nil {
		t.Fatal(e)
	}
	// Simulate a previous release deleting data without wiping its free pages.
	if e = db.query("PRAGMA secure_delete=OFF", nil); e != nil {
		t.Fatal(e)
	}
	if e = db.query("INSERT INTO photos VALUES(?,?)", nil, "unused", strings.Repeat("old-secret-sentinel", 4000)); e != nil {
		t.Fatal(e)
	}
	if e = db.query("DELETE FROM photos WHERE path=?", nil, "unused"); e != nil {
		t.Fatal(e)
	}
	db.close()
	job, e := openJobData(base)
	if e != nil {
		t.Fatal(e)
	}
	rec := jobRecord{Source: jobFile{Path: file}, Reason: resultCandidate, Rules: "rules"}
	if e = saveDecision(job, "test", rec); e != nil {
		t.Fatal(e)
	}
	job.close()
	featurePath := filepath.Join(base, "ai-features.sqlite3")
	d, e := openCatDatabase(featurePath)
	if e != nil {
		t.Fatal(e)
	}
	if e = d.query("CREATE TABLE features(hash TEXT PRIMARY KEY, data TEXT NOT NULL) WITHOUT ROWID", nil); e != nil {
		t.Fatal(e)
	}
	if e = d.query("INSERT INTO features VALUES(?,?)", nil, file, rawFeature); e != nil {
		t.Fatal(e)
	}
	d.close()
	localProtection.Store(true)
	for range 2 {
		db, e = openCatDatabase(path)
		if e != nil {
			t.Fatal(e)
		}
		rows := map[string]*catalogRow{}
		if e = db.read(rows); e != nil || rows[file] == nil || rows[file].Tags[0] != "example" {
			t.Fatal("catalog", e)
		}
		if e = db.save(&row); e != nil {
			t.Fatal(e)
		}
		jobs, e := openJobData(base)
		if e != nil {
			t.Fatal(e)
		}
		for _, id := range []string{"test", ""} {
			v, e := lookupDecision(jobs, id, "rules", file)
			if e != nil || v.Source.Path != file {
				t.Fatal("job", e)
			}
		}
		got := ""
		if e = jobs.query("SELECT path FROM reports WHERE job=? AND reason=? ORDER BY score DESC,path", func(s string) { got = s }, "test", rec.Reason); e != nil || got != file {
			t.Fatal("path", e)
		}
		got = ""
		d, e = openCatDatabase(featurePath)
		if e != nil {
			t.Fatal(e)
		}
		if e = d.query("SELECT data FROM features WHERE hash=?", func(s string) { got = s }, file); e != nil || got != rawFeature {
			t.Fatal("feature", e)
		}
		for _, p := range []string{path, featurePath, filepath.Join(base, "curation.sqlite3")} {
			for _, suffix := range []string{"", "-wal", "-shm"} {
				b, e := os.ReadFile(p + suffix)
				if os.IsNotExist(e) && suffix != "" {
					continue
				}
				if e != nil || bytes.Contains(b, []byte(file)) || bytes.Contains(b, []byte(rawFeature)) || bytes.Contains(b, []byte("old-secret-sentinel")) {
					t.Fatal("leak", filepath.Base(p+suffix), e)
				}
			}
		}
		d.close()
		db.close()
		jobs.close()
	}
	if e = os.Remove(filepath.Join(base, indexKeyName)); e != nil {
		t.Fatal(e)
	}
	if bad, e := openCatDatabase(path); e == nil {
		bad.close()
		t.Fatal("accepted missing key")
	}
	if _, e = os.Stat(filepath.Join(base, indexKeyName)); !os.IsNotExist(e) {
		t.Fatal("silently replaced missing key")
	}
}

func TestPrivacyThumbUpgrade(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "thumbs-v1")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	old := localProtection.Swap(false)
	defer localProtection.Store(old)
	f, e := catWriteThumb(dir, strings.Repeat("a", 64), image.NewRGBA(image.Rect(0, 0, 18, 12)))
	if e != nil {
		t.Fatal(e)
	}
	localProtection.Store(true)
	if e = catalogStart(base, nil); e != nil {
		t.Fatal(e)
	}
	defer catalogStop()
	c := catalogLive.Load()
	<-c.upgradeDone
	if c.upgradeFailed.Load() {
		t.Fatal("upgrade failed")
	}
	token, e := initGraphics()
	if e != nil {
		t.Fatal(e)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	raw, e := os.ReadFile(f)
	if e != nil || !bytes.HasPrefix(raw, []byte(thumbHeader)) {
		t.Fatal("plain", e)
	}
	if _, w, h, e := catThumbnail(f); e != nil || w != 18 || h != 12 {
		t.Fatal(w, h, e)
	}
	raw[len(raw)-1] ^= 1
	if e = os.WriteFile(f, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, _, _, e := catThumbnail(f); e == nil {
		t.Fatal("accepted changed thumbnail")
	}
}

func TestPrivacyPasswordBackup(t *testing.T) {
	privateTest(t)
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(dataPath("contour.json"), []string{"private-ratio"}); e != nil {
		t.Fatal(e)
	}
	a, e := archiveCollect(appBase, nil)
	if e != nil || a.Payload.Files["contour.json"] != nil {
		t.Fatal("archive", e)
	}
	password := []byte("test-only-passphrase")
	file := filepath.Join(t.TempDir(), "offline.wfbak")
	if e = exportOffline(file, password, a); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(file)
	if e != nil || bytes.Contains(raw, []byte("settings.json")) || bytes.Contains(raw, password) {
		t.Fatal("plain backup")
	}
	if _, e = importOffline(file, []byte("wrong-code")); e == nil {
		t.Fatal("accepted bad password")
	}
	b, e := importOffline(file, password)
	if e != nil || b.Digest != a.Digest {
		t.Fatal("decode", e)
	}
	if e = stageRestore(appBase, b, nil, 7, func(int, int) bool { return true }); e != nil {
		t.Fatal(e)
	}
	if e = applyScheduledRestore(appBase); e != nil {
		t.Fatal(e)
	}
	raw[len(raw)-1] ^= 1
	if e = os.WriteFile(file, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = importOffline(file, password); e == nil {
		t.Fatal("accepted modified backup")
	}
}
