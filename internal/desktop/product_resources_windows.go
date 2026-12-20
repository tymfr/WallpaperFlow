package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The UI publishes immutable policy snapshots. Catalog, curation and inference
// workers only read these snapshots and never touch native window state.
type productPolicy struct {
	Mode, CacheMiB, BackupHours, Keep   int
	LowEffects, Check, Download, Silent bool
}

var performance atomic.Pointer[productPolicy]
var defaultPolicy = productPolicy{Mode: 1, CacheMiB: 1024, BackupHours: 24, Keep: 14}

func (p productPolicy) valid() bool {
	return p.Mode >= 0 && p.Mode <= 3 && slices.Contains(cacheSizes, p.CacheMiB) && slices.Contains(backupIntervals, p.BackupHours) && slices.Contains(backupRetention, p.Keep)
}

var cacheSizes = []int{128, 256, 512, 1024, 2048, 4096}
var backupIntervals = []int{0, 1, 6, 24, 168}
var backupRetention = []int{7, 14, 30}

func productMode() int {
	if sceneEconomyActive() {
		return 0
	}
	if p := performance.Load(); p != nil {
		return p.Mode
	}
	return 1
}
func productLowEffects() bool {
	p := performance.Load()
	return productBusy() || sceneEconomyActive() || p != nil && (p.LowEffects || p.Mode == 0)
}
func productRenderBudget() int64 {
	if p := performance.Load(); p != nil {
		return min(256, int64(p.CacheMiB)/4) << 20
	}
	return 256 << 20
}
func productLimit() int32 {
	if productBusy() || sceneEconomyActive() {
		return 2
	}
	if p := performance.Load(); p != nil {
		return [4]int32{2, 1, 0, 0}[p.Mode]
	}
	return 0
}
func productAIWait(ctx context.Context, durations ...time.Duration) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	cost := 100 * time.Millisecond
	if len(durations) > 0 {
		cost = durations[0]
	}
	rest := time.Duration(0)
	switch productMode() {
	case 0:
		rest = min(3*time.Second, max(400*time.Millisecond, cost*4))
	case 1:
		if aiStatus().Economy {
			rest = min(1800*time.Millisecond, max(100*time.Millisecond, cost*5/2))
		}
	case 2:
		rest = min(600*time.Millisecond, max(30*time.Millisecond, cost/2))
	}
	if rest == 0 {
		return nil
	}
	timer := time.NewTimer(rest)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type usageSample struct {
	at     time.Time
	ticks  uint64
	memory uintptr
	cpu    float64
}

// Called on the UI thread only when the main window is hidden. Return
// unused Go pages once, outside the window procedure, and rate-limit rapid
// hide/show gestures. When idle, also let Windows reclaim cold code and
// mapped pages once per transition. This does not lower the process limit.
var panelReclaiming atomic.Bool
var lastPanelReclaim time.Time
var trimHiddenPanel = windows.NewLazySystemDLL("psapi.dll").NewProc("EmptyWorkingSet")

func reclaimPanelMemory() {
	if time.Since(lastPanelReclaim) < 30*time.Second || jobs.worker != nil || !panelReclaiming.CompareAndSwap(false, true) {
		return
	}
	lastPanelReclaim = time.Now()
	panel := mainWindow
	idle := panel != 0 && !mini.active && !aiStatus().Running && gallery.window == 0 && aiDeskWindow() == 0
	go func() {
		defer panelReclaiming.Store(false)
		debug.FreeOSMemory()
		if idle && sampleUsage(usageSample{}).memory > 36<<20 {
			visible, _, _ := user.NewProc("IsWindowVisible").Call(panel)
			if visible == 0 && trimHiddenPanel.Find() == nil {
				trimHiddenPanel.Call(uintptr(windows.CurrentProcess()))
			}
		}
	}()
}

var processMemory = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

func sampleUsage(last usageSample) usageSample {
	var s usageSample
	p := windows.CurrentProcess()
	var c struct {
		Size, Faults  uint32
		Peak, Working uintptr
		Other         [6]uintptr
	}
	c.Size = uint32(unsafe.Sizeof(c))
	if ok, _, _ := processMemory.Call(uintptr(p), uintptr(unsafe.Pointer(&c)), uintptr(c.Size)); ok != 0 {
		s.memory = c.Working
	}
	var start, exit, k, u windows.Filetime
	if windows.GetProcessTimes(p, &start, &exit, &k, &u) == nil {
		s.at = time.Now()
		ticks := func(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }
		s.ticks = ticks(k) + ticks(u)
		if !last.at.IsZero() && s.at.After(last.at) && s.ticks >= last.ticks {
			s.cpu = min(100, 10000*float64(s.ticks-last.ticks)/float64(s.at.Sub(last.at))/float64(runtime.NumCPU()))
		}
	}
	return s
}

