package desktop

import (
	"context"
	"errors"
	"path"
	"slices"
	"syscall"
	"unsafe"
)

const (
	fbSearch = 80 + iota
	fbPath
	fbUse
	fbCancel
)

// Draw an empty search hint even on systems without edit cue banners.
var folderSearchProc = syscall.NewCallback(func(h, msg, w, l, id, data uintptr) uintptr {
	if msg == wmPaint || msg == 0x318 {
		focus, _, _ := user.NewProc("GetFocus").Call()
		if focus != h && editText(h) == "" {
			paint := func(dc uintptr) {
				var r rect
				user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
				box(dc, r, white, white, 0)
				label(dc, r, "筛选当前目录", smallFont, settingsHint, 0)
			}
			if msg == wmPaint {
				settingPaint(h, paint)
			} else {
				paint(w)
			}
			return 0
		}
	}
	ret, _, _ := settingsComctl.NewProc("DefSubclassProc").Call(h, msg, w, l)
	if msg == 7 || msg == 8 {
		settingInvalidate(h)
	}
	return ret
})

type folderBrowser struct {
	remoteNavigation
	d                                  *endpointDialog
	ctx                                context.Context
	cancel                             context.CancelFunc
	reader                             *remoteReader
	pending                            *remoteQuery
	notice                             string
	oldBounds                          rect
	oldStyle                           uintptr
	hidden                             []uintptr
	search, address, use, back, chosen uintptr
	grant                              networkPermit
	lastPath                           string
	width, height                      int32
	editing                            bool
	sideRows                           []folderTreeRow
	sideTop, listTop                   int
	hits                               []folderHit
	drag                               string
}

