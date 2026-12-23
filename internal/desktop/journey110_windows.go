package desktop

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"photo-rotator/internal/rotation"
	"slices"
	"strings"
	"time"
)

const portable110 = 3
const (
	shareTaste110 uint = 1 << iota
	shareRules110
	shareEvents110
	shareMarks110
	shareGear110
	shareNotes110
	shareAll110 = 1<<iota - 1
)
const (
	like110    uint8 = 1
	skip110    uint8 = 2
	note110    uint8 = 4
	replace110 uint8 = 8
)

type journey110 struct {
	Prints   map[string]print111 `json:",omitempty"`
	Base111  string              `json:",omitempty"`
	DNA111   bool                `json:",omitempty"`
	Scope    uint
	Policy   int
	Gate     scoreGate
	Rotation rotation.Config
	Events   []event105
	Marks    map[string]uint8
	Gear     coachGear
	Lessons  map[string]studyEntry
}

func validHash110(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil && strings.ToLower(s) == s
}
func tastePart110(d archivePayload) archivePayload {
	return archivePayload{Version: portableTaste, Files: d.Files}
}
func validJourney110(d archivePayload) bool {
	j := d.Journey
	if d.Version != portable110 || j == nil || (j.Base111 != "" && (!validHash110(j.Base111) || j.Policy == 2)) || !validPrints111(j.Prints) || j.Scope == 0 || j.Scope&^shareAll110 != 0 || j.Policy < 0 || j.Policy > 2 || len(d.Notes) != 0 {
		return false
	}
	if j.Scope&shareTaste110 != 0 {
		if !validTastePayload(tastePart110(d)) {
			return false
		}
	} else if len(d.Files) > 0 {
		return false
	}
	if (preferences{ScoreGate: j.Gate}).validate() != nil || (j.Rotation != (rotation.Config{}) && !j.Rotation.Valid()) || !j.Gear.valid() || len(j.Events) > 160 {
		return false
	}
	for _, v := range j.Events {
		if !validHash110(v.Digest) || v.Kind < 0 || v.Kind >= len(weights105) || v.When < 1 {
			return false
		}
	}
	for k, v := range j.Marks {
		if !validHash110(k) || v != like110 && v != skip110 {
			return false
		}
	}
	for k, v := range j.Lessons {
		if !validHash110(k) || v.Path != "" || len([]rune(v.Text)) > 6000 || strings.ContainsRune(v.Text, 0) || v.Lesson < 0 || v.Lesson >= len(studyTasks) {
			return false
		}
		for _, date := range append(v.Completed[:], v.Finished) {
			if date != "" {
				if _, e := time.Parse(time.DateOnly, date); e != nil {
					return false
				}
			}
		}
	}
	return true
}

func collectJourney110(scope uint) (archiveEnvelope, int, error) {
	var zero archiveEnvelope
	if !localProtection.Load() || privateMode() || !vaultGalleryAllowed() {
		return zero, 0, errPrivateData
	}
	j := &journey110{Scope: scope}
	d := archivePayload{Version: portable110, Journey: j}
	if scope&shareTaste110 != 0 {
		a, e := collectTaste()
		if e != nil {
			return zero, 0, e
		}
		d.Files = a.Payload.Files
	}
	if scope&shareRules110 != 0 {
		j.Gate = prefs.ScoreGate
		if prefs.Rotation.Valid() {
			j.Rotation = prefs.Rotation
		}
	}
	if scope&shareEvents110 != 0 {
		j.Events = slices.Clone(prefs.Learning105.Recent)
	}
	omitted := 0
	if scope&shareMarks110 != 0 {
		j.Marks = map[string]uint8{}
		for k, v := range prefs.Bind110 {
			if m := v & (like110 | skip110); m != 0 {
				j.Marks[k] = m
			}
		}
		for i, paths := range [][]string{prefs.Favorites, prefs.Excluded} {
			for _, p := range paths {
				r, ok := scoreRow(p)
				if !ok || r.Broken || vaultHidden(p) || sensitivePending(r.Digest) || !validHash110(r.Digest) {
					omitted++
					continue
				}
				j.Marks[r.Digest] = uint8(i + 1)
			}
		}
	}
	if scope&shareGear110 != 0 {
		gear, e := loadCoachGear()
		if e != nil {
			return zero, 0, e
		}
		j.Gear = gear
	}
	if scope&shareNotes110 != 0 {
		if photoStudio != nil {
			if e := photoStudio.flush(); e != nil {
				return zero, 0, e
			}
		}
		b, e := readStudies()
		if e != nil {
			return zero, 0, e
		}
		j.Lessons = map[string]studyEntry{}
		for k, v := range b.Items {
			if !validHash110(k) || sensitivePending(k) || v.Path != "" && (vaultHidden(v.Path) || !privacyLocalPath(v.Path)) {
				omitted++
				continue
			}
			v.Path = ""
			j.Lessons[k] = v
		}
	}
	j.Prints = exportPrints111(d)
	a, e := archiveSeal(d)
	return a, omitted, e
}

