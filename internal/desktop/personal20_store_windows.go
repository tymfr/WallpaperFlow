package desktop

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Files are the already hashed, vetted LAN snapshot. The wire schema only
// references their digests. Missing catalog rows must not become deletions.
type pSnapshot20 struct {
	mask     uint64
	files    map[string]string
	values   map[string]string
	blocked  map[string]bool
	indexed  map[string]bool
	nativeAI map[string]bool
	known    map[string]string
	albums   albumBook
	studies  studyBook
}

func (s *pSnapshot20) accept(k string) bool {
	if !pAllowed20(s.mask, k) || s.blocked[k] {
		return false
	}
	id := k[1:65]
	if k == pLookKey20 || k == pRuleKey20 || k == pWeightKey20 {
		return true
	}
	if s.files[id] == "" {
		return false
	}
	switch pKind20(k) {
	case pAI20, pTags20:
		return s.indexed[id]
	case pPeople20:
		return s.known[k] != ""
	case pFeedback20:
		return !feedbackInvalidSample(id) && (len(k) == 65 || len(k) == 131 && s.files[k[67:]] != "" && !feedbackInvalidSample(k[67:]))
	}
	return true
}
func (s *pSnapshot20) put(kind int, id, extra, v string) {
	if s.mask&(1<<kind) == 0 || s.files[id] == "" && kind != pRule20 {
		return
	}
	k := pKey20(kind, id, extra)
	if !pValid20(k, v) {
		s.blocked[k] = true
		return
	}
	s.values[k] = v
}
func pRead20(mask uint64, files map[string]string) *pSnapshot20 {
	s := &pSnapshot20{mask: mask, files: make(map[string]string, len(files)), indexed: map[string]bool{}, values: map[string]string{}, blocked: map[string]bool{}}
	paths := make(map[string]string, len(files))
	for id, path := range files {
		if validHash110(id) && filepath.IsAbs(path) && !vaultHidden(path) && !sensitivePending(id) {
			paths[catKey(path)] = id
			s.files[id] = path
		}
	}
	if mask&(1<<pLook20) != 0 {
		if look := lookSettings20(appearance); !look.valid() {
			s.blocked[pLookKey20] = true
		} else if look != (pLookSettings20{}) {
			s.values[pLookKey20] = pValue20(look)
		}
	}
	if mask&(1<<pRule20) != 0 && prefs.ScoreGate != (scoreGate{}) {
		s.put(pRule20, pRuleKey20[1:], "", pValue20(prefs.ScoreGate))
	}
	if mask&(1<<pFavorite20) != 0 {
		for _, p := range prefs.Excluded {
			if id := paths[catKey(p)]; id != "" {
				s.blocked[pKey20(pFavorite20, id, "")] = true
			}
		}
		for _, p := range prefs.Favorites {
			if id := paths[catKey(p)]; id != "" {
				s.put(pFavorite20, id, "", "1")
			}
		}
	}
	if mask&(1<<pRating20|1<<pFeedback20) != 0 {
		f := tasteCurrent()
		if activeTaste.Load() == nil {
			if e := readJSON("taste.json", &f); e != nil || len(f.Ratings)+len(f.Feedback) != 0 {
				s.mask &^= 1<<pRating20 | 1<<pFeedback20
			}
		}
		for _, r := range f.Ratings {
			s.put(pRating20, r.Digest, "", strconv.Itoa(r.Score))
		}
		if mask&(1<<pFeedback20) != 0 {
			if f.Six != nil && f.Six.Configured && taste6WeightsValid(f.Six.Weights) {
				s.values[pWeightKey20] = pValue20(f.Six.Weights)
			}
			for kind, pairs := range map[byte][]tasteAnswer{'a': f.Answers, 'p': f.Portraits, 'd': f.Daily} {
				for _, a := range pairs {
					k, v := pPair20(a, kind)
					if pValid20(k, v) && s.accept(k) {
						s.values[k] = v
					}
				}
			}
		}
		for _, v := range f.Feedback {
			if !feedbackInvalidSample(v.Digest) {
				s.put(pFeedback20, v.Digest, "", pValue20(pVote20{v.Level, v.Portrait, v.Aspect}))
			}
		}
	}
	if mask&(1<<pAlbum20) != 0 {
		var err error
		if s.albums, err = loadAlbums(); err != nil {
			s.mask &^= 1 << pAlbum20
		}
		for _, a := range s.albums.Albums {
			if a.Query == "" {
				for _, p := range a.Paths {
					if id := paths[catKey(p)]; id != "" {
						s.put(pAlbum20, id, a.Name, "1")
					}
				}
			}
		}
	}
	if mask&(1<<pStudy20) != 0 {
		var err error
		if photoStudio != nil {
			s.mask &^= 1 << pStudy20
		} else if s.studies, err = readStudies(); err != nil {
			s.mask &^= 1 << pStudy20
		}
		for id, e := range s.studies.Items {
			if e.Path != "" && !strings.EqualFold(e.Path, s.files[id]) {
				s.blocked[pKey20(pStudy20, id, "")] = true
				continue
			}
			e.Path = ""
			s.put(pStudy20, id, "", pValue20(e))
		}
	}
	if c := catalogLive.Load(); c != nil && mask&(1<<pTags20|1<<pAI20) != 0 {
		s.nativeAI = map[string]bool{}
		c.mu.RLock()
		for p, id := range paths {
			r := c.rows[p]
			if r == nil || r.Digest != id || r.Broken {
				continue
			}
			s.indexed[id] = true
			if len(r.Tags) > 0 {
				s.put(pTags20, id, "", pValue20(r.Tags))
			}
			if mask&(1<<pAI20) != 0 {
				if m := r.AI; m != nil && m.Version == aiVersion {
					s.nativeAI[id] = true
					s.put(pAI20, id, "", pValue20(pMarks20{m.Aesthetic, m.Technical, m.Fit, m.Composition, m.Color, m.Clean}))
				} else if r.SharedAI20 != nil {
					s.put(pAI20, id, "", pValue20(*r.SharedAI20))
				}
			}
		}
		c.mu.RUnlock()
	}
	if mask&(1<<pPeople20) != 0 {
		s.readPeople()
	}
	return s
}

