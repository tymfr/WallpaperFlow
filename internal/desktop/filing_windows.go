package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io/fs"
	"os"
	"path/filepath"
	"photo-rotator/internal/filing"
	"regexp"
	"slices"
	"sync/atomic"
	"time"
)

const pluginFile = "extensions.json"
const recipeExample = `{
  "version": 1,
  "name": "我的精选",
  "rules": [
    {"folder": "风光大片", "anyTag": ["自然风光", "森林", "湖泊"], "minWidth": 1920},
    {"folder": "竖版人像", "shape": "tall", "anyTag": ["人像"]},
    {"folder": "高清横屏", "shape": "wide", "quality": 75}
  ]
}`

func validPlugin(raw []byte) bool { _, e := filing.Parse(raw); return e == nil }

type exportPhoto struct {
	path, group, digest string
	size                int64
}
type exportList struct {
	rename                        bool
	entries                       []exportPhoto
	size                          int64
	checked, duplicates, excluded int
}
type exportTicket struct {
	Root, Name, Seal string
	Count            int
	Undone           bool
}
type craftResult struct {
	list    *exportList
	ticket  exportTicket
	err     error
	skipped int
}

var exportName = regexp.MustCompile("^WallpaperFlow-[0-9]{8}-[0-9]{6}-[0-9]+$")

