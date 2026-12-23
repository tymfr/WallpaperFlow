package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const idMatch111 = 28312

func validPrints111(m map[string]print111) bool {
	for key, p := range m {
		if !validHash110(key) || !p.valid() {
			return false
		}
	}
	return true
}

// Limit descriptors to the selected records, including when the receiver
// deselects an entire category from an otherwise valid archive.
func printKeys111(d archivePayload) map[string]bool {
	j := d.Journey
	keys := map[string]bool{}
	if j.Scope&shareTaste110 != 0 {
		var f tasteFile
		if json.Unmarshal(d.Files["taste.json"], &f) == nil {
			add := func(t tasteFile) {
				for _, r := range t.Ratings {
					keys[r.Digest] = true
				}
			}
			add(f)
			for _, p := range f.Profiles {
				add(p)
			}
		}
	}
	if j.Scope&shareMarks110 != 0 {
		for k := range j.Marks {
			keys[k] = true
		}
	}
	if j.Scope&shareNotes110 != 0 {
		for k := range j.Lessons {
			keys[k] = true
		}
	}
	return keys
}
func selectedPrints111(d archivePayload) map[string]print111 {
	if len(d.Journey.Prints) == 0 {
		return nil
	}
	out := map[string]print111{}
	for k := range printKeys111(d) {
		if p, ok := d.Journey.Prints[k]; ok {
			out[k] = p
		}
	}
	return out
}
func usableMatch111(r *catalogRow) bool {
	return r != nil && !r.Broken && validHash110(r.Digest) && !vaultHidden(r.Path) && !sensitivePending(r.Digest) && pathUnder(r.Path, current.Directories)
}
func exportPrints111(d archivePayload) map[string]print111 {
	keys := printKeys111(d)
	if len(keys) == 0 {
		return nil
	}
	out := map[string]print111{}
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
		for _, key := range c.paths {
			r := c.rows[key]
			if r == nil || !keys[r.Digest] || !usableMatch111(r) {
				continue
			}
			if p := makePrint111(r); p.valid() {
				out[r.Digest] = p
			}
		}
	}
	return out
}

type matchEntry111 struct {
	key       string
	rating    int // -1 means this profile has no explicit score.
	flags     uint8
	original  print111
	dest      string
	confirmed bool
	near      []similar111
}

const (
	exact111 = iota
	near111
	missing111
)

func (e matchEntry111) group() int {
	if e.dest != "" {
		return exact111
	}
	if len(e.near) > 0 {
		return near111
	}
	return missing111
}
func (e matchEntry111) summary() string {
	var s []string
	if e.rating >= 0 {
		s = append(s, fmt.Sprintf("评分 %d", e.rating))
	}
	if e.flags&like110 != 0 {
		s = append(s, "收藏")
	}
	if e.flags&skip110 != 0 {
		s = append(s, "排除")
	}
	if e.flags&note110 != 0 {
		s = append(s, "笔记")
	}
	return strings.Join(s, " · ")
}

type matchSet111 struct {
	paths    map[string]string
	photos   map[string]print111
	entries  map[string]matchEntry111
	links    map[string]string
	rejected map[string]bool
	groups   [3][]matchEntry111
}

func collectMatch111() (*matchSet111, error) {
	if privateMode() || !localProtection.Load() || !vaultGalleryAllowed() {
		return nil, errPrivateData
	}
	b, err := readStudies()
	if err != nil {
		return nil, err
	}
	s := &matchSet111{paths: map[string]string{}, photos: map[string]print111{}, entries: map[string]matchEntry111{}, links: maps.Clone(prefs.Links111), rejected: maps.Clone(prefs.Rejected111)}
	add := func(d string, rating int, flags uint8) {
		if !validHash110(d) || sensitivePending(d) {
			return
		}
		e, ok := s.entries[d]
		if !ok {
			e = matchEntry111{key: d, rating: -1, original: prefs.Prints111[d]}
		}
		if rating >= 0 {
			e.rating = rating
		}
		e.flags |= flags & (like110 | skip110 | note110)
		s.entries[d] = e
	}
	for _, r := range tasteCurrent().Ratings {
		add(r.Digest, r.Score, 0)
	}
	for d, flags := range prefs.Bind110 {
		add(d, -1, flags)
	}
	for d, v := range b.Items {
		if v.Path == "" || !vaultHidden(v.Path) {
			add(d, -1, note110)
		}
	}
	marks := map[string]uint8{}
	for _, p := range prefs.Favorites {
		marks[catKey(p)] = like110
	}
	for _, p := range prefs.Excluded {
		marks[catKey(p)] = skip110
	}
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
		for _, k := range c.paths {
			r := c.rows[k]
			if !usableMatch111(r) {
				continue
			}
			if _, seen := s.paths[r.Digest]; !seen {
				s.paths[r.Digest] = r.Path
				s.photos[r.Digest] = makePrint111(r)
			}
			if f := marks[k]; f != 0 {
				add(r.Digest, -1, f)
			}
		}
	}
	return s, nil
}

