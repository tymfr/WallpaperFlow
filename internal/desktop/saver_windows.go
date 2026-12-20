package desktop

import (
	"fmt"
	"slices"
	"syscall"
	"unsafe"
)

const saverClass = "PhotoRotatorSaver"

type startupInput struct {
	Version                      uint32
	Debug                        uintptr
	NoBackgroundThread, NoCodecs int32
}

type paintStruct struct {
	DC                 uintptr
	Erase              int32
	Paint              rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}

var saver struct {
	preview       bool
	windows       []uintptr
	photos        *playlist
	image         uintptr
	width, height uint32
	cursor        point
}

func initGraphics() (uintptr, error) {
	in := startupInput{Version: 1}
	var token uintptr
	status, _, _ := gdip.NewProc("GdiplusStartup").Call(uintptr(unsafe.Pointer(&token)), uintptr(unsafe.Pointer(&in)), 0)
	if status != 0 {
		return 0, fmt.Errorf("GDI+ 初始化失败 (%d)", status)
	}
	return token, nil
}

func releaseImage() {
	if saver.image != 0 {
		gdip.NewProc("GdipDisposeImage").Call(saver.image)
		saver.image = 0
	}
}

func loadImage(path string) error {
	if assetFormat(path) {
		b, err := renderOpen(path, true)
		if err != nil {
			return err
		}
		releaseImage()
		saver.image, saver.width, saver.height = b.h, uint32(b.size.w), uint32(b.size.h)
		return nil
	}
	var img uintptr
	status, _, _ := gdip.NewProc("GdipLoadImageFromFile").Call(uintptr(unsafe.Pointer(wide(path))), uintptr(unsafe.Pointer(&img)))
	if status != 0 {
		return fmt.Errorf("无法加载图片 (%d)", status)
	}
	var width, height uint32
	gdip.NewProc("GdipGetImageWidth").Call(img, uintptr(unsafe.Pointer(&width)))
	gdip.NewProc("GdipGetImageHeight").Call(img, uintptr(unsafe.Pointer(&height)))
	if width == 0 || height == 0 {
		gdip.NewProc("GdipDisposeImage").Call(img)
		return fmt.Errorf("图片尺寸无效")
	}
	releaseImage()
	saver.image, saver.width, saver.height = img, width, height
	return nil
}

// Preserve the entire photo, including portrait images on a landscape monitor.
func fit(w, h, iw, ih int32) (x, y, dw, dh int32) {
	if w <= 0 || h <= 0 || iw <= 0 || ih <= 0 {
		return
	}
	scale := min(float64(w)/float64(iw), float64(h)/float64(ih))
	dw = max(1, int32(float64(iw)*scale+0.5))
	dh = max(1, int32(float64(ih)*scale+0.5))
	return (w - dw) / 2, (h - dh) / 2, dw, dh
}

func drawPhoto(dc uintptr, w, h int32) error {
	var graphics uintptr
	status, _, _ := gdip.NewProc("GdipCreateFromHDC").Call(dc, uintptr(unsafe.Pointer(&graphics)))
	if status != 0 {
		return fmt.Errorf("创建画布失败 (%d)", status)
	}
	defer gdip.NewProc("GdipDeleteGraphics").Call(graphics)
	gdip.NewProc("GdipGraphicsClear").Call(graphics, 0xff000000)
	x, y, dw, dh := fit(w, h, int32(saver.width), int32(saver.height))
	gdip.NewProc("GdipSetInterpolationMode").Call(graphics, 7)
	status, _, _ = gdip.NewProc("GdipDrawImageRectI").Call(graphics, saver.image, uintptr(x), uintptr(y), uintptr(dw), uintptr(dh))
	if status != 0 {
		return fmt.Errorf("绘制失败 (%d)", status)
	}
	return nil
}

func paintPhoto(hwnd uintptr) {
	var ps paintStruct
	dc, _, _ := user.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer user.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var r rect
	user.NewProc("GetClientRect").Call(hwnd, uintptr(unsafe.Pointer(&r)))
	if dc == 0 || r.Right < 1 || r.Bottom < 1 {
		return
	}
	// Render off screen first to avoid flashing between photos.
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, uintptr(r.Right), uintptr(r.Bottom))
	defer gdi.NewProc("DeleteObject").Call(bmp)
	if mem == 0 || bmp == 0 {
		drawPhoto(dc, r.Right, r.Bottom)
		return
	}
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	if drawPhoto(mem, r.Right, r.Bottom) == nil {
		gdi.NewProc("BitBlt").Call(dc, 0, 0, uintptr(r.Right), uintptr(r.Bottom), mem, 0, 0, 0x00cc0020)
	}
}

func addMonitor(_ uintptr, _ uintptr, bounds *rect, _ uintptr) uintptr {
	r := *bounds
	hwnd, err := createWindow(0x88, saverClass, "", wsPopup, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, 0, 0)
	if err != nil {
		return 0
	}
	saver.windows = append(saver.windows, hwnd)
	return 1
}

