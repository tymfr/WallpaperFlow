// Package art draws the application mark and the panoramic header.
package art

import (
	"image"
	"image/color"
	"math"
)

func mix(a, b uint32, t float64) uint32 {
	var out uint32
	for _, shift := range []uint{0, 8, 16} {
		v := float64(a>>shift&255)*(1-t) + float64(b>>shift&255)*t
		out |= uint32(v) << shift
	}
	return out
}

func ridge(x float64, ys ...float64) float64 {
	v := x * float64(len(ys)-1)
	i := min(int(v), len(ys)-2)
	return ys[i] + (ys[i+1]-ys[i])*(v-float64(i))
}

func landscape(x, y float64) uint32 {
	c := mix(0x78c8ce, 0xffe3ae, y)
	if math.Hypot((x-.81)*6.0, y-.425) < .226 {
		c = 0xffebba
	}
	if y > ridge(x, .85, .7, .67, .52, .75, .54, .61, .34, .42, .29, .58, .69, .54, .64, .48, .60, .32, .38, .21) {
		c = 0x80b7b9
	}
	if y > ridge(x, .72, .69, .74, .5, .73, .84, .63, .57, .43, .54, .62, .51, .66, .71, .58, .5, .61, .44, .52, .49, .31) {
		c = 0x428993
	}
	if y > ridge(x, .86, .94, .7, .79, .63, .78, .67, .69, .57, .69, .76, .75, .86, .8, .71, .75, .56, .5) {
		c = 0x216472
	}
	if y > ridge(x, .95, .87, .8, .78, .58, .78, .86, .82, .94, .99, .89, .87, .72) {
		c = 0x104957
	}
	fade := math.Min(1, math.Max(0, (.79-x)/.4))
	return mix(c, mix(0x103e4c, 0x145561, x), fade*fade*(3-2*fade))
}

func mark(x, y float64) uint32 {
	if math.Hypot(math.Max(0, math.Abs(x-.5)-.27), math.Max(0, math.Abs(y-.5)-.27)) > .225 {
		return 0
	}
	c := mix(0x123b64, 0x0ab7ac, math.Min(1, .95*y+.38*x))
	sun := math.Hypot(x-.709, y-.30)
	if sun < .146 {
		c = mix(0xfff4ac, 0xffaf33, math.Max(0, (y-.15)/.3))
	}
	// Snow and shadow on the main peak keep the silhouette legible at 16 px.
	if y > ridge(x, .742, .55, .325, .53, .71, .525, .63) {
		c = mix(0xffffff, 0xb1f6ee, y*.7)
		if x > 1.0/3+(y-.325)*.32 && x < .698 {
			c = 0x93dfe7
		}
	}
	if y > ridge(x, .82, .727, .59, .717, .62, .485, .605) {
		c = mix(0x14a8a2, 0x76f6c6, x)
	}
	if y > ridge(x, .934, .881, .788, .847, .732, .644) {
		c = mix(0x057681, 0x0a435b, y-.3*x)
	}
	return c
}

// Supersample small details, especially the notification icon.
func Render(w, h int) *image.RGBA {
	f := landscape
	scale := 2
	if w == h {
		f = mark
		scale = 4
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b, a int
			for j := 0; j < scale; j++ {
				for i := 0; i < scale; i++ {
					c := f((float64(x*scale+i)+.5)/float64(w*scale), (float64(y*scale+j)+.5)/float64(h*scale))
					if c != 0 {
						r += int(c >> 16)
						g += int(c >> 8 & 255)
						b += int(c & 255)
						a += 255
					}
				}
			}
			n := scale * scale
			img.SetRGBA(x, y, color.RGBA{uint8(r / n), uint8(g / n), uint8(b / n), uint8(a / n)})
		}
	}
	return img
}
