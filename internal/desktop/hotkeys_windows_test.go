package desktop

import (
	"os"
	"runtime"
	"testing"
)

func TestKeyChoices(t *testing.T) {
	k := shortcuts{}.effective()
	if k.Next != (shortcut{10, 'N'}) || k.Previous != (shortcut{10, 'P'}) {
		t.Fatal(k)
	}
	if !k.Next.reservedDefault() || !k.Previous.reservedDefault() {
		t.Fatal("missing compatibility handling")
	}
	k.Previous = k.Next
	if validateKeys(k) == nil {
		t.Fatal("accepted duplicate")
	}
	if (shortcut{modAlt, 'N'}).reservedDefault() || (shortcut{10, 'X'}).reservedDefault() {
		t.Fatal("unexpected compatibility handling")
	}
	for _, m := range modifiers {
		for _, key := range primaryKeys {
			if !(shortcut{m.value, key.value}).supported() {
				t.Fatal(m, key)
			}
		}
	}
}

func TestKeyDialog(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !advanced.registered {
		if err := register(advancedClass, advancedProc, whiteBrush); err != nil {
			t.Fatal(err)
		}
		advanced.registered = true
	}
	hwnd, err := createWindow(0x80, advancedClass, "", wsPopup, -18000, -18000, 530, 542, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(hwnd)
	initAdvancedControls(hwnd)
	user.NewProc("ShowWindow").Call(hwnd, 4)
	defaults := shortcuts{}.effective()
	customized := defaults.full()
	customized.Left = shortcut{7, 0x77}
	customized.Lock = shortcut{7, 0x78}
	loadKeyChoices(customized)
	advanced.extra[5].selectKey(shortcut{7, 0x79})
	if got, p := selectedKeys(); got != customized || p != (shortcut{7, 0x79}) {
		t.Fatal("round trip", got, p)
	}
	for i := range 8 {
		list := append(customized.list(), shortcut{7, 0x79})
		list[i] = list[(i+1)%8]
		if validateBindings(list) == nil {
			t.Fatal("duplicate", i)
		}
	}
	loadKeyChoices(defaults)
	if advanced.next.read() != defaults.Next || advanced.prev.read() != defaults.Previous {
		t.Fatal("incorrect defaults")
	}
	if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
		oldWindow := mainWindow
		mainWindow = hwnd
		defer func() { mainWindow = oldWindow }()
		capturePlayer(t, "advanced.png", 530, 542)
	}
	custom := shortcuts{Next: shortcut{3, 'D'}, Previous: shortcut{6, 0x73}, Disabled: true}
	loadKeyChoices(custom)
	if advanced.next.read() != custom.Next || advanced.prev.read() != custom.Previous || send(advanced.enable, 0xf0, 0, 0) != 0 {
		t.Fatal("incorrect custom values")
	}
	send(hwnd, wmCommand, advDefault, 0)
	if advanced.next.read() != defaults.Next || advanced.prev.read() != defaults.Previous || send(advanced.enable, 0xf0, 0, 0) != 1 {
		t.Fatal("restore failed")
	}
}

func TestKeyService(t *testing.T) {
	if os.Getenv("PHOTO_ROTATOR_CHECK_KEYS") != "1" {
		t.Skip("opt-in global shortcut lifecycle check")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("LOCALAPPDATA", t.TempDir())
	original := current
	defer func() { stopKeys(); current = original }()
	current = settings{Directories: []string{defaultDir}, Minutes: 5}
	register := user.NewProc("RegisterHotKey")
	unregister := user.NewProc("UnregisterHotKey")
	const testID = 1234
	free := func(k shortcut) bool {
		ok, _, _ := register.Call(0, testID, uintptr(k.Modifiers), uintptr(k.Key))
		if ok != 0 {
			unregister.Call(0, testID)
		}
		return ok != 0
	}
	custom := shortcuts{Next: shortcut{7, 0x79}, Previous: shortcut{7, 0x7a}}
	if !free(custom.Next) || !free(custom.Previous) {
		t.Skip("temporary keys not available")
	}
	if err := startKeys(current.Hotkeys); err != nil {
		t.Fatal(err)
	}
	t.Log("defaults running, compatibility active", keysRunning.compat)
	if err := saveKeys(custom); err != nil {
		t.Fatal(err)
	}
	if free(custom.Next) || free(custom.Previous) {
		t.Fatal("failed to reserve both bindings")
	}
	if got, err := readSettings(); err != nil || got.Hotkeys != custom {
		t.Fatal(got, err)
	}
	block := shortcut{7, 0x78}
	ok, _, _ := register.Call(0, testID+1, uintptr(block.Modifiers), uintptr(block.Key))
	if ok == 0 {
		t.Fatal("unable to simulate conflict")
	}
	defer unregister.Call(0, testID+1)
	if err := saveKeys(shortcuts{Next: custom.Next, Previous: block}); err == nil || free(custom.Next) || free(custom.Previous) {
		t.Fatal("did not roll back conflicting change")
	}
	if err := saveKeys(shortcuts{Disabled: true}); err != nil || keysRunning.thread != 0 || !free(custom.Next) || !free(custom.Previous) {
		t.Fatal("disable failed", err)
	}
	if err := startKeys(custom); err != nil {
		t.Fatal(err)
	}
	stopKeys()
	if !free(custom.Next) || !free(custom.Previous) {
		t.Fatal("hotkeys not released")
	}
}