func runSaver(s settings, parent uintptr) {
	if err := readJSON("preferences.json", &prefs); err != nil {
		return
	}
	base, _ := dataDir()
	if automationInit(base) != nil {
		return
	}
	n, _, _ := user.NewProc("GetSystemMetrics").Call(80)
	displays.desktop = readDesktop()
	plan = automationPoll(int(n))
	rules := autoEngine.rules
	if saverProtected() || (rules.SafeProject || rules.Smart.Project) && projectingDisplay() || rules.Smart.Sharing && sceneSharing() {
		plan.Safe = true
	}
	var p *playlist
	if privateMode() {
		p = &playlist{queue: []string{safePath()}}
	} else {
		if len(plan.Dirs) > 0 {
			s.Directories = plan.Dirs
		}
		if plan.Minutes > 0 {
			s.Minutes = plan.Minutes
		}
		var err error
		p, err = saverPlaylist(s)
		if err != nil || saverProtected() {
			plan.Safe = true
			p = &playlist{queue: []string{safePath()}}
		}
	}
	saver.preview = parent != 0
	saver.photos = p
	if !saver.preview {
		user.NewProc("SetProcessDPIAware").Call()
		if rules.Art.Saver && !privateMode() && vaultGalleryAllowed() {
			loadAppearance()
			initStyle()
			defer freeStyle()
			shots := newArtBuilder(s.Directories).saverProgram(base, p.queue).selectTheme(rules.Art.Theme)
			if len(shots) > 0 && !saverProtected() && artLaunch(shots, rules.Art, artSaverBoxes(), false, true, true) == nil {
				defer artStop()
				loop()
				return
			}
			// An empty themed or private selection must never widen to all photos.
			plan.Safe = true
			p = &playlist{queue: []string{safePath()}}
			saver.photos = p
		}
	}
	token, err := initGraphics()
	if err != nil {
		return
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	defer releaseImage()
	load := saverLoad
	if privateMode() {
		load = loadImage
	}
	if p.next(load) != nil || register(saverClass, saverProc, 0) != nil {
		return
	}
	if saver.preview {
		var r rect
		user.NewProc("GetClientRect").Call(parent, uintptr(unsafe.Pointer(&r)))
		wnd, err := createWindow(0, saverClass, "", wsChild, 0, 0, r.Right, r.Bottom, parent, 0)
		if err != nil {
			return
		}
		saver.windows = []uintptr{wnd}
	} else {
		ok, _, _ := user.NewProc("EnumDisplayMonitors").Call(0, 0, syscall.NewCallback(addMonitor), 0)
		if ok == 0 || len(saver.windows) == 0 {
			return
		}
		user.NewProc("ShowCursor").Call(0)
		defer user.NewProc("ShowCursor").Call(1)
		user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&saver.cursor)))
	}
	first := saver.windows[0]
	if setTimer(first, s.Minutes) != nil {
		return
	}
	if !privateMode() {
		user.NewProc("SetTimer").Call(first, artTimer, 1000, 0)
	}
	for _, wnd := range saver.windows {
		user.NewProc("ShowWindow").Call(wnd, 4)
	}
	if !saver.preview {
		user.NewProc("SetForegroundWindow").Call(first)
		user.NewProc("SetFocus").Call(first)
	}
	loop()
}

func saverProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case wmTimer:
		if w == artTimer {
			if saverProtected() {
				user.NewProc("PostQuitMessage").Call(0)
			}
			return 0
		}
		if !saverProtected() && saver.photos.next(saverLoad) == nil {
			for _, window := range saver.windows {
				user.NewProc("InvalidateRect").Call(window, 0, 0)
			}
		}
	case wmPaint:
		paintPhoto(hwnd)
	case wmSize:
		user.NewProc("InvalidateRect").Call(hwnd, 0, 0)
	case wmDestroy:
		user.NewProc("PostQuitMessage").Call(0)
	case 0x200: // WM_MOUSEMOVE
		if !saver.preview {
			var pos point
			user.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&pos)))
			dx, dy := pos.X-saver.cursor.X, pos.Y-saver.cursor.Y
			if dx*dx+dy*dy > 16 {
				user.NewProc("PostQuitMessage").Call(0)
			}
		}
	case 0x100, 0x104, 0x201, 0x204, 0x207, 0x20a, 0x20b: // keyboard, mouse buttons and wheel
		if !saver.preview {
			user.NewProc("PostQuitMessage").Call(0)
		}
	case 0x1c: // WM_ACTIVATEAPP
		if !saver.preview && w == 0 {
			user.NewProc("PostQuitMessage").Call(0)
		}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(hwnd, uintptr(msg), w, l)
		return v
	}
	return 0
}

func saverLoad(path string) error {
	if !allowed(path) || !privacyLocalPath(path) {
		return errLocalOnly
	}
	return loadImage(path)
}

func saverPlaylist(s settings) (*playlist, error) {
	s.Directories = slices.DeleteFunc(slices.Clone(s.Directories), func(dir string) bool { return !privacyLocalPath(dir) || vaultHidden(dir) })
	p, err := newPlaylist(s)
	if err != nil {
		return nil, err
	}
	// scanPhotos already rejected network paths, reparse points and vault
	// entries. Recheck at decode time instead of walking every ancestor twice.
	if len(p.queue) == 0 {
		return nil, errLocalOnly
	}
	// Subsequent rounds cannot admit an unchecked file from a changing folder.
	p.seed = slices.Clone(p.queue)
	return p, nil
}
