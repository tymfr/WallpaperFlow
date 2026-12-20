package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func privateTest(t *testing.T) {
	t.Helper()
	deskSession(t)
	old := localProtection.Swap(true)
	t.Cleanup(func() { privacyStop(); localProtection.Store(old) })
	if e := privacyBoot(appBase); e != nil {
		t.Fatal(e)
	}
	privacyStart(appBase)
}
func TestPrivacyEncryptedMigrationAndRecovery(t *testing.T) {
	deskSession(t)
	old := localProtection.Swap(false)
	defer localProtection.Store(old)
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	prefs.Favorites = []string{filepath.Join(current.Directories[0], "private.jpg")}
	if e := prefs.save(); e != nil {
		t.Fatal(e)
	}
	if e := prefs.save(); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(dataPath("taste.json"), tasteFile{}); e != nil {
		t.Fatal(e)
	}
	name, e := archiveWrite(appBase, nil, 7, true)
	if e != nil {
		t.Fatal(e)
	}
	original := filepath.Join(appBase, "unrelated.json")
	if e = os.WriteFile(original, []byte("owner"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = privacyBoot(appBase); e != nil {
		t.Fatal(e)
	}
	if e = privacyBoot(appBase); e != nil {
		t.Fatal(e)
	}
	if e = prepareProfile(appBase); e != nil {
		t.Fatal(e)
	}
	for _, path := range []string{dataPath("settings.json"), dataPath("preferences.json"), dataPath("preferences.json.bak"), dataPath("taste.json"), filepath.Join(archiveRoot(appBase), name)} {
		b, e := os.ReadFile(path)
		if e != nil || !bytes.HasPrefix(b, []byte(privateHeader)) || bytes.Contains(b, []byte("private.jpg")) {
			t.Fatal("plaintext", filepath.Base(path), e)
		}
		if p, e := privacyReadFile(path); e != nil || !json.Valid(p) {
			t.Fatal(e)
		}
	}
	if b, _ := os.ReadFile(original); string(b) != "owner" {
		t.Fatal("foreign file touched")
	}
	if _, e = archiveRead(filepath.Join(archiveRoot(appBase), name)); e != nil {
		t.Fatal(e)
	}
	if e = scheduleRestore(appBase, name, nil, 7, func(n, m int) bool { return n == 1 }); e != nil {
		t.Fatal(e)
	}
	prefs.Favorites = nil
	if e = prefs.save(); e != nil {
		t.Fatal(e)
	}
	if e = applyScheduledRestore(appBase); e != nil {
		t.Fatal(e)
	}
	if e = readJSON("preferences.json", &prefs); e != nil || len(prefs.Favorites) != 1 {
		t.Fatal("recover", e)
	}
	b, _ := os.ReadFile(dataPath("preferences.json"))
	b[len(b)-1] ^= 123
	if e = os.WriteFile(dataPath("preferences.json"), b, 0600); e != nil {
		t.Fatal(e)
	}
	if e = readJSON("preferences.json", &prefs); e == nil {
		t.Fatal("tampered config accepted")
	}
	if e = privacyBoot(appBase); e == nil {
		t.Fatal("unsafe fallback")
	}
}

type auditRecorder struct {
	hits int
	ctx  context.Context
}

func (a *auditRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	a.hits++
	a.ctx = r.Context()
	if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Path") != "" || r.Body != nil {
		return nil, errors.New("private field reached transport")
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok"))}, nil
}
func TestPrivacyOfflineBoundaryAndRevocation(t *testing.T) {
	privateTest(t)
	a := &auditRecorder{}
	req, _ := http.NewRequest("GET", ghLatest, nil)
	if _, e := privateRoundTrip(a, req); e == nil || a.hits != 0 {
		t.Fatal("offline traffic")
	}
	for _, kind := range []int{networkModel, networkUpdate} {
		if _, e := issuePermit(kind, true, func() bool { return true }); !errors.Is(e, errOffline) {
			t.Fatal(e)
		}
	}
	if e := privacySave(privacyPolicy{Mode: 1, Days: 7}); e != nil {
		t.Fatal(e)
	}
	if _, e := issuePermit(networkUpdate, false, nil); e == nil {
		t.Fatal("scheduler bypass")
	}
	if _, e := issuePermit(networkModel, true, func() bool { return false }); e == nil {
		t.Fatal("ignored refusal")
	}
	permit, e := issuePermit(networkUpdate, true, func() bool { return true })
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("Authorization", "redacted")
	req.Header.Set("X-Path", "private.jpg")
	req = req.WithContext(permit.bind(context.Background()))
	for _, target := range []string{ghLatest + "?private.jpg", "http://github.com", "https://github.com/tymfr/WallpaperFlow/issues", "https://evil.test/", ghAssets + "v1.1.0/WallpaperFlow-AI-standard-1.0.0.zip"} {
		r, _ := http.NewRequestWithContext(req.Context(), "GET", target, nil)
		if _, e = privateRoundTrip(a, r); e == nil {
			t.Fatal(target)
		}
	}
	bad, _ := http.NewRequestWithContext(req.Context(), "POST", ghLatest, strings.NewReader("private.jpg"))
	if _, e = privateRoundTrip(a, bad); e == nil || a.hits != 0 {
		t.Fatal("upload")
	}
	resp, e := privateRoundTrip(a, req)
	if e != nil || a.hits != 1 {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	if e = privacySave(defaultPrivacy()); e != nil {
		t.Fatal(e)
	}
	select {
	case <-a.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("download still active")
	}
	if _, e = privateRoundTrip(a, req); e == nil || a.hits != 1 {
		t.Fatal("revoked grant")
	}
	if strings.Contains(privacyLogText(), "private.jpg") {
		t.Fatal("sensitive audit")
	}
	if e = privacySave(privacyPolicy{Mode: 2, Days: 30, Models: true}); e != nil {
		t.Fatal(e)
	}
	privacyStop()
	privacyStart(appBase)
	if _, e = issuePermit(networkModel, true, nil); e != nil {
		t.Fatal(e)
	}
	if _, e = issuePermit(networkUpdate, true, nil); e == nil {
		t.Fatal("unrelated privilege")
	}
	if e = privacyClearAudit(); e != nil {
		t.Fatal(e)
	}
	if len(netGate.events) != 0 {
		t.Fatal("audit retained")
	}
}
func TestPrivacyPathAndReset(t *testing.T) {
	privateTest(t)
	if !privacyLocalPath(appBase) {
		t.Fatal("local")
	}
	for _, f := range []string{"", "relative.jpg", "\\\\server\\share\\file.jpg", "\\\\?\\UNC\\server\\share", "C:\\OneDrive\\private.jpg", "C:\\file.jpg:info", "C:\\Dropbox\\a.png"} {
		if privacyLocalPath(f) {
			t.Fatal("unexpected external path", f)
		}
	}
	if e := shareProfile(appBase, "", makeBackup()); e == nil {
		t.Fatal("sharing bypass")
	}
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	for _, file := range []string{"vault-state.dat", "original.jpg", "recycle.json"} {
		if e := os.WriteFile(dataPath(file), []byte("untouched"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if e := atomicJSON(dataPath("reset-next.json"), map[string]bool{"Reset": true}); e != nil {
		t.Fatal(e)
	}
	if e := privacyResetOnStart(appBase); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(dataPath("settings.json")); !os.IsNotExist(e) {
		t.Fatal("retained")
	}
	for _, file := range []string{"vault-state.dat", "original.jpg", "recycle.json"} {
		if b, e := os.ReadFile(dataPath(file)); e != nil || string(b) != "untouched" {
			t.Fatal("unexpected reset", e)
		}
	}
}
func TestPrivacyCenterNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WFPrivacyTest"
	if e := register(cls, privacyProc, whiteBrush); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	old := mainWindow
	defer func() { mainWindow = old }()
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, privacyW, privacyH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	defer user.NewProc("DestroyWindow").Call(h)
	setupPrivacy(h)
	user.NewProc("ShowWindow").Call(h, 4)
	u := privacyView
	for _, id := range []uintptr{pvOverview, pvNetwork, pvData} {
		send(u.controls[id], 0xf5, 0, 0)
		if u.page != id {
			t.Fatal(id)
		}
		if dir := os.Getenv("WF_PRIVATE_CAPTURE"); dir != "" {
			if e = os.MkdirAll(dir, 0700); e != nil {
				t.Fatal(e)
			}
			capturePlayer(t, filepath.Join(dir, []string{"privacy", "network", "data"}[id-pvOverview]+".png"), privacyW, privacyH)
		}
	}
	send(u.controls[pvTransfer], 0xf5, 0, 0)
	if u.page != pvTransfer || send(u.controls[pvPassword], 0xd2, 0, 0) == 0 {
		t.Fatal("backup password entry not masked")
	}
	setText(u.controls[pvPassword], "test-only")
	send(u.controls[pvBack], 0xf5, 0, 0)
	if u.page != pvData || editText(u.controls[pvPassword]) != "" {
		t.Fatal("password retained on tab change")
	}
	send(u.controls[pvNetwork], 0xf5, 0, 0)
	setSelection(u.controls[pvMode], 2)
	send(h, wmCommand, pvMode|1<<16, u.controls[pvMode])
	send(u.controls[pvModels], 0xf5, 0, 0)
	if !networkPolicy().Models || networkPolicy().Updates {
		t.Fatal("permission mismatch")
	}
	send(u.controls[pvOverview], 0xf5, 0, 0)
	send(u.controls[pvOffline], 0xf5, 0, 0)
	if networkPolicy().Mode != 0 {
		t.Fatal("offline")
	}
	closePrivacyCenter()
	if privacyCenterWindow() != 0 {
		t.Fatal("not closed")
	}
}
func TestPrivacyTimedRotationIsNotSkip(t *testing.T) {
	deskSession(t)
	c := &localCatalog{rows: map[string]*catalogRow{}}
	path := filepath.Join(appBase, "test.jpg")
	row := &catalogRow{CatalogItem: CatalogItem{Path: path}}
	c.rows[catKey(path)] = row
	d, e := openCatDatabase(dataPath("catalog.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	c.db = d
	defer d.close()
	if !catalogLive.CompareAndSwap(nil, c) {
		t.Fatal("busy")
	}
	defer catalogLive.Store(nil)
	save := albumStarted
	defer func() { albumStarted = save }()
	albumsRecordPlayback(nil, photoSet{path}, false)
	albumsRecordPlayback(photoSet{path}, nil, false)
	if row.Feedback != [4]int{} {
		t.Fatal("timed rotation counted as skip")
	}
	albumsRecordPlayback(nil, photoSet{path}, true)
	albumsRecordPlayback(photoSet{path}, nil, true)
	if row.Feedback == [4]int{} {
		t.Fatal("manual rejection ignored")
	}
}

func TestPrivacyCompactLibrary(t *testing.T) {
	deskSession(t)
	c := &localCatalog{rows: map[string]*catalogRow{}}
	for i := 0; i < 20000; i++ {
		path := filepath.Join(appBase, strconv.Itoa(i)+".jpg")
		k := catKey(path)
		r := &catalogRow{CatalogItem: CatalogItem{Path: path, Width: 3200, Height: 2000, AutoTags: []string{"人像", "明亮", "横屏"}, Tags: []string{"喜欢"}}}
		c.rows[k] = r
		c.paths = append(c.paths, k)
	}
	if !catalogLive.CompareAndSwap(nil, c) {
		t.Fatal("catalog busy")
	}
	defer catalogLive.Store(nil)
	before := time.Now()
	refs := catalogPlayRefs(false)
	if len(refs) != 20000 || refs[123].Path != c.rows[c.paths[123]].Path {
		t.Fatal("wrong catalog projection")
	}
	t.Logf("20,000 simulated photos, queue projection %v; size %d KiB instead of %d KiB excluding slices and tags", time.Since(before), len(refs)*int(unsafe.Sizeof(playRef{}))/1024, len(refs)*int(unsafe.Sizeof(CatalogItem{}))/1024)
}
func TestPrivacyPersonalSeedRoundTrip(t *testing.T) {
	privateTest(t)
	dir := t.TempDir()
	path, digest := portraitMock(t, dir, "sample.png", 42, 1, "人像")
	info, e := os.Stat(path)
	if e != nil {
		t.Fatal(e)
	}
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", catKey(path), info.Size(), info.ModTime().UnixNano()))))
	vector := make([]float32, 512)
	vector[2] = 1
	sample := portraitSeedEntry{Vision: aiPack(vector), Digest: digest, Portrait: true}
	raw, e := json.Marshal(map[string]portraitSeedEntry{key: sample})
	if e != nil {
		t.Fatal(e)
	}
	cipher, e := protectLocal(raw)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(dataPath(portraitSeedName), cipher, 0600); e != nil {
		t.Fatal(e)
	}
	defer portraitInvalidate()
	p, e := portraitBuild(context.Background(), dir, nil, nil)
	if e != nil || p.reused != 1 || p.accepted != 1 || p.clusters[0].unit[2] < .99 {
		t.Fatal("lost local seed", e)
	}
	p, e = portraitBuild(context.Background(), dir, map[string]bool{catKey(path): true}, nil)
	if e != nil || p.accepted != 0 {
		t.Fatal("excluded sample", e)
	}
	if e = portraitForgetSeed(); e != nil || readPortraitSeed() != nil {
		t.Fatal("failed to clear")
	}
}
