package desktop

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"photo-rotator/internal/lanshare"
)

const (
	idLANShare = 28473
	lanNew     = 28510 + iota
	lanShow
	lanStart
	lanStop
	lanNow
	lanPolicy
)
const lanClass = "WallpaperFlowLANShare"

type lanConfig struct {
	Code, Address string
	Dirs          []string
}
type lanWindow struct {
	h, code, network, folder, status, peers, show uintptr
	buttons                                       map[uintptr]uintptr
	networks                                      []netip.Prefix
	roots                                         [][]string
	message, lastStatus, lastPeers                string
}

var lanForm lanWindow
var lanRegistered bool

func openLANShare() error {
	if privateMode() || vaultLocked() {
		return errors.New("请先退出安全模式并解锁拾景")
	}
	if lanForm.h != 0 {
		displayForm(lanForm.h)
		return nil
	}
	if !lanRegistered {
		if e := register(lanClass, lanProc, whiteBrush); e != nil {
			return e
		}
		lanRegistered = true
	}
	h, e := centered(lanClass, "拾景 · 局域网同享", 680, 512, 0x02c80000)
	if e != nil {
		return e
	}
	lanForm = lanWindow{h: h, buttons: map[uintptr]uintptr{}, networks: lanshare.Networks()}
	u := &lanForm
	var cfg lanConfig
	if readJSON("lan-share.json", &cfg) != nil {
		cfg = lanConfig{}
	}
	label := func(title string, x, y, w int32, bold bool) uintptr {
		ctrl := formControl(h, "STATIC", title, 0x4080, x, y, w, 26, 0)
		if bold {
			send(ctrl, 0x30, boldFont, 1)
		}
		return ctrl
	}
	button := func(id uintptr, title string, x, y, w int32) {
		u.buttons[id] = formControl(h, "BUTTON", title, 0x1000b, x, y, w, 36, id)
	}
	label("局域网同享", 24, 18, 252, true)
	label("共享照片库，独立轮换", 306, 18, 350, false)
	label("在可信局域网内使用。第一台生成共享码，其他电脑填入相同的码。", 24, 54, 633, false)
	label("本机地址", 24, 100, 102, false)
	addresses := []string{}
	ni := 0
	for i, p := range u.networks {
		addresses = append(addresses, p.String())
		if p.Addr().String() == cfg.Address {
			ni = i
		}
	}
	if len(addresses) == 0 {
		addresses = []string{"未找到局域网 IPv4 地址"}
	}
	u.network = formCombo(h, 134, 98, 294, addresses, 0)
	setSelection(u.network, ni)
	button(lanPolicy, "联网权限", 506, 93, 147)
	label("壁纸目录", 24, 148, 104, false)
	names := []string{}
	fi := 0
	for i, root := range current.Directories {
		names = append(names, root)
		u.roots = append(u.roots, []string{root})
		if slices.Equal(cfg.Dirs, []string{root}) {
			fi = i
		}
	}
	if len(current.Directories) > 1 {
		names = append(names, "全部绑定目录 · 收到的原图存入第一目录")
		u.roots = append(u.roots, slices.Clone(current.Directories))
		if slices.Equal(cfg.Dirs, current.Directories) {
			fi = len(names) - 1
		}
	}
	if len(names) == 0 {
		names = []string{"请先在首页绑定壁纸目录"}
	}
	u.folder = formCombo(h, 134, 146, 519, names, 0)
	setSelection(u.folder, fi)
	label("共享码", 24, 198, 102, false)
	u.code = formControl(h, "EDIT", cfg.Code, 0x8100a0, 134, 195, 323, 31, 0)
	send(u.code, 0xc5, 64, 0)
	button(lanNew, "生成", 468, 192, 83)
	u.show = formControl(h, "BUTTON", "显示", 0x10003, 568, 196, 87, 28, lanShow)
	label("自动同步子目录中的原图，保留 EXIF 和位置。请勿向组外透露共享码。", 24, 246, 636, false)
	label("新图存入「局域网同享」子目录。只补缺，不同步删除，删掉的图可能再次补回。", 24, 277, 636, false)
	u.peers = label("", 24, 329, 634, true)
	u.status = label("", 24, 365, 634, false)
	button(lanNow, "立即同步", 24, 443, 131)
	button(lanStop, "停止共享", 343, 443, 140)
	button(lanStart, "启动共享", 503, 443, 150)
	u.message = "未启动 · 关闭窗口后，已启动的共享会在后台继续"
	lanRefresh()
	displayForm(h)
	return nil
}
func lanRefresh() {
	u := &lanForm
	if u.h == 0 {
		return
	}
	note, peers := u.message, "本机共享已关闭"
	if j := sharing; j != nil {
		note, _ = j.note.Load().(string)
		peers = "正在发现同组电脑 · 请保持各台电脑的共享已启动"
		var names []string
		for _, a := range j.session.Peers() {
			names = append(names, a.Addr().String())
		}
		if len(names) > 0 {
			peers = fmt.Sprintf("已发现 %d 台   %s", len(names), strings.Join(names, "    "))
		}
	}
	if note != u.lastStatus {
		setText(u.status, note)
		u.lastStatus = note
	}
	if peers != u.lastPeers {
		setText(u.peers, peers)
		u.lastPeers = peers
	}
	enable := func(h uintptr, on bool) {
		var v uintptr
		if on {
			v = 1
		}
		old, _, _ := user.NewProc("IsWindowEnabled").Call(h)
		if (old != 0) != on {
			user.NewProc("EnableWindow").Call(h, v)
		}
	}
	for _, h := range []uintptr{u.code, u.network, u.folder, u.buttons[lanNew], u.buttons[lanStart]} {
		enable(h, sharing == nil)
	}
	enable(u.buttons[lanNow], sharing != nil)
	enable(u.buttons[lanStop], sharing != nil)
}
func lanBegin() error {
	u := &lanForm
	if sharing != nil {
		return nil
	}
	if !networkPolicy().allows(networkLAN, true) {
		return errors.New("请在联网权限中选「每次询问」，或在自定义中启用「文件同步与局域网」")
	}
	ni, fi := selected(u.network), selected(u.folder)
	if ni >= len(u.networks) || fi >= len(u.roots) {
		return errors.New("请检查局域网连接和绑定目录，重新打开此窗口")
	}
	p := u.networks[ni]
	cfg := lanConfig{strings.ToUpper(strings.TrimSpace(editText(u.code))), p.Addr().String(), u.roots[fi]}
	if len(cfg.Code) != 26 {
		return errors.New("请先生成共享码，或输入其他电脑的 26 位共享码")
	}
	for _, root := range cfg.Dirs {
		if pathIndex(current.Directories, root) < 0 || vaultHidden(root) || !privacyLocalPath(root) || syncParents(root) != nil {
			return errors.New("请重新选择本机绑定的壁纸目录")
		}
		if info, e := os.Stat(root); e != nil || !info.IsDir() {
			return errors.New("壁纸目录不可用")
		}
	}
	msg := "同组设备将互相复制以下目录及子目录的照片原件，可能包含 GPS 位置。\n\n" + strings.Join(cfg.Dirs, "\n") + "\n\n收到的照片会保留在 " + filepath.Join(cfg.Dirs[0], "局域网同享") + "。只与信任的设备共享，确认启动？"
	h := u.h
	if !albumConfirm(h, msg) || h != u.h || privateMode() || vaultLocked() {
		return nil
	}
	permit, e := issuePermit(networkLAN, true, func() bool { return true })
	if e != nil {
		return e
	}
	ctx, cancel, e := syncNetworkContext(context.Background(), permit)
	if e != nil {
		return e
	}
	disk := lanNewDisk(cfg.Dirs)
	session, e := lanshare.Start(ctx, p, cfg.Code, disk)
	if e != nil {
		cancel()
		return e
	}
	if e = atomicJSON(dataPath("lan-share.json"), cfg); e != nil {
		session.Close()
		cancel()
		return errors.New("无法保存本机共享设置")
	}
	j := &lanJob{session: session, cancel: cancel, disk: disk, network: p, refresh: make(chan struct{}, 1)}
	sharing = j
	j.note.Store("正在核对本机照片…")
	setTick(u.show, false)
	send(u.code, 0xcc, 0x25cf, 0)
	go j.run(ctx)
	return nil
}
func lanProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		u := &lanForm
		if h != u.h || w>>16 != 0 || privateMode() || vaultLocked() {
			return 0
		}
		switch w & 0xffff {
		case 2:
			send(h, wmClose, 0, 0)
			return 0
		case lanNew:
			if sharing == nil {
				setText(u.code, lanshare.NewCode())
				setTick(u.show, true)
				send(u.code, 0xcc, 0, 0)
				u.message = "请在其他电脑输入同一个共享码，确认后再启动共享"
			}
		case lanShow:
			ch := uintptr(0x25cf)
			if ticked(u.show) {
				ch = 0
			}
			send(u.code, 0xcc, ch, 0)
		case lanPolicy:
			if e := openPrivacyCenter(); e != nil {
				u.message = e.Error()
			} else if privacyView != nil {
				privacyView.page = pvNetwork
				privacyView.refresh()
			}
		case lanStart:
			if e := lanBegin(); e != nil {
				u.message = e.Error()
			}
		case lanStop:
			stopLAN("共享已停止，收到的照片已保留")
		case lanNow:
			if j := sharing; j != nil {
				select {
				case j.refresh <- struct{}{}:
				default:
				}
			}
		}
		lanRefresh()
	case wmDestroy:
		if h == lanForm.h {
			lanForm = lanWindow{}
		}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
