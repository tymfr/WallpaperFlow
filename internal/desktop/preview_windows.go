package desktop

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"unsafe"
)

const peekClass = "PhotoRotatorNextPhoto"

var peek struct {
	hwnd, token   uintptr
	registered    bool
	path, caption string
}

// The screensaver runs in another process. Use its GDI+ viewer in the
// settings process as well, without starting a separate shuffled playlist.
func loadPeek() error {
	if privateMode() {
		return os.ErrPermission
	}
	if peek.token == 0 {
		token, err := initGraphics()
		if err != nil {
			return err
		}
		peek.token = token
	}
	p := wall
	if p == nil {
		// Settings-only launch (/c): reserve the first photo without starting
		// the timer, applying a wallpaper or saving the edits.
		var err error
		p, err = newPlaylist(settings{Directories: append([]string(nil), folders...), Minutes: current.Minutes})
		if err != nil {
			return err
		}
	}
	paths, err := p.visit(false, true, screenCount(), loadPreviewGroup)
	if err != nil {
		return err
	}
	if wall == nil {
		wall, paused = p, true
		updateNavigation()
	}
	if services {
		renderPreload(displays.screens, paths, renderOptions())
		checkpoint()
	}
	peek.path = paths[0]
	peek.caption = tr("下一张壁纸  ·  ") + filepath.Base(paths[0])
	if len(paths) > 1 {
		peek.caption = fmt.Sprintf(tr("下一组壁纸  ·  %d 块屏幕，按屏幕位置从左到右排列"), len(paths))
	}
	if peek.hwnd != 0 {
		setText(peek.hwnd, peek.caption)
		user.NewProc("InvalidateRect").Call(peek.hwnd, 0, 0)
	}
	return nil
}

func closePeek() {
	if peek.hwnd != 0 {
		user.NewProc("DestroyWindow").Call(peek.hwnd)
		return
	}
	if peek.token != 0 {
		releaseImage()
		gdip.NewProc("GdiplusShutdown").Call(peek.token)
		peek.token = 0
	}
	peek.path = ""
}

func refreshPeek() {
	if peek.hwnd == 0 {
		return
	}
	if err := loadPeek(); err != nil {
		closePeek()
		status = tr("暂时无法预览下一张。") + err.Error()
	}
}

func preparePeek() error {
	if !peek.registered {
		if err := register(peekClass, peekProc, 0); err != nil {
			return err
		}
		peek.registered = true
	}
	if err := loadPeek(); err != nil {
		closePeek()
		return err
	}
	if peek.hwnd == 0 {
		target, _ := popupLocation()
		work := target.work
		width, height := work.Right-work.Left, work.Bottom-work.Top
		if width <= 0 || height <= 0 {
			width, height = 1024, 768
		}
		_, _, w, h := fit(min(960, width*4/5), min(720, height*4/5), int32(saver.width), int32(saver.height))
		w, h = max(w, 320), max(h, 200)
		hwnd, err := centered(peekClass, peek.caption, w, h, 0x00cf0000)
		if err != nil {
			closePeek()
			return err
		}
		peek.hwnd = hwnd
		setWindowIcons(hwnd)
	}
	return nil
}

func openPeek() error {
	if err := preparePeek(); err != nil {
		return err
	}
	displayForm(peek.hwnd)
	return nil
}

func peekProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case wmPaint:
		paintPhoto(hwnd)
	case wmSize:
		user.NewProc("InvalidateRect").Call(hwnd, 0, 0)
	case wmDestroy:
		peek.hwnd = 0
		closePeek()
	case 0x100:
		if w == 27 {
			closePeek()
		}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return v
	}
	return 0
}
func loadPreviewGroup(paths photoSet) error {
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			return err
		}
	}
	if len(paths) == 1 {
		return loadImage(paths[0])
	}
	columns := int(math.Ceil(math.Sqrt(float64(len(paths)))))
	if len(paths) == 3 {
		columns = 3
	}
	rows := (len(paths) + columns - 1) / columns
	const width, height = 560, 344
	var bitmap, canvas uintptr
	hr, _, _ := gdip.NewProc("GdipCreateBitmapFromScan0").Call(uintptr(columns*width), uintptr(rows*height), 0, 0x26200a, 0, uintptr(unsafe.Pointer(&bitmap)))
	if hr != 0 {
		return fmt.Errorf("无法创建多屏预览 (%d)", hr)
	}
	defer func() {
		if bitmap != 0 {
			gdip.NewProc("GdipDisposeImage").Call(bitmap)
		}
	}()
	hr, _, _ = gdip.NewProc("GdipGetImageGraphicsContext").Call(bitmap, uintptr(unsafe.Pointer(&canvas)))
	if hr != 0 {
		return fmt.Errorf("无法绘制多屏预览 (%d)", hr)
	}
	defer gdip.NewProc("GdipDeleteGraphics").Call(canvas)
	gdip.NewProc("GdipGraphicsClear").Call(canvas, 0xff102b34)
	gdip.NewProc("GdipSetInterpolationMode").Call(canvas, 7)
	for i, path := range paths {
		if err := loadImage(path); err != nil {
			return err
		}
		x, y, w, h := fit(width-8, height-8, int32(saver.width), int32(saver.height))
		hr, _, _ = gdip.NewProc("GdipDrawImageRectI").Call(canvas, saver.image, uintptr(i%columns*width+4+int(x)), uintptr(i/columns*height+4+int(y)), uintptr(w), uintptr(h))
		if hr != 0 {
			return fmt.Errorf("无法绘制第 %d 张图片", i+1)
		}
	}
	releaseImage()
	saver.image, saver.width, saver.height = bitmap, uint32(columns*width), uint32(rows*height)
	bitmap = 0
	return nil
}
