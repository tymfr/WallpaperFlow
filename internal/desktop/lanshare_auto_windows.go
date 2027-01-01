package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"time"

	"photo-rotator/internal/lanshare"
)

const lanSettings = "lan-share.json"
const lanNeedPermission = "自动共享需在「联网权限」选择自定义，再勾选「文件同步与局域网」"

type lanAutoState struct {
	cfg     lanConfig
	next    time.Time
	paused  bool
	waiting string
}

var lanAuto lanAutoState

func initLANAuto(mode string) {
	lanAuto = lanAutoState{paused: mode != "startup" && mode != "launch"}
	// A plaintext import must never authorize unattended sharing.
	path := dataPath(lanSettings)
	if privateInput(path) != nil {
		return
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) {
		return
	}
	data, err := unprotectLocal(raw[len(privateHeader):])
	var cfg lanConfig
	if err == nil && json.Unmarshal(data, &cfg) == nil && cfg.Auto && len(cfg.Dirs) > 0 && len(cfg.Code) == 26 {
		lanAuto.cfg = cfg
	}
}

func (cfg lanConfig) pick(available []lanshare.Binding) (netip.Prefix, bool) {
	// Never fall back to the first available NIC, including a VPN.
	var candidate netip.Prefix
	count := 0
	for _, b := range available {
		if b.Adapter == "" || b.Adapter != cfg.Adapter || b.Prefix.Masked().String() != cfg.Subnet {
			continue
		}
		if b.Prefix.Addr().String() == cfg.Address {
			return b.Prefix, true
		}
		candidate = b.Prefix
		count++
	}
	return candidate, count == 1
}
func (cfg lanConfig) validateRoots() error {
	if len(cfg.Dirs) == 0 || pathIndex(cfg.Dirs, cfg.destination()) < 0 {
		return errors.New("请先选择壁纸目录")
	}
	out := filepath.Join(cfg.destination(), "局域网同享")
	if pathIndex(current.Directories, out) >= 0 && pathIndex(cfg.Dirs, out) < 0 {
		return errors.New("接收子目录已单独绑定，请选中该目录或更换接收位置")
	}
	ready := false
	for _, root := range cfg.Dirs {
		if pathIndex(current.Directories, root) < 0 || vaultHidden(root) {
			return errors.New("请检查共享目录是否仍是本机已绑定的普通目录")
		}
		if lanAvailable(root) {
			ready = true
		}
	}
	if !ready {
		return errors.New("壁纸目录暂不可用")
	}
	return nil
}

func lanWake() {
	if !lanAuto.cfg.Auto || lanAuto.paused {
		return
	}
	if sharing != nil {
		stopLAN("正在重新连接局域网")
	}
	lanAuto.next = time.Time{}
}

func (a *lanAutoState) resume(now time.Time, bindings func() []lanshare.Binding, start func(lanConfig, netip.Prefix) error) {
	if !a.cfg.Auto || a.paused || sharing != nil || now.Before(a.next) || privateMode() || vaultLocked() {
		return
	}
	a.next = now.Add(10 * time.Second)
	if !networkPolicy().allows(networkLAN, false) {
		a.waiting = lanNeedPermission
		return
	}
	p, ok := a.cfg.pick(bindings())
	if !ok {
		a.waiting = "等待原网卡接入 " + a.cfg.Subnet + "，连接后会自动重试"
		return
	}
	if e := a.cfg.validateRoots(); e != nil {
		a.waiting = e.Error() + "，稍后自动重试"
		return
	}
	if e := start(a.cfg, p); e != nil {
		a.waiting = e.Error() + "，稍后自动重试"
		a.next = now.Add(30 * time.Second)
		return
	}
	a.waiting = ""
}

func tryLANAuto(now time.Time) {
	before := lanAuto.waiting
	lanAuto.resume(now, lanshare.Bindings, func(cfg lanConfig, p netip.Prefix) error {
		return startLAN(cfg, p, false)
	})
	if sharing != nil || lanAuto.waiting != before {
		lanRefresh()
	}
}

// A new login entry is created only after the explicit consent dialog.
// Turning sharing off leaves the user's wallpaper startup preference alone.
func saveLAN(cfg lanConfig) error {
	return saveLANWith(cfg, startupEnabled, setLoginStartup)
}

func saveLANWith(cfg lanConfig, startupEnabled func() bool, setLoginStartup func(bool) error) error {
	added := cfg.Auto && !startupEnabled()
	if added {
		if err := setLoginStartup(true); err != nil {
			return err
		}
	}
	if err := atomicJSON(dataPath(lanSettings), cfg); err != nil {
		if added {
			return errors.Join(err, setLoginStartup(false))
		}
		return err
	}
	lanAuto = lanAutoState{cfg: cfg}
	return nil
}
func startLAN(cfg lanConfig, p netip.Prefix, manual bool) error {
	if sharing != nil || privateMode() || vaultLocked() || (!manual && !cfg.Auto) {
		return errOffline
	}
	if err := cfg.validateRoots(); err != nil {
		return err
	}
	if !slices.Contains(lanshare.Bindings(), lanshare.Binding{Adapter: cfg.Adapter, Prefix: p}) || cfg.Subnet != p.Masked().String() {
		return lanshare.ErrAddress
	}
	if cfg.Auto && !networkPolicy().allows(networkLAN, false) {
		return errors.New(lanNeedPermission)
	}
	permit, e := issuePermit(networkLAN, manual, func() bool { return manual })
	if e != nil {
		return e
	}
	ctx, cancel, e := syncNetworkContext(context.Background(), permit)
	if e != nil {
		return e
	}
	disk := lanNewDisk(cfg.Dirs)
	disk.limitToSelection(current.Directories)
	disk.out = filepath.Join(cfg.destination(), "局域网同享")
	disk.history = lanHistory()
	if err := disk.initCloud20(cfg.Code); err != nil {
		cancel()
		return err
	}
	session, e := lanshare.Start(ctx, p, cfg.Code, disk)
	if e != nil {
		cancel()
		return e
	}
	if manual {
		if e = saveLAN(cfg); e != nil {
			session.Close()
			cancel()
			return e
		}
	}
	j := &lanJob{session: session, cancel: cancel, disk: disk, network: lanshare.Binding{Adapter: cfg.Adapter, Prefix: p}, refresh: make(chan struct{}, 1)}
	sharing = j
	j.note.Store("正在核对本机照片…")
	go j.run(ctx)
	return nil
}

func lanChangeAuto(u *lanWindow) error {
	on := ticked(u.auto)
	if on && !networkPolicy().allows(networkLAN, false) {
		return errors.New(lanNeedPermission)
	}
	if sharing == nil && (on || !lanAuto.cfg.Auto) {
		u.message = "点击「启动共享」确认并保存设置"
		return nil
	}
	cfg := lanAuto.cfg
	if on {
		h, job := u.h, sharing
		if !albumConfirm(h, "允许登录 Windows 后自动启动拾景，使用当前共享码和目录在原网卡、同一子网自动同步原图？原图可能包含 GPS 信息。") || sharing != job || privateMode() || vaultLocked() || u.h != h {
			return errors.New("未启用自动共享")
		}
		if !networkPolicy().allows(networkLAN, false) {
			return errors.New(lanNeedPermission)
		}
	}
	cfg.Auto = on
	if err := saveLAN(cfg); err != nil {
		return err
	}
	if !on {
		u.message = "已关闭自动共享，拾景的登录启动设置不变"
	}
	return nil
}
