package desktop

import (
	"fmt"
	"math/rand/v2"
	"time"
)

const (
	viewerSlideTimer   = 9706
	viewerPanelTimer   = 9707
	viewerPositionFile = "viewer-position.json"
)
const (
	deckLoop = iota
	deckRandom
	deckOnce
)

type viewerDeck struct {
	historyCleared                          bool
	automatic, zoomRecorded, playing, strip bool
	delay, order, wheel                     int
	bag                                     []int
	thumbs                                  *galleryThumbs
	info                                    *viewerInfo
	resume                                  string
	firstThumb                              int
	thumbKeys                               []string
}

func (d *viewerDeck) start() {
	*d = viewerDeck{delay: 5, order: deckLoop, strip: catViewer.sequence.focus}
	if catViewer.sequence.review == nil && len(catViewer.sequence.paths) > 1 && appBase != "" && vaultGalleryAllowed() {
		_ = readJSON(viewerPositionFile, &d.resume)
	}
}

func (d *viewerDeck) loaded(h uintptr) {
	path := catViewer.rating.path
	if d.historyCleared || catViewer.sequence.review != nil || d.automatic {
		aiViewed.path, aiViewed.start = "", time.Time{}
	} else if !viewerPending(path) {
		viewerLearning(path, "open", 0)
	}
	if d.playing {
		d.schedule(h)
	}
}

func (d *viewerDeck) zoomed() {
	if d.historyCleared || d.zoomRecorded || d.automatic || catViewer.sequence.review != nil || catViewer.canvas.zoom <= 1 || catViewer.image == 0 || viewerPending(catViewer.rating.path) {
		return
	}
	d.zoomRecorded = true
	viewerLearning(catViewer.rating.path, "zoom", time.Since(aiViewed.start))
}

func forgetViewerHistory() {
	clearVisits()
	aiViewed.path, aiViewed.start = "", time.Time{}
	d := &catViewer.deck
	d.resume = ""
	if h := catViewer.window; h != 0 {
		// Suspend passive recording for the open session. Closing it after
		// the purge must not recreate the marker or discard a pending edit.
		d.historyCleared = true
		d.stop(h)
		d.hideInfo()
		catViewer.rating.redraw(h)
	}
}

func (d *viewerDeck) close() {
	d.hideInfo()
	if d.thumbs != nil {
		close(d.thumbs.stop)
	}
	// Persist only an opaque identifier. Reopen only if it is still present
	// in the current, independently filtered list.
	path := catViewer.rating.path
	if !d.historyCleared && appBase != "" && catViewer.image != 0 && catViewer.sequence.review == nil && len(catViewer.sequence.paths) > 1 && vaultGalleryAllowed() && !privateMode() && !vaultHidden(path) && !viewerPending(path) {
		_ = atomicJSON(dataPath(viewerPositionFile), rotationPathID(catKey(path)))
	}
	*d = viewerDeck{}
}

func (d *viewerDeck) recall(h uintptr) {
	s := catViewer.sequence
	if d.resume != "" {
		for i, p := range s.paths {
			if rotationPathID(catKey(p)) == d.resume && s.allowed(p) && !viewerPending(p) {
				moveViewer(h, i-s.index)
				return
			}
		}
	}
	catViewer.rating.notice = iqText("当前列表没有上次浏览的照片", "Last photo is not in this list")
}

func (d *viewerDeck) stop(h uintptr) {
	if d.playing {
		user.NewProc("KillTimer").Call(h, viewerSlideTimer)
	}
	d.playing = false
	d.bag = nil
}

func (d *viewerDeck) schedule(h uintptr) {
	if timer, _, _ := user.NewProc("SetTimer").Call(h, viewerSlideTimer, uintptr(d.delay*1000), 0); timer == 0 {
		d.stop(h)
		catViewer.rating.notice = iqText("无法启动播放", "Unable to start playback")
	}
}