func (d *endpointDialog) openBrowser(e syncEndpoint, root string, g networkPermit) error {
	ctx, cancel, err := syncNetworkContext(context.Background(), g)
	if err != nil {
		return err
	}
	b := &folderBrowser{d: d, ctx: ctx, cancel: cancel, grant: g, remoteNavigation: newRemoteNavigation(e), oldBounds: windowBounds(d.h)}
	b.oldStyle, _, _ = user.NewProc("GetWindowLongW").Call(d.h, ^uintptr(15))
	for child, _, _ := user.NewProc("GetWindow").Call(d.h, 5); child != 0; child, _, _ = user.NewProc("GetWindow").Call(child, 2) {
		b.hidden = append(b.hidden, child)
	}
	for _, child := range b.hidden {
		deskShow(child, false)
	}
	b.search = formControl(d.h, "EDIT", "", 0x10080, 0, 0, 1, 1, fbSearch)
	settingsComctl.NewProc("SetWindowSubclass").Call(b.search, folderSearchProc, 1, 0)
	b.chosen = formControl(d.h, "EDIT", "", 0x10880, 0, 0, 1, 1, 85)
	b.address = formControl(d.h, "EDIT", "", 0x10080, 0, 0, 1, 1, fbPath)
	deskShow(b.address, false)
	b.use = formControl(d.h, "BUTTON", "使用此目录", 0x1000b, 0, 0, 1, 1, fbUse)
	b.back = formControl(d.h, "BUTTON", "取消", 0x1000b, 0, 0, 1, 1, fbCancel)
	d.browser = b
	setText(d.h, "拾景   /   文件同步   /   选择远程目录")
	if p := photoUI.pages[d.h]; p != nil {
		p.min = point{720, 506}
		p.grow = true
		photoUI.position()
	} else {
		user.NewProc("SetWindowLongW").Call(d.h, ^uintptr(15), b.oldStyle|0x50000)
		area := b.oldBounds
		if work, ok := workForRect(area); ok {
			t := popupTarget{anchor: windowBounds(d.parent.h), work: work}
			area = t.place(min(1176, work.Right-work.Left-24), min(808, work.Bottom-work.Top-24))
		}
		user.NewProc("SetWindowPos").Call(d.h, 0, uintptr(area.Left), uintptr(area.Top), uintptr(area.Right-area.Left), uintptr(area.Bottom-area.Top), 0x24)
	}
	b.layout()
	b.buildSide()
	b.request(remoteQuery{dir: root}, false)
	return nil
}
func (b *folderBrowser) stop() {
	b.cancel()
	if b.reader != nil {
		b.reader.cancel()
	}
}
func (b *folderBrowser) leave() {
	b.stop()
	d := b.d
	if z, _, _ := user.NewProc("IsZoomed").Call(d.h); z != 0 {
		user.NewProc("ShowWindow").Call(d.h, 9)
	}
	d.browser = nil
	for _, ctrl := range []uintptr{b.search, b.address, b.use, b.back, b.chosen} {
		user.NewProc("DestroyWindow").Call(ctrl)
	}
	if p := photoUI.pages[d.h]; p != nil {
		p.min = point{578, 470}
		p.grow = false
		photoUI.position()
	} else {
		user.NewProc("SetWindowLongW").Call(d.h, ^uintptr(15), b.oldStyle)
		v := b.oldBounds
		user.NewProc("SetWindowPos").Call(d.h, 0, uintptr(v.Left), uintptr(v.Top), uintptr(v.Right-v.Left), uintptr(v.Bottom-v.Top), 0x24)
	}
	setText(d.h, d.old.Protocol+" · 远程文件夹")
	for _, ctrl := range b.hidden {
		deskShow(ctrl, true)
	}
	user.NewProc("SetFocus").Call(d.browse)
	user.NewProc("RedrawWindow").Call(d.h, 0, 0, 0x85)
}
func (b *folderBrowser) redraw() {
	p := b.target()
	if b.editing {
		p = editText(b.address)
	}
	if p != b.lastPath {
		b.lastPath = p
		setText(b.chosen, p)
		end, _, _ := user.NewProc("GetWindowTextLengthW").Call(b.chosen)
		send(b.chosen, 0xb1, end, end)
		send(b.chosen, 0xb7, 0, 0)
	}
	user.NewProc("EnableWindow").Call(b.use, boolWord(b.pending == nil && (b.current != "" || b.editing) && b.ctx.Err() == nil))
	settingInvalidate(b.d.h)
}
func (b *folderBrowser) abandon() {
	if b.pending != nil {
		b.reader.cancel()
		b.reader = nil
		b.pending = nil
	}
}
func (b *folderBrowser) request(q remoteQuery, force bool) {
	p, err := remoteFolderPath(b.endpoint, q.dir)
	if err != nil {
		b.notice = err.Error()
		b.redraw()
		return
	}
	if b.ctx.Err() != nil {
		return
	}
	b.abandon()
	q.dir = p
	b.notice = ""
	if !force {
		if v, ok := b.cached(q); ok {
			b.receive(remoteReply{remoteQuery: q, remoteListing: v})
			return
		}
	}
	if b.reader == nil {
		b.reader = newRemoteReader(b.ctx, b.endpoint)
	}
	b.pending = &q
	b.reader.requests <- q
	b.redraw()
}
func (b *folderBrowser) poll() {
	// Revocation cancels sockets asynchronously. Reject any queued reply
	// from the previous policy immediately, even before cancellation runs.
	netGate.Lock()
	revoked := netGate.ctx == nil || b.grant.epoch != netGate.epoch
	netGate.Unlock()
	if revoked || b.ctx.Err() != nil {
		b.leave()
		setText(b.d.status, "联网权限已改变。请检查网络权限后重新浏览。")
		return
	}
	if b.pending != nil {
		select {
		case res := <-b.reader.replies:
			b.pending = nil
			b.receive(res)
		default:
		}
	}
}
func (b *folderBrowser) receive(res remoteReply) {
	if res.err != nil {
		if b.current == "" {
			b.editPath(res.dir)
		}
		b.notice = "无法读取目录，请检查路径和权限后重试。" + res.err.Error()
		if errors.Is(res.err, context.DeadlineExceeded) {
			b.notice = "读取超时，请检查网络连接后刷新。"
		}
		b.redraw()
		return
	}
	if res.action == folderConfirm {
		b.places.remember(res.dir)
		if err := b.places.save(b.endpoint); err != nil {
			setText(b.d.status, "未能记录最近目录")
		}
		b.d.useFolder(b.endpoint, res.dir)
		return
	}
	b.apply(res)
	if res.action != folderExpand {
		b.listTop = 0
		setText(b.search, "")
		b.endEdit()
	}
	b.buildSide()
	if res.action != folderExpand {
		for i, row := range b.sideRows {
			if row.dir == b.current && row.kind == "tree" {
				b.sideTop = min(i, max(b.sideTop, i-b.metrics().sideCount+1))
				break
			}
		}
	}
	b.redraw()
}
func (b *folderBrowser) editPath(p string) {
	b.editing = true
	setText(b.address, p)
	deskShow(b.address, true)
	user.NewProc("SetFocus").Call(b.address)
	send(b.address, 0xb1, 0, ^uintptr(0))
	b.redraw()
}
func (b *folderBrowser) endEdit() {
	b.editing = false
	deskShow(b.address, false)
	user.NewProc("SetFocus").Call(b.d.h)
	b.redraw()
}
func (b *folderBrowser) goPath() {
	b.request(remoteQuery{dir: editText(b.address)}, false)
}
func (b *folderBrowser) confirm() {
	if b.pending != nil {
		return
	}
	p := b.target()
	if b.editing {
		p = editText(b.address)
	}
	if p != "" {
		b.request(remoteQuery{dir: p, action: folderConfirm}, true)
	}
}
func (b *folderBrowser) historyMove(delta int) {
	i := b.index + delta
	if i >= 0 && i < len(b.history) {
		b.request(remoteQuery{dir: b.history[i], action: folderHistory, index: i}, false)
	}
}
func (b *folderBrowser) bookmark(dir string) {
	prior := slices.Clone(b.places.Favorites)
	if i := slices.Index(prior, dir); i >= 0 {
		b.places.Favorites = slices.Delete(b.places.Favorites, i, i+1)
	} else {
		b.places.Favorites = append(b.places.Favorites, dir)
	}
	b.notice = ""
	if err := b.places.save(b.endpoint); err != nil {
		b.places.Favorites = prior
		b.notice = "收藏保存失败，请检查本机数据目录。"
	}
	b.buildSide()
	b.redraw()
}
func (b *folderBrowser) moveSelection(delta int) {
	b.abandon()
	if len(b.visible) == 0 {
		return
	}
	i := slices.IndexFunc(b.visible, func(v remoteFolder) bool { return v.name == b.selected })
	i = max(0, min(len(b.visible)-1, i+delta))
	b.selected = b.visible[i].name
	b.listTop = min(i, max(b.listTop, i-b.metrics().count+1))
	b.redraw()
}
func folderBrowserKey(m message) bool {
	if endpointUI == nil || endpointUI.browser == nil || (m.ID != 0x100 && m.ID != 0x104) || !belongs(endpointUI.h, m.Window) {
		return false
	}
	b := endpointUI.browser
	ctrl, _, _ := user.NewProc("GetKeyState").Call(17)
	switch {
	case m.WParam == 27:
		if b.editing && b.current != "" {
			b.abandon()
			b.notice = ""
			b.endEdit()
		} else if b.filter != "" {
			setText(b.search, "")
		} else {
			b.leave()
		}
	case m.ID == 0x104 && m.WParam == 38:
		if b.current != "" {
			b.request(remoteQuery{dir: path.Dir(b.current)}, false)
		}
	case m.WParam == 0x73 && m.ID == 0x100 || ctrl&0x8000 != 0 && m.WParam == 'L':
		b.editPath(b.current)
	case m.WParam == 0x74 && b.current != "":
		b.request(remoteQuery{dir: b.current}, true)
	case m.WParam == 13:
		switch m.Window {
		case b.address:
			b.goPath()
		case b.back:
			b.leave()
		case b.search:
			if len(b.visible) > 0 {
				b.selected = b.visible[0].name
				user.NewProc("SetFocus").Call(b.d.h)
				b.redraw()
			}
		default:
			b.confirm()
		}
	case m.Window == b.d.h && m.WParam == 40:
		b.moveSelection(1)
	case m.Window == b.d.h && m.WParam == 38:
		b.moveSelection(-1)
	case m.Window == b.d.h && m.WParam == 39 && b.selected != "":
		b.request(remoteQuery{dir: b.target()}, false)
	case m.Window == b.d.h && m.WParam == 37:
		b.historyMove(-1)
	default:
		return false
	}
	return true
}

