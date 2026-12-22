package desktop

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

type catFile struct {
	path               string
	size, stamp, added int64
}

type localCatalog struct {
	mu               sync.RWMutex
	db               *catDatabase
	thumbs           string
	thumbKey         *indexCipher
	upgradeDone      chan struct{}
	upgradeFailed    atomic.Bool
	dirs             []string
	rows             map[string]*catalogRow
	paths            []string
	favorites        map[string]bool
	model            catModel
	progress         string
	lastError        error
	generation       atomic.Uint64
	paused, canceled atomic.Bool
	throttle         atomic.Int32
	indexed, total   int
	curated          map[string]int
	revision         atomic.Uint64
	scan, stop, done chan struct{}
}

var (
	catalogLive      atomic.Pointer[localCatalog]
	catalogLifecycle sync.Mutex
)

func catKey(path string) string { return strings.ToLower(filepath.Clean(path)) }
func catalogStart(base string, dirs []string) error {
	catalogLifecycle.Lock()
	defer catalogLifecycle.Unlock()
	if catalogLive.Load() != nil {
		return errors.New("图库已启动")
	}
	if base == "" {
		return errors.New("图库缓存位置为空")
	}
	base, err := filepath.Abs(base)
	if err != nil {
		return err
	}
	c := &localCatalog{
		thumbs: filepath.Join(base, "thumbs-v1"), dirs: slices.Clone(dirs),
		rows: make(map[string]*catalogRow), favorites: make(map[string]bool),
		scan: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}),
		progress: "正在准备图库",
	}
	if err = os.MkdirAll(c.thumbs, 0755); err != nil {
		return err
	}
	if c.db, err = openCatDatabase(filepath.Join(base, "catalog.sqlite3")); err != nil {
		return err
	}
	if err = c.db.read(c.rows); err != nil {
		c.db.close()
		return err
	}
	c.thumbKey = c.db.crypt
	if c.thumbKey != nil {
		c.upgradeDone = make(chan struct{})
		go c.upgradeCache(base)
	}
	catalogLive.Store(c)
	go c.run()
	return nil
}

func catalogStop() {
	catalogLifecycle.Lock()
	defer catalogLifecycle.Unlock()
	c := catalogLive.Swap(nil)
	if c == nil {
		return
	}
	close(c.stop)
	<-c.done
	if c.upgradeDone != nil {
		<-c.upgradeDone
	}
	c.mu.Lock()
	c.db.close()
	c.db = nil
	c.mu.Unlock()
}

func catalogScan(dirs []string) {
	c := catalogLive.Load()
	if c == nil {
		return
	}
	c.mu.Lock()
	c.canceled.Store(false)
	c.paused.Store(false)
	if !slices.Equal(c.dirs, dirs) {
		c.dirs = slices.Clone(dirs)
		c.generation.Add(1)
	}
	c.mu.Unlock()
	select {
	case c.scan <- struct{}{}:
	default:
	}
}

func catalogRevision() uint64 {
	if c := catalogLive.Load(); c != nil {
		return c.revision.Load()
	}
	return 0
}

func catalogProgress() string {
	c := catalogLive.Load()
	if c == nil {
		return "图库未启动"
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.lastError != nil {
		return c.progress + " · " + c.lastError.Error()
	}
	return c.progress
}

func catItem(row *catalogRow) CatalogItem {
	item := row.CatalogItem
	item.Tags = slices.Clone(item.Tags)
	item.AutoTags = slices.Clone(item.AutoTags)
	return item
}

func catalogItems() []CatalogItem {
	c := catalogLive.Load()
	if c == nil {
		return nil
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]CatalogItem, 0, len(c.paths))
	now := time.Now()
	for _, key := range c.paths {
		row := c.rows[key]
		if row == nil || vaultHidden(row.Path) {
			continue
		}
		v := catItem(row)
		v.Score = albumRank(row, now)
		out = append(out, v)
	}
	return out
}

