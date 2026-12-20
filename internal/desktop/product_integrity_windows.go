package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type databaseReport struct {
	When              time.Time
	Checked, Repaired int
	Warnings          []string
}

func (r databaseReport) summary() string {
	switch {
	case len(r.Warnings) > 0:
		return tr("检查异常，已保留原库") + " · " + strings.Join(r.Warnings, " / ")
	case r.Repaired > 0:
		return fmt.Sprintf(tr("备份后已修复 %d 项"), r.Repaired) + " · IndexRecovery"
	case r.Checked > 0:
		return fmt.Sprintf(tr("%d 个数据库正常"), r.Checked)
	case !r.When.IsZero():
		return tr("未发现本地索引")
	}
	return tr("索引尚未检查")
}

// Do not call openCatDatabase for diagnostics. It creates missing files,
// updates schemas and migrates data, all of which must be avoided until
// the source and its encryption key have been verified.
func maintenanceDB(path string, create bool) (*catDatabase, error) {
	if !localProtection.Load() {
		return nil, errLocalOnly
	}
	for _, s := range []string{"", "-wal", "-shm", "-journal"} {
		if !privacyLocalPath(path + s) {
			return nil, errLocalOnly
		}
	}
	open := catSQL.NewProc("sqlite3_open_v2")
	if e := open.Find(); e != nil {
		return nil, e
	}
	name, e := windows.BytePtrFromString(path)
	if e != nil {
		return nil, e
	}
	flags := uintptr(2) // read-write, no create
	if create {
		flags |= 4
	}
	d := new(catDatabase)
	rc, _, _ := open.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&d.handle)), flags, 0)
	if rc != 0 {
		e = d.err(rc)
		d.close()
		return nil, e
	}
	catBusy.Call(d.handle, 500)
	for _, q := range []string{"PRAGMA trusted_schema=OFF", "PRAGMA synchronous=FULL", "PRAGMA cache_size=-2048"} {
		if e = d.query(q, nil); e != nil {
			d.close()
			return nil, e
		}
	}
	return d, nil
}

func databaseCopy(ctx context.Context, src *catDatabase, path, tag string) error {
	root := filepath.Join(filepath.Dir(path), "IndexRecovery")
	if !privacyLocalPath(root) {
		return errLocalOnly
	}
	if e := os.MkdirAll(root, 0700); e != nil {
		return e
	}
	if e := safeFolder(root); e != nil {
		return e
	}
	dir, e := os.MkdirTemp(root, time.Now().Format("20060102-150405-"))
	if e != nil {
		return e
	}
	dest := filepath.Join(dir, filepath.Base(path))
	d, e := maintenanceDB(dest, true)
	if e != nil {
		return e
	}
	defer d.close()
	if e = backupInto(ctx, src, d); e != nil {
		return e
	}
	// Verify the protected snapshot on a new handle after the backup commits.
	d.close()
	snapshot, e := maintenanceDB(dest, false)
	if e != nil {
		return e
	}
	defer snapshot.close()
	var got string
	if e = snapshot.query("SELECT tag FROM wf_protection", func(s string) { got = s }); e != nil || got != tag {
		return errPrivateData
	}
	return ctx.Err()
}

type repairCacheRow struct{ table, key, group string }
type repairPlan struct {
	rows               []repairCacheRow
	missingReportIndex bool
	reindex            bool
}

func (p *repairPlan) size() int {
	n := len(p.rows)
	if p.missingReportIndex {
		n++
	}
	if p.reindex {
		n++
	}
	return n
}
func inspectDatabase(ctx context.Context, d *catDatabase, c *indexCipher, name string) (repairPlan, error) {
	var plan repairPlan
	var tables = map[string]bool{}
	var reportIndex, triggers bool
	e := d.walk("SELECT type,name FROM sqlite_master", func(get func(int) string) error {
		switch get(0) {
		case "table":
			tables[get(1)] = true
		case "index":
			if get(1) == "report_kind" {
				reportIndex = true
			}
		case "trigger":
			triggers = true
		}
		return ctx.Err()
	})
	if e != nil {
		return plan, e
	}
	if triggers || !tables["photos"] || tables["wf_cleanup"] {
		return plan, errPrivateData
	}
	plan.missingReportIndex = name == "curation.sqlite3" && tables["reports"] && !reportIndex
	var physical bool
	e = d.query("PRAGMA integrity_check", func(s string) {
		if s == "ok" {
			return
		}
		// Only SQLite index-entry discrepancies are repairable. Never
		// rebuild a table in response to damaged pages, schema or I/O errors.
		if (strings.HasPrefix(s, "row ") && strings.Contains(s, " missing from index ") || strings.HasPrefix(s, "wrong # of entries in index ")) && (strings.HasSuffix(s, " report_kind") || strings.HasSuffix(s, " sqlite_autoindex_photos_1") || strings.HasSuffix(s, " sqlite_autoindex_decisions_1") || strings.HasSuffix(s, " sqlite_autoindex_reports_1")) {
			plan.reindex = true
		} else {
			physical = true
		}
	})
	if e != nil {
		return plan, e
	}
	if physical {
		return plan, errPrivateData
	}
	for _, t := range indexTables {
		if !tables[t.name] {
			continue
		}
		// All identifiers come from the fixed indexTables list. No names or
		// plaintext paths from the database are interpolated into SQL.
		e = d.walk("SELECT "+t.columns+" FROM "+t.name+" NOT INDEXED", func(get func(int) string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			key, group := get(t.key), ""
			if t.key == 1 {
				group = get(0)
			}
			raw, e := c.decrypt(get(t.payload), t.aad(key, group))
			if e == nil && (t.name == "portrait_paths" || json.Valid([]byte(raw))) {
				return nil
			}
			if !(name == "ai-features.sqlite3" && (t.name == "features" || t.name == "portrait_paths") || name == "curation.sqlite3" && t.name == "decisions") || key == "" || len(plan.rows) >= 512 {
				return errPrivateData
			}
			plan.rows = append(plan.rows, repairCacheRow{t.name, key, group})
			return nil
		})
		if e != nil {
			return plan, e
		}
	}
	return plan, ctx.Err()
}

