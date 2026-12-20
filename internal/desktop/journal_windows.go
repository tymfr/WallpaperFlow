package desktop

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"unsafe"
)

const (
	journalW     = 924
	journalH     = 596
	journalTick  = 9163
	journalHide  = 9164
	journalClass = "WallpaperFlowDailyJournal"
)
const (
	jDate = 9400 + iota
	jSwitch
	jLeft
	jRight
	jFavorite
	jCollect
	jOriginal
	jUse
	jSave
	jStart
	jTab
	jMix = jTab + 50
)

var journalRegistered bool
var journal *journalUI

type journalBuild struct {
	issue journalIssue
	err   error
}
type journalUI struct {
	h                    uintptr
	controls             map[uintptr]uintptr
	book                 journalBook
	date, section, index int
	paths                []string
	covers               [2]deskPreview
	thumbs               *galleryThumbs
	build                <-chan journalBuild
	cancel               context.CancelFunc
	info                 string
	hot                  int
	polling              bool
}

func journalWindow() uintptr {
	if journal == nil {
		return 0
	}
	return journal.h
}
func closeJournal() {
	if h := journalWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}

func openJournal() error {
	if privateMode() {
		return nil
	}
	if !journalRegistered {
		if err := register(journalClass, journalProc, whiteBrush); err != nil {
			return err
		}
		journalRegistered = true
	}
	if journal == nil {
		h, e := centered(journalClass, "拾景  ·  "+tr("今日画报"), journalW, journalH, 0x02ca0000)
		if e != nil {
			return e
		}
		setupJournal(h)
	} else if len(journal.book.Issues) == 0 || journal.book.Issues[0].Date != time.Now().Format(time.DateOnly) {
		journal.generate(false)
	}
	displayForm(journal.h)
	return nil
}

func setupJournal(h uintptr) {
	u := &journalUI{h: h, controls: map[uintptr]uintptr{}, thumbs: newGalleryThumbs(), hot: -1}
	journal = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, name string, x, y, w, height int32) {
		u.controls[id] = formControl(h, "BUTTON", tr(name), 0x1000b, x, y, w, height, id)
	}
	u.controls[jDate] = formCombo(h, 553, 20, 204, nil, jDate)
	btn(jSwitch, "换一组", 772, 14, 128, 38)
	for i, s := range journalSections {
		btn(jTab+uintptr(i), s, 23+int32(i)*126, 67, 120, 35)
	}
	btn(jLeft, "‹", 23, 520, 42, 37)
	btn(jRight, "›", 75, 520, 42, 37)
	btn(jFavorite, "收藏", 127, 520, 108, 37)
	btn(jCollect, "收藏本栏", 245, 520, 121, 37)
	btn(jOriginal, "看原图", 376, 520, 110, 37)
	btn(jUse, "设为壁纸", 496, 520, 122, 37)
	btn(jSave, "保存相册", 628, 520, 126, 37)
	btn(jStart, "只轮换本栏", 764, 520, 136, 37)
	if e := readJSON(journalArchiveFile, &u.book); e != nil {
		u.book = journalBook{}
	}
	btn(jMix, u.book.Mix.caption(), 238, 14, 180, 38)
	u.book.Issues = u.book.Issues[:min(len(u.book.Issues), journalKeep)]
	if len(u.book.Issues) > 0 && u.book.Issues[0].Date == time.Now().Format(time.DateOnly) && len(journalPage(u.book.Issues[0], jCover)) > 0 {
		u.choices()
		u.openPage(jCover)
	} else {
		u.generate(false)
	}
}

