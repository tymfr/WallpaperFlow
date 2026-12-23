package desktop

import "unsafe"

const (
	peopleSearchTimer = 89
	peopleWheelTimer  = 90
	wheelDetent       = 120
)

func (u *peopleUI) caption(id uintptr, text string) {
	h := u.buttons[id]
	if editText(h) != text {
		setText(h, text)
	}
}

func (u *peopleUI) invalidate(r rect) {
	user.NewProc("InvalidateRect").Call(u.h, uintptr(unsafe.Pointer(&r)), 0)
}

// Resolve only the current page's pending tiles. One path can appear on several
// cards (e.g. a shared reference). Never call into USER32 under the decoder lock.
func (u *peopleUI) tick() {
	t := u.thumbs
	var ready []int
	t.mu.Lock()
	if t.dirty {
		t.dirty = false
		for path, tiles := range u.waiting {
			if img, ok := t.cache[path]; ok {
				if img != nil {
					ready = append(ready, tiles...)
				}
				delete(u.waiting, path)
			}
		}
	}
	quiet := t.loading == "" && len(t.queue) == 0
	t.mu.Unlock()
	if quiet {
		user.NewProc("KillTimer").Call(u.h, 1)
		u.waiting = nil
	}
	for _, tile := range ready {
		u.invalidate(u.grid.tile(tile))
	}
}

func (u *peopleUI) cancelSearch() {
	if u.searchPending {
		user.NewProc("KillTimer").Call(u.h, peopleSearchTimer)
		u.searchPending = false
	}
}

func (u *peopleUI) queueSearch() {
	u.cancelWheel()
	u.searchPending = true
	if timer, _, _ := user.NewProc("SetTimer").Call(u.h, peopleSearchTimer, 160, 0); timer == 0 {
		u.flushSearch()
	}
}

func (u *peopleUI) flushSearch() {
	if !u.searchPending {
		return
	}
	u.cancelSearch()
	if people.mode != 0 && !privateMode() && !vaultLocked() {
		u.searchAlbums("")
	}
}

func (u *peopleUI) cancelWheel() {
	if u.wheelDelta != 0 {
		user.NewProc("KillTimer").Call(u.h, peopleWheelTimer)
		u.wheelDelta = 0
	}
}

// Collect high-resolution deltas and go straight to the requested page
// after the burst, without displaying partially decoded intermediate pages.
func (u *peopleUI) queueWheel(delta int) {
	if delta == 0 || len(u.indexes) == 0 {
		return
	}
	u.wheelDelta += delta
	if u.wheelDelta == 0 {
		user.NewProc("KillTimer").Call(u.h, peopleWheelTimer)
	} else if u.wheelDelta/wheelDetent != 0 {
		if timer, _, _ := user.NewProc("SetTimer").Call(u.h, peopleWheelTimer, 90, 0); timer == 0 {
			u.flushWheel()
		}
	}
}

func (u *peopleUI) flushWheel() {
	delta := u.wheelDelta
	u.cancelWheel()
	if people.mode == 0 || privateMode() || vaultLocked() || len(u.indexes) == 0 {
		return
	}
	size := u.grid.size()
	page := u.pick / size
	target := max(0, min((len(u.indexes)-1)/size, page-delta/wheelDetent))
	if target != page {
		u.notice = ""
		u.selectItem(target * size)
	}
	u.wheelDelta = delta % wheelDetent
}
