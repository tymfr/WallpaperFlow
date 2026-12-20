package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestWelcomeDecision(t *testing.T) {
	for _, mode := range []string{"startup", "launch"} {
		if !firstLaunch(mode, os.ErrNotExist) || firstLaunch(mode, nil) || firstLaunch(mode, os.ErrPermission) {
			t.Fatal(mode)
		}
	}
	if firstLaunch("settings", os.ErrNotExist) {
		t.Fatal("screen saver configuration")
	}
	deskSession(t)
	for _, m := range []string{"0", "1", "5", "1440", "1441", "1.5", "-1", ""} {
		_, err := welcomeSettings(current.Directories, m, true, true)
		if (err == nil) != (m == "1" || m == "5" || m == "1440") {
			t.Error(m, err)
		}
	}
}

func TestWelcomeScan(t *testing.T) {
	deskSession(t)
	root := t.TempDir()
	nested := filepath.Join(root, "图库")
	recycle := filepath.Join(root, ".WallpaperFlow-Recycle")
	for _, d := range []string{nested, recycle} {
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
	}
	files, err := scanPhotos(current.Directories[0])
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	put := func(name string, p []byte) {
		if e := os.WriteFile(name, p, 0600); e != nil {
			t.Fatal(e)
		}
	}
	put(filepath.Join(recycle, "1.png"), data)
	put(filepath.Join(nested, "bad.jpg"), []byte("bad"))
	scan := func(limit int) welcomeResult {
		var r welcomeResult
		for r = range scanWelcome(context.Background(), []string{root, nested}, limit) {
		}
		if !r.done || !r.limited && !r.unreadable {
			t.Fatal("bad file not identified")
		}
		return r
	}
	if r := scan(10); len(r.photos) != 0 {
		t.Fatal(r.photos)
	}
	put(filepath.Join(nested, "1.png"), data)
	if r := scan(10); len(r.photos) != 1 || len(r.cover) != coverW*welcomeH*4 {
		t.Fatal("expected one preview", r.photos)
	}
	for i := 2; i <= 4; i++ {
		put(filepath.Join(nested, strconv.Itoa(i)+".png"), data)
	}
	if r := scan(2); len(r.photos) != 2 || !r.limited {
		t.Fatal(r.photos)
	}
	if r := scan(10); len(r.photos) != 4 {
		t.Fatal(r.photos)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for result := range scanWelcome(ctx, []string{root}, 10) {
		if len(result.photos) != 0 {
			t.Fatal("canceled scan published images")
		}
	}
}

func TestWelcomeNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	prior, oldKeys, oldMain, oldHub, oldAuto := needsSetup, keysDeferred, mainWindow, hub, autoStart
	oldStart, oldEnd := rotationStart, nextChange
	defer func() {
		needsSetup, keysDeferred, mainWindow, hub, autoStart = prior, oldKeys, oldMain, oldHub, oldAuto
		rotationStart, nextChange = oldStart, oldEnd
	}()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const panel = "WelcomePanelTest"
	const form = "WelcomeFormTest"
	if err := register(panel, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(h, msg, w, l)
	}, 0); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	initStyle()
	defer freeStyle()
	if err := register(form, hubProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	makeWindow := func(cls string, width, height int32) uintptr {
		h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, width, height, 0, 0)
		if e != nil {
			t.Fatal(e)
		}
		return h
	}
	mainWindow = makeWindow(panel, panelW, panelH)
	defer user.NewProc("DestroyWindow").Call(mainWindow)
	needsSetup, keysDeferred, autoStart = true, false, false
	current.Directories, folders = nil, nil
	buildControls()
	user.NewProc("ShowWindow").Call(mainWindow, 4)
	startServices("welcome")
	defer shutdownServices()
	if wall != nil || rotating() || catalogReady {
		t.Fatal("startup must wait for confirmation")
	}
	open := func() {
		h := makeWindow(form, welcomeW, welcomeH)
		setupHub(h, idWelcome)
		user.NewProc("ShowWindow").Call(h, 4)
	}
	defer func() {
		if welcomeOpen() {
			user.NewProc("DestroyWindow").Call(hub.window)
		}
	}()
	capture := func(name string) {
		if os.Getenv("WF_WELCOME_CAPTURE") != "1" {
			return
		}
		old := mainWindow
		defer func() { mainWindow = old }()
		mainWindow = hub.window
		capturePlayer(t, name, welcomeW, welcomeH)
	}
	wait := func() {
		until := time.Now().Add(15 * time.Second)
		for !wizard.result.done && time.Now().Before(until) {
			welcomeTick()
			time.Sleep(time.Millisecond * 8)
		}
		if !wizard.result.done {
			t.Fatal("scan timeout")
		}
	}
	click := func(id uintptr) {
		t.Helper()
		if b := wizard.buttons[id]; b != 0 {
			send(b, 0xf5, 0, 0)
		} else {
			t.Fatal("missing control", id)
		}
	}
	appearance.Theme = 2
	updateTheme()
	open()
	if welcomeReady() || wizard.second || editText(hub.minutes) != "5" {
		t.Fatal("first step defaults")
	}
	capture("welcome-1.png")
	click(hubClose)
	if welcomeOpen() || appearance.Welcomed || rotating() {
		t.Fatal("skip completed onboarding")
	}
	open()
	click(welcomeExample)
	wait()
	if !welcomeReady() || len(wizard.result.photos) != 3 {
		t.Fatal("sample import", wizard.message, wizard.result.photos)
	}
	first := wizard.result.photos[0]
	click(hubApply)
	if !wizard.second || wizard.more {
		t.Fatal("second step")
	}
	capture("welcome-2.png")
	click(welcomePreset + 2)
	click(hubClose)
	if wizard.second || editText(hub.minutes) != "15" {
		t.Fatal("back lost schedule")
	}
	extra := photoLibrary(t, 2).Directories[0]
	welcomeAdd(extra, extra)
	if len(wizard.dirs) != 2 {
		t.Fatal(wizard.dirs)
	}
	click(welcomeUp)
	if wizard.dirs[0] != extra {
		t.Fatal(wizard.dirs)
	}
	click(welcomeRemove)
	wait()
	click(hubApply)
	setText(hub.minutes, "1441")
	if welcomeReady() {
		t.Fatal("invalid interval")
	}
	setText(hub.minutes, "7")
	send(hub.window, wmClose, 0, 0)
	if appearance.Welcomed || rotating() || welcomeOpen() {
		t.Fatal("closing must not complete setup")
	}
	if _, err := os.Stat(dataPath("settings.json")); !os.IsNotExist(err) {
		t.Fatal("saved early")
	}
	open()
	wait()
	if !wizard.second || editText(hub.minutes) != "7" || wizard.result.photos[0] != first {
		t.Fatal("draft restoration")
	}
	click(welcomeMore)
	if os.Getenv("WF_WELCOME_CAPTURE") == "1" {
		appearance.Language = 2
		appearance.Theme = 1
		updateTheme()
		send(hub.window, wmClose, 0, 0)
		open()
		wait()
		click(welcomeMore)
		capture(filepath.Join(t.TempDir(), "english.png"))
		send(hub.window, wmClose, 0, 0)
		appearance.Language = 0
		open()
		wait()
		click(welcomeMore)
	}
	if !wizard.more || !ticked(hub.split) || !ticked(hub.independent) || ticked(hub.auto) {
		t.Fatal("option defaults")
	}
	plan.Paused = true
	click(hubApply)
	if !welcomeOpen() || !needsSetup || rotating() {
		t.Fatal("scene pause ignored")
	}
	plan.Paused = false
	applyGroup = func([]monitor, []string) error { return errors.New("test failure") }
	click(hubApply)
	if !welcomeOpen() || !needsSetup || appearance.Welcomed || rotating() || wizard.message == "" {
		t.Fatal("false success", wizard.message)
	}
	if _, err := os.Stat(dataPath("settings.json")); !os.IsNotExist(err) {
		t.Fatal("failed profile persisted")
	}
	var groups []photoSet
	applyGroup = func(_ []monitor, paths []string) error { groups = append(groups, slices.Clone(paths)); return nil }
	click(hubApply)
	if welcomeOpen() || needsSetup || !appearance.Welcomed || !rotating() || !catalogReady || len(groups) != 1 {
		t.Fatal("start", wizard.message, status, len(groups))
	}
	if len(wall.shown) != 2 || wall.shown[0] != first || wall.shown[0] == wall.shown[1] || len(wall.pending) != 2 || nextChange.Sub(rotationStart) != 7*time.Minute {
		t.Fatal(wall.shown, wall.pending)
	}
	if s, e := readSettings(); e != nil || s.Minutes != 7 || s.SharedDesktops || s.Mirror || len(s.Directories) != 1 {
		t.Fatal(s, e)
	}
	if _, e := os.Stat(dataPath(welcomeDraftFile)); !os.IsNotExist(e) {
		t.Fatal("stale draft")
	}
	pending := slices.Clone(wall.pending)
	if e := advanceDueDisplays(nextChange); e != nil || len(groups) != 2 || !slices.Equal(pending, wall.shown) {
		t.Fatal("scheduled change", e, groups)
	}
	open()
	welcomeAdd(extra)
	send(hub.window, wmClose, 0, 0)
	if len(current.Directories) != 1 || !rotating() || len(groups) != 2 {
		t.Fatal("cancel changed an existing session")
	}
}

func TestWelcomeMonitorChanges(t *testing.T) {
	deskSession(t)
	photos, err := scanPhotos(current.Directories[0])
	if err != nil {
		t.Fatal(err)
	}
	screens := append(slices.Clone(displays.screens), monitor{"screenC", rect{900, 0, 1320, 300}})
	for n := 1; n <= 3; n++ {
		displays.screens = screens[:n]
		p, e := welcomePlaylist(photos[:3])
		if e != nil {
			t.Fatal(e)
		}
		if len(uniquePaths(p.shown)) != n || len(uniquePaths(p.pending)) != n || p.shown[0] != photos[0] || slices.Equal(p.shown, p.pending) {
			t.Fatal(n, p.shown, p.pending)
		}
	}
	if e := os.Remove(photos[0]); e != nil {
		t.Fatal(e)
	}
	if _, err = welcomePlaylist(photos[:3]); err == nil {
		t.Fatal("deleted image was accepted")
	}
}
