package desktop

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

var (
	user                 = syscall.NewLazyDLL("user32.dll")
	gdi                  = syscall.NewLazyDLL("gdi32.dll")
	kernel               = syscall.NewLazyDLL("kernel32.dll")
	shell                = syscall.NewLazyDLL("shell32.dll")
	gdip                 = syscall.NewLazyDLL("gdiplus.dll")
	instance, mainWindow uintptr
)

const (
	title     = "拾景 · WallpaperFlow"
	wmDestroy = 2
	wmSize    = 5
	wmPaint   = 15
	wmClose   = 16
	wmCommand = 0x111
	wmTimer   = 0x113
	wsChild   = 0x40000000
	wsVisible = 0x10000000
	wsPopup   = 0x80000000
)

type point struct{ X, Y int32 }
type rect struct{ Left, Top, Right, Bottom int32 }
type message struct {
	Window         uintptr
	ID             uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             point
	Private        uint32
}
type windowClass struct {
	Style                                    uint32
	Proc                                     uintptr
	ClassExtra, WindowExtra                  int32
	Instance, Icon, Cursor, Background, Menu uintptr
	Name                                     *uint16
}

func wide(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		panic(err)
	}
	return p
}

func alert(s string) {
	msg, caption := wide(fixedMessage(s)), wide(title)
	user.NewProc("MessageBoxW").Call(mainWindow, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(caption)), 0x30)
	runtime.KeepAlive(msg)
	runtime.KeepAlive(caption)
}

func register(name string, proc func(uintptr, uint32, uintptr, uintptr) uintptr, background uintptr) error {
	if background != 0 && background == whiteBrush {
		proc = themedProc(proc)
	}
	n := wide(name)
	cursor, _, _ := user.NewProc("LoadCursorW").Call(0, 32512)
	icon := appIcon(32)
	w := windowClass{Proc: syscall.NewCallback(proc), Instance: instance, Name: n, Cursor: cursor, Icon: icon, Background: background}
	if name == endpointClass || name == panelClass || name == studioClass || name == spotClass || name == peopleClass {
		w.Style |= 0x8 // CS_DBLCLKS on both photo surfaces.
	}
	ok, _, err := user.NewProc("RegisterClassW").Call(uintptr(unsafe.Pointer(&w)))
	runtime.KeepAlive(n)
	runtime.KeepAlive(&w)
	if ok == 0 {
		return err
	}
	return nil
}

func createWindow(ex uintptr, class, caption string, style uintptr, x, y, w, h int32, parent, id uintptr) (uintptr, error) {
	if style&wsChild == 0 || class == "BUTTON" || class == "STATIC" {
		caption = translatedCaption(caption)
	}
	c, t := wide(class), wide(caption)
	wnd, _, err := user.NewProc("CreateWindowExW").Call(ex, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)), style, uintptr(x), uintptr(y), uintptr(w), uintptr(h), parent, id, instance, 0)
	runtime.KeepAlive(c)
	runtime.KeepAlive(t)
	if wnd == 0 {
		return 0, err
	}
	if style&wsChild != 0 {
		if kind := nativeButtonKind(class, style); kind != 0 && !systemContrastButtons() {
			settingsComctl.NewProc("SetWindowSubclass").Call(wnd, nativeButtonProc, 1, kind)
		}
	}
	if class == "STATIC" && style&wsChild != 0 && style&0x1f <= 2 && style&0x80 != 0 && style&0x08000000 == 0 {
		settingsComctl.NewProc("SetWindowSubclass").Call(wnd, uiStaticProc, 1, style)
	}
	if style&wsChild == 0 && style&0xc00000 != 0 {
		themeFrame(wnd)
	}
	return wnd, nil
}

