package desktop

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

// The viewer owns its GDI+ token and source independently of the saver,
// next-photo preview and gallery thumbnails. Its window lives on the UI thread.
const catalogViewerClass = "PhotoRotatorFullPhoto"

var catViewerRegistered bool
var aiViewed struct {
	path  string
	start time.Time
}
var catViewer struct {
	deck                 viewerDeck
	comparison           *viewerCompare
	faces                []subjectBox
	face                 int
	window, token, image uintptr
	canvas               catViewport
	rating               viewerRating
	frame                viewerFrame
	loading              *viewerLoad
	sequence             viewerSequence
	cached               viewerRaster
	dragging             bool
	cursor               point
}

type catViewport struct {
	imageW, imageH, w, h int32
	zoom, x, y           float64
}

func (v *catViewport) reset(w, h int32) {
	v.w, v.h = max(1, w), max(1, h)
	v.zoom = 1
	v.keepVisible()
}
func (v catViewport) size() (float64, float64) {
	ratio := min(float64(v.w)/float64(v.imageW), float64(v.h)/float64(v.imageH)) * v.zoom
	return float64(v.imageW) * ratio, float64(v.imageH) * ratio
}
func (v *catViewport) keepVisible() {
	width, height := v.size()
	axis := func(offset, frame, length float64) float64 {
		if length <= frame {
			return .5 * (frame - length)
		}
		return max(frame-length, min(0., offset))
	}
	v.x = axis(v.x, float64(v.w), width)
	v.y = axis(v.y, float64(v.h), height)
}
func (v *catViewport) wheel(p point, delta int16) {
	old := v.zoom
	v.zoom = min(32., max(1., old*math.Pow(1.25, float64(delta)/120)))
	v.x = float64(p.X) - (float64(p.X)-v.x)*v.zoom/old
	v.y = float64(p.Y) - (float64(p.Y)-v.y)*v.zoom/old
	v.keepVisible()
}

func registerCatalogViewer() error {
	if catViewerRegistered {
		return nil
	}
	name := wide(catalogViewerClass)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	wc := windowClass{Style: 0xb, Proc: syscall.NewCallback(catalogViewerProc), Instance: instance, Name: name, Cursor: cursor, Icon: appIcon(32)}
	result, _, err := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(name)
	if result == 0 {
		return err
	}
	catViewerRegistered = true
	return nil
}
func catFullScreen() rect {
	p, _ := cursorPoint()
	return fullScreenAt(p)
}

func fullScreenAt(p point) rect {
	r := rect{p.X, p.Y, p.X + 1, p.Y + 1}
	monitor, _, _ := user.NewProc("MonitorFromRect").Call(uintptr(unsafe.Pointer(&r)), 2)
	var details struct {
		size         uint32
		screen, work rect
		flags        uint32
	}
	details.size = uint32(unsafe.Sizeof(details))
	ok, _, _ := user.NewProc("GetMonitorInfoW").Call(monitor, uintptr(unsafe.Pointer(&details)))
	if ok != 0 {
		return details.screen
	}
	w, _, _ := user.NewProc("GetSystemMetrics").Call(0)
	h, _, _ := user.NewProc("GetSystemMetrics").Call(1)
	return rect{Right: int32(w), Bottom: int32(h)}
}

func viewPhoto(path string) error { return photoSequence([]string{path}, 0).open(catFullScreen(), nil) }
func viewPhotoAt(path string, bounds rect) error {
	return homeSequence(path, flowSlot()).open(bounds, nil)
}
func showPhotoViewer() {
	if photoUI.pages[catViewer.window] != nil {
		describeError(photoUI.show(workViewer, true))
		catViewer.rating.reveal(catViewer.window)
		return
	}
	catViewer.rating.reveal(catViewer.window)
	user.NewProc("ShowWindow").Call(catViewer.window, 5)
	user.NewProc("SetForegroundWindow").Call(catViewer.window)
	user.NewProc("SetFocus").Call(catViewer.window)
	user.NewProc("UpdateWindow").Call(catViewer.window)
}
func prepareCatalogViewer(path string, bounds rect) error {
	if privateMode() || vaultLocked() || vaultHidden(path) || !privacyLocalPath(path) {
		return errLocalOnly
	}
	closePhotoViewer()
	if err := registerCatalogViewer(); err != nil {
		return err
	}
	token, err := initGraphics()
	if err != nil {
		return err
	}
	catViewer.token = token
	img, err := renderOpen(path, true)
	if err != nil {
		releaseCatalogViewer()
		return err
	}
	catViewer.image = img.h
	return createPhotoWindow(path, bounds, img.size)
}