type cacheTotals struct{ Thumbs, Wall, Models, Features, Removed int64 }
type cachedThumb struct {
	file     string
	size     int64
	modified time.Time
}

func safeFolder(dir string) error {
	st, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return errors.New("缓存目录不可用。")
	}
	attrs, err := windows.GetFileAttributes(wide(dir))
	if err != nil {
		return err
	}
	if attrs&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return errors.New("跳过重解析目录。")
	}
	return nil
}
func cacheFiles(ready func() error, dir string, models bool, visit func(os.FileInfo)) error {
	if err := ready(); err != nil {
		return err
	}
	if err := safeFolder(dir); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	for {
		if err := ready(); err != nil {
			return err
		}
		entries, err := f.ReadDir(64)
		if err != nil && err != io.EOF {
			return err
		}
		for _, entry := range entries {
			if models && entry.IsDir() {
				if e := cacheFiles(ready, filepath.Join(dir, entry.Name()), false, visit); e != nil {
					return e
				}
				continue
			}
			if !entry.Type().IsRegular() {
				continue
			}
			if v, e := entry.Info(); e == nil && v.Mode().IsRegular() {
				visit(v)
			}
		}
		if err == io.EOF {
			return nil
		}
	}
}

// Only evict content-addressed thumbnails. A removed thumbnail switches to
// lazy decoding from its source without invalidating AI marks or user tags.
func measureCaches(ctx context.Context, base string, budget int64, c *localCatalog) (out cacheTotals, err error) {
	// Explicit thumbnail cleanup is a user action, not scheduled maintenance.
	ready := ctx.Err
	if budget > 0 {
		ready = func() error { return waitMaintenance(ctx) }
	}
	if err = ready(); err != nil {
		return
	}
	dir := filepath.Join(base, "thumbs-v1")
	if err = safeFolder(base); err != nil {
		return
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if st, e := os.Lstat(filepath.Join(base, "ai-features.sqlite3"+suffix)); e == nil && st.Mode().IsRegular() {
			out.Features += st.Size()
		}
	}
	if err = cacheFiles(ready, filepath.Join(base, "models"), true, func(v os.FileInfo) { out.Models += v.Size() }); err != nil {
		return
	}
	if err = cacheFiles(ready, filepath.Join(base, "render"), false, func(v os.FileInfo) { out.Wall += v.Size() }); err != nil {
		return
	}
	var thumbs []cachedThumb
	err = cacheFiles(ready, dir, false, func(v os.FileInfo) {
		n := v.Name()
		if len(n) != 68 || !strings.HasSuffix(n, ".jpg") || strings.Trim(n[:64], "0123456789abcdef") != "" {
			return
		}
		out.Thumbs += v.Size()
		thumbs = append(thumbs, cachedThumb{n, v.Size(), v.ModTime()})
	})
	if err != nil || out.Thumbs+out.Wall <= budget {
		return
	}
	slices.SortFunc(thumbs, func(a, b cachedThumb) int { return a.modified.Compare(b.modified) })
	removed := map[string]bool{}
	defer func() {
		if c == nil || len(removed) == 0 {
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		for _, r := range c.rows {
			if r != nil && removed[r.Thumb] {
				r.Thumb = r.Path
			}
		}
		c.revision.Add(1)
	}()
	for i, t := range thumbs {
		if out.Thumbs+out.Wall <= budget {
			break
		}
		if e := ready(); e != nil {
			return out, e
		}
		if i%64 == 0 {
			if e := safeFolder(dir); e != nil {
				return out, e
			}
		}
		path := filepath.Join(dir, t.file)
		if st, e := os.Lstat(path); e != nil || !st.Mode().IsRegular() || st.Size() != t.size || !st.ModTime().Equal(t.modified) {
			continue
		}
		if e := os.Remove(path); e != nil {
			if !os.IsNotExist(e) {
				err = e
			}
			continue
		}
		removed[path] = true
		out.Removed += t.size
		out.Thumbs -= t.size
	}
	return
}
func mib(n int64) string { return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20)) }
