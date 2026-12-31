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

	"photo-rotator/internal/lanshare"
)

type lanFile struct {
	path        string
	id          lanshare.ID
	size, stamp int64
}
type lanDisk struct {
	dirs  []string
	out   string
	mu    sync.RWMutex
	byID  map[lanshare.ID]lanFile
	cache map[string]lanFile
}

func lanNewDisk(dirs []string) *lanDisk {
	return &lanDisk{dirs: slices.Clone(dirs), out: filepath.Join(dirs[0], "局域网同享"), byID: make(map[lanshare.ID]lanFile)}
}
func lanSensitive(id lanshare.ID) bool { return sensitivePending(hex.EncodeToString(id[:])) }

// Keep the file map private. A peer can request only an existing digest,
// and never supplies either an input path or a destination filename.
func (d *lanDisk) List() []lanshare.ID {
	d.mu.RLock()
	defer d.mu.RUnlock()
	ids := make([]lanshare.ID, 0, len(d.byID))
	for id, f := range d.byID {
		if !vaultHidden(f.path) && !lanSensitive(id) {
			ids = append(ids, id)
		}
	}
	return ids
}
func (d *lanDisk) Has(id lanshare.ID) bool {
	d.mu.RLock()
	defer d.mu.RUnlock()
	_, ok := d.byID[id]
	return ok || lanSensitive(id)
}
func (d *lanDisk) Open(ctx context.Context, id lanshare.ID) (io.ReadCloser, string, int64, error) {
	d.mu.RLock()
	f, ok := d.byID[id]
	d.mu.RUnlock()
	if !ok || ctx.Err() != nil || vaultHidden(f.path) || lanSensitive(id) || !privacyLocalPath(f.path) {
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

// One worker owns cache and Save. Concurrent HTTP handlers only read byID.
func (d *lanDisk) scan(ctx context.Context) (int, error) {
	next := make(map[string]lanFile)
	files := make(map[lanshare.ID]lanFile)
	skipped := 0
	for _, root := range d.dirs {
		if !privacyLocalPath(root) || vaultHidden(root) {
			return 0, errLocalOnly
		}
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, e error) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if e != nil {
				return e
			}
			if entry.IsDir() {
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
				digest, e := curationHash(ctx, path)
				if e != nil {
					skipped++
					return nil
				}
				copy(f.id[:], digest)
			}
			next[key] = f
			if lanSensitive(f.id) {
				skipped++
				return nil
			}
			files[f.id] = f
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	d.cache = next
	d.mu.Lock()
	d.byID = files
	d.mu.Unlock()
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
	if ctx.Err() != nil || size < 12 || size > lanshare.MaxBytes || !privacyLocalPath(d.out) || vaultHidden(d.out) || lanSensitive(id) {
		return fs.ErrPermission
	}
	if d.Has(id) {
		return nil
	}
	var head [12]byte
	if _, e := io.ReadFull(r, head[:]); e != nil || !lanFormat(ext, head[:]) {
		return fs.ErrInvalid
	}
	if e := os.MkdirAll(d.out, 0700); e != nil {
		return e
	}
	if e := syncParents(d.out); e != nil {
		return e
	}
	f, e := os.CreateTemp(d.out, ".lan-*.tmp")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	h := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, h), io.LimitReader(io.MultiReader(bytes.NewReader(head[:]), r), size+1))
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if n != size || !bytes.Equal(h.Sum(nil), id[:]) {
		return errors.New("图片校验失败")
	}
	if ctx.Err() != nil || vaultHidden(d.out) || !privacyLocalPath(d.out) || lanSensitive(id) {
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
		if digest, e := curationHash(ctx, dest); e == nil && bytes.Equal([]byte(digest), id[:]) {
			return nil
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
			base := j.added.Load()
			count := len(j.disk.List())
			j.session.Pull(j.disk, func(p lanshare.Progress) {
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
	lanRefresh()
}
func stopLAN(message string) {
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
	if sharing != nil {
		stopLAN("已停止共享")
	}
	if lanForm.h != 0 {
		user.NewProc("DestroyWindow").Call(lanForm.h)
	}
}
