package desktop

import "testing"

func TestRetouchBodySettings(t *testing.T) {
	for i, s := range rtPresets {
		if s.bodySettings().Off {
			t.Errorf("%s disabled", rtNames[i])
		}
	}
	u := rtUI{initial: rtCommercial}
	u.action(122)
	u.action(125)
	u.action(130 + rtHand)
	u.action(123)
	for id := 110; id <= 112; id++ {
		u.action(id)
		a := u.settings().bodySettings()
		if !a.Off || a.Regions[rtHand] != 0 || a.Regions[rtNeck] == 0 {
			t.Fatal(id, a)
		}
	}
	u.action(122)
	u.action(126)
	if u.settings().bodySettings() != rtBodyDefaults {
		t.Fatal("reset")
	}
}

func TestRetouchBodyTransfer(t *testing.T) {
	a := rtTransfer{settings: rtBodyDefaults, dl: 10, da: -3, db: 2}
	a.settings.Regions[rtHand] = 0
	src := [3]byte{124, 151, 188}
	dst := src
	a.adjust(src[:], dst[:], rtHand, 1, 0, 0)
	if dst != src {
		t.Fatal("disabled region")
	}
	a.adjust(src[:], dst[:], rtNeck, 1, 0, 0)
	l, u, v := rtLab(src[:])
	ll, uu, vv := rtLab(dst[:])
	if ll <= l || uu >= u || vv <= v || ll-l >= 10 {
		t.Fatal("incorrect transfer", dst)
	}
	s := rtSubjectFor(rtMesh{}, rtSkeleton{})
	if id, _ := rtOwner(rtXY{0, 1}, []rtSubject{s, s}, nil); id != -1 {
		t.Fatal("ambiguous ownership")
	}
}