func catalogLookup(path string) (CatalogItem, bool) {
	if vaultHidden(path) {
		return CatalogItem{}, false
	}
	c := catalogLive.Load()
	if c == nil {
		return CatalogItem{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r, ok := c.rows[catKey(path)]
	if !ok {
		return CatalogItem{}, false
	}
	item := catItem(r)
	item.Score, item.Recommendation = recommendation(r, time.Now())
	return item, true
}

func catalogOrder(paths []string, recommended bool) []string {
	c := catalogLive.Load()
	if c == nil {
		return slices.Clone(paths)
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return catRank(paths, c.rows, recommended, time.Now().Unix())
}

func catalogPlayed(paths []string) {
	c := catalogLive.Load()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return
	}
	now := time.Now().Unix()
	for _, path := range uniquePaths(paths) {
		if !filepath.IsAbs(path) || vaultHidden(path) {
			continue
		}
		k := catKey(path)
		r := c.rows[k]
		if r == nil {
			r = &catalogRow{CatalogItem: CatalogItem{Path: path}}
			c.rows[k] = r
		}
		r.Plays++
		r.LastPlayed = now
		if err := c.db.save(r); err != nil {
			c.lastError = err
		}
	}
	c.revision.Add(1)
}

func catalogTags(path string, tags []string) error {
	c := catalogLive.Load()
	if c == nil {
		return errors.New("图库未启动")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return errors.New("图库已停止")
	}
	r := c.rows[catKey(path)]
	if r == nil {
		return errors.New("文件尚未加入图库")
	}
	var normalized []string
	seen := map[string]bool{}
	for _, tag := range tags {
		t := strings.TrimSpace(tag)
		k := strings.ToLower(t)
		if t == "" || seen[k] {
			continue
		}
		if strings.ContainsRune(t, 0) || len([]rune(t)) > 64 {
			return errors.New("每个标签最多 64 个字符")
		}
		seen[k] = true
		normalized = append(normalized, t)
	}
	if len(normalized) > 32 {
		return errors.New("每张图片最多 32 个标签")
	}
	old := r.Tags
	r.Tags = normalized
	if err := c.db.save(r); err != nil {
		r.Tags = old
		return err
	}
	c.rebuild(false)
	return nil
}

func catalogFavorites(paths []string) {
	aiExclusions(prefs.Excluded)
	c := catalogLive.Load()
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.favorites = make(map[string]bool, len(paths))
	for _, path := range paths {
		c.favorites[catKey(path)] = true
	}
	c.rebuild(false)
}

// Caller holds c.mu. Inference only reads the active set, never orphaned
// records left in the database by unplugged drives.
func (c *localCatalog) rebuild(duplicateCheck bool) {
	var m catModel
	set := make([]*catalogRow, 0, len(c.paths))
	for _, k := range c.paths {
		r := c.rows[k]
		if r.Broken || r.Digest == "" {
			continue
		}
		set = append(set, r)
		if len(r.Tags) > 0 {
			m.labels = append(m.labels, r)
		}
		if c.favorites[k] {
			m.likes = append(m.likes, r)
		}
	}
	m.labels, m.likes = catSamples(m.labels), catSamples(m.likes)
	c.model = m
	if duplicateCheck {
		aiNewPhotos.Store(true)
		catDuplicates(set)
	}
	for _, r := range set {
		m.learn(r)
	}
	c.revision.Add(1)
}

func (c *localCatalog) changed(gen uint64) bool {
	select {
	case <-c.stop:
		return true
	default:
		return c.canceled.Load() || gen != c.generation.Load()
	}
}

func (c *localCatalog) walk(dirs []string, gen uint64) []catFile {
	seen := map[string]bool{}
	list := []catFile{}
	cache := catKey(c.thumbs)
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) || privateInput(dir) != nil {
			continue
		}
		_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if !c.waitIndex(gen, false) {
				return fs.SkipAll
			}
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if privateInput(path) != nil || vaultHidden(path) || catKey(path) == cache || strings.EqualFold(d.Name(), ".WallpaperFlow-Recycle") {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || !photoFile(path) || vaultHidden(path) || !privacyLocalEntry(d) {
				return nil
			}
			key := catKey(path)
			if seen[key] {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			added := info.ModTime().Unix()
			if data, ok := info.Sys().(*syscall.Win32FileAttributeData); ok {
				added = data.CreationTime.Nanoseconds() / 1e9
			}
			list = append(list, catFile{path, info.Size(), info.ModTime().UnixNano(), added})
			seen[key] = true
			return nil
		})
	}
	return list
}