func (p repairPlan) apply(ctx context.Context, d *catDatabase) error {
	if p.reindex {
		if e := d.walk("REINDEX", nil); e != nil {
			return e
		}
	}
	if p.missingReportIndex {
		if e := d.walk("CREATE INDEX report_kind ON reports(job,reason,path)", nil); e != nil {
			return e
		}
	}
	for _, row := range p.rows {
		if e := ctx.Err(); e != nil {
			return e
		}
		var e error
		switch row.table {
		case "features":
			// Store only the already keyed, opaque lookup token. AI analysis
			// consumes this queue lazily, following the user's analysis policy.
			if e = d.walk("CREATE TABLE IF NOT EXISTS wf_rebuild(hash TEXT PRIMARY KEY) WITHOUT ROWID", nil); e != nil {
				return e
			}
			if e = d.walk("INSERT OR IGNORE INTO wf_rebuild(hash) VALUES(?)", nil, row.key); e != nil {
				return e
			}
			e = d.walk("DELETE FROM features WHERE hash=?", nil, row.key)
		case "portrait_paths":
			e = d.walk("DELETE FROM portrait_paths WHERE k=?", nil, row.key)
		case "decisions":
			e = d.walk("DELETE FROM decisions WHERE rules=? AND path=?", nil, row.group, row.key)
		default:
			return errPrivateData
		}
		if e != nil {
			return e
		}
	}
	return ctx.Err()
}

func inspectAndRepair(ctx context.Context, path string) (int, error) {
	d, e := maintenanceDB(path, false)
	if e != nil {
		return 0, e
	}
	defer d.close()
	c, e := loadIndexCipher(filepath.Dir(path), false)
	if e != nil {
		return 0, e
	}
	name := filepath.Base(path)
	// One read snapshot spans inspection, online backup and the write
	// upgrade. SQLite refuses the upgrade if another WAL writer committed.
	if e = d.walk("BEGIN", nil); e != nil {
		return 0, e
	}
	defer d.walk("ROLLBACK", nil)
	tag := c.token("database", name)
	var got string
	if e = d.query("SELECT tag FROM wf_protection", func(s string) { got = s }); e != nil || got != tag {
		return 0, errPrivateData
	}
	plan, e := inspectDatabase(ctx, d, c, name)
	if e != nil || plan.size() == 0 {
		return 0, e
	}
	if e = databaseCopy(ctx, d, path, tag); e != nil {
		return 0, e
	}
	if e = plan.apply(ctx, d); e != nil {
		return 0, e
	}
	// Verify SQLite and every authenticated user record before committing.
	after, e := inspectDatabase(ctx, d, c, name)
	if e != nil || after.size() != 0 {
		return 0, errPrivateData
	}
	if e = ctx.Err(); e != nil {
		return 0, e
	}
	if e = d.walk("COMMIT", nil); e != nil {
		return 0, e
	}
	return plan.size(), nil
}

func databaseCheck(ctx context.Context, base string) databaseReport {
	report := databaseReport{}
	for _, item := range []struct{ name, label string }{{"catalog.sqlite3", "图库"}, {"ai-features.sqlite3", "AI"}, {"curation.sqlite3", "甄选"}} {
		if ctx.Err() != nil {
			return databaseReport{}
		}
		path := filepath.Join(base, item.name)
		if !privacyLocalPath(path) {
			report.Warnings = append(report.Warnings, item.label)
			continue
		}
		info, e := os.Lstat(path)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		var count int
		if e == nil && info.Mode().IsRegular() && info.Size() > 0 {
			count, e = inspectAndRepair(ctx, path)
		} else {
			e = errPrivateData
		}
		if e != nil {
			report.Warnings = append(report.Warnings, item.label)
			continue
		}
		report.Checked++
		report.Repaired += count
	}
	if ctx.Err() == nil {
		report.When = time.Now()
	}
	return report
}

func featureRepairQueue(d *catDatabase) map[string]bool {
	if d == nil || d.crypt == nil {
		return nil
	}
	var todo map[string]bool
	_ = d.walk("SELECT hash FROM wf_rebuild", func(get func(int) string) error {
		if todo == nil {
			todo = map[string]bool{}
		}
		todo[get(0)] = true
		return nil
	})
	return todo
}

func backupInto(ctx context.Context, src, d *catDatabase) error {
	begin, step, finish := catSQL.NewProc("sqlite3_backup_init"), catSQL.NewProc("sqlite3_backup_step"), catSQL.NewProc("sqlite3_backup_finish")
	if begin.Find() != nil || step.Find() != nil || finish.Find() != nil {
		return errPrivateData
	}
	main, _ := windows.BytePtrFromString("main")
	b, _, _ := begin.Call(d.handle, uintptr(unsafe.Pointer(main)), src.handle, uintptr(unsafe.Pointer(main)))
	if b == 0 {
		return errPrivateData
	}
	var rc uintptr
	for ctx.Err() == nil {
		rc, _, _ = step.Call(b, 128)
		if rc != 0 {
			break
		}
	}
	ok, _, _ := finish.Call(b)
	if rc != 101 || ok != 0 {
		return errPrivateData
	}
	return nil
}
