package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestDaylightAndThemeRestoration(t *testing.T) {
	deskSession(t)
	before, wasRead, wasApply, oldLook, oldLast, priorError := daylight, readLook, applyLook, originalLook, lastLook, themeError
	defer func() {
		daylight, readLook, applyLook, originalLook, lastLook, themeError = before, wasRead, wasApply, oldLook, oldLast, priorError
	}()
	day, night := t.TempDir(), t.TempDir()
	daylight = daylightOptions{Day: day, Night: night, Solar: true, Latitude: 30, Longitude: 120}
	if err := daylight.validate(); err != nil {
		t.Fatal(err)
	}
	noon := time.Date(2024, 6, 21, 12, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))
	midnight := noon.Add(12 * time.Hour)
	for _, tc := range []struct {
		now      time.Time
		lat, lon float64
		want     bool
	}{
		{noon, 30, 120, true}, {midnight, 30, 120, false}, {noon.UTC(), 30, 120, true},
		{noon, 89, 120, true}, {midnight, 89, 120, true}, {noon, -89, 120, false}, {midnight, -89, 120, false},
	} {
		if isDaylight(tc.now, tc.lat, tc.lon) != tc.want {
			t.Fatal(tc)
		}
	}
	if withDaylight(AutomationPlan{}, noon).Dirs[0] != day || withDaylight(AutomationPlan{}, midnight).Dirs[0] != night {
		t.Fatal("incorrect daylight selection")
	}
	if len(withDaylight(AutomationPlan{Safe: true}, midnight).Dirs) > 0 || len(withDaylight(AutomationPlan{Name: "manual"}, noon).Dirs) > 0 {
		t.Fatal("overrode scene")
	}
	originalLook, lastLook = nil, nil
	readLook = func() (systemLook, error) { return systemLook{1, 0}, nil }
	var calls []systemLook
	applyLook = func(v systemLook) error { calls = append(calls, v); return nil }
	if err := syncLook(false); err != nil {
		t.Fatal(err)
	}
	if err := syncLook(false); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Fatal("repeated registry update")
	}
	if err := syncLook(true); err != nil {
		t.Fatal(err)
	}
	originalLook, lastLook = nil, nil
	loadDaylight()
	if !slices.Equal(calls, []systemLook{{0, 0}, {1, 1}, {1, 0}}) {
		t.Fatal(calls)
	}
	if _, err := os.Stat(filepath.Join(appBase, "theme-restore.json")); !os.IsNotExist(err) {
		t.Fatal("theme journal not removed")
	}
}
func TestTransitionModes(t *testing.T) {
	size := renderSize{6, 4}
	from, to := make([]byte, 96), make([]byte, 96)
	for i := range from {
		from[i] = byte(i)
		to[i] = byte(128 + i)
	}
	for _, effect := range []int{1, 2, 3} {
		dst := make([]byte, len(from))
		mixTransition(dst, from, to, size, 0, effect)
		if !bytes.Equal(dst, from) {
			t.Fatal(effect, "initial")
		}
		mixTransition(dst, from, to, size, 256, effect)
		if !bytes.Equal(dst, to) {
			t.Fatal(effect, "final")
		}
		mixTransition(dst, from, to, size, 128, effect)
		if effect == 1 && dst[0] != 64 || effect == 2 && (dst[0] != 12 || dst[12] != 128) || effect == 3 && (dst[0] != 0 || dst[48] != 176) {
			t.Fatal(effect, dst)
		}
	}
}
func TestDedicatedTimerOnlyUpdatesDueScreen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old := mainWindow
	oldStart, oldEnd := rotationStart, nextChange
	var err error
	mainWindow, err = createWindow(0x80, "STATIC", "", wsPopup, -18000, -18000, 150, 60, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		user.NewProc("DestroyWindow").Call(mainWindow)
		mainWindow = old
		rotationStart, nextChange = oldStart, oldEnd
	}()
	displayPolicy = displayBook{Devices: map[string]displayRule{"screenA": {Minutes: 1}, "screenB": {Minutes: 4}}}
	p, err := newPlaylist(current)
	if err != nil {
		t.Fatal(err)
	}
	p.shown = photoSet{p.queue[0], p.queue[1]}
	p.queue = p.queue[2:]
	wall = p
	first := slices.Clone(p.shown)
	now := time.Now()
	if err = armDisplayTimer(now, true); err != nil {
		t.Fatal(err)
	}
	if !nextChange.Equal(now.Add(time.Minute)) {
		t.Fatal(nextChange)
	}
	calls := 0
	applyGroup = func(_ []monitor, set []string) error {
		calls++
		if set[0] == first[0] || set[1] != first[1] {
			t.Fatal("unexpected display changed", set)
		}
		return nil
	}
	if err = advanceDueDisplays(now.Add(time.Minute)); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
	if !displayDue["screenB"].Equal(now.Add(4*time.Minute)) || !displayDue["screenA"].Equal(now.Add(2*time.Minute)) {
		t.Fatal(displayDue)
	}
	if err = p.lock(0); err != nil {
		t.Fatal(err)
	}
	if err = advanceDueDisplays(now.Add(2 * time.Minute)); err != nil || calls != 1 {
		t.Fatal("changed locked screen", err, calls)
	}
}
func TestDisplayDraftValidation(t *testing.T) {
	for _, v := range []string{"", "-1", "1441", "abc"} {
		if _, err := (displayDraft{minutes: v}).rule(); err == nil {
			t.Fatal(v)
		}
	}
	if _, err := (displayDraft{folder: "relative", minutes: "0"}).rule(); err == nil {
		t.Fatal("relative folder")
	}
	if r, err := (displayDraft{minutes: "1440"}).rule(); err != nil || r.Minutes != 1440 {
		t.Fatal(r, err)
	}
}
func TestHubControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	desk.selected = 0
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowHubTest"
	if err := register(cls, hubProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	for _, page := range []uintptr{idWelcome, idHelp, idAppearance, hubDaylight, idDisplaySettings, hubSettings} {
		h, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, hubWidth, hubHeight, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		setupHub(h, page)
		user.NewProc("ShowWindow").Call(h, 4)
		if hub.page != page || hub.window != h {
			t.Fatal(page)
		}
		switch page {
		case idWelcome:
			if editText(hub.folder) != current.Directories[0] {
				t.Fatal("wrong wizard directory")
			}
		case hubDaylight:
			if ticked(sunControls.sync) {
				t.Fatal("OS theme editing must be opt-in")
			}
		case idAppearance:
			setSelection(hub.language, 2)
			if e := hubSave(); e != nil {
				t.Fatal(e)
			}
			var saved appearanceSettings
			if err := readJSON("appearance.json", &saved); err != nil || saved.Language != 2 {
				t.Fatal(saved, err)
			}
		case idDisplaySettings:
			switchTo := func(i int) { setSelection(hub.device, i); send(h, wmCommand, hubDisplays|1<<16, hub.device) }
			switchTo(0)
			setText(hub.minutes, "9999")
			switchTo(1)
			setText(hub.minutes, "17")
			if saveDisplayHub() == nil {
				t.Fatal("accepted out of range minutes")
			}
			if selected(hub.device) != 0 || editText(hub.minutes) != "9999" || len(displayPolicy.Devices) != 0 {
				t.Fatal("lost invalid draft or partially applied")
			}
			setText(hub.minutes, "9")
			switchTo(1)
			if editText(hub.minutes) != "17" {
				t.Fatal("lost second draft")
			}
			displays.screens[0].id = "replacement"
			if saveDisplayHub() == nil {
				t.Fatal("accepted stale monitor")
			}
			displays.screens[0].id = "screenA"
			displayPolicy.Devices = map[string]displayRule{"offline": {Minutes: 3}}
			if err := saveDisplayHub(); err != nil {
				t.Fatal(err)
			}
			var saved displayBook
			if err := readJSON("displays.json", &saved); err != nil || saved.Devices["screenA"].Minutes != 9 || saved.Devices["screenB"].Minutes != 17 || saved.Devices["offline"].Minutes != 3 {
				t.Fatal(saved, err)
			}
		}
		user.NewProc("DestroyWindow").Call(h)
		if hub.window != 0 {
			t.Fatal("hub left open")
		}
	}
}
