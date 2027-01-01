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
	"strconv"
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
	observer   Observer
	gate       interface{ AllowDevice(string) bool }
	pull       sync.Mutex
	activity   sync.Mutex
	meters     map[netip.AddrPort]*deviceMeter
	retry      map[ID]string
	receipts   sync.Mutex
	pending    map[string]pendingTransfer
	closed     sync.WaitGroup
	ctx        context.Context
	cancel     context.CancelFunc
	local      netip.AddrPort
	allow      func(netip.Addr) bool
	client     *http.Client
	mu         sync.Mutex
	peers      map[netip.AddrPort]time.Time
	identities map[netip.AddrPort]Peer
	joined     chan struct{}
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
	s.closed.Add(1)
	context.AfterFunc(s.ctx, func() { defer s.closed.Done(); conn.Close(); send.Close() })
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
	transport := &http.Transport{TLSClientConfig: cfg.Clone(), DialContext: d.DialContext, MaxConnsPerHost: 2, IdleConnTimeout: 30 * time.Second, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 15 * time.Second, DisableCompression: true, MaxResponseHeaderBytes: 4096}
	client := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	s := &Session{ctx: ctx, cancel: cancel, local: ln.Addr().(*net.TCPAddr).AddrPort(), allow: allow, client: client, peers: make(map[netip.AddrPort]time.Time), joined: make(chan struct{}, 1)}
	if o, ok := src.(Observer); ok && validToken(o.DeviceID()) != "" {
		s.observer = o
		s.pending = make(map[string]pendingTransfer)
	}
	s.gate, _ = src.(interface{ AllowDevice(string) bool })
	requests := make(chan struct{}, 4)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receipt := strings.HasPrefix(r.URL.Path, "/v1/receipt/")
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
		if s.observer != nil && validToken(r.Header.Get("X-WF-Device")) != "" {
			w.Header().Set("X-WF-Device", s.observer.DeviceID())
			if r.Header.Get("X-WF-Names") == "1" {
				w.Header().Set("X-WF-Name", encodedName(s.observer))
			}
		}
		device := validToken(r.Header.Get("X-WF-Device"))
		if r.URL.Path != "/v1/device" && !s.permits(device) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		switch {
		case r.URL.Path == "/v2/cloud":
			cloud, ok := src.(interface{ CloudData(string) []byte })
			if !ok || s.observer == nil || device == "" || device == s.observer.DeviceID() {
				http.NotFound(w, r)
				return
			}
			data := cloud.CloudData(device)
			if len(data) == 0 || len(data) > maxCloud || !s.permits(device) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Header().Set("Content-Length", fmt.Sprint(len(data)))
			_, _ = w.Write(data)
		case r.URL.Path == "/v1/device":
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Length", "0")
			w.WriteHeader(http.StatusOK)
		case receipt:
			// Peers fetch their single-use receipt only after saving. No request body.
			w.Header().Set("Cache-Control", "no-store")
			if !s.confirm(r) {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Length", "0")
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == "/v1/list":
			var ids []ID
			var sizes map[ID]int64
			if z, ok := src.(interface{ Sizes() map[ID]int64 }); ok && r.Header.Get("X-WF-Sizes") == "1" {
				sizes = z.Sizes()
				for id := range sizes {
					ids = append(ids, id)
				}
				w.Header().Set("X-WF-Sizes", "1")
			} else {
				ids = src.List()
			}
			if len(ids) > maxItems {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			width := 32
			if sizes != nil {
				width = 36
			}
			w.Header().Set("Content-Length", fmt.Sprint(len(ids)*width))
			for i, id := range ids {
				if i%512 == 0 && !s.permits(device) {
					return
				}
				if _, err := w.Write(id[:]); err != nil {
					return
				}
				if sizes != nil {
					var n [4]byte
					binary.BigEndian.PutUint32(n[:], uint32(sizes[id]))
					if _, e := w.Write(n[:]); e != nil {
						return
					}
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
					s.serveImage(w, r, src, device, ID(raw), f, ext, size)
					return
				}
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	})
	server := &http.Server{Handler: handler, TLSConfig: cfg, BaseContext: func(net.Listener) context.Context { return ctx }, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 4096}
	s.closed.Add(1)
	context.AfterFunc(ctx, func() { defer s.closed.Done(); ln.Close(); server.Close(); transport.CloseIdleConnections() })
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
func (s *Session) Close()                  { s.cancel(); s.closed.Wait() }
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
		addr := netip.AddrPortFrom(remote.Addr(), port)
		if s.remember(addr, now) && s.observer != nil {
			// Resolve even if a large directory is still being indexed.
			go func() {
				if res, e := s.fetch(addr, "/v1/device", 0); e == nil {
					res.Body.Close()
				}
			}()
		}
	}
}
func (s *Session) remember(a netip.AddrPort, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, known := s.peers[a]; known || len(s.peers) < maxPeers {
		s.peers[a] = now
		if !known || now.Sub(last) > 16*time.Second {
			delete(s.identities, a)
			select {
			case s.joined <- struct{}{}:
			default:
			}
			return true
		}
	}
	return false
}
func (s *Session) Peers() []netip.AddrPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	var peers []netip.AddrPort
	for a, t := range s.peers {
		if time.Since(t) > 16*time.Second {
			delete(s.peers, a)
			delete(s.identities, a)
			continue
		}
		peers = append(peers, a)
	}
	sort.Slice(peers, func(i, j int) bool { return peers[i].Compare(peers[j]) < 0 })
	return peers
}
func (s *Session) fetch(a netip.AddrPort, path string, max int) (*http.Response, error) {
	return s.request(a, path, max, 0)
}
func (s *Session) request(a netip.AddrPort, path string, max int, offset int64) (*http.Response, error) {
	if !s.allow(a.Addr()) {
		return nil, ErrAddress
	}
	req, err := http.NewRequestWithContext(s.ctx, http.MethodGet, "https://"+a.String()+path, nil)
	if err != nil {
		return nil, err
	}
	if s.observer != nil {
		req.Header.Set("X-WF-Device", s.observer.DeviceID())
		req.Header.Set("X-WF-Names", "1")
		if strings.HasPrefix(path, "/v1/image/") && s.supportsNames(a) {
			req.Header.Set("X-WF-Name", encodedName(s.observer))
		}
	}
	if path == "/v1/list" {
		req.Header.Set("X-WF-Sizes", "1")
	}
	client := s.client
	image := strings.HasPrefix(path, "/v1/image/")
	if image {
		if offset > 0 {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		}
		// A low-bandwidth peer can take longer than the default request timeout.
		// Reset an idle deadline on each chunk, while keeping a hard upper bound.
		clone := *client
		clone.Timeout = 75 * time.Minute
		client = &clone
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	peerID := validToken(res.Header.Get("X-WF-Device"))
	if path == "/v1/device" || path == "/v1/list" {
		s.notePeer(a, peerID, res.Header.Get("X-WF-Name"))
	}
	// 19.15 returns its ID on the 404 response for this newer capability.
	if path == "/v1/device" && res.StatusCode == http.StatusNotFound && peerID != "" {
		return res, nil
	}
	if res.StatusCode == http.StatusForbidden || path != "/v1/device" && !s.permits(peerID) {
		res.Body.Close()
		return nil, errDevice
	}
	if res.StatusCode != http.StatusOK && !(image && offset > 0 && res.StatusCode == http.StatusPartialContent) || res.ContentLength > int64(max) {
		res.Body.Close()
		return nil, errors.New("对方暂时无法提供图片")
	}
	if image && res.StatusCode == http.StatusPartialContent {
		n := offset + res.ContentLength
		if res.ContentLength <= 0 || n > MaxBytes || res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", offset, n-1, n) {
			res.Body.Close()
			return nil, errors.New("无效的续传范围")
		}
	}
	return res, nil
}
func (s *Session) List(a netip.AddrPort) ([]ID, error) {
	ids, _, err := s.manifest(a)
	return ids, err
}
func (s *Session) manifest(a netip.AddrPort) ([]ID, []int64, error) {
	res, e := s.fetch(a, "/v1/list", maxItems*36)
	if e != nil {
		return nil, nil, e
	}
	defer res.Body.Close()
	width := 32
	if res.Header.Get("X-WF-Sizes") == "1" {
		width = 36
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, int64(maxItems*width+1)))
	if e != nil {
		return nil, nil, e
	}
	if len(b)%width != 0 {
		return nil, nil, errors.New("无效的壁纸清单")
	}
	ids := make([]ID, len(b)/width)
	sizes := make([]int64, len(ids))
	for i := range ids {
		copy(ids[i][:], b[i*width:])
		if width == 36 {
			n := binary.BigEndian.Uint32(b[i*width+32:])
			if n <= MaxBytes {
				sizes[i] = int64(n)
			}
		}
	}
	return ids, sizes, nil
}

