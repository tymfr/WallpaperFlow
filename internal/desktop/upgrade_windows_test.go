package desktop

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestUpgradeLegacyProfile(t *testing.T) {
	deskSession(t)
	old := struct {
		Directory string
		Minutes   int
		Hotkeys   shortcuts
	}{current.Directories[0], 9, shortcuts{Next: shortcut{2, 'G'}, Previous: shortcut{2, 'H'}}}
	legacy, err := json.Marshal(old)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(dataPath("settings.json"), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	prefs = preferences{Favorites: []string{filepath.Join(old.Directory, "壁纸.png")}, Opacity: 87}
	if err = prefs.save(); err != nil {
		t.Fatal(err)
	}
	if err = atomicJSON(dataPath("rules.json"), defaultRules()); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"jobs.json", "albums.json", "playback.json", "outside.json", "photo.png"} {
		if err = os.WriteFile(dataPath(name), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = prepareProfile(appBase); err != nil {
		t.Fatal(err)
	}
	profile := latestProfileBackup(appBase)
	raw := filepath.Join(filepath.Dir(profile), "original")
	for _, name := range []string{"settings.json", "preferences.json", "rules.json", "jobs.json", "albums.json", "playback.json"} {
		live, e := os.ReadFile(dataPath(name))
		snapshot, e2 := os.ReadFile(filepath.Join(raw, name))
		if e != nil || e2 != nil || !bytes.Equal(live, snapshot) {
			t.Fatal(name, e, e2)
		}
	}
	for _, name := range []string{"outside.json", "photo.png"} {
		if _, err := os.Stat(filepath.Join(raw, name)); !os.IsNotExist(err) {
			t.Fatal("unexpected backup", name)
		}
	}
	b, err := os.ReadFile(profile)
	var p backup
	if err != nil || json.Unmarshal(b, &p) != nil || p.validate() != nil {
		t.Fatal(err, string(b))
	}
	if !reflect.DeepEqual(p.Preferences, prefs) || p.Settings.Minutes != 9 || p.Settings.Hotkeys != old.Hotkeys || p.Settings.Directories[0] != old.Directory || len(p.Rules) == 0 {
		t.Fatal(p)
	}
	// Round-trip via the actual persistence path without registering global keys.
	target := t.TempDir()
	if err = p.write(target); err != nil {
		t.Fatal(err)
	}
	cfg, err := os.ReadFile(filepath.Join(target, "settings.json"))
	if err != nil || !validConfig("settings.json", cfg) {
		t.Fatal(err)
	}
	if err = current.save(); err != nil {
		t.Fatal(err)
	}
	if err = prepareProfile(appBase); err != nil || latestProfileBackup(appBase) != profile {
		t.Fatal("duplicate backup", err)
	}
	if err = snapshotBeforeUpgrade(appBase, "test-next-"+productVersion); err != nil || latestProfileBackup(appBase) == profile {
		t.Fatal("version change", err)
	}
	if b, err = os.ReadFile(filepath.Join(raw, "settings.json")); err != nil || !bytes.Equal(b, legacy) {
		t.Fatal("previous generation overwritten")
	}
}

func TestUpgradeRecoversBeforeSettings(t *testing.T) {
	deskSession(t)
	current.Minutes = 19
	if err := current.save(); err != nil {
		t.Fatal(err)
	}
	current.Minutes = 20
	if err := current.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath("settings.json"), []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareProfile(appBase); err != nil {
		t.Fatal(err)
	}
	s, err := readSettings()
	if err != nil || s.Minutes != 19 || loadWarning == "" {
		t.Fatal(s, loadWarning, err)
	}
	profile := latestProfileBackup(appBase)
	if b, err := os.ReadFile(filepath.Join(filepath.Dir(profile), "original", "settings.json")); err != nil || string(b) != "truncated" {
		t.Fatal("lost damaged original", err)
	}
}

func TestUpgradeFailureAndFreshProfile(t *testing.T) {
	deskSession(t)
	if err := snapshotBeforeUpgrade(appBase, "1.0.0-beta.1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dataPath("Backups")); !os.IsNotExist(err) {
		t.Fatal("unnecessary backup on empty profile")
	}
	if err := current.save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dataPath("Backups"), []byte("occupied"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := prepareProfile(appBase); err == nil {
		t.Fatal("advanced past backup failure")
	}
	var m backupMarker
	if err := readJSON("snapshot-version.json", &m); err != nil || m.Version != "1.0.0-beta.1" {
		t.Fatal(m, err)
	}
	if s, err := readSettings(); err != nil || !reflect.DeepEqual(s, current) {
		t.Fatal("original changed", err)
	}
	if err := os.Remove(dataPath("Backups")); err != nil {
		t.Fatal(err)
	}
	if err := prepareProfile(appBase); err != nil || latestProfileBackup(appBase) == "" {
		t.Fatal("retry", err)
	}
	if err := atomicJSON(dataPath("snapshot-version.json"), backupMarker{Version: productVersion, Folder: "../other-before-name"}); err != nil || latestProfileBackup(appBase) != "" {
		t.Fatal("accepted external backup folder", err)
	}
}