func (b *folderBrowser) message(msg uint32, w, l uintptr) (bool, uintptr) {
	switch msg {
	case 0x24:
		settingMinimum(l, 760, 492, settingsFrame)
	case wmSize:
		if w != 1 {
			b.layout()
		}
	case wmPaint:
		settingPaint(b.d.h, b.paint)
	case 0x14:
		return true, 1
	case 0x2b:
		return true, settingButton(l, fbUse)
	case 0x138, 0x133:
		return true, formBackground(w)
	case wmTimer:
		b.poll()
	case wmClose:
		b.leave()
	case wmCommand:
		switch w & 65535 {
		case fbPath:
			if w>>16 == 0x300 && b.editing {
				b.abandon()
				b.notice = ""
				b.redraw()
			}
		case fbSearch:
			if w>>16 == 0x300 {
				b.abandon()
				b.filter = editText(b.search)
				b.selected = ""
				b.listTop = 0
				b.updateRows()
				b.redraw()
			}
		case fbCancel, 2:
			b.leave()
		case fbUse, 1:
			b.confirm()
		}
	case 0x201, 0x203:
		b.click(point{int32(int16(l)), int32(int16(l >> 16))}, msg == 0x203)
	case 0x202, 0x215:
		if b.drag != "" {
			b.drag = ""
			user.NewProc("ReleaseCapture").Call()
		}
	case 0x200:
		if b.drag != "" {
			b.scrollTo(int32(int16(l >> 16)))
		}
	case 0x20a:
		p := point{int32(int16(l)), int32(int16(l >> 16))}
		user.NewProc("ScreenToClient").Call(b.d.h, uintptr(unsafe.Pointer(&p)))
		delta := int(int16(w >> 16))
		if delta != 0 {
			if delta > 0 {
				delta = -max(1, delta/40)
			} else {
				delta = max(1, -delta/40)
			}
			if p.X < b.metrics().rail {
				b.sideTop += delta
			} else {
				b.listTop += delta
			}
			b.clamp()
			b.redraw()
		}
	default:
		return false, 0
	}
	return true, 0
}