// A library must accept simultaneous downloads of distinct IDs. Successful
// saves become visible before the receiver confirms them.
type Library interface {
	Source
	Has(ID) bool
	Save(context.Context, ID, string, int64, io.Reader) error
}
type Progress struct {
	Online, Missing, Added, Failed int
	Duplicates, Unknown            int
	Bytes                          int64
}

func (s *Session) begin(w http.ResponseWriter, r *http.Request, id ID, n int64) Transfer {
	if s.observer == nil {
		return Transfer{}
	}
	addr, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return Transfer{}
	}
	row := transfer(r.Header.Get("X-WF-Device"), addr.Addr(), id, n)
	if row.Device != "" {
		row.Name = decodedName(r.Header.Get("X-WF-Name"))
		s.receipts.Lock()
		defer s.receipts.Unlock()
		if len(s.pending) >= 256 {
			for key, p := range s.pending {
				if p.sent && row.At.Sub(p.row.At) > time.Minute {
					delete(s.pending, key)
				}
			}
		}
		if len(s.pending) < 4096 {
			row.Ticket = NewCode()
			s.pending[row.Ticket] = pendingTransfer{row: row}
			w.Header().Set("X-WF-Receipt", row.Ticket)
		}
	}
	return row
}
func (s *Session) finish(row Transfer, ok bool) {
	if row.Digest == "" {
		return
	}
	s.receipts.Lock()
	defer s.receipts.Unlock()
	p := s.pending[row.Ticket]
	if !ok || p.ack {
		delete(s.pending, row.Ticket)
	} else if row.Ticket != "" {
		p.sent = true
		p.row.At = time.Now()
		s.pending[row.Ticket] = p
	}
	if ok {
		row.At = time.Now()
		row.Confirmed = p.ack
		s.observer.RecordTransfer(row)
	}
}