func createPhotoWindow(path string, bounds rect, size renderSize) error {
	embedded := workVisible() && len(catViewer.sequence.paths) > 0
	if embedded {
		bounds = rect{0, 0, photoUI.width - photoUI.left, photoUI.height - photoUI.top}
	}
	setupViewerPhoto(path, bounds, size)
	v := &catViewer.canvas
	var hwnd uintptr
	var err error
	if embedded {
		hwnd, err = createWindow(0, catalogViewerClass, "图片预览", wsChild, 0, 0, v.w, v.h, photoUI.view, 0)
		if err == nil {
			photoUI.pages[hwnd] = &workPage{h: hwnd, route: workViewer, min: point{380, 320}, grow: true}
		}
	} else {
		hwnd, err = createWindow(0x88, catalogViewerClass, "图片预览", wsPopup, bounds.Left, bounds.Top, v.w, v.h, 0, 0)
	}
	if err != nil {
		releaseCatalogViewer()
		return err
	}
	catViewer.window = hwnd
	catViewer.deck.start()
	catViewer.rating.caption.start(hwnd, path)
	return nil
}
func setupViewerPhoto(path string, bounds rect, size renderSize) {
	v := &catViewer.canvas
	v.imageW, v.imageH = int32(size.w), int32(size.h)
	v.reset(bounds.Right-bounds.Left, bounds.Bottom-bounds.Top)
	catViewer.rating.start(path)
	if renderer != nil {
		for i, m := range displays.screens {
			if m.bounds == bounds {
				if info, e := os.Stat(path); e == nil {
					catViewer.frame = viewerFrame{screen: m, index: i, stamp: info.ModTime().UnixNano(), length: info.Size()}
				}
				break
			}
		}
	}
}

var confirmRatingDiscard = albumConfirm

// Prompt on explicit navigation only. A privacy lock must always be able
// to destroy the window immediately, even while a prompt is open.
func mayExitViewer(h uintptr) bool { return mayLeaveViewer(h, false) }
func mayLeaveViewer(h uintptr, moving bool) bool {
	if h != catViewer.window {
		return false
	}
	v := &catViewer.rating
	if !v.changed() || privateMode() || vaultLocked() {
		return true
	}
	path := v.path
	prompt := tr("评分 %d 尚未保存。放弃修改并退出吗？\n选择“否”返回，按回车或点击“保存评分”。")
	if moving {
		prompt = tr("评分 %d 尚未保存。放弃修改并切换图片吗？")
	}
	discard := confirmRatingDiscard(h, fmt.Sprintf(prompt, v.value))
	return discard && h == catViewer.window && v.path == path
}

func requestViewerExit(h uintptr) {
	if mayExitViewer(h) {
		closePhotoViewer()
	}
}

func closePhotoViewer() {
	if catViewer.window != 0 {
		user.NewProc("DestroyWindow").Call(catViewer.window)
	}
}
func releaseCatalogViewer() {
	catViewer.deck.close()
	releaseViewerImage()
	catViewer.sequence = viewerSequence{}
	catViewer.window = 0
}
func releaseViewerImage() {
	if c := catViewer.comparison; c != nil {
		close(c.stop)
		catViewer.comparison = nil
		user.NewProc("KillTimer").Call(catViewer.window, viewerCompareTimer)
	}
	catViewer.faces = nil
	catViewer.face = 0
	catViewer.sequence.cancelNeighbors()
	if job := catViewer.loading; job != nil {
		user.NewProc("KillTimer").Call(catViewer.window, viewerLoadTimer)
		close(job.stop)
		catViewer.loading = nil
	}
	catViewer.cached = viewerRaster{}
	if catViewer.dragging || catViewer.rating.sliding {
		user.NewProc("ReleaseCapture").Call()
	}
	if catViewer.image != 0 {
		catDispose.Call(catViewer.image)
	}
	if catViewer.token != 0 {
		gdip.NewProc("GdiplusShutdown").Call(catViewer.token)
	}
	catViewer.token, catViewer.image = 0, 0
	catViewer.dragging = false
	catViewer.canvas = catViewport{}
	catViewer.rating = viewerRating{}
	catViewer.frame = viewerFrame{}
}

