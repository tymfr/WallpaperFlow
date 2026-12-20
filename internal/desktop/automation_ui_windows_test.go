package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestAutomationWindowsProbes(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !ruleProcessRunning(filepath.Base(exe)) {
		t.Fatal("running application wasn't detected")
	}
	_ = projectingDisplay()
	_, _ = foregroundRuleApp()
	orig := autoEngine
	defer func() { autoEngine = orig }()
	autoEngine = ruleEngine{rules: defaultRules()}
	autoEngine.rules.PauseRunning = filepath.Base(exe)
	autoEngine.rules.SafeProject = true
	deadline := time.Now().Add(4 * time.Second)
	for !automationPoll(2).Paused {
		if time.Now().After(deadline) {
			t.Fatal("async process signal missing")
		}
		time.Sleep(10 * time.Millisecond)
	}
	autoEngine.rules.PauseRunning = ""
	autoEngine.rules.SafeProject = false
	if automationPoll(2).Paused {
		t.Fatal("stale signal applied after disable")
	}
}

func TestAutomationDialogRoundTrip(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dir := t.TempDir()
	oldEngine, oldUI := autoEngine, autoUI
	defer func() { autoEngine, autoUI = oldEngine, oldUI }()
	autoUI = autoDialog{}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const name = "RotatorTestAutomationRules"
	if err := register(name, automationProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0x80, name, "", wsPopup|0x02000000, -18000, -18000, autoWidth, autoHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	if err = automationInit(dir); err != nil {
		t.Fatal(err)
	}
	u := &autoUI
	u.build(h)
	user.NewProc("ShowWindow").Call(h, 4)
	if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
		original := mainWindow
		mainWindow = h
		defer func() { mainWindow = original }()
		for i := 0; i < 3; i++ {
			send(h, wmCommand, autoTab+uintptr(i), 0)
			capturePlayer(t, "automation-"+strconv.Itoa(i)+".png", autoWidth, autoHeight)
		}
		send(h, wmCommand, autoTab, 0)
	}
	if u.page != 0 || ruleText(u.interval) != "30" {
		t.Fatal("default scene missing")
	}
	setText(u.interval, "invalid")
	send(h, wmCommand, autoChoose, 0)
	if u.draft.Mode != 0 {
		t.Fatal("accepted invalid interval")
	}
	setText(u.interval, "18")
	f1, f2 := t.TempDir(), t.TempDir()
	setText(u.dirs, f1+"; "+f2+"；"+f1)
	setText(u.brightness, "72")
	ruleCheck(u.flags[4], true)
	send(u.selectScene, 0x14e, 1, 0)
	send(h, wmCommand, autoEdit|1<<16, u.selectScene)
	if u.index != 1 || ruleText(u.interval) != "5" {
		t.Fatal("scene switch failed")
	}
	send(u.mode, 0x14e, 2, 0)
	send(h, wmCommand, autoMode|1<<16, u.mode)
	if u.index != 0 || ruleText(u.interval) != "18" || !ruleChecked(u.flags[4]) {
		t.Fatal("draft lost")
	}
	send(h, wmCommand, autoTab+1, 0)
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(u.interval); visible != 0 {
		t.Fatal("hidden tab control still visible")
	}
	ruleCheck(u.pause[0], true)
	send(h, wmCommand, autoTab+2, 0)
	ruleCheck(u.extra, true)
	setText(u.baseline, "2")
	if err = u.save(); err != nil {
		t.Fatal(err)
	}
	if err = automationInit(dir); err != nil {
		t.Fatal(err)
	}
	if !ruleChecked(u.extra) || !ruleChecked(u.pause[0]) {
		t.Fatal("not reloaded")
	}
	plan := autoEngine.rules.resolve(ruleInputs{Screens: 3})
	if !plan.Safe || !plan.Paused || !plan.Fade || plan.Minutes != 18 || plan.Brightness != 72 || !slices.Equal(plan.Dirs, []string{f1, f2}) {
		t.Fatal(plan)
	}
	setText(u.interval, "10")
	send(h, wmCommand, 2, 0)
	if automationWindow() != 0 || autoEngine.rules.Scenes[0].Minutes != 18 {
		t.Fatal("Cancel persisted changes")
	}
}
