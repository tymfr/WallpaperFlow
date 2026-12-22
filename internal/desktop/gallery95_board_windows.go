package desktop

import (
	"fmt"
	"path/filepath"
	"slices"
	"time"
	"unsafe"
)

const (
	boardClass95 = "WallpaperFlowGalleryBoard95"
	boardInset95 = 16
	boardTop95   = 72
)
const (
	boardDown95 = 18230 + iota
	boardUp95
	boardPin95
	boardOpen95
	boardView95
)

var boards95 = map[uintptr]*board95{}
var boardRegistered95 bool

type board95 struct {
	reviewWindow
	source   gallerySource95
	pick     int
	grid     galleryGrid
	last     time.Time
	revision uint64
	vault    *vaultIndex
	pending  *map[string]int
}

func closeBoards95() {
	for h := range boards95 {
		user.NewProc("DestroyWindow").Call(h)
	}
}

func openBoard95(src gallerySource95, selected string) error {
	if len(boards95) >= 4 {
		return fmt.Errorf("%s", iqText("最多同时打开 4 个独立窗口。", "Up to four detached windows can be open."))
	}
	if !boardRegistered95 {
		if err := register(boardClass95, boardProc95, whiteBrush); err != nil {
			return err
		}
		boardRegistered95 = true
	}
	h, err := centered(boardClass95, iqText("拾景 · 独立浏览", "WallpaperFlow · Browse"), 940, 615, 0x02cf0000)
	if err != nil {
		return err
	}
	setupBoard95(h, src, selected)
	displayForm(h)
	return nil
}
func setupBoard95(h uintptr, src gallerySource95, selected string) *board95 {
	u := &board95{source: src, revision: catalogRevision(), vault: vaultProtected.Load(), pending: sensitiveFlags.Load()}
	boards95[h] = u
	u.start(h)
	for i, text := range []string{"−", "＋", iqText("加入对比", "Pin"), iqText("在图库打开", "In library"), iqText("全屏查看", "Fullscreen")} {
		u.button(boardDown95+uintptr(i), text, 0, 16, 40, 36)
	}
	u.pick = max(0, slices.IndexFunc(src.refs, func(r galleryRef95) bool { return r.path == selected }))
	u.layout()
	u.grid.reveal(u.pick)
	user.NewProc("SetTimer").Call(h, 2, 1250, 0)
	return u
}

func (u *board95) layout() {
	var r rect
	user.NewProc("GetClientRect").Call(u.h, uintptr(unsafe.Pointer(&r)))
	x := r.Right - 452
	for i, w := range []int32{38, 38, 98, 112, 110} {
		user.NewProc("SetWindowPos").Call(u.buttons[boardDown95+uintptr(i)], 0, uintptr(x), 16, uintptr(w), 36, 0x14)
		x += w + 9
	}
	idx, d := u.grid.anchor()
	u.grid.layoutCount(len(u.source.refs), nil, r.Right-2*boardInset95, r.Bottom-boardTop95-34, idx, d)
	u.redraw()
}