// A match set is a detached snapshot. Indexing must not touch the catalog
// or UI once it has left the main thread.
func (s *matchSet111) build(ctx context.Context) bool {
	var index *visual111
	for _, e := range s.entries {
		if ctx.Err() != nil {
			return false
		}
		if _, ok := s.paths[e.key]; ok {
			e.dest = e.key
			e.original = s.photos[e.key]
		} else if d := s.links[e.key]; s.paths[d] != "" {
			e.dest = d
			e.confirmed = true
		} else if e.original.useful() {
			if index == nil {
				index = newVisual111(s.photos)
			}
			for _, x := range index.candidates(e.key, e.original, 12) {
				if !s.rejected[e.key+x.Digest] {
					e.near = append(e.near, x)
				}
				if len(e.near) == 5 {
					break
				}
			}
		}
		g := e.group()
		s.groups[g] = append(s.groups[g], e)
	}
	for _, group := range s.groups {
		slices.SortFunc(group, func(a, b matchEntry111) int {
			if a.confirmed != b.confirmed {
				if a.confirmed {
					return -1
				}
				return 1
			}
			if a.rating != b.rating {
				return b.rating - a.rating
			}
			return strings.Compare(a.key, b.key)
		})
	}
	return true
}
func (s *matchSet111) name(e matchEntry111) string {
	if e.dest != "" {
		prefix := "精确"
		if e.confirmed {
			prefix = "已确认"
		}
		return prefix + "  " + filepath.Base(s.paths[e.dest]) + "   ·   " + e.summary()
	}
	return e.key[:10] + "   " + e.summary()
}
func (s *matchSet111) verified(src matchEntry111, d string) (photoRating, error) {
	path := s.paths[d]
	stale := errors.New("档案或照片已变化，请刷新后重试。")
	if privateMode() || !localProtection.Load() || !vaultGalleryAllowed() || sensitivePending(src.key) || !pathUnder(path, current.Directories) || !privacyLocalPath(path) {
		return photoRating{}, errPrivateData
	}
	if !slices.ContainsFunc(src.near, func(p similar111) bool { return p.Digest == d }) || src.key == d || s.paths[src.key] != "" || prefs.Prints111[src.key] != src.original {
		return photoRating{}, stale
	}
	if _, e := os.Lstat(dataPath("pending-restore.json")); !os.IsNotExist(e) {
		return photoRating{}, errors.New("请先重启完成已安排的导入。")
	}
	r, ok := ratingSource(path)
	if !ok || r.Digest != d {
		return photoRating{}, stale
	}
	if saved, ok := personalRating(src.key); ok != (src.rating >= 0) || ok && saved.Score != src.rating {
		return photoRating{}, stale
	}
	if got, err := remapHash111(context.Background(), path); err != nil || got != d {
		return photoRating{}, stale
	}
	return r, nil
}

func (s *matchSet111) confirm(src matchEntry111, d string) error {
	if photoStudio != nil && src.flags&note110 != 0 {
		return errors.New("请先保存并关闭摄影研究室，再关联笔记。")
	}
	if product.saving != nil {
		return errors.New("请等待备份完成。")
	}
	target, err := s.verified(src, d)
	if err != nil {
		return err
	}
	path := s.paths[d]
	old := prefs
	next := prefs
	next.Links111 = maps.Clone(old.Links111)
	if next.Links111 == nil {
		next.Links111 = map[string]string{}
	}
	next.Links111[src.key] = d
	// Preserve local decisions. Never remove the source score or alter either file.
	flags := old.Bind110[src.key]
	if flags&(like110|skip110) != 0 && pathIndex(old.Favorites, path) < 0 && pathIndex(old.Excluded, path) < 0 {
		if flags&like110 != 0 {
			next.Favorites = append(slices.Clone(old.Favorites), path)
		} else if !strings.EqualFold(old.SafeImage, path) {
			next.Excluded = append(slices.Clone(old.Excluded), path)
		}
	}
	var book *studyBook
	if flags&note110 != 0 {
		b, err := readStudies()
		if err != nil {
			return err
		}
		v, ok := b.Items[src.key]
		if _, exists := b.Items[d]; ok && !exists {
			v.Path = path
			b.Items[d] = v
			if err := b.save(); err != nil {
				return err
			}
			book = &b
		}
	}
	if flags != 0 {
		next.Bind110 = maps.Clone(old.Bind110)
		delete(next.Bind110, src.key)
	}
	undoBook := func() error {
		if book == nil {
			return nil
		}
		delete(book.Items, d)
		return book.save()
	}
	if err := saveLibraryChange(next); err != nil {
		return errors.Join(err, undoBook())
	}
	if _, exists := personalRating(d); src.rating >= 0 && !exists {
		if err := savePhotoRating(path, target, src.rating, false); err != nil {
			return errors.Join(err, saveLibraryChange(old), undoBook())
		}
	}
	return nil
}
func rejectMatch111(src matchEntry111, d string) error {
	if privateMode() || !vaultGalleryAllowed() || !localProtection.Load() || !slices.ContainsFunc(src.near, func(a similar111) bool { return a.Digest == d }) {
		return errPrivateData
	}
	next := prefs
	next.Rejected111 = maps.Clone(prefs.Rejected111)
	if next.Rejected111 == nil {
		next.Rejected111 = map[string]bool{}
	}
	next.Rejected111[src.key+d] = true
	if err := next.save(); err != nil {
		return err
	}
	prefs = next
	return nil
}
