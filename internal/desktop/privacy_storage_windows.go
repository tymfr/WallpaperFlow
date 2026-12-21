package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"
)

const privateHeader = "WF-DPAPI-1\n"

var localProtection atomic.Bool
var errLocalOnly = errors.New("隐私保护已阻止网络、同步或链接路径，请使用普通本地文件夹。")
var errPrivateData = errors.New("无法解密本机数据。请使用原 Windows 账户，原文件已保留。")

// Use the current user's DPAPI scope. No passphrases, recovery keys or
// device identifiers leave the machine. Keep plaintext out of temporary files.
func localCrypt(b []byte, wrap bool) ([]byte, error) {
	if len(b) == 0 || uint64(len(b)) > 1<<31 {
		return nil, errPrivateData
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	var err error
	if wrap {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil, 1, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil, 1, &out)
	}
	runtime.KeepAlive(b)
	if err != nil || out.Data == nil {
		return nil, errPrivateData
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	raw := unsafe.Slice(out.Data, int(out.Size))
	result := slices.Clone(raw)
	clear(raw)
	return result, nil
}
func protectLocal(b []byte) ([]byte, error)   { return localCrypt(b, true) }
func unprotectLocal(b []byte) ([]byte, error) { return localCrypt(b, false) }

const privateRemoteAttributes = windows.FILE_ATTRIBUTE_REPARSE_POINT | windows.FILE_ATTRIBUTE_OFFLINE | 0x00400000 | 0x00040000

// Only for a child enumerated by WalkDir after its parent passed privacyLocalPath.
// Use the attributes returned by FindNextFile, without opening a placeholder.
func privacyLocalEntry(d os.DirEntry) bool {
	if !d.Type().IsRegular() {
		return false
	}
	info, err := d.Info()
	if err != nil {
		return false
	}
	data, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && data.FileAttributes&privateRemoteAttributes == 0
}

func privacyLocalPath(path string) bool {
	if len(path) < 3 || path[1] != ':' || !filepath.IsAbs(path) || strings.ContainsAny(path[2:], ":\x00") || strings.HasPrefix(path, "\\") {
		return false
	}
	p := filepath.Clean(path)
	drive := windows.GetDriveType(wide(p[:3]))
	if drive != 2 && drive != 3 && drive != 6 {
		return false
	}
	for _, key := range []string{"OneDrive", "OneDriveConsumer", "OneDriveCommercial", "Dropbox", "GoogleDrive"} {
		if root := os.Getenv(key); root != "" && pathUnder(p, []string{root}) {
			return false
		}
	}
	for _, s := range strings.Split(strings.ToLower(p[3:]), "\\") {
		if s == "onedrive" || strings.HasPrefix(s, "onedrive - ") || s == "dropbox" || s == "google drive" || s == "icloudphotos" || s == "iclouddrive" || s == "坚果云" {
			return false
		}
	}
	// Inspect each ancestor from the drive down so even resolving a junction
	// cannot cause an SMB connection or hydrate an online-only placeholder.
	for i := 3; i <= len(p); i++ {
		if i < len(p) && p[i] != '\\' {
			continue
		}
		if i == 3 {
			continue
		}
		a, e := windows.GetFileAttributes(wide(p[:i]))
		if e != nil {
			return errors.Is(e, windows.ERROR_FILE_NOT_FOUND) || errors.Is(e, windows.ERROR_PATH_NOT_FOUND)
		}
		if a&privateRemoteAttributes != 0 {
			return false
		}
	}
	return true
}
func privateInput(path string) error {
	if localProtection.Load() && !privacyLocalPath(path) {
		return errLocalOnly
	}
	return nil
}
func privacyReadFile(path string) ([]byte, error) {
	if err := privateInput(path); err != nil {
		return nil, err
	}
	b, e := os.ReadFile(path)
	if e != nil || !bytes.HasPrefix(b, []byte(privateHeader)) {
		return b, e
	}
	return unprotectLocal(b[len(privateHeader):])
}
func privateEncode(b []byte) ([]byte, error) {
	if !localProtection.Load() {
		return b, nil
	}
	cipher, e := protectLocal(b)
	if e != nil {
		return nil, e
	}
	return append([]byte(privateHeader), cipher...), nil
}
func writePrivateBytes(path string, b []byte, retain bool) error {
	if path == "" {
		return errors.New("没有可用的配置目录。")
	}
	if e := privateInput(path); e != nil {
		return e
	}
	encoded, e := privateEncode(b)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(filepath.Dir(path), "rotator-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(encoded); e == nil {
		e = f.Sync()
	}
	if ce := f.Close(); e == nil {
		e = ce
	}
	if e != nil {
		return e
	}
	if retain {
		if e = retainConfig(path); e != nil {
			return e
		}
	}
	return os.Rename(f.Name(), path)
}

func migrateProfileFile(path string) error {
	if !privacyLocalPath(path) {
		return errLocalOnly
	}
	st, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	if !st.Mode().IsRegular() || st.Size() > 128<<20 {
		return errors.New("配置文件异常。")
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	if bytes.HasPrefix(raw, []byte(privateHeader)) {
		_, e = unprotectLocal(raw[len(privateHeader):])
		return e
	}
	if len(raw) == 0 {
		return nil
	}
	return writePrivateBytes(path, raw, false)
}

// Restrict migration to known app-owned files and generated snapshots.
// Never rewrite originals, arbitrary files or user-created export directories.
func privacyBoot(base string) error {
	if !privacyLocalPath(base) {
		return errLocalOnly
	}
	localProtection.Store(true)
	if e := os.MkdirAll(base, 0700); e != nil {
		return e
	}
	names := append(slices.Clone(archiveFiles), viewerPositionFile, "playback.json", "jobs.json", "daily.json", "recycle.json", "welcome-draft.json", "theme-restore.json", "pending-restore.json", pendingIndex, ticketFile, "sync-preview.json", "before-import.json", "maintenance.json", "snapshot-version.json", "privacy.json", "privacy-audit.json", "contour.json")
	for _, name := range names {
		for _, suffix := range []string{"", ".bak"} {
			if e := migrateProfileFile(filepath.Join(base, name+suffix)); e != nil {
				return e
			}
		}
	}
	if e := privacyResetOnStart(base); e != nil {
		return e
	}
	for _, n := range archiveList(base) {
		if e := migrateProfileFile(filepath.Join(archiveRoot(base), n)); e != nil {
			return e
		}
	}
	return nil
}

func vaultQueue(q savedQueue) savedQueue {
	clean := func(p string) bool { return !vaultHidden(p) }
	safe := func(set photoSet) bool {
		for _, p := range set {
			if !clean(p) {
				return false
			}
		}
		return true
	}
	if !safe(q.Shown) {
		q.Shown = nil
		q.Locks = nil
	}
	if !safe(q.Pending) {
		q.Pending = nil
	}
	groups := func(src []photoSet) []photoSet {
		for _, set := range src {
			if !safe(set) {
				return slices.DeleteFunc(slices.Clone(src), func(x photoSet) bool { return !safe(x) })
			}
		}
		return src
	}
	q.Future = groups(q.Future)
	q.Forward = groups(q.Forward)
	q.History = groups(q.History)
	for _, v := range q.Queue {
		if !clean(v) {
			q.Queue = slices.DeleteFunc(slices.Clone(q.Queue), vaultHidden)
			break
		}
	}
	return q
}
func privateJSON(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return writePrivateBytes(path, append(b, '\n'), true)
}