func (u *journalUI) choices() {
	names := make([]string, len(u.book.Issues))
	for i, v := range u.book.Issues {
		names[i] = fmt.Sprintf("%s   /   %02d", v.Date, v.Edition)
	}
	setRawChoices(u.controls[jDate], names)
	setSelection(u.controls[jDate], u.date)
}
func (u *journalUI) generate(again bool) {
	if u.build != nil || privateMode() {
		return
	}
	var prev journalIssue
	if again && len(u.book.Issues) > 0 {
		prev = u.book.Issues[0]
	}
	req := journalMakeRequest(time.Now(), prev)
	req.mix = u.book.Mix
	req.recent = u.book.recent(req.at.Format(time.DateOnly))
	u.paths = nil
	u.covers = [2]deskPreview{}
	u.info = ""
	ctx, cancel := context.WithCancel(context.Background())
	result := make(chan journalBuild, 1)
	u.cancel, u.build = cancel, result
	go func() {
		issue, e := journalCollect(ctx, req)
		if ctx.Err() == nil {
			result <- journalBuild{issue, e}
		}
	}()
	u.buttons()
	u.wake()
	u.invalidate()
}
func (u *journalUI) wake() {
	if !u.polling && journal == u {
		user.NewProc("SetTimer").Call(u.h, journalTick, 52, 0)
		u.polling = true
	}
}
func (u *journalUI) invalidate() {
	if journal == u {
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x81)
	}
}
func (u *journalUI) buttons() {
	active := u.build == nil
	some := active && len(u.paths) > 0
	for id, h := range u.controls {
		on := active
		if id >= jLeft && id <= jStart {
			on = some
		}
		if id == jLeft || id == jRight {
			on = some && len(u.paths) > 1
		}
		var flag uintptr
		if on {
			flag = 1
		}
		user.NewProc("EnableWindow").Call(h, flag)
	}
	fav := "收藏"
	if some && pathIndex(prefs.Favorites, u.paths[u.index]) >= 0 {
		fav = "取消收藏"
	}
	setText(u.controls[jFavorite], tr(fav))
	apply := "设为壁纸"
	if u.section == jPair {
		apply = "应用双屏"
	}
	setText(u.controls[jUse], tr(apply))
}
func (u *journalUI) openPage(section int) {
	u.section = section
	u.paths = nil
	if u.date < len(u.book.Issues) {
		u.paths = journalPage(u.book.Issues[u.date], section)
	}
	u.index = 0
	u.hot = -1
	u.info = ""
	u.covers = [2]deskPreview{}
	keys := make([]string, 0, len(u.paths))
	for _, p := range u.paths {
		if it, ok := catalogLookup(p); ok {
			keys = append(keys, it.Thumb)
		}
	}
	if u.thumbs.update(keys) {
		u.wake()
	}
	u.thumbs.mu.Lock()
	for k := range u.thumbs.cache {
		if !u.thumbs.wanted[k] {
			delete(u.thumbs.cache, k)
		}
	}
	u.thumbs.mu.Unlock()
	u.selectPhoto(0)
}
func (u *journalUI) selectPhoto(index int) {
	u.info = ""
	if n := len(u.paths); n > 0 {
		u.index = ((index % n) + n) % n
		first, count := u.index, 1
		if u.section == jPair {
			first -= first % 2
			count = 2
		}
		for i := 0; i < count; i++ {
			b := journalFrame(i, count)
			c := &u.covers[i]
			path := u.paths[first+i]
			if c.file != path {
				var old []byte
				if flowMotion() && c.w == b.Right-b.Left && c.h == b.Bottom-b.Top {
					old = c.pixels
				}
				*c = deskPreview{file: path, w: b.Right - b.Left, h: b.Bottom - b.Top, old: old}
			}
		}
		u.wake()
	}
	u.buttons()
	u.invalidate()
}
func (u *journalUI) tick() {
	if privateMode() {
		closeJournal()
		return
	}
	select {
	case built := <-u.build:
		u.cancel()
		u.cancel = nil
		u.build = nil
		if built.err == nil {
			u.book.add(built.issue)
			u.date = 0
			built.err = atomicJSON(dataPath(journalArchiveFile), u.book)
		}
		u.choices()
		u.openPage(u.section)
		if built.err != nil {
			u.info = galleryError(built.err)
		}
	default:
	}
	pending := u.build != nil
	changed := u.thumbs.changed()
	u.thumbs.mu.Lock()
	pending = pending || len(u.thumbs.queue) != 0 || u.thumbs.loading != "" || u.thumbs.dirty
	u.thumbs.mu.Unlock()
	for i := range u.covers {
		c := &u.covers[i]
		if c.file == "" || c.failed {
			continue
		}
		if c.pixels == nil {
			if c.ready == nil {
				c.ready = originalPreview(c.file, c.w, c.h, false)
			}
			select {
			case pic := <-c.ready:
				c.ready = nil
				c.pixels = pic.image
				if len(c.pixels) != int(c.w*c.h*4) {
					c.failed = true
					c.old = nil
					changed = true
					continue
				}
				c.tone = flowSample(c.pixels)
				flowShade(c.pixels, int(c.w), int(c.h), false)
				if c.old != nil {
					c.since = time.Now()
					c.blend = make([]byte, len(c.pixels))
				}
				changed = true
			default:
				pending = true
			}
		}
		if c.old != nil && c.pixels != nil {
			elapsed := time.Since(c.since)
			if elapsed >= 240*time.Millisecond || !flowMotion() {
				c.old = nil
				c.blend = nil
			} else {
				renderMix(c.blend, c.old, c.pixels, int(elapsed*256/(240*time.Millisecond)))
				pending = true
			}
			changed = true
		}
	}
	if changed {
		u.invalidate()
	}
	if !pending {
		user.NewProc("KillTimer").Call(u.h, journalTick)
		u.polling = false
	}
}
func (u *journalUI) apply() error {
	if plan.Paused || len(plan.Dirs) > 0 || displays.busy {
		return errors.New(tr("当前场景限制播放。"))
	}
	if u.section != jPair {
		return singleScreen(flowSlot(), u.paths[u.index])
	}
	if wall == nil || screenCount() != 2 || len(wall.locks) > 0 {
		return errors.New(tr("请连接双屏，开启每屏不同并解锁屏幕。"))
	}
	first := u.index / 2 * 2
	return restoreSet(slices.Clone(u.paths[first : first+2]))
}
func (u *journalUI) action(id uintptr) error {
	if id == 2 || privateMode() {
		closeJournal()
		return nil
	}
	if u.build != nil {
		return nil
	}
	u.info = ""
	switch {
	case id == jDate:
		u.date = selected(u.controls[jDate])
		u.openPage(u.section)
	case id == jMix:
		return u.adjustMix()
	case id == jSwitch:
		u.generate(true)
	case id >= jTab && id < jTab+jPageCount:
		u.openPage(int(id - jTab))
	case len(u.paths) == 0:
		return nil
	case id == jLeft || id == jRight:
		n := 1
		if u.section == jPair && len(u.paths) > 2 {
			n = 2
		}
		if id == jLeft {
			n = -n
		}
		u.selectPhoto(u.index + n)
	case id == jFavorite:
		if err := markFavorite(u.paths[u.index]); err != nil {
			return err
		}
		u.buttons()
	case id == jCollect:
		if u.date >= len(u.book.Issues) || !slices.Equal(u.paths, journalPage(u.book.Issues[u.date], u.section)) {
			return errors.New(tr("图库已更新，请重新选择栏目。"))
		}
		next := prefs
		next.Favorites = slices.Clone(prefs.Favorites)
		for _, path := range u.paths {
			if pathIndex(next.Favorites, path) < 0 && pathIndex(prefs.Excluded, path) < 0 {
				next.Favorites = append(next.Favorites, path)
			}
		}
		added := next.Favorites[len(prefs.Favorites):]
		if len(added) > 0 {
			if err := saveLibraryChange(next); err != nil {
				return err
			}
			for _, path := range added {
				_ = aiPrefer(path, 10)
			}
		}
		u.info = fmt.Sprintf(tr("已新增 %d 张收藏。"), len(added))
		u.buttons()
	case id == jOriginal:
		return photoSequence(u.paths, u.index).open(catFullScreen(), u.thumbs)
	case id == jUse:
		return u.apply()
	case id == jSave || id == jStart:
		if e := journalSave(u.book.Issues[u.date], u.section, u.paths, id == jStart); e != nil {
			return e
		}
		u.info = tr("已保存为虚拟相册。")
		if id == jStart {
			u.info = fmt.Sprintf(tr("已设为轮换相册（%d 张），可在桌面总览切回目录。"), len(u.paths))
		}
	}
	return nil
}

func journalProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := journal; u != nil && u.h == h {
		var err error
		switch msg {
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
			}
			close(u.thumbs.stop)
			user.NewProc("KillTimer").Call(h, journalTick)
			journal = nil
			return 0
		case wmPaint:
			u.paint()
			return 0
		case 0x14:
			return 1
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d != nil && d.Type == 4 {
				u.draw(*d)
				return 1
			}
		case wmTimer:
			if w == journalTick {
				u.tick()
				return 0
			}
		case wmCommand:
			if w>>16 == 0 || w>>16 == 1 {
				err = u.action(w & 0xffff)
			}
		case 0x87:
			return 0x85
		case 0x100:
			switch w {
			case 27:
				closeJournal()
				return 0
			case 37:
				err = u.action(jLeft)
			case 39:
				err = u.action(jRight)
			case 'F':
				err = u.action(jFavorite)
			case 13:
				err = u.action(jOriginal)
			}
		case 0x20a:
			if int16(w>>16) < 0 {
				err = u.action(jRight)
			} else {
				err = u.action(jLeft)
			}
		case 0x201:
			p := point{int32(int16(l)), int32(int16(l >> 16))}
			user.NewProc("SetFocus").Call(h)
			for i := range u.paths {
				if journalThumb(i, len(u.paths)).contains(p) {
					u.selectPhoto(i)
					return 0
				}
			}
			if u.section == jPair && len(u.paths) > 0 {
				for i := 0; i < 2; i++ {
					if journalFrame(i, 2).contains(p) {
						u.selectPhoto(u.index/2*2 + i)
						break
					}
				}
			} else if journalFrame(0, 1).contains(p) && u.build == nil {
				err = photoSequence(u.paths, u.index).open(clickScreen(h, p), u.thumbs)
			}
		}
		if err != nil {
			u.info = galleryError(err)
		}
		if msg == wmCommand || msg == 0x100 || msg == 0x201 || msg == 0x20a {
			u.invalidate()
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