func (u *board95) item(i int) (CatalogItem, bool) {
	return u.source.refs[i].item()
}
func (ref galleryRef95) item() (CatalogItem, bool) {
	c := catalogLive.Load()
	if c == nil || privateMode() || !vaultGalleryAllowed() || vaultHidden(ref.path) || sensitivePending(ref.digest) {
		return CatalogItem{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	r := c.rows[catKey(ref.path)]
	if r == nil || r.Broken || r.Digest != ref.digest {
		return CatalogItem{}, false
	}
	return r.CatalogItem, true
}
func (u *board95) paint(dc uintptr) {
	g := &u.grid
	r := rect{0, 0, g.width + 2*boardInset95, g.height + boardTop95 + 34}
	box(dc, r, bg, bg, 0)
	if privateMode() || !vaultGalleryAllowed() {
		return
	}
	label(dc, rect{16, 6, r.Right - 460, 39}, u.source.title, boldFont, ink, 0x8800)
	label(dc, rect{16, 37, r.Right - 460, 65}, fmt.Sprintf("%d / %d", u.pick+1, len(u.source.refs)), smallFont, muted, 0)
	label(dc, rect{16, r.Bottom - 34, r.Right - 16, r.Bottom}, iqText("滚轮浏览    ·    Ctrl + 滚轮缩放    ·    双击全屏    ·    Esc 关闭", "Wheel to scroll   ·   Ctrl + wheel to zoom   ·   Double click for fullscreen   ·   Esc to close"), smallFont, muted, 0x8000)
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	defer gdi.NewProc("RestoreDC").Call(dc, saved)
	gdi.NewProc("IntersectClipRect").Call(dc, 0, boardTop95, uintptr(r.Right), uintptr(r.Bottom-34))
	var paths []string
	start, end := g.visible()
	for i := start; i < end; i++ {
		b := g.boxes[i]
		b.Left += boardInset95
		b.Right += boardInset95
		b.Top += boardTop95 - g.offset
		b.Bottom += boardTop95 - g.offset
		edge := uintptr(studioLine)
		if i == u.pick {
			edge = teal
		}
		box(dc, b, white, edge, 12)
		item, ok := u.item(i)
		if !ok {
			label(dc, b, iqText("已不可用", "Unavailable"), font, muted, 1)
			continue
		}
		pic := flowInset(b, 3)
		pic.Bottom -= 29
		path := item.Thumb
		if path == "" {
			path = item.Path
		}
		paths = append(paths, path)
		u.picture(dc, path, pic)
		label(dc, rect{b.Left + 10, b.Bottom - 30, b.Right - 10, b.Bottom - 3}, filepath.Base(item.Path), smallFont, ink, 0x8800)
	}
	if u.thumbs.update(paths) {
		user.NewProc("SetTimer").Call(u.h, 1, 60, 0)
	}
}
func (u *board95) action(id uintptr) error {
	user.NewProc("SetFocus").Call(u.h)
	switch id {
	case boardDown95, boardUp95:
		d := -1
		if id == boardUp95 {
			d = 1
		}
		u.grid.zoom = max(-1, min(1, u.grid.zoom+d))
		u.layout()
	case boardOpen95, boardView95, boardPin95:
		if _, ok := u.item(u.pick); !ok || gallery.view == nil {
			return noResults95()
		}
		current := u.source.refs[u.pick]
		if id == boardPin95 {
			if err := gallery.view.pin95([]galleryRef95{current}); err != nil {
				return err
			}
			setText(u.buttons[boardPin95], iqText("已加入 ✓", "Pinned ✓"))
			user.NewProc("SetTimer").Call(u.h, 3, 1200, 0)
			return nil
		}
		if id == boardOpen95 {
			if err := gallery.view.newTab95(tab95{page: galleryPosition{filter: resultsFilter95, anchor: current.path, pick: current.path}, source: &u.source}); err != nil {
				return err
			}
			displayForm(gallery.window)
			return nil
		}
		var paths []string
		index := -1
		for i := range u.source.refs {
			if item, ok := u.item(i); ok {
				if i == u.pick {
					index = len(paths)
				}
				paths = append(paths, item.Path)
			}
		}
		r := windowBounds(u.h)
		return photoSequence(paths, index).open(fullScreenAt(point{(r.Left + r.Right) / 2, (r.Top + r.Bottom) / 2}), u.thumbs)
	}
	return nil
}

func (u *board95) key(k uintptr) error {
	g := &u.grid
	switch k {
	case 27:
		user.NewProc("DestroyWindow").Call(u.h)
		return nil
	case 13, 32, vkFullscreen:
		return u.action(boardView95)
	case 0x24:
		u.pick = 0
	case 0x23:
		u.pick = len(u.source.refs) - 1
	case 0x25:
		u.pick--
	case 0x27:
		u.pick++
	case 0x26:
		u.pick -= g.columns
	case 0x28:
		u.pick += g.columns
	case 0x21, 0x22:
		d := g.height
		if k == 0x21 {
			d = -d
		}
		g.scroll(g.offset + d)
		u.pick, _ = g.anchor()
		u.redraw()
		return nil
	default:
		return nil
	}
	u.pick = min(len(u.source.refs)-1, max(0, u.pick))
	g.reveal(u.pick)
	u.redraw()
	return nil
}
func boardProc95(h uintptr, msg uint32, w, l uintptr) uintptr {
	var err error
	u := boards95[h]
	if msg == 0x24 {
		if info := *(**[5]point)(unsafe.Pointer(&l)); info != nil {
			info[3] = point{660, 440}
		}
		return 0
	}
	if u != nil {
		switch msg {
		case wmSize:
			if w != 1 {
				u.layout()
			}
		case wmPaint:
			galleryFrame95(h, u.grid.width+2*boardInset95, u.grid.height+boardTop95+34, u.paint)
		case 0x14:
			return 1
		case 0x2b:
			return reviewButton(l, w == boardView95)
		case 0x87:
			return 0x85
		case wmTimer:
			switch w {
			case 1:
				u.tick()
			case 2:
				if privateMode() || !vaultGalleryAllowed() {
					user.NewProc("DestroyWindow").Call(h)
					return 0
				}
				if revision := catalogRevision(); revision != u.revision || u.vault != vaultProtected.Load() || u.pending != sensitiveFlags.Load() {
					u.revision = revision
					u.vault = vaultProtected.Load()
					u.pending = sensitiveFlags.Load()
					u.redraw()
				}
			case 3:
				user.NewProc("KillTimer").Call(h, 3)
				setText(u.buttons[boardPin95], iqText("加入对比", "Pin"))
			}
		case wmCommand:
			if w>>16 == 0 {
				err = u.action(w & 0xffff)
			}
		case 0x20a:
			delta := int32(int16(w >> 16))
			if w&8 != 0 {
				if delta > 0 {
					err = u.action(boardUp95)
				} else {
					err = u.action(boardDown95)
				}
			} else {
				u.grid.scroll(u.grid.offset - delta)
				u.redraw()
			}
		case 0x201:
			user.NewProc("SetFocus").Call(h)
			i := u.grid.hit(point{int32(int16(l)) - boardInset95, int32(int16(l>>16)) - boardTop95})
			if i >= 0 {
				if i == u.pick && time.Since(u.last) < 450*time.Millisecond {
					err = u.action(boardView95)
					u.last = time.Time{}
				} else {
					u.last = time.Now()
				}
				u.pick = i
				u.redraw()
			}
		case 0x100:
			err = u.key(w)
		case wmDestroy:
			delete(boards95, h)
			u.quit()
		default:
			result, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
			return result
		}
		if err != nil && u.h != 0 {
			popupText(h, galleryError(err))
		}
		return 0
	}
	result, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return result
}