// Clip the source rectangle before scaling. At 32x zoom the backing bitmap
// is still the size of the monitor, never 32x its width or height.
func drawCatalogViewer(dc uintptr) error {
	v := catViewer.canvas
	if job := catViewer.loading; job != nil {
		job.paint(dc, v)
		return nil
	}
	if frame := catViewer.cached; frame.view == v && len(frame.pixels) > 0 {
		box(dc, rect{0, 0, v.w, v.h}, bg, bg, 0)
		_, to := v.clipped()
		flowBlit(dc, int32(to.x), int32(to.y), int32(to.w), int32(to.h), frame.pixels)
		return nil
	}
	var g uintptr
	rc, _, _ := gdip.NewProc("GdipCreateFromHDC").Call(dc, uintptr(unsafe.Pointer(&g)))
	if rc != 0 {
		return fmt.Errorf(tr("无法打开图片画布 (%d)"), rc)
	}
	defer catFreeCtx.Call(g)
	catClear.Call(g, 0xff000000|themeColor(bg))
	catInterpolate.Call(g, 3)
	from, to := v.clipped()
	rc, _, _ = gdip.NewProc("GdipDrawImageRectRectI").Call(g, catViewer.image,
		uintptr(to.x), uintptr(to.y), uintptr(to.w), uintptr(to.h), uintptr(from.x), uintptr(from.y), uintptr(from.w), uintptr(from.h), 2, 0, 0, 0)
	if rc != 0 {
		return fmt.Errorf(tr("图片绘制失败 (%d)"), rc)
	}
	return nil
}
func paintCatalogViewer(hwnd uintptr) {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if dc == 0 || catViewer.image == 0 && catViewer.loading == nil {
		return
	}
	w, h := uintptr(catViewer.canvas.w), uintptr(catViewer.canvas.h)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	if mem == 0 {
		return
	}
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, w, h)
	if bmp == 0 {
		return
	}
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	if c := catViewer.comparison; c != nil {
		c.paint(mem)
	} else {
		if err := drawCatalogViewer(mem); err != nil {
			box(mem, rect{0, 0, int32(w), int32(h)}, ink, ink, 0)
			label(mem, rect{0, 0, int32(w), int32(h)}, err.Error()+tr("，按 Esc 返回"), font, white, 1)
		}
		if catViewer.deck.info != nil {
			catViewer.deck.info.paint(mem)
		} else {
			catViewer.rating.paint(mem)
			catViewer.deck.paint(mem)
		}
	}
	gdi.NewProc("BitBlt").Call(dc, 0, 0, w, h, mem, 0, 0, 0x00cc0020)
}

func catalogViewerProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	v := &catViewer.canvas
	p := point{int32(int16(l)), int32(int16(l >> 16))}
	refresh := func() { user.NewProc("InvalidateRect").Call(hwnd, 0, 0) }
	if hwnd == catViewer.window && hwnd != 0 && (msg == wmPaint || msg == viewerCaptionReady || msg == wmTimer || msg == 0x100 || msg == 0x201) && (privateMode() || vaultLocked() || vaultHidden(catViewer.rating.path)) {
		closePhotoViewer()
		return 0
	}
	if hwnd == catViewer.window && msg == wmTimer && w == viewerLoadTimer {
		loading := catViewer.loading != nil
		pollPhotoViewer(hwnd)
		if loading && catViewer.loading == nil && catViewer.window == hwnd {
			catViewer.deck.loaded(hwnd)
		}
		return 0
	}
	if hwnd != 0 && hwnd == catViewer.window && catViewer.deck.event(hwnd, msg, w, l, p) {
		return 0
	}
	if hwnd == catViewer.window && focusViewerEvent(hwnd, msg, w, l, p) {
		return 0
	}
	if hwnd == catViewer.window && viewerToolEvent(hwnd, msg, w, l, p) {
		return 0
	}
	if hwnd == catViewer.window && catViewer.rating.event(hwnd, msg, w, p) {
		return 0
	}
	switch msg {
	case wmPaint:
		paintCatalogViewer(hwnd)
	case wmSize:
		if w != 1 && v.imageW > 0 {
			v.reset(int32(uint16(l)), int32(uint16(l>>16)))
			refresh()
		}
	case 0x14:
		return 1
	case 0x100:
		switch w {
		case 27, vkFullscreen:
			if w != vkFullscreen || l&(1<<30) == 0 {
				requestViewerExit(hwnd)
			}
		case 0x6a:
			catViewer.frame.notice = ""
			v.reset(v.w, v.h)
			refresh()
		}
	case 0x203:
		if catViewer.image != 0 {
			v.actualSize(p)
			catViewer.deck.zoomed()
			refresh()
		}
	case wmClose:
		requestViewerExit(hwnd)
	case 0x20a:
		catViewer.frame.notice = ""
		user.NewProc("ScreenToClient").Call(hwnd, uintptr(unsafe.Pointer(&p)))
		v.wheel(p, int16(w>>16))
		catViewer.deck.zoomed()
		refresh()
	case 0x201:
		catViewer.dragging = true
		catViewer.cursor = p
		user.NewProc("SetCapture").Call(hwnd)
	case 0x200:
		if catViewer.dragging {
			catViewer.frame.notice = ""
			v.x += float64(p.X - catViewer.cursor.X)
			v.y += float64(p.Y - catViewer.cursor.Y)
			catViewer.cursor = p
			v.keepVisible()
			refresh()
		}
	case 0x202:
		if catViewer.dragging {
			user.NewProc("ReleaseCapture").Call()
		}
		catViewer.dragging = false
	case 0x215:
		catViewer.dragging = false
	case wmDestroy:
		user.NewProc("KillTimer").Call(hwnd, ratingTimer)
		finishViewedPhoto("close")
		releaseCatalogViewer()
	default:
		val, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return val
	}
	return 0
}

func (v *catViewport) cover() float64 {
	sx, sy := float64(v.w)/float64(v.imageW), float64(v.h)/float64(v.imageH)
	return max(sx, sy) / min(sx, sy)
}
func (v *catViewport) setFrame(frame subjectFrame) {
	v.reset(v.w, v.h)
	if frame.to != (renderSize{int(v.w), int(v.h)}).box() || frame.from.w < 1 || frame.from.h < 1 {
		return
	}
	v.zoom = min(32., v.cover())
	w, h := v.size()
	v.x = float64(v.w)/2 - (float64(frame.from.x)+float64(frame.from.w)/2)*w/float64(v.imageW)
	v.y = float64(v.h)/2 - (float64(frame.from.y)+float64(frame.from.h)/2)*h/float64(v.imageH)
	v.keepVisible()
}
func viewerAutoFrame(path string) {
	v := &catViewer.canvas
	if f := catViewer.frame; f.length > 0 && renderer != nil {
		if saved := renderer.frames.lookup(path, f.screen.id); saved.Mode != "" {
			v.applyFraming(saved)
			return
		}
	}
	img := renderBitmap{catViewer.image, renderSize{int(v.imageW), int(v.imageH)}}
	size := renderSize{int(v.w), int(v.h)}
	v.setFrame(adaptiveFrame(path, img, size))
}
func viewerToggleFit() {
	catViewer.frame.notice = ""
	v := &catViewer.canvas
	if v.zoom > 1.0001 {
		v.reset(v.w, v.h)
		return
	}
	from, to := renderLayout(renderSize{int(v.imageW), int(v.imageH)}, renderSize{int(v.w), int(v.h)}, "fill")
	v.setFrame(subjectFrame{from, to})
}