func loop() {
	var msg message
	for {
		ok, _, _ := user.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ok) <= 0 {
			return
		}
		if mainWindow != 0 {
			if workKey(msg) || folderBrowserKey(msg) || peopleKeyMessage(msg) || galleryKey95(msg) || fullscreenMessage(msg) || cullingMessage(msg) || quickSearchMessage(msg) {
				continue
			}
			dialog := mainWindow
			if quick != nil && belongs(quick.h, msg.Window) {
				dialog = quick.h
			} else if dlg := vaultWindow(); dlg != 0 && belongs(dlg, msg.Window) {
				dialog = dlg
			} else if dlg := deskDialog(msg.Window); dlg != 0 {
				dialog = dlg
			} else if dlg := automationWindow(); dlg != 0 && belongs(dlg, msg.Window) {
				dialog = dlg
			} else if curateUI.window != 0 && belongs(curateUI.window, msg.Window) {
				dialog = curateUI.window
			} else if opts.window != 0 && belongs(opts.window, msg.Window) {
				dialog = opts.window
			} else if gallery.window != 0 && belongs(gallery.window, msg.Window) {
				dialog = gallery.window
			} else if advanced.window != 0 && (!embeddedSettings(advanced.window) || belongs(advanced.window, msg.Window)) {
				dialog = advanced.window
			}
			tab := pane.child != 0 && msg.ID == 0x100 && msg.WParam == 9 && belongs(mainWindow, msg.Window)
			if tab {
				dialog = mainWindow
			}
			handled, _, _ := user.NewProc("IsDialogMessageW").Call(dialog, uintptr(unsafe.Pointer(&msg)))
			if handled != 0 {
				if workVisible() && msg.ID == 0x100 && msg.WParam == 9 {
					f, _, _ := user.NewProc("GetFocus").Call()
					photoUI.reveal(f)
				}
				if tab {
					focus, _, _ := user.NewProc("GetFocus").Call()
					revealSettingsControl(focus)
				}
				continue
			}
		}
		user.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func setTimer(hwnd uintptr, minutes int) error {
	ok, _, err := user.NewProc("SetTimer").Call(hwnd, 1, uintptr(minutes*60000), 0)
	if ok == 0 {
		return err
	}
	return nil
}

func parseMode(args []string) (string, uintptr) {
	if len(args) == 0 {
		return "launch", 0
	}
	mode, value, _ := strings.Cut(strings.ToLower(args[0]), ":")
	if len(args) > 1 {
		value = args[1]
	}
	switch strings.TrimLeft(mode, "-/") {
	case "startup":
		return "startup", 0
	case "s":
		return "screen", 0
	case "p":
		handle, _ := strconv.ParseUint(value, 0, 64)
		return "preview", uintptr(handle)
	case "c":
		return "settings", 0
	default:
		return "invalid", 0
	}
}

// Run owns the Windows message loop on the calling OS thread.
func Run() {
	runtime.LockOSThread()
	localProtection.Store(true)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	if len(os.Args) == 3 && os.Args[1] == "--previous" {
		if e := runPrevious(os.Args[2]); e != nil {
			alert(e.Error())
		}
		return
	}
	mode, parent := parseMode(os.Args[1:])
	if handled, e := shellWallpaperArgs(os.Args[1:]); handled {
		if e != nil {
			alert(e.Error())
			return
		}
		mode = "startup"
	}
	if mode == "launch" && strings.HasSuffix(strings.ToLower(os.Args[0]), ".scr") {
		mode = "settings"
	}
	switch mode {
	case "screen", "preview":
		base, e := dataDir()
		if e != nil || !privacyLocalPath(base) || vaultBoot(base) != nil {
			return
		}
		defer vaultStop()
		s, err := readSettings()
		if err != nil || (mode == "preview" && parent == 0) {
			return
		}
		runSaver(s, parent)
	case "settings", "startup", "launch":
		if err := runPanel(mode); err != nil {
			alert(err.Error())
		} else if err := installOnQuit(onExitUpdate); err != nil {
			logEvent(appBase, "WARN", "update.failed")
			alert(err.Error())
		}
	default:
		alert("双击打开设置，使用 /s 预览全屏屏保。")
	}
}
