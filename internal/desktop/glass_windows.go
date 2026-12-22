package desktop

import (
	"path/filepath"
	"photo-rotator/internal/visual"
	"strings"
	"time"
	"unsafe"
)

// GDI+ downsamples the same oriented bitmap as the large preview. Three
// separable box passes approximate a Gaussian on this small, fixed canvas.
const (
	glassWidth  = panelW / 5
	glassHeight = panelH / 5
	glassBytes  = glassWidth * glassHeight * 4
)

type glassKey struct {
	preset     int
	file       string
	dark, glow bool
	fixed      int
}
type wallpaperGlass struct {
	key                     glassKey
	source, from, to, frame []byte
	started                 time.Time
	tone, oldTone, newTone  uintptr
}

var glass wallpaperGlass

// The renderer may have fitted, darkened or split one image into multiple
// outputs. Use the output only if it still belongs to the selected photo
// and monitor. Favorites and history keep their original paths.
func wallpaperImage(i int) string {
	if path := systemPhoto(i); path != "" {
		return path
	}
	return renderedWallpaper(i)
}
func renderedWallpaper(i int) string {
	path := playlistPhoto(i)
	if path == "" || renderer == nil || i < 0 {
		return path
	}
	r := renderer
	j := i
	if mirrorMode() {
		j = 0
	}
	if j >= len(r.originals) || r.originals[j] != path || i >= len(displays.screens) || i >= len(r.last.screens) || r.last.screens[i] != displays.screens[i] {
		return path
	}
	if i < len(r.last.paths) && r.last.paths[i] != "" {
		return r.last.paths[i]
	}
	return path
}

func (g *wallpaperGlass) clear() {
	*g = wallpaperGlass{}
}
func (g *wallpaperGlass) visible() bool {
	return !privateMode() && !appearance.Minimal && !appearance.NoBackdrop && !flow.focus && len(g.frame) == glassBytes
}
func (g *wallpaperGlass) update(c *deskPreview, now time.Time) {
	if privateMode() || appearance.Minimal || appearance.NoBackdrop || c == nil || c.file == "" || c.failed || (c.pixels != nil && len(c.mist) != glassBytes) {
		g.clear()
		return
	}
	if flow.focus {
		return
	}
	if len(c.mist) != glassBytes {
		// Preserve the previous frame while a newer request is decoding.
		if g.key.dark != darkUI || !flowMotion() {
			g.clear()
		}
		return
	}
	key := glassKey{preset: appearance.Preset, file: c.file, dark: darkUI, glow: !appearance.NoGlow, fixed: -1}
	tone := c.tone
	if appearance.Preset > 0 && appearance.Theme != 3 {
		blend := uintptr(60)
		if appearance.Preset == cinema95 {
			blend = 10
		}
		if appearance.Preset == aurora95 {
			blend = 89
		}
		tone = flowMix(visualPreset().Accent, tone, blend)
	}
	if appearance.NoTint {
		key.fixed = flowFixedIndex()
		tone = flowColors[key.fixed]
	}
	if key != g.key || len(g.source) == 0 || &c.mist[0] != &g.source[0] {
		animate := g.visible() && key.dark == g.key.dark && key.file != g.key.file && flowMotion()
		g.source = c.mist
		g.key = key
		g.newTone = tone
		g.to = glassMaterial(c.mist, tone, key.dark, key.glow)
		if animate {
			g.started = now
			if c.old != nil && !c.since.IsZero() {
				g.started = c.since
			}
			g.from, g.oldTone = g.frame, g.tone
			g.frame = make([]byte, glassBytes)
		} else {
			g.frame, g.tone = g.to, tone
			g.from = nil
		}
	}
	if g.from == nil {
		return
	}
	elapsed := now.Sub(g.started)
	if elapsed >= 320*time.Millisecond || !flowMotion() {
		g.frame, g.tone = g.to, g.newTone
		g.from = nil
		return
	}
	amount := min(255, transitionAmount(int(elapsed.Milliseconds())))
	renderMix(g.frame, g.from, g.to, amount)
	g.tone = flowMix(g.oldTone, g.newTone, uintptr(amount))
	flowWake()
}

func glassMaterial(src []byte, tone uintptr, dark, glow bool) []byte {
	p := visualPreset()
	material := visual.Material{Canvas: p.Canvas, Rail: p.Rail, Tone: tone, RailWidth: int(railWidth()), Dark: dark, Glow: glow, Aurora: appearance.Preset == 3 || appearance.Preset == aurora95}
	if appearance.Preset > 0 {
		material.Frost = p.frost
	}
	return material.Render(src, glassWidth, glassHeight)
}

