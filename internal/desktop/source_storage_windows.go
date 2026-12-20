package desktop

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io/fs"
	"os"
	"path/filepath"
	"photo-rotator/internal/sources"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Only a current, explicitly bound root can reveal cached metadata.
// No path stored in a record is ever opened by the offline browser.
func cachedSource(c *localCatalog, root string) []sources.Entry {
	if c == nil || root == "" || vaultHidden(root) {
		return nil
	}
	c.mu.RLock()
	var result []sources.Entry
	for _, r := range c.rows {
		if r == nil || r.Broken || len(r.Digest) != 64 || vaultHidden(r.Path) || !pathUnder(r.Path, []string{root}) {
			continue
		}
		if _, err := hex.DecodeString(r.Digest); err != nil {
			continue
		}
		result = append(result, sources.Entry{Path: r.Path, Thumb: filepath.Join(c.thumbs, r.Digest+".jpg"), W: r.Width, H: r.Height, Tags: strings.Join(r.Tags, " · ")})
	}
	c.mu.RUnlock()
	sources.Sort(result)
	return result
}

// Match only within the active scan. A file outside a bound folder, a
// disconnected drive or an encrypted vault must not be treated as a rename.
func (c *localCatalog) reconcileMoves(dirs []string, gen uint64, newPaths map[string]bool) {
	if len(newPaths) == 0 || len(dirs) == 0 || c.changed(gen) {
		return
	}
	c.mu.RLock()
	if len(c.rows) <= len(c.paths) {
		c.mu.RUnlock()
		return
	}
	active := make(map[string]bool, len(c.paths))
	for _, k := range c.paths {
		active[k] = true
	}
	var index sources.Moves
	for k, r := range c.rows {
		if r != nil && !r.Broken && len(r.Digest) == 64 && !vaultHidden(r.Path) && pathUnder(r.Path, dirs) {
			index.Add(r.Digest, k, active[k])
		}
	}
	c.mu.RUnlock()
	for from, to := range index.Resolve() {
		if !newPaths[to] {
			continue
		}
		if c.changed(gen) {
			return
		}
		c.mu.RLock()
		old, fresh := c.rows[from], c.rows[to]
		can := old != nil && fresh != nil && old.Digest == fresh.Digest && !vaultHidden(old.Path) && !vaultHidden(fresh.Path)
		c.mu.RUnlock()
		if !can || !privacyLocalPath(from) {
			continue
		}
		if _, e := os.Stat(from); !os.IsNotExist(e) {
			continue
		}
		if _, e := os.Stat(filepath.VolumeName(from) + "\\"); e != nil {
			continue
		}
		c.mu.Lock()
		if !c.changed(gen) && c.rows[from] == old && c.rows[to] == fresh && fresh.Plays == 0 && fresh.LastPlayed == 0 && len(fresh.Tags) == 0 && fresh.Feedback == [4]int{} && fresh.Snooze == 0 && (len(old.Tags) > 0 || old.Plays > 0 || old.Snooze != 0 || old.Feedback != [4]int{}) {
			next := *fresh
			next.Tags, next.Feedback, next.Plays, next.LastPlayed, next.Snooze = slices.Clone(old.Tags), old.Feedback, old.Plays, old.LastPlayed, old.Snooze
			if c.db != nil && c.db.save(&next) == nil {
				c.rows[to] = &next
				c.revision.Add(1)
			}
		}
		c.mu.Unlock()
	}
}

type nasResult struct {
	copied, skipped, failed int
	err                     error
}

