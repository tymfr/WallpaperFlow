package desktop

import (
	"strconv"
	"unsafe"
)

var flowColors = [...]uintptr{0x66f0db, 0x87d3ff, 0xffce82, 0xd7acff, 0xffa7c1}

func flowFixedIndex() int {
	if appearance.FixedColor < 0 || appearance.FixedColor >= len(flowColors) {
		return 0
	}
	return appearance.FixedColor
}
func flowMix(a, b, n uintptr) uintptr {
	var out uintptr
	for k := 0; k <= 16; k += 8 {
		out |= ((a>>k&255)*(255-n) + (b>>k&255)*n) / 255 << k
	}
	return out
}

// Keep very dark and neutral sources from making the controls illegible.
// Lift the low channels, preserving the hue and limiting saturation.
func flowTone(c uintptr) uintptr {
	r, g, b := c>>16&255, c>>8&255, c&255
	lo, hi := min(r, g, b), max(r, g, b)
	if hi < 22 || hi-lo < 12 {
		return flowColors[0]
	}
	lift := func(x uintptr) uintptr { return 115 + 134*(x-lo)/(hi-lo) }
	return lift(r)<<16 | lift(g)<<8 | lift(b)
}
func flowSample(p []byte) uintptr {
	var r, g, b, weight uintptr
	for i := 0; i+3 < len(p); i += 4 * 37 {
		blue, green, red := uintptr(p[i]), uintptr(p[i+1]), uintptr(p[i+2])
		high := max(red, green, blue)
		if high < 28 {
			continue
		}
		w := high - min(red, green, blue) + 1
		r += red * w
		g += green * w
		b += blue * w
		weight += w
	}
	if weight == 0 {
		return flowColors[0]
	}
	return flowTone((r/weight)<<16 | (g/weight)<<8 | b/weight)
}
func flowPath(i int) string {
	if path := systemPhoto(i); path != "" {
		return path
	}
	return playlistPhoto(i)
}
func playlistPhoto(i int) string {
	if mirrorMode() {
		i = 0
	}
	if !privateMode() && wall != nil && i >= 0 && i < len(wall.shown) {
		return wall.shown[i]
	}
	return ""
}
func flowAccent() uintptr {
	if privateMode() {
		return flowColors[0]
	}
	if appearance.NoTint {
		return flowColors[flowFixedIndex()]
	}
	if glass.visible() && !mini.active && glass.tone != 0 {
		return glass.tone
	}
	if appearance.Preset > 0 && appearance.Theme != 3 && appearance.Theme != 0 {
		return visualPreset().Accent
	}
	path := wallpaperImage(desk.selected)
	if path != "" {
		for _, c := range desk.previews {
			if c.file == path && c.tone != 0 {
				return c.tone
			}
		}
		if item, ok := catalogLookup(path); ok && len(item.Dominant) == 7 {
			if v, err := strconv.ParseUint(item.Dominant[1:], 16, 32); err == nil {
				return flowTone(uintptr(v))
			}
		}
	}
	return flowColors[0]
}
func flowInk() uintptr {
	c := flowAccent()
	if !darkUI {
		return flowMix(0x021325, c, 92)
	}
	return flowMix(c, 0xf9fbff, 38)
}
func flowRail() uintptr {
	if appearance.Preset > 0 {
		return visualPreset().Rail
	}
	if darkUI {
		return rail
	}
	return 0xfafbfd
}
func flowWash() uintptr {
	n := uintptr(31)
	if !darkUI {
		n = 67
	}
	return flowMix(flowRail(), flowAccent(), n)
}
func flowMotion() bool {
	if appearance.Minimal || appearance.ReduceMotion || productLowEffects() {
		return false
	}
	var on uint32
	ok, _, _ := user.NewProc("SystemParametersInfoW").Call(0x1042, 0, uintptr(unsafe.Pointer(&on)), 0)
	return ok != 0 && on != 0
}
func flowBlit(dc uintptr, x, y, w, h int32, p []byte) {
	if w <= 0 || h <= 0 || len(p) != int(w*h*4) {
		return
	}
	info := [10]int32{40, w, -h, 1 | 32<<16}
	gdi.NewProc("SetDIBitsToDevice").Call(dc, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, 0, uintptr(h), uintptr(unsafe.Pointer(&p[0])), uintptr(unsafe.Pointer(&info)), 0)
}
func flowRound(dc uintptr, r rect, rad int32, draw func()) {
	saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
	clip, _, _ := gdi.NewProc("CreateRoundRectRgn").Call(uintptr(r.Left), uintptr(r.Top), uintptr(r.Right+1), uintptr(r.Bottom+1), uintptr(rad*2), uintptr(rad*2))
	gdi.NewProc("ExtSelectClipRgn").Call(dc, clip, 1)
	gdi.NewProc("DeleteObject").Call(clip)
	draw()
	gdi.NewProc("RestoreDC").Call(dc, saved)
}