func (c *localCatalog) pass(dirs []string, gen uint64) {
	files := c.walk(dirs, gen)
	if c.changed(gen) {
		return
	}
	// Check cache availability in one directory pass outside the UI lock.
	// Do not trust absolute thumbnail paths stored on another machine.
	entries, cacheErr := os.ReadDir(c.thumbs)
	thumbs := make(map[string]bool, len(entries))
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".jpg") {
			continue
		}
		if info, err := e.Info(); err == nil && info.Size() > 0 {
			thumbs[strings.TrimSuffix(e.Name(), ".jpg")] = true
		}
	}
	if c.changed(gen) {
		return
	}
	var jobs []catFile
	newPaths := map[string]bool{}
	c.mu.Lock()
	c.lastError = cacheErr
	paths := make([]string, 0, len(files))
	c.curated = make(map[string]int)
	for _, f := range files {
		if vaultHidden(f.path) {
			continue
		}
		k := catKey(f.path)
		for p := filepath.Dir(k); p != filepath.Dir(p); p = filepath.Dir(p) {
			if filepath.Base(p) == "甄选" {
				c.curated[p]++
			}
		}
		r := c.rows[k]
		if r != nil && r.Version == catVersion && f.stamp == r.Stamp && f.size == r.Size {
			r.Added = f.added
			if r.Broken {
				paths = append(paths, k)
				continue
			}
			if len(r.Digest) == 64 && !thumbs[r.Digest] && performance.Load() != nil {
				r.Thumb = r.Path
				paths = append(paths, k)
				continue
			}
			if len(r.Digest) == 64 && thumbs[r.Digest] {
				r.Thumb = filepath.Join(c.thumbs, r.Digest+".jpg")
				paths = append(paths, k)
				continue
			}
		}
		next := &catalogRow{CatalogItem: CatalogItem{Path: f.path, Size: f.size, Added: f.added, Modified: f.stamp / 1e9, Category: "待识别"}}
		if r != nil {
			next.Ingested95 = r.Ingested95
			next.Plays, next.LastPlayed, next.Tags = r.Plays, r.LastPlayed, r.Tags
			next.editDigest, next.FacetEdits = r.Digest, r.FacetEdits
			if r.editDigest != "" {
				next.editDigest = r.editDigest
			}
			next.Feedback, next.Snooze = r.Feedback, r.Snooze
		}
		if r == nil {
			newPaths[k] = true
		}
		c.rows[k] = next
		paths = append(paths, k)
		jobs = append(jobs, f)
	}
	changed := len(jobs) > 0 || !slices.Equal(c.paths, paths) || c.revision.Load() == 0
	c.paths = paths
	if changed {
		c.rebuild(true)
	}
	c.progress = fmt.Sprintf("已索引 %d / %d", len(files)-len(jobs), len(files))
	c.indexed, c.total = len(files)-len(jobs), len(files)
	c.mu.Unlock()
	if len(jobs) == 0 {
		return
	}
	var workers sync.WaitGroup
	var next atomic.Int64
	processed := 0
	workersMax := 2
	if productLimit() > 0 {
		workersMax = 1
	}
	for range min(workersMax, len(jobs)) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for c.waitIndex(gen, true) {
				i := int(next.Add(1)) - 1
				if i >= len(jobs) {
					return
				}
				f := jobs[i]
				built, err := catBuild(c.thumbs, f)
				// A writer may still be copying a large image. Never publish a digest
				// paired with pixels from a newer file. The watch retries changed files.
				if err == nil {
					if info, e := os.Stat(f.path); e != nil || info.Size() != f.size || info.ModTime().UnixNano() != f.stamp {
						continue
					}
				}
				if c.changed(gen) {
					return
				}
				c.mu.Lock()
				k := catKey(f.path)
				if c.rows[k] == nil || vaultHidden(f.path) || c.changed(gen) {
					c.mu.Unlock()
					return
				}
				if err != nil {
					c.lastError = err
					c.rows[k].Category = "暂不可用"
					c.rows[k].Broken = true
				} else {
					old := c.rows[k]
					built.Ingested95 = old.Ingested95
					if built.Digest != "" && built.Digest != old.editDigest {
						built.Ingested95 = time.Now().UnixNano()
					}
					built.Feedback, built.Snooze = old.Feedback, old.Snooze
					if built.Digest != "" && built.Digest == old.editDigest {
						built.FacetEdits = old.FacetEdits
					}
					built.Plays, built.LastPlayed, built.Tags = old.Plays, old.LastPlayed, old.Tags
					c.rows[k] = &built
					if err := c.db.save(&built); err != nil {
						c.lastError = err
					}
					c.model.learn(&built)
				}
				processed++
				c.indexed++
				c.progress = fmt.Sprintf("已索引 %d / %d", len(files)-len(jobs)+processed, len(files))
				c.revision.Add(1)
				c.mu.Unlock()
			}
		}()
	}
	workers.Wait()
	c.reconcileMoves(dirs, gen, newPaths)
	c.mu.Lock()
	c.rebuild(true)
	aiNewPhotos.Store(true)
	c.mu.Unlock()
}

