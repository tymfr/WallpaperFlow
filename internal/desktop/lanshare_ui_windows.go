package desktop

import (
	"errors"
	"fmt"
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
	lanAutomatic
	lanCopy
	lanManage
	lanRecords
	lanDevices
	lanHub20
)
const lanClass = "WallpaperFlowLANShare"

type lanConfig struct {
	Receive         string `json:",omitempty"`
	Code, Address   string
	Auto            bool   `json:",omitempty"`
	Adapter, Subnet string `json:",omitempty"`
	Dirs            []string
}

func (cfg lanConfig) destination() string {
	if cfg.Receive == "" && len(cfg.Dirs) > 0 {
		return cfg.Dirs[0]
	}
	return cfg.Receive
}

type lanWindow struct {
	localName                                                uintptr
	shownName                                                string
	selection                                                lanConfig
	estimate, destination                                    uintptr
	plain                                                    uintptr
	revealed, readOnly                                       bool
	h, code, network, folder, status, peers, show, auto, tip uintptr
	buttons                                                  map[uintptr]uintptr
	bindings                                                 []lanshare.Binding
	message, lastStatus, lastPeers, lastTip, warning         string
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
	h, e := centered(lanClass, "拾景 · 局域网同享", 680, 548, 0x02c80000)
	if e != nil {
		return e
	}
	lanForm = lanWindow{h: h, buttons: map[uintptr]uintptr{}, bindings: lanshare.Bindings()}
	u := &lanForm
	var cfg lanConfig
	if readJSON(lanSettings, &cfg) != nil {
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
	u.localName = label("", 160, 18, 190, false)
	button(lanHub20, "我的设备", 358, 12, 136)
	button(lanDevices, "电脑与备注", 506, 12, 147)
	label("首台生成共享码，其他电脑填入同一个码。同组可见本机显示名，备注仅本机可见。", 24, 57, 633, false)
	label("本机地址", 24, 100, 102, false)
	addresses := []string{}
	ni := 0
	preferred, _ := cfg.pick(u.bindings)
	for i, b := range u.bindings {
		p := b.Prefix
		addresses = append(addresses, p.String()+" · "+b.Adapter)
		if p == preferred || !preferred.IsValid() && p.Addr().String() == cfg.Address {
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
	u.selection = lanConfig{Dirs: slices.Clone(cfg.Dirs), Receive: cfg.destination()}
	if len(u.selection.Dirs) == 0 && len(current.Directories) > 0 {
		u.selection.Dirs = []string{current.Directories[0]}
	}
	u.folder = label("", 134, 148, 355, false)
	button(lanManage, "管理共享目录", 506, 142, 147)
	u.destination = label("", 24, 277, 633, false)
	u.updateFolders()
	label("共享码", 24, 198, 78, false)
	u.code = formControl(h, "EDIT", cfg.Code, 0x8100a0, 104, 195, 317, 31, 0)
	u.plain = formControl(h, "EDIT", "", 0x810080, 104, 195, 317, 31, 0)
	deskShow(u.plain, false)
	for _, field := range []uintptr{u.code, u.plain} {
		send(field, 0x30, smallFont, 1)
		send(field, 0xc5, 64, 0)
	}
	button(lanNew, "生成", 430, 192, 66)
	button(lanCopy, "复制", 504, 192, 66)
	u.show = formControl(h, "BUTTON", "显示", 0x10003, 581, 196, 76, 28, lanShow)
	label("已有共享码无需重新生成。只给可信设备，子目录中的原图也会同步，可能含 GPS。", 24, 246, 636, false)
	u.auto = formControl(h, "BUTTON", "登录 Windows 后自动启动拾景并共享", 0x10003, 24, 312, 390, 28, lanAutomatic)
	setTick(u.auto, cfg.Auto)
	u.tip = label("", 24, 344, 635, false)
	u.peers = label("", 24, 378, 634, true)
	u.status = label("", 24, 406, 634, false)
	u.estimate = label("", 24, 434, 633, false)
	button(lanNow, "立即同步", 24, 477, 131)
	button(lanRecords, "收发记录 · 24h", 166, 477, 166)
	button(lanStop, "停止共享", 343, 477, 140)
	button(lanStart, "启动共享", 503, 477, 150)
	u.message = "未启动 · 关闭窗口后，已启动的共享会在后台继续"
	lanRefresh()
	displayForm(h)
	return nil
}
func (u *lanWindow) codeField() uintptr {
	if u.revealed {
		return u.plain
	}
	return u.code
}

func (u *lanWindow) reveal(on bool) {
	setTick(u.show, on)
	if on == u.revealed {
		return
	}
	old := u.codeField()
	u.revealed = on
	field := u.codeField()
	deskShow(old, false)
	setText(field, editText(old))
	setText(old, "")
	deskShow(field, true)
}

func (u *lanWindow) lockCode(lock bool) {
	if lock == u.readOnly {
		return
	}
	u.readOnly = lock
	var mode uintptr
	if lock {
		mode = 1
		u.reveal(false)
		setText(u.code, lanAuto.cfg.Code)
		u.selection = lanConfig{Dirs: slices.Clone(lanAuto.cfg.Dirs), Receive: lanAuto.cfg.destination()}
		u.updateFolders()
	}
	for _, field := range []uintptr{u.code, u.plain} {
		send(field, 0xcf, mode, 0) // EM_SETREADONLY keeps the active code selectable.
	}
}

func (u *lanWindow) copyCode(copyText func(uintptr, string, bool) error) string {
	code := strings.ToUpper(editText(u.codeField()))
	if len(code) != 26 {
		return "请先生成或填写同组的 26 位共享码"
	}
	if err := copyText(u.h, code, false); err != nil {
		return "剪贴板暂不可用，请勾选「显示」查看共享码"
	}
	return "已复制。请在其他电脑填入同一个共享码，各台只需设置一次。"
}

func lanRefresh() {
	u := &lanForm
	if u.h == 0 {
		return
	}
	note, peers := u.message, "本机共享已关闭"
	prefs := lanHistory().names.Load()
	if name := prefs.broadcastName(); u.shownName != name {
		setText(u.localName, "本机 · "+name)
		u.shownName = name
	}
	if lanAuto.cfg.Auto && !lanAuto.paused && lanAuto.waiting != "" {
		peers = "等待自动共享"
		note = lanAuto.waiting
	}
	tip := "自动共享需自定义联网权限。关闭本窗口不影响正在进行的共享。"
	if ticked(u.auto) {
		tip = "点击「启动共享」保存，登录后在原网卡、同一子网自动连接。"
		if lanAuto.cfg.Auto {
			tip = "已保存自动共享。取消勾选可关闭，拾景的登录启动项会保留。"
			if !autoStart {
				tip = "拾景的登录启动项已关闭。请在设置中重新开启登录启动。"
			}
		}
	}
	if u.warning != "" {
		tip = u.warning
	}
	if tip != u.lastTip {
		setText(u.tip, tip)
		u.lastTip = tip
	}
	if j := sharing; j != nil {
		note, _ = j.note.Load().(string)
		peers = "正在发现同组电脑 · 请保持各台电脑的共享已启动"
		var names []string
		for _, p := range lanLivePeers() {
			c := prefs.computer(p.Device, p.Address, p.Name, true)
			title := c.title()
			if title != p.Address {
				title += " · " + p.Address
			}
			names = append(names, title)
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
	estimate := "默认只补缺 · 打开「我的设备」管理同步内容和处理请求"
	if sharing != nil && sharing.disk != nil {
		if line, ok := sharing.disk.estimate.Load().(string); ok {
			estimate = line
		}
	}
	if recentLAN != nil && recentLAN.failed.Load() {
		estimate = "收发记录暂时无法保存，请检查本机数据目录"
	}
	if editText(u.estimate) != estimate {
		setText(u.estimate, estimate)
	}
	u.lockCode(sharing != nil)
	for _, h := range []uintptr{u.network, u.buttons[lanNew], u.buttons[lanStart]} {
		enable(h, sharing == nil)
	}
	enable(u.buttons[lanNow], sharing != nil)
	if lanAuto.cfg.Auto && !lanAuto.paused {
		if editText(u.buttons[lanStop]) != "暂停至重启" {
			setText(u.buttons[lanStop], "暂停至重启")
		}
	} else if editText(u.buttons[lanStop]) != "停止共享" {
		setText(u.buttons[lanStop], "停止共享")
	}
	enable(u.buttons[lanStop], sharing != nil || lanAuto.cfg.Auto && !lanAuto.paused)
}
func lanBegin() error {
	u := &lanForm
	if sharing != nil {
		return nil
	}
	if !networkPolicy().allows(networkLAN, true) {
		return errors.New("请在联网权限中选「每次询问」，或在自定义中启用「文件同步与局域网」")
	}
	ni := selected(u.network)
	if ni >= len(u.bindings) {
		return errors.New("请检查局域网连接和绑定目录，重新打开此窗口")
	}
	p := u.bindings[ni].Prefix
	cfg := lanConfig{Code: strings.ToUpper(editText(u.codeField())), Address: p.Addr().String(), Dirs: slices.Clone(u.selection.Dirs), Receive: u.selection.destination(), Auto: ticked(u.auto), Adapter: u.bindings[ni].Adapter, Subnet: p.Masked().String()}
	if cfg.Auto && !networkPolicy().allows(networkLAN, false) {
		return errors.New(lanNeedPermission)
	}
	if len(cfg.Code) != 26 {
		return errors.New("请先生成共享码，或输入其他电脑的 26 位共享码")
	}
	if e := cfg.validateRoots(); e != nil {
		return e
	}
	msg := "同组设备可见本机显示名「" + lanHistory().names.Load().broadcastName() + "」，并将互相复制以下目录及子目录的照片原件，可能包含 GPS 位置。\n\n" + strings.Join(cfg.Dirs, "\n") + "\n\n收到的照片会保留在 " + filepath.Join(cfg.destination(), "局域网同享") + "。只与信任的设备共享，确认启动？"
	if cfg.Auto {
		msg += "\n\n同时开启拾景登录启动。以后登录 Windows 后，将在相同网卡和子网自动同步，无需再次确认。"
	}
	h := u.h
	if !albumConfirm(h, msg) || h != u.h || privateMode() || vaultLocked() {
		return nil
	}
	if e := startLAN(cfg, p, true); e != nil {
		return e
	}
	u.reveal(false)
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
		u.warning = ""
		switch w & 0xffff {
		case lanHub20:
			openCloud20()
		case lanManage, lanRecords, lanDevices:
			if e := openLANDetails(w & 0xffff); e != nil {
				u.warning = e.Error()
			}
		case lanAutomatic:
			if err := lanChangeAuto(u); err != nil {
				setTick(u.auto, lanAuto.cfg.Auto)
				u.warning = err.Error()
			}
		case 2:
			send(h, wmClose, 0, 0)
			return 0
		case lanNew:
			if sharing == nil {
				u.reveal(true)
				setText(u.plain, lanshare.NewCode())
				u.message = "请在其他电脑输入同一个共享码，确认后再启动共享"
			}
		case lanShow:
			u.reveal(ticked(u.show))
		case lanCopy:
			u.warning = u.copyCode(localClipboard)
		case lanPolicy:
			if e := openPrivacyCenter(); e != nil {
				u.message = e.Error()
			} else if privacyView != nil {
				privacyView.page = pvNetwork
				privacyView.refresh()
			}
		case lanStart:
			if e := lanBegin(); e != nil {
				u.warning = e.Error()
			}
		case lanStop:
			lanAuto.paused = true
			lanAuto.waiting = ""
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
			closeLANDetails()
			lanForm = lanWindow{}
		}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