func (d *viewerDeck) next(n, index int) int {
	if n < 2 {
		return -1
	}
	if d.order == deckOnce && index == n-1 {
		return -1
	}
	if d.order != deckRandom {
		return (index + 1) % n
	}
	if len(d.bag) == 0 {
		// Permute all other positions without changing the user's list.
		d.bag = rand.Perm(n - 1)
		for i, x := range d.bag {
			if x >= index {
				d.bag[i]++
			}
		}
	}
	i := d.bag[0]
	d.bag = d.bag[1:]
	return i
}

func (d *viewerDeck) slide(h uintptr) {
	s, v := catViewer.sequence, &catViewer.rating
	if !d.playing {
		return
	}
	if v.changed() || v.sliding || catViewer.dragging || catViewer.comparison != nil || d.info != nil {
		d.stop(h)
		return
	}
	if job := catViewer.loading; job != nil && !job.failed {
		return
	}
	i := d.next(len(s.paths), s.index)
	if i < 0 {
		d.stop(h)
		v.notice = iqText("已播完", "End of show")
		v.reveal(h)
		v.redraw(h)
		return
	}
	moveViewerTo(h, i-s.index, true)
}

func (d *viewerDeck) switchScreen(h uintptr) {
	b := windowBounds(h)
	for i, m := range displays.screens {
		if !m.bounds.contains(point{(b.Left + b.Right) / 2, (b.Top + b.Bottom) / 2}) {
			continue
		}
		for j := 1; j < len(displays.screens); j++ {
			idx := (i + j) % len(displays.screens)
			next := displays.screens[idx]
			r := next.bounds
			if r == m.bounds || r.Right <= r.Left || r.Bottom <= r.Top {
				continue
			}
			frame := catViewer.canvas.framing()
			if ok, _, _ := user.NewProc("SetWindowPos").Call(h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 4|swpNoActivate); ok != 0 {
				catViewer.frame.index, catViewer.frame.screen = idx, next
				catViewer.frame.notice = ""
				catViewer.canvas.applyFraming(frame)
				return
			}
		}
		break
	}
	catViewer.rating.notice = iqText("没有其他可用显示器", "No other available display")
}

func (d *viewerDeck) menu(h uintptr) {
	menu, _, _ := user.NewProc("CreatePopupMenu").Call()
	if menu == 0 {
		return
	}
	defer user.NewProc("DestroyMenu").Call(menu)
	check := func(ok bool) uintptr {
		if ok {
			return 8
		}
		return 0
	}
	disable := func(ok bool) uintptr {
		if !ok {
			return 1
		}
		return 0
	}
	n := len(catViewer.sequence.paths)
	for i, text := range []string{iqText("顺序循环", "Loop"), iqText("随机播放", "Shuffle"), iqText("播完停止", "Play once")} {
		menuItem(menu, uintptr(i+1), text+"    A", check(d.order == deckLoop+i)|disable(n > 1))
	}
	menuItem(menu, 0, "", 0x800)
	for _, sec := range []int{3, 5, 10, 30, 60} {
		menuItem(menu, uintptr(100+sec), fmt.Sprintf(iqText("每张 %d 秒", "%d seconds"), sec), check(d.delay == sec)|disable(n > 1))
	}
	menuItem(menu, 0, "", 0x800)
	menuItem(menu, 10, iqText("上次浏览的位置    G", "Resume last photo    G"), disable(d.resume != ""))
	menuItem(menu, 11, iqText("下一显示器    N", "Next display    N"), disable(len(displays.screens) > 1))
	menuItem(menu, 12, iqText("适应 / 填满    F", "Fit / fill    F"), 0)
	menuItem(menu, 13, iqText("显示原始尺寸", "Actual pixels"), 0)
	menuItem(menu, 14, iqText("双图对比    C", "Side by side    C"), disable(n >= 2))
	menuItem(menu, 15, iqText("四图对比    Q", "Compare four    Q"), disable(n >= 4))
	pt, _ := cursorPoint()
	path := catViewer.rating.path
	user.NewProc("KillTimer").Call(h, viewerSlideTimer)
	id, _, _ := user.NewProc("TrackPopupMenu").Call(menu, 0x102, uintptr(pt.X), uintptr(pt.Y), 0, h, 0)
	if catViewer.window != h || catViewer.rating.path != path || privateMode() || vaultLocked() {
		return
	}
	switch {
	case id >= 1 && id <= 3:
		d.order = deckLoop + int(id) - 1
		d.bag = nil
	case id >= 103 && id <= 160:
		d.delay = int(id) - 100
	case id == 10:
		d.recall(h)
	case id == 11:
		d.switchScreen(h)
	case id == 12:
		d.stop(h)
		viewerToggleFit()
	case id == 13:
		d.stop(h)
		v := &catViewer.canvas
		v.reset(v.w, v.h)
		v.actualSize(point{v.w / 2, v.h / 2})
		d.zoomed()
	case id == 14 || id == 15:
		d.stop(h)
		viewerAction(h, viewTwo+id-14)
	}
	if d.playing {
		d.schedule(h)
	}
}

