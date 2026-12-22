package desktop

import (
	"math"
	"time"
)

// Compute transfer values once. A paint only needs three table lookups for
// the actual wallpaper-tinted surface and three for its foreground.
var linear95 = func() [256]float64 {
	var out [256]float64
	for i := range out {
		x := float64(i) / 255
		out[i] = x / 12.92
		if x > .04045 {
			out[i] = math.Pow((x+.055)/1.055, 2.4)
		}
	}
	return out
}()

func luminance95(c uintptr) float64 {
	return .05 + .2126*linear95[c>>16&255] + .7152*linear95[c>>8&255] + .0722*linear95[c&255]
}
func readable95(fg, background uintptr) uintptr {
	front, back := luminance95(themeColor(fg)), luminance95(themeColor(background))
	if max(front, back) >= 4.5*min(front, back) {
		return fg
	}
	// Avoid raw white, which the normal theme translation maps to a panel.
	if back > .229 {
		return 0x010101
	}
	return 0xfefefe
}

func hoverSurface95(d drawItem, normal, active uintptr) uintptr {
	if appearance.Preset < polarPro95 || d.Window == 0 || d.Window != flow.hot || d.State&1 != 0 || !flowMotion() {
		return active
	}
	elapsed := time.Since(flow.hover).Milliseconds()
	if elapsed >= 144 || elapsed < 0 {
		return active
	}
	flowWakeButton(d.Window)
	weight := uintptr(min(255, transitionAmount(int(elapsed)*320/144)))
	return flowMix(themeColor(normal), themeColor(active), weight)
}
