package desktop

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/netip"
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"photo-rotator/internal/lanshare"
)

func autoFixture(t *testing.T) lanConfig {
	privateTest(t)
	old, locked := lanAuto, vaultState.locked
	t.Cleanup(func() { lanAuto, vaultState.locked = old, locked })
	lanAuto, vaultState.locked = lanAutoState{}, false
	current.Directories = []string{t.TempDir()}
	return lanConfig{Auto: true, Dirs: slices.Clone(current.Directories), Code: lanshare.NewCode(), Address: "192.168.1.17", Adapter: "Ethernet", Subnet: "192.168.1.0/24"}
}
func TestLANAutoLoginPersistence(t *testing.T) {
	cfg := autoFixture(t)
	var login bool
	calls := 0
	save := func() error {
		return saveLANWith(cfg, func() bool { return login }, func(b bool) error { calls++; login = b; return nil })
	}
	if e := save(); e != nil || !login {
		t.Fatal(e, login)
	}
	if e := save(); e != nil || calls != 1 {
		t.Fatal(e, calls)
	}
	b, e := os.ReadFile(dataPath(lanSettings))
	if e != nil || bytes.Contains(b, []byte(cfg.Code)) {
		t.Fatal("missing or unprotected configuration", e)
	}
	for _, m := range []string{"startup", "launch", "settings", "welcome"} {
		initLANAuto(m)
		if lanAuto.cfg.Code != cfg.Code || lanAuto.paused != (m == "settings" || m == "welcome") {
			t.Fatal(m)
		}
	}
	cfg.Auto = false
	if e := save(); e != nil || calls != 1 || !login {
		t.Fatal("login item changed", e)
	}
	initLANAuto("startup")
	if lanAuto.cfg.Auto {
		t.Fatal("opt out did not persist")
	}
	if e := atomicJSON(dataPath(lanSettings), map[string]any{"Code": cfg.Code, "Dirs": cfg.Dirs, "Address": cfg.Address}); e != nil {
		t.Fatal(e)
	}
	initLANAuto("startup")
	if lanAuto.cfg.Auto {
		t.Fatal("legacy settings silently opted in")
	}
	cfg.Auto = true
	raw, _ := json.Marshal(cfg)
	if err := os.WriteFile(dataPath(lanSettings), raw, 0600); err != nil {
		t.Fatal(err)
	}
	initLANAuto("startup")
	if lanAuto.cfg.Auto {
		t.Fatal("plaintext import silently opted in")
	}
}
func TestLANAutoLoginRollback(t *testing.T) {
	cfg := autoFixture(t)
	if err := os.Mkdir(dataPath(lanSettings), 0700); err != nil {
		t.Fatal(err)
	}
	var changes []bool
	e := saveLANWith(cfg, func() bool { return false }, func(b bool) error { changes = append(changes, b); return nil })
	if e == nil || !slices.Equal(changes, []bool{true, false}) || lanAuto.cfg.Auto {
		t.Fatal("rollback", e, changes)
	}
}
func TestLANAutoRecovery(t *testing.T) {
	cfg := autoFixture(t)
	if e := atomicJSON(dataPath(lanSettings), cfg); e != nil {
		t.Fatal(e)
	}
	initLANAuto("startup")
	var available []lanshare.Binding
	attempts, probes := 0, 0
	now := time.Now()
	next := func(d int) {
		now = now.Add(time.Duration(d) * time.Second)
		lanAuto.resume(now, func() []lanshare.Binding { probes++; return available }, func(got lanConfig, p netip.Prefix) error {
			attempts++
			if got.Code != cfg.Code || !slices.Equal(got.Dirs, cfg.Dirs) || p.String() != "192.168.1.38/24" {
				t.Fatal("unexpected settings")
			}
			if attempts == 1 {
				return errors.New("temporary")
			}
			return nil
		})
	}
	next(0)
	if e := privacySave(privacyPolicy{Mode: 1, Days: 7}); e != nil {
		t.Fatal(e)
	}
	next(11)
	if probes != 0 || lanAuto.waiting != lanNeedPermission {
		t.Fatal("background permission")
	}
	if e := privacySave(privacyPolicy{Mode: 2, Days: 7, FileSync: true}); e != nil {
		t.Fatal(e)
	}
	vaultState.locked = true
	next(11)
	vaultState.locked = false
	prefs.Safety = true
	next(11)
	prefs.Safety = false
	if probes != 0 {
		t.Fatal("private session")
	}
	next(11)
	good := lanshare.Binding{Adapter: "Ethernet", Prefix: netip.MustParsePrefix("192.168.1.38/24")}
	available = []lanshare.Binding{{Adapter: "Other", Prefix: good.Prefix}, {Adapter: "Ethernet", Prefix: netip.MustParsePrefix("192.168.2.17/24")}}
	next(11)
	available = append(available, good, lanshare.Binding{Adapter: "Ethernet", Prefix: netip.MustParsePrefix("192.168.1.39/24")})
	next(11)
	p := netip.MustParsePrefix("192.168.1.17/24")
	if v, ok := cfg.pick(append(available, lanshare.Binding{Adapter: "Ethernet", Prefix: p})); !ok || p != v {
		t.Fatal("lost original address")
	}
	available = []lanshare.Binding{good}
	current.Directories = []string{t.TempDir()}
	next(11)
	if attempts != 0 {
		t.Fatal("connected to wrong network or directory")
	}
	current.Directories = append(current.Directories, cfg.Dirs...)
	next(11)
	next(11)
	if attempts != 1 || lanAuto.waiting == "" {
		t.Fatal("retry interval")
	}
	lanWake()
	next(0)
	if attempts != 2 || lanAuto.waiting != "" {
		t.Fatal("wake", lanAuto.waiting)
	}
	lanAuto.paused = true
	lanWake()
	next(100)
	if attempts != 2 {
		t.Fatal("pause lost")
	}
}
func TestLANAutoControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cfg := autoFixture(t)
	initStyle()
	defer freeStyle()
	defer closeLANShare()
	if err := openLANShare(); err != nil {
		t.Fatal(err)
	}
	setTick(lanForm.auto, true)
	send(lanForm.h, wmCommand, lanAutomatic, 0)
	if ticked(lanForm.auto) || lanForm.warning != lanNeedPermission {
		t.Fatal("no offline warning")
	}
	if err := atomicJSON(dataPath(lanSettings), cfg); err != nil {
		t.Fatal(err)
	}
	closeLANShare()
	initLANAuto("startup")
	if err := openLANShare(); err != nil {
		t.Fatal(err)
	}
	if !ticked(lanForm.auto) || editText(lanForm.buttons[lanStop]) != "暂停至重启" {
		t.Fatal("missing options")
	}
	send(lanForm.h, wmCommand, lanStop, 0)
	if !lanAuto.paused {
		t.Fatal("did not pause")
	}
	setTick(lanForm.auto, false)
	send(lanForm.h, wmCommand, lanAutomatic, 0)
	initLANAuto("startup")
	if lanAuto.cfg.Auto {
		t.Fatal("disable did not persist")
	}
}

