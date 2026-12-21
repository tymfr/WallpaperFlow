package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"photo-rotator/internal/photolab"
	"runtime"
	"slices"
	"syscall"
	"time"
	"unsafe"
)

const artClass = "WallpaperFlowExhibition"
const artTimer = 9537
const artFade = 800 * time.Millisecond

var artRegistered bool
var artStage *artPlayer

type artFrame struct {
	shot      artShot
	protected bool
	pixels    []byte
}
type artScreen struct {
	hwnd uintptr
	size renderSize
	artFrame
	previous, blend []byte
}
type artPlayer struct {
	clockMinute                         int64
	opts                                artOptions
	screens                             []artScreen
	shots                               []artShot
	start                               int
	cursor                              point
	idle, saver, music, motion, playing bool
	since, pause, checked               time.Time
	task                                <-chan []artFrame
	cancel                              context.CancelFunc
}

func artScreenBoxes() []rect {
	var boxes []rect
	for _, m := range displays.screens {
		boxes = append(boxes, m.bounds)
	}
	if len(boxes) == 0 {
		boxes = append(boxes, catFullScreen())
	}
	return boxes
}
func artBudget(bounds rect, n int, low bool) renderSize {
	limit := 1920
	if n > 1 {
		limit = 1600
	}
	if n > 2 {
		limit = 1280
	}
	if low || n > 4 {
		limit = 960
	}
	return renderSize{int(bounds.Right - bounds.Left), int(bounds.Bottom - bounds.Top)}.fit(limit)
}
func artFilm(p []byte) {
	// Grain is developed once per photo, never on the animation timer.
	seed := uint32(173)
	for i := 0; i+3 < len(p); i += 4 {
		seed = 1664525*seed + 1013904223
		noise := int(seed>>28) - 8
		p[i] = byte(min(255, 18+noise+int(p[i])*218/256))
		p[i+1] = byte(min(255, 14+noise+int(p[i+1])*229/256))
		p[i+2] = byte(min(255, 20+noise+int(p[i+2])*230/256))
	}
}
func artDecode(s artShot, size renderSize, o artOptions) artFrame {
	if !size.valid() || !artPermitted(s, o.Theme) || vaultHidden(s.path) || !privacyLocalPath(s.path) {
		return artFrame{}
	}
	img, e := renderOpen(s.path, true)
	if e != nil {
		return artFrame{}
	}
	defer img.close()
	protected := img.size.h >= img.size.w || s.theme == 5
	mode := "fill"
	if o.Fit {
		mode = "fit"
	} else if protected {
		mode = "portrait-blur"
	}
	pixels, e := displayPixels(img, size, mode, s.path)
	if e != nil {
		return artFrame{}
	}
	if o.Film {
		artFilm(pixels)
	}
	if o.Info {
		if file, e := os.Open(s.path); e == nil {
			ex, _ := photolab.ReadEXIF(file)
			file.Close()
			if summary := ex.Summary(); summary != "" {
				if s.meta != "" {
					summary += "    /    " + s.meta
				}
				s.meta = summary
			}
		}
	}
	if s.meta == "" {
		s.meta = fmt.Sprintf("%d × %d", img.size.w, img.size.h)
	}
	return artFrame{shot: s, pixels: pixels, protected: protected}
}