type catWatches []windows.Handle

func (w *catWatches) close() {
	for _, h := range *w {
		windows.FindCloseChangeNotification(h)
	}
	*w = nil
}
func (w *catWatches) start(dirs []string) {
	w.close()
	for _, dir := range dirs {
		if !filepath.IsAbs(dir) || privateInput(dir) != nil {
			continue
		}
		h, err := windows.FindFirstChangeNotification(dir, true, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME|windows.FILE_NOTIFY_CHANGE_SIZE|windows.FILE_NOTIFY_CHANGE_LAST_WRITE)
		if err == nil {
			*w = append(*w, h)
		}
	}
}
func (w catWatches) changed() bool {
	notify := false
	for _, h := range w {
		if result, err := windows.WaitForSingleObject(h, 0); err == nil && result == windows.WAIT_OBJECT_0 {
			notify = true
			windows.FindNextChangeNotification(h)
		}
	}
	return notify
}

func (c *localCatalog) run() {
	defer close(c.done)
	token, err := initGraphics()
	if err != nil {
		c.mu.Lock()
		c.lastError = err
		c.mu.Unlock()
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	var watches catWatches
	defer watches.close()
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	// Reconcile periodically for network drives and folders missing at startup.
	reconcile := time.NewTicker(3 * time.Minute)
	defer reconcile.Stop()
	roots := time.NewTicker(rootPoll)
	defer roots.Stop()
	var state string
	restart := true
	for {
		c.mu.RLock()
		dirs := slices.Clone(c.dirs)
		gen := c.generation.Load()
		c.mu.RUnlock()
		if restart {
			state = c.rootState(dirs)
			watches.start(dirs)
			restart = false
		}
		c.pass(dirs, gen)
	wait:
		for {
			select {
			case <-c.stop:
				return
			case <-c.scan:
				restart = true
				break wait
			case <-roots.C:
				if state != c.rootState(dirs) {
					restart = true
					break wait
				}
			case <-reconcile.C:
				restart = true
				break wait
			case <-tick.C:
				if watches.changed() {
					break wait
				}
			}
		}
	}
}
