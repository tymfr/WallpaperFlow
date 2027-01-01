package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

const peopleDir = "People-v1"
const peoplePolicy = "people-consent.dat"

type indexedFace struct {
	Area    [4]float64
	Vector  []byte
	Caution uint8 `json:",omitempty"`
}
type personPhoto struct {
	Path, Digest string
	Side         [4]int64
	Names        photoNames
	Faces        []indexedFace
	Complete     bool
	Manual       map[string]string `json:",omitempty"`
	Reference    map[string]int8   `json:",omitempty"`
}
type personMember struct {
	flags105, outcome105                     int
	Path, Digest, Key, Name, Source, Suggest string
	Area                                     [4]float64
	Hint                                     string
	feature                                  []byte
	// Evidence is ephemeral and never serialized to the metadata index.
	evidence   personEvidence
	anchor     bool
	preference int8
	caution    uint8
}
type personResult struct {
	members []personMember
	skipped int
	err     error
}

func (photo personPhoto) entries(withFace bool) []personMember {
	var out []personMember
	add := func(key, name, source string, area [4]float64, v []byte) {
		hint := ""
		if len(v) == 128 {
			hint = name
			name = ""
			source = "AI 人脸"
		}
		if s, ok := photo.Manual[key]; ok {
			if s == "" {
				return
			}
			name = s
			source = "手动"
			hint = ""
		}
		out = append(out, personMember{Path: photo.Path, Digest: photo.Digest, Key: key, Name: name, Source: source, Area: area, Hint: hint, feature: v, preference: photo.Reference[key]})
	}
	hints := make([]string, len(photo.Faces))
	for _, tag := range photo.Names {
		idx := -1
		if withFace {
			if tag.Area[2] > 0 {
				a := tag.Area
				for i, f := range photo.Faces {
					b := f.Area
					x, y := b[0]+b[2]/2, b[1]+b[3]/2
					if x >= a[0] && x <= a[0]+a[2] && y >= a[1] && y <= a[1]+a[3] {
						if idx >= 0 {
							idx = -1
							break
						}
						idx = i
					}
				}
			} else if len(photo.Names) == 1 && len(photo.Faces) == 1 {
				idx = 0
			}
		}
		if idx >= 0 && hints[idx] == "" && len(photo.Faces[idx].Vector) == 128 {
			hints[idx] = tag.Name
			continue
		}
		name := tag.Name
		if withFace {
			name += " · 仅标注"
		}
		add("tag/"+strings.ToLower(tag.Name), name, tag.Source, tag.Area, nil)
	}
	if withFace {
		for i, f := range photo.Faces {
			if len(f.Vector) != 128 {
				continue
			}
			before := len(out)
			add(fmt.Sprintf("face/%d", i), hints[i], "", f.Area, f.Vector)
			if len(out) > before {
				out[before].caution = f.Caution
			}
		}
	}
	return out
}

func unnamedPerson(p personMember) string {
	hash := sha256.Sum256([]byte(p.Digest + "|" + p.Key))
	return fmt.Sprintf("未命名 · %x", hash[:5])
}

// Cluster by visual evidence only. User corrections may be trusted as anchors.
// Metadata supplies display names only after identity assignments are complete.
func groupPeople(ctx context.Context, entries []personMember) error {
	if err := matchPeople(ctx, entries); err != nil {
		return err
	}
	names := map[string]string{}
	conflicts := map[string]bool{}
	reserved := map[string]bool{}
	for i := range entries {
		p := &entries[i]
		p.feature = nil
		if !strings.HasPrefix(p.Name, "未命名 · ") {
			reserved[strings.ToLower(p.Name)] = true
			continue
		}
		if p.Hint == "" {
			continue
		}
		if n := names[p.Name]; n != "" && !strings.EqualFold(n, p.Hint) {
			conflicts[p.Name] = true
		}
		names[p.Name] = p.Hint
	}
	labels := map[string]string{}
	for _, p := range entries {
		if labels[p.Name] != "" {
			continue
		}
		n := names[p.Name]
		if n == "" || conflicts[p.Name] {
			labels[p.Name] = p.Name
			continue
		}
		proposed := n
		for j := 2; reserved[strings.ToLower(proposed)]; j++ {
			proposed = fmt.Sprintf("%s · %d", n, j)
		}
		labels[p.Name] = proposed
		reserved[strings.ToLower(proposed)] = true
	}
	for i := range entries {
		p := &entries[i]
		if conflicts[p.Name] && p.Source != "手动" {
			p.Source = "姓名冲突"
		} else if p.Source != "姓名冲突" && p.Suggest == "" && p.Hint != "" && labels[p.Name] != p.Name {
			p.Source = "AI · 姓名标注"
		}
		if p.Suggest != "" {
			p.Suggest = labels[p.Suggest]
		}
		p.Name = labels[p.Name]
	}
	return nil
}

