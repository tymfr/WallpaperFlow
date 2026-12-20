package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"syscall"
	"time"
	"unsafe"
)

const mediaSurfaceClass = "WallpaperFlowMediaCanvas"

type mediaOptions struct {
	Video, Clock, Date, Calendar bool
	Path                         string
	PauseFull, PauseBattery      bool
	Screen                       string
}

func (o mediaOptions) active() bool { return o.Video || o.Clock || o.Date || o.Calendar }
func (o mediaOptions) validate() error {
	if !o.Video {
		return nil
	}
	return validateVideoPath(o.Path)
}

type mediaFeed struct {
	cancel  context.CancelFunc
	ready   chan mediaFrame
	recycle chan []byte
	done    chan struct{}
	err     error
}
type mediaSurface struct {
	handle uintptr
	bounds rect
}

var mediaState struct {
	options       mediaOptions
	base          string
	registered    bool
	surfaces      []mediaSurface
	monitors      []monitor
	host          uintptr
	feed          *mediaFeed
	frame         mediaFrame
	failure, note string
	stamp         time.Time
}
var mediaWindow uintptr

func (d *mediaDecoder) rewind() error {
	// GUID_NULL and a VT_I8 PROPVARIANT express zero in 100 ns units.
	var guid [16]byte
	pos := [3]uint64{20, 0, 0}
	hr, _, _ := syscall.SyscallN(d.reader.methods[8], uintptr(unsafe.Pointer(d.reader)), uintptr(unsafe.Pointer(&guid)), uintptr(unsafe.Pointer(&pos)))
	return hresult("视频循环定位", hr)
}
func (f *mediaFeed) decode(ctx context.Context, path string) error {
	if err := mediaCodecStart(); err != nil {
		return err
	}
	defer mediaCodecStop()
	d, err := decodeVideo(path)
	if err != nil {
		return err
	}
	defer d.reader.release()
	var start time.Time
	var first, previous time.Duration
	var buffer []byte
	period := time.Second / 30
	for {
		if ctx.Err() != nil {
			return nil
		}
		if buffer == nil {
			select {
			case buffer = <-f.recycle:
			case <-ctx.Done():
				return nil
			}
		}
		frame, err := d.read(buffer)
		if errors.Is(err, io.EOF) {
			if start.IsZero() {
				return errors.New("视频中没有有效帧。")
			}
			if err = d.rewind(); err != nil {
				return err
			}
			start = time.Time{}
			continue
		}
		if err != nil {
			return err
		}
		buffer = frame.data
		if start.IsZero() {
			start = time.Now()
			first = frame.stamp
			previous = -period
		}
		stamp := frame.stamp - first
		if stamp < previous+period-time.Millisecond {
			continue
		}
		if left := time.Until(start.Add(stamp)); left > 0 {
			timer := time.NewTimer(min(left, 2*time.Second))
			select {
			case <-timer.C:
			case <-ctx.Done():
				timer.Stop()
				return nil
			}
		} else if left < -500*time.Millisecond {
			start = time.Now().Add(-stamp)
		}
		select {
		case f.ready <- frame:
		case <-ctx.Done():
			return nil
		}
		previous = stamp
		buffer = nil
	}
}
func startMediaFeed(path string) *mediaFeed {
	ctx, cancel := context.WithCancel(context.Background())
	f := &mediaFeed{cancel: cancel, ready: make(chan mediaFrame, 1), recycle: make(chan []byte, 2), done: make(chan struct{})}
	f.recycle <- nil
	f.recycle <- nil
	go func() { defer close(f.done); f.err = f.decode(ctx, path) }()
	return f
}
func mediaStart() {
	mediaState.base = appBase
	mediaState.options = mediaOptions{PauseFull: true, PauseBattery: true}
	mediaState.failure = ""
	if err := readJSON("media.json", &mediaState.options); err != nil {
		mediaState.options = mediaOptions{}
		mediaState.failure = "动态桌面设置读取失败。"
	} else if err = mediaState.options.validate(); err != nil {
		mediaState.failure = err.Error()
	}
	mediaTick()
}
func mediaReset() {
	if f := mediaState.feed; f != nil {
		f.cancel()
		mediaState.feed = nil
	}
	for _, s := range mediaState.surfaces {
		if ok, _, _ := user.NewProc("IsWindow").Call(s.handle); ok != 0 {
			user.NewProc("DestroyWindow").Call(s.handle)
		}
	}
	mediaState.surfaces = nil
	mediaState.monitors = nil
	mediaState.host = 0
	mediaState.frame = mediaFrame{}
}
func mediaPrivate() {
	if mediaWindow != 0 {
		user.NewProc("DestroyWindow").Call(mediaWindow)
	}
	mediaReset()
}
func mediaStop() {
	mediaPrivate()
	mediaState.options = mediaOptions{}
	mediaState.base = ""
}
func mediaPause(o mediaOptions, privacy, scene, full, onBattery, lowPower bool) string {
	switch {
	case privacy:
		return "安全模式"
	case scene:
		return "场景已暂停"
	case o.PauseFull && full:
		return "游戏或全屏应用"
	case o.PauseBattery && onBattery && lowPower:
		return "低电量或节电模式"
	}
	return ""
}
func mediaSuspendReason(o mediaOptions) string {
	full := false
	if o.PauseFull {
		_, full = foregroundRuleApp()
		var st uint32
		hr, _, _ := shell.NewProc("SHQueryUserNotificationState").Call(uintptr(unsafe.Pointer(&st)))
		full = full || hr == 0 && st == 3
	}
	var b struct {
		Line, Flags, Percent, Saver byte
		Remaining, Max              uint32
	}
	onBattery, lowPower := false, false
	if o.PauseBattery {
		ok, _, _ := kernel.NewProc("GetSystemPowerStatus").Call(uintptr(unsafe.Pointer(&b)))
		onBattery = ok != 0 && b.Line == 0 && b.Flags&128 == 0
		lowPower = b.Percent <= 25 || b.Flags&6 != 0 || b.Saver != 0
	}
	return mediaPause(o, privateMode(), plan.Paused, full, onBattery, lowPower)
}
func mediaTick() {
	o := mediaState.options
	defer func() {
		if mediaWindow != 0 && mediaForm.status != 0 {
			msg := mediaState.note
			if mediaState.failure != "" {
				msg = mediaState.failure
			}
			msg = localizedMediaStatus(msg)
			if editText(mediaForm.status) != msg {
				setText(mediaForm.status, msg)
			}
		}
	}()
	if !o.active() {
		mediaState.note = "动态桌面已关闭，沿用静态壁纸。"
		return
	}
	if mediaState.failure != "" {
		return
	}
	// A disconnected target is temporary; retain its stable device ID and
	// reattach when it returns instead of treating it as a decoder failure.
	if len(displays.screens) == 0 || o.Screen != "" && !slices.ContainsFunc(displays.screens, func(m monitor) bool { return m.id == o.Screen }) {
		mediaReset()
		mediaState.note = "等待所选显示器重新连接"
		return
	}
	if reason := mediaSuspendReason(o); reason != "" {
		mediaReset()
		mediaState.note = "已自动暂停 · " + reason
		return
	}
	if mediaState.host != 0 {
		exists, _, _ := user.NewProc("IsWindow").Call(mediaState.host)
		if exists == 0 || !slices.Equal(mediaState.monitors, displays.screens) {
			mediaReset()
		}
	}
	if len(mediaState.surfaces) == 0 {
		if err := attachMediaSurfaces(mediaDesktop(), displays.screens); err != nil {
			mediaReset()
			mediaState.failure = err.Error()
			return
		}
	}
	if f := mediaState.feed; f != nil {
		select {
		case <-f.done:
			if f.err != nil {
				mediaState.failure = f.err.Error()
			}
			mediaReset()
			return
		default:
		}
	}
	now := time.Now()
	if now.Truncate(time.Minute) != mediaState.stamp.Truncate(time.Minute) {
		mediaState.stamp = now
		mediaInvalidate()
	}
	mediaState.note = fmt.Sprintf("运行中 · %d 块屏幕", len(mediaState.surfaces))
	if o.Video && len(mediaState.frame.data) == 0 {
		mediaState.note = "正在打开视频…"
	}
}
func mediaInvalidate() {
	for _, s := range mediaState.surfaces {
		user.NewProc("InvalidateRect").Call(s.handle, 0, 0)
	}
}
func mediaReadFrame() {
	f := mediaState.feed
	if f == nil {
		return
	}
	select {
	case frame := <-f.ready:
		if mediaState.frame.data != nil {
			f.recycle <- mediaState.frame.data
		}
		mediaState.frame = frame
		for _, s := range mediaState.surfaces {
			visible, _, _ := user.NewProc("IsWindowVisible").Call(s.handle)
			if visible == 0 {
				user.NewProc("ShowWindow").Call(s.handle, 4)
			}
		}
		mediaInvalidate()
	default:
	}
}
func mediaChild(parent, after uintptr, class string) uintptr {
	h, _, _ := user.NewProc("FindWindowExW").Call(parent, after, uintptr(unsafe.Pointer(wide(class))), 0)
	return h
}
func mediaDesktop() uintptr {
	root := mediaChild(0, 0, "Progman")
	if root == 0 {
		return 0
	}
	// Some Explorer builds host the icon view below Progman, others use
	// a separate WorkerW. Never fall back to a visible popup over applications.
	for _, params := range [][2]uintptr{{13, 0}, {13, 1}, {0, 0}} {
		user.NewProc("SendMessageTimeoutW").Call(root, 0x052c, params[0], params[1], 2, 350, 0)
		if mediaChild(root, 0, "SHELLDLL_DefView") != 0 {
			if child := mediaChild(root, 0, "WorkerW"); child != 0 {
				return child
			}
			if sibling := mediaChild(0, root, "WorkerW"); sibling != 0 && mediaChild(sibling, 0, "SHELLDLL_DefView") == 0 {
				return sibling
			}
		}
		for h := mediaChild(0, 0, "WorkerW"); h != 0; h = mediaChild(0, h, "WorkerW") {
			if mediaChild(h, 0, "SHELLDLL_DefView") != 0 {
				if next := mediaChild(0, h, "WorkerW"); next != 0 {
					return next
				}
			}
		}
	}
	return 0
}
func attachMediaSurfaces(host uintptr, monitors []monitor) error {
	if len(monitors) == 0 {
		return errors.New("没有可用的扩展屏幕。")
	}
	if !mediaState.registered {
		if err := register(mediaSurfaceClass, mediaSurfaceProc, 0); err != nil && !errors.Is(err, syscall.Errno(1410)) {
			return err
		}
		mediaState.registered = true
	}
	if host == 0 {
		return errors.New("无法连接系统桌面图层，已保留静态壁纸。")
	}
	mediaState.host = host
	mediaState.monitors = slices.Clone(monitors)
	o := mediaState.options
	for _, m := range monitors {
		if o.Screen != "" && m.id != o.Screen {
			continue
		}
		r := m.bounds
		user.NewProc("MapWindowPoints").Call(0, host, uintptr(unsafe.Pointer(&r)), 2)
		if !o.Video {
			r.Right -= 42
			r.Top += 52
			r.Left = r.Right - 294
			r.Bottom = r.Top + widgetHeight(o)
		}
		h, err := createWindow(0x080000a0, mediaSurfaceClass, "", wsChild|0x04000000, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, host, 0)
		if err != nil {
			return err
		}
		mediaState.surfaces = append(mediaState.surfaces, mediaSurface{h, r})
		if !o.Video {
			user.NewProc("ShowWindow").Call(h, 4)
		}
	}
	if len(mediaState.surfaces) == 0 {
		return errors.New("指定屏幕已断开，请重新选择。")
	}
	if o.Video {
		timer, _, e := user.NewProc("SetTimer").Call(mediaState.surfaces[0].handle, 1, 20, 0)
		if timer == 0 {
			return e
		}
		mediaState.feed = startMediaFeed(o.Path)
	}
	return nil
}

func mediaSurfaceProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case wmTimer:
		mediaReadFrame()
	case 0x14:
		return 1
	case 0x84:
		return ^uintptr(0)
	case wmPaint:
		var ps paintStruct
		dc, _, _ := user.NewProc("BeginPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
		var r rect
		user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&r)))
		paintMedia(dc, r, mediaState.options, mediaState.frame, time.Now())
		user.NewProc("EndPaint").Call(h, uintptr(unsafe.Pointer(&ps)))
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
func widgetHeight(o mediaOptions) int32 {
	n := int32(30)
	if o.Clock {
		n += 50
	}
	if o.Date {
		n += 30
	}
	if o.Calendar {
		n += 235
	}
	return n
}
func monthGrid(now time.Time) [42]int {
	var days [42]int
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	offset := (int(first.Weekday()) + 6) % 7
	count := first.AddDate(0, 1, -1).Day()
	for i := range count {
		days[offset+i] = i + 1
	}
	return days
}
func paintMedia(dc uintptr, r rect, o mediaOptions, f mediaFrame, now time.Time) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	if f.w > 0 && f.h > 0 && len(f.data) >= f.w*f.h*4 {
		from, _ := renderLayout(renderSize{f.w, f.h}, renderSize{int(r.Right - r.Left), int(r.Bottom - r.Top)}, "fill")
		info := [10]int32{40, int32(f.w), -int32(f.h), 1 | 32<<16}
		gdi.NewProc("SetStretchBltMode").Call(dc, 3)
		gdi.NewProc("StretchDIBits").Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), uintptr(from.x), uintptr(from.y), uintptr(from.w), uintptr(from.h), uintptr(unsafe.Pointer(&f.data[0])), uintptr(unsafe.Pointer(&info)), 0, 0xcc0020)
	}
	if !o.Clock && !o.Date && !o.Calendar {
		return
	}
	if o.Video {
		r.Right -= 42
		r.Top += 52
		r.Left = r.Right - 294
		r.Bottom = r.Top + widgetHeight(o)
	}
	box(dc, r, 0x173842, 0x173842, 0)
	y := r.Top + 15
	line := func(s string, face uintptr, height int32) {
		label(dc, rect{r.Left, y, r.Right, y + height}, s, face, 0xfefefe, 1)
		y += height
	}
	if o.Clock {
		line(now.Format("15:04"), headingFont, 50)
	}
	if o.Date {
		line(mediaDateLabel(now), font, 30)
	}
	if o.Calendar {
		line(now.Format("2006.01"), boldFont, 32)
		for i, d := range []rune(tr("一二三四五六日")) {
			x := r.Left + 21 + 36*int32(i)
			label(dc, rect{x, y, x + 36, y + 27}, string(d), smallFont, 0x8cd5c3, 1)
		}
		y += 28
		for i, day := range monthGrid(now) {
			if day == 0 {
				continue
			}
			x, top := r.Left+21+36*int32(i%7), y+28*int32(i/7)
			area := rect{x, top, x + 36, top + 28}
			fg := uintptr(0xfefefe)
			if day == now.Day() {
				box(dc, area, 0x87e1bf, 0x87e1bf, 9)
				fg = 0x173842
			}
			label(dc, area, fmt.Sprint(day), smallFont, fg, 1)
		}
	}
}
