package desktop

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"

	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// A plan is local and short lived. Never send source paths through a journey
// archive. An absent source may be verified by an indexed or notebook digest.
func remapSorted111[T any](m map[string]T) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

type remapRef111 struct {
	path, digest string
	size         int64
	blocked      bool
}
type remapRequest111 struct {
	from, to string
	bound    bool
	refs     map[string]remapRef111
}
type remapPlan111 struct {
	req              remapRequest111
	paths            map[string]string
	digests          map[string]string
	issues           []string
	count, conflicts int
}

var errChanged111 = errors.New("目录、标记或照片已变化，请重新预览。")

func rootOK111(root string) bool {
	if root == "" || !filepath.IsAbs(root) || filepath.Clean(root) != root || !privacyLocalPath(root) || vaultHidden(root) || safeFolder(root) != nil {
		return false
	}
	for p := root; p != filepath.Dir(p); p = filepath.Dir(p) {
		if strings.EqualFold(filepath.Base(p), recycleDir) {
			return false
		}
	}
	return true
}

type remapLocal111 struct {
	cfg    settings
	pref   preferences
	book   studyBook
	albums albumBook
}

func remapLocalRead111() (remapLocal111, error) {
	var state remapLocal111
	if !localProtection.Load() || privateMode() || !vaultGalleryAllowed() {
		return state, errPrivateData
	}
	if photoStudio != nil || albumsUI.window != 0 {
		return state, errors.New("请先保存并关闭摄影研习室和相册编辑窗口。")
	}
	if product.saving != nil {
		return state, errors.New("请等当前备份完成。")
	}
	if _, e := os.Lstat(dataPath("pending-restore.json")); !os.IsNotExist(e) {
		return state, errors.New("请先重启以应用待导入的档案。")
	}
	if mainWindow != 0 && !slices.Equal(current.Directories, folders) {
		return state, errors.New("请先保存目录列表的更改。")
	}
	state.cfg = current
	state.cfg.Directories = slices.Clone(current.Directories)
	state.pref = prefs
	state.pref.Favorites = slices.Clone(prefs.Favorites)
	state.pref.Excluded = slices.Clone(prefs.Excluded)
	state.pref.FavoriteTimes = maps.Clone(prefs.FavoriteTimes)
	var err error
	if state.book, err = readStudies(); err != nil {
		return state, err
	}
	state.albums, err = loadAlbums()
	return state, err
}

func (s remapLocal111) visit(fn func(string, string)) {
	for _, set := range [][]string{s.pref.Favorites, s.pref.Excluded, {s.pref.SafeImage}} {
		for _, p := range set {
			fn(p, "")
		}
	}
	for _, a := range s.albums.Albums {
		for _, p := range a.Paths {
			fn(p, "")
		}
	}
	for d, n := range s.book.Items {
		fn(n.Path, d)
	}
	for _, p := range s.book.Projects {
		for _, n := range p.Shots {
			fn(n.Path, n.Digest)
		}
	}
}

func (s remapLocal111) roots() []string {
	dirs := slices.DeleteFunc(slices.Clone(s.cfg.Directories), vaultHidden)
	extra := map[string]bool{}
	s.visit(func(path, d string) {
		if filepath.IsAbs(path) && filepath.Clean(path) == path && !vaultHidden(path) && !sensitivePending(d) && !pathUnder(path, dirs) {
			extra[filepath.Dir(path)] = true
		}
	})
	tail := remapSorted111(extra)
	return uniquePaths(append(dirs, tail...))
}

func (s remapLocal111) request(from, to string) (remapRequest111, error) {
	r := remapRequest111{from: from, to: to, bound: pathIndex(s.cfg.Directories, from) >= 0, refs: map[string]remapRef111{}}
	if from == "" || !filepath.IsAbs(from) || from != filepath.Clean(from) || vaultHidden(from) || !rootOK111(to) {
		return r, errLocalOnly
	}
	if pathUnder(to, []string{from}) || pathUnder(from, []string{to}) {
		return r, errors.New("请使用独立的新目录，避免目录重叠。")
	}
	s.visit(func(p, d string) {
		if !pathUnder(p, []string{from}) || !photoFile(p) || filepath.Clean(p) != p || vaultHidden(p) {
			return
		}
		k := catKey(p)
		a := r.refs[k]
		a.path = p
		if d != "" {
			if a.digest != "" && a.digest != d || !validHash110(d) || sensitivePending(d) {
				a.blocked = true
			}
			a.digest = d
		}
		r.refs[k] = a
	})
	if !r.bound && len(r.refs) == 0 {
		return r, errChanged111
	}
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
		for k, a := range r.refs {
			if row := c.rows[k]; row != nil && validHash110(row.Digest) {
				if row.Broken || sensitivePending(row.Digest) || a.digest != "" && a.digest != row.Digest {
					a.blocked = true
				}
				a.digest, a.size = row.Digest, row.Size
				r.refs[k] = a
			}
		}
	}
	return r, nil
}
func remapHash111(ctx context.Context, path string) (string, error) {
	if !privacyLocalPath(path) || vaultHidden(path) {
		return "", errLocalOnly
	}
	st, e := os.Lstat(path)
	if e != nil {
		return "", e
	}
	if !st.Mode().IsRegular() || st.Size() <= 0 {
		return "", errLocalOnly
	}
	raw, e := curationHash(ctx, path)
	if e != nil {
		return "", e
	}
	d := hex.EncodeToString([]byte(raw))
	if sensitivePending(d) {
		return "", errPrivateData
	}
	return d, nil
}

