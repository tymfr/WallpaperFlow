package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/windows"
	"photo-rotator/internal/lanshare"
)

type lanFile struct {
	path        string
	id          lanshare.ID
	size, stamp int64
}
type lanDisk struct {
	cloud       *cloudState20
	perf        lanPerformance
	excluded    map[string]bool
	history     *lanJournal
	estimate    atomic.Value
	counts      atomic.Value
	unavailable int
	dirs        []string
	out         string
	mu          sync.RWMutex
	byID        map[lanshare.ID]lanFile
	cache       map[string]lanFile
}

func lanNewDisk(dirs []string) *lanDisk {
	return &lanDisk{dirs: slices.Clone(dirs), out: filepath.Join(dirs[0], "局域网同享"), byID: make(map[lanshare.ID]lanFile)}
}
func (d *lanDisk) limitToSelection(bound []string) {
	d.excluded = map[string]bool{}
	for _, dir := range bound {
		if pathIndex(d.dirs, dir) < 0 {
			d.excluded[catKey(dir)] = true
		}
	}
}
func (d *lanDisk) Sizes() map[lanshare.ID]int64 {
	d.mu.RLock()
	defer d.mu.RUnlock()
	m := make(map[lanshare.ID]int64, len(d.byID))
	for id, f := range d.byID {
		if !vaultHidden(f.path) && !lanSensitive(id) && !d.cloudBlocked(id) {
			m[id] = f.size
		}
	}
	return m
}
func lanAvailable(path string) bool {
	if !privacyLocalPath(path) || vaultHidden(path) || syncParents(path) != nil {
		return false
	}
	info, e := os.Stat(path)
	return e == nil && info.IsDir()
}
func lanFree(path string) (int64, bool) {
	var free uint64
	if !lanAvailable(path) || windows.GetDiskFreeSpaceEx(wide(path), &free, nil, nil) != nil {
		return 0, false
	}
	return int64(free), true
}
func lanAmount(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.2f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
}
func (d *lanDisk) CanReceive(p lanshare.Progress) bool {
	free, ok := lanFree(filepath.Dir(d.out))
	note := fmt.Sprintf("预计新增 %d 张 · %s · 去重 %d", p.Missing, lanAmount(p.Bytes), p.Duplicates)
	if p.Unknown > 0 {
		note += fmt.Sprintf(" · 另有 %d 张大小未知", p.Unknown)
	}
	if !ok {
		note = "接收目录不可用，恢复后自动补齐 · " + note
	} else if p.Bytes > free {
		note = "剩余空间不足，已暂停接收 · " + note
	} else {
		note += " · 可用 " + lanAmount(free)
	}
	if d.unavailable > 0 {
		note = fmt.Sprintf("%d 个目录离线 · ", d.unavailable) + note
	}
	d.estimate.Store(note)
	return ok && p.Bytes <= free
}
func lanSensitive(id lanshare.ID) bool { return sensitivePending(hex.EncodeToString(id[:])) }

