package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Never include live job queues, arbitrary user files, model weights or images.
var archiveFiles = []string{"settings.json", "preferences.json", "rules.json", "appearance.json", "displays.json", "daylight.json", "media.json", "albums.json", "ai-settings.json", "taste.json", "health.json", "journal.json", "resources.json", "portrait.json", "sensitive.json", "dna.json", "frame-memory.json", spaceFile, photoNotebookFile, lessonWallFile, cullBookFile, "asset-marks.json", "intelligence.json", "wall-lab.json", "extensions.json", coachData}

const archiveMax = 64 << 20

type archiveNote struct {
	Digest   string
	Tags     []string
	AutoTags []string
	Feedback [4]int
	Snooze   int64
}
type archivePayload struct {
	Journey *journey110 `json:",omitempty"`
	Version int
	Files   map[string]json.RawMessage
	Notes   map[string]archiveNote
}
type archiveEnvelope struct {
	Digest  string
	Payload archivePayload
}

func archiveRoot(base string) string { return filepath.Join(base, "Backups", "Scheduled") }
func archiveFolder(base string, create bool) (string, error) {
	dir := archiveRoot(base)
	for _, d := range []string{base, filepath.Dir(dir), dir} {
		if create {
			if e := os.Mkdir(d, 0700); e != nil && !os.IsExist(e) {
				return "", e
			}
		}
		if privateInput(d) != nil {
			return "", errLocalOnly
		}
		if e := safeFolder(d); e != nil {
			return "", e
		}
	}
	return dir, nil
}
func archiveList(base string) []string {
	dir, e := archiveFolder(base, false)
	if e != nil {
		return nil
	}
	items, _ := os.ReadDir(dir)
	var files []string
	for i := len(items) - 1; i >= 0; i-- {
		f := items[i]
		name := f.Name()
		if f.Type().IsRegular() && len(name) == len("20060102-150405.000000000.json") && strings.HasSuffix(name, ".json") {
			if _, err := time.Parse("20060102-150405.000000000", strings.TrimSuffix(name, ".json")); err == nil {
				files = append(files, name)
			}
		}
	}
	return files
}
func archiveValid(name string, b []byte) bool {
	if !slices.Contains(archiveFiles, name) || !json.Valid(b) || bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return false
	}
	if recoverable(name) {
		return validConfig(name, b)
	}
	switch name {
	case wallLabFile:
		var v wallLabSettings
		if json.Unmarshal(b, &v) != nil || v.Icons < 0 || v.Icons > 4 || !v.valid95() {
			return false
		}
		for k, name := range v.Bindings {
			if k == "" || name == "" || len(k) > 2048 || len(name) > 1024 {
				return false
			}
		}
		return true
	case "intelligence.json":
		return validIntelligence(b)
	case "extensions.json":
		return validPlugin(b)
	case coachData:
		var g coachGear
		return json.Unmarshal(b, &g) == nil && g.valid()
	case spaceFile:
		return validateSpaces(b)
	case "resources.json":
		var p productPolicy
		return json.Unmarshal(b, &p) == nil && p.valid()
	case "ai-settings.json":
		var c aiSettings
		return json.Unmarshal(b, &c) == nil && c.Pair >= 0 && c.Pair < len(studioPairs)
	case "dna.json":
		var cfg dnaConfig
		if json.Unmarshal(b, &cfg) != nil {
			return false
		}
		for _, w := range cfg.Weights {
			if w < -3 || w > 3 {
				return false
			}
		}
		return true
	case "frame-memory.json":
		return validFrameMemory(b)
	case "taste.json":
		var v tasteFile
		return json.Unmarshal(b, &v) == nil
	}
	return true
}
func archiveSeal(data archivePayload) (archiveEnvelope, error) {
	raw, e := json.Marshal(data)
	if e != nil || len(raw) > archiveMax-1024 || !((data.Journey == nil && (data.Version == 1 && data.Files["settings.json"] != nil || validTastePayload(data))) || validJourney110(data)) {
		return archiveEnvelope{}, errors.New("备份为空、过大或版本不受支持。")
	}
	for name, b := range data.Files {
		if !archiveValid(name, b) {
			return archiveEnvelope{}, errors.New("备份中包含异常配置。")
		}
	}
	return archiveEnvelope{fmt.Sprintf("%x", sha256.Sum256(raw)), data}, nil
}
func archiveRead(file string) (archiveEnvelope, error) {
	var a archiveEnvelope
	st, err := os.Lstat(file)
	if err != nil {
		return a, err
	}
	if !st.Mode().IsRegular() || st.Size() > archiveMax {
		return a, errors.New("备份文件异常。")
	}
	raw, err := privacyReadFile(file)
	if err != nil {
		return a, err
	}
	return archiveDecode(raw)
}
func archiveDecode(raw []byte) (archiveEnvelope, error) {
	var a archiveEnvelope
	if json.Unmarshal(raw, &a) == nil {
		sealed, e := archiveSeal(a.Payload)
		if e == nil && sealed.Digest == a.Digest {
			return sealed, nil
		}
	}
	return archiveEnvelope{}, errors.New("备份校验失败，已保留当前配置。")
}
func archiveCollect(base string, c *localCatalog) (archiveEnvelope, error) {
	data := archivePayload{Version: 1, Files: map[string]json.RawMessage{}, Notes: map[string]archiveNote{}}
	for _, name := range archiveFiles {
		file := filepath.Join(base, name)
		st, e := os.Lstat(file)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return archiveEnvelope{}, e
		}
		if !st.Mode().IsRegular() || st.Size() > archiveMax {
			return archiveEnvelope{}, errors.New("配置文件异常。")
		}
		raw, e := privacyReadFile(file)
		if e != nil {
			return archiveEnvelope{}, e
		}
		data.Files[name] = raw
	}
	if c != nil {
		c.mu.RLock()
		for key, r := range c.rows {
			if r != nil && !vaultHidden(r.Path) && (len(r.Tags)+len(r.AutoTags) > 0 || r.Feedback != [4]int{} || r.Snooze != 0) {
				data.Notes[key] = archiveNote{r.Digest, slices.Clone(r.Tags), slices.Clone(r.AutoTags), r.Feedback, r.Snooze}
			}
		}
		c.mu.RUnlock()
	}
	return archiveSeal(data)
}