// Scan only sizes that can match a referenced source. Prefer the mapped
// relative name; a rename is accepted only with one exact content match.
func buildRemap111(ctx context.Context, r remapRequest111) (remapPlan111, error) {
	p := remapPlan111{req: r, paths: map[string]string{}, digests: map[string]string{}}
	if !rootOK111(r.to) {
		return p, errLocalOnly
	}
	wanted := map[int64]bool{}
	byDigest := map[string][]string{}
	expected := map[string]string{}
	for k, a := range r.refs {
		if ctx.Err() != nil {
			return p, ctx.Err()
		}
		if a.blocked || vaultHidden(a.path) || sensitivePending(a.digest) {
			continue
		}
		if privacyLocalPath(a.path) {
			if fi, e := os.Lstat(a.path); e == nil {
				d, e := remapHash111(ctx, a.path)
				if e != nil || a.digest != "" && a.digest != d {
					continue
				}
				a.digest, a.size = d, fi.Size()
			} else if !os.IsNotExist(e) {
				continue
			}
		}
		if !validHash110(a.digest) {
			continue
		}
		wanted[a.size] = true
		byDigest[a.digest] = nil
		expected[k] = a.digest
	}
	destinations := map[string]string{}
	err := filepath.WalkDir(r.to, func(path string, entry os.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if vaultHidden(path) || strings.EqualFold(entry.Name(), recycleDir) || !privacyLocalPath(path) {
				return filepath.SkipDir
			}
			return nil
		}
		if !photoFile(path) || !privacyLocalEntry(entry) || vaultHidden(path) {
			return nil
		}
		fi, e := entry.Info()
		if e != nil || fi.Size() <= 0 {
			return nil
		}
		p.count++
		destinations[catKey(path)] = path
		if !wanted[0] && !wanted[fi.Size()] {
			return nil
		}
		d, e := remapHash111(ctx, path)
		if e != nil {
			return ctx.Err()
		}
		if _, ok := byDigest[d]; ok {
			byDigest[d] = append(byDigest[d], path)
		}
		return nil
	})
	if err != nil {
		return p, err
	}
	if p.count == 0 {
		return p, errors.New("新目录中没有可用的图片。")
	}
	for _, k := range remapSorted111(r.refs) {
		a := r.refs[k]
		rel, e := filepath.Rel(r.from, a.path)
		if e != nil || !filepath.IsLocal(rel) {
			return p, errLocalOnly
		}
		direct := destinations[catKey(filepath.Join(r.to, rel))]
		d := expected[k]
		matches := byDigest[d]
		reason := "缺少原图或校验记录"
		switch {
		case a.blocked || sensitivePending(d):
			reason = "受保护或记录冲突"
			rel = "已隐藏"
		case d == "":
		case direct != "" && slices.Contains(matches, direct):
			p.paths[k] = direct
		case len(matches) == 1:
			p.paths[k] = matches[0]
		case len(matches) > 1:
			reason = "多个相同副本"
		case direct != "":
			reason = "同名但内容不同"
		default:
			reason = "未找到副本"
		}
		if p.paths[k] != "" {
			p.digests[k] = d
			continue
		}
		if d == "" || direct != "" || len(matches) > 1 {
			p.conflicts++
		}
		p.issues = append(p.issues, reason+"    "+rel)
	}
	return p, ctx.Err()
}

// A conflicting favorite or exclusion on the destination always wins.
// Preserve unresolved old entries for the next, possibly partial, migration.
func (s remapLocal111) filter(p *remapPlan111) {
	flags := map[string]int{}
	for i, list := range [][]string{s.pref.Favorites, s.pref.Excluded, {s.pref.SafeImage}} {
		for _, path := range list {
			if path == "" {
				continue
			}
			if dest := p.paths[catKey(path)]; dest != "" {
				path = dest
			}
			flags[catKey(path)] |= 1 << i
		}
	}
	for k, path := range p.paths {
		if f := flags[catKey(path)]; f&2 != 0 && f&5 != 0 {
			delete(p.paths, k)
			delete(p.digests, k)
			p.issues = append(p.issues, "目标标记冲突    "+filepath.Base(path))
			p.conflicts++
		}
	}
}

func (p remapPlan111) validate(ctx context.Context) error {
	if !rootOK111(p.req.to) {
		return errLocalOnly
	}
	for k, path := range p.paths {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if vaultHidden(k) || validateAlbumPath(path, []string{p.req.to}) != nil || !privacyLocalPath(path) {
			return errLocalOnly
		}
		src := p.req.refs[k].path
		if privacyLocalPath(src) {
			if _, err := os.Lstat(src); err == nil {
				if before, err := remapHash111(ctx, src); err != nil || before != p.digests[k] {
					return errChanged111
				}
			} else if !os.IsNotExist(err) {
				return errChanged111
			}
		}
		d, e := remapHash111(ctx, path)
		if e != nil || d != p.digests[k] {
			return errChanged111
		}
	}
	return ctx.Err()
}