func nasAllowed() bool {
	p := networkPolicy()
	return p.Mode == 1 && !p.Pinned
}
func isMappedFolder(path string) bool {
	if len(path) < 3 || path[1] != ':' || !filepath.IsAbs(path) || strings.ContainsAny(path[2:], ":\x00") || filepath.Clean(path) != path {
		return false
	}
	return windows.GetDriveType(wide(path[:3])) == windows.DRIVE_REMOTE
}
func ordinaryEntry(d fs.DirEntry) bool {
	info, e := d.Info()
	if e != nil {
		return false
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&privateRemoteAttributes == 0
}
func importMirror(ctx context.Context, root, dest string, permit func() bool) (res nasResult) {
	if !permit() || !privacyLocalPath(dest) || vaultHidden(dest) || vaultHidden(root) || !filepath.IsAbs(root) || pathUnder(dest, []string{root}) {
		res.err = errLocalOnly
		return
	}
	if e := safeFolder(dest); e != nil {
		res.err = e
		return
	}
	res.err = filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !permit() {
			return errOffline
		}
		if e != nil {
			if path == root {
				return e
			}
			res.failed++
			return nil
		}
		if vaultHidden(path) || !ordinaryEntry(d) || strings.EqualFold(d.Name(), ".WallpaperFlow-Recycle") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !photoFile(path) || !d.Type().IsRegular() {
			return nil
		}
		rel, e := filepath.Rel(root, path)
		if e != nil || !filepath.IsLocal(rel) {
			return errPrivateData
		}
		folder := filepath.Join(dest, filepath.Dir(rel))
		if !privacyLocalPath(folder) || vaultHidden(folder) {
			return errLocalOnly
		}
		if e = os.MkdirAll(folder, 0700); e != nil {
			return e
		}
		if safeFolder(folder) != nil || !privacyLocalPath(folder) {
			return errLocalOnly
		}
		f, e := d.Info()
		if e != nil || f.Size() == 0 {
			res.failed++
			return nil
		}
		digest, e := curationHash(ctx, path)
		if e != nil {
			res.failed++
			return nil
		}
		if !permit() {
			return errOffline
		}
		done, e := copyCurated(ctx, path, folder, digest, f.Size())
		if e != nil {
			res.failed++
		} else if done {
			res.copied++
		} else {
			res.skipped++
		}
		return nil
	})
	return res
}

func (u *spaceUI) startMirror() error {
	if !nasAllowed() {
		return errors.New(tr("请先在隐私中心选择逐次询问，再单独确认 NAS 读取。"))
	}
	if u.stop != nil {
		return nil
	}
	root := strings.TrimSpace(editText(u.controls[wsDrive]))
	if !isMappedFolder(root) {
		return errors.New(tr("请填写 Windows 已映射的网络驱动器目录。"))
	}
	i := selected(u.controls[wsRoot])
	if i < 0 || i >= len(u.roots) || pathIndex(current.Directories, u.roots[i]) < 0 || !privacyLocalPath(u.roots[i]) || vaultHidden(u.roots[i]) {
		return errLocalOnly
	}
	dest := filepath.Join(u.roots[i], "NAS")
	if !albumConfirm(u.h, fmt.Sprintf(tr("仅读取此网络目录并复制到本机。使用当前 Windows 网络登录，不上传照片。继续？\n%s\n→ %s"), root, dest)) || workspace != u || privateMode() || vaultLocked() || !nasAllowed() {
		return nil
	}
	if !privacyLocalPath(dest) || vaultHidden(dest) {
		return errLocalOnly
	}
	if err := os.MkdirAll(dest, 0700); err != nil {
		return err
	}
	netGate.Lock()
	parent := netGate.ctx
	netGate.Unlock()
	if parent == nil {
		return errOffline
	}
	ctx, cancel := context.WithCancel(parent)
	ch := make(chan nasResult, 1)
	u.stop = cancel
	u.mirror = ch
	u.status(tr("正在导入。关闭窗口将停止，已完成的副本保留。"))
	go func() { ch <- importMirror(ctx, root, dest, func() bool { return ctx.Err() == nil && nasAllowed() }) }()
	return nil
}

func (c *localCatalog) rootState(dirs []string) string {
	var b strings.Builder
	for _, dir := range dirs {
		if !privacyLocalPath(dir) {
			b.WriteByte('0')
			continue
		}
		if st, e := os.Stat(dir); e == nil && st.IsDir() {
			b.WriteByte('1')
		} else {
			b.WriteByte('0')
		}
	}
	return b.String()
}

const rootPoll = 8 * time.Second
