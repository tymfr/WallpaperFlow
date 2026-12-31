package desktop

import (
	"context"
	"errors"
	"github.com/jlaffaye/ftp"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	networkModel  = 1
	networkUpdate = 2
	networkSync   = 3
	networkLAN    = 4
)

var errOffline = errors.New("当前为完全离线模式，请在隐私中心调整网络权限，或使用离线文件。")

type privacyPolicy struct {
	Pinned                     bool `json:",omitempty"`
	Mode                       int  // 0 offline, 1 ask every time, 2 individual permissions
	Models, Updates, Automatic bool
	FileSync                   bool `json:",omitempty"`
	Days                       int
}
type privacyEvent struct {
	At      time.Time
	Purpose int
	Allowed bool
	Host    string `json:",omitempty"`
	Status  int    `json:",omitempty"`
}
type networkPermit struct {
	purpose int
	epoch   uint64
}
type permitContext struct{}
type redirectContext struct{}

var netGate struct {
	sync.Mutex
	base   string
	prefs  privacyPolicy
	events []privacyEvent
	epoch  uint64
	ctx    context.Context
	stop   context.CancelFunc
}

func defaultPrivacy() privacyPolicy { return privacyPolicy{Days: 7} }
func (p privacyPolicy) valid() bool {
	return (!p.Pinned || p.Mode == 0) && p.Mode >= 0 && p.Mode < 3 && slices.Contains([]int{1, 7, 30}, p.Days)
}
func (p privacyPolicy) allows(kind int, manual bool) bool {
	if kind == networkLAN {
		return manual && !p.Pinned && (p.Mode == 1 || p.Mode == 2 && p.FileSync)
	}
	if p.Pinned || kind != networkModel && kind != networkUpdate && kind != networkSync {
		return false
	}
	if p.Mode == 1 {
		return manual
	}
	return p.Mode == 2 && (kind == networkSync && p.FileSync || kind == networkModel && manual && p.Models || kind == networkUpdate && p.Updates && (manual || p.Automatic))
}
func privacyStart(base string) {
	p := defaultPrivacy()
	if readJSON("privacy.json", &p) != nil || !p.valid() {
		p = defaultPrivacy()
	}
	var events []privacyEvent
	if readJSON("privacy-audit.json", &events) != nil {
		events = nil
	}
	netGate.Lock()
	defer netGate.Unlock()
	netGate.base = base
	netGate.events = events
	setNetworkLocked(p)
}
func setNetworkLocked(p privacyPolicy) {
	if netGate.stop != nil {
		netGate.stop()
	}
	netGate.epoch++
	netGate.ctx, netGate.stop = context.WithCancel(context.Background())
	netGate.prefs = p
	trimAuditLocked()
}
func trimAuditLocked() {
	cutoff := time.Now().AddDate(0, 0, -netGate.prefs.Days)
	netGate.events = slices.DeleteFunc(netGate.events, func(e privacyEvent) bool {
		return e.At.Before(cutoff) || e.Purpose < networkModel || e.Purpose > networkLAN
	})
	if len(netGate.events) > 512 {
		netGate.events = slices.Clone(netGate.events[len(netGate.events)-512:])
	}
}
func persistAuditLocked() error {
	if netGate.base == "" {
		return nil
	}
	return atomicJSON(filepath.Join(netGate.base, "privacy-audit.json"), netGate.events)
}
func privacySave(p privacyPolicy) error { return saveNetworkPolicy(p, false) }
func saveNetworkPolicy(p privacyPolicy, unlock bool) error {
	if !p.valid() {
		return errors.New("无效隐私选项")
	}
	netGate.Lock()
	defer netGate.Unlock()
	if netGate.prefs.Pinned && !p.Pinned && !unlock {
		return errOffline
	}
	if p.Mode != 2 {
		p.FileSync = false
		p.Models = false
		p.Updates = false
		p.Automatic = false
	}
	if !p.Updates {
		p.Automatic = false
	}
	if netGate.base != "" {
		if err := atomicJSON(filepath.Join(netGate.base, "privacy.json"), p); err != nil {
			return err
		}
	}
	setNetworkLocked(p)
	return persistAuditLocked()
}
func networkPolicy() privacyPolicy {
	netGate.Lock()
	defer netGate.Unlock()
	if netGate.ctx == nil {
		return defaultPrivacy()
	}
	return netGate.prefs
}
func privacyStop() {
	netGate.Lock()
	defer netGate.Unlock()
	if netGate.stop != nil {
		netGate.stop()
	}
	netGate.ctx = nil
	netGate.stop = nil
	netGate.base = ""
	netGate.epoch++
	netGate.events = nil
	netGate.prefs = defaultPrivacy()
}
func issuePermit(purpose int, manual bool, confirm func() bool) (networkPermit, error) {
	p := networkPolicy()
	allowed := p.allows(purpose, manual)
	if allowed && p.Mode == 1 {
		allowed = confirm != nil && confirm()
	}
	netGate.Lock()
	defer netGate.Unlock()
	allowed = allowed && netGate.ctx != nil && p == netGate.prefs
	netGate.events = append(netGate.events, privacyEvent{At: time.Now(), Purpose: purpose, Allowed: allowed})
	trimAuditLocked()
	if err := persistAuditLocked(); err != nil {
		return networkPermit{}, err
	}
	if !allowed {
		return networkPermit{}, errOffline
	}
	return networkPermit{purpose, netGate.epoch}, nil
}
func manualPermit(h uintptr, purpose int) (networkPermit, error) {
	return issuePermit(purpose, true, func() bool {
		s := "仅本次允许连接 GitHub 下载通用模型？图片、标签与偏好留在本机。"
		if purpose == networkUpdate {
			s = "仅本次允许连接 GitHub 检查或下载安装包？"
		}
		return albumConfirm(h, tr(s)) && !privateMode() && !vaultLocked()
	})
}
func (p networkPermit) bind(parent context.Context) context.Context {
	return context.WithValue(parent, permitContext{}, p)
}
func networkFirstRequest(kind int, addr string) bool {
	switch kind {
	case networkModel:
		for _, k := range []string{"standard", "chinese"} {
			spec, _ := aiPackageFor(k)
			for _, tag := range []string{"v1.0.0", "v1.1.0"} {
				if addr == ghAssets+tag+"/"+spec.name {
					return true
				}
			}
		}
	case networkUpdate:
		if addr == ghLatest {
			return true
		}
		v, ok := strings.CutPrefix(addr, ghAssets+"v")
		if !ok {
			return false
		}
		version, _, ok := strings.Cut(v, "/")
		if !ok {
			return false
		}
		for _, field := range strings.Split(version, ".") {
			if field == "" {
				return false
			}
		}
		return len(version) <= 13 && strings.Trim(version, "0123456789.") == "" && strings.Count(version, ".") == 2 && (v == version+"/WallpaperFlow-"+version+"-x64.msi" || v == version+"/WallpaperFlow-"+version+"-x64.wfdiff" || v == version+"/SHA256SUMS.txt" || v == version+"/SHA256SUMS.txt.sig")
	}
	return false
}

