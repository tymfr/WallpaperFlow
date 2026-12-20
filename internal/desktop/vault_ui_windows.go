package desktop

import (
	"bytes"
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"time"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

const vaultArt = vaultSettings + 1

func vaultArtPrompt() error {
	if vaultLocked() {
		return vaultPrompt()
	}
	return vaultShow(vaultArt)
}

func vaultRestore(rec vaultRecord, key []byte, dir string) error {
	if !validVaultRecord(rec) || !privacyLocalPath(dir) {
		return errors.New("请使用普通本地文件夹。")
	}
	path := filepath.Join(dir, filepath.Base(rec.Source))
	if vaultHidden(path) {
		return errors.New("请选择其他文件夹，不能覆盖私密原图。")
	}
	f, e := os.CreateTemp(dir, ".vault-export-*.tmp")
	if e != nil {
		return errors.New("无法创建副本，请确认文件夹可写且不存在同名图片。")
	}
	defer os.Remove(f.Name())
	if e = errors.Join(vaultDecrypt(rec, key, f), f.Sync(), f.Close()); e != nil {
		return e
	}
	// MoveFileW never overwrites an existing file.
	if e = windows.MoveFile(wide(f.Name()), wide(path)); e != nil {
		return errors.New("无法创建副本，请确认文件夹可写且不存在同名图片。")
	}
	return nil
}

const (
	vaultOK = 6810 + iota
	vaultHelloButton
	vaultOpenFiles
	vaultForceLock
	vaultOff
	vaultAddHidden
	vaultAddEncrypted
	vaultExportButton
	vaultReveal
	vaultRemove
	vaultList
	vaultEncryptButton
	vaultPrivateHello
)
const vaultClass = "WallpaperFlowPrivateAccess"

var vaultRegistered bool

type vaultDialog struct {
	busy                                                                       bool
	privateButton                                                              uintptr
	page                                                                       int
	window, password, confirm, note, hello, auto, session, tray, gallery, list uintptr
	hotkey                                                                     keyRow
	unlocked                                                                   []byte
	preview                                                                    []byte
	verifying                                                                  <-chan error
	cancel                                                                     context.CancelFunc
}

var vaultUI *vaultDialog

func vaultShow(page int) error { return vaultPage(page, nil) }
func vaultPage(page int, key []byte) error {
	if vaultLocked() && page != vaultUnlock {
		return errors.New("请先解锁拾景。")
	}
	if page == vaultFiles && (!vaultEnabled() || !hmac.Equal(vaultCheck(key), vaultState.cfg.Private.Verify)) {
		return errors.New("请先验证私密密码。")
	}
	if !vaultRegistered {
		if e := register(vaultClass, vaultProc, whiteBrush); e != nil {
			return e
		}
		vaultRegistered = true
	}
	if vaultUI != nil && vaultUI.page == page {
		displayForm(vaultUI.window)
		return nil
	}
	closeVault()
	h, e := centered(vaultClass, tr("拾景 · 隐私保护"), 690, 472, 0x02c80000)
	if e != nil {
		return e
	}
	setupVaultDialog(h, page, key)
	displayForm(h)
	if vaultUI != nil && vaultUI.password != 0 {
		user.NewProc("SetFocus").Call(vaultUI.password)
	}
	return nil
}

func protectVaultWindow(h uintptr) {
	if h == 0 {
		return
	}
	// Exclude the window from supported capture APIs. Also disable the
	// task-switcher live preview on systems exposing the older DWM flags.
	if ok, _, _ := user.NewProc("SetWindowDisplayAffinity").Call(h, 0x11); ok == 0 {
		user.NewProc("SetWindowDisplayAffinity").Call(h, 1)
	}
	dwm := windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	var enabled uint32 = 1
	for _, attr := range []uintptr{11, 12} {
		dwm.Call(h, attr, uintptr(unsafe.Pointer(&enabled)), 4)
	}
}
func setupVaultDialog(h uintptr, page int, key []byte) {
	d := &vaultDialog{window: h, page: page, unlocked: slices.Clone(key)}
	vaultState.hwnd = h
	vaultUI = d
	setWindowIcons(h)
	protectVaultWindow(h)
	labelAt := func(s string, x, y, w int32, font uintptr) uintptr {
		ctrl := formControl(h, "STATIC", tr(s), 0x80, x, y, w, 32, 0)
		send(ctrl, 0x30, font, 1)
		return ctrl
	}
	btn := func(id uintptr, s string, x, y, w int32) uintptr {
		return formControl(h, "BUTTON", tr(s), 0x1000b, x, y, w, 39, id)
	}
	tick := func(s string, x, y, w int32, v bool) uintptr {
		c := formControl(h, "BUTTON", tr(s), 0x10003, x, y, w, 29, 0)
		setTick(c, v)
		return c
	}
	head := map[int]string{vaultManage: "应用锁与私密相册", vaultUnlock: "解锁拾景", vaultPrivate: "验证私密相册", vaultFiles: "私密相册与保险箱", vaultGallery: "验证后打开图库", vaultArt: "验证后打开画廊", vaultDisable: "停用应用锁", vaultSettings: "隐私与快捷保护"}[page]
	labelAt(head, 28, 23, 630, desk.title)
	d.note = labelAt("", 28, 370, 634, smallFont)
	btn(2, "关闭", 28, 411, 118)
	cfg := vaultState.cfg
	switch page {
	case vaultFiles:
		labelAt("隐藏只改变拾景中的可见性。加密会另存副本，原图仍在原目录。", 28, 65, 634, smallFont)
		d.list = formControl(h, "LISTBOX", "", 0x210181, 28, 99, 287, 205, vaultList)
		btn(vaultAddHidden, "隐藏图片", 28, 318, 134)
		btn(vaultAddEncrypted, "导入并加密", 173, 318, 152)
		btn(vaultEncryptButton, "加密选中项", 336, 318, 152)
		btn(vaultExportButton, "解密另存", 499, 318, 150)
		btn(vaultReveal, "取消隐藏", 307, 411, 148)
		btn(vaultRemove, "删除加密副本", 467, 411, 182)
		d.privateButton = btn(vaultPrivateHello, "启用 Hello", 154, 411, 145)
		if cfg.Passport.ID != "" {
			setText(d.privateButton, tr("停用 Hello"))
		}
		d.reload(0)
	case vaultSettings:
		d.hello = tick("允许使用 Windows Hello", 28, 75, 319, cfg.Hello)
		d.gallery = tick("打开图库时再次验证", 361, 75, 295, cfg.Gallery)
		d.auto = tick("无操作 5 分钟后锁定", 28, 116, 319, cfg.Idle)
		d.session = tick("Windows 锁屏时锁定", 361, 116, 295, cfg.Session)
		d.tray = tick("恢复托盘窗口时验证", 28, 157, 320, cfg.Tray)
		labelAt("快捷保护", 28, 206, 318, boldFont)
		items := func(list []option) []string {
			v := make([]string, len(list))
			for i, item := range list {
				v[i] = item.text
			}
			return v
		}
		d.hotkey = keyRow{formCombo(h, 28, 245, 260, items(modifiers), 0), formCombo(h, 310, 245, 137, items(primaryKeys), 0)}
		d.hotkey.selectKey(cfg.Key)
		labelAt("快捷保护会切换安全壁纸、关闭预览并锁定。普通锁定继续轮换公开图片。", 28, 292, 634, smallFont)
		labelAt("私密相册可在密码验证后另行启用 Hello。", 28, 325, 634, smallFont)
		if !vaultState.registered {
			setText(d.note, tr("快捷保护未注册，请启用快捷键或更换组合。"))
		}
		btn(vaultForceLock, "仅锁定窗口", 463, 238, 175)
		btn(vaultOff, "停用应用锁", 166, 411, 145)
		btn(vaultOpenFiles, "私密相册", 322, 411, 155)
		btn(vaultOK, "保存", 489, 411, 160)
	default:
		setup := page == vaultManage && !vaultEnabled() || page == vaultPrivate && len(cfg.Private.Verify) == 0
		hint := "请输入拾景 PIN 或密码。"
		if page == vaultPrivate {
			hint = "请输入独立的私密密码。"
		}
		if setup {
			if page == vaultPrivate {
				hint = "设置独立私密密码，至少 8 个字符。忘记密码将无法解密。"
			} else {
				hint = "设置 6 至 12 位数字 PIN 或至少 8 个字符的密码。"
			}
		}
		labelAt(hint, 28, 78, 634, font)
		edit := func(y int32) uintptr {
			box := formControl(h, "EDIT", "", 0x8100a0, 28, y, 614, 36, 0)
			send(box, 0xc5, 128, 0)
			return box
		}
		d.password = edit(128)
		if setup {
			labelAt("请再次输入", 28, 181, 634, font)
			d.confirm = edit(218)
			labelAt("验证信息仅在本机保存，请妥善保管密码。", 28, 282, 634, smallFont)
		} else if page == vaultPrivate && cfg.Passport.ID != "" {
			btn(vaultPrivateHello, "Windows Hello", 28, 196, 220)
		} else if cfg.Hello && page != vaultPrivate && page != vaultDisable {
			btn(vaultHelloButton, "Windows Hello", 28, 196, 220)
		}
		if page == vaultUnlock {
			labelAt("已锁定。解锁后仍会保留安全模式设置。", 28, 272, 630, smallFont)
		}
		action := "验证"
		if setup {
			action = "确认设置"
		}
		if page == vaultDisable {
			action = "确认停用"
		}
		btn(vaultOK, action, 464, 411, 182)
	}
}

func vaultEntry(h uintptr) []byte {
	n := send(h, 0x0e, 0, 0)
	raw := make([]uint16, n+1)
	user.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&raw[0])), n+1)
	setText(h, "")
	send(h, 0xcd, 0, 0)
	runes := utf16.Decode(raw[:n])
	defer clear(raw)
	defer clear(runes)
	secret := make([]byte, 0, utf8.UTFMax*len(runes))
	for _, r := range runes {
		secret = utf8.AppendRune(secret, r)
	}
	return secret
}