func (s *pSnapshot20) apply(changes map[string]pCell20) []string {
	if len(changes) == 0 {
		return nil
	}
	var by [pKinds20][]string
	for k := range changes {
		if s.accept(k) {
			by[pKind20(k)] = append(by[pKind20(k)], k)
		}
	}
	var applied []string
	if len(by[pLook20]) == 1 {
		var look pLookSettings20
		data := changes[pLookKey20].V
		if (data == "" || pParse20(data, &look)) && look.valid() {
			a := appearance
			a.Theme, a.Preset, a.FixedColor = look.Theme, look.Preset, look.FixedColor
			a.NoTint, a.NoGlow, a.NoBackdrop = look.NoTint, look.NoGlow, look.NoBackdrop
			if saveHome(a) == nil {
				applied = append(applied, pLookKey20)
			}
		}
	}
	if keys := append(by[pTags20], by[pAI20]...); len(keys) > 0 && s.writeRows(keys, changes) {
		applied = append(applied, keys...)
	}
	if keys := append(by[pRating20], by[pFeedback20]...); len(keys) > 0 {
		applied = append(applied, s.writeTaste(keys, changes)...)
	}
	if keys := append(by[pFavorite20], by[pRule20]...); len(keys) > 0 {
		next := prefs
		members := map[string]bool{}
		for _, path := range next.Favorites {
			members[catKey(path)] = true
		}
		for _, k := range keys {
			if k == pRuleKey20 {
				next.ScoreGate = scoreGate{}
				if changes[k].V != "" {
					pParse20(changes[k].V, &next.ScoreGate)
				}
			} else {
				members[catKey(s.files[k[1:65]])] = changes[k].V != ""
			}
		}
		next.Favorites = nil
		for _, p := range prefs.Favorites {
			if members[catKey(p)] {
				next.Favorites = append(next.Favorites, p)
				delete(members, catKey(p))
			}
		}
		for _, k := range by[pFavorite20] {
			if p := s.files[k[1:65]]; members[catKey(p)] {
				next.Favorites = append(next.Favorites, p)
			}
		}
		if next.validate() == nil && saveLibraryChange(next) == nil {
			applied = append(applied, keys...)
		}
	}
	if keys := by[pStudy20]; len(keys) > 0 && photoStudio == nil {
		for _, k := range keys {
			id := k[1:65]
			if changes[k].V == "" {
				delete(s.studies.Items, id)
			} else {
				var item studyEntry
				pParse20(changes[k].V, &item)
				item.Path = s.files[id]
				s.studies.Items[id] = item
			}
		}
		if s.studies.save() == nil {
			applied = append(applied, keys...)
		}
	}
	if keys := by[pAlbum20]; len(keys) > 0 && albumsUI.window == 0 {
		applied = append(applied, s.writeAlbums(keys, changes)...)
	}
	if keys := by[pPeople20]; len(keys) > 0 && s.writePeople(keys, changes) {
		applied = append(applied, keys...)
	}
	if len(applied) > 0 && services {
		if slices.ContainsFunc(applied, func(k string) bool { return pKind20(k) == pRating20 || pKind20(k) == pFeedback20 }) {
			taste5Refresh()
			taste5ResetViewer()
		}
		refreshScoreQueues()
		refreshPanel()
	}
	return applied
}
func (s *pSnapshot20) writeAlbums(keys []string, changes map[string]pCell20) []string {
	b := s.albums
	byName := map[string]int{}
	for i, a := range b.Albums {
		byName[strings.ToLower(a.Name)] = i
	}
	grouped := map[int]map[string]bool{}
	var applied []string
	for _, k := range keys {
		name := k[65:]
		i, ok := byName[strings.ToLower(name)]
		if !ok {
			if changes[k].V == "" {
				applied = append(applied, k)
				continue
			}
			if len(b.Albums) >= 1024 {
				continue
			}
			i = len(b.Albums)
			b.Albums = append(b.Albums, album{Name: name})
			byName[strings.ToLower(name)] = i
		}
		if b.Albums[i].Query != "" || b.Albums[i].Name != name {
			continue
		}
		if grouped[i] == nil {
			grouped[i] = map[string]bool{}
		}
		grouped[i][s.files[k[1:65]]] = changes[k].V != ""
		applied = append(applied, k)
	}
	for i, mods := range grouped {
		a := &b.Albums[i]
		var img []string
		for _, p := range a.Paths {
			if on, ok := mods[p]; !ok || on {
				img = append(img, p)
			}
			delete(mods, p)
		}
		for _, p := range slices.Sorted(maps.Keys(mods)) {
			if mods[p] {
				img = append(img, p)
			}
		}
		a.Paths = img
	}
	if len(applied) > 0 && atomicJSON(dataPath("albums.json"), b) == nil {
		if b.Playing != "" {
			setPlaybackAlbum(b.playingAlbum())
		}
		return applied
	}
	return nil
}