type privacyStream struct {
	io.ReadCloser
	end func()
}

func (s *privacyStream) Close() error { defer s.end(); return s.ReadCloser.Close() }

// The HTTP transport accepts grants originating at a UI
// action or the explicit update scheduler. No caller-provided bodies or cookies.
func privateRoundTrip(rt http.RoundTripper, r *http.Request) (*http.Response, error) {
	grant, _ := r.Context().Value(permitContext{}).(networkPermit)
	netGate.Lock()
	lifetime := netGate.ctx
	ok := lifetime != nil && grant.epoch == netGate.epoch && (grant.purpose == networkModel || grant.purpose == networkUpdate)
	netGate.Unlock()
	if !ok || r.Method != http.MethodGet || r.Body != nil || r.ContentLength != 0 || !githubAllowed(r.URL) || r.Host != "" && r.Host != r.URL.Host {
		return nil, errOffline
	}
	redirected, _ := r.Context().Value(redirectContext{}).(bool)
	if !redirected && !networkFirstRequest(grant.purpose, r.URL.String()) {
		return nil, errOffline
	}
	ctx, cancel := context.WithCancel(r.Context())
	stop := context.AfterFunc(lifetime, cancel)
	end := func() { stop(); cancel() }
	req := r.Clone(ctx)
	req.Header = http.Header{"User-Agent": []string{"WallpaperFlow"}, "Accept-Encoding": []string{"identity"}}
	if rg := r.Header.Get("Range"); rg != "" {
		n := strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-")
		if rg != "bytes="+n+"-" || len(n) == 0 || len(n) > 10 || strings.Trim(n, "0123456789") != "" {
			end()
			return nil, errOffline
		}
		req.Header.Set("Range", rg)
	}
	if lifetime.Err() != nil {
		end()
		return nil, errOffline
	}
	resp, e := rt.RoundTrip(req)
	code := 0
	if resp != nil {
		code = resp.StatusCode
	}
	auditRequest(grant, r.URL.Hostname(), code)
	if e != nil {
		end()
		return nil, e
	}
	resp.Body = &privacyStream{resp.Body, end}
	return resp, nil
}