// Keep the file map private. A peer can request only an existing digest,
// and never supplies either an input path or a destination filename.
func (d *lanDisk) List() []lanshare.ID {
	d.mu.RLock()
	defer d.mu.RUnlock()
	ids := make([]lanshare.ID, 0, len(d.byID))
	for id, f := range d.byID {
		if !vaultHidden(f.path) && !lanSensitive(id) && !d.cloudBlocked(id) {
			ids = append(ids, id)
		}
	}
	return ids
}
func (d *lanDisk) Has(id lanshare.ID) bool {
	d.perf.visibility.Lock()
	defer d.perf.visibility.Unlock()
	return d.hasLocked(id)
}
func (d *lanDisk) hasLocked(id lanshare.ID) bool {
	if d.perf.restored[id] {
		return true
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	_, ok := d.byID[id]
	return ok || lanSensitive(id) || d.cloudBlocked(id)
}
func (d *lanDisk) Open(ctx context.Context, id lanshare.ID) (io.ReadCloser, string, int64, error) {
	d.mu.RLock()
	f, ok := d.byID[id]
	d.mu.RUnlock()
	if !ok || ctx.Err() != nil || vaultHidden(f.path) || lanSensitive(id) || d.cloudBlocked(id) || !privacyLocalPath(f.path) {
		return nil, "", 0, fs.ErrPermission
	}
	file, e := os.Open(f.path)
	if e != nil {
		return nil, "", 0, e
	}
	info, e := file.Stat()
	if e != nil || !info.Mode().IsRegular() || info.Size() != f.size || info.ModTime().UnixNano() != f.stamp {
		file.Close()
		return nil, "", 0, fs.ErrInvalid
	}
	return file, strings.ToLower(filepath.Ext(f.path)), f.size, nil
}

func lanCachedID(path string, size, stamp int64) (lanshare.ID, bool) {
	var id lanshare.ID
	if c := catalogLive.Load(); c != nil {
		c.mu.RLock()
		row := c.rows[catKey(path)]
		if row != nil && row.Size == size && row.Stamp == stamp && len(row.Digest) == 64 {
			_, err := hex.Decode(id[:], []byte(row.Digest))
			c.mu.RUnlock()
			return id, err == nil
		}
		c.mu.RUnlock()
	}
	return id, false
}

// One scanner owns cache. Concurrent HTTP handlers only read byID.
func (d *lanDisk) scan(ctx context.Context) (int, error) {
	files := make(map[lanshare.ID]lanFile, len(d.cache))
	skipped := 0
	d.perf.visibility.Lock()
	version, dirty := d.perf.revision, d.perf.applied != d.perf.revision
	d.perf.visibility.Unlock()
	if d.reuseScan(ctx) && !dirty {
		for _, f := range d.cache {
			if vaultHidden(f.path) || lanSensitive(f.id) || d.cloudBlocked(f.id) {
				skipped++
				continue
			}
			files[f.id] = f
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		d.installScan20(files, version)
		return skipped, nil
	}
	d.perf.rescan = time.Time{}
	next := make(map[string]lanFile, len(d.cache))
	d.unavailable = 0
	counts := map[string]int{}
	for _, root := range d.dirs {
		if !lanAvailable(root) {
			d.unavailable++
			continue
		}
		before := len(next)
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, e error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e != nil {
				return e
			}
			if entry.IsDir() {
				if d.excluded[catKey(path)] {
					return fs.SkipDir
				}
				if strings.EqualFold(entry.Name(), ".WallpaperFlow-Recycle") || vaultHidden(path) || !privacyLocalPath(path) {
					return fs.SkipDir
				}
				return nil
			}
			if !photoFile(path) || !privacyLocalEntry(entry) || vaultHidden(path) {
				return nil
			}
			key := catKey(path)
			if _, ok := next[key]; ok {
				return nil
			}
			info, e := entry.Info()
			if e != nil || info.Size() <= 0 || info.Size() > lanshare.MaxBytes {
				skipped++
				return nil
			}
			f := lanFile{path: path, size: info.Size(), stamp: info.ModTime().UnixNano()}
			if old, ok := d.cache[key]; ok && old.size == f.size && old.stamp == f.stamp {
				f.id = old.id
			} else if id, ok := lanCachedID(path, f.size, f.stamp); ok {
				f.id = id
			} else {
				if d.lowImpact() && len(next)%32 == 0 {
					select {
					case <-ctx.Done():
						return ctx.Err()
					case <-time.After(15 * time.Millisecond):
					}
				}
				digest, e := curationHash(ctx, path)
				if e != nil {
					skipped++
					return nil
				}
				copy(f.id[:], digest)
			}
			next[key] = f
			if lanSensitive(f.id) || d.cloudBlocked(f.id) {
				skipped++
				return nil
			}
			files[f.id] = f
			return nil
		})
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
		if err != nil {
			d.unavailable++
			continue
		}
		counts[catKey(root)] = len(next) - before
	}
	if skipped == 0 && d.unavailable == 0 {
		d.perf.rescan = time.Now().Add(5 * time.Minute)
	}
	d.counts.Store(counts)
	d.cache = next
	d.installScan20(files, version)
	if len(counts) == 0 {
		d.estimate.Store("所有目录暂不可用，稍后自动重试")
		return skipped, errLocalOnly
	}
	return skipped, ctx.Err()
}

