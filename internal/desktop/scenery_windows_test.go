package desktop

import (
	"image"
	"image/color"
	"math"
)

// Procedural, rights-free fixtures for native screenshots. No personal photos.
func sampleScenery(w, h, variant int) *image.RGBA {
	palettes := [][7]uint32{
		{0x5db4c0, 0xffdf9c, 0xfbf1bf, 0x87bbbe, 0x458f97, 0x1c6069, 0x103941},
		{0x323452, 0xf18b64, 0xffe3a3, 0xb66b69, 0x76485d, 0x402f50, 0x201f39},
		{0x3c658b, 0xcde2e2, 0xffefe0, 0x92acc6, 0x6a90ae, 0x3d6289, 0x233e59},
		{0x1d2b51, 0xcf9fe9, 0xfff1dc, 0x9070b3, 0x624781, 0x402960, 0x21183b},
		{0x78a385, 0xffefac, 0xfffbd1, 0x8fa977, 0x658a66, 0x355f54, 0x1d3b3b},
		{0x444b74, 0xffcb9c, 0xfff6ce, 0xcc9480, 0x946975, 0x544364, 0x322e44},
	}
	pal := palettes[variant%len(palettes)]
	rgb := func(n uint32) color.RGBA { return color.RGBA{byte(n >> 16), byte(n >> 8), byte(n), 255} }
	mix := func(a, b uint32, t float64) color.RGBA {
		x, y := rgb(a), rgb(b)
		t = min(1.0, max(0.0, t))
		lerp := func(a, b byte) byte { return byte(float64(a) + (float64(b)-float64(a))*t) }
		return color.RGBA{lerp(x.R, y.R), lerp(x.G, y.G), lerp(x.B, y.B), 255}
	}
	sun := 0.68
	if variant%2 != 0 {
		sun = 0.32
	}
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		u := float64(x) / float64(w)
		var ridge [4]float64
		for i := range ridge {
			phase := float64(i*31 + variant*17)
			z := u*7 + phase
			ridge[i] = .40 + .114*float64(i) + .102*math.Cos(z) + .037*math.Sin(z*2.7) + .016*math.Cos(z*6.8) + .006*math.Sin(z*17.6)
		}
		for y := range h {
			v := float64(y) / float64(h)
			col := mix(pal[0], pal[1], v*1.66)
			if math.Hypot((u-sun)*float64(w)/float64(h), v-.30) < .098 {
				col = rgb(pal[2])
			}
			for i, r := range ridge {
				if v > r {
					col = mix(pal[3+i], pal[1], (v-r)*.71)
				}
			}
			if v > .703 && variant%3 != 2 {
				col = mix(pal[3], pal[5], (v-.70)*3.1)
				wave := math.Sin(v*419+u*12)*.026 + math.Cos(v*60)*.008
				if math.Abs(u-sun+wave) < .025+.18*(v-.70) && math.Sin(v*340) > -.2 {
					col = mix(pal[2], pal[3], .25+(v-.70)*1.7)
				}
			}
			if v > .966-.25*math.Pow(math.Abs(2*u-1), 2.3)+.023*math.Sin(21*u+float64(variant)) {
				col = rgb(pal[6])
			}
			im.SetRGBA(x, y, col)
		}
	}
	return im
}
