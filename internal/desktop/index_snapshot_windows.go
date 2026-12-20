package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
)

const pendingIndex = "pending-index.json"
const snapshotDB = "catalog.sqlite3"

var snapshotID = regexp.MustCompile("^[0-9]{8}-[0-9]{6}-[0-9]+$")

type restoreIndex struct{ ID, Hash string }

func snapshotPath(base, id string) (string, error) {
	if !snapshotID.MatchString(id) {
		return "", errPrivateData
	}
	dir := filepath.Join(base, "IndexRecovery", id)
	path := filepath.Join(dir, snapshotDB)
	if !privacyLocalPath(path) || safeFolder(dir) != nil {
		return "", errLocalOnly
	}
	if s, e := os.Lstat(path); e != nil || !s.Mode().IsRegular() {
		return "", errPrivateData
	}
	return path, nil
}
func (u *spaceUI) listSnapshots() {
	var list []string
	root := filepath.Join(appBase, "IndexRecovery")
	if privacyLocalPath(root) && safeFolder(root) == nil {
		items, _ := os.ReadDir(root)
		for _, v := range items {
			if v.IsDir() {
				if _, e := snapshotPath(appBase, v.Name()); e == nil {
					list = append(list, v.Name())
				}
			}
		}
	}
	slices.Reverse(list)
	if len(list) == 0 {
		list = []string{"—"}
	}
	h := u.controls[wsArchives]
	setRawChoices(h, list)
	setSelection(h, 0)
}
func (u *spaceUI) snapshotAction(id uintptr) error {
	if u.snapshot != nil {
		return nil
	}
	base := appBase
	ch := make(chan error, 1)
	if id == wsBackup {
		u.snapshot = ch
		go func() { ch <- saveIndex(base) }()
	} else {
		id := editText(u.controls[wsArchives])
		if !snapshotID.MatchString(id) {
			return errors.New(tr("请先选择索引快照。"))
		}
		if !albumConfirm(u.h, tr("下次启动时恢复此索引？将先备份当前索引。")) {
			return nil
		}
		u.snapshot = ch
		u.restoring = true
		go func() { ch <- scheduleIndex(base, id) }()
	}
	u.status(tr("正在校验索引…"))
	return nil
}
func scheduleIndex(base, id string) error {
	path, e := snapshotPath(base, id)
	if e != nil {
		return e
	}
	hash, e := albumFileHash(path)
	if e != nil {
		return e
	}
	return atomicJSON(filepath.Join(base, pendingIndex), restoreIndex{id, hash})
}
func saveIndex(base string) error {
	path := filepath.Join(base, snapshotDB)
	c, e := loadIndexCipher(base, false)
	if e != nil {
		return e
	}
	d, e := maintenanceDB(path, false)
	if e != nil {
		return e
	}
	defer d.close()
	return databaseCopy(context.Background(), d, path, c.token("database", snapshotDB))
}
func applyIndexRestore(base string) error {
	marker := filepath.Join(base, pendingIndex)
	b, e := privacyReadFile(marker)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var r restoreIndex
	if json.Unmarshal(b, &r) != nil {
		return errPrivateData
	}
	path, e := snapshotPath(base, r.ID)
	if e != nil {
		return e
	}
	c, e := loadIndexCipher(base, false)
	if e != nil {
		return e
	}
	src, e := maintenanceDB(path, false)
	if e != nil {
		return e
	}
	defer src.close()
	if e = src.query("BEGIN", nil); e != nil {
		return e
	}
	defer src.query("ROLLBACK", nil)
	var tag string
	if e = src.query("SELECT tag FROM wf_protection", func(v string) { tag = v }); e != nil || tag != c.token("database", snapshotDB) {
		return errPrivateData
	}
	hash, e := albumFileHash(path)
	if e != nil || hash != r.Hash {
		return errPrivateData
	}
	ctx := context.Background()
	plan, e := inspectDatabase(ctx, src, c, snapshotDB)
	if e != nil || plan.size() != 0 {
		return errPrivateData
	}
	if e = saveIndex(base); e != nil {
		return e
	}
	dst, e := maintenanceDB(filepath.Join(base, snapshotDB), false)
	if e != nil {
		return e
	}
	defer dst.close()
	if e = os.Remove(marker); e != nil {
		return e
	}
	return backupInto(ctx, src, dst)
}