// Use the same stretch origin for the panel and its independent HWNDs.
// The destination clip limits drawing to the current control.
func glassStretch(dc uintptr, x, y int32, p []byte, w, h int32) {
	if len(p) != int(w*h*4) {
		return
	}
	info := [10]int32{40, w, -h, 1 | 32<<16}
	gdi.NewProc("SetStretchBltMode").Call(dc, 4)
	gdi.NewProc("SetBrushOrgEx").Call(dc, 0, 0, 0)
	gdi.NewProc("StretchDIBits").Call(dc, uintptr(-x), uintptr(-y), uintptr(board.Right), uintptr(board.Bottom), 0, 0, uintptr(w), uintptr(h), uintptr(unsafe.Pointer(&p[0])), uintptr(unsafe.Pointer(&info)), 0, 0xcc0020)
}
func glassBase(dc uintptr) {
	if !glass.visible() {
		box(dc, board, bg, bg, 0)
		if !hideHomeRail() {
			box(dc, rect{5, 6, railWidth() - 4, board.Bottom - 5}, flowRail(), glassLine(), 20)
		}
		return
	}
	glassStretch(dc, 0, 0, glass.frame, glassWidth, glassHeight)
	if !hideHomeRail() {
		// A hollow pen keeps the glass continuous underneath child controls.
		saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
		brush, _, _ := gdi.NewProc("GetStockObject").Call(5)
		pen, _, _ := gdi.NewProc("GetStockObject").Call(19)
		gdi.NewProc("SelectObject").Call(dc, brush)
		gdi.NewProc("SelectObject").Call(dc, pen)
		gdi.NewProc("SetDCPenColor").Call(dc, rgb(glassLine()))
		gdi.NewProc("RoundRect").Call(dc, 5, 6, uintptr(railWidth()-4), uintptr(board.Bottom-5), 40, 40)
		gdi.NewProc("RestoreDC").Call(dc, saved)
	}
}
func glassLine() uintptr {
	if appearance.Preset > 0 {
		return visualPreset().Border
	}
	if !glass.visible() {
		return 0xdce6ea
	}
	if darkUI {
		return 0x526479
	}
	return 0xb5c7d4
}
func glassText() uintptr {
	if !glass.visible() {
		return muted
	}
	if darkUI {
		return 0xe6eff9
	}
	return 0x213747
}
func glassButtonBase(d drawItem, base uintptr) {
	if !glass.visible() {
		box(d.DC, d.Bounds, base, base, 0)
		return
	}
	r := flowControlRect(d.Window)
	glassStretch(d.DC, r.Left, r.Top, glass.frame, glassWidth, glassHeight)
}

// Give a button the shade of the section of wallpaper behind it.
func glassSurface(d drawItem, fill, weight uintptr) uintptr {
	if !glass.visible() {
		return fill
	}
	r := flowControlRect(d.Window)
	x := max(0, min(glassWidth-1, (r.Left+r.Right)*glassWidth/(2*board.Right)))
	y := max(0, min(glassHeight-1, (r.Top+r.Bottom)*glassHeight/(2*board.Bottom)))
	i := 4 * (y*glassWidth + x)
	p := glass.frame
	c := uintptr(p[i]) | uintptr(p[i+1])<<8 | uintptr(p[i+2])<<16
	return flowMix(c, themeColor(fill), weight)
}

// Read the wallpaper assigned by Windows when the user returns to the panel
// or a personalization change occurs. Keep external choices separate from the
// playback queue. Never poll COM at animation frame rate.
type desktopPhoto struct {
	desktop, original, path string
}

var systemPhotos map[string]desktopPhoto
var watchWallpaper bool

const wallpaperTimer = 7754

func systemPhoto(i int) string {
	if privateMode() || i < 0 || i >= len(displays.screens) {
		return ""
	}
	entry, ok := systemPhotos[displays.screens[i].id]
	if !ok || vaultHidden(entry.path) || entry.desktop != displays.desktop.id || entry.original != playlistPhoto(i) {
		return ""
	}
	return entry.path
}
func wallpaperChanged() {
	if watchWallpaper && mainWindow != 0 && !privateMode() && !mini.active {
		user.NewProc("SetTimer").Call(mainWindow, wallpaperTimer, 180, 0)
	}
}
func checkSystemPhotos() {
	user.NewProc("KillTimer").Call(mainWindow, wallpaperTimer)
	if !watchWallpaper || privateMode() || mini.active {
		return
	}
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(mainWindow); visible == 0 {
		return
	}
	if minimized, _, _ := user.NewProc("IsIconic").Call(mainWindow); minimized != 0 {
		return
	}
	if displays.busy {
		wallpaperChanged()
		return
	}
	d, err := connectWallpaper()
	if err != nil {
		return
	}
	defer d.close()
	syncSystemPhotos(d.get)
	redrawBehindPopup()
}
func syncSystemPhotos(read func(string) (string, error)) {
	systemPhotos = nil
	if privateMode() {
		return
	}
	for i, m := range displays.screens {
		path, err := read(m.id)
		if err != nil || vaultHidden(path) || privateInput(path) != nil || !filepath.IsAbs(path) || !photoFile(path) || strings.EqualFold(path, renderedWallpaper(i)) || strings.EqualFold(path, playlistPhoto(i)) {
			continue
		}
		if renderer != nil && pathUnder(path, []string{renderer.dir}) {
			continue
		}
		if systemPhotos == nil {
			systemPhotos = map[string]desktopPhoto{}
		}
		systemPhotos[m.id] = desktopPhoto{displays.desktop.id, playlistPhoto(i), path}
	}
}
