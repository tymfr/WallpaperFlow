package art

import "math"

const (
	PlayerWidth  = 244
	PlayerHeight = 66
	KeySize      = 48
	Previous     = 1 + iota
	Play
	Pause
	Next
	Preview
	PlayerPlayCenter = 95
)

// PlayerPixels returns top-down BGRX pixels for a DIB. The controls share
// the bar's gradient even though each is a separate native button.
func PlayerPixels(left, top, w, h, icon int, hot, down, disabled bool) []uint32 {
	return PlayerPixelsStyled(left, top, w, h, icon, hot, down, disabled, 100, false)
}

// PlayerPixelsStyled uses the default mint accent for static artwork.
func PlayerPixelsStyled(left, top, w, h, icon int, hot, down, disabled bool, size int, light bool) []uint32 {
	s := PlayerSkin{Size: size, Light: light, Glow: true, Accent: 0x66f0db}
	return s.Pixels(left, top, w, h, icon, hot, down, disabled, false)
}

// PlayerGlyph tests an ink sample relative to the centre of a 24x24 icon.
func PlayerGlyph(icon int, x, y float64) bool {
	switch icon {
	case Previous, Next:
		if icon == Previous {
			x = -x
		}
		return (x >= -7 && math.Abs(y) < (5.4-x)*.70) ||
			math.Hypot(x-7, max(0, math.Abs(y)-7)) <= 1.5
	case Play:
		return x >= -5.8 && math.Abs(y) < (9.2-x)*.62
	case Pause:
		dx, dy := max(0, math.Abs(math.Abs(x)-4.5)-1), max(0, math.Abs(y)-7.5)
		return dx*dx+dy*dy <= 1.5*1.5
	case Preview:
		// Two circular arcs form the eyelids; a ring leaves the pupil clear.
		lid := math.Hypot(x, math.Abs(y)+5.4)
		eye := math.Hypot(x, y)
		return (lid > 11.2 && lid < 13.4) || (eye >= 2 && eye <= 4.25)
	}
	return false
}

// PlayerSkin describes one frame of the floating bar. Accent is a bright
// 0xRRGGBB colour, never a Win32 COLORREF.
type PlayerSkin struct {
	Size   int
	Light  bool
	Glow   bool
	Accent uint32
}

func (s PlayerSkin) ProgressColors() (track, fill uint32) {
	if s.Light {
		return 0xc7d1df, mix(s.Accent, 0x051621, .47)
	}
	return 0x364355, s.Accent
}

// Sample the parent and the four child HWNDs in the same coordinate system.
// This keeps the halo continuous even when Windows repaints just one button.
func (s PlayerSkin) background(x, y float64) uint32 {
	top, bottom, rim := uint32(0x182336), uint32(0x081020), uint32(0x4a576a)
	if s.Light {
		top, bottom, rim = 0xfcfdff, 0xe8eef7, 0xb2c0d1
	}
	const radius = PlayerHeight / 2
	c := mix(top, bottom, min(y/PlayerHeight, 1))
	if s.Glow {
		dx, dy := x-PlayerPlayCenter, y-radius-3
		a := max(0, 1-(dx*dx+dy*dy)/(53*53))
		c = mix(c, s.Accent, a*a*.21)
	}
	dx := max(radius-x, x-(PlayerWidth-radius), 0)
	return mix(c, rim, min(1, max(0, math.Hypot(dx, y-radius)-radius+1.5)))
}

// Pixels returns a top-down BGRX bitmap suitable for SetDIBitsToDevice.
func (s PlayerSkin) Pixels(left, top, w, h, icon int, hot, down, disabled, focus bool) []uint32 {
	pixels := make([]uint32, w*h)
	scale := float64(s.Size) / 100
	if scale <= 0 {
		scale = 1
	}
	primary := icon == Pause || icon == Play
	ink, ring := uint32(0xf4f8ff), s.Accent
	if s.Light {
		ink = 0x15233a
		_, ring = s.ProgressColors()
	}
	fill, opacity, radius := ink, 0., 21.
	switch {
	case disabled:
		ink = 0x788799
		if primary {
			opacity = .09
		}
	case primary:
		ink, fill, opacity, radius = 0x051621, s.Accent, 1, 22
		if down {
			fill, radius = mix(fill, ink, .08), 20
		} else if hot {
			fill, radius = mix(fill, 0xffffff, .16), 23
		}
	case down:
		opacity, radius = .21, 20
	case hot:
		opacity = .12
	}
	if focus && !disabled {
		radius = 20
	}
	const samples = 4
	for row := 0; row < h; row++ {
		for col := 0; col < w; col++ {
			x, y := float64(col)+.5, float64(row)+.5
			c := s.background((float64(left)+x)/scale, (float64(top)+y)/scale)
			if icon != 0 {
				dx, dy := x-float64(w)/2, y-float64(h)/2
				d := math.Hypot(dx, dy)
				c = mix(c, fill, opacity*min(1, max(0, radius*scale-d+.5)))
				if focus && !disabled {
					c = mix(c, ring, min(1, max(0, scale+.5-math.Abs(d-22.5*scale))))
				}
				if down && !disabled {
					dy -= scale
				}
				if math.Abs(dx) < 14*scale && math.Abs(dy) < 12*scale {
					count := 0
					for j := 0; j < samples; j++ {
						for i := 0; i < samples; i++ {
							sx := (dx - .5 + (float64(i)+.5)/samples) / scale
							sy := (dy - .5 + (float64(j)+.5)/samples) / scale
							if PlayerGlyph(icon, sx, sy) {
								count++
							}
						}
					}
					c = mix(c, ink, float64(count)/(samples*samples))
				}
			}
			pixels[row*w+col] = c
		}
	}
	return pixels
}
