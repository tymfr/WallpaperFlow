package main

import (
	"image"
	"runtime"
	"time"
)

const viewerLoadTimer = 9704

// The UI owns the thumbnail and window. Only the decoder touches the native
// bitmap before the unbuffered hand-off. Closing a window abandons its own
// request, including when Windows reuses the same HWND for the next photo.
type viewerLoad struct {
	thumb   *image.RGBA
	stop    chan struct{}
	result  chan viewerResult
	initial catViewport
	failed  bool
}

type viewerRaster struct {
	view   catViewport
	pixels []byte
}

type viewerResult struct {
	token  uintptr
	image  renderBitmap
	raster viewerRaster
	err    error
}

var studioDecoder = make(chan struct{}, 1)

func (u *studioUI) openPreview(bounds rect) error {
	if u.pick < 0 || u.pick >= len(u.cards) {
		return nil
	}
	card := u.cards[u.pick]
	path := card.Item.Path
	if catViewer.window != 0 && !mayExitViewer(catViewer.window) {
		return nil
	}
	if privateMode() || vaultLocked() || vaultHidden(path) || !privacyLocalPath(path) {
		return errLocalOnly
	}
	if err := registerCatalogViewer(); err != nil {
		return err
	}
	closePhotoViewer()
	job := &viewerLoad{thumb: u.thumbs.get(studioThumb(card)), stop: make(chan struct{}), result: make(chan viewerResult)}
	catViewer.loading = job
	if err := createPhotoWindow(path, bounds, renderSize{max(1, card.Item.Width), max(1, card.Item.Height)}); err != nil {
		return err
	}
	job.initial = catViewer.canvas
	if timer, _, err := user.NewProc("SetTimer").Call(catViewer.window, viewerLoadTimer, 16, 0); timer == 0 {
		closePhotoViewer()
		return err
	}
	showPhotoViewer()
	var saved framingSetting
	if f := catViewer.frame; f.length > 0 && renderer != nil {
		saved = renderer.frames.lookup(path, f.screen.id)
	}
	go job.decode(path, saved)
	return nil
}

func (job *viewerLoad) decode(path string, saved framingSetting) {
	select {
	case studioDecoder <- struct{}{}:
		defer func() { <-studioDecoder }()
	case <-job.stop:
		return
	}
	select {
	case <-job.stop:
		return
	default:
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var result viewerResult
	defer func() {
		select {
		case job.result <- result:
		case <-job.stop:
			result.dispose()
		}
	}()
	if vaultHidden(path) || !privacyLocalPath(path) {
		result.err = errLocalOnly
		return
	}
	result.token, result.err = initGraphics()
	if result.err != nil {
		return
	}
	result.image, result.err = renderOpen(path, true)
	if result.err != nil {
		return
	}
	select {
	case <-job.stop:
		return
	default:
	}
	v := job.initial
	v.imageW, v.imageH = int32(result.image.size.w), int32(result.image.size.h)
	v.reset(v.w, v.h)
	if saved.Mode != "" {
		v.applyFraming(saved)
	} else {
		// A transient preview must not populate the wallpaper face cache
		// after the user has closed or locked the application.
		v.setFrame(adaptiveFrame("", result.image, renderSize{int(v.w), int(v.h)}))
	}
	select {
	case <-job.stop:
		return
	default:
	}
	result.raster.view = v
	from, to := v.clipped()
	// Keep one screen-sized raster for rating and hover repaints. The
	// original stays available for zoom, and very large screens use GDI+.
	if int64(to.w)*int64(to.h) <= 4096*2160 {
		result.raster.pixels, _ = renderSample(result.image, from, renderSize{to.w, to.h})
	}
}

func (r viewerResult) dispose() {
	r.image.close()
	if r.token != 0 {
		gdip.NewProc("GdiplusShutdown").Call(r.token)
	}
}

func pollPhotoViewer(h uintptr) {
	job := catViewer.loading
	if job == nil || job.failed || h != catViewer.window {
		return
	}
	select {
	case result := <-job.result:
		user.NewProc("KillTimer").Call(h, viewerLoadTimer)
		path := catViewer.rating.path
		if privateMode() || vaultLocked() || vaultHidden(path) || !privacyLocalPath(path) {
			result.dispose()
			closePhotoViewer()
			return
		}
		if result.err != nil {
			result.dispose()
			job.failed = true
			catViewer.frame = viewerFrame{}
		} else {
			v := result.raster.view
			if current := catViewer.canvas; current != job.initial {
				v.w, v.h = current.w, current.h
				v.applyFraming(current.framing())
			}
			catViewer.canvas, catViewer.cached = v, result.raster
			catViewer.token, catViewer.image = result.token, result.image.h
			catViewer.loading = nil
			aiViewed.path, aiViewed.start = path, time.Now()
		}
		user.NewProc("InvalidateRect").Call(h, 0, 0)
	default:
	}
}

func (job *viewerLoad) paint(dc uintptr, v catViewport) {
	box(dc, rect{0, 0, v.w, v.h}, 0x080d10, 0x080d10, 0)
	if im := job.thumb; im != nil {
		_, fit := renderLayout(renderSize{im.Rect.Dx(), im.Rect.Dy()}, renderSize{int(v.w), int(v.h)}, "fit")
		drawGalleryImage(dc, im, rect{int32(fit.x), int32(fit.y), int32(fit.x + fit.w), int32(fit.y + fit.h)})
	}
	msg := tr("正在载入原图…")
	if job.failed {
		msg = tr("原图无法打开，按 Esc 返回")
	}
	b := rect{20, 20, min(v.w-20, 340), 60}
	box(dc, b, studioNavy, studioNavy, 18)
	label(dc, b, msg, smallFont, studioTeal, 1)
}

func init() {
	english["正在载入原图…"] = "Loading original…"
	english["原图无法打开，按 Esc 返回"] = "Cannot open original. Press Esc to return."
}
