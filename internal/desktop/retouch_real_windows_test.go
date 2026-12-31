package desktop

import (
	"os"
	"testing"
)

// Optional local 8192x5464 portrait. No photo or rendered pixels are stored.
func TestRetouchRealCheek(t *testing.T) {
	path := os.Getenv("WF_CHEEK_PORTRAIT")
	if path == "" {
		t.Skip("optional original portrait")
	}
	p, err := rtLoad(path, rtEdit{})
	if err != nil {
		t.Fatal(err)
	}
	if p.size.w != 8192 || p.size.h != 5464 || len(p.faces) != 1 {
		t.Fatal("unexpected fixture")
	}
	dst, mask := p.render(rtEdit{Base: rtLook(2)}, true, 0)
	for _, q := range [][2]int{{4985, 2312}, {4985, 2350}, {4975, 2435}, {4965, 2495}} {
		j := q[1]*p.size.w + q[0]
		if mask[j] < 125 || dst[j*4+1] <= p.src[j*4+1] {
			t.Errorf("missed cheek %v coverage %d", q, mask[j])
		}
	}
	for y := 2260; y < 2520; y++ {
		for x := 5050; x < 5090; x++ {
			j := y*p.size.w + x
			for c := range 3 {
				d := int(dst[j*4+c]) - int(p.src[j*4+c])
				if d > 1 || d < -1 {
					t.Fatalf("spill at %d,%d", x, y)
				}
			}
		}
	}
}
