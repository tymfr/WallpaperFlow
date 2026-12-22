package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// A record may be cached but no longer active. Never probe a path outside a
// bound local folder, an offline root or the privacy perimeter.
type assetRecord95 struct {
	path, digest                                       string
	size, stamp                                        int64
	active, broken, missing, offline, duplicate, cross bool
}
type directory95 struct {
	root                            string
	rows                            []assetRecord95
	bytes, duplicates               int64
	missing, offline, cross, broken int
}

func (d *directory95) add(r assetRecord95) {
	d.rows = append(d.rows, r)
	switch {
	case r.offline:
		d.offline++
	case r.missing:
		d.missing++
	default:
		d.bytes += r.size
		if r.broken {
			d.broken++
		}
		if r.duplicate {
			d.duplicates += r.size
		}
		if r.cross {
			d.cross++
		}
	}
}
func (r assetRecord95) visible() bool { return !vaultHidden(r.path) && !sensitivePending(r.digest) }

func inventory95(ctx context.Context, c *localCatalog, roots []string) []directory95 {
	if c == nil {
		return nil
	}
	dirs := make([]directory95, len(roots))
	online := make([]bool, len(roots))
	for i, root := range roots {
		dirs[i].root = root
		if !vaultHidden(root) && privacyLocalPath(root) {
			st, e := os.Stat(root)
			online[i] = e == nil && st.IsDir()
		}
	}
	c.mu.RLock()
	live := make(map[string]bool, len(c.paths))
	for _, k := range c.paths {
		live[k] = true
	}
	rows := make([]assetRecord95, 0, len(c.rows))
	for k, m := range c.rows {
		if m != nil && !vaultHidden(m.Path) && !sensitivePending(m.Digest) {
			rows = append(rows, assetRecord95{path: m.Path, digest: m.Digest, size: m.Size, stamp: m.Stamp, active: live[k], broken: m.Broken})
		}
	}
	c.mu.RUnlock()
	slices.SortFunc(rows, func(a, b assetRecord95) int { return strings.Compare(a.path, b.path) })
	var entries []assetRecord95
	var owners []int
	for _, r := range rows {
		if ctx.Err() != nil {
			return nil
		}
		owner := -1
		for i, root := range roots {
			if (owner == -1 || len(root) > len(roots[owner])) && pathUnder(r.path, []string{root}) {
				owner = i
			}
		}
		if owner < 0 || !r.visible() {
			continue
		}
		if !online[owner] || !privacyLocalPath(r.path) {
			r.offline = true
		} else if st, e := os.Lstat(r.path); e != nil {
			if os.IsNotExist(e) {
				r.missing = true
			} else {
				r.offline = true
			}
		} else if !st.Mode().IsRegular() {
			r.offline = true
		} else if !r.active {
			continue
		} else if st.Size() != r.size || r.stamp != 0 && r.stamp != st.ModTime().UnixNano() {
			r.size = st.Size()
			r.broken = true
		}
		entries = append(entries, r)
		owners = append(owners, owner)
	}
	markCopies95(entries)
	for i, r := range entries {
		dirs[owners[i]].add(r)
	}
	return dirs
}

func markCopies95(rows []assetRecord95) {
	first := map[string]int{}
	for i := range rows {
		r := &rows[i]
		if len(r.digest) != 64 || r.broken || r.missing || r.offline {
			continue
		}
		j, ok := first[r.digest]
		if !ok {
			first[r.digest] = i
			continue
		}
		r.duplicate = true
		if !strings.EqualFold(filepath.VolumeName(r.path), filepath.VolumeName(rows[j].path)) {
			rows[j].cross = true
		}
	}
	for i, r := range rows {
		if j, ok := first[r.digest]; ok && !r.broken && !r.missing && !r.offline {
			rows[i].cross = rows[j].cross
		}
	}
}

type assetMetadata95 struct {
	tags  []string
	plays int
	last  int64
}

