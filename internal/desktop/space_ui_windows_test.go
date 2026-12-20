package desktop

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"photo-rotator/internal/release"
	"photo-rotator/internal/spaces"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSpacesNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	old, prev := spaceSettings, spaceMood
	defer func() { spaceSettings, spaceMood = old, prev }()
	id := strings.Repeat("cd", 16)
	displays.desktop.id = id
	loadSpaces(appBase)
	if !spaceRegistered {
		if e := register(wsClass, spaceProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		spaceRegistered = true
	}
	h, e := centered(wsClass, "Space test", 836, 575, 0x02ca0000)
	if e != nil {
		t.Fatal(e)
	}
	setupSpaces(h)
	defer closeV4Windows()
	u := workspace
	dc, _, _ := user.NewProc("GetDC").Call(h)
	defer user.NewProc("ReleaseDC").Call(h, dc)
	for _, tab := range []uintptr{idOffline, idWorkbench, idSpaces} {
		u.show(tab)
		u.paint(dc)
	}
	for n, w := range u.controls {
		if w == 0 {
			t.Fatal(n)
		}
	}
	t.Log(u.graphics)
	setSelection(u.controls[wsScope], 1)
	u.loadProfile()
	setSelection(u.controls[wsMood], spaces.AfterDark)
	setText(u.controls[wsPeriod], "1500")
	if u.save(false) == nil {
		t.Fatal("invalid period")
	}
	setText(u.controls[wsPeriod], "11")
	if e = u.save(false); e != nil {
		t.Fatal(e)
	}
	loadSpaces(appBase)
	if spaceSettings.For(id).Minutes != 11 || spaceSettings.For("").Minutes != 0 {
		t.Fatal(spaceSettings)
	}
	var s sceneResult
	applySpace(&s, ruleInputs{Now: time.Now()}, id)
	if s.plan.Minutes != 11 || s.plan.Brightness != 62 {
		t.Fatal(s)
	}
	s.plan.Safe = true
	applySpace(&s, ruleInputs{}, id)
	if spaceMood != 0 {
		t.Fatal("safety overridden")
	}
	if e = u.save(true); e != nil {
		t.Fatal(e)
	}
	loadSpaces(appBase)
	if len(spaceSettings.Overrides) != 0 {
		t.Fatal("desktop override survived")
	}
}
func TestSpacesSnapshotAndMove(t *testing.T) {
	privateTest(t)
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	dir := current.Directories[0]
	original := filepath.Join(dir, "previous.png")
	moved := filepath.Join(dir, "relocated.png")
	key, old := catKey(moved), catKey(original)
	digest := strings.Repeat("a", 64)
	db, e := openCatDatabase(dataPath(snapshotDB))
	must(e)
	defer db.close()
	a := &catalogRow{Digest: digest, CatalogItem: CatalogItem{Path: original, Tags: []string{"blue"}}}
	b := &catalogRow{Digest: digest, CatalogItem: CatalogItem{Path: moved}}
	must(os.WriteFile(moved, []byte("photo"), 0600))
	must(db.save(a))
	must(db.save(b))
	c := &localCatalog{db: db, rows: map[string]*catalogRow{key: b, old: a}, paths: []string{key}, thumbs: t.TempDir()}
	c.reconcileMoves([]string{dir}, 0, map[string]bool{key: true})
	if strings.Join(c.rows[key].Tags, "") != "blue" {
		t.Fatal("rename lost tags")
	}
	must(os.Remove(moved))
	cached := cachedSource(c, dir)
	if len(cached) == 0 || filepath.Dir(cached[0].Thumb) != c.thumbs || len(cachedSource(c, t.TempDir())) != 0 {
		t.Fatal(cached)
	}
	must(saveIndex(appBase))
	archives, e := os.ReadDir(dataPath("IndexRecovery"))
	must(e)
	if len(archives) != 1 {
		t.Fatal(archives)
	}
	id := archives[0].Name()
	if scheduleIndex(appBase, "..") == nil {
		t.Fatal("invalid folder accepted")
	}
	must(db.save(b))
	db.close()
	must(atomicJSON(dataPath(pendingIndex), restoreIndex{id, "bad"}))
	if applyIndexRestore(appBase) == nil {
		t.Fatal("hash mismatch accepted")
	}
	must(scheduleIndex(appBase, id))
	must(applyIndexRestore(appBase))
	must(applyIndexRestore(appBase))
	archive, e := os.ReadDir(dataPath("IndexRecovery"))
	must(e)
	if len(archive) != 2 {
		t.Fatal("no safety backup")
	}
	restored, e := openCatDatabase(dataPath(snapshotDB))
	must(e)
	defer restored.close()
	rows := map[string]*catalogRow{}
	must(restored.read(rows))
	if rows[key] == nil || strings.Join(rows[key].Tags, "") != "blue" {
		t.Fatal("restore lost tags")
	}
}
func TestSpacesMirror(t *testing.T) {
	privateTest(t)
	root, dest := t.TempDir(), t.TempDir()
	if nasAllowed() || isMappedFolder(root) {
		t.Fatal("network enabled by default")
	}
	allow := func() bool { return true }
	f := filepath.Join(root, "shot.jpg")
	if e := os.WriteFile(f, []byte("shot"), 0600); e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	if r := importMirror(ctx, root, dest, nasAllowed); r.err == nil {
		t.Fatal("missing consent")
	}
	if r := importMirror(ctx, root, dest, allow); r.err != nil || r.copied != 1 {
		t.Fatal(r, r.err)
	}
	if r := importMirror(ctx, root, dest, allow); r.err != nil || r.skipped != 1 {
		t.Fatal(r, r.err)
	}
	if e := os.WriteFile(f, []byte("new image"), 0600); e != nil {
		t.Fatal(e)
	}
	if r := importMirror(ctx, root, dest, allow); r.err != nil || r.copied != 1 {
		t.Fatal(r, r.err)
	}
	old, e := os.ReadFile(filepath.Join(dest, "shot.jpg"))
	if e != nil || string(old) != "shot" {
		t.Fatal("overwritten")
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if r := importMirror(ctx, root, dest, allow); !errors.Is(r.err, context.Canceled) {
		t.Fatal(r)
	}
}
func TestGithubSignatureRequired(t *testing.T) {
	payload := []byte("cached installer")
	dir := t.TempDir()
	if e := os.WriteFile(filepath.Join(dir, "WallpaperFlow-4.5.0-x64.msi"), payload, 0600); e != nil {
		t.Fatal(e)
	}
	calls := 0
	client := &http.Client{Transport: kitTestTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		v := []byte("invalid")
		switch r.URL.String() {
		case ghLatest:
			v = githubFixture("4.5.0", payload)
		case ghAssets + "v4.5.0/SHA256SUMS.txt", ghAssets + "v4.5.0/SHA256SUMS.txt.sig":
		default:
			t.Fatal("unexpected download")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(v))}, nil
	})}
	if _, e := checkGithub(context.Background(), client, dir, "3.9.0", true); !errors.Is(e, release.ErrSignature) || calls != 3 {
		t.Fatal(calls, e)
	}
}
