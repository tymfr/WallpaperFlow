package lanshare

import (
	"crypto/sha256"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestLANNameCodec(t *testing.T) {
	for _, s := range []string{"家庭工作站", "Studio-PC", "家里 💻", "Cafe 123", strings.Repeat("家", 32)} {
		a := &loggedAlbum{name: s}
		if decodedName(encodedName(a)) != s {
			t.Fatal("name roundtrip")
		}
	}
	for _, bad := range []string{"\r\nInjected", "abc\u202ede", "abc\x00d", strings.Repeat("家", 33), "\xff"} {
		if CleanName(bad) != "" {
			t.Fatal("accepted unsafe name")
		}
	}
	if decodedName("@!") != "" || decodedName(strings.Repeat("A", 180)) != "" {
		t.Fatal("accepted invalid wire text")
	}
}
func TestLANAuthenticatedPeerNames(t *testing.T) {
	code := NewCode()
	node := func(name string) (*Session, *loggedAlbum) {
		a := &loggedAlbum{album: &album{files: map[ID][]byte{}}, device: NewCode(), name: name}
		cfg, _, e := credentials(code)
		if e != nil {
			t.Fatal(e)
		}
		s, e := listen(t.Context(), netip.MustParseAddrPort("127.0.0.1:0"), cfg, a, func(ip netip.Addr) bool { return ip.IsLoopback() })
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(s.Close)
		return s, a
	}
	a, x := node("家里主机")
	b, y := node("公司电脑")
	a.remember(b.local, time.Now())
	if p := a.PeerDetails(); len(p) != 1 || p[0].Device != "" || p[0].Name != "" {
		t.Fatal("trusted discovery alone")
	}
	r, e := a.fetch(b.local, "/v1/device", 0)
	if e != nil {
		t.Fatal(e)
	}
	r.Body.Close()
	p := a.PeerDetails()
	if p[0].Name != y.name || p[0].Device != y.device {
		t.Fatal("could not identify empty peer")
	}
	payload := []byte("test image")
	y.mu.Lock()
	y.files[sha256.Sum256(payload)] = payload
	y.mu.Unlock()
	stats := a.Pull(x, func(Progress) {})
	if stats.Added != 1 || len(y.history()) != 1 || x.history()[0].Name != y.name || y.history()[0].Name != x.name || !y.history()[0].Confirmed {
		t.Fatal("name or receipt lost")
	}
	// Older requests without name negotiation should receive no host name.
	res, e := a.client.Get("https://" + b.local.String() + "/v1/list")
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.Header.Get("X-WF-Name") != "" {
		t.Fatal("sent computer name without support")
	}
	a.remember(b.local, time.Now().Add(-time.Minute))
	if len(a.PeerDetails()) != 0 {
		t.Fatal("stale peer")
	}
	a.remember(b.local, time.Now())
	if a.PeerDetails()[0].Name != "" {
		t.Fatal("identity reused")
	}
	a.notePeer(b.local, NewCode(), "")
	if a.PeerDetails()[0].Device == y.device || a.PeerDetails()[0].Name != "" {
		t.Fatal("legacy device inherited old identity")
	}
}