func snapshotAsset95(r *catalogRow) assetMetadata95 {
	return assetMetadata95{slices.Clone(r.Tags), r.Plays, r.LastPlayed}
}
func (a assetMetadata95) equal(b assetMetadata95) bool {
	return a.plays == b.plays && a.last == b.last && slices.Equal(a.tags, b.tags)
}

type migration95 struct {
	from, to  assetRecord95
	old, next assetMetadata95
	date      time.Time
}

func mergeAsset95(old, in assetMetadata95) (assetMetadata95, error) {
	next := assetMetadata95{slices.Clone(old.tags), max(old.plays, in.plays), max(old.last, in.last)}
	for _, tag := range in.tags {
		if !slices.ContainsFunc(next.tags, func(t string) bool { return strings.EqualFold(t, tag) }) {
			next.tags = append(next.tags, tag)
		}
	}
	if len(next.tags) > 32 {
		return old, fmt.Errorf("%s", iqText("合并将超过 32 个标签，未作修改。", "More than 32 tags. No changes."))
	}
	return next, nil
}

// Relink only cached metadata. File contents, timestamps and sidecars are
// never modified. Do not use a stale target or overwrite subsequent edits.
func migrateAsset95(m *migration95, undo bool) error {
	if privateMode() || !vaultGalleryAllowed() || vaultLocked() {
		return errLocalOnly
	}
	src, dst := m.from, m.to
	if !src.visible() || !dst.visible() || !pathUnder(src.path, current.Directories) || !pathUnder(dst.path, current.Directories) || !privacyLocalPath(src.path) || !privacyLocalPath(dst.path) || src.digest != dst.digest || catKey(src.path) == catKey(dst.path) {
		return errLocalOnly
	}
	if !undo {
		if _, e := os.Stat(src.path); !os.IsNotExist(e) {
			return errPrivateData
		}
		if _, e := os.Stat(filepath.VolumeName(src.path) + "\\"); e != nil {
			return errLocalOnly
		}
	}
	if e := checkAlbumFile(dst.path, dst.digest, dst.size); e != nil {
		return e
	}
	c := catalogLive.Load()
	if c == nil {
		return errPrivateData
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	from, r := c.rows[catKey(src.path)], c.rows[catKey(dst.path)]
	if c.db == nil || r == nil || r.Digest != dst.digest || r.Broken || !slices.Contains(c.paths, catKey(dst.path)) {
		return errPrivateData
	}
	prior := snapshotAsset95(r)
	var next assetMetadata95
	if undo {
		if !prior.equal(m.next) {
			return fmt.Errorf("%s", iqText("目标记录已经变化，未撤销。", "Record changed. No undo."))
		}
		next = m.old
	} else {
		if from == nil || from.Digest != src.digest {
			return errPrivateData
		}
		// A refresh can introduce a second destination after the confirmation appeared.
		for _, k := range c.paths {
			other := c.rows[k]
			if other != nil && other != from && other != r && !other.Broken && other.Digest == dst.digest && !vaultHidden(other.Path) && pathUnder(other.Path, current.Directories) {
				return fmt.Errorf("%s", iqText("出现多个相同内容的目标，请重新核对。", "Duplicate targets found. Recheck first."))
			}
		}
		var err error
		next, err = mergeAsset95(prior, snapshotAsset95(from))
		if err != nil {
			return err
		}
		if next.equal(prior) {
			return fmt.Errorf("%s", iqText("标签与播放记录已经同步。", "Tags and playback already synchronized."))
		}
	}
	replacement := *r
	replacement.Tags, replacement.Plays, replacement.LastPlayed = slices.Clone(next.tags), next.plays, next.last
	if err := c.db.save(&replacement); err != nil {
		return err
	}
	c.rows[catKey(dst.path)] = &replacement
	c.rebuild(false)
	if !undo {
		m.old, m.next, m.date = prior, next, time.Now()
	}
	return nil
}
