package art

import (
	"bytes"
	"image/png"
	"testing"
)

func TestHollowMark(t *testing.T) {
	frames, err := IconFrames()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range frames {
		img, err := png.Decode(bytes.NewReader(f.PNG))
		if err != nil {
			t.Fatal(f.Size, err)
		}
		n := f.Size
		if img.Bounds().Dx() != n || img.Bounds().Dy() != n {
			t.Fatal("wrong dimensions", n)
		}
		alpha := func(x, y int) uint32 { _, _, _, a := img.At(n*x/100, n*y/100).RGBA(); return a >> 8 }
		for _, pt := range [][2]int{{0, 0}, {49, 24}, {37, 58}, {55, 77}} {
			if a := alpha(pt[0], pt[1]); a > 36 {
				t.Errorf("%d px: cutout at %v has alpha %d", n, pt, a)
			}
		}
		if alpha(79, 20) < 175 || alpha(48, 92) < 160 {
			t.Error("lost sparkle or lower arc", n)
		}
	}
}
