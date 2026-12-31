package desktop

import "testing"

func TestRetouchRegionalMatch(t *testing.T) {
	a := rtTransfer{mix: 1, settings: rtBodyDefaults, regions: new([7]rtRegionMean), target: rtRegionMean{70, 10, 12, 1, 50}, dl: 2, texture: .45}
	a.regions[rtNeck] = rtRegionMean{58, 15, 20, 4, 150}
	a.regions[rtHand] = rtRegionMean{68, 6, 8, 2, 150}
	l, u, v, g := a.match(rtNeck, 58)
	shade, _, _, _ := a.match(rtNeck, 32)
	_, hu, hv, _ := a.match(rtHand, 68)
	if l <= 2 || l >= 12 || u >= 0 || v >= 0 || g <= a.texture || shade >= l || hu <= 0 || hv <= 0 {
		t.Fatal(l, u, v, g, shade, hu, hv)
	}
	if dl, _, _, _ := a.match(rtArm, 40); dl != 2 {
		t.Fatal("sparse area")
	}
	var m rtMesh
	if rtJawBand(rtXY{}, &m, 100) != 255 || rtJawBand(rtXY{0, 4}, &m, 100) < 100 || rtJawBand(rtXY{0, 10}, &m, 100) != 0 {
		t.Fatal("jaw transition")
	}
}

func TestRetouchToneModes(t *testing.T) {
	u := rtUI{initial: rtCommercial}
	u.action(122)
	u.action(130 + rtHand)
	for i, v := range rtBodyModes {
		u.action(139 + i)
		s := u.settings().bodySettings()
		if s.Controls != v || s.Regions[rtHand] != 0 || s.Mode != i+1 {
			t.Fatal(s)
		}
	}
	u.action(138)
	if !u.settings().Body.Separate {
		t.Fatal("toggle")
	}
	old := rtSettings{Body: rtBodySettings{Set: true, Off: true}}
	old.Body.Controls[0] = 43
	if v := old.bodySettings(); !v.Off || v.Controls[0] != 43 || v.Controls[6] != 98 {
		t.Fatal(v)
	}
}