func (d *viewerDeck) command(h, key uintptr) {
	s, r := &catViewer.sequence, &catViewer.rating
	switch key {
	case 0x74: // F5
		if d.playing {
			d.stop(h)
		} else if len(s.paths) > 1 && !r.changed() {
			d.playing = true
			d.automatic = true
			d.hideInfo()
			d.schedule(h)
		}
	case 'A':
		d.order = deckLoop + (d.order-deckLoop+1)%3
		d.bag = nil
	case 'N':
		d.switchScreen(h)
	case 'G':
		d.recall(h)
	case 'L':
		d.strip = !d.strip
	case 'I':
		if d.info != nil {
			d.hideInfo()
		} else if !r.changed() {
			d.stop(h)
			d.showInfo()
		}
	case 'O':
		d.menu(h)
	}
	if h == catViewer.window {
		r.reveal(h)
		r.redraw(h)
	}
}

func (d *viewerDeck) event(h uintptr, msg uint32, w, l uintptr, p point) bool {
	s, r := &catViewer.sequence, &catViewer.rating
	if s.review != nil {
		return false
	}
	if msg == wmTimer {
		switch w {
		case viewerSlideTimer:
			d.slide(h)
			return true
		case viewerPanelTimer:
			user.NewProc("KillTimer").Call(h, viewerPanelTimer)
			if d.info != nil {
				d.info.poll()
				r.redraw(h)
			} else if d.thumbs != nil && !r.hidden && d.strip {
				if d.thumbs.changed() {
					r.redraw(h)
				}
				if d.awaitingThumbs() {
					user.NewProc("SetTimer").Call(h, viewerPanelTimer, 120, 0)
				}
			}
			return true
		}
	}
	if catViewer.comparison != nil {
		return false
	}
	if d.info != nil && d.info.event(h, msg, w, l, p) {
		return true
	}
	switch msg {
	case 0x100:
		switch w {
		case 'A', 'N', 'G', 'L', 'I', 'O', 0x74:
			if l&(1<<30) == 0 && !catViewer.dragging && !r.sliding {
				d.command(h, w)
			}
			return true
		case 'H', 'M':
		default:
			d.stop(h)
		}
	case 0x20a:
		if r.sliding || catViewer.dragging {
			return true
		}
		d.stop(h)
		if w&8 == 0 && len(s.paths) > 1 {
			d.wheel += int(int16(w >> 16))
			if steps := d.wheel / 120; steps != 0 {
				d.wheel %= 120
				moveViewer(h, -steps%len(s.paths))
			}
			return true
		}
	case 0x201, 0x203:
		if !r.hidden {
			for _, tool := range d.tools() {
				if tool.box.contains(p) {
					if msg == 0x201 {
						d.command(h, tool.action)
					}
					return true
				}
			}
			if area := d.stripBounds(); area.contains(p) {
				if msg == 0x201 {
					if index := stripHit(area, p, len(s.paths), s.index); index >= 0 {
						moveViewer(h, index-s.index)
					}
				}
				return true
			}
		}
		d.stop(h)
	case 0x7e: // stop when Windows changes the monitor configuration
		d.stop(h)
	}
	return false
}