func TestLANCodeWhileSharing(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cfg := autoFixture(t)
	initStyle()
	defer freeStyle()
	defer closeLANShare()
	lanAuto.cfg = cfg
	sharing = &lanJob{session: &lanshare.Session{}}
	defer func() { sharing = nil }()
	if err := openLANShare(); err != nil {
		t.Fatal(err)
	}
	u := &lanForm
	u.navigate(lanConnection)
	visible := func(h uintptr) bool { v, _, _ := user.NewProc("IsWindowVisible").Call(h); return v != 0 }
	for _, show := range []bool{false, true, false, true} {
		if ticked(u.show) != show {
			send(u.show, 0xf5, 0, 0)
		}
		lanRefresh()
		if visible(u.plain) != show || visible(u.code) == show || editText(u.codeField()) != cfg.Code || !u.readOnly {
			t.Fatal("code display state", show)
		}
		if (send(u.codeField(), 0xd2, 0, 0) == 0) != show || !show && editText(u.plain) != "" {
			t.Fatal("masking", show)
		}
		var copied string
		u.copyCode(func(h uintptr, s string, file bool) error {
			if h == u.h && !file {
				copied = s
			}
			return nil
		})
		if copied != cfg.Code {
			t.Fatal("copy lost code")
		}
	}
	sharing = nil
	lanRefresh()
	send(u.plain, 0xb1, 0, ^uintptr(0))
	send(u.plain, 0x102, 'A', 0)
	send(u.show, 0xf5, 0, 0)
	if editText(u.code) != "A" {
		t.Fatal("edit lost when hiding")
	}
}
