package visual

import (
	"bytes"
	"testing"
)

func TestAurora(t *testing.T) {
	const w, h = 192, 132
	src := bytes.Repeat([]byte{70, 95, 102, 255}, w*h)
	m := Material{Dark: true, Glow: true, Tone: 0x66eeff, Frost: 92, RailWidth: 184}
	plain := m.Render(src, w, h)
	m.Aurora = true
	aurora := m.Render(src, w, h)
	if len(aurora) != len(src) || bytes.Equal(aurora, plain) {
		t.Fatal("missing aurora")
	}
	for i := 3; i < len(aurora); i += 4 {
		if aurora[i] != 255 {
			t.Fatal("invalid alpha")
		}
	}
	m.Glow = false
	off := m.Render(src, w, h)
	m.Aurora = false
	if !bytes.Equal(off, m.Render(src, w, h)) || m.Render(src, w, 0) != nil || m.Render(src[1:], w, h) != nil {
		t.Fatal("reduced effects or invalid input")
	}
}