// Rebuild the selected payload when staging. Never trust an import file to
// choose the conflict policy or to replace local paths and permissions.
func chooseJourney110(a archiveEnvelope, scope uint, policy int) (archiveEnvelope, error) {
	d := a.Payload
	if d.Version == portableTaste && validTastePayload(d) {
		d.Version = portable110
		d.Journey = &journey110{Scope: shareTaste110}
	}
	if !validJourney110(d) {
		return archiveEnvelope{}, errors.New("请选择随身摄影档案或旧版仅审美备份。")
	}
	j := *d.Journey
	j.Scope &= scope
	j.Policy = policy
	if j.Scope == 0 {
		return archiveEnvelope{}, errors.New("勾选项与备份内容没有交集。")
	}
	if j.Scope&shareTaste110 == 0 {
		d.Files = nil
	}
	if j.Scope&shareRules110 == 0 {
		j.Gate = scoreGate{}
		j.Rotation = rotation.Config{}
	}
	if j.Scope&shareEvents110 == 0 {
		j.Events = nil
	}
	if j.Scope&shareMarks110 == 0 {
		j.Marks = nil
	}
	if j.Scope&shareGear110 == 0 {
		j.Gear = coachGear{}
	}
	if j.Scope&shareNotes110 == 0 {
		j.Lessons = nil
	}
	d.Journey = &j
	j.Prints = selectedPrints111(d)
	return archiveSeal(d)
}
func readBase110(base, name string, v any) error {
	raw, e := privacyReadFile(filepath.Join(base, name))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	return json.Unmarshal(raw, v)
}
func mergeEvents110(a, b []event105) []event105 {
	// Preserve intentional repetitions within a single second without
	// doubling the same events every time a snapshot is imported.
	out := slices.Clone(a)
	counts := map[event105]int{}
	for _, v := range a {
		counts[v]++
	}
	for _, v := range b {
		if counts[v] > 0 {
			counts[v]--
			continue
		}
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(x, y event105) int {
		if x.When > y.When {
			return -1
		}
		if x.When < y.When {
			return 1
		}
		return 0
	})
	return out[:min(160, len(out))]
}

type journeyStats110 struct{ ratings, notes, marks, gear int }

func journeyFiles110(base string, d archivePayload) (map[string]json.RawMessage, journeyStats110, error) {
	var stats journeyStats110
	if !validJourney110(d) {
		return nil, stats, errOfflineBackup
	}
	j := d.Journey
	incoming := j.Policy != 0
	out := map[string]json.RawMessage{}
	var e error
	if j.Scope&shareTaste110 != 0 {
		part := tastePart110(d)
		if j.Policy == 2 {
			out, e = matchingTasteFiles(base, part)
		} else {
			out, stats.ratings, e = mergeDelta111(base, part, incoming, j)
		}
		if e != nil {
			return nil, stats, e
		}
	}
	put := func(name string, v any) error {
		b, err := json.Marshal(v)
		if err != nil || !archiveValid(name, b) {
			return fmt.Errorf("无法写入有效配置 %s", name)
		}
		out[name] = b
		return nil
	}
	if j.Scope&shareGear110 != 0 {
		var g coachGear
		if e = readBase110(base, coachData, &g); e != nil {
			return nil, stats, e
		}
		for _, k := range j.Gear.Kits {
			found := false
			for i, x := range g.Kits {
				if x.Camera == k.Camera && x.Lens == k.Lens {
					if x != k {
						stats.gear++
						if incoming {
							g.Kits[i] = k
						}
					}
					found = true
					break
				}
			}
			if !found {
				g.Kits = append(g.Kits, k)
			}
		}
		if !g.valid() {
			return nil, stats, errors.New("合并后器材超过 100 套或配置无效。")
		}
		if e = put(coachData, g); e != nil {
			return nil, stats, e
		}
	}
	if j.Scope&^(shareTaste110|shareGear110) != 0 || len(j.Prints) > 0 {
		var p preferences
		if e = readBase110(base, "preferences.json", &p); e != nil {
			return nil, stats, e
		}
		if len(j.Prints) > 0 {
			if p.Prints111 == nil {
				p.Prints111 = map[string]print111{}
			}
			maps.Copy(p.Prints111, selectedPrints111(d))
		}
		if j.Scope&shareRules110 != 0 {
			p.ScoreGate = j.Gate
			if j.Rotation.Valid() {
				p.Rotation = j.Rotation
			}
		}
		if j.Scope&shareEvents110 != 0 {
			p.Learning105.Recent = mergeEvents110(p.Learning105.Recent, j.Events)
		}
		if p.Bind110 == nil {
			p.Bind110 = map[string]uint8{}
		}
		if j.Scope&shareMarks110 != 0 {
			for k, v := range j.Marks {
				prior := p.Bind110[k]
				if prior&3 != 0 && prior&3 != v {
					stats.marks++
					if !incoming {
						continue
					}
				}
				p.Bind110[k] = prior&note110 | v
				if incoming {
					p.Bind110[k] |= replace110
				}
			}
		}
		if j.Scope&shareNotes110 != 0 && len(j.Lessons) > 0 {
			var b studyBook
			if e = readBase110(base, photoNotebookFile, &b); e != nil {
				return nil, stats, e
			}
			if b.Items == nil {
				b.Items = map[string]studyEntry{}
			}
			for k, v := range j.Lessons {
				if local, ok := b.Items[k]; ok {
					v.Path = local.Path
					v.Saved = v.Saved || local.Saved
					if local.Text != "" && v.Text != "" && local.Text != v.Text {
						stats.notes++
					}
					if v.Text == "" || local.Text != "" && !incoming {
						v.Text = local.Text
						v.Lesson = local.Lesson
					}
					for i, date := range local.Completed {
						v.Completed[i] = max(v.Completed[i], date)
					}
					v.Finished = max(v.Finished, local.Finished)
				}
				b.Items[k] = v
				if v.Path == "" {
					p.Bind110[k] |= note110
				}
			}
			if e = put(photoNotebookFile, b); e != nil {
				return nil, stats, e
			}
		}
		if e = p.validate(); e != nil {
			return nil, stats, e
		}
		if e = put("preferences.json", p); e != nil {
			return nil, stats, e
		}
	}
	return out, stats, nil
}