// A receipt only confirms the exact stream issued to the same peer.
// A fast client can acknowledge before CopyN returns on the server.
func (s *Session) confirm(r *http.Request) bool {
	ticket := validToken(strings.TrimPrefix(r.URL.Path, "/v1/receipt/"))
	addr, e := netip.ParseAddrPort(r.RemoteAddr)
	if ticket == "" || e != nil {
		return false
	}
	s.receipts.Lock()
	defer s.receipts.Unlock()
	p, ok := s.pending[ticket]
	if !ok || p.ack || p.row.Device != r.Header.Get("X-WF-Device") || p.row.Address != addr.Addr().String() || p.sent && time.Since(p.row.At) > time.Minute {
		return false
	}
	if p.sent {
		delete(s.pending, ticket)
		p.row.Confirmed = true
		s.observer.RecordTransfer(p.row)
	} else {
		p.ack = true
		s.pending[ticket] = p
	}
	return true
}
func (s *Session) saved(a netip.AddrPort, id ID, res *http.Response) {
	if s.observer == nil {
		return
	}
	row := transfer(res.Header.Get("X-WF-Device"), a.Addr(), id, res.ContentLength)
	if row.Device != "" {
		row.Name = decodedName(res.Header.Get("X-WF-Name"))
	}
	row.Received = true
	s.observer.RecordTransfer(row)
	if ticket := validToken(res.Header.Get("X-WF-Receipt")); ticket != "" && row.Device != "" {
		// An unacknowledged save remains successful locally. Never re-fetch the image.
		if reply, e := s.fetch(a, "/v1/receipt/"+ticket, 0); e == nil {
			reply.Body.Close()
		}
	}
}

