package lanshare

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"net/netip"
	"sync"
	"testing"
	"time"
)

func TestLANBoundaries(t *testing.T) {
	n := netip.MustParsePrefix("192.168.4.2/24")
	for _, address := range []string{"192.168.4.0", "192.168.4.255", "192.168.4.2", "192.168.5.2", "10.1.1.2", "127.0.0.1", "8.8.8.8", "::1", "::ffff:192.168.4.42"} {
		if matches(n, netip.MustParseAddr(address)) {
			t.Fatal(address)
		}
	}
	if !matches(n, netip.MustParseAddr("192.168.4.40")) {
		t.Fatal("same subnet")
	}
	if _, _, e := credentials("abc"); e == nil {
		t.Fatal("short token")
	}
}

func TestLANDiscovery(t *testing.T) {
	loop := netip.MustParseAddr("127.0.0.1")
	s := &Session{ctx: t.Context(), peers: make(map[netip.AddrPort]time.Time), joined: make(chan struct{}, 1), allow: func(ip netip.Addr) bool { return ip == loop }}
	open := func() *net.UDPConn {
		c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: loop.AsSlice()})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	r, w := open(), open()
	_, key, _ := credentials(NewCode())
	go s.discover(r, key)
	send := func(b []byte) {
		if _, e := w.WriteToUDP(b, r.LocalAddr().(*net.UDPAddr)); e != nil {
			t.Fatal(e)
		}
	}
	send(beacon([]byte("wrong group"), loop, time.Now().Unix()))
	send(beacon(key, loop, time.Now().Add(-time.Hour).Unix()))
	select {
	case <-s.Joined():
		t.Fatal("invalid discovery")
	case <-time.After(150 * time.Millisecond):
	}
	send(beacon(key, loop, time.Now().Unix()))
	select {
	case <-s.Joined():
	case <-time.After(3 * time.Second):
		t.Fatal("missing peer")
	}
	if peers := s.Peers(); len(peers) != 1 || peers[0].Addr() != loop || peers[0].Port() != port {
		t.Fatal(peers)
	}
}

type album struct {
	mu    sync.Mutex
	files map[ID][]byte
	reads int
}

func (a *album) List() []ID {
	a.mu.Lock()
	defer a.mu.Unlock()
	var ids []ID
	for k := range a.files {
		ids = append(ids, k)
	}
	return ids
}
func (a *album) Has(id ID) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	_, ok := a.files[id]
	return ok
}
func (a *album) Open(_ context.Context, id ID) (io.ReadCloser, string, int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	b, ok := a.files[id]
	if !ok {
		return nil, "", 0, errors.New("unknown")
	}
	a.reads++
	return io.NopCloser(bytes.NewReader(b)), ".jpg", int64(len(b)), nil
}
func (a *album) Save(_ context.Context, id ID, ext string, n int64, r io.Reader) error {
	b, e := io.ReadAll(r)
	if e != nil || int64(len(b)) != n || sha256.Sum256(b) != id || ext != ".jpg" {
		return errors.New("bad frame")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.files[id] = b
	return nil
}
func TestLANThreePeerUnion(t *testing.T) {
	code := NewCode()
	lo := netip.MustParseAddr("127.0.0.1")
	node := func(key string, pictures ...string) (*Session, *album) {
		a := &album{files: map[ID][]byte{}}
		for _, v := range pictures {
			b := []byte(v)
			a.files[sha256.Sum256(b)] = b
		}
		cfg, _, e := credentials(key)
		if e != nil {
			t.Fatal(e)
		}
		s, e := listen(t.Context(), netip.AddrPortFrom(lo, 0), cfg, a, func(addr netip.Addr) bool { return addr.IsLoopback() })
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(s.Close)
		return s, a
	}
	a, x := node(code, "a", "b")
	b, y := node(code, "b", "c")
	c, z := node(code, "d")
	other, _ := node(NewCode(), "e")
	if _, e := other.List(a.local); e == nil {
		t.Fatal("foreign group")
	}
	connect := func(s, peer *Session) { s.remember(peer.local, time.Now()) }
	idle := func(Progress) {}
	connect(b, a)
	if p := b.Pull(y, idle); p.Added != 1 || p.Failed > 0 {
		t.Fatal(p)
	}
	// Only the second machine is reachable to the third.
	connect(c, b)
	if p := c.Pull(z, idle); p.Added != 3 || p.Failed > 0 {
		t.Fatal(p)
	}
	connect(a, b)
	connect(a, c)
	connect(b, c)
	connect(c, a)
	if p := a.Pull(x, idle); p.Added != 2 || p.Failed > 0 {
		t.Fatal(p)
	}
	if p := b.Pull(y, idle); p.Added != 1 || p.Failed > 0 {
		t.Fatal(p)
	}
	for s, lib := range map[*Session]*album{a: x, b: y, c: z} {
		if p := s.Pull(lib, idle); p.Added != 0 || p.Failed > 0 || p.Online != 2 || len(lib.List()) != 4 {
			t.Fatal(p)
		}
	}
	if x.reads+y.reads+z.reads != 7 {
		t.Fatal("duplicate transfer")
	}
	c.remember(a.local, time.Now().Add(-time.Minute))
	if len(c.Peers()) != 1 {
		t.Fatal("stale peer")
	}
	a.Close()
	if _, e := a.List(b.local); e == nil {
		t.Fatal("closed peer")
	}
}