// Never persist request URLs, headers, redirects or query strings.
func auditRequest(g networkPermit, host string, status int) {
	netGate.Lock()
	defer netGate.Unlock()
	if g.epoch != netGate.epoch || netGate.ctx == nil {
		return
	}
	netGate.events = append(netGate.events, privacyEvent{At: time.Now(), Purpose: g.purpose, Allowed: true, Host: host, Status: status})
	trimAuditLocked()
	_ = persistAuditLocked()
}
func privacyClearAudit() error {
	netGate.Lock()
	defer netGate.Unlock()
	netGate.events = nil
	if netGate.base == "" {
		return nil
	}
	e := os.Remove(filepath.Join(netGate.base, "privacy-audit.json"))
	if os.IsNotExist(e) {
		return nil
	}
	return e
}

// File transfers use an independent, revocable grant. FTP data connections
// use the same lifetime as the control connection, including during cancellation.
func syncNetworkContext(parent context.Context, grant networkPermit) (context.Context, context.CancelFunc, error) {
	netGate.Lock()
	defer netGate.Unlock()
	if (grant.purpose != networkSync && grant.purpose != networkLAN) || netGate.ctx == nil || grant.epoch != netGate.epoch {
		return nil, nil, errOffline
	}
	ctx, cancel := context.WithCancel(grant.bind(parent))
	stop := context.AfterFunc(netGate.ctx, cancel)
	return ctx, func() { stop(); cancel() }, nil
}

type syncConn struct {
	net.Conn
	stop func() bool
}
type interfaceAddr = net.Addr

func (c *syncConn) Read(b []byte) (int, error) {
	c.SetReadDeadline(time.Now().Add(90 * time.Second))
	return c.Conn.Read(b)
}
func (c *syncConn) Write(b []byte) (int, error) {
	c.SetWriteDeadline(time.Now().Add(90 * time.Second))
	return c.Conn.Write(b)
}
func (c *syncConn) Close() error { c.stop(); return c.Conn.Close() }
func syncDial(ctx context.Context, addr string) (net.Conn, error) {
	g, _ := ctx.Value(permitContext{}).(networkPermit)
	netGate.Lock()
	ok := netGate.ctx != nil && g.epoch == netGate.epoch && g.purpose == networkSync
	netGate.Unlock()
	if !ok {
		return nil, errOffline
	}
	d := net.Dialer{Timeout: 12 * time.Second}
	c, e := d.DialContext(ctx, "tcp", addr)
	if e != nil {
		return nil, e
	}
	return &syncConn{c, context.AfterFunc(ctx, func() { c.Close() })}, nil
}
func syncAddress(host, port string) string { return net.JoinHostPort(strings.Trim(host, "[]"), port) }
func syncFTP(ctx context.Context, addr string) (*ftp.ServerConn, error) {
	return ftp.Dial(addr, ftp.DialWithTrustPasvIP(false), ftp.DialWithDialFunc(func(_, target string) (net.Conn, error) { return syncDial(ctx, target) }))
}
