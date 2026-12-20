package desktop

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const indexKeyName = "index-key.dat"

// A large AI or curation upgrade must not stall opens of unrelated stores.
var indexOpen, featureOpen, reportOpen, indexKeyLock sync.Mutex

func indexOpenLock(path string) *sync.Mutex {
	switch strings.ToLower(filepath.Base(path)) {
	case "ai-features.sqlite3":
		return &featureOpen
	case "curation.sqlite3":
		return &reportOpen
	}
	return &indexOpen
}

type indexCipher struct {
	cipher.AEAD
	index [32]byte
}

func loadIndexCipher(base string, create bool) (*indexCipher, error) {
	if create {
		indexKeyLock.Lock()
		defer indexKeyLock.Unlock()
	}
	path := filepath.Join(base, indexKeyName)
	if !privacyLocalPath(path) {
		return nil, errLocalOnly
	}
	wrapped, e := os.ReadFile(path)
	if os.IsNotExist(e) && create {
		if !localProtection.Load() {
			return nil, errPrivateData
		}
		raw := make([]byte, 64)
		if _, e = rand.Read(raw); e != nil {
			return nil, e
		}
		// Publish the protected key before beginning any database transaction.
		if e = writePrivateBytes(path, raw, false); e != nil {
			clear(raw)
			return nil, e
		}
		clear(raw)
		wrapped, e = os.ReadFile(path)
	}
	if e != nil || !bytes.HasPrefix(wrapped, []byte(privateHeader)) {
		return nil, errPrivateData
	}
	raw, e := unprotectLocal(wrapped[len(privateHeader):])
	defer clear(raw)
	if e != nil || len(raw) != 64 {
		return nil, errPrivateData
	}
	block, e := aes.NewCipher(raw[:32])
	if e != nil {
		return nil, e
	}
	g, e := cipher.NewGCM(block)
	if e != nil {
		return nil, e
	}
	return &indexCipher{g, [32]byte(raw[32:])}, nil
}