func (d *vaultDialog) authorize(hello bool) error {
	var key []byte
	isPrivate := d.page == vaultPrivate
	if !hello {
		pass := vaultEntry(d.password)
		defer clear(pass)
		if d.confirm != 0 {
			again := vaultEntry(d.confirm)
			defer clear(again)
			if !hmac.Equal(pass, again) {
				return errors.New("两次输入不一致。")
			}
			if err := vaultSetPassword(pass, isPrivate); err != nil {
				return err
			}
			if !isPrivate {
				return vaultShow(vaultSettings)
			}
		}
		var e error
		key, e = vaultAuthenticate(pass, isPrivate)
		if e != nil {
			return e
		}
		defer clear(key)
	} else if !vaultState.cfg.Hello || isPrivate || d.page == vaultDisable {
		return helloRejected
	}
	switch d.page {
	case vaultUnlock:
		vaultState.locked = false
		closeVault()
		showPanel()
		if needsSetup && !privateMode() {
			return openHub(idWelcome)
		}
		return nil
	case vaultGallery, vaultArt:
		vaultState.galleryAllowed = true
		closeVault()
		if d.page == vaultArt {
			return openArtGallery()
		}
		return openGallery()
	case vaultPrivate:
		return vaultPage(vaultFiles, key)
	case vaultDisable:
		cfg := vaultState.cfg
		if len(cfg.Files) > 0 || len(cfg.Hidden) > 0 {
			return errors.New("请先导出并移除加密副本，取消所有隐藏。")
		}
		cfg.Private, cfg.Access = vaultCredential{}, vaultCredential{}
		cfg.Hello = false
		oldPassport := cfg.Passport.ID
		cfg.Passport = passportWrap{}
		if e := vaultSave(cfg); e != nil {
			return e
		}
		if oldPassport != "" {
			_ = passportWithKey(d.window, oldPassport, false, true, nil)
		}
		closeVault()
		return nil
	}
	return vaultShow(vaultSettings)
}
func (d *vaultDialog) saveSettings() error {
	cfg := vaultState.cfg
	k := d.hotkey.read()
	if !k.supported() {
		return errors.New("请选择有效的组合键。")
	}
	keys := current.Hotkeys.effective()
	if k == keys.Next || k == keys.Previous || k == (shortcut{modCtrl | modAlt, 'L'}) || k == (shortcut{modCtrl | modWin, 'B'}) || k == (shortcut{modCtrl | modWin, 'R'}) {
		return errors.New("组合键已被占用，请更换。")
	}
	cfg.Hello = ticked(d.hello)
	cfg.Gallery = ticked(d.gallery)
	cfg.Idle = ticked(d.auto)
	cfg.Session = ticked(d.session)
	cfg.Tray = ticked(d.tray)
	changed := k != cfg.Key
	cfg.Key = k
	if changed && !current.Hotkeys.Disabled && vaultState.hwnd != 0 && mainWindow != 0 {
		vaultUnregister()
		old := vaultState.cfg.Key
		vaultState.cfg.Key = k
		vaultRegister(mainWindow)
		vaultState.cfg.Key = old
		if !vaultState.registered {
			vaultRegister(mainWindow)
			return errors.New("组合键已被占用，请更换。")
		}
	}
	if e := vaultSave(cfg); e != nil {
		if changed {
			vaultUnregister()
			vaultRegister(mainWindow)
		}
		return e
	}
	return nil
}
func (d *vaultDialog) action(id uintptr) error {
	if id == 2 {
		closeVault()
		return nil
	}
	if d.verifying != nil || d.busy {
		return nil
	}
	if id == vaultPrivateHello {
		return d.privateHello()
	}
	if id == 1 {
		id = vaultOK
	}
	switch d.page {
	case vaultSettings:
		switch id {
		case vaultOK:
			if e := d.saveSettings(); e != nil {
				return e
			}
			closeVault()
		case vaultForceLock:
			if e := d.saveSettings(); e != nil {
				return e
			}
			vaultAutoLock()
		case vaultOpenFiles:
			if e := d.saveSettings(); e != nil {
				return e
			}
			return vaultShow(vaultPrivate)
		case vaultOff:
			return vaultShow(vaultDisable)
		}
		return nil
	case vaultFiles:
		return d.fileAction(id)
	}
	switch id {
	case vaultOK:
		return d.authorize(false)
	case vaultHelloButton:
		if !vaultState.cfg.Hello || d.page == vaultPrivate || d.page == vaultDisable {
			return helloRejected
		}
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		ch := make(chan error, 1)
		d.verifying = ch
		d.cancel = cancel
		text := tr("验证后访问拾景。")
		go func() { defer cancel(); ch <- vaultHello(ctx, d.window, text) }()
		setText(d.note, tr("请在 Windows Hello 中验证。"))
		user.NewProc("SetTimer").Call(d.window, 1, 120, 0)
	}
	return nil
}

