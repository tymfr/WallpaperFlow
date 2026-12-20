package desktop

import (
	"bytes"
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func vaultTestSetup(t *testing.T) []string {
	t.Helper()
	deskSession(t)
	if err := vaultBoot(appBase); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vaultStop)
	paths, e := scanPhotos(current.Directories[0])
	if e != nil {
		t.Fatal(e)
	}
	return paths
}

func TestVaultHelloInteropFactory(t *testing.T) {
	// No verification is requested. Never show a system login dialog in tests.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ro := helloClass.NewProc("RoInitialize")
	if ro.Find() != nil {
		t.Skip("WinRT unavailable")
	}
	hr, _, _ := ro.Call(1)
	if int32(hr) < 0 {
		t.Skip("WinRT unavailable on test thread")
	}
	defer helloClass.NewProc("RoUninitialize").Call()
	factory, e := helloFactory()
	if e != nil {
		t.Skip(e)
	}
	if factory == 0 {
		t.Fatal("missing activation factory")
	}
	helloMethod(factory, 2)
}

func TestVaultIdleThreshold(t *testing.T) {
	for _, last := range []uint32{0, 100000, ^uint32(0) - 7} {
		if vaultIdleDue(last+299999, last) || !vaultIdleDue(last+300000, last) {
			t.Fatal("idle boundary", last)
		}
	}
}

func TestVaultCNGAndAuthentication(t *testing.T) {
	vaultTestSetup(t)
	key, e := vaultDerive([]byte("test pass"), []byte("0123456789abcdef"))
	if e != nil || hex.EncodeToString(key) != "9d52809a6bd35f95c6992cbff1dc89eb08f393ad57387505db24fd2e91763738" {
		t.Fatal("PBKDF2-HMAC-SHA256", e)
	}
	if vaultLocked() || vaultEnabled() || vaultSetPassword([]byte("weak"), false) == nil {
		t.Fatal("initial lock")
	}
	access := []byte("847251")
	if e = vaultSetPassword(access, false); e != nil {
		t.Fatal(e)
	}
	if e = vaultSetPassword([]byte("847251"), true); e == nil {
		t.Fatal("weak vault password")
	}
	if e = vaultBoot(appBase); e != nil || !vaultLocked() || vaultGalleryAllowed() {
		t.Fatal("restart", e)
	}
	for i := 0; i < 5; i++ {
		if _, e = vaultAuthenticate([]byte("bad"), false); e == nil {
			t.Fatal("bad password")
		}
	}
	if e = vaultBoot(appBase); e != nil {
		t.Fatal(e)
	}
	if _, e = vaultAuthenticate(access, false); e == nil {
		t.Fatal("rate limit lost across restart")
	}
	vaultState.cfg.RetryAfter = time.Now().Unix() - 1
	if _, e = vaultAuthenticate(access, false); e != nil {
		t.Fatal(e)
	}
	if vaultState.cfg.Attempts != 0 {
		t.Fatal("valid access did not reset count")
	}
	if err := vaultHello(context.Background(), 0, "invalid handle"); err == nil {
		t.Fatal("Hello should fail closed")
	}
	if allow := (&vaultDialog{page: vaultUnlock}).authorize(true); allow == nil || !vaultLocked() {
		t.Fatal("Hello should require opt-in")
	}
}

func TestVaultEncryptedCopies(t *testing.T) {
	paths := vaultTestSetup(t)
	file := paths[0]
	pass := []byte("本地模拟保险箱测试")
	if vaultHide(paths[:1]) == nil {
		t.Fatal("hide without app lock")
	}
	if err := vaultSetPassword([]byte("unit app password"), false); err != nil {
		t.Fatal(err)
	}
	if err := vaultSetPassword([]byte("unit app password"), true); err == nil {
		t.Fatal("reused password")
	}
	if err := vaultSetPassword(pass, true); err != nil {
		t.Fatal(err)
	}
	key, err := vaultAuthenticate(pass, true)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	plain, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	plain = append(plain, bytes.Repeat([]byte{0xab}, (1<<20)+33)...)
	if e = os.WriteFile(file, plain, 0600); e != nil {
		t.Fatal(e)
	}
	if e = vaultAdd([]string{file, file}, true, key); e != nil {
		t.Fatal(e)
	}
	if len(vaultState.cfg.Files) != 1 || !vaultHidden(strings.ToUpper(file)) || allowed(file) {
		t.Fatal("hidden list")
	}
	rec := vaultState.cfg.Files[0]
	sealed, e := os.ReadFile(vaultFile(rec))
	if e != nil || bytes.Contains(sealed, plain[:50]) {
		t.Fatal("plaintext data", e)
	}
	state, e := os.ReadFile(dataPath("vault-state.dat"))
	if e != nil || bytes.Contains(state, pass) || bytes.Contains(state, []byte(file)) {
		t.Fatal("plaintext metadata", e)
	}
	raw, e := os.ReadFile(file)
	if e != nil || !bytes.Equal(raw, plain) {
		t.Fatal("source was modified", e)
	}
	public, e := scanPhotos(current.Directories[0])
	if e != nil || slices.Contains(public, file) || len(public) != len(paths)-1 {
		t.Fatal("scan leak", e)
	}
	if len(filterItems([]CatalogItem{{Path: file}}, 2, 0, "")) != 0 {
		t.Fatal("visible in gallery")
	}
	if e = vaultBoot(appBase); e != nil || !vaultHidden(file) || !vaultLocked() {
		t.Fatal("restart", e)
	}
	if e = vaultHide(paths[1:2]); e == nil {
		t.Fatal("bypassed lock")
	}
	wrong := make([]byte, 32)
	if e = vaultDecrypt(rec, wrong, &bytes.Buffer{}); e == nil {
		t.Fatal("accepted wrong vault key")
	}
	if e = os.Remove(file); e != nil {
		t.Fatal(e)
	} // our generated temporary fixture only
	dest := t.TempDir()
	if e = vaultExport(rec, key, dest); e != nil {
		t.Fatal(e)
	}
	if e = vaultExport(rec, key, dest); e == nil {
		t.Fatal("overwrote existing export")
	}
	out, e := os.ReadFile(filepath.Join(dest, filepath.Base(file)))
	if e != nil || !bytes.Equal(out, plain) {
		t.Fatal("recovery mismatch", e)
	}
	sealed[len(sealed)-1] ^= 1
	if e = os.WriteFile(vaultFile(rec), sealed, 0600); e != nil {
		t.Fatal(e)
	}
	dst := t.TempDir()
	if e = vaultExport(rec, key, dst); e == nil {
		t.Fatal("tampered encrypted file exported")
	}
	if content, e := os.ReadDir(dst); e != nil || len(content) > 0 {
		t.Fatal("partial plaintext remained", e)
	}
	state[0] ^= 1
	if e = os.WriteFile(dataPath("vault-state.dat"), state, 0600); e != nil {
		t.Fatal(e)
	}
	if e = vaultBoot(appBase); e == nil {
		t.Fatal("tampered state loaded")
	}
}