func sealBytes(c cipher.AEAD, plain []byte, purpose string) ([]byte, error) {
	nonce := make([]byte, c.NonceSize(), c.NonceSize()+len(plain)+c.Overhead())
	if _, e := rand.Read(nonce); e != nil {
		return nil, e
	}
	return c.Seal(nonce, nonce, plain, []byte(purpose)), nil
}
func openBytes(c cipher.AEAD, b []byte, purpose string) ([]byte, error) {
	n := c.NonceSize()
	if len(b) < n+c.Overhead() {
		return nil, errPrivateData
	}
	p, e := c.Open(nil, b[:n], b[n:], []byte(purpose))
	if e != nil {
		return nil, errPrivateData
	}
	return p, nil
}
func (c *indexCipher) token(kind, s string) string {
	mac := hmac.New(sha256.New, c.index[:])
	mac.Write([]byte(kind + "\x00" + s))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
func (c *indexCipher) encrypt(s, kind string) (string, error) {
	raw, e := sealBytes(c, []byte(s), kind)
	if e != nil {
		return "", e
	}
	return base64.RawStdEncoding.EncodeToString(raw), nil
}
func (c *indexCipher) decrypt(s, kind string) (string, error) {
	raw, e := base64.RawStdEncoding.DecodeString(s)
	if e != nil {
		return "", errPrivateData
	}
	p, e := openBytes(c, raw, kind)
	return string(p), e
}

// Keys are keyed digests. Only non-identifying job IDs, reason codes and
// ranking scores remain available for SQL filters. Bind each sealed value to
// its table and lookup key, including the job or rule for composite keys.
type indexTable struct {
	name, schema, columns, lookup, value string
	key, payload                         int
}

var indexTables = []indexTable{
	{"photos", "(path TEXT PRIMARY KEY,item TEXT NOT NULL)", "path,item", "path", "item", 0, 1},
	{"features", "(hash TEXT PRIMARY KEY,data TEXT NOT NULL) WITHOUT ROWID", "hash,data", "hash", "data", 0, 1},
	{"portrait_paths", "(k TEXT PRIMARY KEY,digest TEXT NOT NULL) WITHOUT ROWID", "k,digest", "k", "digest", 0, 1},
	{"reports", "(job TEXT,path TEXT,reason TEXT,record TEXT,score INTEGER,PRIMARY KEY(job,path))", "job,path,reason,record,score", "path", "record", 1, 3},
	{"decisions", "(rules TEXT,path TEXT,record TEXT,PRIMARY KEY(rules,path))", "rules,path,record", "path", "record", 1, 2},
}

func (t indexTable) aad(key, group string) string { return t.name + "\x00" + key + "\x00" + group }
func (d *catDatabase) pathOrder(s string) string {
	if d.crypt == nil || s == "" {
		return s
	}
	return d.crypt.token("reports", s)
}
func (c *indexCipher) query(d *catDatabase, sql string, row func(string), args []string) error {
	if len(args) == 0 && row == nil {
		return d.walk(sql, nil)
	}
	for _, t := range indexTables {
		if strings.HasPrefix(sql, "INSERT") && strings.Contains(sql, " INTO "+t.name) {
			if len(args) != strings.Count(t.columns, ",")+1 {
				return errPrivateData
			}
			args = slices.Clone(args)
			key := c.token(t.name, args[t.key])
			group := ""
			if t.key == 1 {
				group = args[0]
			}
			val, e := c.encrypt(args[t.payload], t.aad(key, group))
			if e != nil {
				return e
			}
			args[t.key], args[t.payload] = key, val
			return d.walk(sql, nil, args...)
		}
		if !strings.Contains(sql, " FROM "+t.name) {
			continue
		}
		if strings.Contains(sql, t.lookup+"=?") || strings.Contains(sql, t.lookup+">?") {
			args = slices.Clone(args)
			if args[t.key] != "" {
				args[t.key] = c.token(t.name, args[t.key])
			}
		}
		wantPath := t.name == "reports" && strings.HasPrefix(sql, "SELECT path FROM")
		if !wantPath && !strings.HasPrefix(sql, "SELECT "+t.value+" FROM") {
			break
		}
		fields := t.value + "," + t.lookup
		if t.key == 1 {
			fields += "," + strings.Split(t.columns, ",")[0]
		}
		sql = "SELECT " + fields + sql[strings.Index(sql, " FROM "):]
		return d.walk(sql, func(get func(int) string) error {
			group := ""
			if t.key == 1 {
				group = get(2)
			}
			s, e := c.decrypt(get(0), t.aad(get(1), group))
			if e != nil {
				return e
			}
			if wantPath {
				var rec jobRecord
				if json.Unmarshal([]byte(s), &rec) != nil {
					return errPrivateData
				}
				s = catKey(rec.Source.Path)
			}
			if row != nil {
				row(s)
			}
			return nil
		}, args...)
	}
	if strings.HasPrefix(sql, "INSERT") || strings.HasPrefix(sql, "UPDATE") {
		return errPrivateData
	}
	return d.walk(sql, func(get func(int) string) error {
		if row != nil {
			row(get(0))
		}
		return nil
	}, args...)
}

func (d *catDatabase) secure(path string) error {
	tables := map[string]bool{}
	if e := d.query("SELECT name FROM sqlite_master WHERE type='table'", func(s string) { tables[s] = true }); e != nil {
		return e
	}
	key, e := loadIndexCipher(filepath.Dir(path), !tables["wf_protection"])
	if e != nil {
		return e
	}
	check := key.token("database", filepath.Base(path))
	if tables["wf_protection"] {
		var stored string
		if e = d.query("SELECT tag FROM wf_protection", func(s string) { stored = s }); e != nil {
			return e
		}
		if stored != check {
			return errPrivateData
		}
		if tables["wf_cleanup"] {
			if e = d.finishProtection(); e != nil {
				return e
			}
		}
		d.crypt = key
		return nil
	}
	// Rename + copy + drop and the marker commit together. On interruption
	// SQLite rolls back to the readable old schema or recovers the sealed one.
	for _, q := range []string{"PRAGMA secure_delete=ON", "PRAGMA cache_size=-8192", "PRAGMA synchronous=FULL", "BEGIN IMMEDIATE"} {
		if e = d.query(q, nil); e != nil {
			return e
		}
	}
	defer d.walk("ROLLBACK", nil)
	for _, t := range indexTables {
		if !tables[t.name] {
			continue
		}
		if e = d.query("ALTER TABLE "+t.name+" RENAME TO wf_old", nil); e != nil {
			return e
		}
		if e = d.query("CREATE TABLE "+t.name+t.schema, nil); e != nil {
			return e
		}
		n := strings.Count(t.columns, ",") + 1
		insert := "INSERT INTO " + t.name + "(" + t.columns + ") VALUES(?" + strings.Repeat(",?", n-1) + ")"
		e = d.walk("SELECT "+t.columns+" FROM wf_old", func(get func(int) string) error {
			args := make([]string, n)
			for i := range args {
				args[i] = get(i)
			}
			return key.query(d, insert, nil, args)
		})
		if e != nil {
			return e
		}
		if e = d.query("DROP TABLE wf_old", nil); e != nil {
			return e
		}
	}
	if e = d.query("CREATE TABLE wf_protection(tag TEXT NOT NULL)", nil); e != nil {
		return e
	}
	if e = d.query("INSERT INTO wf_protection VALUES(?)", nil, check); e != nil {
		return e
	}
	if e = d.query("CREATE TABLE wf_cleanup(compact INTEGER)", nil); e != nil {
		return e
	}
	// The replacement and original tables coexist until DROP. Reclaim their
	// free pages, including any stale records deleted by older releases.
	compact := "0"
	if e = d.query("PRAGMA freelist_count", func(v string) {
		if v != "0" {
			compact = "1"
		}
	}); e != nil {
		return e
	}
	if e = d.query("INSERT INTO wf_cleanup VALUES(?)", nil, compact); e != nil {
		return e
	}
	if e = d.query("COMMIT", nil); e != nil {
		return e
	}
	if e = d.finishProtection(); e != nil {
		return e
	}
	d.crypt = key
	if e = d.walk("PRAGMA cache_size=-2000", nil); e != nil {
		return e
	}
	return d.walk("PRAGMA synchronous=NORMAL", nil)
}
func (d *catDatabase) finishProtection() error {
	var compact bool
	if e := d.query("SELECT compact FROM wf_cleanup", func(v string) { compact = v == "1" }); e != nil {
		return e
	}
	if compact {
		if e := d.query("VACUUM", nil); e != nil {
			return e
		}
	}
	busy := false
	if e := d.query("PRAGMA wal_checkpoint(TRUNCATE)", func(s string) { busy = s != "0" }); e != nil {
		return e
	}
	if busy {
		return errors.New("索引已加密，请关闭占用旧索引的窗口后重启。")
	}
	return d.walk("DROP TABLE wf_cleanup", nil)
}
