package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestResourcePolicyAndCancellation(t *testing.T) {
	deskSession(t)
	productStart()
	defer productStop()
	aiRuntimeStart()
	defer aiRuntimeStop()
	if product.conf != defaultPolicy || productMode() != 1 || product.conf.Check || product.conf.Download {
		t.Fatal(product.conf)
	}
	for i := 0; i < 4; i++ {
		p := product.conf
		p.Mode = i
		p.CacheMiB = 128
		if e := productApply(p); e != nil {
			t.Fatal(e)
		}
		if productMode() != i || productLowEffects() != (i == 0) || productRenderBudget() != 32<<20 || productLimit() != [4]int32{2, 1, 0, 0}[i] {
			t.Fatal(i)
		}
		c, cancel := context.WithCancel(context.Background())
		cancel()
		if !errors.Is(productAIWait(c, time.Second), context.Canceled) {
			t.Fatal("ignored cancellation")
		}
	}
	p := product.conf
	p.Mode = 4
	if productApply(p) == nil {
		t.Fatal("bad mode accepted")
	}
	productStop()
	productStart()
	if productMode() != 3 {
		t.Fatal("lost mode")
	}
}
func TestCacheBudgetPreservesSourceAndMetadata(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, "thumbs-v1")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(base, "poster.jpg")
	keep := filepath.Join(dir, "private.jpg")
	old := filepath.Join(dir, strings.Repeat("d", 64)+".jpg")
	newFile := filepath.Join(dir, strings.Repeat("1", 64)+".jpg")
	for _, f := range []string{source, keep, old, newFile} {
		if err := os.WriteFile(f, []byte("file"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if e := os.Chtimes(old, time.Now(), time.Now().Add(-time.Hour)); e != nil {
		t.Fatal(e)
	}
	row := &catalogRow{CatalogItem: CatalogItem{Path: source, Thumb: old, Tags: []string{"test"}}, AI: &aiMarks{Technical: 88}}
	c := &localCatalog{rows: map[string]*catalogRow{catKey(source): row}}
	totals, e := measureCaches(context.Background(), base, 4, c)
	if e != nil || totals.Thumbs != 4 || totals.Removed != 4 || row.Thumb != source || row.AI.Technical != 88 || row.Tags[0] != "test" {
		t.Fatal(totals, e, row)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, f := range []string{source, keep, newFile} {
		if _, e := os.Stat(f); e != nil {
			t.Fatal(e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = measureCaches(ctx, base, 0, c); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}
func TestBackupSameClockTick(t *testing.T) {
	now := time.Unix(123, 999999999)
	first := nextArchiveName(now, nil)
	second := nextArchiveName(now, []string{first})
	third := nextArchiveName(now, []string{second, first})
	if first >= second || second >= third || len(first) != len(third) {
		t.Fatal("backup name collision")
	}
}

func TestScheduledArchiveRoundTrip(t *testing.T) {
	deskSession(t)
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(current.Directories[0], "photo.jpg")
	prefs.Favorites = []string{path}
	if e := prefs.save(); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(dataPath("ai-settings.json"), aiSettings{Affinity: map[string]int{"lake": 20}}); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(dataPath("taste.json"), tasteFile{}); e != nil {
		t.Fatal(e)
	}
	row := &catalogRow{CatalogItem: CatalogItem{Path: path, Tags: []string{"山"}, AutoTags: []string{"风景"}}, Digest: "digest"}
	c := &localCatalog{rows: map[string]*catalogRow{catKey(path): row}}
	name, e := archiveWrite(appBase, c, 2, false)
	if e != nil {
		t.Fatal(e)
	}
	if n, e := archiveWrite(appBase, c, 2, false); e != nil || n != name {
		t.Fatal("duplicate", e, n)
	}
	prefs.Favorites = nil
	if e = prefs.save(); e != nil {
		t.Fatal(e)
	}
	row.Tags = nil
	db, e := openCatDatabase(dataPath("catalog.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	if e = db.save(row); e != nil {
		t.Fatal(e)
	}
	db.close()
	if e = scheduleRestore(appBase, name, c, 2, func(int, int) bool { return false }); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(dataPath("pending-restore.json")); !os.IsNotExist(e) {
		t.Fatal("unconfirmed")
	}
	if e = scheduleRestore(appBase, name, c, 2, func(f, n int) bool { return f == 1 && n == 1 }); e != nil {
		t.Fatal(e)
	}
	if e = applyScheduledRestore(appBase); e != nil {
		t.Fatal(e)
	}
	if e = readJSON("preferences.json", &prefs); e != nil || !slices.Equal(prefs.Favorites, []string{path}) {
		t.Fatal(e, prefs)
	}
	db, e = openCatDatabase(dataPath("catalog.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	rows := map[string]*catalogRow{}
	if e = db.read(rows); e != nil {
		t.Fatal(e)
	}
	db.close()
	if !slices.Equal(rows[catKey(path)].Tags, []string{"山"}) {
		t.Fatal("tag restore")
	}
	if _, e = archiveWrite(appBase, c, 2, true); e != nil || len(archiveList(appBase)) != 2 {
		t.Fatal(e, archiveList(appBase))
	}
	valid := filepath.Join(archiveRoot(appBase), archiveList(appBase)[0])
	a, e := archiveRead(valid)
	if e != nil {
		t.Fatal(e)
	}
	a.Payload.Files["../other.json"] = json.RawMessage("{}")
	if _, e = archiveSeal(a.Payload); e == nil {
		t.Fatal("traversal")
	}
	if e = atomicJSON(dataPath("pending-restore.json"), a); e != nil {
		t.Fatal(e)
	}
	if e = applyScheduledRestore(appBase); e == nil {
		t.Fatal("invalid content accepted")
	}
}
func TestResourceCenterNativeIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, setup := mainWindow, needsSetup
	needsSetup = false
	defer func() { mainWindow, needsSetup = old, setup }()
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	productStart()
	defer productStop()
	aiRuntimeStart()
	defer aiRuntimeStop()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowProductCenterTest"
	if e := register(cls, productProc, whiteBrush); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, centerW, centerH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	mainWindow = h
	setupProduct(h)
	user.NewProc("ShowWindow").Call(h, 4)
	click := func(id uintptr) { send(center.controls[id], 0xf5, 0, 0) }
	capture := func(s string) {
		if d := os.Getenv("WF_CENTER_CAPTURE"); d != "" {
			if e := os.MkdirAll(d, 0700); e != nil {
				t.Fatal(e)
			}
			capturePlayer(t, filepath.Join(d, s+".png"), centerW, centerH)
		}
	}
	wait := func() {
		deadline := time.Now().Add(8 * time.Second)
		for product.sizing != nil || product.saving != nil {
			productTick()
			if time.Now().After(deadline) {
				t.Fatal("timed out")
			}
			time.Sleep(time.Millisecond * 10)
		}
	}
	wait()
	capture("resources")
	setSelection(center.controls[pcMode], 2)
	send(h, wmCommand, pcMode|1<<16, center.controls[pcMode])
	if productMode() != 2 {
		t.Fatal(product.conf)
	}
	click(pcLow)
	if !productLowEffects() {
		t.Fatal("low effects")
	}
	click(pcBackup)
	if center.tab != pcBackup {
		t.Fatal("backup")
	}
	click(pcSave)
	wait()
	if len(center.names) != 1 {
		t.Fatal(center.names, product.backupNote)
	}
	capture("backups")
	click(pcUpdate)
	if center.tab != pcUpdate || product.checking != nil {
		t.Fatal("unexpected network")
	}
	capture("updates")
	productPrivate()
	if center != nil {
		t.Fatal("private window remained")
	}
}

func githubFixture(version string, data []byte) []byte {
	name := "WallpaperFlow-" + version + "-x64.msi"
	b, _ := json.Marshal(map[string]any{"tag_name": "v" + version, "assets": []any{map[string]any{"state": "uploaded", "name": name, "size": len(data), "digest": fmt.Sprintf("sha256:%x", sha256.Sum256(data)), "browser_download_url": ghAssets + "v" + version + "/" + name}}})
	return b
}
func TestGithubStableMetadata(t *testing.T) {
	v := githubFixture("1.2.0", []byte("payload"))
	for _, bad := range [][]byte{
		bytes.ReplaceAll(v, []byte("github.com/tymfr"), []byte("github.com/example")),
		bytes.ReplaceAll(v, []byte("sha256:"), []byte("sha1:")),
		bytes.ReplaceAll(v, []byte("1.2.0"), []byte("../1.0")),
		githubFixture("1.2.0-beta.3", []byte("x")),
		append([]byte("{\"prerelease\":true,"), v[1:]...),
	} {
		if _, e := decodeGithub(bad, "1.1.0"); e == nil {
			t.Fatal("invalid release accepted")
		}
	}
	r, e := decodeGithub(v, "1.3.0")
	if e != nil || r.Newer {
		t.Fatal("downgrade", e)
	}
}

type loopbackTransport struct {
	target    *url.URL
	transport http.RoundTripper
}

func (t loopbackTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !githubAllowed(req.URL) {
		return nil, errors.New("unexpected destination")
	}
	r := req.Clone(req.Context())
	r.URL.Scheme = t.target.Scheme
	r.URL.Host = t.target.Host
	return t.transport.RoundTrip(r)
}
func TestGithubUpdateIntegration(t *testing.T) {
	source := []byte("fake package for integrity checks only")
	for _, corrupt := range []bool{true, false} {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/repos/tymfr/WallpaperFlow/releases/latest":
				w.Write(githubFixture("1.2.0", source))
			case "/tymfr/WallpaperFlow/releases/download/v1.2.0/WallpaperFlow-1.2.0-x64.msi":
				if corrupt {
					w.Write(bytes.Repeat([]byte("x"), len(source)))
				} else {
					w.Write(source)
				}
			default:
				http.NotFound(w, r)
			}
		}))
		client := srv.Client()
		target, _ := url.Parse(srv.URL)
		client.Transport = loopbackTransport{target, client.Transport}
		dir := t.TempDir()
		r, e := checkGithub(context.Background(), client, dir, "1.1.0", false)
		if e != nil || !r.Newer || r.Path != "" {
			t.Fatal(e, r)
		}
		r, e = checkGithub(context.Background(), client, dir, "1.1.0", true)
		srv.Close()
		if corrupt {
			files, _ := os.ReadDir(dir)
			if e == nil || r.Path != "" || len(files) != 0 {
				t.Fatal("bad payload retained", e, files)
			}
		} else {
			b, readErr := os.ReadFile(r.Path)
			if e != nil || readErr != nil || !bytes.Equal(b, source) {
				t.Fatal(e, readErr)
			}
		}
	}
}
func TestGithubLiveReadOnly(t *testing.T) {
	if os.Getenv("WF_GITHUB_PROBE") != "1" {
		t.Skip("opt-in read-only GitHub release check")
	}
	privateTest(t)
	if e := privacySave(privacyPolicy{Mode: 2, Days: 1, Updates: true}); e != nil {
		t.Fatal(e)
	}
	grant, e := issuePermit(networkUpdate, true, nil)
	if e != nil {
		t.Fatal(e)
	}
	c := githubHTTPClient()
	defer c.CloseIdleConnections()
	info, e := checkGithub(grant.bind(context.Background()), c, t.TempDir(), productVersion, false)
	if e != nil {
		t.Fatal(e)
	}
	t.Log(info.Version, info.File, info.size, info.SHA256)
}

func TestAutoBackupScheduleAndSafety(t *testing.T) {
	deskSession(t)
	oldSetup := needsSetup
	needsSetup = false
	defer func() { needsSetup = oldSetup }()
	if e := current.save(); e != nil {
		t.Fatal(e)
	}
	c := &localCatalog{}
	if !catalogLive.CompareAndSwap(nil, c) {
		t.Fatal("unexpected catalog")
	}
	defer catalogLive.Store(nil)
	productStart()
	defer productStop()
	product.nextSave = time.Now().Add(-time.Minute)
	prefs.Safety = true
	productTick()
	if product.saving != nil {
		t.Fatal("safety bypass")
	}
	prefs.Safety = false
	productTick()
	if product.saving == nil {
		t.Fatal("scheduled backup did not start")
	}
	deadline := time.Now().Add(5 * time.Second)
	for product.saving != nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		productTick()
	}
	if product.saving != nil || len(archiveList(appBase)) != 1 {
		t.Fatal(product.backupNote)
	}
	productStop()
	// Simulate an actual restart after the previous backup's wall-clock
	// tick. Windows Server can expose the same timestamp for 15.6 ms.
	time.Sleep(25 * time.Millisecond)
	productStart()
	if time.Until(product.nextSave) < 23*time.Hour {
		t.Fatal("schedule did not survive restart")
	}
	p := product.conf
	p.BackupHours = 0
	if e := productApply(p); e != nil {
		t.Fatal(e)
	}
	product.nextSave = time.Time{}
	product.nextCheck = time.Time{}
	productTick()
	if product.saving != nil || product.checking != nil {
		t.Fatal("opt out ignored")
	}
}

func TestResumeBackgroundAsManual(t *testing.T) {
	deskSession(t)
	aiRuntimeStart()
	defer aiRuntimeStop()
	aiService.Lock()
	aiService.state = aiState{Running: true, Background: true, Done: 23, Total: 31}
	aiService.Unlock()
	if e := aiStart(); e != nil {
		t.Fatal(e)
	}
	s := aiStatus()
	if s.Background || !s.Running || s.Done != 23 || s.Paused {
		t.Fatal(s)
	}
}