func (s *pSnapshot20) writeTaste(keys []string, changes map[string]pCell20) []string {
	if catViewer.window != 0 && catViewer.rating.changed() {
		return nil
	}
	f := tasteCurrent()
	var votes []tasteVote
	var ratings []photoRating
	for _, r := range f.Ratings {
		if _, ok := changes[pKey20(pRating20, r.Digest, "")]; !ok {
			ratings = append(ratings, r)
		}
	}
	for _, v := range f.Feedback {
		if _, ok := changes[pKey20(pFeedback20, v.Digest, "")]; !ok {
			votes = append(votes, v)
		}
	}
	var applied []string
	slices.Sort(keys)
	for _, k := range keys {
		id, v := k[1:65], changes[k].V
		if k == pWeightKey20 {
			p := taste6Options(f)
			p.Configured = v != ""
			p.Weights = taste6Defaults
			if v != "" {
				pParse20(v, &p.Weights)
			}
			f.Six = &p
		} else if len(k) > 65 && pKind20(k) == pFeedback20 {
			kind := k[65]
			target, limit := &f.Answers, tasteRounds
			if kind == 'p' {
				target = &f.Portraits
			} else if kind == 'd' {
				target = &f.Daily
				limit = 40
			}
			pairs := slices.DeleteFunc(slices.Clone(*target), func(a tasteAnswer) bool { key, _ := pPair20(a, kind); return key == k })
			if v != "" {
				if len(pairs) >= limit {
					continue
				}
				pairs = append(pairs, tasteAnswer{Left: id, Right: k[67:], Choice: int(v[0] - '0'), Focus: int(k[66] - '0')})
			}
			*target = pairs
		} else if v != "" && pKind20(k) == pRating20 {
			score, _ := strconv.Atoi(v)
			r, had := personalRating(id)
			if !had {
				r = photoRating{Digest: id}
				if row, found := scoreRow(s.files[id]); found && row.Digest == id {
					r.Portrait = portraitTag(row.AutoTags)
					if ai := originalAI(&row); ai >= 0 {
						r.AI = true
						r.Original = ai
					}
				}
			}
			r.Score = score
			ratings = append(ratings, r)
		} else if v != "" {
			if len(votes) >= 96 {
				continue
			}
			var value pVote20
			pParse20(v, &value)
			vote := tasteVote{Digest: id, Level: value.Level, Portrait: value.Portrait, Aspect: value.Aspect}
			if value.Aspect != 0 {
				if row, ok := scoreRow(s.files[id]); ok && row.Digest == id {
					vote.Features = slices.Clone(row.AutoTags)
				}
			}
			votes = append(votes, vote)
		}
		applied = append(applied, k)
	}
	if len(applied) == 0 {
		return nil
	}
	f.Ratings = ratings
	f.Feedback = votes
	if tasteStoreProfile(f, false) != nil {
		return nil
	}
	return applied
}

