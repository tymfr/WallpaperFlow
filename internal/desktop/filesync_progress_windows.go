package desktop

import (
	"context"
	"sync"
	"time"
)

// The worker owns the buffer. Only the small display snapshot crosses threads.
type syncMeterKey struct{}
type syncStats struct {
	Task, Phase, Path                                          string
	Found, Done, Same, Skip, Compared, Pairs, Applied, Planned int
	Current, Size, Bytes                                       int64
	Started                                                    time.Time
	Preview, Applying                                          bool
}
type syncMeter struct {
	mu    sync.Mutex
	stats syncStats
	buf   []byte
}

func syncMeterFor(ctx context.Context) *syncMeter {
	if m, ok := ctx.Value(syncMeterKey{}).(*syncMeter); ok {
		return m
	}
	return &syncMeter{}
}
func (m *syncMeter) buffer() []byte {
	if m.buf == nil {
		m.buf = make([]byte, 4<<20)
	}
	return m.buf
}
func (m *syncMeter) snapshot() syncStats { m.mu.Lock(); defer m.mu.Unlock(); return m.stats }
func (m *syncMeter) begin(phase, path string, size int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stats.Phase = phase
	m.stats.Path = path
	m.stats.Size = size
	m.stats.Current = 0
}
func (m *syncMeter) advance(n int, copying bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stats.Current += int64(n)
	if copying {
		m.stats.Bytes += int64(n)
	}
}
func (m *syncMeter) discovered()     { m.mu.Lock(); m.stats.Found++; m.mu.Unlock() }
func (m *syncMeter) comparing(n int) { m.mu.Lock(); m.stats.Pairs = n; m.mu.Unlock() }
func (m *syncMeter) checked()        { m.mu.Lock(); m.stats.Compared++; m.mu.Unlock() }
func (m *syncMeter) matched()        { m.mu.Lock(); m.stats.Same++; m.mu.Unlock() }
func (m *syncMeter) applying(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stats.Applying = true
	m.stats.Planned = n
}
func (m *syncMeter) completed(skip bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if skip {
		m.stats.Skip++
	} else {
		m.stats.Done++
	}
	if m.stats.Applying {
		m.stats.Applied++
	}
}
