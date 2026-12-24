package desktop

import (
	"bytes"
	"encoding/base64"
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"photo-rotator/internal/assets"
)

func TestAssetNativeIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	journalFixtures(t, 13)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if e := register(assetClass, assetProc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
		t.Fatal(e)
	}
	assetRegistered = true
	h, e := createWindow(0x08000080, assetClass, title, wsPopup|0x02000000, -18000, -18000, assetW, assetH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupAssets(h, map[string]assets.Mark{})
	defer closeAssetCenter()
	u := assetUI
	user.NewProc("ShowWindow").Call(h, 4)
	waitPhotoLibrary(t, func() bool { u.poll(); return u.result == nil })
	if len(u.matches) != 19 || u.bytes <= 0 {
		t.Fatal(len(u.matches), u.bytes)
	}
	send(h, wmCommand, assetNext, 0)
	if u.page != 1 {
		t.Fatal("page")
	}
	send(h, wmCommand, assetPrevious, 0)
	x, ok := u.current()
	if !ok {
		t.Fatal("no selection")
	}
	before, err := os.ReadFile(x.path)
	if err != nil {
		t.Fatal(err)
	}
	setSelection(u.stars, 5)
	setSelection(u.color, 3)
	send(h, wmCommand, assetSave, 0)
	var marks map[string]assets.Mark
	if err = readJSON(assetBookFile, &marks); err != nil || marks[x.digest] != (assets.Mark{Stars: 5, Color: 3}) {
		t.Fatal(err, marks, u.notice)
	}
	// An update from a different window must survive the panel's next save.
	latest, err := starRatings()
	if err != nil {
		t.Fatal(err)
	}
	other := strings.Repeat("a", 64)
	latest[other] = assets.Mark{Stars: 4}
	if err = atomicJSON(dataPath(assetBookFile), latest); err != nil {
		t.Fatal(err)
	}
	if err = u.action(assetSave); err != nil {
		t.Fatal(err)
	}
	if marks, err = starRatings(); err != nil || marks[other].Stars != 4 {
		t.Fatal("lost rating", err)
	}
	send(h, wmCommand, assetWrite, 0)
	side := assetSidecarPaths(x.path)[0]
	b, e := os.ReadFile(side)
	if e != nil || !assets.Owned(b) {
		t.Fatal(e, u.notice)
	}
	setSelection(u.stars, 2)
	send(h, wmCommand, assetSave, 0)
	send(h, wmCommand, assetRead, 0)
	if selected(u.stars) != 5 {
		t.Fatal(u.notice)
	}
	foreign := bytes.Replace(b, []byte("rdf:about"), []byte(`xmlns:test="urn:a" test:foo="other" rdf:about`), 1)
	if err = os.WriteFile(side, foreign, 0600); err != nil {
		t.Fatal(err)
	}
	if err = u.action(assetWrite); err == nil {
		t.Fatal("clobbered foreign sidecar")
	}
	after, e := os.ReadFile(side)
	if e != nil || !bytes.Equal(foreign, after) {
		t.Fatal("foreign data loss")
	}
	original, e := os.ReadFile(x.path)
	if e != nil || !bytes.Equal(original, before) {
		t.Fatal("original altered")
	}
	setSelection(u.filter, 3)
	u.search()
	if len(u.matches) != 1 {
		t.Fatal("star filter", len(u.matches))
	}
	waitPhotoLibrary(t, func() bool { u.tick(); return u.thumbs.get(x.thumb) != nil })
	user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
	if dest := os.Getenv("WF_ASSETS_PREVIEW"); dest != "" {
		setSelection(u.filter, 0)
		setText(u.query, ".jpg")
		u.search()
		first, _ := u.current()
		waitPhotoLibrary(t, func() bool { u.tick(); return u.thumbs.get(first.thumb) != nil })
		user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
		prior := mainWindow
		mainWindow = h
		defer func() { mainWindow = prior }()
		capturePlayer(t, filepath.Join(dest, "asset-center.png"), assetW, assetH)
	}
	plan.Safe = true
	send(h, wmTimer, 1, 0)
	if assetCenterWindow() != 0 {
		t.Fatal("privacy transition")
	}
}
func TestAssetWIC(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	tok, e := initGraphics()
	if e != nil {
		t.Fatal(e)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(tok)
	for _, ext := range []string{"CR3", "nef", "arw", "DNG", "Heic", "heif", "Avif", "WEBP"} {
		if !assetFormat("a."+ext) || !photoFile("a."+ext) {
			t.Fatal(ext)
		}
	}
	dir := t.TempDir()
	// Route by extension, decode by actual content. This exercises the native
	// WIC conversion even on CI runners without optional Store extensions.
	p := catTestPNG(t, dir, "camera.dng", 64, 48, color.RGBA{22, 115, 174, 255})
	b, e := renderOpen(p, true)
	if e != nil {
		t.Fatal(e)
	}
	raw, e := b.pixels(nil)
	b.close()
	if e != nil || b.size != (renderSize{64, 48}) || !bytes.Equal(raw[:4], []byte{174, 115, 22, 255}) {
		t.Fatal(e, b.size)
	}
	r, e := catBuild(dir, catFile{path: p})
	if e != nil || r.Width != 64 || r.Height != 48 || r.Thumb == "" || r.Broken {
		t.Fatal(e, r)
	}
	s := renderService{dir: dir}
	out, e := s.prepare(renderJob{paths: photoSet{p}, opt: RenderOptions{Mode: "native", Brightness: 100}}, false)
	if e != nil || len(out) != 1 || out[0] == p || filepath.Ext(out[0]) != ".jpg" {
		t.Fatal(out, e)
	}
	if err := os.WriteFile(p, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := renderOpen(p, true); err == nil || !strings.Contains(err.Error(), "WIC") {
		t.Fatal("codec error expected", err)
	}
}
func TestAssetWebP(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	tok, e := initGraphics()
	if e != nil {
		t.Fatal(e)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(tok)
	raw, err := base64.StdEncoding.DecodeString("UklGRiIAAABXRUJQVlA4IBYAAAAwAQCdASoBAAEADsD+JaQAA3AAAAAA")
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "pixel.webp")
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	b, err := renderOpen(file, true)
	if err != nil {
		// On Server the WIC proxy may be registered even when the Store
		// decoder is absent. Check only the two codec availability errors.
		msg := err.Error()
		unavailable := strings.Contains(msg, "WIC 0x88982F50") || strings.Contains(msg, "WIC 0x88982F8B")
		if !unavailable || os.Getenv("WF_REQUIRE_WEBP") == "1" {
			t.Fatal(err)
		}
		if !strings.Contains(msg, "WebP") || b.h != 0 {
			t.Fatal("missing decoder guidance or leaked bitmap", msg)
		}
		after, readErr := os.ReadFile(file)
		if readErr != nil || !bytes.Equal(after, raw) {
			t.Fatal("input changed on codec failure", readErr)
		}
		t.Log("WebP codec unavailable, verified the error and source preservation", msg)
		return
	}
	defer b.close()
	if b.size != (renderSize{1, 1}) {
		t.Fatal(b.size)
	}
}
