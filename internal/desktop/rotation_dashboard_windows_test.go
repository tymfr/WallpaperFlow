package desktop

import (
	"runtime"
	"testing"

	"photo-rotator/internal/rotation"
)

func TestRotationDashboardNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir, a, b := albumSession(t)
	services = true
	defer func() { services = false }()
	prefs.Rotation = rotation.Default()
	wall = &playlist{dirs: []string{dir}, queue: []string{a, b}, shown: photoSet{a, b}}
	wall.commitRotation(nil)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if handled, err := navCommand(idRotationHub); !handled || err != nil {
		t.Fatal(err)
	}
	defer closeRotationDashboard()
	u := &dashboardRotation
	if u.h == 0 || len(u.photos[1]) != 2 || len(u.photos[2]) != 2 || len(u.photos[3]) != 0 {
		t.Fatal("invalid coverage", u.photos)
	}
	send(u.mode, 0x14e, uintptr(rotation.Mix-1), 0)
	send(u.days, 0x14e, 2, 0)
	setSelection(u.basis, scoreQuality)
	setText(u.minimum, "60")
	setText(u.ratio[0], "90")
	if err := rotationAction(1); err == nil {
		t.Fatal("invalid blend accepted")
	}
	setText(u.ratio[0], "60")
	if err := rotationAction(1); err != nil {
		t.Fatal(err)
	}
	var saved preferences
	if err := readJSON("preferences.json", &saved); err != nil || saved.Rotation.Mode != rotation.Mix || saved.Rotation.Days != 30 || saved.ScoreGate.Basis != scoreQuality || saved.ScoreGate.Minimum != 60 {
		t.Fatal(err, saved.Rotation)
	}
	if err := rotationAction(16109); err != nil || len(u.photos[2]) != 0 {
		t.Fatal(err, u.photos)
	}
	setText(u.ratio[1], "")
	send(u.h, wmCommand, 16127, 0)
	if prefs.Rotation.Mode != rotation.Mix || prefs.ScoreGate.Basis != scoreQuality {
		t.Fatal("preset applied before confirmation")
	}
	if err := rotationAction(1); err != nil {
		t.Fatal(err)
	}
	if err := readJSON("preferences.json", &saved); err != nil || saved.Rotation.Mode != rotation.Personal || saved.Rotation.Days != 30 || saved.ScoreGate != (scoreGate{Minimum: 60, Basis: scoreManual, HideUnknown: true}) {
		t.Fatal("personal preset", err, saved.Rotation, saved.ScoreGate)
	}
	prefs.Safety = true
	refreshRotation()
	if u.h != 0 || u.path != "" || len(u.photos[1]) != 0 {
		t.Fatal("dashboard still visible in safety mode")
	}
}
