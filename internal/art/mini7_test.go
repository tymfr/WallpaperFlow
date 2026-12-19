package art

import (
	"slices"
	"testing"
)

func TestMini7PaletteAndFocus(t *testing.T) {
	for _, light := range []bool{false, true} {
		for _, size := range []int{80, 100, 120} {
			scale := func(v int) int { return (v*size + 50) / 100 }
			w, h, k := scale(PlayerWidth), scale(PlayerHeight), scale(KeySize)
			skin := PlayerSkin{Size: size, Light: light, Glow: true, Accent: 0xffcf78}
			bar := skin.Pixels(0, 0, w, h, 0, false, false, false, false)
			x, y := scale(PlayerPlayCenter-KeySize/2), scale(9)
			draw := func(icon int, hot, down, disabled, focus bool) []uint32 {
				return skin.Pixels(x, y, k, k, icon, hot, down, disabled, focus)
			}
			for _, icon := range []int{Previous, Play, Pause, Next, Preview} {
				normal := draw(icon, false, false, false, false)
				for _, p := range []int{0, k - 1, k * (k - 1), k*k - 1} {
					if normal[p] != bar[(y+p/k)*w+x+p%k] {
						t.Fatal("visible seam", icon, light, size, p)
					}
				}
				hover := draw(icon, true, false, false, false)
				pressed := draw(icon, true, true, false, false)
				disabled := draw(icon, false, false, true, false)
				focus := draw(icon, true, false, false, true)
				if slices.Equal(hover, normal) || slices.Equal(pressed, hover) || slices.Equal(disabled, normal) || slices.Equal(focus, hover) {
					t.Fatal("missing control feedback", icon, light, size)
				}
				if !slices.Equal(disabled, draw(icon, true, true, true, true)) {
					t.Fatal("disabled control still responds to input", icon)
				}
				if icon == Pause || icon == Play {
					if normal[(k/2)*k+scale(10)] != skin.Accent || !slices.Contains(normal, uint32(0x051621)) {
						t.Fatal("lost accent or dark primary glyph", size, light)
					}
				}
			}
			skin.Glow = false
			if slices.Equal(bar, skin.Pixels(0, 0, w, h, 0, false, false, false, false)) {
				t.Fatal("glow switch ignored")
			}
			track, fill := skin.ProgressColors()
			if track == fill || light && fill == skin.Accent {
				t.Fatal("progress contrast", light)
			}
		}
	}
}

func TestMini7Glyphs(t *testing.T) {
	for x := -12.; x <= 12; x += .5 {
		for y := -12.; y <= 12; y += .5 {
			if PlayerGlyph(Previous, x, y) != PlayerGlyph(Next, -x, y) {
				t.Fatal("skip keys should mirror")
			}
			if PlayerGlyph(Preview, x, y) != PlayerGlyph(Preview, x, -y) {
				t.Fatal("uneven preview outline")
			}
		}
	}
	if PlayerGlyph(Pause, 0, 0) || !PlayerGlyph(Play, 0, 0) || PlayerGlyph(Preview, 0, 0) || !PlayerGlyph(Preview, 3, 0) {
		t.Fatal("indistinguishable glyphs")
	}
}
