package photolab

import (
	"bytes"
	"testing"
)

func TestVisionOverlaySpaceAndClipping(t *testing.T) {
	in := []byte{0, 0, 0, 125, 127, 127, 127, 31, 255, 255, 255, 16}
	v := Vision{Cols: 3, Rows: 1, Heat: []byte{110, 20, 240}}
	x := bytes.Clone(in)
	Overlay(x, 3, 1, v, LayerSpace, 1)
	if !bytes.Equal(x[:4], in[:4]) || !bytes.Equal(x[8:], in[8:]) || bytes.Equal(x[4:8], in[4:8]) || x[7] != 31 {
		t.Fatal(x)
	}
	x = bytes.Clone(in)
	Overlay(x, 3, 1, v, LayerClipping, 1)
	if x[0] <= x[2] || x[10] <= x[8] || x[3] != 125 || x[11] != 16 || !bytes.Equal(x[4:8], in[4:8]) {
		t.Fatal(x)
	}
	x = bytes.Clone(in)
	v.Heat = nil
	Overlay(x, 3, 1, v, LayerSpace, 1)
	if !bytes.Equal(x, in) {
		t.Fatal("invented space")
	}
}
