package lanshare

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type cloudAlbum struct {
	*loggedAlbum
	denied       atomic.Bool
	requests     atomic.Int32
	whole        []byte
	active, peak atomic.Int32
	partial      []byte
	lastRange    atomic.Int64
	failed       atomic.Int32
}

func (a *cloudAlbum) AllowDevice(id string) bool {
	return !a.denied.Load() && ValidDeviceID(id)
}
func (a *cloudAlbum) RecordFailure(r Transfer) {
	if r.Failed && r.Received {
		a.failed.Add(1)
	}
}
func (a *cloudAlbum) CloudData(peer string) []byte {
	a.requests.Add(1)
	return a.whole
}

type photoReader struct{ *bytes.Reader }

func (photoReader) Close() error { return nil }
func (a *cloudAlbum) Open(_ context.Context, id ID) (io.ReadCloser, string, int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	data, ok := a.files[id]
	if !ok {
		return nil, "", 0, errors.New("missing")
	}
	a.reads++
	return photoReader{bytes.NewReader(data)}, ".jpg", int64(len(data)), nil
}
func (a *cloudAlbum) Offset(ID) int64 { return int64(len(a.partial)) }
func (a *cloudAlbum) SaveRange(ctx context.Context, id ID, ext string, size, offset int64, r io.Reader) error {
	a.lastRange.Store(offset)
	n := a.active.Add(1)
	defer a.active.Add(-1)
	for {
		m := a.peak.Load()
		if m >= n || a.peak.CompareAndSwap(m, n) {
			break
		}
	}
	time.Sleep(5 * time.Millisecond)
	if offset > 0 {
		r = io.MultiReader(bytes.NewReader(a.partial[:offset]), r)
	}
	return a.loggedAlbum.Save(ctx, id, ext, size, r)
}
func (tgt *cloudAlbum) seed(n int) {
	for i := range n {
		var b [16]byte
		binary.BigEndian.PutUint64(b[:], uint64(i))
		tgt.files[sha256.Sum256(b[:])] = b[:]
	}
}
func cloudNode(t *testing.T, code string, count int) (*Session, *cloudAlbum) {
	t.Helper()
	a := &cloudAlbum{loggedAlbum: &loggedAlbum{album: &album{files: map[ID][]byte{}}, device: NewCode(), name: "Studio"}, whole: []byte("test profile")}
	a.seed(count)
	cfg, _, e := credentials(code)
	if e != nil {
		t.Fatal(e)
	}
	s, e := listen(t.Context(), netip.MustParseAddrPort("127.0.0.1:0"), cfg, a, func(a netip.Addr) bool { return a.IsLoopback() })
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(s.Close)
	return s, a
}
func TestLANCloudAccessAndIdentity(t *testing.T) {
	code := NewCode()
	a, x := cloudNode(t, code, 0)
	b, y := cloudNode(t, code, 2)
	a.remember(b.local, time.Now())
	b.remember(a.local, time.Now())
	idle := func(Progress) {}
	for _, side := range []*cloudAlbum{x, y} {
		side.denied.Store(true)
		a.CloudPull(func(string, []byte) { t.Fatal("denied cloud read") })
		if y.requests.Load() != 0 {
			t.Fatal("exposed cloud data")
		}
		p := a.Pull(x, idle)
		if p.Added != 0 || len(x.List()) != 0 || a.Stats()[0].Error == "" {
			t.Fatal("access check failed", p)
		}
		if _, e := a.List(b.local); e == nil {
			t.Fatal("manifest disclosed")
		}
		if a.PeerDetails()[0].Device != y.device || a.PeerDetails()[0].Name != y.name {
			t.Fatal("discovery should work when blocked")
		}
		side.denied.Store(false)
	}
	var got int
	a.CloudPull(func(device string, data []byte) {
		got++
		if device != y.device || !bytes.Equal(data, y.whole) {
			t.Fatal("cloud message not bound to device")
		}
	})
	if got != 1 {
		t.Fatal("missing cloud message")
	}
	if p := a.Pull(x, idle); p.Added != 2 || p.Failed != 0 {
		t.Fatal(p)
	}
	// A member who sends no device ID cannot request cloud data.
	res, e := a.client.Get("https://" + b.local.String() + "/v2/cloud")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode == 200 {
		t.Fatal("anonymous cloud access")
	}
}
func TestLANCloudSizeLimit(t *testing.T) {
	code := NewCode()
	a, _ := cloudNode(t, code, 0)
	b, y := cloudNode(t, code, 0)
	y.whole = make([]byte, maxCloud+1)
	a.remember(b.local, time.Now())
	a.CloudPull(func(string, []byte) { t.Fatal("oversized message") })
	if y.requests.Load() != 1 {
		t.Fatal("request not sent")
	}
}
func TestLANParallelUniqueAndRetry(t *testing.T) {
	code := NewCode()
	a, x := cloudNode(t, code, 0)
	b, y := cloudNode(t, code, 24)
	c, z := cloudNode(t, code, 24)
	a.remember(b.local, time.Now())
	a.remember(c.local, time.Now())
	x.reject = true
	p := a.Pull(x, func(Progress) { _ = a.Stats() })
	if p.Failed != 24 || x.failed.Load() != 48 || p.Added != 0 || len(x.history()) != 0 {
		t.Fatal("wrong failed count", p)
	}
	for _, row := range a.Stats() {
		if row.Missing != 24 || row.Failed != 24 || len(row.Failures) != 24 || row.Bytes != 384 || row.PendingBytes != row.Bytes || row.Error == "" {
			t.Fatal("differential", row)
		}
		a.Retry(row.Device, row.Failures)
	}
	x.reject = false
	var seen atomic.Int32
	var monitor sync.WaitGroup
	done := make(chan struct{})
	monitor.Go(func() {
		for {
			select {
			case <-done:
				return
			default:
				_ = a.Stats()
				time.Sleep(time.Millisecond)
			}
		}
	})
	p = a.Pull(x, func(p Progress) {
		if p.Added > 0 {
			seen.Add(1)
		}
	})
	close(done)
	monitor.Wait()
	if p.Added != 24 || p.Duplicates != 24 || p.Failed != 0 || len(x.List()) != 24 || seen.Load() != 24 {
		t.Fatal(p)
	}
	if x.peak.Load() < 2 || x.peak.Load() > 3 {
		t.Fatal("unbounded or serialized", x.peak.Load())
	}
	if y.reads+z.reads != 72 {
		t.Fatal("duplicate downloads", y.reads, z.reads)
	}
	for _, row := range a.Stats() {
		if row.Missing != 0 || row.Failed != 0 || row.PendingBytes != 0 || len(row.Need) > 0 || len(row.Offer) > 0 || row.Error != "" {
			t.Fatal("stale differential", row)
		}
	}
}
func TestLANResumedReceipt(t *testing.T) {
	code := NewCode()
	a, x := cloudNode(t, code, 0)
	b, y := cloudNode(t, code, 1)
	a.remember(b.local, time.Now())
	x.partial = make([]byte, 7)
	p := a.Pull(x, func(Progress) {})
	if p.Added != 1 || x.lastRange.Load() != 7 || len(y.history()) != 1 || !y.history()[0].Confirmed || y.history()[0].Size != 16 || x.history()[0].Size != 16 {
		t.Fatal("resume did not account for full file", p)
	}
	id := y.List()[0]
	res, e := a.request(b.local, "/v1/image/"+encoding.EncodeToString(id[:]), MaxBytes, 16)
	if e == nil {
		res.Body.Close()
		t.Fatal("invalid range")
	}
}
func TestLANLargeManifest(t *testing.T) {
	if testing.Short() {
		t.Skip("large manifest")
	}
	code := NewCode()
	a, x := cloudNode(t, code, 0)
	b, y := cloudNode(t, code, 100000)
	a.remember(b.local, time.Now())
	p := a.Pull(&manifestOnly{cloudAlbum: x}, func(Progress) {})
	stats := a.Stats()
	if p.Missing != 100000 || len(stats) != 1 || stats[0].Count != 100000 || stats[0].PendingBytes != 1600000 || y.reads != 0 {
		t.Fatalf("wrong totals %+v", p)
	}
}

type manifestOnly struct{ *cloudAlbum }

func (*manifestOnly) CanReceive(Progress) bool { return false }
