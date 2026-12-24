package desktop

import (
	"fmt"
	"os"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

const renderARGB = 0x26200a

type renderBitmap struct {
	h    uintptr
	size renderSize
}

func (b renderBitmap) close() {
	if b.h != 0 {
		gdip.NewProc("GdipDisposeImage").Call(b.h)
	}
}
func renderGDIError(action string, status uintptr) error {
	return fmt.Errorf("%s失败 (GDI+ %d)", action, status)
}

func renderCanvas(s renderSize) (renderBitmap, error) {
	var b renderBitmap
	if !s.valid() || s.w > 16384 || s.h > 16384 || int64(s.w)*int64(s.h) > 67108864 {
		return b, fmt.Errorf("无法渲染 %d × %d 画布", s.w, s.h)
	}
	hr, _, _ := gdip.NewProc("GdipCreateBitmapFromScan0").Call(uintptr(s.w), uintptr(s.h), 0, renderARGB, 0, uintptr(unsafe.Pointer(&b.h)))
	if hr != 0 {
		return b, renderGDIError("创建画布", hr)
	}
	b.size = s
	return b, nil
}

// JPEG EXIF orientation is not applied automatically by GDI+.
func (b renderBitmap) orientation() uint16 {
	const orientation = 0x112
	var n uint32
	hr, _, _ := gdip.NewProc("GdipGetPropertyItemSize").Call(b.h, orientation, uintptr(unsafe.Pointer(&n)))
	if hr != 0 || n == 0 || n > 4096 {
		return 1
	}
	type property struct {
		id, length uint32
		kind       uint16
		data       *uint16
	}
	if uintptr(n) < unsafe.Sizeof(property{}) {
		return 1
	}
	buf := make([]byte, n)
	hr, _, _ = gdip.NewProc("GdipGetPropertyItem").Call(b.h, orientation, uintptr(n), uintptr(unsafe.Pointer(&buf[0])))
	if hr != 0 {
		return 1
	}
	v := (*property)(unsafe.Pointer(&buf[0]))
	if v.data == nil || v.kind != 3 || v.length < 2 {
		return 1
	}
	result := *v.data
	runtime.KeepAlive(buf)
	return result
}

func renderOpen(path string, orient bool) (renderBitmap, error) {
	if assetFormat(path) || rawFile13(path) {
		return wicOpen(path, orient)
	}
	if localProtection.Load() && protectedThumbPath(path) {
		return readProtectedThumb(path)
	}
	var b renderBitmap
	hr, _, _ := gdip.NewProc("GdipLoadImageFromFile").Call(uintptr(unsafe.Pointer(wide(path))), uintptr(unsafe.Pointer(&b.h)))
	if hr != 0 {
		if _, err := os.Stat(path); err != nil {
			return b, err
		}
		return b, renderGDIError("解码图片", hr)
	}
	var w, h uint32
	gdip.NewProc("GdipGetImageWidth").Call(b.h, uintptr(unsafe.Pointer(&w)))
	gdip.NewProc("GdipGetImageHeight").Call(b.h, uintptr(unsafe.Pointer(&h)))
	if w == 0 || h == 0 || uint64(w)*uint64(h) > 160000000 {
		b.close()
		return renderBitmap{}, fmt.Errorf("图片尺寸无效或过大 (%d × %d)", w, h)
	}
	b.size = renderSize{int(w), int(h)}
	o := b.orientation()
	if o >= 5 && o <= 8 {
		b.size = renderSize{int(h), int(w)}
	}
	if orient && o >= 2 && o <= 8 {
		transforms := [9]uintptr{0, 0, 4, 2, 6, 5, 1, 7, 3}
		hr, _, _ = gdip.NewProc("GdipImageRotateFlip").Call(b.h, transforms[o])
		if hr != 0 {
			b.close()
			return renderBitmap{}, renderGDIError("旋转图片", hr)
		}
	}
	return b, nil
}

func (b renderBitmap) draw(src renderBitmap, from, to renderBox, brightness int, clear bool) error {
	var canvas, attr uintptr
	hr, _, _ := gdip.NewProc("GdipGetImageGraphicsContext").Call(b.h, uintptr(unsafe.Pointer(&canvas)))
	if hr != 0 {
		return renderGDIError("打开画布", hr)
	}
	defer gdip.NewProc("GdipDeleteGraphics").Call(canvas)
	if clear {
		gdip.NewProc("GdipGraphicsClear").Call(canvas, 0xff000000)
	}
	gdip.NewProc("GdipSetInterpolationMode").Call(canvas, 7)
	gdip.NewProc("GdipSetPixelOffsetMode").Call(canvas, 4)
	hr, _, _ = gdip.NewProc("GdipCreateImageAttributes").Call(uintptr(unsafe.Pointer(&attr)))
	if hr != 0 {
		return renderGDIError("初始化色彩", hr)
	}
	defer gdip.NewProc("GdipDisposeImageAttributes").Call(attr)
	// TileFlipXY avoids dark fringes along scaled edges.
	gdip.NewProc("GdipSetImageAttributesWrapMode").Call(attr, 3, 0, 0)
	if brightness > 0 && brightness < 100 {
		v := float32(brightness) / 100
		matrix := [25]float32{0: v, 6: v, 12: v, 18: 1, 24: 1}
		hr, _, _ = gdip.NewProc("GdipSetImageAttributesColorMatrix").Call(attr, 1, 1, uintptr(unsafe.Pointer(&matrix)), 0, 0)
		if hr != 0 {
			return renderGDIError("调整亮度", hr)
		}
	}
	hr, _, _ = gdip.NewProc("GdipDrawImageRectRectI").Call(canvas, src.h, uintptr(to.x), uintptr(to.y), uintptr(to.w), uintptr(to.h),
		uintptr(from.x), uintptr(from.y), uintptr(from.w), uintptr(from.h), 2, attr, 0, 0)
	if hr != 0 {
		return renderGDIError("缩放图片", hr)
	}
	return nil
}

// Exchange packed BGRA pixels with a managed bitmap. Never keep Scan0
// after UnlockBits, nor assume a fixed stride for foreign allocations.
func (b renderBitmap) pixels(data []byte) ([]byte, error) {
	var lock struct {
		width, height uint32
		stride        int32
		pixelFormat   uint32
		scan          unsafe.Pointer
		reserved      uintptr
	}
	r := [4]int32{0, 0, int32(b.size.w), int32(b.size.h)}
	write := data != nil
	var mode uintptr = 1
	if write {
		mode = 2
	}
	hr, _, _ := gdip.NewProc("GdipBitmapLockBits").Call(b.h, uintptr(unsafe.Pointer(&r)), mode, renderARGB, uintptr(unsafe.Pointer(&lock)))
	if hr != 0 {
		return nil, renderGDIError("访问像素", hr)
	}
	stride := b.size.w * 4
	if !write {
		data = make([]byte, stride*b.size.h)
	}
	if len(data) != stride*b.size.h {
		gdip.NewProc("GdipBitmapUnlockBits").Call(b.h, uintptr(unsafe.Pointer(&lock)))
		return nil, fmt.Errorf("像素数据尺寸不匹配")
	}
	for y := 0; y < b.size.h; y++ {
		row := unsafe.Slice((*byte)(unsafe.Add(lock.scan, y*int(lock.stride))), stride)
		if write {
			copy(row, data[y*stride:])
		} else {
			copy(data[y*stride:], row)
		}
	}
	hr, _, _ = gdip.NewProc("GdipBitmapUnlockBits").Call(b.h, uintptr(unsafe.Pointer(&lock)))
	if hr != 0 {
		return nil, renderGDIError("释放像素", hr)
	}
	return data, nil
}

func renderSample(src renderBitmap, from renderBox, size renderSize) ([]byte, error) {
	b, err := renderCanvas(size)
	if err != nil {
		return nil, err
	}
	defer b.close()
	if err = b.draw(src, from, b.size.box(), 100, true); err != nil {
		return nil, err
	}
	return b.pixels(nil)
}

func (b renderBitmap) saveJPEG(path string, quality uint32) error {
	encoder, err := windows.GUIDFromString("{557CF401-1A04-11D3-9A73-0000F81EF32E}")
	if err != nil {
		return err
	}
	param, err := windows.GUIDFromString("{1D5BE4B5-FA4A-452D-9CDD-5DB35105E7EB}")
	if err != nil {
		return err
	}
	type encoderParameter struct {
		id          windows.GUID
		count, kind uint32
		value       *uint32
	}
	settings := struct {
		count uint32
		param encoderParameter
	}{1, encoderParameter{param, 1, 4, &quality}}
	hr, _, _ := gdip.NewProc("GdipSaveImageToFile").Call(b.h, uintptr(unsafe.Pointer(wide(path))), uintptr(unsafe.Pointer(&encoder)), uintptr(unsafe.Pointer(&settings)))
	if hr != 0 {
		return renderGDIError("保存壁纸", hr)
	}
	return nil
}

func renderCompose(path string, size renderSize, opt RenderOptions, custom framingSetting, work ...subjectBox) (renderBitmap, error) {
	src, err := renderOpen(path, true)
	if err != nil {
		return renderBitmap{}, err
	}
	defer src.close()
	if !size.valid() {
		size = src.size
	}
	dst, err := renderCanvas(size)
	if err != nil {
		return renderBitmap{}, err
	}
	if (opt.Mode == "subject" || opt.Mode == "smart") && src.size.h >= src.size.w {
		opt.Mode = "portrait-blur"
	}
	from, to := renderLayout(src.size, size, opt.Mode)
	if custom.Mode != "" {
		from, to = custom.layout(src.size, size)
		opt.Mode = "blur"
	}
	if opt.Mode == "subject" {
		frame := adaptiveFrame(path, src, size, work...)
		from, to = frame.from, frame.to
	}
	if opt.Mode == "smart" && from != src.size.box() {
		sample := renderSize{96, 96}
		pixels, e := renderSample(src, src.size.box(), sample)
		if e != nil {
			dst.close()
			return renderBitmap{}, e
		}
		from = renderSmartCrop(src.size, from, pixels, sample)
	}
	hasBG := (opt.Mode == "blur" || opt.Mode == "portrait-blur" || opt.Mode == "subject") && to != size.box()
	if hasBG {
		err = renderBackdrop(dst, src, opt.Brightness)
		if err != nil {
			dst.close()
			return renderBitmap{}, err
		}
	}
	if err = dst.draw(src, from, to, opt.Brightness, !hasBG); err != nil {
		dst.close()
		return renderBitmap{}, err
	}
	return dst, nil
}

// Cover landscape screens when all detected heads fit. Portrait sources
// keep the full foreground even when detection is unavailable.
func adaptiveFrame(path string, img renderBitmap, size renderSize, work ...subjectBox) subjectFrame {
	if img.size.h >= img.size.w {
		from, to := renderLayout(img.size, size, "portrait-blur")
		return subjectFrame{from, to}
	}
	from, to := renderLayout(img.size, size, "fill")
	if from == img.size.box() {
		return subjectFrame{from, to}
	}
	return frameWithWork(img.size, size, analyzeSubject(path, img), subjectScreens(rect{}, nil), work)
}

func displayPixels(img renderBitmap, size renderSize, mode string, subjectPath ...string) ([]byte, error) {
	from, to := renderLayout(img.size, size, mode)
	if mode == "portrait-blur" && img.size.w > img.size.h {
		if len(subjectPath) > 0 {
			frame := adaptiveFrame(subjectPath[0], img, size)
			from, to = frame.from, frame.to
		} else {
			from, to = renderLayout(img.size, size, "fill")
		}
	}
	if to == size.box() {
		return renderSample(img, from, size)
	}
	dst, e := renderCanvas(size)
	if e != nil {
		return nil, e
	}
	defer dst.close()
	blur := mode == "portrait-blur"
	if blur {
		if e = renderBackdrop(dst, img, 100); e != nil {
			return nil, e
		}
	}
	if e = dst.draw(img, from, to, 100, !blur); e != nil {
		return nil, e
	}
	return dst.pixels(nil)
}

func renderBackdrop(dst, src renderBitmap, brightness int) error {
	return renderBackdropRegion(dst, src, brightness, dst.size.box())
}
func renderBackdropRegion(dst, src renderBitmap, brightness int, viewport renderBox) error {
	entire := renderSize{viewport.w, viewport.h}
	small := entire.fit(96)
	bg, err := renderCanvas(small)
	if err != nil {
		return err
	}
	defer bg.close()
	from, _ := renderLayout(src.size, entire, "fill")
	if err = bg.draw(src, from, small.box(), 100, true); err != nil {
		return err
	}
	pixels, err := bg.pixels(nil)
	if err != nil {
		return err
	}
	renderSoften(pixels, small)
	if _, err = bg.pixels(pixels); err != nil {
		return err
	}
	if brightness <= 0 {
		brightness = 100
	}
	return dst.draw(bg, small.box(), viewport, max(1, brightness*64/100), true)
}
