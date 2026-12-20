package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Written only after the previous generation has been copied. App versions
// share one data directory, including when a user rolls back to an older build.
type backupMarker struct {
	Version string
	Folder  string
}

func prepareProfile(base string) error {
	if err := snapshotBeforeUpgrade(base, productVersion); err != nil {
		logEvent(base, "ERROR", "upgrade.snapshot.failed")
		return fmt.Errorf("无法备份旧版配置，已停止升级。请检查数据目录的写入权限和可用空间。\n%w", err)
	}
	restored, err := restoreDamaged(base)
	if err != nil {
		logEvent(base, "WARN", "recovery.failed")
		return fmt.Errorf("无法恢复配置，已保留原文件。\n%w", err)
	}
	if len(restored) > 0 {
		loadWarning = "已从备份恢复配置。异常文件已保留。"
	}
	return nil
}

func snapshotBeforeUpgrade(base, version string) error {
	marker := filepath.Join(base, "snapshot-version.json")
	var saved backupMarker
	b, err := privacyReadFile(marker)
	if err == nil && json.Unmarshal(b, &saved) == nil && saved.Version == version {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	next := backupMarker{Version: version}
	// No directory traversal. Pictures, model files, databases and logs stay out.
	names := []string{"settings.json", "preferences.json", "rules.json", "appearance.json", "displays.json", "playback.json", "daylight.json", "jobs.json", "media.json", "albums.json", "daily.json", "recycle.json", "ai-settings.json", "taste.json", "health.json", "journal.json", "resources.json", "portrait.json", "sensitive.json"}
	var raw, folder string
	for _, name := range names {
		for _, suffix := range []string{"", ".bak"} {
			src := filepath.Join(base, name+suffix)
			st, e := os.Lstat(src)
			if errors.Is(e, os.ErrNotExist) {
				continue
			}
			if e != nil {
				return e
			}
			if !st.Mode().IsRegular() {
				return fmt.Errorf("配置文件类型异常 %s", name)
			}
			if raw == "" {
				dir := filepath.Join(base, "Backups")
				if e = os.MkdirAll(dir, 0700); e != nil {
					return e
				}
				folder, e = os.MkdirTemp(dir, time.Now().Format("20060102-150405")+"-before-"+version+"-")
				if e != nil {
					return e
				}
				raw = filepath.Join(folder, "original")
				if e = os.Mkdir(raw, 0700); e != nil {
					return e
				}
				next.Folder = filepath.Base(folder)
			}
			if e = copySnapshotFile(src, filepath.Join(raw, name+suffix)); e != nil {
				return e
			}
		}
	}
	if raw != "" {
		// Only offer a normal import when the saved profile is valid. Preserve
		// damaged JSON verbatim for diagnosis, never replace it with defaults.
		profile, ok, e := snapshotProfile(raw)
		if e != nil {
			return e
		}
		if ok {
			if e = atomicJSON(filepath.Join(folder, "profile.json"), profile); e != nil {
				return e
			}
		}
	}
	return atomicJSON(marker, next)
}

func copySnapshotFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	return errors.Join(err, out.Close())
}

func snapshotProfile(raw string) (backup, bool, error) {
	p := backup{Version: 1}
	for _, name := range []string{"settings.json", "preferences.json", "rules.json"} {
		file := filepath.Join(raw, name)
		b, err := privacyReadFile(file)
		if errors.Is(err, os.ErrNotExist) {
			if name == "settings.json" {
				return p, false, nil
			}
			continue
		}
		if err != nil {
			return p, false, err
		}
		if !validConfig(name, b) {
			b, err = privacyReadFile(file + ".bak")
			if errors.Is(err, os.ErrNotExist) {
				return p, false, nil
			}
			if err != nil {
				return p, false, err
			}
			if !validConfig(name, b) {
				return p, false, nil
			}
		}
		switch name {
		case "settings.json":
			p.Settings, err = decodeSettings(b)
		case "preferences.json":
			err = json.Unmarshal(b, &p.Preferences)
		case "rules.json":
			p.Rules = b
		}
		if err != nil {
			return p, false, err
		}
	}
	return p, p.validate() == nil, nil
}

func latestProfileBackup(base string) string {
	var saved backupMarker
	data, err := privacyReadFile(filepath.Join(base, "snapshot-version.json"))
	if err != nil || json.Unmarshal(data, &saved) != nil || !filepath.IsLocal(saved.Folder) || filepath.Base(saved.Folder) != saved.Folder || !strings.Contains(saved.Folder, "-before-") {
		return ""
	}
	file := filepath.Join(base, "Backups", saved.Folder, "profile.json")
	if st, e := os.Stat(file); e == nil && st.Mode().IsRegular() {
		return file
	}
	return ""
}