func (d *vaultDialog) selection() (int, int) {
	i := int(int32(send(d.list, 0x188, 0, 0)))
	if i < 0 || i >= len(vaultState.cfg.Hidden) {
		return -1, -1
	}
	file := slices.IndexFunc(vaultState.cfg.Files, func(f vaultRecord) bool { return catKey(f.Source) == catKey(vaultState.cfg.Hidden[i]) })
	return i, file
}
func (d *vaultDialog) reload(i int) {
	send(d.list, 0x184, 0, 0)
	for _, path := range vaultState.cfg.Hidden {
		mode := tr("隐藏")
		if slices.ContainsFunc(vaultState.cfg.Files, func(f vaultRecord) bool { return catKey(f.Source) == catKey(path) }) {
			mode = tr("保险箱")
		}
		line := mode + "   ·   " + filepath.Base(path)
		user.NewProc("SendMessageW").Call(d.list, 0x180, 0, uintptr(unsafe.Pointer(wide(line))))
	}
	n := len(vaultState.cfg.Hidden)
	if n > 0 {
		send(d.list, 0x186, uintptr(min(max(0, i), n-1)), 0)
	}
	setText(d.note, fmt.Sprintf(tr("已隐藏 %d 张，其中 %d 张有加密副本。"), n, len(vaultState.cfg.Files)))
	if e := d.loadPreview(); e != nil {
		setText(d.note, fixedMessage(e.Error()))
	}
}
func (d *vaultDialog) fileAction(id uintptr) error {
	i, j := d.selection()
	cfg := vaultState.cfg
	if id == vaultAddHidden || id == vaultAddEncrypted {
		file, e := chooseLocalFile(d.window, "vault", "")
		if e != nil || file == "" || vaultUI != d {
			return e
		}
		if e = vaultAdd([]string{file}, id == vaultAddEncrypted, d.unlocked); e != nil {
			return e
		}
		d.reload(pathIndex(vaultState.cfg.Hidden, file))
		return nil
	}
	if i < 0 {
		return errors.New("请先选择图片。")
	}
	switch id {
	case vaultEncryptButton:
		if j >= 0 {
			return errors.New("该图片已有加密副本。")
		}
		if e := vaultAdd([]string{cfg.Hidden[i]}, true, d.unlocked); e != nil {
			return e
		}
	case vaultExportButton:
		if j < 0 {
			return errors.New("当前图片仅隐藏，尚未加密。")
		}
		dir, e := chooseFolder(d.window, tr("解密另存至"))
		if e != nil || dir == "" || vaultUI != d {
			return e
		}
		if e = vaultExport(cfg.Files[j], d.unlocked, dir); e != nil {
			return e
		}
		setText(d.note, tr("明文副本已保存，请妥善保管。"))
		return nil
	case vaultReveal:
		if j >= 0 {
			return errors.New("请先导出并移除加密副本。")
		}
		if !albumConfirm(d.window, tr("恢复在普通图库和轮换中显示该图片？")) || vaultUI != d {
			return nil
		}
		cfg.Hidden = slices.Delete(slices.Clone(cfg.Hidden), i, i+1)
		if e := vaultSave(cfg); e != nil {
			return e
		}
		rescan()
	case vaultRemove:
		if j < 0 {
			return errors.New("当前图片仅隐藏，尚未加密。")
		}
		if !albumConfirm(d.window, tr("永久删除加密副本？原图保持隐藏。原图若已丢失，请先解密另存。")) || vaultUI != d {
			return nil
		}
		old := cfg
		rec := cfg.Files[j]
		cfg.Files = slices.Delete(slices.Clone(cfg.Files), j, j+1)
		if e := safeFolder(filepath.Dir(vaultFile(rec))); e != nil {
			return e
		}
		if e := vaultSave(cfg); e != nil {
			return e
		}
		if e := os.Remove(vaultFile(rec)); e != nil && !os.IsNotExist(e) {
			return errors.Join(e, vaultSave(old))
		}
	default:
		return nil
	}
	d.reload(i)
	return nil
}

