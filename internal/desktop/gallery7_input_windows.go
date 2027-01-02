package desktop

import (
	"time"
	"unsafe"
)

func (v *galleryView) event(msg uint32, w, l uintptr) error {
	p := point{int32(int16(l)), int32(int16(l >> 16))}
	if len(v.compare) > 0 {
		switch msg {
		case 0x201, 0x204:
			for i, index := range v.compare {
				if v.compareBounds(i).contains(p) {
					gallery.pick = index
					galleryDetails(true)
					v.redraw()
					if msg == 0x204 || p.Y > v.compareBounds(i).Bottom-42 {
						return v.quickRate(index)
					}
					return nil
				}
			}
			return nil
		case 0x20a, 0x115, 0x200:
			return nil
		case 0x100:
			if w == 27 || w == 'C' {
				return v.toggleCompare()
			}
			if w == 13 {
				return galleryAction(gView)
			}
			if w == 'R' {
				return v.quickRate(gallery.pick)
			}
			return nil
		}
	}
	switch msg {
	case wmTimer:
		if w == gThumbTimer {
			if v.thumbs.changed() {
				v.redraw()
			}
			v.thumbs.mu.Lock()
			idle := len(v.thumbs.queue) == 0 && v.thumbs.loading == "" && !v.thumbs.dirty
			v.thumbs.mu.Unlock()
			if idle {
				user.NewProc("KillTimer").Call(gallery.window, gThumbTimer)
				v.polling = false
			}
		}
	case 0x202:
		v.endDrag()
	case 0x215:
		v.drag = galleryDrag{}
		v.redraw()
	case 0x200:
		if w&1 != 0 && v.dragTo(p) {
			return nil
		}
		i, action := v.hit(p)
		if i != v.hover || action != v.hot {
			v.hover, v.hot = i, action
			if i >= 0 {
				track := struct {
					size, flags uint32
					hwnd        uintptr
					delay       uint32
				}{flags: 2, hwnd: gallery.window}
				track.size = uint32(unsafe.Sizeof(track))
				user.NewProc("TrackMouseEvent").Call(uintptr(unsafe.Pointer(&track)))
			}
			v.redraw()
		}
	case 0x2a3:
		v.hover, v.hot = -1, 0
		v.redraw()
	case 0x201, 0x204:
		user.NewProc("SetFocus").Call(gallery.window)
		i, action := v.hit(p)
		if msg == 0x201 && action == 0 && w&4 == 0 {
			v.armDrag(p, w&8 != 0)
		}
		if i < 0 || i >= len(gallery.tiles) {
			return nil
		}
		now := time.Now()
		ctrl, shift := w&8 != 0, w&4 != 0
		if msg == 0x204 && v.sel.paths[gallery.tiles[i].item.Path] {
			return galleryMenu(gallery.window)
		}
		double := gallery.pick == i && now.Sub(lastTileClick) < 450*time.Millisecond
		if v.inDesk() && msg == 0x201 && action == 0 && !ctrl && !shift {
			path := gallery.tiles[i].item.Path
			// Unchecking a selected tile moves the primary selection to another photo.
			// Match the second click by path so a double click still opens this one.
			double = v.lastWorkPath == path && now.Sub(lastTileClick) < 450*time.Millisecond
			v.lastWorkPath = path
			if double {
				if v.sel.paths == nil {
					v.sel.paths = make(map[string]bool)
				}
				v.sel.paths[path] = true
				v.sel.anchor = i
				gallery.pick = i
				galleryDetails(true)
				v.drag = galleryDrag{}
				lastTileClick = time.Time{}
				return galleryViewer(clickScreen(gallery.window, p))
			}
			if len(v.sel.paths) == 0 {
				v.sel = gallerySelection{anchor: i, paths: map[string]bool{gallery.tiles[i].item.Path: true}}
				gallery.pick = i
			} else if len(v.sel.paths) == 1 && v.sel.paths[gallery.tiles[i].item.Path] {
				v.sel = gallerySelection{}
				gallery.pick = i
			} else {
				gallery.pick = v.sel.choose(gallery.tiles, gallery.pick, i, true, false)
			}
		} else {
			gallery.pick = v.sel.choose(gallery.tiles, gallery.pick, i, ctrl, shift)
		}
		galleryDetails(true)
		lastTileClick = time.Time{}
		if msg == 0x204 {
			return galleryMenu(gallery.window)
		}
		if ctrl || shift {
			return nil
		}
		if action != 0 {
			return galleryAction(action)
		}
		if double {
			return galleryViewer(clickScreen(gallery.window, p))
		}
		lastTileClick = now
	case 0x20a:
		delta := int32(int16(w >> 16))
		if w&8 != 0 {
			v.wheel += delta
			if step := v.wheel / 120; step != 0 {
				v.wheel %= 120
				v.zoom(int(step))
			}
		} else {
			v.scrollTo(v.grid.offset - delta)
		}
	case 0x115:
		v.scrollBar(w & 0xffff)
	case 0x100:
		down := func(vk uintptr) bool { r, _, _ := user.NewProc("GetKeyState").Call(vk); return r&0x8000 != 0 }
		return v.key(w, down(17), down(16))
	}
	return nil
}

