package desktop

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"

	"photo-rotator/internal/photolab"
)

const photoLibraryDB = "photo-study-v1.sqlite3"

type photoRecord struct {
	Path, Digest, Error string
	EXIF                photolab.EXIF
	Vision              photolab.Vision
}
type photoProgress struct {
	Total, Done, Failed  int
	Paused, Running, All bool
	Error                string
}
type photoResult struct {
	photoRecord
	size, stamp int64
}

type photoService struct {
	base                  string
	ctx                   context.Context
	cancel                context.CancelFunc
	wake, done            chan struct{}
	mu                    sync.Mutex
	status                photoProgress
	start, pause, refresh bool
	urgent                []string
	inFlight              string
	results               map[string]photoResult
	report                photoReport
	excluded              []string
	favorites             []string
	// The worker is the sole owner of all fields below.
	db         *catDatabase
	summaries  map[string]photoSample
	catalog    *localCatalog
	generation uint64
	indexReady bool
	rows       []photoMember
	members    map[string]int
	list       []string
	job        photoProgress
	dirty      bool
}

// The UI thread owns the service pointer. The worker never reads the live
// privacy, playback or preferences structs.
var photoServiceUI *photoService

func photoLibraryResume() {
	if privateMode() || !vaultGalleryAllowed() || appBase == "" || photoServiceUI != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	l := &photoService{ctx: ctx, cancel: cancel, base: appBase, wake: make(chan struct{}, 1), done: make(chan struct{}), results: map[string]photoResult{}, favorites: slices.Clone(prefs.Favorites), excluded: slices.Clone(prefs.Excluded)}
	photoServiceUI = l
	go l.run()
}
func photoLibraryClose() {
	if l := photoServiceUI; l != nil {
		photoServiceUI = nil
		l.cancel()
		<-l.done
	}
}
func photoLibraryClear(base string) error {
	photoLibraryClose()
	if base == "" || !privacyLocalPath(base) {
		return errLocalOnly
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if err := removePrivateFile(filepath.Join(base, photoLibraryDB+suffix)); err != nil {
			return err
		}
	}
	return nil
}
func (l *photoService) signal() {
	select {
	case l.wake <- struct{}{}:
	default:
	}
}
func photoLibraryStatus() photoProgress {
	if l := photoServiceUI; l != nil && !privateMode() && vaultGalleryAllowed() {
		l.mu.Lock()
		defer l.mu.Unlock()
		return l.status
	}
	return photoProgress{}
}
func photoLibraryBatch(all bool) error {
	photoLibraryResume()
	l := photoServiceUI
	if l == nil || privateMode() || !vaultGalleryAllowed() {
		return errLocalOnly
	}
	if catalogLive.Load() == nil {
		return errors.New("图库尚未启动")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	select {
	case <-l.done:
		return errors.New("摄影数据库不可用")
	default:
	}
	l.status = photoProgress{All: all, Running: true}
	l.start = true
	l.pause = false
	l.favorites = slices.Clone(prefs.Favorites)
	l.excluded = slices.Clone(prefs.Excluded)
	l.signal()
	return nil
}
func photoLibraryPause(paused bool) {
	if l := photoServiceUI; l != nil && !privateMode() && vaultGalleryAllowed() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.status.Paused = paused
		l.pause = true
		l.signal()
	}
}
func photoLibraryRequest(path string) (photoRecord, bool) {
	bad := photoRecord{Path: path, Error: "照片不可用或受隐私保护"}
	if privateMode() || !vaultGalleryAllowed() || vaultHidden(path) || !photoFile(path) || !privacyLocalPath(path) {
		return bad, true
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
		return bad, true
	}
	photoLibraryResume()
	l := photoServiceUI
	if l == nil {
		return bad, true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if out, ok := l.results[path]; ok {
		if out.size == fi.Size() && out.stamp == fi.ModTime().UnixNano() {
			if sensitivePending(out.Digest) {
				return bad, true
			}
			return out.photoRecord, true
		}
		delete(l.results, path)
	}
	select {
	case <-l.done:
		bad.Error = "摄影数据库不可用"
		return bad, true
	default:
	}
	if path != l.inFlight && !slices.Contains(l.urgent, path) {
		if len(l.urgent) >= 12 {
			l.urgent = l.urgent[1:]
		}
		l.urgent = append(l.urgent, path)
		l.signal()
	}
	return photoRecord{}, false
}
func (l *photoService) fail() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.status = photoProgress{Error: "摄影数据库不可用，请检查本地存储"}
}
func (l *photoService) publish() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.start {
		if l.pause {
			l.job.Paused = l.status.Paused
		}
		l.status = l.job
	}
}
func (l *photoService) run() {
	defer close(l.done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if !localProtection.Load() || !privacyLocalPath(l.base) {
		l.fail()
		return
	}
	db, err := openCatDatabase(filepath.Join(l.base, photoLibraryDB))
	if err != nil {
		l.fail()
		return
	}
	defer db.close()
	if db.crypt == nil {
		l.fail()
		return
	}
	l.db = db
	token, err := initGraphics()
	if err != nil {
		l.fail()
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	if err = l.load(); err != nil {
		l.fail()
		return
	}
	l.publish()
	lastCatalog, lastReport := time.Time{}, time.Time{}
	var taste *tasteModel
	var vault *vaultIndex
	var sensitive *map[string]int
	rebuild := true
	// A running zero-length cursor is an accepted request waiting for the
	// initial catalog index. Persist this intent before replacing any batch.
	pending := l.job.Running && l.job.Total == 0
	for {
		l.mu.Lock()
		start, all, pause, paused, refresh := l.start, l.status.All, l.pause, l.status.Paused, l.refresh
		l.start, l.pause, l.refresh = false, false, false
		if n := len(l.urgent); n > 0 {
			l.inFlight = l.urgent[n-1]
			l.urgent = l.urgent[:n-1]
		}
		path := l.inFlight
		l.mu.Unlock()
		if start {
			pending = true
			l.job = photoProgress{All: all, Running: true}
			rebuild = true
		}
		if pause {
			l.job.Paused = paused
		}
		rebuild = rebuild || refresh
		if l.ctx.Err() != nil {
			if l.job.Running {
				_ = l.saveJob()
			}
			return
		}
		if pause || start {
			if err = l.saveJob(); err != nil {
				l.fail()
				return
			}
			l.publish()
		}
		if path != "" {
			out := l.analyze(path, "", true)
			l.mu.Lock()
			if len(l.results) >= 12 {
				clear(l.results)
			}
			l.results[path] = out
			l.inFlight = ""
			l.mu.Unlock()
			continue
		}
		if rebuild || time.Since(lastCatalog) > 2*time.Second {
			c := catalogLive.Load()
			t, v, s := activeTaste.Load(), vaultProtected.Load(), sensitiveFlags.Load()
			if rebuild || l.catalog != c || c != nil && l.generation != c.revision.Load() || taste != t || vault != v || sensitive != s {
				taste, vault, sensitive = t, v, s
				l.collect(c)
				l.dirty = true
			}
			lastCatalog = time.Now()
			rebuild = false
		}
		// collect can be interrupted before sorting its digest snapshot.
		// Never persist that partial snapshot over a waiting request.
		if l.ctx.Err() != nil {
			continue
		}
		ready := l.indexReady
		if pending && ready {
			l.list = nil
			for _, m := range l.rows {
				if l.job.All || m.liked {
					l.list = append(l.list, m.digest)
				}
			}
			l.job.Total = len(l.list)
			if len(l.list) == 0 {
				l.job.Running = false
				l.job.Error = "没有可分析的照片，请等待图库索引或添加收藏"
			}
			if err = l.saveBatch(); err != nil {
				l.fail()
				return
			}
			pending = false
			l.publish()
		}
		if l.dirty && (time.Since(lastReport) > 1800*time.Millisecond || !l.job.Running || l.job.Paused) {
			l.makeReport()
			lastReport = time.Now()
			l.dirty = false
		}
		rest := time.Second
		if ready && !pending && l.job.Running && !l.job.Paused {
			digest := l.list[l.job.Done]
			i, ok := l.members[digest]
			if !ok || vaultHidden(l.rows[i].path) || sensitivePending(digest) {
				l.job.Failed++
			} else if _, known := l.summaries[digest]; !known {
				out := l.analyze(l.rows[i].path, digest, false)
				if l.ctx.Err() != nil {
					continue
				}
				if out.Error != "" {
					l.job.Failed++
				}
			}
			l.job.Done++
			l.job.Running = l.job.Done < l.job.Total
			if !l.job.Running || l.job.Done%16 == 0 {
				if err = l.saveJob(); err != nil {
					l.fail()
					return
				}
			}
			if !l.job.Running {
				l.makeReport()
				l.dirty = false
			}
			l.publish()
			rest = []time.Duration{10, 45, 150}[productLimit()] * time.Millisecond
			if l.job.Running && l.job.Done < len(l.list) {
				if _, known := l.summaries[l.list[l.job.Done]]; known {
					continue
				}
			}
		}
		timer := time.NewTimer(rest)
		select {
		case <-l.ctx.Done():
		case <-l.wake:
		case <-timer.C:
		}
		timer.Stop()
	}
}

// Store only a digest snapshot for the authorized batch, and a separate
// cursor. A crash can replay up to 15 cache hits, never enroll new photos.
func (l *photoService) write(key string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return l.db.query("INSERT OR REPLACE INTO photos(path,item) VALUES (?,?)", nil, key, string(b))
}
func (l *photoService) read(key string, value any) error {
	var decode error
	err := l.db.query("SELECT item FROM photos WHERE path=?", func(s string) { decode = json.Unmarshal([]byte(s), value) }, key)
	return errors.Join(err, decode)
}
func (l *photoService) saveJob() error { return l.write("cursor", l.job) }
func (l *photoService) saveBatch() error {
	if err := l.db.query("BEGIN IMMEDIATE", nil); err != nil {
		return err
	}
	defer l.db.query("ROLLBACK", nil)
	if err := l.write("batch", l.list); err != nil {
		return err
	}
	if err := l.saveJob(); err != nil {
		return err
	}
	return l.db.query("COMMIT", nil)
}
func (l *photoService) load() error {
	if err := l.read("cursor", &l.job); err != nil {
		return err
	}
	if l.job.Running && l.job.Total != 0 {
		if err := l.read("batch", &l.list); err != nil {
			return err
		}
		if l.job.Done < 0 || l.job.Done >= len(l.list) || l.job.Total != len(l.list) {
			return errPrivateData
		}
	}
	if err := l.db.query("CREATE TABLE IF NOT EXISTS features(hash TEXT PRIMARY KEY,data TEXT NOT NULL) WITHOUT ROWID", nil); err != nil {
		return err
	}
	l.summaries = map[string]photoSample{}
	return l.db.query("SELECT data FROM features", func(s string) {
		var v photoSample
		if json.Unmarshal([]byte(s), &v) == nil && len(v.Digest) == 64 {
			l.summaries[v.Digest] = v
		}
	})
}

func (l *photoService) analyze(path, want string, full bool) photoResult {
	out := photoResult{photoRecord: photoRecord{Path: path, Error: "无法读取照片或照片已更改"}}
	resolved, err := shellImagePath(path)
	if err != nil || vaultHidden(resolved) || !privacyLocalPath(resolved) {
		return out
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return out
	}
	out.size, out.stamp = fi.Size(), fi.ModTime().UnixNano()
	raw, err := curationHash(l.ctx, resolved)
	if err != nil {
		return out
	}
	digest := hex.EncodeToString([]byte(raw))
	if want != "" && want != digest || sensitivePending(digest) || vaultHidden(path) {
		return out
	}
	out.Digest = digest
	if full {
		var v photolab.Vision
		if sample, ok := l.summaries[digest]; ok && l.read(digest, &v) == nil && v.Cols > 0 {
			out.EXIF, out.Vision, out.Error = sample.EXIF, v, ""
			return out
		}
	}
	file, err := os.Open(resolved)
	if err != nil {
		return out
	}
	out.EXIF, _ = photolab.ReadEXIF(file)
	file.Close()
	if l.ctx.Err() != nil {
		return out
	}
	thumb, _, _, err := catThumbnail(resolved)
	if err != nil {
		return out
	}
	out.Vision = photolab.Analyze(thumb)
	last, err := os.Stat(resolved)
	if err != nil || !os.SameFile(last, fi) || last.Size() != out.size || last.ModTime() != fi.ModTime() || vaultHidden(path) || sensitivePending(digest) || l.ctx.Err() != nil {
		return out
	}
	sample := photoSample{Digest: digest, EXIF: out.EXIF, Composition: out.Vision.Composition, Light: out.Vision.Light, Tone: out.Vision.Tone}
	b, err := json.Marshal(sample)
	if err != nil || l.db.query("INSERT OR REPLACE INTO features(hash,data) VALUES(?,?)", nil, digest, string(b)) != nil {
		out.Error = "无法保存摄影分析，请检查本地存储"
		return out
	}
	l.summaries[digest] = sample
	l.dirty = true
	// Keep large raster layers only for interactively opened photos. Batch
	// cache size is proportional to compact statistics, not bitmap dimensions.
	if full {
		if l.write(digest, out.Vision) != nil {
			out.Error = "无法保存摄影分析"
			return out
		}
	}
	out.Error = ""
	return out
}