var archiveWriteMu sync.Mutex

func nextArchiveName(now time.Time, names []string) string {
	const layout = "20060102-150405.000000000"
	// The Windows clock can return the same tick for two consecutive
	// backups. Preserve both, including the backup made before a restore.
	if len(names) > 0 {
		last, err := time.Parse(layout, strings.TrimSuffix(names[0], ".json"))
		if err == nil && !now.After(last) {
			now = last.Add(time.Nanosecond)
		}
	}
	return now.UTC().Format(layout) + ".json"
}

func archiveWrite(base string, c *localCatalog, keep int, manual bool) (string, error) {
	archiveWriteMu.Lock()
	defer archiveWriteMu.Unlock()
	dir, err := archiveFolder(base, true)
	if err != nil {
		return "", err
	}
	a, err := archiveCollect(base, c)
	if err != nil {
		return "", err
	}
	names := archiveList(base)
	if !manual && len(names) > 0 {
		if prior, e := archiveRead(filepath.Join(dir, names[0])); e == nil && prior.Digest == a.Digest {
			return names[0], nil
		}
	}
	name := nextArchiveName(time.Now(), names)
	if err = atomicJSON(filepath.Join(dir, name), a); err != nil {
		return "", err
	}
	if _, err = archiveRead(filepath.Join(dir, name)); err != nil {
		return "", err
	}
	for _, old := range names[max(0, min(len(names), keep-1)):] {
		// Do not remove damaged or foreign files even if their names look familiar.
		if _, e := archiveRead(filepath.Join(dir, old)); e == nil {
			if e = os.Remove(filepath.Join(dir, old)); e != nil {
				return name, e
			}
		}
	}
	return name, nil
}
func scheduleRestore(base, name string, c *localCatalog, keep int, confirm func(int, int) bool) error {
	if !slices.Contains(archiveList(base), name) {
		return errors.New("未找到选定的备份。")
	}
	a, e := archiveRead(filepath.Join(archiveRoot(base), name))
	if e != nil {
		return e
	}
	return stageRestore(base, a, c, keep, confirm)
}
func stageRestore(base string, a archiveEnvelope, c *localCatalog, keep int, confirm func(int, int) bool) error {
	var e error
	var p preferences
	if b := a.Payload.Files["preferences.json"]; b != nil {
		if e = json.Unmarshal(b, &p); e != nil {
			return e
		}
	}
	if !confirm(len(p.Favorites), len(a.Payload.Notes)) {
		return nil
	}
	if _, e = archiveWrite(base, c, keep, true); e != nil {
		return e
	}
	return atomicJSON(filepath.Join(base, "pending-restore.json"), a)
}