func lanFormat(ext string, b []byte) bool {
	if len(b) < 12 {
		return false
	}
	switch ext {
	case ".jpg", ".jpeg":
		return bytes.HasPrefix(b, []byte{255, 216, 255})
	case ".png":
		return bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n"))
	case ".bmp":
		return string(b[:2]) == "BM"
	case ".webp":
		return string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP"
	case ".heif", ".heic", ".avif", ".cr3":
		return string(b[4:8]) == "ftyp"
	case ".nef", ".arw", ".dng":
		return string(b[:4]) == "II*\x00" || string(b[:4]) == "MM\x00*"
	}
	return false
}
func (d *lanDisk) Save(ctx context.Context, id lanshare.ID, ext string, size int64, r io.Reader) error {
	return d.save(ctx, id, ext, size, 0, r, false)
}

func (d *lanDisk) SaveRange(ctx context.Context, id lanshare.ID, ext string, size, offset int64, r io.Reader) error {
	return d.save(ctx, id, ext, size, offset, r, true)
}

func (d *lanDisk) save(ctx context.Context, id lanshare.ID, ext string, size, offset int64, r io.Reader, resume bool) error {
	if ctx.Err() != nil || size < 12 || size > lanshare.MaxBytes || offset < 0 || offset >= size || !privacyLocalPath(d.out) || vaultHidden(d.out) || lanSensitive(id) || d.cloudBlocked(id) {
		return fs.ErrPermission
	}
	if d.Has(id) {
		return fs.ErrExist
	}
	if free, ok := lanFree(filepath.Dir(d.out)); !ok || size-offset > free {
		return errors.New("接收目录不可用或空间不足")
	}
	if e := os.Mkdir(d.out, 0700); e != nil && !os.IsExist(e) {
		return e
	}
	if e := syncParents(d.out); e != nil {
		return e
	}
	var head [12]byte
	f := d.takePart(id)
	if f != nil && offset == 0 {
		dropLANPart(f)
		f = nil
	}
	if offset > 0 {
		if f == nil {
			return fs.ErrInvalid
		}
		pos, e := f.Seek(0, io.SeekEnd)
		if e != nil || pos != offset || !privacyLocalPath(f.Name()) {
			dropLANPart(f)
			return fs.ErrInvalid
		}
	} else {
		if _, e := io.ReadFull(r, head[:]); e != nil || !lanFormat(ext, head[:]) {
			return fs.ErrInvalid
		}
		r = io.MultiReader(bytes.NewReader(head[:]), r)
		var e error
		f, e = os.CreateTemp(d.out, ".lan-*.tmp")
		if e != nil {
			return e
		}
	}
	tmp := f.Name()
	keep := false
	defer func() {
		if !keep {
			dropLANPart(f)
		}
	}()
	h := sha256.New()
	if offset > 0 {
		if _, e := f.ReadAt(head[:], 0); e != nil || !lanFormat(ext, head[:]) {
			return fs.ErrInvalid
		}
		if _, e := f.Seek(0, io.SeekStart); e != nil {
			return e
		}
		if n, e := io.CopyN(h, curationReader{ctx, f}, offset); e != nil || n != offset {
			return fs.ErrInvalid
		}
	}
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, size-offset+1))
	if e != nil || offset+n != size {
		d.perf.visibility.Lock()
		defer d.perf.visibility.Unlock()
		if resume && n+offset >= 12 && n+offset < size && ctx.Err() == nil && !d.cloudBlocked(id) && !lanSensitive(id) {
			keep = d.keepPart(ctx, id, f, n+offset, size)
		}
		if e != nil {
			return e
		}
		return io.ErrUnexpectedEOF
	}
	if !bytes.Equal(h.Sum(nil), id[:]) {
		return errors.New("图片校验失败")
	}
	if e = f.Close(); e != nil {
		return e
	}
	d.perf.visibility.Lock()
	defer d.perf.visibility.Unlock()
	if ctx.Err() != nil || vaultHidden(d.out) || !privacyLocalPath(tmp) || d.hasLocked(id) {
		return fs.ErrPermission
	}
	name := hex.EncodeToString(id[:])
	dest := filepath.Join(d.out, name+ext)
	for i := 1; ; i++ {
		e = syncMove(tmp, dest)
		if e == nil {
			break
		}
		if !os.IsExist(e) || i > 100 {
			return e
		}
		if !privacyLocalPath(dest) || vaultHidden(dest) {
			return fs.ErrPermission
		}
		if digest, e := curationHash(ctx, dest); e == nil && bytes.Equal([]byte(digest), id[:]) {
			break
		}
		dest = filepath.Join(d.out, fmt.Sprintf("%s-%d%s", name, i, ext))
	}
	info, e := os.Stat(dest)
	if e != nil {
		return e
	}
	item := lanFile{path: dest, id: id, size: size, stamp: info.ModTime().UnixNano()}
	d.mu.Lock()
	d.byID[id] = item
	d.mu.Unlock()
	// A save can race delivery of directory notifications. Never replace
	// the accepted ID with an older idle cache on the next comparison.
	d.perf.revision++
	return nil
}