func resolveMarks110(p preferences, b *studyBook, refs []galleryRef95) (preferences, bool, bool) {
	p.Bind110 = maps.Clone(p.Bind110)
	fav, skip := map[string]bool{}, map[string]bool{}
	for _, s := range p.Favorites {
		fav[catKey(s)] = true
	}
	for _, s := range p.Excluded {
		skip[catKey(s)] = true
	}
	var changed, notes bool
	for _, r := range refs {
		flags := p.Bind110[r.digest]
		if flags == 0 {
			continue
		}
		key := catKey(r.path)
		switch flags & 3 {
		case like110:
			if !skip[key] || flags&replace110 != 0 {
				fav[key] = true
				delete(skip, key)
			}
		case skip110:
			if !strings.EqualFold(p.SafeImage, r.path) && (!fav[key] || flags&replace110 != 0) {
				skip[key] = true
				delete(fav, key)
			}
		}
		if flags&note110 != 0 {
			if b == nil {
				p.Bind110[r.digest] = note110
				changed = changed || flags != note110
				continue
			}
			if v, ok := b.Items[r.digest]; ok && v.Path == "" {
				v.Path = r.path
				b.Items[r.digest] = v
				notes = true
			}
		}
		delete(p.Bind110, r.digest)
		changed = true
	}
	if !changed {
		return p, false, notes
	}
	rebuild := func(old []string, set map[string]bool) []string {
		var out []string
		for _, s := range old {
			key := catKey(s)
			if set[key] {
				out = append(out, s)
				delete(set, key)
			}
		}
		for _, r := range refs {
			key := catKey(r.path)
			if set[key] {
				out = append(out, r.path)
				delete(set, key)
			}
		}
		return out
	}
	p.Favorites = rebuild(p.Favorites, fav)
	p.Excluded = rebuild(p.Excluded, skip)
	return p, true, notes
}

func attachJourney110() {
	if len(prefs.Bind110) == 0 || privateMode() || !localProtection.Load() || !vaultGalleryAllowed() {
		return
	}
	c := catalogLive.Load()
	if c == nil {
		return
	}
	c.mu.RLock()
	var refs []galleryRef95
	needsBook := false
	for _, k := range c.paths {
		r := c.rows[k]
		if r == nil || r.Broken || prefs.Bind110[r.Digest] == 0 || vaultHidden(r.Path) || sensitivePending(r.Digest) || !pathUnder(r.Path, current.Directories) {
			continue
		}
		refs = append(refs, galleryRef95{r.Path, r.Digest})
		needsBook = needsBook || prefs.Bind110[r.Digest]&note110 != 0
	}
	c.mu.RUnlock()
	if len(refs) == 0 {
		return
	}
	var b *studyBook
	if needsBook && photoStudio == nil {
		if book, e := readStudies(); e == nil {
			b = &book
		}
	}
	next, changed, notes := resolveMarks110(prefs, b, refs)
	if notes {
		if e := b.save(); e != nil {
			return
		}
	}
	if !changed {
		return
	}
	if e := saveLibraryChange(next); e != nil {
		loadWarning = e.Error()
	}
}
