package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"photo-rotator/internal/intent"
	"slices"
	"strings"
	"sync/atomic"
	"time"
)

type intelligenceState struct {
	model  intent.Model
	scores map[string]intent.Scores
}

var adaptive atomic.Pointer[intelligenceState]

const adaptiveFile = "intelligence.json"

func validIntelligence(b []byte) bool {
	var v intent.Model
	return strings.HasPrefix(strings.TrimSpace(string(b)), "{") && json.Unmarshal(b, &v) == nil && v.Valid()
}
func newAdaptive(v intent.Model) *intelligenceState {
	s := &intelligenceState{v, map[string]intent.Scores{}}
	for _, e := range v.Events {
		if _, ok := s.scores[e.Profile]; !ok {
			s.scores[e.Profile] = v.Recommendations(e.Profile)
		}
	}
	return s
}
func loadAdaptive() {
	var v intent.Model
	if err := readJSON(adaptiveFile, &v); err != nil || !v.Valid() {
		v = intent.Model{Paused: true}
	}
	adaptive.Store(newAdaptive(v))
}
func adaptiveModel() intent.Model {
	if s := adaptive.Load(); s != nil {
		return s.model
	}
	return intent.Model{}
}
func adaptiveSave(m intent.Model) error {
	if !m.Valid() {
		return errPrivateData
	}
	if err := atomicJSON(dataPath(adaptiveFile), m); err != nil {
		return err
	}
	adaptive.Store(newAdaptive(m))
	return nil
}
func adaptiveExport(a archiveEnvelope) (archiveEnvelope, error) {
	m := adaptiveModel()
	if len(m.Events) == 0 {
		return a, nil
	}
	m.Paused = false
	raw, e := json.Marshal(m)
	if e != nil {
		return archiveEnvelope{}, e
	}
	a.Payload.Files[adaptiveFile] = raw
	return archiveSeal(a.Payload)
}
func adaptiveImport(base string, d archivePayload) (json.RawMessage, error) {
	var v, local intent.Model
	if b := d.Files[adaptiveFile]; b != nil {
		if !validIntelligence(b) || json.Unmarshal(b, &v) != nil {
			return nil, errOfflineBackup
		}
	}
	b, e := privacyReadFile(filepath.Join(base, adaptiveFile))
	if e == nil {
		if json.Unmarshal(b, &local) != nil {
			return nil, errOfflineBackup
		}
	} else if !os.IsNotExist(e) {
		return nil, e
	}
	v.Paused = local.Paused
	return json.Marshal(v)
}
func intentImage(i CatalogItem) intent.Image {
	return intent.Image{Overrides: i.FacetEdits, Tags: i.Tags, Auto: i.AutoTags, Category: i.Category, Predicted: i.Predicted, Dominant: i.Dominant, W: i.Width, H: i.Height, Brightness: i.Brightness, Added: i.Added, Plays: i.Plays}
}
func adaptiveRecord(r *catalogRow, kind int) {
	s := adaptive.Load()
	if s == nil || s.model.Paused || !adaptiveUsable(r) {
		return
	}
	m := s.model.Record(tasteCurrent().ProfileKey, kind, intentImage(r.CatalogItem))
	if e := adaptiveSave(m); e != nil {
		loadWarning = tr("无法保存审美学习记录。")
	}
}
func adaptiveUsable(r *catalogRow) bool {
	return !privateMode() && vaultGalleryAllowed() && r != nil && !r.Broken && r.Digest != "" && !sensitivePending(r.Digest) && !feedbackInvalidSample(r.Digest) && !vaultHidden(r.Path)
}
func adaptiveRetrain() error {
	c := catalogLive.Load()
	if c == nil {
		return errors.New(tr("图库未启动"))
	}
	m := adaptiveModel()
	key := tasteCurrent().ProfileKey
	m = m.Remove(key, true)
	paused := m.Paused
	m.Paused = false
	favorites := map[string]bool{}
	for _, p := range prefs.Favorites {
		favorites[catKey(p)] = true
	}
	seen := map[string]bool{}
	c.mu.RLock()
	for _, k := range c.paths {
		r := c.rows[k]
		if r == nil || seen[r.Digest] {
			continue
		}
		kind := -1
		if favorites[k] {
			kind = intent.Favorite
		}
		if score, ok := personalRating(r.Digest); ok {
			if score.Score >= 95 {
				kind = intent.HighRating
			} else if score.Score < 60 {
				kind = intent.Negative
			}
		}
		if kind < 0 || !adaptiveUsable(r) {
			continue
		}
		seen[r.Digest] = true
		m = m.Record(key, kind, intentImage(r.CatalogItem))
		if len(seen) >= intent.MaxSamples {
			break
		}
	}
	c.mu.RUnlock()
	if len(seen) == 0 {
		return errors.New(tr("先添加收藏或为作品评分。"))
	}
	m.Paused = paused
	return adaptiveSave(m)
}
func adaptivePrefer(path string, change int) bool {
	if adaptive.Load() == nil {
		return false
	}
	if change == 10 {
		// The existing explicit favorite also trains the long-term model.
		recordViewerSignal(path, intent.Saved)
		return false
	}
	weak := change == 2
	if !weak && change != 8 {
		return false
	}
	if c := catalogLive.Load(); c != nil {
		kind := intent.Wallpaper
		if weak {
			kind = intent.View
		}
		c.mu.RLock()
		r := c.rows[catKey(path)]
		if r != nil {
			it := *r
			it.Tags = slices.Clone(r.Tags)
			it.AutoTags = slices.Clone(r.AutoTags)
			c.mu.RUnlock()
			adaptiveRecord(&it, kind)
		} else {
			c.mu.RUnlock()
		}
	}
	return true
}
func adaptiveDwell(r *catalogRow, manual bool, elapsed time.Duration) bool {
	if adaptive.Load() == nil {
		return false
	}
	if kind, ok := intent.Behavior(elapsed, manual); ok {
		adaptiveRecord(r, kind)
	}
	return true
}
func adaptiveReset() error {
	if adaptive.Load() == nil {
		return nil
	}
	return adaptiveSave(intent.Model{Paused: adaptiveModel().Paused})
}
func adaptiveTransfer() error {
	if e := openPrivacyCenter(); e != nil {
		return e
	}
	u := privacyView
	if u == nil {
		return nil
	}
	if e := u.action(pvTransfer); e != nil {
		return e
	}
	setTick(u.controls[pvOnlyTaste], true)
	u.refresh()
	return nil
}
func intentFacet(id string, it CatalogItem, now time.Time) bool {
	if it.Broken || it.Path == "" || vaultHidden(it.Path) || !vaultGalleryAllowed() {
		return false
	}
	if answer, ok := it.FacetEdits[id]; ok {
		return answer
	}
	switch id {
	case "liked":
		if pathIndex(prefs.Favorites, it.Path) >= 0 {
			return true
		}
		r, ok := ratingSource(it.Path)
		if !ok {
			return false
		}
		s, ok := personalRating(r.Digest)
		return ok && s.Score >= 90
	case "clean", "unique":
		return albumFacet("@"+id, it, now)
	case "portrait":
		if albumFacet("@portrait", it, now) {
			return true
		}
	}
	f, ok := intent.Lookup[id]
	return ok && intentImage(it).Has(f)
}
func intelligenceMonth(v int, it CatalogItem, now time.Time) bool {
	return v > 0 && v <= 3650 && it.Added > 0 && it.Added >= intent.Since(now, v).Unix() && it.Added <= now.Unix()
}
