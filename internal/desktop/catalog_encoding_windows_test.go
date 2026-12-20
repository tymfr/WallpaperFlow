package desktop

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Create an actual earlier SQLite database with the UTF-16 API. Existing
// databases must stay readable and must not be converted or vacuumed on open.
func legacyCatalogFixture(t *testing.T, file string) *catDatabase {
	t.Helper()
	db := new(catDatabase)
	name, err := windows.UTF16PtrFromString(file)
	if err != nil {
		t.Fatal(err)
	}
	rc, _, _ := catSQL.NewProc("sqlite3_open16").Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db.handle)))
	if rc != 0 {
		t.Fatal(db.err(rc))
	}
	t.Cleanup(db.close)
	if err = db.query("CREATE TABLE photos(path TEXT PRIMARY KEY, item TEXT NOT NULL)", nil); err != nil {
		t.Fatal(err)
	}
	return db
}

func dbEncoding(t *testing.T, d *catDatabase) string {
	t.Helper()
	var encoding string
	if err := d.query("PRAGMA encoding", func(v string) { encoding = v }); err != nil {
		t.Fatal(err)
	}
	return encoding
}

func TestCatalogExistingUTF16(t *testing.T) {
	base := filepath.Join(t.TempDir(), "原始数据 🪟")
	if err := os.Mkdir(base, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(base, "catalog.sqlite3")
	older := legacyCatalogFixture(t, path)
	if got := dbEncoding(t, older); got != "UTF-16le" {
		t.Fatal(got)
	}
	const oldJSON = `{"Path":"C:\\桌面\\照片 🎨.png","Thumb":"C:\\缓存\\预览.jpg","Category":"朝霞","Tags":["风景","100% 'blue'"],"AutoTags":["清晨"],"Plays":42,"LastPlayed":1710354123,"Quality":91,"Score":0.7,"DHash":18446744073709551615,"Stamp":1777781123456778900,"Base":"相片","Version":2,"Feedback":[1,-2,3,4],"Snooze":1790354123,"Broken":false,"Camera":"","DuplicateOf":"","SimilarTo":""}`
	var original catalogRow
	if err := json.Unmarshal([]byte(oldJSON), &original); err != nil {
		t.Fatal(err)
	}
	if err := older.query("INSERT INTO photos(path,item) VALUES (?,?)", nil, catKey(original.Path), oldJSON); err != nil {
		t.Fatal(err)
	}
	older.close()
	for pass := 0; pass < 2; pass++ {
		d, err := openCatDatabase(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.close)
		if enc := dbEncoding(t, d); enc != "UTF-16le" {
			t.Fatal("changed existing encoding", enc)
		}
		got := map[string]*catalogRow{}
		if err := d.read(got); err != nil || !reflect.DeepEqual(got[catKey(original.Path)], &original) {
			t.Fatal("lost Unicode or metadata", err, got)
		}
		if pass == 0 {
			original.Plays++
			original.Tags = append(original.Tags, "多屏 📸")
			if err = d.save(&original); err != nil {
				t.Fatal(err)
			}
		}
		d.close()
	}
	if err := os.Rename(path, path+".closed"); err != nil {
		t.Fatal("handle leaked", err)
	}
}

func TestCatalogUTF8SpaceAndReports(t *testing.T) {
	var sizes [2]int64
	for idx := range sizes {
		base := t.TempDir()
		file := filepath.Join(base, "curation.sqlite3")
		if idx == 0 {
			legacyCatalogFixture(t, file).close()
		}
		d, err := openJobData(base)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.close)
		if got := dbEncoding(t, d); got != []string{"UTF-16le", "UTF-8"}[idx] {
			t.Fatal(got)
		}
		if err = d.query("BEGIN", nil); err != nil {
			t.Fatal(err)
		}
		for i := range 2000 {
			key := fmt.Sprintf("C:\\用户\\图库\\高山 山谷\\%06d.png", i)
			item := catalogRow{CatalogItem: CatalogItem{Path: key, Category: "蓝天", Thumb: "C:\\缓存\\" + strings.Repeat("e", 64) + ".jpg", Width: 2560, Height: 1440, Quality: 87}, Digest: strings.Repeat("a", 64), Version: catVersion}
			if err = d.save(&item); err != nil {
				t.Fatal(err)
			}
		}
		if err = d.query("COMMIT", nil); err != nil {
			t.Fatal(err)
		}
		r := jobRecord{Source: jobFile{Path: "C:\\工作\\🌄 与 100%.png"}, Rules: "规则-1", Reason: resultCopy, Target: jobFile{Path: "C:\\甄选\\🌄 与 100%.png"}}
		if err = saveDecision(d, "测试", r); err != nil {
			t.Fatal(err)
		}
		d.close()
		st, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		sizes[idx] = st.Size()
		d, err = openJobData(base)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(d.close)
		var got jobRecord
		err = d.query("SELECT record FROM reports WHERE job=? AND path=?", func(text string) {
			if e := json.Unmarshal([]byte(text), &got); e != nil {
				t.Error(e)
			}
		}, "测试", catKey(r.Source.Path))
		if err != nil || !reflect.DeepEqual(r, got) {
			t.Fatal("failed to read report", got, err)
		}
		rows := map[string]*catalogRow{}
		if err = d.read(rows); err != nil || len(rows) != 2000 {
			t.Fatal(err, len(rows))
		}
		d.close()
	}
	t.Logf("Same 2000 records and report: UTF-16 %d bytes, UTF-8 %d bytes", sizes[0], sizes[1])
	if sizes[1] >= sizes[0] {
		t.Fatal("new catalog did not save space")
	}
}
