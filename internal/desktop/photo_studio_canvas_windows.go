package desktop

import (
	"fmt"
	"math"
	"runtime"
	"slices"

	"photo-rotator/internal/photolab"
)

type studyImage struct {
	size, source renderSize
	px           []byte
	desktop      renderBox
}
type studyCrop struct {
	mode         int
	zoom, dx, dy float64
}

func startStudyPreview(path string) <-chan *studyImage {
	return studyPreviewSized(path, renderSize{566, 336})
}

func studyPreviewSized(path string, bounds renderSize) <-chan *studyImage {
	if !studyAllowed(path) {
		return nil
	}
	select {
	case flowDecoders <- struct{}{}:
	default:
		return nil
	}
	dst := renderSize{1920, 1080}
	var frame framingSetting
	if i := flowSlot(); i >= 0 && i < len(displays.screens) {
		mon := displays.screens[i]
		dst = renderSize{int(mon.bounds.Right - mon.bounds.Left), int(mon.bounds.Bottom - mon.bounds.Top)}
		if renderer != nil {
			frame = renderer.frames.lookup(path, mon.id)
		}
	}
	mode := renderOptions().Mode
	ch := make(chan *studyImage, 1)
	go func() {
		defer func() { <-flowDecoders }()
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		out := &studyImage{}
		defer func() { ch <- out }()
		token, err := initGraphics()
		if err != nil {
			return
		}
		defer gdip.NewProc("GdiplusShutdown").Call(token)
		if vaultHidden(path) || !privacyLocalPath(path) {
			return
		}
		im, err := renderOpen(path, true)
		if err != nil {
			return
		}
		defer im.close()
		out.source = im.size
		_, b := renderLayout(im.size, bounds, "fit")
		out.size = renderSize{b.w, b.h}
		out.px, err = renderSample(im, im.size.box(), out.size)
		if err != nil || !dst.valid() {
			return
		}
		if (mode == "subject" || mode == "smart") && im.size.h >= im.size.w {
			mode = "portrait-blur"
		}
		from, _ := renderLayout(im.size, dst, mode)
		if frame.Mode != "" {
			from, _ = frame.layout(im.size, dst)
		} else if mode == "smart" {
			sz := renderSize{96, 96}
			if sample, err := renderSample(im, im.size.box(), sz); err == nil {
				from = renderSmartCrop(im.size, from, sample, sz)
			}
		} else if mode == "subject" {
			from = adaptiveFrame(path, im, dst).from
		}
		out.desktop = renderBox{from.x * b.w / im.size.w, from.y * b.h / im.size.h, max(1, from.w*b.w/im.size.w), max(1, from.h*b.h/im.size.h)}
	}()
	return ch
}
func (c studyCrop) area(img *studyImage, v photolab.Vision) renderBox {
	s := img.size
	base := s.box()
	x, y := .5, .5
	if v.Confidence > 0 {
		x, y = v.X, v.Y
	}
	switch c.mode {
	case 1, 2:
		base.w, base.h = s.w*3/4, s.h*3/4
	case 3:
		base, _ = renderLayout(s, renderSize{239, 100}, "fill")
	case 4:
		base, _ = renderLayout(s, renderSize{4, 5}, "fill")
	case 5:
		if img.desktop.w > 0 {
			base = img.desktop
		}
	}
	zoom := min(4., max(1., c.zoom))
	w, h := min(s.w, max(1, int(float64(base.w)/zoom))), min(s.h, max(1, int(float64(base.h)/zoom)))
	cx, cy := float64(base.x)+float64(base.w)/2, float64(base.y)+float64(base.h)/2
	if c.mode == 1 || c.mode == 2 {
		cx, cy = x*float64(s.w), y*float64(s.h)
		if c.mode == 1 {
			cx += math.Copysign(float64(w)/6, .5-x)
			cy += math.Copysign(float64(h)/6, .5-y)
		}
	}
	left, top := int(math.Round(cx+c.dx-float64(w)/2)), int(math.Round(cy+c.dy-float64(h)/2))
	return renderBox{min(s.w-w, max(0, left)), min(s.h-h, max(0, top)), w, h}
}
func studyCropHint(a renderBox, s renderSize, v photolab.Vision) string {
	share := float64(a.w*a.h) * 100 / float64(s.w*s.h)
	text := fmt.Sprintf("保留 %.0f%% 画面。", share)
	if a == s.box() {
		return text + "选择比例，或按－缩小取景框，再拖动框比较留白。"
	}
	if v.Confidence <= 0 {
		return text + "重心分散，请观察边缘有无被切断的细节。"
	}
	x := (v.X*float64(s.w) - float64(a.x)) / float64(a.w)
	y := (v.Y*float64(s.h) - float64(a.y)) / float64(a.h)
	switch {
	case x < 0 || x > 1 || y < 0 || y > 1:
		return text + "原图重心已在框外，可向主体方向拖动。"
	case min(x, 1-x, y, 1-y) < .12:
		return text + "重心靠近边缘，留意头顶或视线方向的空间。"
	case math.Hypot(x-.5, y-.5) < .10:
		return text + "重心居中，画面更稳。试着横移取景框，观察两侧留白。"
	default:
		return text + fmt.Sprintf("框内重心距左 %.0f%%、距顶 %.0f%%。尝试让引导线指向该处。", 100*x, 100*y)
	}
}
func (u *studyUI) mouse(msg uint32, p point) bool {
	if msg == 0x202 || msg == 0x215 {
		if u.dragging {
			u.dragging = false
			if msg == 0x202 {
				user.NewProc("ReleaseCapture").Call()
			}
			return true
		}
		return false
	}
	if u.tab == idPhotoProfile && msg == 0x201 && p.X >= 35 && p.X < 587 && p.Y >= 207 && p.Y < 465 {
		row := int((p.Y - 207) / 43)
		if row < len(u.rows) {
			u.exampleIndex = row
			u.selectExamples()
			u.refresh()
		}
		return true
	}
	if u.tab != idPhotoGrid || !u.shot.valid() || u.shot.preview == nil {
		return false
	}
	if msg == 0x201 && u.frame.contains(p) {
		u.dragging = true
		u.anchor = p
		user.NewProc("SetCapture").Call(u.h)
		return true
	}
	if msg == 0x200 && u.dragging {
		img, v := u.shot.preview, u.shot.rec.Vision
		a := u.crop.area(img, v)
		u.crop.dx += float64(p.X - u.anchor.X)
		u.crop.dy += float64(p.Y - u.anchor.Y)
		b := u.crop.area(img, v)
		u.crop.dx += float64(b.x-a.x) - float64(p.X-u.anchor.X)
		u.crop.dy += float64(b.y-a.y) - float64(p.Y-u.anchor.Y)
		u.anchor = p
		u.refresh()
		return true
	}
	return false
}

