package desktop

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func (t syncTask) sameServers(other syncTask) bool {
	for i, e := range t.Ends {
		old := other.Ends[i]
		e.Secret = ""
		old.Secret = ""
		if old != e {
			return false
		}
	}
	return true
}
func syncPermission(t syncTask, manual bool) (networkPermit, error) {
	return issuePermit(networkSync, manual, func() bool {
		if syncUI == nil {
			return false
		}
		host := syncUI.h
		if endpointUI != nil {
			host = endpointUI.h
		}
		return albumConfirm(host, "仅本次允许访问以下位置并按当前操作传输文件？\n"+t.Ends[0].label()+"  ↔  "+t.Ends[1].label())
	})
}
func (u *syncWindow) chooseEndpoint(side int) error {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	defer user.NewProc("DestroyMenu").Call(menu)
	menuItem(menu, 1, "本地文件夹", 0)
	menuItem(menu, 2, "SFTP · 加密连接", 0)
	menuItem(menu, 3, "FTP · 明文连接", 0)
	b := windowBounds(u.controls[28+side])
	n, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(b.Left), uintptr(b.Bottom), 0, u.h, 0)
	switch n {
	case 1:
		dir, e := chooseFolder(u.h, "选择本地文件夹")
		if e != nil {
			return e
		}
		if dir != "" {
			u.draft.Ends[side] = syncEndpoint{}
			u.frequencyOptions(selected(u.controls[35]))
			setText(u.controls[24+side], dir)
			u.changed()
		}
	case 2:
		return u.editEndpoint(side, "SFTP")
	case 3:
		return u.editEndpoint(side, "FTP")
	}
	return nil
}

type endpointDialog struct {
	h                          uintptr
	parent                     *syncWindow
	side                       int
	old                        syncEndpoint
	fields                     [6]uintptr
	status, test, save, browse uintptr
	cancel                     context.CancelFunc
	done                       chan folderResult
	browser                    *folderBrowser
}
type folderResult struct {
	err      error
	browse   bool
	endpoint syncEndpoint
	root     string
	grant    networkPermit
}

func openSyncPermissions() error {
	if err := openPrivacyCenter(); err != nil {
		return err
	}
	if privacyView != nil {
		privacyView.page = pvNetwork
		privacyView.refresh()
		user.NewProc("InvalidateRect").Call(privacyView.h, 0, 1)
	}
	return nil
}

const endpointClass = "ShijingRemoteFolder"

var endpointUI *endpointDialog
var endpointRegistered bool

