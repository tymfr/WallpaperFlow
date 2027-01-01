package desktop

import (
	"context"
	"os"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"photo-rotator/internal/lanshare"
)

// A partial is reachable only through the open handle created by this disk
// in this sharing session. Never append to a file found by name on disk.
type lanPartial struct {
	file   *os.File
	offset int64
	stop   func() bool
}
type lanPerformance struct {
	// Serialize the commit point, not the network copy, with recycle changes.
	visibility       sync.Mutex
	revision         uint64
	applied          uint64
	restored         map[lanshare.ID]bool
	watchMu          sync.Mutex
	watches          []windows.Handle
	stopWatch        func() bool
	rescan           time.Time
	parts            sync.Mutex
	pending          map[lanshare.ID]*lanPartial
	mu               sync.Mutex
	manual           bool
	limit            int64
	next, powerCheck time.Time
	battery          bool
}

func (d *lanDisk) RecordFailure(row lanshare.Transfer) { d.RecordTransfer(row) }
func (d *lanDisk) setLANSpeed(mib int, eco bool) {
	p := &d.perf
	p.mu.Lock()
	defer p.mu.Unlock()
	p.limit = int64(min(1024, max(0, mib))) << 20
	p.manual = !eco
	p.next = time.Time{}
}
func (p *lanPerformance) lowImpactLocked(now time.Time) bool {
	if p.manual {
		return false
	}
	if productBusyReason() != "" {
		return true
	}
	if now.After(p.powerCheck) {
		var b struct {
			Line, Flags, Percent, Saver byte
			Remaining, Max              uint32
		}
		ok, _, _ := kernel.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&b)))
		p.battery = ok != 0 && (b.Line == 0 && b.Flags&128 == 0 || b.Saver == 1)
		p.powerCheck = now.Add(10 * time.Second)
	}
	return p.battery
}
func (d *lanDisk) lowImpact() bool {
	p := &d.perf
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.lowImpactLocked(time.Now())
}
func (d *lanDisk) Parallelism() int {
	if d.lowImpact() {
		return 1
	}
	return 3
}

// The slot timeline is shared by all inbound and outbound image streams.
// Waiting must not hold any file-map or policy lock.
func (d *lanDisk) Throttle(ctx context.Context, n int) error {
	p := &d.perf
	p.mu.Lock()
	now := time.Now()
	limit := p.limit
	if p.lowImpactLocked(now) && (limit == 0 || limit > 1<<20) {
		limit = 1 << 20
	}
	if limit <= 0 || n <= 0 {
		p.mu.Unlock()
		return ctx.Err()
	}
	if p.next.Before(now) {
		p.next = now
	}
	wait := p.next.Sub(now)
	p.next = p.next.Add(time.Duration(int64(n) * int64(time.Second) / limit))
	p.mu.Unlock()
	if wait <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
		return ctx.Err()
	case <-ctx.Done():
		return ctx.Err()
	}
}
func dropLANPart(f *os.File) {
	f.Close()
	if privacyLocalPath(f.Name()) {
		_ = os.Remove(f.Name())
	}
}
func (d *lanDisk) Offset(id lanshare.ID) int64 {
	p := &d.perf
	p.parts.Lock()
	defer p.parts.Unlock()
	if part := p.pending[id]; part != nil {
		return part.offset
	}
	return 0
}
func (d *lanDisk) takePart(id lanshare.ID) *os.File {
	p := &d.perf
	p.parts.Lock()
	defer p.parts.Unlock()
	if part := p.pending[id]; part != nil {
		delete(p.pending, id)
		part.stop()
		return part.file
	}
	return nil
}
func (d *lanDisk) keepPart(ctx context.Context, id lanshare.ID, f *os.File, offset, size int64) bool {
	p := &d.perf
	p.parts.Lock()
	defer p.parts.Unlock()
	if ctx.Err() != nil || p.pending[id] != nil || len(p.pending) >= 4 || offset >= size {
		return false
	}
	if p.pending == nil {
		p.pending = make(map[lanshare.ID]*lanPartial)
	}
	part := &lanPartial{file: f, offset: offset}
	p.pending[id] = part
	// Expire unattended partials even if the peer goes away permanently.
	life, cancel := context.WithTimeout(ctx, 30*time.Minute)
	stop := context.AfterFunc(life, func() {
		defer cancel()
		p.parts.Lock()
		own := p.pending[id] == part
		if own {
			delete(p.pending, id)
		}
		p.parts.Unlock()
		if own {
			dropLANPart(f)
		}
	})
	part.stop = func() bool { stopped := stop(); cancel(); return stopped }
	return true
}