type lanJob struct {
	session  *lanshare.Session
	cancel   context.CancelFunc
	disk     *lanDisk
	network  lanshare.Binding
	refresh  chan struct{}
	note     atomic.Value
	added    atomic.Int64
	last     int64
	lastScan time.Time
}

var sharing *lanJob

func (j *lanJob) run(ctx context.Context) {
	defer j.cancel()
	defer j.session.Close()
	for ctx.Err() == nil {
		if !slices.Contains(lanshare.Bindings(), j.network) {
			return
		}
		j.note.Store("正在核对本机照片…")
		skipped, e := j.disk.scan(ctx)
		if e != nil && ctx.Err() == nil {
			j.note.Store("目录读取失败，请检查本机壁纸目录并重试")
		} else if e == nil {
			j.exchange20(ctx)
			base := j.added.Load()
			count := len(j.disk.List())
			first := true
			j.session.Pull(j.disk, func(p lanshare.Progress) {
				if first && p.Missing == 0 {
					j.disk.CanReceive(p)
				}
				first = false
				j.added.Store(base + int64(p.Added))
				j.note.Store(fmt.Sprintf("本机 %d 张  ·  已连接 %d 台  ·  本次新增 %d  ·  待接收 %d  ·  跳过 %d  ·  失败 %d", count+p.Added, p.Online, base+int64(p.Added), p.Missing, skipped, p.Failed))
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-j.session.Done():
			return
		case <-j.session.Joined():
		case <-j.refresh:
		case <-time.After(25 * time.Second):
		}
	}
}
func lanTick() {
	cloudTick20()
	lanHistoryTick(time.Now())
	refreshLANDetails()
	j := sharing
	if j == nil {
		tryLANAuto(time.Now())
		return
	}
	if privateMode() || vaultLocked() {
		closeLANShare()
		return
	}
	for _, root := range j.disk.dirs {
		if pathIndex(current.Directories, root) < 0 || vaultHidden(root) {
			lanAuto.paused = true
			stopLAN("共享的目录已解绑或移入私人空间")
			return
		}
	}
	select {
	case <-j.session.Done():
		stopLAN("共享已停止，请检查网络和隐私权限")
		return
	default:
	}
	if n := j.added.Load(); n != j.last && time.Since(j.lastScan) > 10*time.Second {
		j.last = n
		j.lastScan = time.Now()
		rescan()
	}
	if lanForm.h != 0 && !time.Now().Before(lanForm.nextPoll) {
		lanForm.nextPoll = time.Now().Add(time.Second)
		lanRefresh()
	}
}
func stopLAN(message string) {
	personalClose20()
	closeHub20()
	if j := sharing; j != nil {
		j.cancel()
		j.session.Close()
		sharing = nil
		if j.last != j.added.Load() && services && !privateMode() {
			rescan()
		}
	}
	lanForm.message = message
	lanRefresh()
}
func closeLANShare() {
	personalClose20()
	closeHub20()
	closeLANDetails()
	if sharing != nil {
		stopLAN("已停止共享")
	}
	if lanForm.h != 0 {
		user.NewProc("DestroyWindow").Call(lanForm.h)
	}
}
