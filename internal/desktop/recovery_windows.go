package desktop

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const logMax = 256 << 10

var logLock sync.Mutex

// Diagnostics contain event codes, never paths, raw errors, picture data
// or user-entered strings. Keep at most three small log generations.
func logEvent(base, level, code string) {
	if base == "" || (level != "INFO" && level != "WARN" && level != "ERROR") || len(code) > 80 || strings.Trim(code, "abcdefghijklmnopqrstuvwxyz0123456789_.-") != "" {
		return
	}
	logLock.Lock()
	defer logLock.Unlock()
	dir := filepath.Join(base, "logs")
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	path := filepath.Join(dir, "events.log")
	if info, e := os.Stat(path); e == nil && info.Size() >= logMax {
		_ = os.Rename(path+".1", path+".2")
		_ = os.Rename(path, path+".1")
	}
	f, e := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if e != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, time.Now().UTC().Format(time.RFC3339), level, code)
}

func diagnosticArchive(base string, w io.Writer) error {
	total, curated := catalogStats()
	z := zip.NewWriter(w)
	add := func(name string, data []byte) error {
		dst, err := z.Create(name)
		if err != nil {
			return err
		}
		_, err = dst.Write(data)
		return err
	}
	body := struct {
		Version, Platform, Runtime, Resources  string
		Screens, Directories, Indexed, Curated int
		Paused, Private                        bool
	}{productVersion, runtime.GOOS + "/" + runtime.GOARCH, runtime.Version(), resourceSummary(), len(displays.screens), len(current.Directories), total, curated, paused, privateMode()}
	report, err := json.MarshalIndent(body, "", "  ")
	if err != nil {
		return err
	}
	if err = add("summary.json", report); err != nil {
		return err
	}
	for _, name := range []string{"events.log", "events.log.1", "events.log.2"} {
		path := filepath.Join(base, "logs", name)
		f, e := os.Open(path)
		if errors.Is(e, os.ErrNotExist) {
			continue
		}
		if e != nil {
			return e
		}
		data, e := io.ReadAll(io.LimitReader(f, logMax+256))
		f.Close()
		if e != nil {
			return e
		}
		var safe bytes.Buffer
		for _, line := range strings.Split(string(data), "\n") {
			fields := strings.Fields(line)
			if len(fields) != 3 || len(fields[2]) > 80 || strings.Trim(fields[2], "abcdefghijklmnopqrstuvwxyz0123456789_.-") != "" {
				continue
			}
			if _, err := time.Parse(time.RFC3339, fields[0]); err != nil {
				continue
			}
			if fields[1] != "INFO" && fields[1] != "WARN" && fields[1] != "ERROR" {
				continue
			}
			fmt.Fprintln(&safe, strings.Join(fields, " "))
		}
		if err = add(name, safe.Bytes()); err != nil {
			return err
		}
	}
	return z.Close()
}
func exportDiagnostics(base string) (string, error) {
	dir := filepath.Join(base, "Reports")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "WallpaperFlow-"+time.Now().Format("20060102-150405")+"-*.zip")
	if err != nil {
		return "", err
	}
	err = diagnosticArchive(base, f)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

func recoverable(name string) bool {
	switch name {
	case "settings.json", "preferences.json", "rules.json", "appearance.json", "displays.json", "playback.json":
		return true
	}
	return false
}
func validConfig(name string, b []byte) bool {
	v := bytes.TrimSpace(b)
	if len(v) == 0 || v[0] != '{' || !json.Valid(v) {
		return false
	}
	switch name {
	case "settings.json":
		var a struct {
			settings
			Directory string
		}
		if json.Unmarshal(b, &a) != nil {
			return false
		}
		if len(a.Directories) == 0 && a.Directory != "" {
			a.Directories = []string{a.Directory}
		}
		return a.validate() == nil && validateKeys(a.Hotkeys.effective()) == nil
	case "preferences.json":
		var p preferences
		return json.Unmarshal(b, &p) == nil && p.validate() == nil
	case "rules.json":
		return automationValidate(b) == nil
	case "appearance.json":
		var a appearanceSettings
		return json.Unmarshal(b, &a) == nil && a.Theme >= 0 && a.Theme <= 3 && a.Language >= 0 && a.Language < 3
	case "displays.json":
		var d displayBook
		if json.Unmarshal(b, &d) != nil || d.Mode < 0 || d.Mode > 4 {
			return false
		}
		for _, r := range d.Devices {
			if r.Minutes < 0 || r.Minutes > 1440 || r.Directory != "" && !filepath.IsAbs(r.Directory) {
				return false
			}
		}
		return true
	case "playback.json":
		var p playbackState
		return json.Unmarshal(b, &p) == nil
	}
	return false
}

