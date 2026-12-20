package desktop

import (
	"encoding/json"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Use the SQLite runtime shipped with Windows. No compiler, server or
// additional DLL is required. Calls sharing a connection are serialized by
// the catalog lock. All user values are bound parameters.
var (
	catSQL = windows.NewLazySystemDLL("winsqlite3.dll")
	// UTF-8 is the default for newly created databases using sqlite3_open.
	// Existing UTF-16 files retain their original encoding. SQLite converts
	// text at the boundary, without rebuilding an existing user's library.
	catOpen    = catSQL.NewProc("sqlite3_open")
	catClose   = catSQL.NewProc("sqlite3_close")
	catPrepare = catSQL.NewProc("sqlite3_prepare_v2")
	catBind    = catSQL.NewProc("sqlite3_bind_text")
	catColumn  = catSQL.NewProc("sqlite3_column_text")
	catStep    = catSQL.NewProc("sqlite3_step")
	catFinish  = catSQL.NewProc("sqlite3_finalize")
	catMessage = catSQL.NewProc("sqlite3_errmsg")
	catBusy    = catSQL.NewProc("sqlite3_busy_timeout")
)

type catDatabase struct {
	handle uintptr
	crypt  *indexCipher
}

func openCatDatabase(path string) (*catDatabase, error) {
	if localProtection.Load() {
		for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
			if !privacyLocalPath(path + suffix) {
				return nil, errLocalOnly
			}
		}
		lock := indexOpenLock(path)
		lock.Lock()
		defer lock.Unlock()
	}
	for _, p := range []*windows.LazyProc{catOpen, catClose, catPrepare, catBind, catColumn, catStep, catFinish, catMessage, catBusy} {
		if err := p.Find(); err != nil {
			return nil, fmt.Errorf("Windows SQLite 不可用：%w", err)
		}
	}
	name, err := windows.BytePtrFromString(path)
	if err != nil {
		return nil, err
	}
	db := new(catDatabase)
	rc, _, _ := catOpen.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db.handle)))
	if rc != 0 {
		err := db.err(rc)
		db.close()
		return nil, err
	}
	catBusy.Call(db.handle, 800)
	for _, query := range []string{
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"CREATE TABLE IF NOT EXISTS photos(path TEXT PRIMARY KEY, item TEXT NOT NULL)",
	} {
		if err := db.query(query, nil); err != nil {
			db.close()
			return nil, err
		}
	}
	if localProtection.Load() {
		if err := db.secure(path); err != nil {
			db.close()
			return nil, err
		}
	}
	return db, nil
}
func (d *catDatabase) close() {
	if d != nil && d.handle != 0 {
		catClose.Call(d.handle)
		d.handle = 0
	}
}

// SQLite owns the returned text. Copy it before stepping or finalizing.
func catText(value uintptr) string {
	p := *(**byte)(unsafe.Pointer(&value))
	return windows.BytePtrToString(p)
}
func (d *catDatabase) err(rc uintptr) error {
	detail := ""
	if d.handle != 0 {
		msg, _, _ := catMessage.Call(d.handle)
		detail = catText(msg)
	}
	return fmt.Errorf("SQLite (%d) %s", rc, detail)
}
func (d *catDatabase) query(sql string, row func(string), args ...string) error {
	if d.crypt != nil {
		return d.crypt.query(d, sql, row, args)
	}
	return d.walk(sql, func(get func(int) string) error {
		if row != nil {
			row(get(0))
		}
		return nil
	}, args...)
}
func (d *catDatabase) walk(sql string, row func(func(int) string) error, args ...string) error {
	name, err := windows.BytePtrFromString(sql)
	if err != nil {
		return err
	}
	var stmt uintptr
	rc, _, _ := catPrepare.Call(d.handle, uintptr(unsafe.Pointer(name)), ^uintptr(0), uintptr(unsafe.Pointer(&stmt)), 0)
	if rc != 0 {
		return d.err(rc)
	}
	defer catFinish.Call(stmt)
	for i, s := range args {
		text, err := windows.BytePtrFromString(s)
		if err != nil {
			return err
		}
		// SQLITE_TRANSIENT asks SQLite to take its own copy.
		rc, _, _ = catBind.Call(stmt, uintptr(i+1), uintptr(unsafe.Pointer(text)), uintptr(len(s)), ^uintptr(0))
		if rc != 0 {
			return d.err(rc)
		}
	}
	for {
		rc, _, _ = catStep.Call(stmt)
		switch rc {
		case 100:
			if row != nil {
				if e := row(func(i int) string {
					val, _, _ := catColumn.Call(stmt, uintptr(i))
					if val == 0 {
						return ""
					}
					return catText(val)
				}); e != nil {
					return e
				}
			}
		case 101:
			return nil
		default:
			return d.err(rc)
		}
	}
}
func (d *catDatabase) save(r *catalogRow) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return d.query("INSERT OR REPLACE INTO photos(path,item) VALUES (?,?)", nil, catKey(r.Path), string(data))
}
func (d *catDatabase) read(rows map[string]*catalogRow) error {
	return d.query("SELECT item FROM photos", func(payload string) {
		var r catalogRow
		if err := json.Unmarshal([]byte(payload), &r); err == nil && r.Path != "" {
			rows[catKey(r.Path)] = &r
		}
	})
}