func (p remapPlan111) path(old string) string {
	if v := p.paths[catKey(old)]; v != "" {
		return v
	}
	return old
}

func (p remapPlan111) list(old []string) []string {
	next := slices.Clone(old)
	changed := false
	for i, v := range old {
		next[i] = p.path(v)
		changed = changed || next[i] != v
	}
	if changed {
		return uniquePaths(next)
	}
	return old
}

func (p remapPlan111) adjust(s *remapLocal111) map[string]any {
	var changes = map[string]any{}
	dirs := s.cfg.Directories
	if i := pathIndex(dirs, p.req.from); i >= 0 {
		dirs[i] = p.req.to
	} else {
		dirs = append(dirs, p.req.to)
	}
	s.cfg.Directories = uniquePaths(dirs)
	changes["settings.json"] = s.cfg
	x := &s.pref
	f, e, safe := p.list(x.Favorites), p.list(x.Excluded), p.path(x.SafeImage)
	if !slices.Equal(f, x.Favorites) || !slices.Equal(e, x.Excluded) || safe != x.SafeImage {
		for _, v := range x.Favorites {
			key, next := rotationPathID(catKey(v)), rotationPathID(catKey(p.path(v)))
			if key != next && x.FavoriteTimes[key] != 0 {
				if x.FavoriteTimes[next] == 0 {
					x.FavoriteTimes[next] = x.FavoriteTimes[key]
				}
				delete(x.FavoriteTimes, key)
			}
		}
		x.Favorites, x.Excluded, x.SafeImage = f, e, safe
		changes["preferences.json"] = *x
	}
	for i, a := range s.albums.Albums {
		if targets := p.list(a.Paths); !slices.Equal(a.Paths, targets) {
			s.albums.Albums[i].Paths = targets
			changes["albums.json"] = s.albums
		}
	}
	for d, n := range s.book.Items {
		if v := p.path(n.Path); v != n.Path && d == p.digests[catKey(n.Path)] {
			n.Path = v
			s.book.Items[d] = n
			changes[photoNotebookFile] = s.book
		}
	}
	for _, project := range s.book.Projects {
		for i, n := range project.Shots {
			if v := p.path(n.Path); v != n.Path && n.Digest == p.digests[catKey(n.Path)] {
				project.Shots[i].Path = v
				changes[photoNotebookFile] = s.book
			}
		}
	}
	return changes
}

func remapWrite111(changes map[string]any, backup archiveEnvelope, save func(string, any) error) error {
	var done []string
	// Commit the root last. Restore each previous document if a write fails.
	for _, name := range []string{"albums.json", photoNotebookFile, "preferences.json", "settings.json"} {
		v, ok := changes[name]
		if !ok {
			continue
		}
		if err := save(dataPath(name), v); err != nil {
			for i := len(done) - 1; i >= 0; i-- {
				key := done[i]
				if prior := backup.Payload.Files[key]; prior != nil {
					err = errors.Join(err, atomicJSON(dataPath(key), json.RawMessage(prior)))
				} else {
					err = errors.Join(err, removePrivateFile(dataPath(key)))
				}
			}
			return err
		}
		done = append(done, name)
	}
	return nil
}

func applyRemap111(p remapPlan111) error {
	s, e := remapLocalRead111()
	if e != nil {
		return e
	}
	req, e := s.request(p.req.from, p.req.to)
	if e != nil {
		return e
	}
	if req.bound != p.req.bound || !maps.Equal(req.refs, p.req.refs) {
		return errChanged111
	}
	matched := len(p.paths)
	s.filter(&p)
	if len(p.paths) != matched {
		return errChanged111
	}
	for k, path := range p.paths {
		if sensitivePending(p.digests[k]) || vaultHidden(k) || vaultHidden(path) {
			return errChanged111
		}
	}
	changes := p.adjust(&s)
	if e = s.cfg.validate(); e != nil {
		return e
	}
	if e = s.pref.validate(); e != nil {
		return e
	}
	name, e := archiveWrite(appBase, catalogLive.Load(), max(2, product.conf.Keep), true)
	if e != nil {
		return e
	}
	backup, e := archiveRead(filepath.Join(archiveRoot(appBase), name))
	if e != nil {
		return e
	}
	if e = remapWrite111(changes, backup, atomicJSON); e != nil {
		return e
	}
	current, prefs = s.cfg, s.pref
	folders = slices.Clone(current.Directories)
	if services {
		if _, ok := changes["albums.json"]; ok {
			activeAlbum.Paths = p.list(activeAlbum.Paths)
			setPlaybackAlbum(s.albums.playingAlbum())
		}
		resetGroups()
		rescan()
		refillFolders(max(0, pathIndex(folders, p.req.to)))
		updateNavigation()
		refreshPeek()
		checkpoint()
		if gallery.window != 0 {
			galleryReload(false)
		}
	}
	return nil
}
