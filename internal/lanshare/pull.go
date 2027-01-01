package lanshare

import (
	"context"
	"errors"
	"io"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// Need and Offer describe the most recently compared manifests. They are
// immutable and shared across UI reads. Missing and PendingBytes advance as
// downloads complete; Need is reconciled after each batch.
type DeviceStats struct {
	Device, Address               string
	At                            time.Time
	Count, Added, Missing, Failed int
	Bytes, PendingBytes, Rate     int64
	Need, Offer, Failures         []ID
	Error                         string
	Unknown                       int
}

type deviceMeter struct {
	DeviceStats
	started     time.Time
	transferred int64
}

func (s *Session) Stats() []DeviceStats {
	s.activity.Lock()
	defer s.activity.Unlock()
	rows := make([]DeviceStats, 0, len(s.meters))
	for _, m := range s.meters {
		r := m.DeviceStats
		r.Failures = slices.Clone(r.Failures)
		rows = append(rows, r)
	}
	slices.SortFunc(rows, func(a, b DeviceStats) int {
		if a.Address < b.Address {
			return -1
		}
		if a.Address > b.Address {
			return 1
		}
		return 0
	})
	return rows
}

// Retry prioritizes the requested items during the next normal comparison.
// Authorization, free space and membership checks always run again.
func (s *Session) Retry(device string, ids []ID) {
	s.activity.Lock()
	defer s.activity.Unlock()
	if s.retry == nil {
		s.retry = make(map[ID]string)
	}
	for _, id := range ids {
		if len(s.retry) >= maxItems {
			break
		}
		s.retry[id] = device
	}
}

type resumable interface {
	Offset(ID) int64
	SaveRange(context.Context, ID, string, int64, int64, io.Reader) error
}

type bandwidth interface {
	Throttle(context.Context, int) error
}

func limiter(src Source) bandwidth { b, _ := src.(bandwidth); return b }

type streamReader struct {
	source  io.Reader
	ctx     context.Context
	limiter bandwidth
	allowed func() bool
	touch   func(int)
}

func (r *streamReader) Read(buf []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	if !r.allowed() {
		return 0, errDevice
	}
	if len(buf) > 64<<10 {
		buf = buf[:64<<10]
	}
	n, e := r.source.Read(buf)
	if n > 0 {
		if r.limiter != nil {
			if err := r.limiter.Throttle(r.ctx, n); err != nil {
				return 0, err
			}
		}
		if !r.allowed() {
			return 0, errDevice
		}
		r.touch(n)
	}
	return n, e
}

func (s *Session) track(a netip.AddrPort, n int64) {
	s.activity.Lock()
	defer s.activity.Unlock()
	row := s.meters[a]
	if row == nil {
		return
	}
	if row.started.IsZero() {
		row.started = time.Now()
	}
	row.transferred += n
	if dt := time.Since(row.started); dt >= 100*time.Millisecond {
		row.Rate = int64(float64(row.transferred) / dt.Seconds())
	}
}

type fetchWork struct {
	id    ID
	peers []netip.AddrPort
}
type fetchResult struct {
	work   fetchWork
	saved  bool
	winner netip.AddrPort
}

func (s *Session) getOne(lib Library, work fetchWork, devices map[netip.AddrPort]string, sizes map[ID]int64) fetchResult {
	r := fetchResult{work: work}
	for _, a := range work.peers {
		if s.ctx.Err() != nil || lib.Has(work.id) {
			break
		}
		device := devices[a]
		err := s.download(lib, a, device, work.id)
		if err == nil {
			r.saved = true
			r.winner = a
			break
		}
		if s.ctx.Err() != nil {
			break
		}
		s.activity.Lock()
		m := s.meters[a]
		m.Failed++
		m.Failures = append(m.Failures, work.id)
		m.Error = "部分照片接收失败，请检查连接、接收目录和可用空间"
		if errors.Is(err, errDevice) {
			m.Error = errDevice.Error()
		}
		s.activity.Unlock()
		if x, ok := lib.(interface{ RecordFailure(Transfer) }); ok && !errors.Is(err, errDevice) {
			row := transfer(device, a.Addr(), work.id, sizes[work.id])
			row.Received = true
			row.Failed = true
			x.RecordFailure(row)
		}
	}
	return r
}

func (s *Session) Pull(lib Library, report func(Progress)) Progress {
	s.pull.Lock()
	defer s.pull.Unlock()
	s.activity.Lock()
	retry := s.retry
	s.retry = nil
	s.activity.Unlock()
	var p Progress
	missing := map[ID][]netip.AddrPort{}
	sizes := map[ID]int64{}
	devices := map[netip.AddrPort]string{}
	meters := map[netip.AddrPort]*deviceMeter{}
	peers := s.Peers()
	var local []ID
	if len(peers) > 0 {
		local = lib.List()
	}
	for _, a := range peers {
		if s.ctx.Err() != nil {
			break
		}
		m := &deviceMeter{DeviceStats: DeviceStats{Address: a.Addr().String(), At: time.Now()}}
		meters[a] = m
		if s.gate != nil {
			m.Device = s.identify(a)
			if !s.permits(m.Device) {
				m.Error = errDevice.Error()
				continue
			}
		}
		ids, lengths, e := s.manifest(a)
		s.mu.Lock()
		m.Device = s.identities[a].Device
		s.mu.Unlock()
		if e != nil {
			if errors.Is(e, errDevice) {
				m.Error = errDevice.Error()
				continue
			}
			m.Error = "清单读取失败，请检查网络、共享码和对方版本"
			p.Failed++
			continue
		}
		devices[a] = m.Device
		p.Online++
		seen := make(map[ID]struct{}, len(ids))
		for i, id := range ids {
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			m.Count++
			m.Bytes += lengths[i]
			if lengths[i] == 0 {
				m.Unknown++
			}
			if lib.Has(id) {
				p.Duplicates++
				continue
			}
			if len(missing[id]) == 0 && len(missing) >= maxItems {
				m.Error = "本轮已达清单上限，未完成部分将自动继续"
				continue
			}
			m.Need = append(m.Need, id)
			m.Missing++
			m.PendingBytes += lengths[i]
			if len(missing[id]) > 0 {
				p.Duplicates++
			}
			if lengths[i] > 0 {
				sizes[id] = lengths[i]
			}
			missing[id] = append(missing[id], a)
		}
		for _, id := range local {
			if _, ok := seen[id]; !ok {
				m.Offer = append(m.Offer, id)
			}
		}
	}
	s.activity.Lock()
	s.meters = meters
	s.activity.Unlock()
	p.Missing = len(missing)
	p.Unknown = p.Missing - len(sizes)
	for _, n := range sizes {
		p.Bytes += n
	}
	report(p)
	if p.Missing == 0 {
		return p
	}
	if check, ok := lib.(interface{ CanReceive(Progress) bool }); ok && !check.CanReceive(p) {
		s.activity.Lock()
		for _, m := range meters {
			if m.Missing > 0 {
				m.Error = "接收目录不可用或剩余空间不足"
			}
		}
		s.activity.Unlock()
		return p
	}

	// Queue each content ID exactly once, rotating the first candidate when
	// several devices have a copy. Never run more than three concurrent saves.
	parallel := min(p.Missing, 3)
	if x, ok := lib.(interface{ Parallelism() int }); ok {
		parallel = min(parallel, max(x.Parallelism(), 1))
	}
	jobs := make(chan fetchWork)
	done := make(chan fetchResult, parallel)
	var workers sync.WaitGroup
	for range parallel {
		workers.Go(func() {
			for work := range jobs {
				if s.ctx.Err() != nil {
					return
				}
				done <- s.getOne(lib, work, devices, sizes)
			}
		})
	}
	go func() {
		defer close(jobs)
		push := func(id ID, peers []netip.AddrPort) bool {
			select {
			case jobs <- fetchWork{id, peers}:
				return true
			case <-s.ctx.Done():
				return false
			}
		}
		for id, device := range retry {
			if peers := missing[id]; len(peers) > 0 {
				for k, a := range peers {
					if devices[a] == device {
						peers[k], peers[0] = peers[0], peers[k]
						break
					}
				}
				if !push(id, peers) {
					return
				}
			}
		}
		i := 0
		for id, peers := range missing {
			if _, ok := retry[id]; ok {
				continue
			}
			first := i % len(peers)
			peers[0], peers[first] = peers[first], peers[0]
			i++
			if !push(id, peers) {
				return
			}
		}
	}()
	go func() { workers.Wait(); close(done) }()
	for result := range done {
		id := result.work.id
		if result.saved || lib.Has(id) {
			if result.saved {
				p.Added++
			}
			p.Missing--
			s.activity.Lock()
			for _, a := range result.work.peers {
				m := meters[a]
				if a == result.winner {
					m.Added++
				}
				m.Missing--
				m.PendingBytes = max(int64(0), m.PendingBytes-sizes[id])
			}
			s.activity.Unlock()
		} else if s.ctx.Err() == nil {
			p.Failed++
		}
		report(p)
	}
	for _, m := range meters {
		var left []ID
		if m.Missing > 0 {
			for _, id := range m.Need {
				if !lib.Has(id) {
					left = append(left, id)
				}
			}
		}
		s.activity.Lock()
		m.Need = left
		m.Rate = 0
		s.activity.Unlock()
	}
	return p
}