// Restore at the next startup under the application's singleton mutex. An
// interrupted restore is idempotent. SQLite edits run in a single transaction.
func applyScheduledRestore(base string) error {
	pending := filepath.Join(base, "pending-restore.json")
	a, e := archiveRead(pending)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	onlyTaste := a.Payload.Version == portableTaste || a.Payload.Version == portable110
	if a.Payload.Version == portable110 {
		a.Payload.Files, _, e = journeyFiles110(base, a.Payload)
		if e != nil {
			return e
		}
	} else if onlyTaste {
		a.Payload.Files, e = matchingTasteFiles(base, a.Payload)
		if e != nil {
			return e
		}
	}
	var db *catDatabase
	if _, err := os.Stat(filepath.Join(base, "catalog.sqlite3")); !onlyTaste && err == nil {
		db, e = openCatDatabase(filepath.Join(base, "catalog.sqlite3"))
		if e != nil {
			return e
		}
		defer db.close()
		if e = db.query("BEGIN IMMEDIATE", nil); e != nil {
			return e
		}
		defer db.query("ROLLBACK", nil)
		rows := map[string]*catalogRow{}
		if e = db.read(rows); e != nil {
			return e
		}
		for key, note := range a.Payload.Notes {
			r := rows[key]
			if r == nil || r.Digest != note.Digest {
				continue
			}
			r.Tags, r.AutoTags, r.Feedback, r.Snooze = note.Tags, note.AutoTags, note.Feedback, note.Snooze
			if e = db.save(r); e != nil {
				return e
			}
		}
	} else if !onlyTaste && !os.IsNotExist(err) {
		return err
	}
	type prior struct {
		name string
		data json.RawMessage
	}
	var rollback []prior
	undo := func() error {
		var errs []error
		for i := len(rollback) - 1; i >= 0; i-- {
			p := rollback[i]
			if p.data == nil {
				errs = append(errs, os.Remove(p.name))
			} else {
				errs = append(errs, atomicJSON(p.name, p.data))
			}
		}
		return errors.Join(errs...)
	}
	for _, name := range archiveFiles {
		path := filepath.Join(base, name)
		b := a.Payload.Files[name]
		// Older archives did not collect photography notes, culling history or asset ratings.
		if b == nil && (onlyTaste || name == photoNotebookFile || name == lessonWallFile || name == cullBookFile || name == "asset-marks.json" || name == coachData || name == "intelligence.json" || name == "extensions.json" || name == "wall-lab.json") {
			continue
		}
		old, err := privacyReadFile(path)
		if err != nil && !os.IsNotExist(err) {
			return errors.Join(err, undo())
		}
		if b == nil {
			if old == nil {
				continue
			}
			// Unset options revert to their pre-customization defaults.
			err = os.Remove(path)
		} else {
			err = atomicJSON(path, b)
		}
		if err != nil {
			return errors.Join(err, undo())
		}
		rollback = append(rollback, prior{path, old})
	}
	if db != nil {
		if e = db.query("COMMIT", nil); e != nil {
			return errors.Join(e, undo())
		}
	}
	return os.Remove(pending)
}
