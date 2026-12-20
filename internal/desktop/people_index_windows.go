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
	Area   [4]float64
	Vector []byte
}
type personPhoto struct {
	Path, Digest string
	Side         [4]int64
	Names        photoNames
	Faces        []indexedFace
	Complete     bool
	Manual       map[string]string `json:",omitempty"`
}
type personMember struct {
	Path, Digest, Key, Name, Source, Suggest string
	Area                                     [4]float64
	Hint                                     string
	feature                                  []byte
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
		out = append(out, personMember{photo.Path, photo.Digest, key, name, source, "", area, hint, v})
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
			add(fmt.Sprintf("face/%d", i), hints[i], "", f.Area, f.Vector)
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
	type anchor struct {
		name string
		v    []byte
	}
	var anchors []anchor
	samples := map[string]int{}
	buckets := map[int][]int{}
	// Bounded candidate search on large collections. No all-pairs matrix.
	hash := func(v []byte, band int) int {
		h := band << 8
		for j := range 8 {
			h |= int(v[band*8+j]>>7) << j
		}
		return h
	}
	add := func(p personMember) {
		if len(p.feature) != 128 || samples[p.Name] >= 6 {
			return
		}
		samples[p.Name]++
		for b := range 16 {
			k := hash(p.feature, b)
			buckets[k] = append(buckets[k], len(anchors))
		}
		anchors = append(anchors, anchor{p.Name, p.feature})
	}
	used := map[string]map[string]bool{}
	mark := func(p personMember) {
		if used[p.Path] == nil {
			used[p.Path] = map[string]bool{}
		}
		used[p.Path][p.Name] = true
	}
	for _, p := range entries {
		if p.Name != "" {
			if p.Source == "手动" && !strings.HasPrefix(p.Name, "单独 · ") {
				add(p)
			}
			mark(p)
		}
	}
	for i := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		p := &entries[i]
		if p.Name != "" {
			continue
		}
		best, runner := 0., 0.
		var name string
		consider := func(a anchor) {
			if used[p.Path][a.name] {
				return
			}
			score := personCosine(a.v, p.feature)
			if name == a.name {
				best = max(best, score)
				return
			}
			if score > best {
				runner, best, name = best, score, a.name
			} else {
				runner = max(runner, score)
			}
		}
		if len(anchors) < 768 {
			for _, a := range anchors {
				consider(a)
			}
		} else {
			for b := range 16 {
				k := hash(p.feature, b)
				for _, mask := range []int{0, 1, 2, 4, 8, 16, 32, 64, 128} {
					ids := buckets[k^mask]
					for _, id := range ids[:min(len(ids), 24)] {
						consider(anchors[id])
					}
				}
			}
		}
		p.Name = unnamedPerson(*p)
		switch {
		case best >= .59 && best-runner >= .09:
			p.Name = name
			p.Source = "AI 匹配"
		case best >= .32:
			p.Suggest = name
			p.Source = "待确认"
		default:
			add(*p)
		}
		mark(*p)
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
		if conflicts[p.Name] {
			p.Source = "姓名冲突"
		} else if p.Hint != "" && labels[p.Name] != p.Name {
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
	for _, n := range []string{indexKeyName, "people.sqlite3", "people.sqlite3-wal", "people.sqlite3-shm", "people.sqlite3-journal"} {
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
		out = append(out, indexedFace{[4]float64{face.x, face.y, face.w, face.h}, v})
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
		res.members = append(res.members, p.entries(mode == 2)...)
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
	if len(entries) == 0 || privateMode() || vaultLocked() {
		return errLocalOnly
	}
	d, e := peopleDB(base)
	if e != nil {
		return e
	}
	defer d.close()
	if e = d.query("BEGIN IMMEDIATE", nil); e != nil {
		return e
	}
	defer d.query("ROLLBACK", nil)
	for _, m := range entries {
		if vaultHidden(m.Path) || sensitivePending(m.Digest) || !privacyLocalPath(m.Path) {
			return errLocalOnly
		}
		p, e := peopleRead(d, m.Path)
		if e != nil || p.Digest != m.Digest || p.Path != m.Path {
			return errPrivateData
		}
		if p.Manual == nil {
			p.Manual = map[string]string{}
		}
		p.Manual[m.Key] = name
		if e = peopleWrite(d, p); e != nil {
			return e
		}
	}
	return d.query("COMMIT", nil)
}