func (v *galleryView) key(key uintptr, ctrl, shift bool) error {
	if ctrl {
		switch key {
		case 'T':
			return galleryAction(gNew95)
		case 'W':
			return galleryAction(gClose95)
		case 'D':
			return galleryAction(gPin95)
		case 'N':
			return galleryAction(gDetach95)
		case 9:
			b := &v.browser
			if len(b.tabs) > 1 {
				step := 1
				if shift {
					step = -1
				}
				v.switchTab95((b.active + step + len(b.tabs)) % len(b.tabs))
			}
			return nil
		}
	}
	if key == 8 {
		if shift {
			return galleryAction(gNext95)
		}
		return galleryAction(gPrev95)
	}
	if key >= '1' && key <= '3' {
		step := int(key-'1') - 1 - v.grid.zoom
		if step != 0 {
			v.zoom(step)
		}
		return nil
	}
	if key == 'K' {
		return galleryQuickViewer()
	}
	if key == 'B' {
		if ctrl {
			return galleryAction(gBasket)
		}
		return galleryAction(gAddBasket)
	}
	if key == 'T' {
		v.timeline()
		return nil
	}
	if key == 0x2e {
		return galleryAction(gRecycle)
	}
	if key == 'C' {
		return v.toggleCompare()
	}
	if key == 'R' {
		return v.quickRate(gallery.pick)
	}
	if key == 27 {
		if v.drag.active {
			v.drag = galleryDrag{}
			user.NewProc("ReleaseCapture").Call()
			v.redraw()
			return nil
		}
		if gallery.sidebar {
			v.details(false)
		} else if len(v.sel.paths) > 1 || v.inDesk() && len(v.sel.paths) > 0 {
			v.sel = gallerySelection{}
			galleryDetails(false)
		} else {
			if v.inDesk() {
				return photoUI.history(false)
			}
			user.NewProc("DestroyWindow").Call(gallery.window)
		}
		return nil
	}
	if key == 9 {
		user.NewProc("SetFocus").Call(gallery.filter)
		return nil
	}
	if key == 0xbb || key == 0x6b {
		return galleryAction(gZoomIn)
	}
	if key == 0xbd || key == 0x6d {
		return galleryAction(gZoomOut)
	}
	n := len(gallery.tiles)
	if n == 0 || len(v.grid.boxes) != n {
		return nil
	}
	i := gallery.pick
	switch key {
	case 0x25:
		i--
	case 0x27:
		i++
	case 0x26:
		i = v.grid.vertical(i, -1)
	case 0x28:
		i = v.grid.vertical(i, 1)
	case 0x24:
		i = 0
	case 0x23:
		i = n - 1
	case 0x21, 0x22:
		d := v.grid.height
		if key == 0x21 {
			d = -d
		}
		v.scrollTo(v.grid.offset + d)
		i, _ = v.grid.anchor()
	case 'A':
		if ctrl {
			v.sel.anchor = i
			v.sel.paths = make(map[string]bool, n)
			for j := range gallery.tiles {
				v.sel.paths[gallery.tiles[j].item.Path] = true
			}
			galleryDetails(false)
		}
		return nil
	case 'P':
		if !ctrl {
			return galleryAction(gPhotoStudy)
		}
		return nil
	case 'F':
		return galleryAction(gFavorite)
	case 'I':
		return galleryAction(gInfo)
	case 'W':
		return galleryAction(gApply)
	case 13, 32:
		return galleryAction(gView)
	default:
		return nil
	}
	i = min(n-1, max(0, i))
	i = v.sel.choose(gallery.tiles, gallery.pick, i, ctrl, shift)
	gallery.pick = i
	v.grid.reveal(i)
	v.scrollTo(v.grid.offset)
	galleryDetails(true)
	return nil
}