func studyOutline(dc uintptr, r rect, c uintptr) {
	for _, edge := range []rect{{r.Left, r.Top, r.Right, r.Top + 1}, {r.Left, r.Bottom - 1, r.Right, r.Bottom}, {r.Left, r.Top, r.Left + 1, r.Bottom}, {r.Right - 1, r.Top, r.Right, r.Bottom}} {
		box(dc, edge, c, c, 0)
	}
}
func (u *studyUI) showShot(dc uintptr, s *studyShot, b rect, grid bool) {
	box(dc, b, studyWell, studyLine, 15)
	im := s.preview
	if im == nil || len(im.px) == 0 || s.rec.Error != "" {
		text := "正在读取原图…"
		if s.path == "" {
			text = "选择一张本地照片"
		} else if s.rec.Error != "" {
			text = s.rec.Error
		} else if im != nil {
			text = "无法读取预览"
		}
		label(dc, b, text, font, studyDim, 1|0x8000)
		return
	}
	if !grid {
		flowRound(dc, b, 14, func() { drawViewerFit(dc, b, im.size, im.px) })
		return
	}
	v := s.rec.Vision
	a := u.crop.area(im, v)
	px := slices.Clone(im.px)
	w, h := im.size.w, im.size.h
	originX := b.Left + (b.Right-b.Left-int32(w))/2
	originY := b.Top + (b.Bottom-b.Top-int32(h))/2
	opacity := float64(u.opacity) / 100
	flags := u.layers
	const guides = photolab.LayerThirds | photolab.LayerGolden
	if a == im.size.box() {
		photolab.Overlay(px, w, h, v, flags, opacity)
	} else {
		photolab.Overlay(px, w, h, v, flags&^guides, opacity)
		for y := range h {
			for x := range w {
				if x < a.x || x >= a.x+a.w || y < a.y || y >= a.y+a.h {
					j := (y*w + x) * 4
					for k := range 3 {
						px[j+k] /= 4
					}
				}
			}
		}
		if flags&guides != 0 {
			crop := make([]byte, a.w*a.h*4)
			for y := range a.h {
				j := ((a.y+y)*w + a.x) * 4
				copy(crop[y*a.w*4:], px[j:j+a.w*4])
			}
			photolab.Overlay(crop, a.w, a.h, v, flags&guides, opacity)
			for y := range a.h {
				j := ((a.y+y)*w + a.x) * 4
				copy(px[j:j+a.w*4], crop[y*a.w*4:])
			}
		}
	}
	flowBlit(dc, originX, originY, int32(w), int32(h), px)
	u.frame = rect{originX + int32(a.x), originY + int32(a.y), originX + int32(a.x+a.w), originY + int32(a.y+a.h)}
	if a != im.size.box() {
		studyOutline(dc, u.frame, studyMint)
	}
}
