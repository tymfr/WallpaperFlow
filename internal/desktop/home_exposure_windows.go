package desktop

import (
	"fmt"
	"os"
	"strings"
	"unsafe"

	"photo-rotator/internal/photolab"
)

// Keep only display values for the visible panels. Rendered crops and thumbnails
// often have no metadata, so always read the original selected by flowPath.
type homeShot struct {
	path     string
	modified int64
	pending  <-chan string
	text     string
	done     bool
}

func exposureText(e photolab.EXIF) string { return exposureSelection(e, 0) }
func exposureSelection(e photolab.EXIF, hide uint8) string {
	var values []string
	if hide&1 == 0 && e.ISO > 0 {
		values = append(values, fmt.Sprintf("ISO %d", e.ISO))
	}
	if hide&2 == 0 && e.Aperture > 0 {
		values = append(values, fmt.Sprintf("f/%.3g", e.Aperture))
	}
	if s := e.ShutterText(); hide&4 == 0 && s != "" {
		values = append(values, s)
	}
	if hide&8 == 0 && e.Focal > 0 {
		values = append(values, fmt.Sprintf("%.4g mm", e.Focal))
	}
	return strings.Join(values, "  ·  ")
}

func readHomeExposure(path string, hide uint8) string {
	if !privacyLocalPath(path) {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	e, err := photolab.ReadEXIF(f)
	if err != nil {
		return ""
	}
	return exposureSelection(e, hide)
}

// A rapid sequence of display changes must not build an unbounded disk queue.
// Each request has its own buffered channel so late results cannot cross panels.
var homeShotReaders = make(chan struct{}, 3)

func (s *homeShot) load(path string, modified int64) {
	if s.path != path || s.modified != modified {
		*s = homeShot{path: path, modified: modified}
	}
	if path == "" || s.done {
		return
	}
	if s.pending != nil {
		flowSchedule()
		return
	}
	select {
	case homeShotReaders <- struct{}{}:
		out := make(chan string, 1)
		s.pending = out
		hide := appearance.HideExposure
		go func() {
			defer func() { <-homeShotReaders }()
			out <- readHomeExposure(path, hide)
		}()
	default:
	}
	flowSchedule()
}

func (s *homeShot) poll() bool {
	if s.path == "" || s.done {
		return false
	}
	if s.pending == nil {
		s.load(s.path, s.modified)
		return false
	}
	select {
	case text := <-s.pending:
		s.pending, s.done, s.text = nil, true, text
		return true
	default:
		flowSchedule()
		return false
	}
}

func homeExposureArea(panel rect) rect {
	return rect{panel.Left + 10, panel.Bottom - 164, panel.Right - 10, panel.Bottom - 92}
}

func exposureBounds(panel rect, after, width int32) rect {
	row := overviewScoreBounds(panel)
	left := after + 9
	top := row.Top + 2
	if left+width > panel.Right-82 {
		left = row.Left
		top = row.Top - 33
	}
	return rect{left, top, min(left+width, panel.Right-14), top + 27}
}

func drawHomeExposure(dc uintptr, panel rect, after int32, shot homeShot) {
	if !shot.done || appearance.ExposureMode == 2 || appearance.HideExposure == 15 || appearance.ExposureMode == 1 && panel != flow.exposureHover {
		return
	}
	text, ink := shot.text, uintptr(0xe6f7ff)
	if text == "" && appearance.HideExposure != 0 {
		return
	}
	if text == "" {
		text, ink = iqText("未记录拍摄参数", "No exposure data"), 0xb4c7d6
	}
	measure := func(value string) int32 {
		var b rect
		user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(value))), 0xffffffff, uintptr(unsafe.Pointer(&b)), 0xc20)
		return b.Right - b.Left
	}
	gdi.NewProc("SelectObject").Call(dc, desk.exposureFont)
	width := measure(text) + 24
	if width > panel.Right-panel.Left-34 {
		text = strings.NewReplacer("  ·  ", "  ", "ISO ", "ISO", " mm", "mm", " s", "s").Replace(text)
		width = measure(text) + 14
	}
	b := exposureBounds(panel, after, width)
	box(dc, b, 0x102335, 0x334959, 14)
	label(dc, b, text, desk.exposureFont, ink, 1|0x8000)
}

// Restrict damage to the two affected EXIF strips. Mouse motion inside
// an unchanged panel must not schedule a repaint or another disk read.
func setExposureHover(target rect) {
	if target == flow.exposureHover {
		return
	}
	previous := flow.exposureHover
	flow.exposureHover = target
	if mainWindow == 0 || len(veil.pixels) != 0 {
		return
	}
	for _, r := range []rect{previous, target} {
		if r != (rect{}) {
			homeDamage(homeExposureArea(r))
		}
	}
}
func checkExposureHover() {
	var target rect
	if mainWindow != 0 && !desk.settings && !flow.focus && !flow.hidden && !appearance.Home.Simple && !privateMode() && !vaultLocked() && len(veil.pixels) == 0 {
		if p, ok := cursorPoint(); ok {
			if ok, _, _ := user.NewProc("ScreenToClient").Call(mainWindow, uintptr(unsafe.Pointer(&p))); ok != 0 {
				for _, r := range flowPanels() {
					if r.contains(p) {
						target = r
						break
					}
				}
			}
		}
	}
	setExposureHover(target)
}
