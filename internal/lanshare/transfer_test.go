package lanshare

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net/http/httptest"
	"net/netip"
	"sync"
	"testing"
	"time"
)

type loggedAlbum struct {
	*album
	device string
	name   string
	lock   sync.Mutex
	events []Transfer
	reject bool
}

func (a *loggedAlbum) DeviceID() string   { return a.device }
func (a *loggedAlbum) DeviceName() string { return a.name }
func (a *loggedAlbum) RecordTransfer(r Transfer) {
	a.lock.Lock()
	defer a.lock.Unlock()
	if r.Confirmed {
		for i, t := range a.events {
			if t.Ticket == r.Ticket {
				a.events[i] = r
				return
			}
		}
	}
	a.events = append(a.events, r)
}
func (a *loggedAlbum) history() []Transfer {
	a.lock.Lock()
	defer a.lock.Unlock()
	return append([]Transfer{}, a.events...)
}
func (a *loggedAlbum) Save(ctx context.Context, id ID, ext string, n int64, r io.Reader) error {
	if a.reject {
		io.Copy(io.Discard, r)
		return errors.New("out of storage")
	}
	return a.album.Save(ctx, id, ext, n, r)
}
func (a *loggedAlbum) Sizes() map[ID]int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	m := map[ID]int64{}
	for k, v := range a.files {
		m[k] = int64(len(v))
	}
	return m
}
func TestLANPerPeerReceipts(t *testing.T) {
	code := NewCode()
	node := func(legacy bool, text string) (*Session, *loggedAlbum) {
		a := &loggedAlbum{album: &album{files: map[ID][]byte{}}, device: NewCode()}
		if text != "" {
			b := []byte(text)
			a.files[sha256.Sum256(b)] = b
		}
		var src Source = a
		if legacy {
			src = a.album
		}
		tls, _, e := credentials(code)
		if e != nil {
			t.Fatal(e)
		}
		s, e := listen(t.Context(), netip.MustParseAddrPort("127.0.0.1:0"), tls, src, func(a netip.Addr) bool { return a.IsLoopback() })
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(s.Close)
		return s, a
	}
	first, x := node(false, "one")
	second, y := node(false, "two")
	third, z := node(false, "")
	legacy, old := node(true, "old")
	pull := func(s *Session, lib *loggedAlbum, peer *Session) Progress {
		s.remember(peer.local, time.Now())
		defer s.remember(peer.local, time.Now().Add(-time.Minute))
		return s.Pull(lib, func(Progress) {})
	}
	if p := pull(second, y, first); p.Added != 1 || p.Bytes != 3 || p.Unknown != 0 {
		t.Fatal(p)
	}
	if p := pull(first, x, second); p.Added != 1 || p.Duplicates != 1 {
		t.Fatal(p)
	}
	if p := pull(third, z, first); p.Added != 2 || p.Failed != 0 {
		t.Fatal(p)
	}
	if p := pull(third, z, second); p.Added != 0 {
		t.Fatal(p)
	}
	rows := x.history()
	if len(rows) != 4 || !rows[0].Confirmed || rows[0].Device != y.device || !rows[1].Received || rows[1].Device != y.device || !rows[2].Confirmed || rows[2].Device != z.device {
		t.Fatal(rows)
	}
	if len(z.history()) != 2 || !z.history()[0].Received {
		t.Fatal("receive count")
	}
	if p := pull(legacy, old, first); p.Added != 2 {
		t.Fatal(p)
	}
	if p := pull(first, x, legacy); p.Added != 1 || p.Unknown != 1 {
		t.Fatal(p)
	}
	rows = x.history()
	if len(rows) != 7 || rows[4].Confirmed || rows[4].Device != "" || !rows[6].Received {
		t.Fatal("legacy")
	}
	fail, full := node(false, "")
	full.reject = true
	if p := pull(fail, full, first); p.Failed != 3 || len(full.history()) != 0 {
		t.Fatal(p)
	}
	for _, r := range x.history() {
		if r.Device == full.device && r.Confirmed {
			t.Fatal("false receipt")
		}
	}
}
func TestLANReceiptBindingAndShortWrite(t *testing.T) {
	a := &loggedAlbum{device: NewCode()}
	s := &Session{observer: a, pending: map[string]pendingTransfer{}}
	r := httptest.NewRequest("GET", "/v1/image/", nil)
	r.Header.Set("X-WF-Device", NewCode())
	row := s.begin(httptest.NewRecorder(), r, ID{}, 100)
	ack := httptest.NewRequest("GET", "/v1/receipt/"+row.Ticket, nil)
	ack.Header.Set("X-WF-Device", NewCode())
	if s.confirm(ack) {
		t.Fatal("wrong peer")
	}
	ack.Header.Set("X-WF-Device", row.Device)
	if !s.confirm(ack) || s.confirm(ack) {
		t.Fatal("early or repeated ack")
	}
	s.finish(row, false)
	if len(a.history()) != 0 {
		t.Fatal("partial transmission recorded")
	}
}
