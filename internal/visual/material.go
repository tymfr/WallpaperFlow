// Package visual renders a downsampled BGRA backdrop without native handles.
package visual

type Material struct {
	Canvas, Rail, Tone uintptr
	RailWidth, Frost   int
	Dark, Glow, Aurora bool
}

// Preserve the landscape's colour and light distribution. Limit luminance
// locally so that white clouds and night skies both leave legible controls.
func (m Material) Render(src []byte, glassWidth, glassHeight int) []byte {
	if glassWidth <= 0 || glassHeight <= 0 || glassWidth > len(src)/4/glassHeight || len(src) != glassWidth*glassHeight*4 {
		return nil
	}
	tone, dark, glow := m.Tone, m.Dark, m.Glow

	p := make([]byte, len(src))
	for y := range glassHeight {
		for x := range glassWidth {
			i := 4 * (y*glassWidth + x)
			b, g, r := int(src[i]), int(src[i+1]), int(src[i+2])
			lum := (19*b + 183*g + 54*r) >> 8
			// More light is allowed through the middle of the window than the
			// top and bottom toolbars. The rail has a separate milky glass layer.
			rail := x*5 < m.RailWidth
			light := 0
			if glow {
				dx, dy := x-130, y-41
				light = max(0, 33-(dx*dx+dy*dy*2)/245)
			}
			for k, v := range [3]int{b, g, r} {
				v = lum + (v-lum)*13/10
				a := int(tone >> (8 * k) & 255)
				if dark {
					v = ([3]int{25, 15, 8}[k]) + v*81/(104+lum)
					if rail {
						v = v*70/100 + 3
					}
					v += a * light / 310
				} else {
					v = ([3]int{250, 247, 244}[k]) - (255-v)*80/(128+255-lum)
					if rail {
						v = (v*65 + 255*35) / 100
					}
					v -= (255 - a) * light / 360
				}
				if m.Frost > 0 {
					target := m.Canvas
					if rail {
						target = m.Rail
					}
					a := m.Frost
					v = (v*(255-a) + int(target>>(8*k)&255)*a) / 255
				}

				if m.Aurora && glow && dark {
					// Two soft light pools on the glass. Keep the rail calm for navigation.
					u, vv := x*200/glassWidth, y*140/glassHeight
					cyan := max(0, 44-((u-59)*(u-59)+(vv-4)*(vv-4)*2)/84)
					lilac := max(0, 36-((u-181)*(u-181)+(vv-130)*(vv-130)*2)/86)
					lift := ([3]int{88, 100, 16}[k]*cyan + [3]int{100, 25, 79}[k]*lilac) / 100
					if rail {
						lift /= 3
					}
					v += lift
				}
				p[i+k] = byte(min(255, max(0, v)))
			}
			p[i+3] = 255
		}
	}
	return p
}