func collectExport(ctx context.Context, c *localCatalog, source string, mode int, recipe filing.Plugin, progress *atomic.Int64) (*exportList, error) {
	if c == nil || source == "" || vaultHidden(source) {
		return nil, errLocalOnly
	}
	c.mu.RLock()
	keys := slices.Clone(c.paths)
	c.mu.RUnlock()
	out := new(exportList)
	if mode == 4 {
		out.rename = true
		mode = 0
	}
	seen := map[string]bool{}
	styles := aiGroups()["艺术风格"]
	for i := 0; i < len(keys); i += 256 {
		if e := ctx.Err(); e != nil {
			return nil, e
		}
		c.mu.RLock()
		for _, key := range keys[i:min(i+256, len(keys))] {
			r := c.rows[key]
			if r == nil || !pathUnder(r.Path, []string{source}) || vaultHidden(r.Path) || sensitivePending(r.Digest) {
				continue
			}
			out.checked++
			if r.Broken || r.Size <= 0 || len(r.Digest) != 64 {
				out.excluded++
				continue
			}
			if seen[r.Digest] {
				out.duplicates++
				continue
			}
			item := filing.Item{Width: r.Width, Height: r.Height, Quality: r.Quality, Tags: r.Tags, Auto: r.AutoTags, Date: r.Captured, Modified: r.Modified}
			if mode == 1 || mode == 3 {
				item.Theme = photoTheme(r)
			}
			if mode == 2 || mode == 3 {
				item.Style = r.Base
				for _, t := range [][]string{r.Tags, r.AutoTags} {
					if j := slices.IndexFunc(t, func(s string) bool { return slices.Contains(styles, s) }); j >= 0 {
						item.Style = t[j]
						break
					}
				}
			}
			group := filing.Folder(mode, recipe, item)
			if group == "" {
				out.excluded++
				continue
			}
			seen[r.Digest] = true
			out.size += r.Size
			out.entries = append(out.entries, exportPhoto{r.Path, group, r.Digest, r.Size})
		}
		c.mu.RUnlock()
		progress.Store(int64(out.checked))
	}
	return out, nil
}
func (t exportTicket) path(undo bool) string {
	if undo {
		return filepath.Join(t.Root, recycleDir, t.Name)
	}
	return filepath.Join(t.Root, t.Name)
}
func (t exportTicket) valid() bool {
	return filepath.IsAbs(t.Root) && filepath.Clean(t.Root) == t.Root && exportName.MatchString(t.Name) && privacyLocalPath(t.Root) && !vaultHidden(t.Root) && safeFolder(t.Root) == nil
}
func exportSeal(ctx context.Context, base string, expected int) (string, error) {
	h := sha256.New()
	count := 0
	err := filepath.WalkDir(base, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !privacyLocalPath(path) || vaultHidden(path) || !ordinaryEntry(d) {
			return errLocalOnly
		}
		rel, e := filepath.Rel(base, path)
		if e != nil {
			return e
		}
		if d.IsDir() {
			fmt.Fprintln(h, "D", rel)
			return nil
		}
		if !photoFile(path) || !d.Type().IsRegular() {
			return errPrivateData
		}
		digest, e := curationHash(ctx, path)
		if e != nil {
			return e
		}
		fmt.Fprintf(h, "F %s %x\n", rel, digest)
		count++
		return nil
	})
	if err != nil {
		return "", err
	}
	if count != expected || count == 0 {
		return "", errPrivateData
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Undo swaps only a dedicated batch folder, never sources or pre-existing
// output. An edited, moved, or augmented batch must be handled manually.
func swapExport(ctx context.Context, t exportTicket) (res craftResult) {
	res.ticket = t
	if !t.valid() || len(t.Seal) != 64 || t.Count < 1 {
		res.err = errPrivateData
		return
	}
	from, to := t.path(t.Undone), t.path(!t.Undone)
	if !privacyLocalPath(from) || !privacyLocalPath(to) || vaultHidden(from) || vaultHidden(to) {
		res.err = errLocalOnly
		return
	}
	if sum, e := exportSeal(ctx, from, t.Count); e != nil || sum != t.Seal {
		res.err = errors.New(tr("归档已改变或无法核验，已保留原状。"))
		return
	}
	if e := os.MkdirAll(filepath.Dir(to), 0700); e != nil {
		res.err = e
		return
	}
	if !privacyLocalPath(to) || safeFolder(filepath.Dir(to)) != nil || ctx.Err() != nil {
		res.err = errLocalOnly
		return
	}
	if e := windows.MoveFile(wide(from), wide(to)); e != nil {
		res.err = e
		return
	}
	res.ticket.Undone = !t.Undone
	return
}
func runExport(ctx context.Context, src, dest string, list *exportList, progress *atomic.Int64) (res craftResult) {
	if list == nil || len(list.entries) == 0 || !privacyLocalPath(src) || !privacyLocalPath(dest) || pathUnder(dest, []string{src}) || vaultHidden(dest) || safeFolder(dest) != nil || ctx.Err() != nil {
		res.err = errLocalOnly
		return
	}
	base, e := os.MkdirTemp(dest, "WallpaperFlow-"+time.Now().Format("20060102-150405")+"-")
	if e != nil {
		res.err = e
		return
	}
	res.ticket = exportTicket{Root: dest, Name: filepath.Base(base)}
	if !res.ticket.valid() {
		res.err = errLocalOnly
		return
	}
	for i, r := range list.entries {
		if e = ctx.Err(); e != nil {
			res.err = e
			break
		}
		progress.Store(int64(i + 1))
		digest, err := hex.DecodeString(r.digest)
		if err != nil || len(digest) != 32 || !privacyLocalPath(r.path) || vaultHidden(r.path) || sensitivePending(r.digest) || validateAlbumPath(r.path, []string{src}) != nil || !filepath.IsLocal(r.group) || filepath.Base(r.group) != r.group || r.group == "." {
			res.skipped++
			continue
		}
		folder := filepath.Join(base, r.group)
		if !privacyLocalPath(folder) || vaultHidden(folder) || os.MkdirAll(folder, 0700) != nil || safeFolder(folder) != nil {
			res.err = errLocalOnly
			break
		}
		copied, err := copyNamed105(ctx, r.path, folder, string(digest), r.size, nil, list.name105(i))
		if err != nil || !copied {
			res.skipped++
			continue
		}
		res.ticket.Count++
	}
	if res.err == nil {
		res.err = ctx.Err()
	}
	if res.ticket.Count > 0 && res.err == nil {
		res.ticket.Seal, res.err = exportSeal(ctx, base, res.ticket.Count)
	}
	return
}

func (l *exportList) name105(i int) string {
	r := l.entries[i]
	if l.rename {
		return fmt.Sprintf("WF-%06d%s", i+1, filepath.Ext(r.path))
	}
	return filepath.Base(r.path)
}