func TestVaultNativePrivacy(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	paths := vaultTestSetup(t)
	token, e := initGraphics()
	if e != nil {
		t.Fatal(e)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "VaultNativeFixture"
	if err := register(cls, vaultProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	show := func(page int, key []byte) {
		h, err := createWindow(0x08000080, cls, "test", wsPopup|0x02000000, -18000, -18000, 690, 472, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		setupVaultDialog(h, page, key)
		user.NewProc("ShowWindow").Call(h, 4)
	}
	defer closeVault()
	show(vaultManage, nil)
	setText(vaultUI.password, "912635")
	setText(vaultUI.confirm, "912635")
	secret := vaultEntry(vaultUI.password)
	if string(secret) != "912635" || editText(vaultUI.password) != "" {
		t.Fatal("input clear")
	}
	if e = vaultSetPassword(secret, false); e != nil {
		t.Fatal(e)
	}
	clear(secret)
	closeVault()
	show(vaultSettings, nil)
	if vaultUI.hotkey.read() != (shortcut{modCtrl | modAlt, 'H'}) || !ticked(vaultUI.auto) || !ticked(vaultUI.session) || !ticked(vaultUI.tray) || !ticked(vaultUI.gallery) {
		t.Fatal("default app lock settings")
	}
	if e = vaultUI.saveSettings(); e != nil {
		t.Fatal(e)
	}
	vaultUI.hotkey.selectKey(current.Hotkeys.effective().Next)
	if e = vaultUI.saveSettings(); e == nil || vaultState.cfg.Key != (shortcut{modCtrl | modAlt, 'H'}) {
		t.Fatal("shortcut conflict was allowed")
	}
	closeVault()
	if e = vaultSetPassword([]byte("test vault password"), true); e != nil {
		t.Fatal(e)
	}
	key, e := vaultAuthenticate([]byte("test vault password"), true)
	if e != nil {
		t.Fatal(e)
	}
	defer clear(key)
	if e = catalogStart(appBase, current.Directories); e != nil {
		t.Fatal(e)
	}
	defer catalogStop()
	catTestWait(t, 8, func(items []CatalogItem) bool { return len(items) == len(paths) && items[0].Thumb != "" })
	if e = vaultAdd(paths[:1], true, key); e != nil {
		t.Fatal(e)
	}
	if _, ok := catalogLookup(paths[0]); ok {
		t.Fatal("hidden catalog entry")
	}
	if len(catalogItems()) != len(paths)-1 {
		t.Fatal("wrong catalog count")
	}
	show(vaultFiles, key)
	if len(vaultUI.preview) != vaultPW*vaultPH*4 {
		t.Fatal("preview failure", editText(vaultUI.note))
	}
	copyKey := vaultUI.unlocked
	preview := vaultUI.preview
	oldMain, oldSession := mainWindow, artSessionLocked
	h, e := createWindow(0x08000080, "STATIC", "test", wsPopup, -18000, -18000, 10, 10, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	defer func() {
		mainWindow, artSessionLocked = oldMain, oldSession
		user.NewProc("DestroyWindow").Call(h)
	}()
	if !vaultPanelMessage(h, 0x2b1, 7, 0) || !artSessionLocked {
		t.Fatal("session lock")
	}
	if !vaultPanelMessage(h, 0x2b1, 8, 0) || artSessionLocked {
		t.Fatal("session unlock")
	}
	if !vaultLocked() || vaultWindow() != 0 || !bytes.Equal(copyKey, make([]byte, 32)) || !bytes.Equal(preview, make([]byte, len(preview))) {
		t.Fatal("lock cleanup")
	}
	if prefs.Safety {
		t.Fatal("ordinary lock changed wallpaper")
	}
	wall = &playlist{shown: photoSet{paths[1], paths[2]}}
	paused = false
	if !rotating() {
		t.Fatal("ordinary lock stopped public rotation")
	}
	oldImage := systemSafetyImage
	defer func() { services = false; systemSafetyImage = oldImage }()
	systemSafetyImage = func() string { return paths[2] }
	delivered := false
	applySafetyGroup = func(monitors []monitor, images []string) error {
		delivered = len(monitors) == 2 && len(images) == 1 && images[0] == paths[2]
		return nil
	}
	services = true
	if !vaultPanelMessage(h, 0x312, vaultKeyID, 0) || !privateMode() || rotating() || !delivered {
		t.Fatal("safety overlay", safetyError)
	}
}