const maxCloud = 16 << 20

var errDevice = errors.New("请确认双方设备授权")

func (s *Session) permits(device string) bool {
	return s.gate == nil || s.gate.AllowDevice(device)
}

// Resolve the requesting peer before sending any per-image identifier.
// A v1 peer may lack /v1/device. Its list response still goes through the
// same local policy, including the explicit legacy (empty ID) decision.
func (s *Session) identify(a netip.AddrPort) string {
	if s.observer == nil {
		return ""
	}
	if res, err := s.fetch(a, "/v1/device", 0); err == nil {
		res.Body.Close()
		return validToken(res.Header.Get("X-WF-Device"))
	}
	return ""
}
func (s *Session) CloudPull(consume func(peerID string, data []byte)) {
	if consume == nil || s.observer == nil {
		return
	}
	for _, a := range s.Peers() {
		if s.ctx.Err() != nil {
			return
		}
		peer := s.identify(a)
		if peer == "" || peer == s.observer.DeviceID() || !s.permits(peer) {
			continue
		}
		res, e := s.fetch(a, "/v2/cloud", maxCloud)
		if e != nil {
			continue
		}
		if validToken(res.Header.Get("X-WF-Device")) != peer {
			res.Body.Close()
			continue
		}
		b, e := io.ReadAll(io.LimitReader(res.Body, maxCloud+1))
		res.Body.Close()
		if e == nil && len(b) > 0 && len(b) <= maxCloud && s.ctx.Err() == nil && s.permits(peer) {
			consume(peer, b)
		}
	}
}

func (s *Session) serveImage(w http.ResponseWriter, r *http.Request, src Source, device string, id ID, f io.Reader, ext string, size int64) {
	var offset int64
	if rg := r.Header.Get("Range"); rg != "" {
		n, err := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"), 10, 64)
		if err != nil || n <= 0 || n >= size || fmt.Sprintf("bytes=%d-", n) != rg {
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		if seeker, ok := f.(io.Seeker); ok {
			if pos, e := seeker.Seek(n, io.SeekStart); e != nil || pos != n {
				http.NotFound(w, r)
				return
			}
			offset = n
		}
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", fmt.Sprint(size-offset))
	w.Header().Set("X-WF-Format", ext)
	row := s.begin(w, r, id, size)
	if offset > 0 {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, size-1, size))
		w.WriteHeader(http.StatusPartialContent)
	}
	ctrl := http.NewResponseController(w)
	reader := &streamReader{source: f, ctx: r.Context(), limiter: limiter(src), allowed: func() bool { return s.permits(device) }, touch: func(int) { _ = ctrl.SetWriteDeadline(time.Now().Add(30 * time.Second)) }}
	n, err := io.CopyN(w, reader, size-offset)
	s.finish(row, err == nil && n == size-offset)
}

func (s *Session) download(lib Library, a netip.AddrPort, device string, id ID) error {
	if !s.permits(device) {
		return errDevice
	}
	resume, ok := lib.(resumable)
	var offset int64
	if ok {
		offset = resume.Offset(id)
	}
	path := "/v1/image/" + encoding.EncodeToString(id[:])
	res, e := s.request(a, path, MaxBytes, offset)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.ContentLength <= 0 || validToken(res.Header.Get("X-WF-Device")) != device {
		return errDevice
	}
	if res.StatusCode == http.StatusOK {
		offset = 0
	}
	size := res.ContentLength + offset
	timer := time.AfterFunc(45*time.Second, func() { res.Body.Close() })
	defer timer.Stop()
	reader := &streamReader{source: res.Body, ctx: s.ctx, limiter: limiter(lib), allowed: func() bool { return s.permits(device) }, touch: func(n int) {
		timer.Reset(45 * time.Second)
		s.track(a, int64(n))
	}}
	ext := res.Header.Get("X-WF-Format")
	if ok {
		e = resume.SaveRange(s.ctx, id, ext, size, offset, reader)
	} else {
		e = lib.Save(s.ctx, id, ext, size, reader)
	}
	if e == nil {
		res.Body.Close()
		res.ContentLength = size
		s.saved(a, id, res)
	}
	return e
}