func (u *syncWindow) editEndpoint(side int, proto string) error {
	if endpointUI != nil {
		displayForm(endpointUI.h)
		return nil
	}
	if !endpointRegistered {
		if e := register(endpointClass, endpointProc, whiteBrush); e != nil {
			return e
		}
		endpointRegistered = true
	}
	embedded := photoUI.pages[u.h] != nil && workVisible()
	var h uintptr
	var err error
	if embedded {
		h, err = createWindow(0x10000, endpointClass, proto+" · 远程文件夹", wsChild|0x02000000, 0, 0, 578, 470, photoUI.view, 0)
	} else {
		h, err = createCentered(0, endpointClass, proto+" · 远程文件夹", 578, 470, 0x02ca0000, u.h)
	}
	if err != nil {
		return err
	}
	ep := u.draft.Ends[side]
	root := editText(u.controls[24+side])
	if ep.Protocol != proto {
		ep = syncEndpoint{Protocol: proto, Port: "22"}
		root = "/"
		if proto == "FTP" {
			ep.Port = "21"
		}
	}
	d := &endpointDialog{h: h, parent: u, old: ep, side: side}
	endpointUI = d
	user.NewProc("EnableWindow").Call(u.h, 0)
	setWindowIcons(h)
	themeFrame(h)
	static := func(s string, x, y, w, height int32) uintptr {
		return formControl(h, "STATIC", s, 0x80, x, y, w, height, 0)
	}
	hint := "请先测试连接，核对服务器 SHA-256 指纹。"
	if proto == "FTP" {
		hint = "FTP 明文传输账号、密码和文件。建议使用 SFTP。"
	}
	static(hint, 22, 14, 538, 30)
	for i, labelText := range []string{"主机", "端口", "用户名", "密码", "远程目录", "主机指纹"} {
		if i == 5 && proto == "FTP" {
			continue
		}
		y := int32(48 + i*43)
		static(labelText, 22, y+3, 100, 28)
		flags := uintptr(0x810080)
		if i == 3 {
			flags |= 0x20
		}
		width := int32(424)
		if i == 4 {
			width = 332
			d.browse = formControl(h, "BUTTON", "浏览", 0x1000b, 470, y, 84, 30, 73)
		}
		d.fields[i] = formControl(h, "EDIT", "", flags, 130, y, width, 30, uintptr(60+i))
		setText(d.fields[i], []string{ep.Host, ep.Port, ep.User, "", root, ep.Pin}[i])
	}
	if ep.Secret != "" {
		static("密码留空沿用原密码。更换主机或账号后请重新输入。", 22, 310, 532, 27)
	} else {
		static("保存任务时，密码将使用当前 Windows 账户加密。", 22, 310, 532, 27)
	}
	d.status = static("请填写服务器上已存在的目录，如 /photos。", 22, 342, 536, 55)
	button := func(id uintptr, name string, x int32) uintptr {
		return formControl(h, "BUTTON", name, 0x1000b, x, 411, 121, 36, id)
	}
	d.test = button(70, "测试连接", 22)
	button(71, "网络权限", 155)
	button(2, "取消", 300)
	d.save = button(72, "使用此目录", 434)
	user.NewProc("SetTimer").Call(h, 1, 150, 0)
	if embedded {
		deskShow(u.h, false)
		photoUI.attach(idFileSync, h, 578, 470, false)
		photoUI.layout(true)
		user.NewProc("SetFocus").Call(d.browse)
	} else {
		displayForm(h)
	}
	return nil
}
func (d *endpointDialog) read(test bool) (syncEndpoint, string, error) {
	v := func(i int) string { return editText(d.fields[i]) }
	e := syncEndpoint{Protocol: d.old.Protocol, Host: v(0), Port: v(1), User: v(2)}
	if e.Protocol == "SFTP" {
		e.Pin = v(5)
		if e.Pin == "" && test {
			e.Pin = "probe"
		} else if e.Pin != "" && !strings.HasPrefix(e.Pin, "SHA256:") {
			return e, "", fmt.Errorf("请输入 SHA256: 开头的服务器指纹")
		}
	}
	dir := v(4)
	if dir == "" && test {
		dir = "/"
	}
	if err := e.validate(dir); err != nil {
		return e, "", err
	}
	field := d.fields[3]
	n, _, _ := user.NewProc("GetWindowTextLengthW").Call(field)
	if n != 0 {
		buf := make([]uint16, n+1)
		user.NewProc("GetWindowTextW").Call(field, uintptr(unsafe.Pointer(&buf[0])), n+1)
		data := []byte(syscall.UTF16ToString(buf))
		clear(buf)
		sealed, err := protectLocal(data)
		clear(data)
		if err != nil {
			return e, "", err
		}
		e.Secret = base64.StdEncoding.EncodeToString(sealed)
	} else if e.Host == d.old.Host && e.Port == d.old.Port && e.User == d.old.User {
		e.Secret = d.old.Secret
	}
	return e, e.clean(dir), nil
}
func (d *endpointDialog) enable(on uintptr) {
	for _, h := range append(d.fields[:], d.save, d.test, d.browse) {
		if h != 0 {
			user.NewProc("EnableWindow").Call(h, on)
		}
	}
}
func (d *endpointDialog) action(id uintptr) error {
	if id == 2 {
		user.NewProc("DestroyWindow").Call(d.h)
		return nil
	}
	if id == 71 {
		return openSyncPermissions()
	}
	if d.done != nil || id != 70 && id != 72 && id != 73 {
		return nil
	}
	e, root, err := d.read(id != 72)
	if err != nil {
		return err
	}
	if e.Protocol == "FTP" && !albumConfirm(d.h, "FTP 明文发送密码和文件。确认在可信网络中使用 "+e.address()+"？") {
		return nil
	}
	if id == 72 {
		d.useFolder(e, root)
		return nil
	}
	t := syncTask{}
	t.Ends[d.side] = e
	grant, err := syncPermission(t, true)
	if err != nil {
		return fmt.Errorf("请在「网络权限」选择每次询问或允许 FTP / SFTP 同步")
	}
	if id == 73 && e.Pin != "probe" {
		return d.openBrowser(e, root, grant)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	d.cancel = cancel
	ch := make(chan folderResult, 1)
	d.done = ch
	d.enable(0)
	setText(d.status, "正在测试登录和目录读取…")
	go func() {
		result := folderResult{browse: id == 73, endpoint: e, root: root, grant: grant}
		ctx, stop, err := syncNetworkContext(ctx, grant)
		if err == nil {
			defer stop()
			var s *syncStore
			s, err = openStore(ctx, e, root)
			if err == nil {
				_, err = s.list("")
				s.close()
			}
		}
		result.err = err
		ch <- result
	}()
	return nil
}
func endpointProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if d := endpointUI; d != nil && h == d.h {
		if d.browser != nil {
			if handled, v := d.browser.message(msg, w, l); handled {
				return v
			}
		}
		switch msg {
		case 0x2b:
			return reviewButton(l, w == 72)
		case 0x138:
			return formBackground(w)
		case wmCommand:
			if w>>16 == 0 {
				if e := d.action(w & 0xffff); e != nil {
					setText(d.status, e.Error())
				}
			}
			return 0
		case wmTimer:
			select {
			case res := <-d.done:
				e := res.err
				d.cancel()
				d.done = nil
				d.enable(1)
				var key *syncHostKey
				switch {
				case errors.As(e, &key):
					setText(d.status, "请向管理员核对指纹，确认后再次测试登录。")
					if albumConfirm(h, "请与服务器管理员提供的指纹核对：\n\n"+key.pin+"\n\n确认信任此指纹？") {
						setText(d.fields[5], key.pin)
						if res.browse {
							res.endpoint.Pin = key.pin
							if err := d.openBrowser(res.endpoint, res.root, res.grant); err != nil {
								setText(d.status, err.Error())
							}
						}
					}
				case e != nil:
					setText(d.status, e.Error())
				default:
					setText(d.status, "连接成功，远程目录可读取。点击「使用此目录」返回。")
				}
			default:
			}
			return 0
		case wmDestroy:
			if d.browser != nil {
				d.browser.stop()
				d.browser = nil
			}
			if d.cancel != nil {
				d.cancel()
			}
			endpointUI = nil
			if d.parent == syncUI {
				user.NewProc("EnableWindow").Call(d.parent.h, 1)
				if photoUI.pages[d.parent.h] == nil {
					user.NewProc("SetActiveWindow").Call(d.parent.h)
				}
			}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
func (d *endpointDialog) useFolder(e syncEndpoint, root string) {
	u := d.parent
	if u != syncUI {
		return
	}
	u.draft.Ends[d.side] = e
	u.frequencyOptions(selected(u.controls[35]))
	setText(u.controls[24+d.side], root)
	u.changed()
	user.NewProc("DestroyWindow").Call(d.h)

}
