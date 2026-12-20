package desktop

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The index and unlock verifiers are always DPAPI protected. The encrypted
// copies additionally require the independent vault passphrase.
type vaultCredential struct{ Salt, Verify []byte }
type vaultRecord struct {
	ID, Source string
	Size       int64
}
type vaultData struct {
	Passport                            passportWrap
	Version                             int
	Access, Private                     vaultCredential
	Hello, Gallery, Idle, Session, Tray bool
	Key                                 shortcut
	Hidden                              []string
	Files                               []vaultRecord
	Attempts                            int
	RetryAfter                          int64
}
type vaultIndex struct {
	paths map[string]bool
	root  string
}

var vaultProtected atomic.Pointer[vaultIndex]
var vaultState struct {
	base                                        string
	cfg                                         vaultData
	locked, galleryAllowed, registered, session bool
	hwnd                                        uintptr
}

func vaultHidden(path string) bool {
	v := vaultProtected.Load()
	if v == nil || path == "" {
		return false
	}
	k := catKey(path)
	return v.paths[k] || k == v.root || strings.HasPrefix(k, v.root+string(filepath.Separator))
}
func vaultEnabled() bool { return len(vaultState.cfg.Access.Verify) > 0 }
func vaultLocked() bool  { return vaultState.locked }
func vaultBoot(base string) error {
	vaultStop()
	d := vaultData{Version: 1, Gallery: true, Idle: true, Session: true, Tray: true, Key: shortcut{modCtrl | modAlt, 'H'}}
	raw, err := os.ReadFile(filepath.Join(base, "vault-state.dat"))
	if err == nil {
		data, e := unprotectLocal(raw)
		if e != nil {
			return errors.New("无法在此 Windows 帐户中打开隐私设置。")
		}
		defer clear(data)
		if json.Unmarshal(data, &d) != nil || d.Version != 1 || !vaultCredentialValid(d.Access) || !vaultCredentialValid(d.Private) || !d.Key.supported() || len(d.Files) > 0 && len(d.Private.Verify) == 0 || len(d.Access.Verify) == 0 && (len(d.Hidden) > 0 || len(d.Files) > 0) {
			return errors.New("隐私索引无效，已停止载入图库。")
		}
		for _, rec := range d.Files {
			if !validVaultRecord(rec) {
				return errors.New("保险箱记录无效。")
			}
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	vaultState.base = base
	vaultPublish(d)
	vaultState.locked = vaultEnabled()
	return nil
}
func vaultCredentialValid(v vaultCredential) bool {
	return len(v.Salt) == 16 && len(v.Verify) == 32 || len(v.Salt) == 0 && len(v.Verify) == 0
}
func vaultPublish(d vaultData) {
	idx := &vaultIndex{map[string]bool{}, catKey(filepath.Join(vaultState.base, "PrivateVault"))}
	for _, p := range d.Hidden {
		idx.paths[catKey(p)] = true
	}
	for _, f := range d.Files {
		idx.paths[catKey(f.Source)] = true
	}
	vaultProtected.Store(idx)
	vaultState.cfg = d
}
func vaultSave(d vaultData) error {
	raw, e := json.Marshal(d)
	if e != nil {
		return e
	}
	defer clear(raw)
	sealed, e := protectLocal(raw)
	if e != nil {
		return e
	}
	if vaultState.base == "" {
		return errors.New("隐私设置目录不可用。")
	}
	if e = os.MkdirAll(vaultState.base, 0700); e != nil {
		return e
	}
	f, e := os.CreateTemp(vaultState.base, "vault-state-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(sealed); e == nil {
		e = f.Sync()
	}
	if e = errors.Join(e, f.Close()); e != nil {
		return e
	}
	if e = os.Rename(f.Name(), filepath.Join(vaultState.base, "vault-state.dat")); e != nil {
		return e
	}
	vaultPublish(d)
	return nil
}
func vaultStop() {
	closeVault()
	vaultUnregister()
	vaultState.cfg = vaultData{}
	vaultState.base = ""
	vaultState.locked = false
	vaultState.galleryAllowed = false
	vaultProtected.Store(nil)
}
func vaultPasswordValid(p []byte, private bool) bool {
	digits := len(p) >= 6 && len(p) <= 12
	for _, b := range p {
		digits = digits && b >= '0' && b <= '9'
	}
	return len(p) <= 512 && utf8.Valid(p) && (utf8.RuneCount(p) >= 8 || !private && digits)
}

var vaultBcrypt = windows.NewLazySystemDLL("bcrypt.dll")

// Windows CNG performs PBKDF2-HMAC-SHA256 on the supplied app credential.
// No Windows sign-in secret is read by this routine.
func vaultDerive(secret, salt []byte) ([]byte, error) {
	if len(secret) == 0 || len(secret) > 512 || len(salt) != 16 {
		return nil, errors.New("请输入访问密码。")
	}
	var alg uintptr
	status, _, _ := vaultBcrypt.NewProc("BCryptOpenAlgorithmProvider").Call(uintptr(unsafe.Pointer(&alg)), uintptr(unsafe.Pointer(wide("SHA256"))), 0, 8)
	if int32(status) < 0 {
		return nil, errors.New("无法初始化密码保护。")
	}
	defer vaultBcrypt.NewProc("BCryptCloseAlgorithmProvider").Call(alg, 0)
	out := make([]byte, 32)
	status, _, _ = vaultBcrypt.NewProc("BCryptDeriveKeyPBKDF2").Call(alg, uintptr(unsafe.Pointer(&secret[0])), uintptr(len(secret)), uintptr(unsafe.Pointer(&salt[0])), uintptr(len(salt)), 600000, uintptr(unsafe.Pointer(&out[0])), uintptr(len(out)), 0)
	runtime.KeepAlive(secret)
	runtime.KeepAlive(salt)
	if int32(status) < 0 {
		clear(out)
		return nil, errors.New("密码保护失败。")
	}
	return out, nil
}
func vaultCheck(key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("WallpaperFlow-vault-check-v1"))
	return mac.Sum(nil)
}
func vaultSetPassword(secret []byte, private bool) error {
	if !vaultPasswordValid(secret, private) {
		return errors.New("请设置至少 8 个字符的密码，应用也可使用 6 至 12 位数字 PIN。")
	}
	d := vaultState.cfg
	if private && (!vaultEnabled() || len(d.Private.Verify) > 0) || !private && vaultEnabled() {
		return errors.New("请先验证现有密码。")
	}
	if private {
		other, e := vaultDerive(secret, d.Access.Salt)
		if e != nil {
			return e
		}
		same := hmac.Equal(vaultCheck(other), d.Access.Verify)
		clear(other)
		if same {
			return errors.New("私密密码应与应用密码不同。")
		}
	}
	c := vaultCredential{Salt: make([]byte, 16)}
	if _, e := rand.Read(c.Salt); e != nil {
		return e
	}
	key, e := vaultDerive(secret, c.Salt)
	if e != nil {
		return e
	}
	defer clear(key)
	c.Verify = vaultCheck(key)
	if private {
		d.Private = c
	} else {
		d.Access = c
	}
	return vaultSave(d)
}
func vaultAuthenticate(secret []byte, private bool) ([]byte, error) {
	d := vaultState.cfg
	c := d.Access
	if private {
		c = d.Private
	}
	if time.Now().Unix() < d.RetryAfter {
		return nil, errors.New("连续验证失败，请稍后重试。")
	}
	key, e := vaultDerive(secret, c.Salt)
	if e != nil {
		return nil, e
	}
	if !hmac.Equal(vaultCheck(key), c.Verify) {
		clear(key)
		d.Attempts++
		if d.Attempts >= 5 {
			d.RetryAfter = time.Now().Add(time.Second * time.Duration(30<<min(6, d.Attempts-5))).Unix()
		}
		if e = vaultSave(d); e != nil {
			return nil, e
		}
		return nil, errors.New("验证失败，请重新输入。")
	}
	if d.Attempts > 0 {
		d.Attempts, d.RetryAfter = 0, 0
		if e = vaultSave(d); e != nil {
			clear(key)
			return nil, e
		}
	}
	return key, nil
}

const vaultMaxSize = 160 << 20

func validVaultRecord(rec vaultRecord) bool {
	_, err := hex.DecodeString(rec.ID)
	return err == nil && len(rec.ID) == 32 && rec.Size > 0 && rec.Size <= vaultMaxSize && filepath.IsAbs(rec.Source) && photoFile(rec.Source)
}
func vaultFile(record vaultRecord) string {
	return filepath.Join(vaultState.base, "PrivateVault", record.ID+".wfv")
}
func vaultCrypt(key []byte) (cipher.AEAD, error) {
	if len(key) != 32 {
		return nil, errors.New("请先验证私密密码。")
	}
	block, e := aes.NewCipher(key)
	if e != nil {
		return nil, e
	}
	return cipher.NewGCM(block)
}

func vaultEncrypt(path string, key []byte) (vaultRecord, error) {
	rec := vaultRecord{Source: path}
	if !privacyLocalPath(path) || !photoFile(path) || !filepath.IsAbs(path) {
		return rec, errors.New("请使用本地图片。")
	}
	info, e := os.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > vaultMaxSize {
		return rec, errors.New("请选择小于 160 MiB 的本地图片。")
	}
	rec.Size = info.Size()
	id := make([]byte, 16)
	if _, e = rand.Read(id); e != nil {
		return rec, e
	}
	rec.ID = hex.EncodeToString(id)
	box, e := vaultCrypt(key)
	if e != nil {
		return rec, e
	}
	src, e := os.Open(path)
	if e != nil {
		return rec, e
	}
	defer src.Close()
	dir := filepath.Dir(vaultFile(rec))
	if e = os.MkdirAll(dir, 0700); e != nil {
		return rec, e
	}
	if e = safeFolder(dir); e != nil {
		return rec, e
	}
	dst, e := os.OpenFile(vaultFile(rec), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return rec, e
	}
	ok := false
	defer func() {
		dst.Close()
		if !ok {
			_ = os.Remove(vaultFile(rec))
		}
	}()
	buf := make([]byte, 1<<20)
	defer clear(buf)
	for offset := int64(0); offset < rec.Size; {
		part := buf[:min(int64(len(buf)), rec.Size-offset)]
		if _, e = io.ReadFull(src, part); e != nil {
			return rec, e
		}
		nonce := make([]byte, box.NonceSize())
		if _, e = rand.Read(nonce); e != nil {
			return rec, e
		}
		if _, e = dst.Write(box.Seal(nonce, nonce, part, []byte(fmt.Sprintf("WF1/%s/%d/%d", rec.ID, rec.Size, offset)))); e != nil {
			return rec, e
		}
		offset += int64(len(part))
	}
	after, e := src.Stat()
	if e != nil || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return rec, errors.New("加密时原图已变化，请重试。")
	}
	if e = errors.Join(dst.Sync(), dst.Close()); e != nil {
		return rec, e
	}
	ok = true
	return rec, nil
}
func vaultDecrypt(rec vaultRecord, key []byte, dst io.Writer) error {
	if !validVaultRecord(rec) {
		return errors.New("保险箱记录无效。")
	}
	box, e := vaultCrypt(key)
	if e != nil {
		return e
	}
	path := vaultFile(rec)
	if e = safeFolder(filepath.Dir(path)); e != nil {
		return e
	}
	info, e := os.Lstat(path)
	size := rec.Size + int64(box.NonceSize()+box.Overhead())*((rec.Size+(1<<20)-1)/(1<<20))
	if e != nil || !info.Mode().IsRegular() || info.Size() != size {
		return errors.New("加密副本丢失或已损坏。")
	}
	src, e := os.Open(path)
	if e != nil {
		return e
	}
	defer src.Close()
	for offset := int64(0); offset < rec.Size; {
		n := min(int64(1<<20), rec.Size-offset)
		data := make([]byte, n+int64(box.NonceSize()+box.Overhead()))
		if _, e = io.ReadFull(src, data); e != nil {
			return e
		}
		plain, e := box.Open(nil, data[:box.NonceSize()], data[box.NonceSize():], []byte(fmt.Sprintf("WF1/%s/%d/%d", rec.ID, rec.Size, offset)))
		if e != nil {
			return errors.New("加密副本未通过完整性校验。")
		}
		_, e = dst.Write(plain)
		clear(plain)
		if e != nil {
			return e
		}
		offset += n
	}
	return nil
}
func vaultHide(paths []string) error { return vaultAdd(paths, false, nil) }
func vaultAdd(paths []string, seal bool, key []byte) error {
	if !vaultEnabled() {
		return errors.New("请先在隐私中心启用应用锁。")
	}
	if vaultLocked() || privateMode() {
		return errors.New("请先解锁应用并退出安全模式。")
	}
	d := vaultState.cfg
	d.Hidden = slices.Clone(d.Hidden)
	d.Files = slices.Clone(d.Files)
	old := len(d.Files)
	saved := false
	defer func() {
		if !saved {
			for _, f := range d.Files[old:] {
				_ = os.Remove(vaultFile(f))
			}
		}
	}()
	if seal && !hmac.Equal(vaultCheck(key), d.Private.Verify) {
		return errors.New("请先验证私密密码。")
	}
	for _, path := range uniquePaths(paths) {
		if !filepath.IsAbs(path) || !privacyLocalPath(path) || !photoFile(path) || strings.EqualFold(path, prefs.SafeImage) {
			return errors.New("仅支持本地图片，请先更换正在使用的安全壁纸。")
		}
		if seal {
			if slices.ContainsFunc(d.Files, func(f vaultRecord) bool { return strings.EqualFold(path, f.Source) }) {
				continue
			}
			f, e := vaultEncrypt(path, key)
			if e != nil {
				return e
			}
			d.Files = append(d.Files, f)
		}
		if pathIndex(d.Hidden, path) < 0 {
			d.Hidden = append(d.Hidden, path)
		}
	}
	if e := vaultSave(d); e != nil {
		return e
	}
	saved = true
	return vaultEvict(paths)
}
