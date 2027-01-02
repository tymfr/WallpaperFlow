package desktop

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"time"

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
	lanLayout
	selection                    lanConfig
	plain                        uintptr
	revealed, readOnly           bool
	h, code, network, show, auto uintptr
	buttons                      map[uintptr]uintptr
	bindings                     []lanshare.Binding
	message, warning             string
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
	width, height := int32(1232), int32(800)
	if target, ok := popupLocation(); ok {
		width = min(width, max(lanMinW, target.work.Right-target.work.Left-48))
		height = min(height, max(lanMinH, target.work.Bottom-target.work.Top-64))
	}
	h, e := createSettingsForm(0, lanClass, "拾景 · 局域网同享", width, height, settingsFrame, 0)
	if e != nil {
		return e
	}
	lanForm = lanWindow{h: h, buttons: map[uintptr]uintptr{}, bindings: lanshare.Bindings()}
	u := &lanForm
	var cfg lanConfig
	if readJSON(lanSettings, &cfg) != nil {
		cfg = lanConfig{}
	}
	u.buildShell(width, height)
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
	u.selection = lanConfig{Dirs: slices.Clone(cfg.Dirs), Receive: cfg.destination()}
	if len(u.selection.Dirs) == 0 && len(current.Directories) > 0 {
		u.selection.Dirs = []string{current.Directories[0]}
	}
	u.code = formControl(h, "EDIT", cfg.Code, 0x8100a0, 104, 195, 317, 31, 0)
	u.plain = formControl(h, "EDIT", "", 0x810080, 104, 195, 317, 31, 0)
	deskShow(u.plain, false)
	for _, field := range []uintptr{u.code, u.plain} {
		send(field, 0x30, smallFont, 1)
		send(field, 0xc5, 64, 0)
	}
	u.show = formControl(h, "BUTTON", "显示", 0x10003, 581, 196, 76, 28, lanShow)
	u.auto = settingCheck(h, lanAutomatic, "登录后自动共享", 0, 0, 46, 32)
	setTick(u.auto, cfg.Auto)
	u.page = lanHub20
	u.refreshDevices()
	u.layout()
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
	deskShow(field, u.page == lanConnection)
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
	u.refreshDevices()
	u.lockCode(sharing != nil)
	if u.running != (sharing != nil) || u.waiting != (lanAuto.cfg.Auto && !lanAuto.paused) {
		u.running = sharing != nil
		u.waiting = lanAuto.cfg.Auto && !lanAuto.paused
		if !u.running && (u.page == chProfile || u.page == chReview || u.page == chTransfers) {
			u.page = lanHub20
		}
		u.layout()
	}
	user.NewProc("EnableWindow").Call(u.network, boolWord(sharing == nil))
	cloudSet20(u.buttons[lanStop], map[bool]string{true: "暂停至重启", false: "停止共享"}[u.waiting])
	u.notice()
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
	if h == lanForm.h {
		if handled, result := lanForm.shellMessage(msg, w, l); handled {
			return result
		}
	}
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
		case lanHub20, lanManage, lanRecords, chProfile, chReview, lanConnection:
			u.navigate(w & 65535)
			return 0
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
				u.warning = "共享码已生成。其他电脑填入同一个码即可加入。"
			}
		case lanShow:
			u.reveal(ticked(u.show))
		case lanCopy:
			u.warning = u.copyCode(localClipboard)
		case lanPolicy:
			if e := openPrivacyCenter(); e != nil {
				u.warning = e.Error()
			} else if privacyView != nil {
				privacyView.page = pvNetwork
				privacyView.refresh()
			}
		case lanStart:
			if u.page == lanHub20 && len(editText(u.codeField())) != 26 {
				u.navigate(lanConnection)
				return 0
			}
			if e := lanBegin(); e != nil {
				u.warning = e.Error()
			} else if sharing != nil {
				u.navigate(lanHub20)
			}
		case lanStop:
			lanAuto.paused = true
			lanAuto.waiting = ""
			stopLAN("共享已停止，收到的照片已保留")
		case lanNow:
			u.syncNoticeUntil = time.Now().Add(3 * time.Second)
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