func (s *pSnapshot20) writeRows(keys []string, changes map[string]pCell20) bool {
	c := catalogLive.Load()
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil || c.db.query("BEGIN IMMEDIATE", nil) != nil {
		return false
	}
	defer c.db.query("ROLLBACK", nil)
	items := map[*catalogRow]*catalogRow{}
	tags := false
	for _, k := range keys {
		id := k[1:65]
		row := c.rows[catKey(s.files[id])]
		if row == nil || row.Digest != id || row.Broken {
			return false
		}
		next := items[row]
		if next == nil {
			r := *row
			next = &r
			items[row] = next
		}
		if pKind20(k) == pTags20 {
			tags = true
			next.Tags = nil
			if changes[k].V != "" {
				pParse20(changes[k].V, &next.Tags)
			}
		} else {
			if row.AI != nil && row.AI.Version == aiVersion {
				return false
			}
			next.SharedAI20 = nil
			if changes[k].V != "" {
				next.SharedAI20 = &pMarks20{}
				pParse20(changes[k].V, next.SharedAI20)
			}
		}
	}
	for _, r := range items {
		if c.db.save(r) != nil {
			return false
		}
	}
	if c.db.query("COMMIT", nil) != nil {
		return false
	}
	for old, r := range items {
		*old = *r
	}
	if tags {
		c.rebuild(false)
	} else {
		c.revision.Add(1)
	}
	return true
}
func (p *pMarks20) asAI() *aiMarks {
	if p == nil {
		return nil
	}
	return &aiMarks{Aesthetic: p[0], Technical: p[1], Fit: p[2], Composition: p[3], Color: p[4], Clean: p[5], Version: aiVersion}
}

// Keep the slow encrypted scan off the UI thread. The cache contains only
// manual decisions and membership keys. The wire format has no face vectors.
type pFaceSlot20 struct{ path, key string }
type pFaceSet20 struct {
	base   string
	mode   int
	epoch  uint64
	at     time.Time
	keys   map[string]pFaceSlot20
	manual map[string]pPerson20
}

