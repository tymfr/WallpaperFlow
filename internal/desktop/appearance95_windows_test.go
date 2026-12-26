package desktop

import "testing"

func TestVisual95LayoutAndContrast(t *testing.T) {
	old, dark := appearance, darkUI
	defer func() { appearance, darkUI = old, dark }()
	for i := range visualPresets {
		b := presetRect95(i)
		if b.Left < 20 || b.Right > hubWidth-20 || b.Top < 52 || b.Bottom > 169 {
			t.Fatal("preset outside grid", i, b)
		}
		for j := 0; j < i; j++ {
			a := presetRect95(j)
			if min(a.Right, b.Right) > max(a.Left, b.Left) && min(a.Bottom, b.Bottom) > max(a.Top, b.Top) {
				t.Fatal("preset overlap", i, j)
			}
		}
		appearance.choosePreset(i)
		for _, night := range []bool{true, false} {
			if appearance.Theme != 3 && (appearance.Theme == 2) != night {
				continue
			}
			darkUI = night
			p := visualPreset()
			for role, want := range map[uintptr]uintptr{studyNight: p.Canvas, studyCard: p.Surface, studyLine: p.Border, studyText: p.Ink, studyDim: p.Muted, studyMint: p.Focus} {
				if got := themeColor(role); got != want {
					t.Fatalf("%s: %x got %x want %x", p.Name, role, got, want)
				}
			}
			for _, pair := range [][2]uintptr{{studyText, studyNight}, {studyGold, studyCard}, {accentText(), teal}, {ink, flowRail()}} {
				if flowContrast(themeColor(pair[0]), themeColor(pair[1])) < 4.5 {
					t.Fatal("insufficient contrast", p.Name, pair)
				}
			}
			if i >= polarPro95-1 && p.Name != visualPresets[i].Name {
				t.Fatal("lost palette identity")
			}
			for level := 0; level <= 255; level++ {
				surface := flowMix(0x010101, 0xfefefe, uintptr(level))
				for _, fg := range []uintptr{ink, muted, teal, p.Focus} {
					c := readable95(fg, surface)
					if flowContrast(themeColor(c), themeColor(surface)) < 4.5 {
						t.Fatal(p.Name, night, level, c)
					}
				}
			}
		}
	}
}

func TestVisual95ReducedMotion(t *testing.T) {
	old, hot := appearance, flow.hot
	defer func() { appearance, flow.hot = old, hot }()
	appearance.choosePreset(aurora95 - 1)
	appearance.ReduceMotion = true
	flow.hot = 999
	if hoverSurface95(drawItem{Window: flow.hot}, 1, 2) != 2 {
		t.Fatal("reduced motion did not finish")
	}
	appearance.ReduceMotion = false
	appearance.Minimal = true
	if hoverSurface95(drawItem{Window: flow.hot}, 1, 2) != 2 {
		t.Fatal("minimal mode animated")
	}
}
