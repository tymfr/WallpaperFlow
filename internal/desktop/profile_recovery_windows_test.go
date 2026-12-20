//go:build recoverycheck

package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"runtime"
	"slices"
	"testing"

	"golang.org/x/sys/windows"
)

// Drive the real import, rollback and reload paths using private Win32
// controls. Neither profile enables system shortcuts or starts playback.
func TestProfileImportWithLockedSettings(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	previousMain, previousList, previousMinutes := mainWindow, folderList, timeEdit
	previousMini, previousKeys := miniExtra, keysProblem
	previousSafe, previousRestore, previousLock := safeKeyAvailable, restoreKeyAvailable, lockKeyAvailable
	defer func() {
		mainWindow, folderList, timeEdit = previousMain, previousList, previousMinutes
		miniExtra, keysProblem = previousMini, previousKeys
		safeKeyAvailable, restoreKeyAvailable, lockKeyAvailable = previousSafe, previousRestore, previousLock
	}()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	host, err := createWindow(0x08000080, "STATIC", "", wsPopup, -18000, -18000, 480, 240, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mainWindow = host
	defer user.NewProc("DestroyWindow").Call(host)
	folderList = control("LISTBOX", "", 0x10000, 5, 5, 350, 120, idFolders)
	timeEdit = control("EDIT", "5", 0x10000, 5, 140, 80, 28, 0)
	current.Minutes = 5
	current.Hotkeys = shortcuts{Disabled: true}
	folders = slices.Clone(current.Directories)
	refillFolders(0)
	prefs = preferences{Safety: true, Brightness: 84, Fit: "smart", Light: true}
	rules := defaultRules()
	if err = atomicJSON(dataPath("rules.json"), rules); err != nil {
		t.Fatal(err)
	}
	local := makeBackup()
	if err = local.write(appBase); err != nil {
		t.Fatal(err)
	}
	if err = automationInit(appBase); err != nil {
		t.Fatal(err)
	}
	if err = prepareProfile(appBase); err != nil {
		t.Fatal(err)
	}
	snapshot := latestProfileBackup(appBase)
	if snapshot == "" {
		t.Fatal("no usable backup")
	}

	remote := local
	remote.Settings.Minutes = 23
	remote.Settings.Directories = []string{t.TempDir(), t.TempDir()}
	favorite := curationFixture(t, remote.Settings.Directories[0], "远山 🌄.png", 17)
	excluded := curationFixture(t, remote.Settings.Directories[1], "云海 🌌.png", 33)
	remote.Preferences = preferences{Favorites: []string{favorite}, Excluded: []string{excluded}, Brightness: 56, Fit: "fill", Opacity: 90}
	remoteRules := rules
	remoteRules.Scenes[0].Name = "远程工作"
	remote.Rules, err = json.Marshal(remoteRules)
	if err != nil {
		t.Fatal(err)
	}
	share := t.TempDir()
	if err = shareProfile(share, "", remote); err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(share)
	if err != nil || len(files) != 1 || files[0].Name() != "WallpaperFlow-profile.json" {
		t.Fatal("unexpected files shared", files, err)
	}
	loaded, err := publishedProfile(share)
	if err != nil {
		t.Fatal(err)
	}
	staged := dataPath("sync-preview.json")
	if err = atomicJSON(staged, loaded.Details); err != nil {
		t.Fatal(err)
	}

	assertProfile := func(want backup, scene string) {
		t.Helper()
		stored, e := readSettings()
		var savedPrefs preferences
		if e != nil || !reflect.DeepEqual(stored, want.Settings) || !reflect.DeepEqual(current, want.Settings) {
			t.Fatal("settings mismatch", e)
		}
		if e = readJSON("preferences.json", &savedPrefs); e != nil || !reflect.DeepEqual(savedPrefs, want.Preferences) || !reflect.DeepEqual(prefs, want.Preferences) {
			t.Fatal("preference mismatch", e)
		}
		if !privateMode() || !prefs.Safety {
			t.Fatal("import disabled current privacy mode")
		}
		if autoEngine.rules.Scenes[0].Name != scene {
			t.Fatal("scene not restored in memory")
		}
		var diskRules automationRules
		if e = readJSON("rules.json", &diskRules); e != nil || !reflect.DeepEqual(diskRules, autoEngine.rules) {
			t.Fatal("scene database mismatch", e)
		}
		if editText(timeEdit) != fmt.Sprint(want.Settings.Minutes) || int(send(folderList, 0x18b, 0, 0)) != len(want.Settings.Directories) || !slices.Equal(folders, want.Settings.Directories) {
			t.Fatal("controls out of sync")
		}
	}
	assertProfile(local, "工作")
	// Fail the last file replacement after the other two have been written.
	locked, err := windows.CreateFile(wide(dataPath("settings.json")), windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = importBackup(staged)
	if closeErr := windows.CloseHandle(locked); closeErr != nil {
		t.Fatal(closeErr)
	}
	if err == nil || (!errors.Is(err, windows.ERROR_SHARING_VIOLATION) && !errors.Is(err, windows.ERROR_ACCESS_DENIED)) {
		t.Fatalf("did not reach lock conflict: %v", err)
	}
	assertProfile(local, "工作")
	t.Log("locked final settings file: earlier preferences and scenes rolled back; UI unchanged")

	if err = importBackup(staged); err != nil {
		t.Fatal(err)
	}
	remote.Preferences.Safety = true
	assertProfile(remote, "远程工作")
	var before backup
	if err = readJSON("before-import.json", &before); err != nil {
		t.Fatal(err)
	}
	priorDigest, e := profileDigest(before)
	wantDigest, e2 := profileDigest(local)
	if e != nil || e2 != nil || priorDigest != wantDigest {
		t.Fatal("rollback copy mismatch")
	}
	if err = importBackup(snapshot); err != nil {
		t.Fatal(err)
	}
	assertProfile(local, "工作")
	if err = importBackup(dataPath("before-import.json")); err != nil {
		t.Fatal(err)
	}
	assertProfile(remote, "远程工作")
	t.Log("successful retry, upgrade snapshot restore and undo verified with privacy mode held")
}
