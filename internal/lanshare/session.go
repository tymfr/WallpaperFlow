// Package lanshare connects equal wallpaper peers on one private IPv4 subnet.
// No public discovery service, proxy, DNS lookup or external CA is used.
package lanshare

import (
	"context"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	port     = 48536
	maxPeers = 32
	MaxBytes = 512 << 20
	maxItems = 1000000
)

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)
var ErrAddress = errors.New("请选择同一子网的局域网 IPv4 地址")

func NewCode() string {
	var seed [16]byte
	rand.Read(seed[:])
	return encoding.EncodeToString(seed[:])
}

// The code is a random 128-bit group secret, never a password chosen by a user.
// Peers pin a single group certificate in both directions. This authenticates
// membership, not individual identities. Rotating the code revokes the group.
func credentials(code string) (*tls.Config, []byte, error) {
	s := strings.ToUpper(strings.TrimSpace(code))
	b, err := encoding.DecodeString(s)
	if err != nil || len(b) != 16 || encoding.EncodeToString(b) != s {
		return nil, nil, errors.New("请填写同一组的 26 位共享码")
	}
	seed := sha256.Sum256(append([]byte("WallpaperFlow/TLS/v1"), b...))
	key := ed25519.NewKeyFromSeed(seed[:])
	t := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), NotAfter: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC), DNSNames: []string{"lan.wallpaperflow.invalid"}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}}
	der, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return nil, nil, err
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return nil, nil, err
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	cfg := &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS13, ServerName: t.DNSNames[0], RootCAs: pool, ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert, SessionTicketsDisabled: true}
	beacon := sha256.Sum256(append([]byte("WallpaperFlow/discovery/v1"), b...))
	return cfg, beacon[:], nil
}

// Binding keeps DHCP renewals on the selected adapter and subnet.
type Binding struct {
	Prefix  netip.Prefix
	Adapter string
}

func Bindings() []Binding {
	var out []Binding
	interfaces, _ := net.Interfaces()
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := i.Addrs()
		for _, a := range addresses {
			p, e := netip.ParsePrefix(a.String())
			if e == nil && p.Addr().Is4() && p.Addr().IsPrivate() && p.Bits() >= 8 && p.Bits() <= 30 {
				out = append(out, Binding{p, i.Name})
			}
		}
	}
	return out
}

func Networks() []netip.Prefix {
	var out []netip.Prefix
	for _, b := range Bindings() {
		out = append(out, b.Prefix)
	}
	return out
}

func broadcast(p netip.Prefix) netip.Addr {
	a := p.Addr().As4()
	binary.BigEndian.PutUint32(a[:], binary.BigEndian.Uint32(a[:])|(^uint32(0)>>p.Bits()))
	return netip.AddrFrom4(a)
}
func matches(p netip.Prefix, target netip.Addr) bool {
	return p.Addr().Is4() && p.Addr().IsPrivate() && target.Is4() && target.IsPrivate() && target != p.Addr() && p.Contains(target) && target != p.Masked().Addr() && target != broadcast(p)
}

type ID [32]byte

// Source only serves identifiers in its own current snapshot, never remote paths.
type Source interface {
	List() []ID
	Open(context.Context, ID) (io.ReadCloser, string, int64, error)
}

type Session struct {
	ctx    context.Context
	cancel context.CancelFunc
	local  netip.AddrPort
	allow  func(netip.Addr) bool
	client *http.Client
	mu     sync.Mutex
	peers  map[netip.AddrPort]time.Time
	joined chan struct{}
}