var pEpoch20 atomic.Uint64
var pCache20 *pFaceSet20
var pPending20 chan *pFaceSet20

func pPeopleScan20(base string, mode int, epoch uint64) *pFaceSet20 {
	db, e := peopleDB(base)
	if e != nil {
		return nil
	}
	defer db.close()
	out := &pFaceSet20{base, mode, epoch, time.Now(), map[string]pFaceSlot20{}, map[string]pPerson20{}}
	good := true
	e = db.query("SELECT item FROM photos", func(payload string) {
		if epoch != pEpoch20.Load() {
			good = false
			return
		}
		var p personPhoto
		if json.Unmarshal([]byte(payload), &p) != nil {
			good = false
			return
		}
		if !validHash110(p.Digest) {
			return
		}
		manual := p.Manual
		p.Manual = nil
		for _, m := range p.entries(mode == 2) {
			// Include the exact slot and region in an opaque reference. Never
			// apply "face zero" if model revisions changed detection order.
			slot := fmt.Sprintf("%x", sha256.Sum256([]byte(p.Digest+pValue20(m.Area)+m.Key)))
			k := pKey20(pPeople20, p.Digest, slot)
			out.keys[k] = pFaceSlot20{p.Path, m.Key}
			if name, ok := manual[m.Key]; ok {
				out.manual[k] = pPerson20{name, p.Reference[m.Key]}
			}
		}
	})
	if e != nil || !good {
		return nil
	}
	return out
}
func (s *pSnapshot20) readPeople() {
	if !peopleAccess95() {
		return
	}
	if pPending20 != nil {
		select {
		case pCache20 = <-pPending20:
			pPending20 = nil
		default:
		}
	}
	base, mode, epoch := people.base, people.mode, pEpoch20.Load()
	if pCache20 == nil || pCache20.base != base || pCache20.mode != mode || pCache20.epoch != epoch || time.Since(pCache20.at) > 3*time.Minute {
		if pPending20 == nil && people.result == nil {
			ch := make(chan *pFaceSet20, 1)
			pPending20 = ch
			go func() { ch <- pPeopleScan20(base, mode, epoch) }()
		}
		return
	}
	s.known = map[string]string{}
	for k, slot := range pCache20.keys {
		if s.files[k[1:65]] == slot.path {
			s.known[k] = slot.key
			if person, ok := pCache20.manual[k]; ok {
				s.put(pPeople20, k[1:65], k[65:], pValue20(person))
			}
		}
	}
}
func (s *pSnapshot20) writePeople(keys []string, changes map[string]pCell20) bool {
	if !peopleAccess95() || people.result != nil || peopleView != nil {
		return false
	}
	edits := make([]personEdit, 0, len(keys))
	for _, k := range keys {
		var prior, next pPerson20
		if v := s.values[k]; v != "" {
			pParse20(v, &prior)
		}
		if v := changes[k].V; v != "" {
			pParse20(v, &next)
		}
		id := k[1:65]
		edits = append(edits, personEdit{
			member: personMember{Path: s.files[id], Digest: id, Key: s.known[k]},
			name:   next.Name, preference: next.Ref, forget: changes[k].V == "",
			check: true, expected: prior.Name, expectedPreference: prior.Ref, expectedMissing: s.values[k] == "",
		})
	}
	if _, e := applyPersonEdits(people.base, edits); e != nil {
		return false
	}
	publishPeople95(nil)
	if services {
		peopleRun(false, false)
	}
	return true
}

// Imported scores never masquerade as a completed local model inference.
func withSharedScores20(r *catalogRow) *catalogRow {
	if r == nil || r.SharedAI20 == nil || r.AI != nil && r.AI.Version == aiVersion {
		return r
	}
	tmp := *r
	tmp.AI = tmp.SharedAI20.asAI()
	return &tmp
}