// Watch the selected roots only. Re-enumerate on any change (including file
// attributes used for privacy checks), notification failure, or a periodic
// safety sweep. Do not reuse a snapshot from an inaccessible root.
func (d *lanDisk) reuseScan(ctx context.Context) bool {
	if ctx.Done() == nil || ctx.Err() != nil || len(d.dirs) == 0 {
		return false
	}
	p := &d.perf
	p.watchMu.Lock()
	defer p.watchMu.Unlock()
	unchanged := time.Now().Before(p.rescan) && d.unavailable == 0 && len(p.watches) == len(d.dirs)
	for _, dir := range d.dirs {
		if !lanAvailable(dir) {
			p.closeWatch()
			return false
		}
	}
	if len(p.watches) != len(d.dirs) {
		p.closeWatch()
		for _, dir := range d.dirs {
			h, e := windows.FindFirstChangeNotification(dir, true, windows.FILE_NOTIFY_CHANGE_FILE_NAME|windows.FILE_NOTIFY_CHANGE_DIR_NAME|windows.FILE_NOTIFY_CHANGE_SIZE|windows.FILE_NOTIFY_CHANGE_LAST_WRITE|windows.FILE_NOTIFY_CHANGE_ATTRIBUTES)
			if e != nil {
				p.closeWatch()
				return false
			}
			p.watches = append(p.watches, h)
		}
		p.stopWatch = context.AfterFunc(ctx, func() { p.watchMu.Lock(); defer p.watchMu.Unlock(); p.closeWatch() })
	}
	for _, h := range p.watches {
		result, e := windows.WaitForSingleObject(h, 0)
		if e != nil {
			p.closeWatch()
			return false
		}
		if result == windows.WAIT_OBJECT_0 {
			unchanged = false
			if windows.FindNextChangeNotification(h) != nil {
				p.closeWatch()
				return false
			}
		}
	}
	return unchanged && d.cache != nil
}
func (p *lanPerformance) closeWatch() {
	for _, h := range p.watches {
		windows.FindCloseChangeNotification(h)
	}
	p.watches = nil
	if p.stopWatch != nil {
		p.stopWatch()
		p.stopWatch = nil
	}
}

// A system battery is a hint, not a hardware identifier. Don't share the
// model, serial, charging state, power level or other hardware data.
func localKind20() string {
	var b struct {
		Line, Flags, Percent, Saver byte
		Remaining, Max              uint32
	}
	ok, _, _ := kernel.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&b)))
	if ok == 0 || b.Flags == 255 {
		return ""
	}
	if b.Flags&128 != 0 {
		return "desktop"
	}
	if b.Percent <= 100 {
		return "laptop"
	}
	return ""
}

func (d *lanDisk) markChange20(id lanshare.ID, bin bool) func() {
	p := &d.perf
	p.visibility.Lock()
	p.revision++
	if p.restored == nil {
		p.restored = make(map[lanshare.ID]bool)
	}
	if bin {
		delete(p.restored, id)
	} else {
		p.restored[id] = true
	}
	if f := d.takePart(id); f != nil {
		dropLANPart(f)
	}
	return p.visibility.Unlock
}
func (d *lanDisk) installScan20(files map[lanshare.ID]lanFile, version uint64) {
	p := &d.perf
	p.visibility.Lock()
	defer p.visibility.Unlock()
	if p.revision != version {
		// Do not publish a stale map over an in-flight restore or removal.
		d.perf.rescan = time.Time{}
		return
	}
	d.mu.Lock()
	d.byID = files
	d.mu.Unlock()
	if d.unavailable == 0 {
		clear(p.restored)
		p.applied = version
	}
}