func Start(ctx context.Context, p netip.Prefix, code string, src Source) (*Session, error) {
	found := false
	for _, n := range Networks() {
		if n == p {
			found = true
		}
	}
	if !found {
		return nil, ErrAddress
	}
	cfg, secret, err := credentials(code)
	if err != nil {
		return nil, err
	}
	s, err := listen(ctx, netip.AddrPortFrom(p.Addr(), port), cfg, src, func(a netip.Addr) bool { return matches(p, a) })
	if err != nil {
		return nil, fmt.Errorf("无法监听本机 TCP 端口 %d", port)
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: port})
	if err != nil {
		s.Close()
		return nil, fmt.Errorf("无法监听发现端口 UDP %d", port)
	}
	send, err := net.ListenUDP("udp4", &net.UDPAddr{IP: p.Addr().AsSlice()})
	if err != nil {
		conn.Close()
		s.Close()
		return nil, err
	}
	context.AfterFunc(s.ctx, func() { conn.Close(); send.Close() })
	go s.announce(send, netip.AddrPortFrom(broadcast(p), port), secret)
	go s.discover(conn, secret)
	return s, nil
}

func listen(parent context.Context, local netip.AddrPort, cfg *tls.Config, src Source, allow func(netip.Addr) bool) (*Session, error) {
	ln, err := net.ListenTCP("tcp4", net.TCPAddrFromAddrPort(local))
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(parent)
	d := net.Dialer{Timeout: 4 * time.Second, LocalAddr: &net.TCPAddr{IP: local.Addr().AsSlice()}}
	transport := &http.Transport{TLSClientConfig: cfg.Clone(), DialContext: d.DialContext, MaxConnsPerHost: 2, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 5 * time.Second, DisableCompression: true, MaxResponseHeaderBytes: 4096}
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	s := &Session{ctx: ctx, cancel: cancel, local: ln.Addr().(*net.TCPAddr).AddrPort(), allow: allow, client: client, peers: make(map[netip.AddrPort]time.Time), joined: make(chan struct{}, 1)}
	requests := make(chan struct{}, 4)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ctx.Err() != nil || r.Method != http.MethodGet {
			http.NotFound(w, r)
			return
		}
		select {
		case requests <- struct{}{}:
			defer func() { <-requests }()
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		switch {
		case r.URL.Path == "/v1/list":
			ids := src.List()
			if len(ids) > maxItems {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			for _, id := range ids {
				if _, err := w.Write(id[:]); err != nil {
					return
				}
			}
		case strings.HasPrefix(r.URL.Path, "/v1/image/"):
			name := strings.TrimPrefix(r.URL.Path, "/v1/image/")
			raw, err := encoding.DecodeString(name)
			if err == nil && len(raw) == 32 && encoding.EncodeToString(raw) == name {
				f, ext, size, err := src.Open(r.Context(), ID(raw))
				if err == nil {
					defer f.Close()
					if size <= 0 || size > MaxBytes || r.Context().Err() != nil {
						http.NotFound(w, r)
						return
					}
					w.Header().Set("Content-Type", "application/octet-stream")
					w.Header().Set("Content-Length", fmt.Sprint(size))
					w.Header().Set("X-WF-Format", ext)
					io.CopyN(w, f, size)
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	server := &http.Server{Handler: handler, TLSConfig: cfg, BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 4096}
	context.AfterFunc(ctx, func() { ln.Close(); server.Close(); transport.CloseIdleConnections() })
	go func() { defer cancel(); server.ServeTLS(&filteredListener{ln, allow}, "", "") }()
	return s, nil
}

type filteredListener struct {
	*net.TCPListener
	allow func(netip.Addr) bool
}

func (l *filteredListener) Accept() (net.Conn, error) {
	for {
		c, e := l.AcceptTCP()
		if e != nil {
			return nil, e
		}
		if l.allow(c.RemoteAddr().(*net.TCPAddr).AddrPort().Addr()) {
			return c, nil
		}
		c.Close()
	}
}
func (s *Session) Close()                  { s.cancel() }
func (s *Session) Done() <-chan struct{}   { return s.ctx.Done() }
func (s *Session) Joined() <-chan struct{} { return s.joined }

func beacon(secret []byte, ip netip.Addr, t int64) []byte {
	var stamp [8]byte
	binary.BigEndian.PutUint64(stamp[:], uint64(t))
	m := hmac.New(sha256.New, secret)
	m.Write(ip.AsSlice())
	m.Write(stamp[:])
	return append(stamp[:], m.Sum(nil)...)
}
func (s *Session) announce(c *net.UDPConn, dest netip.AddrPort, key []byte) {
	tick := time.NewTicker(4 * time.Second)
	defer tick.Stop()
	for s.ctx.Err() == nil {
		c.WriteToUDPAddrPort(beacon(key, s.local.Addr(), time.Now().Unix()), dest)
		select {
		case <-s.ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (s *Session) discover(c *net.UDPConn, key []byte) {
	var buf [64]byte
	for {
		n, remote, e := c.ReadFromUDPAddrPort(buf[:])
		if e != nil {
			return
		}
		if n != 40 || !s.allow(remote.Addr()) {
			continue
		}
		t := int64(binary.BigEndian.Uint64(buf[:8]))
		now := time.Now()
		if t < now.Unix()-300 || t > now.Unix()+300 || !hmac.Equal(buf[:n], beacon(key, remote.Addr(), t)) {
			continue
		}
		s.remember(netip.AddrPortFrom(remote.Addr(), port), now)
	}
}
func (s *Session) remember(a netip.AddrPort, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, known := s.peers[a]; known || len(s.peers) < maxPeers {
		s.peers[a] = now
		if !known {
			select {
			case s.joined <- struct{}{}:
			default:
			}
		}
	}
}
func (s *Session) Peers() []netip.AddrPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	var peers []netip.AddrPort
	for a, t := range s.peers {
		if time.Since(t) > 16*time.Second {
			delete(s.peers, a)
			continue
		}
		peers = append(peers, a)
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].Compare(peers[j]) < 0 })
	return peers
}
func (s *Session) fetch(a netip.AddrPort, path string, max int) (*http.Response, error) {
	if !s.allow(a.Addr()) {
		return nil, ErrAddress
	}
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, "https://"+a.String()+path, nil)
	if err != nil {
		return nil, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK || res.ContentLength > int64(max) {
		res.Body.Close()
		return nil, errors.New("对方暂时无法提供图片")
	}
	return res, nil
}
func (s *Session) List(a netip.AddrPort) ([]ID, error) {
	res, e := s.fetch(a, "/v1/list", maxItems*32)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, maxItems*32+1))
	if e != nil {
		return nil, e
	}
	if len(b)%32 != 0 {
		return nil, errors.New("无效的壁纸清单")
	}
	ids := make([]ID, len(b)/32)
	for i := range ids {
		copy(ids[i][:], b[i*32:])
	}
	return ids, nil
}

// Pull runs serially per device, so two peers advertising the same picture
// cannot race each other to save it. Successful saves become immediately visible.
type Library interface {
	Source
	Has(ID) bool
	Save(context.Context, ID, string, int64, io.Reader) error
}
type Progress struct {
	Online, Missing, Added, Failed int
}

func (s *Session) Pull(lib Library, report func(Progress)) Progress {
	var p Progress
	missing := map[ID][]netip.AddrPort{}
	for _, a := range s.Peers() {
		ids, e := s.List(a)
		if e != nil {
			p.Failed++
			continue
		}
		p.Online++
		for _, id := range ids {
			if !lib.Has(id) {
				choices := missing[id]
				if len(choices) == 0 || choices[len(choices)-1] != a {
					missing[id] = append(choices, a)
				}
			}
		}
	}
	p.Missing = len(missing)
	report(p)
	for id, addrs := range missing {
		if s.ctx.Err() != nil {
			break
		}
		if lib.Has(id) {
			p.Missing--
			continue
		}
		ok := false
		for _, a := range addrs {
			res, e := s.fetch(a, "/v1/image/"+encoding.EncodeToString(id[:]), MaxBytes)
			if e != nil {
				continue
			}
			if res.ContentLength > 0 && lib.Save(s.ctx, id, res.Header.Get("X-WF-Format"), res.ContentLength, res.Body) == nil {
				ok = true
			}
			res.Body.Close()
			if ok || s.ctx.Err() != nil {
				break
			}
		}
		if ok {
			p.Added++
			p.Missing--
		} else {
			p.Failed++
		}
		report(p)
	}
	return p
}
