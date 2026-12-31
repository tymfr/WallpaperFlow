package desktop

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"photo-rotator/internal/lanshare"
)

const lanRetention = 24 * time.Hour
const lanJournalName = "lan-recent.cache"

type lanRecord struct {
	lanshare.Transfer
	Path string
}
type lanJournal struct {
	names        atomic.Pointer[lanNames]
	mu           sync.Mutex
	disk         sync.Mutex
	path, device string
	rows         []lanRecord
	index        map[string]int
	dirty        bool
	writing      atomic.Bool
	failed       atomic.Bool
	next         time.Time
}
type lanData struct {
	Device string
	Rows   []lanRecord
}

var recentLAN *lanJournal

func openLANJournal(path string) *lanJournal {
	j := &lanJournal{path: path, index: map[string]int{}}
	var data lanData
	e := privateInput(path)
	var raw []byte
	if e == nil {
		raw, e = os.ReadFile(path)
	}
	if e == nil {
		if !bytes.HasPrefix(raw, []byte(privateHeader)) {
			e = errPrivateData
		} else {
			raw, e = unprotectLocal(raw[len(privateHeader):])
		}
	}
	if e == nil {
		e = json.Unmarshal(raw, &data)
	}
	if e != nil && !os.IsNotExist(e) {
		j.failed.Store(true)
	}
	if len(data.Device) != 26 {
		data.Device = lanshare.NewCode()
		j.dirty = true
	}
	j.device = data.Device
	j.loadNames()
	now := time.Now()
	for _, r := range data.Rows {
		if !r.At.After(now.Add(-lanRetention)) || r.At.After(now) || len(r.Digest) != 64 {
			j.dirty = true
			continue
		}
		j.rows = append(j.rows, r)
	}
	slices.SortStableFunc(j.rows, func(a, b lanRecord) int { return a.At.Compare(b.At) })
	return j
}
func lanHistory() *lanJournal {
	path := dataPath(lanJournalName)
	if recentLAN == nil || recentLAN.path != path {
		recentLAN = openLANJournal(path)
	}
	return recentLAN
}
func (j *lanJournal) add(r lanRecord) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if i, ok := j.index[r.Ticket]; ok && r.Ticket != "" {
		prior := &j.rows[i]
		if r.Confirmed && prior.Digest == r.Digest && prior.Address == r.Address && prior.Device == r.Device {
			prior.Confirmed = true
			j.dirty = true
		}
		return
	}
	if r.Ticket != "" {
		j.index[r.Ticket] = len(j.rows)
	}
	r.At = time.Now()
	j.rows = append(j.rows, r)
	j.dirty = true
}
func (j *lanJournal) trim(now time.Time) {
	n := 0
	for n < len(j.rows) && !j.rows[n].At.After(now.Add(-lanRetention)) {
		n++
	}
	if n == 0 {
		return
	}
	clear(j.rows[:n])
	j.rows = j.rows[n:]
	clear(j.index)
	for i, r := range j.rows {
		if r.Ticket != "" {
			j.index[r.Ticket] = i
		}
	}
	j.dirty = true
}
func (j *lanJournal) snapshot(now time.Time) []lanRecord {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.trim(now)
	return slices.Clone(j.rows)
}

// Batched encrypted snapshots, never retained in the normal configuration backup chain.
func (j *lanJournal) flush(now time.Time) error {
	j.disk.Lock()
	defer j.disk.Unlock()
	j.mu.Lock()
	j.trim(now)
	if !j.dirty {
		j.mu.Unlock()
		return nil
	}
	rows := slices.Clone(j.rows)
	j.dirty = false
	j.mu.Unlock()
	raw, e := json.Marshal(lanData{Device: j.device, Rows: rows})
	if e == nil {
		if !localProtection.Load() {
			e = errors.New("本机保护未就绪")
		} else {
			e = writePrivateBytes(j.path, raw, false)
		}
	}
	j.failed.Store(e != nil)
	if e != nil {
		j.mu.Lock()
		j.dirty = true
		j.mu.Unlock()
	}
	return e
}
func lanHistoryTick(now time.Time) {
	j := recentLAN
	if j == nil || now.Before(j.next) || !j.writing.CompareAndSwap(false, true) {
		return
	}
	j.next = now.Add(5 * time.Second)
	go func() { defer j.writing.Store(false); _ = j.flush(now) }()
}
func (d *lanDisk) DeviceID() string {
	if d.history == nil {
		return ""
	}
	return d.history.device
}
func (d *lanDisk) RecordTransfer(row lanshare.Transfer) {
	var id lanshare.ID
	if d.history == nil || len(row.Digest) != 64 {
		return
	}
	if _, e := hex.Decode(id[:], []byte(row.Digest)); e != nil {
		return
	}
	d.mu.RLock()
	f := d.byID[id]
	d.mu.RUnlock()
	d.history.add(lanRecord{Transfer: row, Path: f.path})
}