const vaultPW = 322
const vaultPH = 206

func (d *vaultDialog) loadPreview() error {
	clear(d.preview)
	d.preview = nil
	defer user.NewProc("InvalidateRect").Call(d.window, 0, 0)
	i, j := d.selection()
	if i < 0 {
		return nil
	}
	if j < 0 {
		path := vaultState.cfg.Hidden[i]
		if !privacyLocalPath(path) {
			return errLocalOnly
		}
		img, e := renderOpen(path, true)
		if e != nil {
			return errors.New("无法读取原图。")
		}
		defer img.close()
		d.preview, e = vaultPixels(img)
		return e
	}
	var b bytes.Buffer
	defer func() { clear(b.Bytes()) }()
	b.Grow(int(vaultState.cfg.Files[j].Size))
	if e := vaultDecrypt(vaultState.cfg.Files[j], d.unlocked, &b); e != nil {
		return e
	}
	p, e := vaultImageBytes(b.Bytes())
	d.preview = p
	return e
}
func vaultPixels(img renderBitmap) ([]byte, error) {
	target := renderSize{vaultPW, vaultPH}
	dst, e := renderCanvas(target)
	if e != nil {
		return nil, e
	}
	defer dst.close()
	from, to := renderLayout(img.size, target, "fit")
	if e = dst.draw(img, from, to, 100, true); e != nil {
		return nil, e
	}
	return dst.pixels(nil)
}
func vaultImageBytes(data []byte) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("无法解码私密图片。")
	}
	stream, _, _ := windows.NewLazySystemDLL("shlwapi.dll").NewProc("SHCreateMemStream").Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	runtime.KeepAlive(data)
	if stream == 0 {
		return nil, errors.New("无法解码私密图片。")
	}
	defer helloMethod(stream, 2)
	var img renderBitmap
	hr, _, _ := gdip.NewProc("GdipLoadImageFromStream").Call(stream, uintptr(unsafe.Pointer(&img.h)))
	if hr != 0 {
		return nil, errors.New("无法解码私密图片。")
	}
	defer img.close()
	var w, h uint32
	gdip.NewProc("GdipGetImageWidth").Call(img.h, uintptr(unsafe.Pointer(&w)))
	gdip.NewProc("GdipGetImageHeight").Call(img.h, uintptr(unsafe.Pointer(&h)))
	if w == 0 || h == 0 || uint64(w)*uint64(h) > 160000000 {
		return nil, errors.New("无法解码私密图片。")
	}
	img.size = renderSize{int(w), int(h)}
	return vaultPixels(img)
}
func vaultProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	d := vaultUI
	if d != nil && d.window == h {
		var e error
		switch msg {
		case wmCommand:
			if w&65535 == vaultList && w>>16 == 1 {
				e = d.loadPreview()
			} else if w>>16 == 0 {
				e = d.action(w & 65535)
			}
		case wmTimer:
			select {
			case result := <-d.verifying:
				d.verifying = nil
				user.NewProc("KillTimer").Call(h, 1, 0)
				if result != nil {
					e = result
				} else {
					e = d.authorize(true)
				}
			default:
			}
		case wmPaint:
			var ps paintStruct
			dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
			box(dc, rect{0, 0, 690, 472}, white, white, 0)
			if d.page == vaultFiles {
				box(dc, rect{328, 99, 650, 305}, bg, bg, 12)
				if len(d.preview) > 0 {
					flowRound(dc, rect{328, 99, 650, 305}, 12, func() { flowBlit(dc, 328, 99, vaultPW, vaultPH, d.preview) })
				} else {
					label(dc, rect{328, 99, 650, 305}, tr("仅在此窗口预览"), font, muted, 1)
				}
			}
			user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
		case 0x135, 0x138:
			return formBackground(w)
		case 0x2b:
			return drawControl(l)
		case wmDestroy:
			if d.cancel != nil {
				d.cancel()
			}
			clear(d.preview)
			clear(d.unlocked)
			vaultState.hwnd = 0
			vaultUI = nil
		default:
			v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
			return v
		}
		if e != nil && vaultUI == d {
			setText(d.note, fixedMessage(e.Error()))
		}
		return 0
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