// One decoder processes every screen for a round. The player publishes a
// complete round in a single UI tick, including on portrait and mixed-DPI setups.
func artDecodeRound(ctx context.Context, sizes []renderSize, shots []artShot, start int, o artOptions) []artFrame {
	if ctx.Err() != nil || len(shots) == 0 || len(sizes) == 0 {
		return nil
	}
	select {
	case flowDecoders <- struct{}{}:
		defer func() { <-flowDecoders }()
	case <-ctx.Done():
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, err := initGraphics()
	if err != nil {
		return nil
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	index := start
	frames := make([]artFrame, len(sizes))
	for i, size := range sizes {
		if o.Mirror && i > 0 && size == sizes[0] {
			frames[i] = frames[0]
			continue
		}
		if o.Mirror {
			index = start
		}
		for tries := 0; tries < min(len(shots), 40); tries++ {
			if ctx.Err() != nil {
				return nil
			}
			frames[i] = artDecode(shots[index%len(shots)], size, o)
			index++
			if len(frames[i].pixels) > 0 {
				break
			}
		}
		if len(frames[i].pixels) == 0 {
			return nil
		}
	}
	return frames
}

func (u *artPlayer) next(delta int) {
	if u.task != nil || len(u.shots) == 0 {
		return
	}
	step := min(len(u.screens), len(u.shots))
	if u.opts.Mirror || step == len(u.shots) {
		step = 1
	}
	u.start = (u.start + delta*step + len(u.shots)) % len(u.shots)
	sizes := make([]renderSize, len(u.screens))
	for i, f := range u.screens {
		sizes[i] = f.size
	}
	result := make(chan []artFrame, 1)
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	u.task = result
	go func(start int, shots []artShot, opts artOptions) {
		result <- artDecodeRound(ctx, sizes, shots, start, opts)
	}(u.start, u.shots, u.opts)
}
func (u *artPlayer) accept(frames []artFrame, now time.Time) bool {
	if len(frames) != len(u.screens) {
		return false
	}
	for i, n := range frames {
		if len(n.pixels) == 0 || !artPermitted(n.shot, u.opts.Theme) || vaultHidden(n.shot.path) || !allowed(n.shot.path) {
			return false
		}
		screen := &u.screens[i]
		if u.pause.IsZero() && u.motion && u.opts.Dissolve && len(screen.pixels) == len(n.pixels) {
			screen.previous = screen.pixels
			if len(screen.blend) != len(n.pixels) {
				screen.blend = make([]byte, len(n.pixels))
			}
		} else {
			screen.previous = nil
		}
		screen.artFrame = n
	}
	u.since = now
	if !u.pause.IsZero() {
		u.pause = now
	}
	return true
}
func (u *artPlayer) update(now time.Time) bool {
	if privateMode() || !vaultGalleryAllowed() {
		return false
	}
	if now.Sub(u.checked) >= time.Second {
		u.checked = now
		if u.saver && saverProtected() {
			return false
		}
		if u.idle && (sceneSuspendAI() || plan.Paused) {
			return false
		}
		for _, f := range u.screens {
			if f.shot.path != "" && (!allowed(f.shot.path) || vaultHidden(f.shot.path) || !artPermitted(f.shot, u.opts.Theme)) {
				return false
			}
		}
		motion := flowMotion() && !sceneEconomyActive()
		if motion != u.motion {
			u.motion = motion
			u.armTimer()
		}
	}
	changed := false
	if minute := now.Unix() / 60; (u.opts.Clock || u.opts.Date) && u.clockMinute != minute {
		u.clockMinute = minute
		changed = true
	}
	if u.task != nil {
		select {
		case frames := <-u.task:
			u.cancel()
			u.cancel = nil
			u.task = nil
			if !u.accept(frames, now) {
				return false
			}
			changed = true
		default:
		}
	}
	elapsed := now.Sub(u.since)
	if u.pause.IsZero() && !u.since.IsZero() {
		if elapsed >= time.Duration(u.opts.Seconds)*time.Second && len(u.shots) > 1 {
			u.next(1)
		}
		if u.motion && u.opts.Zoom && !u.opts.Fit && elapsed <= time.Duration(u.opts.Seconds)*time.Second {
			changed = true
		}
		for i := range u.screens {
			f := &u.screens[i]
			if f.previous != nil {
				if !u.motion || elapsed >= artFade {
					f.previous = nil
					f.blend = nil
				}
				changed = true
			}
		}
	}
	if changed {
		u.refresh()
	}
	return true
}
func (u *artPlayer) refresh() {
	for _, f := range u.screens {
		user.NewProc("InvalidateRect").Call(f.hwnd, 0, 0)
	}
}
func (u *artPlayer) armTimer() bool {
	ms := uintptr(350)
	if u.motion && (u.opts.Dissolve || u.opts.Zoom && !u.opts.Fit) {
		ms = 80
	}
	ok, _, _ := user.NewProc("SetTimer").Call(u.screens[0].hwnd, artTimer, ms, 0)
	return ok != 0
}
func (u *artPlayer) togglePause(now time.Time) {
	if u.pause.IsZero() {
		u.pause = now
		if u.music {
			artMCI("pause wfart")
		}
	} else {
		if !u.since.IsZero() {
			u.since = u.since.Add(now.Sub(u.pause))
		}
		u.pause = time.Time{}
		if u.music {
			artMCI("resume wfart")
		}
	}
	u.refresh()
}
func (u *artPlayer) paint(h uintptr, f *artScreen) {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	var r rect
	user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
	if privateMode() || !vaultGalleryAllowed() || len(f.pixels) == 0 || vaultHidden(f.shot.path) {
		box(dc, r, 0x05090e, 0x05090e, 0)
		return
	}
	now := time.Now()
	if !u.pause.IsZero() {
		now = u.pause
	}
	elapsed := max(time.Duration(0), now.Sub(u.since))
	pixels := f.pixels
	if len(f.previous) > 0 && elapsed < artFade && u.motion {
		renderMix(f.blend, f.previous, f.pixels, int(256*elapsed/artFade))
		pixels = f.blend
	}
	w, hgt := f.size.w, f.size.h
	dx, dy := 0, 0
	if u.motion && u.opts.Zoom && !u.opts.Fit && !f.protected && len(f.previous) == 0 {
		zoom := min(1.0, elapsed.Seconds()/float64(u.opts.Seconds)) * .045
		dx, dy = int(float64(w)*zoom), int(float64(hgt)*zoom)
	}
	info := [10]int32{40, int32(w), -int32(hgt), 1 | 32<<16}
	gdi.NewProc("SetStretchBltMode").Call(dc, 4)
	gdi.NewProc("StretchDIBits").Call(dc, 0, 0, uintptr(r.Right), uintptr(r.Bottom), uintptr(dx), uintptr(dy), uintptr(w-2*dx), uintptr(hgt-2*dy), uintptr(unsafe.Pointer(&pixels[0])), uintptr(unsafe.Pointer(&info)), 0, 0xcc0020)
	if u.opts.Info && r.Right > 230 && r.Bottom > 120 {
		opacity := uintptr(100)
		if u.motion && elapsed < artFade {
			opacity = uintptr(100 * elapsed / artFade)
		}
		gdi.NewProc("SetBkMode").Call(dc, 1)
		name := tr(artThemes[f.shot.theme])
		x, y := r.Right/25, r.Bottom-r.Bottom/15-65
		// Shadowed type stays legible without hiding the bottom of the photograph.
		for _, offset := range []int32{2, 0} {
			fg := flowMix(0x38434d, 0xfafafa, opacity)
			if offset != 0 {
				fg = 0x11161b
			}
			label(dc, rect{x + offset, y + offset, r.Right - 18, y + 39 + offset}, name, headingFont, fg, 0x8000)
			label(dc, rect{x + offset, y + 39 + offset, r.Right - 18, y + 65 + offset}, f.shot.meta, font, fg, 0x8000)
		}
	}
	if (u.opts.Clock || u.opts.Date) && r.Right > 260 && r.Bottom > 180 {
		now := time.Now()
		x, y := r.Right/25, r.Bottom/18
		for _, offset := range []int32{2, 0} {
			color := uintptr(0xfafafa)
			if offset != 0 {
				color = 0x11161b
			}
			line := y + offset
			if u.opts.Clock {
				label(dc, rect{x + offset, line, x + 182 + offset, line + 40}, now.Format("15:04"), headingFont, color, 0)
				line += 40
			}
			if u.opts.Date {
				label(dc, rect{x + offset, line, x + 185 + offset, line + 28}, now.Format("2006 · 01 · 02"), boldFont, color, 0)
			}
		}
	}
	if !u.pause.IsZero() {
		label(dc, rect{22, 14, r.Right - 24, 60}, "Ⅱ   "+tr("已暂停"), boldFont, 0xfafafa, 2)
	}
}
func artLaunch(shots []artShot, o artOptions, bounds []rect, idle, saver, visible bool) error {
	if privateMode() || !vaultGalleryAllowed() || len(shots) == 0 || len(bounds) == 0 || len(bounds) > 16 || !o.valid() {
		return errors.New(tr("本栏暂无可用图片。"))
	}
	if artStage != nil {
		return nil
	}
	if !artRegistered {
		if err := register(artClass, artProc, 0); err != nil && err != syscall.Errno(1410) {
			return err
		}
		artRegistered = true
	}
	u := &artPlayer{shots: slices.Clone(shots), opts: o.normalized(), idle: idle, saver: saver, motion: flowMotion() && !sceneEconomyActive()}
	u.cursor, _ = cursorPoint()
	artStage = u
	for _, r := range bounds {
		size := artBudget(r, len(bounds), !u.motion)
		if !size.valid() {
			artStop()
			return errors.New(tr("显示区域不可用。"))
		}
		ex := uintptr(0x80)
		if visible {
			ex |= 8
		}
		h, err := createWindow(ex, artClass, "", wsPopup, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, 0, 0)
		if err != nil {
			artStop()
			return err
		}
		u.screens = append(u.screens, artScreen{hwnd: h, size: size})
	}
	if !u.armTimer() {
		artStop()
		return errors.New(tr("计时器启动失败。"))
	}
	if visible && u.opts.Music != "" {
		if err := artMusicStart(u.opts.Music); err == nil {
			u.music = true
		} else if !idle && !saver {
			artStop()
			return err
		}
	}
	u.next(0)
	if visible {
		for _, f := range u.screens {
			user.NewProc("ShowWindow").Call(f.hwnd, 4)
		}
		user.NewProc("SetForegroundWindow").Call(u.screens[0].hwnd)
		user.NewProc("SetFocus").Call(u.screens[0].hwnd)
	}
	u.playing = true
	return nil
}
func artStop() {
	u := artStage
	if u == nil {
		return
	}
	artStage = nil
	if u.cancel != nil {
		u.cancel()
	}
	if u.music {
		artMCI("close wfart")
	}
	for _, f := range u.screens {
		user.NewProc("KillTimer").Call(f.hwnd, artTimer)
		user.NewProc("DestroyWindow").Call(f.hwnd)
	}
	if u.playing && u.saver {
		user.NewProc("PostQuitMessage").Call(0)
	}
}
func artProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := artStage
	if u != nil {
		switch msg {
		case 0x87:
			return 0x84 // DLGC_WANTALLKEYS, including Esc on idle entry.
		case 0x14:
			return 1
		case 0x20:
			user.NewProc("SetCursor").Call(0)
			return 1
		case wmPaint:
			for i := range u.screens {
				if u.screens[i].hwnd == h {
					u.paint(h, &u.screens[i])
					return 0
				}
			}
		case wmTimer:
			if w == artTimer && !u.update(time.Now()) {
				artStop()
			}
			return 0
		case wmClose, 0x7e, 0x204, 0x207, 0x20b:
			artStop()
			return 0
		case 0x1c:
			if u.playing && w == 0 {
				artStop()
			}
			return 0
		case 0x200:
			if u.idle || u.saver {
				if p, ok := cursorPoint(); ok {
					dx, dy := p.X-u.cursor.X, p.Y-u.cursor.Y
					if dx*dx+dy*dy > 16 {
						artStop()
					}
				}
			}
			return 0
		case 0x100, 0x104, 0x201, 0x20a:
			switch {
			case u.idle || u.saver || msg == 0x104 || msg == 0x100 && w == 27:
				artStop()
			case msg == 0x100 && w == 32:
				u.togglePause(time.Now())
			case msg == 0x100 && w == 37 || msg == 0x20a && int16(w>>16) > 0:
				u.next(-1)
			case msg == 0x100 && w == 'T':
				u.opts.Clock = !u.opts.Clock
				u.refresh()
			case msg == 0x100 && w == 'D':
				u.opts.Date = !u.opts.Date
				u.refresh()
			case msg == 0x100 && w == 'I':
				u.opts.Info = !u.opts.Info
				u.refresh()
			case msg == 0x100 && w == 39 || msg == 0x201 || msg == 0x20a:
				u.next(1)
			}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