func peopleDB(base string) (*catDatabase, error) {
	dir := filepath.Join(base, peopleDir)
	if !localProtection.Load() || !privacyLocalPath(dir) {
		return nil, errLocalOnly
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	if safeFolder(dir) != nil {
		return nil, errLocalOnly
	}
	d, e := openCatDatabase(filepath.Join(dir, "people.sqlite3"))
	if e == nil && d.crypt == nil {
		d.close()
		return nil, errPrivateData
	}
	return d, e
}
func peopleRead(db *catDatabase, path string) (personPhoto, error) {
	var photo personPhoto
	var err error
	e := db.query("SELECT item FROM photos WHERE path=?", func(s string) { err = json.Unmarshal([]byte(s), &photo) }, catKey(path))
	return photo, errors.Join(e, err)
}
func peopleWrite(db *catDatabase, r personPhoto) error {
	raw, e := json.Marshal(r)
	if e != nil {
		return e
	}
	defer clear(raw)
	return db.query("INSERT OR REPLACE INTO photos(path,item) VALUES(?,?)", nil, catKey(r.Path), string(raw))
}
func peopleClear(base string) error {
	dir := filepath.Join(base, peopleDir)
	if !privacyLocalPath(dir) {
		return errLocalOnly
	}
	if _, e := os.Lstat(dir); os.IsNotExist(e) {
		return nil
	}
	if safeFolder(dir) != nil {
		return errLocalOnly
	}
	var problems []error
	for _, n := range []string{peopleSettingsFile95, peopleBackupFile95, indexKeyName, "people.sqlite3", "people.sqlite3-wal", "people.sqlite3-shm", "people.sqlite3-journal"} {
		if e := removePrivateFile(filepath.Join(dir, n)); e != nil {
			problems = append(problems, e)
		}
	}
	return errors.Join(problems...)
}
func peopleStamp(path string) (stamp [4]int64) {
	for i, s := range peopleSidecars(path) {
		if i >= 2 {
			break
		}
		if privacyLocalPath(s) && !vaultHidden(s) {
			if st, e := os.Lstat(s); e == nil && st.Mode().IsRegular() {
				stamp[i*2] = st.ModTime().UnixNano()
				stamp[i*2+1] = st.Size()
			}
		}
	}
	return
}
func (m *peopleGraphs) analyze(ctx context.Context, path string) ([]indexedFace, error) {
	select {
	case aiSlot <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-aiSlot }()
	img, e := renderOpen(path, true)
	if e != nil {
		return nil, e
	}
	defer img.close()
	if e = m.open(); e != nil {
		return nil, e
	}
	faces, e := detectSubjectPoints(img, m.detect, true)
	if e != nil {
		return nil, e
	}
	var out []indexedFace
	for _, face := range faces {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var v []byte
		if face.w*float64(img.size.w) >= 34 && face.h*float64(img.size.h) >= 34 && face.confidence >= .85 {
			v, e = m.vector(img, face)
			if e != nil {
				return nil, e
			}
		}
		out = append(out, indexedFace{Area: [4]float64{face.x, face.y, face.w, face.h}, Vector: v, Caution: faceCaution(face, img.size)})
	}
	return out, nil
}

type peopleProgress struct {
	done, total, faces atomic.Int64
	first              chan []personMember
}

func peopleScan(ctx context.Context, base string, c *localCatalog, mode int, refresh bool, progress *peopleProgress) (res personResult) {
	if mode < 1 || mode > 2 || c == nil || !localProtection.Load() {
		res.err = errLocalOnly
		return
	}
	db, e := peopleDB(base)
	if e != nil {
		res.err = e
		return
	}
	defer db.close()
	c.mu.RLock()
	paths := slices.Clone(c.paths)
	c.mu.RUnlock()
	var models peopleGraphs
	if refresh && mode == 2 {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		token, e := initGraphics()
		if e != nil {
			res.err = e
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		defer models.close()
	}
	reported := false
	progress.total.Store(int64(len(paths)))
	for i, key := range paths {
		if ctx.Err() != nil {
			res.err = ctx.Err()
			return
		}
		progress.done.Store(int64(i))
		c.mu.RLock()
		r := c.rows[key]
		if r == nil || r.Digest == "" || r.Broken {
			c.mu.RUnlock()
			continue
		}
		path, digest, size, stamp := r.Path, r.Digest, r.Size, r.Stamp
		width, height := r.Width, r.Height
		c.mu.RUnlock()
		if excluded := aiExcluded.Load(); excluded != nil && (*excluded)[key] {
			continue
		}
		if vaultHidden(path) || sensitivePending(digest) || !privacyLocalPath(path) {
			continue
		}
		p, e := peopleRead(db, path)
		if e != nil {
			res.err = e
			return
		}
		if p.Digest != digest || p.Path != path {
			p = personPhoto{}
		}
		if refresh {
			st, e := os.Stat(path)
			if e != nil || !st.Mode().IsRegular() || stamp != 0 && (size != st.Size() || stamp != st.ModTime().UnixNano()) {
				res.skipped++
				continue
			}
			side := peopleStamp(path)
			update := p.Path == "" || side != p.Side
			if update {
				p.Path, p.Digest, p.Side = path, digest, side
				p.Names = peopleMetadata(path)
			}
			if mode == 2 && !p.Complete {
				if productBusy() || aiStatus().Paused {
					models.close()
				}
				for productBusy() || aiStatus().Paused {
					select {
					case <-ctx.Done():
						res.err = ctx.Err()
						return
					case <-time.After(time.Second):
					}
				}
				if ctx.Err() != nil || vaultHidden(path) || sensitivePending(digest) {
					continue
				}
				faces, e := models.analyze(ctx, path)
				if e == nil {
					p.Faces, p.Complete = faces, true
					progress.faces.Add(1)
				} else {
					res.skipped++
				}
				update = true
				select {
				case <-ctx.Done():
					res.err = ctx.Err()
					return
				case <-time.After(25 * time.Millisecond):
				}
			}
			if update {
				if ctx.Err() != nil {
					res.err = ctx.Err()
					return
				}
				if e := peopleWrite(db, p); e != nil {
					res.err = e
					return
				}
			}
		}
		members := p.entries(mode == 2)
		// Older indexes have no landmark assessment. Pixel size is still known.
		for j := range members {
			r := &members[j]
			if len(r.feature) > 0 && smallFace(r.Area, width, height) {
				r.caution |= cautionSize
			}
		}
		res.members = append(res.members, members...)
		if !reported && refresh && progress.first != nil && len(res.members) >= 16 {
			preview := slices.Clone(res.members)
			if groupPeople(ctx, preview) == nil {
				select {
				case progress.first <- preview:
				default:
				}
			}
			reported = true
		}
	}
	progress.done.Store(int64(len(paths)))
	models.close()
	res.err = groupPeople(ctx, res.members)
	return
}

func peopleEdit(base string, entries []personMember, name string) error {
	_, err := applyPersonEdits(base, personTargets(entries, name, false))
	return err
}

// Undo lives only as long as this album window. Distinguish a removed
// mark (present, empty) from the absence of any manual decision.
type personEdit struct {
	member                         personMember
	name, expected                 string
	forget, check, expectedMissing bool
	preference, expectedPreference int8
}

func personTargets(entries []personMember, name string, separate bool) []personEdit {
	edits := make([]personEdit, 0, len(entries))
	for _, p := range entries {
		if separate {
			name = "单独 · " + strings.TrimPrefix(unnamedPerson(p), "未命名 · ")
		}
		p.feature = nil
		pref := p.preference
		if separate || name == "" {
			pref = 0
		}
		edits = append(edits, personEdit{member: p, name: name, preference: pref})
	}
	return edits
}

func applyPersonEdits(base string, edits []personEdit) ([]personEdit, error) {
	if len(edits) == 0 || privateMode() || vaultLocked() {
		return nil, errLocalOnly
	}
	d, e := peopleDB(base)
	if e != nil {
		return nil, e
	}
	defer d.close()
	if e = d.query("BEGIN IMMEDIATE", nil); e != nil {
		return nil, e
	}
	defer d.query("ROLLBACK", nil)
	var reverse []personEdit
	for _, edit := range edits {
		m := edit.member
		if vaultHidden(m.Path) || sensitivePending(m.Digest) || !privacyLocalPath(m.Path) {
			return nil, errLocalOnly
		}
		p, e := peopleRead(d, m.Path)
		if e != nil || p.Digest != m.Digest || p.Path != m.Path {
			return nil, errPrivateData
		}
		prior, ok := p.Manual[m.Key]
		priorPreference := p.Reference[m.Key]
		if edit.check && (ok == edit.expectedMissing || prior != edit.expected || priorPreference != edit.expectedPreference) {
			return nil, errPrivateData
		}
		reverse = append(reverse, personEdit{member: m, name: prior, forget: !ok, expectedMissing: edit.forget, expected: edit.name, check: true, preference: priorPreference, expectedPreference: edit.preference})
		if edit.preference == 0 {
			delete(p.Reference, m.Key)
		} else {
			if p.Reference == nil {
				p.Reference = map[string]int8{}
			}
			p.Reference[m.Key] = edit.preference
		}
		if edit.forget {
			delete(p.Manual, m.Key)
		} else {
			if p.Manual == nil {
				p.Manual = map[string]string{}
			}
			p.Manual[m.Key] = edit.name
		}
		if e = peopleWrite(d, p); e != nil {
			return nil, e
		}
	}
	if e = d.query("COMMIT", nil); e != nil {
		return nil, e
	}
	pEpoch20.Add(1)
	return reverse, nil
}
