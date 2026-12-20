package desktop

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

type playRef struct {
	Path   string
	Broken bool
}

// Ordinary queue reconciliation does not need a copy of every tag,
// recommendation, display string and EXIF field in a 20,000-photo catalog.
func catalogPlayRefs(withAlbum bool) []playRef {
	if withAlbum {
		items := catalogItems()
		albumPrepare(items)
		refs := make([]playRef, 0, len(items))
		for i := range items {
			refs = append(refs, playRef{items[i].Path, items[i].Broken})
		}
		return refs
	}
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	refs := make([]playRef, 0, len(c.paths))
	for _, key := range c.paths {
		r := c.rows[key]
		if r != nil && !vaultHidden(r.Path) {
			refs = append(refs, playRef{r.Path, r.Broken})
		}
	}
	return refs
}
func vaultPurgeCatalog(paths []string) error {
	portraitInvalidate()
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	c.generation.Add(1)
	if e := c.db.query("BEGIN IMMEDIATE", nil); e != nil {
		return e
	}
	removed := map[string]bool{}
	thumbs := map[string]bool{}
	for _, path := range paths {
		key := catKey(path)
		if !vaultHidden(path) {
			continue
		}
		if r := c.rows[key]; r != nil && len(r.Digest) == 64 && strings.Trim(r.Digest, "0123456789abcdef") == "" {
			thumbs[r.Digest] = true
		}
		removed[key] = true
		if e := c.db.query("DELETE FROM photos WHERE path=?", nil, key); e != nil {
			_ = c.db.query("ROLLBACK", nil)
			return e
		}
	}
	if e := c.db.query("COMMIT", nil); e != nil {
		_ = c.db.query("ROLLBACK", nil)
		return e
	}
	for k := range removed {
		delete(c.rows, k)
		delete(c.favorites, k)
	}
	c.paths = slices.DeleteFunc(c.paths, func(k string) bool { return removed[k] })
	for _, r := range c.rows {
		delete(thumbs, r.Digest)
	}
	if safeFolder(c.thumbs) == nil {
		for digest := range thumbs {
			_ = os.Remove(filepath.Join(c.thumbs, digest+".jpg"))
		}
	}
	c.rebuild(false)
	c.revision.Add(1)
	return nil
}
func manualNavigate(back bool) error {
	if wall == nil || privateMode() {
		return nil
	}
	previous := slices.Clone(wall.shown)
	manualAdvance = !back
	defer func() { manualAdvance = false }()
	if err := navigate(back); err != nil {
		return err
	}
	if back && wall != nil {
		for _, path := range wall.shown {
			if !slices.Contains(previous, path) {
				_ = aiPrefer(path, 4)
			}
		}
	}
	return nil
}

var manualAdvance bool
