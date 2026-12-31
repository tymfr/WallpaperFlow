package desktop

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRetouchPoseModels(t *testing.T) {
	dir := os.Getenv("WF_BODY_TEST")
	if dir == "" {
		t.Skip("optional pose fixtures")
	}
	for _, name := range []string{"woman_hands.jpg", "pose.jpg", "right_hands.jpg"} {
		p, err := rtLoad(filepath.Join(dir, name), rtEdit{})
		if err != nil {
			t.Fatal(err)
		}
		v := p.detectBodies()
		if name == "woman_hands.jpg" {
			if len(v.poses) != 1 || len(v.poses[0].mask) == 0 || len(v.palms) != 2 || !v.palms[0].refined || !v.palms[1].refined {
				t.Fatal("missing joints")
			}
			grid := p.bodies()
			var sizes [7]int
			for _, r := range grid.pixels {
				if r.owner != 0 {
					sizes[r.part]++
				}
			}
			t.Log("regions", sizes)
			if sizes[rtNeck] == 0 || sizes[rtFinger] == 0 || sizes[rtHand] == 0 {
				t.Fatal("missing skin")
			}
			for i, s := range rtPresets {
				pix, _ := p.render(rtEdit{Base: s}, false, 0)
				s.Body = rtBodyDefaults
				s.Body.Off = true
				off, _ := p.render(rtEdit{Base: s}, false, 0)
				var count [7]int
				for j, r := range grid.pixels {
					if r.owner != 0 && (pix[j*4] != off[j*4] || pix[j*4+1] != off[j*4+1] || pix[j*4+2] != off[j*4+2]) {
						count[r.part]++
					}
				}
				if count[rtHand] == 0 || count[rtFinger] == 0 || count[rtNeck] == 0 {
					t.Errorf("%s missing changes %v", rtNames[i], count)
				}
				t.Log(rtNames[i], count)
			}
		}
		if v.warning != "" {
			t.Fatal(v.warning)
		}
		t.Log(name, p.size, len(p.faces), len(v.palms))
		for _, a := range v.poses {
			t.Log("pose", len(a.mask), a.joint[0], a.joint[15])
		}
		for _, a := range v.palms {
			t.Log("palm", a.center, a.refined)
		}
	}
}