func retainConfig(path string) error {
	name := filepath.Base(path)
	if !recoverable(name) {
		return nil
	}
	data, e := privacyReadFile(path)
	if errors.Is(e, os.ErrNotExist) {
		return nil
	}
	if e != nil {
		return e
	}
	if !validConfig(name, data) {
		return nil
	}
	// Preserve the previous valid generation without introducing a second
	// per-frame copy of the potentially large playback history.
	shadow := path + ".bak"
	f, e := os.CreateTemp(filepath.Dir(path), ".snapshot-*")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if e = f.Close(); e != nil {
		return e
	}
	if e = os.Remove(tmp); e != nil {
		return e
	}
	if e = os.Link(path, tmp); e != nil {
		if e = writePrivateBytes(tmp, data, false); e != nil {
			return e
		}
	}
	return os.Rename(tmp, shadow)
}
func restoreDamaged(base string) ([]string, error) {
	var restored []string
	for _, name := range []string{"settings.json", "preferences.json", "rules.json", "appearance.json", "displays.json", "playback.json"} {
		path := filepath.Join(base, name)
		data, err := privacyReadFile(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return restored, err
		}
		if validConfig(name, data) {
			continue
		}
		shadow, e := privacyReadFile(path + ".bak")
		if e != nil || !validConfig(name, shadow) {
			continue
		}
		tmp, e := os.CreateTemp(base, name+".invalid-*")
		if e != nil {
			return restored, e
		}
		encoded, encErr := privateEncode(data)
		if encErr != nil {
			tmp.Close()
			return restored, encErr
		}
		_, e = tmp.Write(encoded)
		if closeErr := tmp.Close(); e == nil {
			e = closeErr
		}
		if e != nil {
			return restored, e
		}
		if name == "preferences.json" {
			var p preferences
			if err = json.Unmarshal(shadow, &p); err != nil {
				return restored, err
			}
			p.Safety = true
			err = atomicJSON(path, p)
		} else {
			err = atomicJSON(path, json.RawMessage(shadow))
		}
		if err != nil {
			return restored, err
		}
		restored = append(restored, name)
		logEvent(base, "WARN", "recovery."+name)
	}
	return restored, nil
}

type sharedProfile struct {
	Digest  string
	Details backup
}

func profileDigest(b backup) (string, error) {
	if err := b.validate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), nil
}
func publishedProfile(dir string) (sharedProfile, error) {
	var p sharedProfile
	data, err := privacyReadFile(filepath.Join(dir, "WallpaperFlow-profile.json"))
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal(data, &p); err != nil {
		return p, err
	}
	if d, e := profileDigest(p.Details); e != nil || d != p.Digest {
		return p, errors.New("共享配置校验失败。")
	}
	return p, nil
}
func profilePath(dir string) string { return filepath.Join(dir, "WallpaperFlow-profile.json") }
func shareProfile(dir string, confirmed string, b backup) error {
	if localProtection.Load() {
		return errors.New("隐私保护已禁用配置外发。")
	}
	digest, err := profileDigest(b)
	if err != nil {
		return err
	}
	prior, e := publishedProfile(dir)
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return e
	}
	if prior.Digest != confirmed {
		return errors.New("共享配置已被其他设备更改，请重新核对。")
	}
	if prior.Digest == digest {
		return nil
	}
	if prior.Digest != "" {
		if err = atomicJSON(filepath.Join(dir, "WallpaperFlow-profile.previous.json"), prior); err != nil {
			return err
		}
	}
	return atomicJSON(profilePath(dir), sharedProfile{Digest: digest, Details: b})
}
