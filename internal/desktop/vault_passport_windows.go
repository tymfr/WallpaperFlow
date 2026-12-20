package desktop

import (
	"crypto/hmac"
	"crypto/rand"
	"encoding/hex"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A second, optional envelope. The app password, DPAPI alone and a
// successful application-level Hello prompt cannot decrypt the private key.
// A distinct Passport key with mandatory per-use consent is required.
type passportWrap struct {
	ID     string
	Cipher []byte
}

var passportDLL = windows.NewLazySystemDLL("ncrypt.dll")

func passportName(id string) (string, error) {
	bytes, e := hex.DecodeString(id)
	if e != nil || len(bytes) != 16 {
		return "", helloUnavailable
	}
	user, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return "", helloUnavailable
	}
	return user.User.Sid.String() + "//WallpaperFlow//Private-" + id, nil
}
func passportSet(k uintptr, prop string, val uint32) bool {
	rc, _, _ := passportDLL.NewProc("NCryptSetProperty").Call(k, uintptr(unsafe.Pointer(wide(prop))), uintptr(unsafe.Pointer(&val)), 4, 0)
	return rc == 0
}
func passportGet(k uintptr, prop string) (uint32, bool) {
	var val, n uint32
	rc, _, _ := passportDLL.NewProc("NCryptGetProperty").Call(k, uintptr(unsafe.Pointer(wide(prop))), uintptr(unsafe.Pointer(&val)), 4, uintptr(unsafe.Pointer(&n)), 0)
	return val, rc == 0 && n == 4
}
func passportWithKey(owner uintptr, id string, create, drop bool, fn func(uintptr) error) error {
	name, e := passportName(id)
	if e != nil {
		return e
	}
	var provider, key uintptr
	open := passportDLL.NewProc("NCryptOpenStorageProvider")
	if open.Find() != nil {
		return helloUnavailable
	}
	rc, _, _ := open.Call(uintptr(unsafe.Pointer(&provider)), uintptr(unsafe.Pointer(wide("Microsoft Passport Key Storage Provider"))), 0)
	if rc != 0 || provider == 0 {
		return helloUnavailable
	}
	free := passportDLL.NewProc("NCryptFreeObject")
	defer free.Call(provider)
	if create {
		rc, _, _ = passportDLL.NewProc("NCryptCreatePersistedKey").Call(provider, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(wide("RSA"))), uintptr(unsafe.Pointer(wide(name))), 0, 0)
	} else {
		rc, _, _ = passportDLL.NewProc("NCryptOpenKey").Call(provider, uintptr(unsafe.Pointer(&key)), uintptr(unsafe.Pointer(wide(name))), 0, 0)
	}
	if rc != 0 || key == 0 {
		return helloUnavailable
	}
	remove := create || drop
	defer func() {
		if remove {
			if rc, _, _ := passportDLL.NewProc("NCryptDeleteKey").Call(key, 0); rc == 0 {
				return
			}
		}
		free.Call(key)
	}()
	if drop {
		return nil
	}
	if owner == 0 {
		return helloRejected
	}
	rc, _, _ = passportDLL.NewProc("NCryptSetProperty").Call(key, uintptr(unsafe.Pointer(wide("HWND Handle"))), uintptr(unsafe.Pointer(&owner)), unsafe.Sizeof(owner), 0)
	if rc != 0 {
		return helloUnavailable
	}
	if create {
		if !passportSet(key, "Length", 2048) || !passportSet(key, "Key Usage", 3) || !passportSet(key, "NgcCacheType", 1) {
			return helloUnavailable
		}
		rc, _, _ = passportDLL.NewProc("NCryptFinalizeKey").Call(key, 0)
		if rc != 0 {
			return helloUnavailable
		}
	}
	usage, ok := passportGet(key, "Key Usage")
	if !ok || usage&1 == 0 || usage&8 != 0 {
		return helloUnavailable
	}
	cache, ok := passportGet(key, "NgcCacheType")
	if !ok || cache != 1 {
		return helloUnavailable
	}
	if err := fn(key); err != nil {
		return err
	}
	remove = false
	return nil
}

// The 2048-bit key encrypts only the derived 32-byte vault key. Require
// the provider to request a new Windows gesture for every decryption.
func passportCrypt(k uintptr, data []byte, encrypt bool) ([]byte, error) {
	op := "NCryptDecrypt"
	size := 32
	if encrypt {
		op = "NCryptEncrypt"
		size = 256
	} else if !passportSet(k, "PinCacheIsGestureRequired", 1) {
		return nil, helloUnavailable
	}
	if encrypt && len(data) != 32 || !encrypt && len(data) != 256 {
		return nil, helloRejected
	}
	var n uint32
	buf := make([]byte, 256)
	defer clear(buf)
	rc, _, _ := passportDLL.NewProc(op).Call(k, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)), 2)
	runtime.KeepAlive(data)
	if rc != 0 || int(n) != size {
		return nil, helloRejected
	}
	return append([]byte(nil), buf[:n]...), nil
}
func passportKeyValid(c vaultCredential, key []byte) bool {
	return len(key) == 32 && hmac.Equal(vaultCheck(key), c.Verify)
}
func (d *vaultDialog) privateHello() error {
	if d.busy || d != vaultUI || vaultLocked() || privateMode() || d.window == 0 {
		return helloRejected
	}
	d.busy = true
	defer func() { d.busy = false }()
	cfg := vaultState.cfg
	same := func() bool {
		return d == vaultUI && !vaultLocked() && !privateMode() && hmac.Equal(cfg.Private.Verify, vaultState.cfg.Private.Verify) && cfg.Passport.ID == vaultState.cfg.Passport.ID
	}
	if d.page == vaultPrivate && cfg.Passport.ID != "" && d.confirm == 0 {
		var plain []byte
		e := passportWithKey(d.window, cfg.Passport.ID, false, false, func(k uintptr) error {
			var e error
			plain, e = passportCrypt(k, cfg.Passport.Cipher, false)
			return e
		})
		defer clear(plain)
		if e != nil {
			return e
		}
		if !same() || !passportKeyValid(cfg.Private, plain) {
			return helloRejected
		}
		return vaultPage(vaultFiles, plain)
	}
	if d.page != vaultFiles || !passportKeyValid(cfg.Private, d.unlocked) {
		return helloRejected
	}
	if cfg.Passport.ID != "" {
		old := cfg.Passport.ID
		cfg.Passport = passportWrap{}
		if e := vaultSave(cfg); e != nil {
			return e
		}
		_ = passportWithKey(d.window, old, false, true, nil)
		setText(d.privateButton, tr("启用 Hello"))
		return nil
	}
	if !albumConfirm(d.window, "允许使用本机 Windows Hello 打开私密相册？请保留独立私密密码，以便更换设备或 Hello 不可用时解锁。") || !same() {
		return helloRejected
	}
	var random [16]byte
	if _, e := rand.Read(random[:]); e != nil {
		return e
	}
	id := hex.EncodeToString(random[:])
	e := passportWithKey(d.window, id, true, false, func(k uintptr) error {
		if !same() {
			return helloRejected
		}
		wrapped, e := passportCrypt(k, d.unlocked, true)
		if e != nil {
			return e
		}
		plain, e := passportCrypt(k, wrapped, false)
		defer clear(plain)
		if e != nil || !same() || !passportKeyValid(cfg.Private, plain) {
			return helloRejected
		}
		next := vaultState.cfg
		next.Passport = passportWrap{id, wrapped}
		return vaultSave(next)
	})
	if e == nil && vaultUI == d {
		setText(d.privateButton, tr("停用 Hello"))
	}
	return e
}
