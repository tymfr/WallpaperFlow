package desktop

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"testing"
)

func TestRetouchBeautyProtection(t *testing.T) {
	const w = 96
	lum, mask, skin := make([]float32, w*w), make([]float32, w*w), make([]float32, w*w)
	for i := range lum {
		mask[i], skin[i], lum[i] = 1, 1, 160
		if i%w == 40 {
			lum[i] = 24
		}
	}
	rtBeautyEdges(mask, skin, lum, w, w, 400)
	if mask[w*20+40] != 0 || skin[w*20+40] != 0 || mask[w*20+45] != 1 {
		t.Fatal("strand or gap")
	}
	for id := 1; id <= 3; id++ {
		s := rtLook(id)
		if s != rtPresets[id] || s.Beauty.Kind != id {
			t.Fatal("style mapping")
		}
		data, _ := json.Marshal(s)
		var restored rtSettings
		if err := json.Unmarshal(data, &restored); err != nil || restored != s {
			t.Fatal("preset")
		}
		for _, peak := range []byte{25, 254} {
			p := []byte{peak, peak, peak}
			s.Beauty.grade(p, float64(peak), 180, 1, rtAdjust{})
			if !bytes.Equal(p, []byte{peak, peak, peak}) {
				t.Fatal("clipping", id, p)
			}
		}
		for _, d := range []float64{-6, 6} {
			a := rtTextureSample{light: 160, energy: 55}
			v := d + a.bands(d, 0, 0, 0, 1, &s)
			if v/d < .45 || v/d > 1.001 {
				t.Fatal("texture", v/d)
			}
		}
	}
}

func TestRetouchBeautyReference(t *testing.T) {
	path := os.Getenv("WF_BEAUTY_REF")
	if path == "" {
		t.Skip("optional reference portrait")
	}
	p, err := rtLoad(path, rtEdit{})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.faces) != 1 || p.seg == nil {
		t.Fatal("reference", p.size, len(p.faces), p.missed, p.warning)
	}
	m := p.faces[0]
	var last []byte
	for id := 1; id <= 3; id++ {
		s := rtLook(id)
		got, overlay := p.render(rtEdit{Base: s}, true, 0)
		if bytes.Equal(last, got) || bytes.Equal(got, p.src) {
			t.Fatal("missing style", id)
		}
		last = got
		for _, k := range []int{468, 473, 13, 14} {
			q := m[k]
			i := int(q.y)*p.size.w + int(q.x)
			if overlay[i] != 0 || !bytes.Equal(got[4*i:4*i+3], p.src[4*i:4*i+3]) {
				t.Fatal("feature", id, k, overlay[i])
			}
		}
		var hair, changed, n int
		var lift float64
		for i, a := range overlay {
			if i%7 != 0 {
				continue
			}
			j := i * 4
			_, _, h := p.seg.sample(i%p.size.w, i/p.size.w, p.src[j:j+3])
			if h > .80 {
				hair++
				if !bytes.Equal(got[j:j+3], p.src[j:j+3]) {
					changed++
				}
			}
			if a > 100 {
				n++
				lift += float64(got[j+1]) - float64(p.src[j+1])
			}
		}
		if n < 100 || hair < 100 || changed != 0 || math.Abs(lift/float64(n)) > 24 {
			t.Fatal("coverage", n, changed, hair, lift)
		}
		t.Logf("%s: strong hair %d changed %d, skin samples %d, mean green delta %.2f", rtLooks[id-1], hair, changed, n, lift/float64(n))
	}
	s := rtLook(1)
	s.Beauty.Knobs[0] = 0
	got, _ := p.render(rtEdit{Base: s}, false, 0)
	if !bytes.Equal(got, p.src) {
		t.Fatal("zero strength")
	}
}
