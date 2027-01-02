package desktop

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestFolderBrowserNavigation(t *testing.T) {
	e := syncEndpoint{Protocol: "FTP", Host: "test.invalid", User: "a", Port: "21"}
	for _, s := range []string{"", "a", "/a/../b", "/a/.shijing-history", "/.shijing-tmp-x", "/a\r\nb", "/x\\y"} {
		if _, err := remoteFolderPath(e, s); err == nil {
			t.Fatal("accepted invalid path", s)
		}
	}
	if s, err := remoteFolderPath(e, "//a//b/"); err != nil || s != "/a/b" {
		t.Fatal(s, err)
	}
	n := remoteNavigation{endpoint: e, expanded: map[string]bool{}, cache: map[string]remoteListing{}, index: -1}
	x := remoteReply{remoteQuery: remoteQuery{dir: "/a/b"}, remoteListing: remoteListing{at: time.Now(), rows: []remoteFolder{{"photo", time.Now()}, {"Backup", time.Time{}}}}}
	n.apply(x)
	if !slices.Equal(n.branches("/"), []string{"/a"}) || !slices.Equal(n.branches("/a"), []string{"/a/b"}) {
		t.Fatal("missing ancestors")
	}
	n.filter = "PHO"
	n.updateRows()
	if len(n.visible) != 1 || n.visible[0].name != "photo" {
		t.Fatal("filter")
	}
	n.filter = ""
	n.byDate = true
	n.descending = true
	n.updateRows()
	if len(n.visible) != 2 || n.visible[0].name != "photo" {
		t.Fatal("date sort")
	}
	n.selected = "Backup"
	if n.target() != "/a/b/Backup" {
		t.Fatal("wrong target")
	}
	if _, ok := n.cached(x.remoteQuery); !ok {
		t.Fatal("missing cache")
	}
	if _, ok := n.cached(remoteQuery{dir: x.dir, action: folderConfirm}); ok {
		t.Fatal("selection must revalidate")
	}
	n.apply(remoteReply{remoteQuery: remoteQuery{dir: "/a"}})
	n.apply(remoteReply{remoteQuery: remoteQuery{dir: "/a/b", action: folderHistory, index: 0}})
	n.apply(remoteReply{remoteQuery: remoteQuery{dir: "/x"}})
	if !slices.Equal(n.history, []string{"/a/b", "/x"}) || n.selected != "" {
		t.Fatal("history", n.history)
	}
	x.at = time.Now().Add(-time.Hour)
	n.apply(x)
	if _, ok := n.cached(x.remoteQuery); ok {
		t.Fatal("stale cache")
	}
}
func TestFolderBrowserNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	initStyle()
	defer freeStyle()
	old := syncManager
	syncManager = syncService{}
	defer func() { syncManager.stop(); syncManager = old }()
	if err := privacySave(privacyPolicy{Mode: 2, FileSync: true, Days: 7}); err != nil {
		t.Fatal(err)
	}
	g, err := issuePermit(networkSync, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel, err := syncNetworkContext(context.Background(), g)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	ep := syncTestSFTP(t)
	s, err := openStore(ctx, ep, "/")
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	base := "/Photos/摄影作品/2026"
	for _, dir := range []string{"/Photos", "/Photos/摄影作品", base, "/Photos/精选壁纸", "/Photos/手机相册", "/Photos/摄影作品/2025", "/Photos/摄影作品/2024", base + "/风光摄影", base + "/古风人像", base + "/旅行随拍", base + "/古风人像/庭院光影", base + "/人像写真", base + "/城市夜景", base + "/海边日落", base + "/街头纪实", base + "/自然光影", base + "/.shijing-history", base + "/.shijing-tmp-skip"} {
		if err = s.sftp.Mkdir(dir); err != nil {
			t.Fatal(dir, err)
		}
	}
	ep2 := ep
	ep2.User = "different"
	places := remotePlaces{Favorites: []string{"/Photos/精选壁纸", base + "/风光摄影"}, Recent: []string{base + "/旅行随拍", "/Photos/手机相册"}}
	if err = places.save(ep); err != nil {
		t.Fatal(err)
	}
	if len(newRemoteNavigation(ep2).places.Favorites) != 0 {
		t.Fatal("account isolation")
	}
	if err = openFileSync(); err != nil {
		t.Fatal(err)
	}
	u := syncUI
	u.draft.Ends[1] = ep
	setText(u.controls[25], base)
	open := func() *folderBrowser {
		t.Helper()
		if err := u.editEndpoint(1, "SFTP"); err != nil {
			t.Fatal(err)
		}
		d := endpointUI
		send(d.h, wmCommand, 73, 0)
		if d.browser == nil {
			t.Fatal("open browser", editText(d.status))
		}
		return d.browser
	}
	wait := func(b *folderBrowser) {
		t.Helper()
		waitPhotoLibrary(t, func() bool { send(b.d.h, wmTimer, 1, 0); return b.pending == nil || endpointUI == nil })
	}
	b := open()
	wait(b)
	if len(b.visible) != 8 || b.current != base {
		t.Fatal("list", len(b.visible), b.current, b.notice)
	}
	h := b.d.h
	action := func(key, value string, dbl bool) {
		t.Helper()
		user.NewProc("RedrawWindow").Call(h, 0, 0, 0x181)
		for _, hit := range b.hits {
			if hit.action == key && hit.value == value {
				p := hit.box
				msg := uint32(0x201)
				if dbl {
					msg = 0x203
				}
				send(h, msg, 0, uintptr((p.Left+p.Right)/2)|uintptr((p.Top+p.Bottom)/2)<<16)
				return
			}
		}
		t.Fatal("missing target", key, value)
	}
	action("toggle", "/Photos/摄影作品", false)
	wait(b)
	action("select", "古风人像", false)
	if b.target() != base+"/古风人像" {
		t.Fatal("single click", b.target())
	}
	captureSettings(t, h, "01-远程目录")
	if editText(b.chosen) != b.target() {
		t.Fatal("footer path mismatch")
	}
	user.NewProc("ShowWindow").Call(h, 3)
	if b.width < 760 || b.height < 492 {
		t.Fatal("maximize", b.width, b.height)
	}
	captureSettings(t, h, "03-最大化")
	user.NewProc("ShowWindow").Call(h, 9)
	user.NewProc("SetWindowPos").Call(h, 0, 0, 0, 900, 580, 2|4|swpNoActivate)
	captureSettings(t, h, "04-小窗口")
	if b.metrics().count >= len(b.visible) {
		t.Fatal("expected scrollable list")
	}
	b.moveSelection(7)
	if b.listTop == 0 {
		t.Fatal("selection not revealed")
	}
	user.NewProc("SetWindowPos").Call(h, 0, 0, 0, 1176, 808, 2|4|swpNoActivate)
	action("star", base+"/古风人像", false)
	if !slices.Contains(newRemoteNavigation(ep).places.Favorites, base+"/古风人像") {
		t.Fatal("favorite")
	}
	action("select", "古风人像", true)
	wait(b)
	if b.current != base+"/古风人像" || len(b.visible) != 1 {
		t.Fatal("open nested", b.notice)
	}
	action("back", path.Dir(b.current), false)
	wait(b)
	if b.current != base {
		t.Fatal("back")
	}
	setText(b.search, "人像")
	if len(b.visible) != 2 {
		t.Fatal("filter", b.visible)
	}
	action("select", "古风人像", false)
	send(h, wmCommand, fbCancel, 0)
	if endpointUI == nil || endpointUI.browser != nil || editText(endpointUI.fields[4]) != base || editText(u.controls[25]) != base {
		t.Fatal("cancel changed draft")
	}
	b = open()
	wait(b)
	b.editPath("/missing")
	b.goPath()
	wait(b)
	if b.current != base || b.notice == "" {
		t.Fatal("missing path")
	}
	b.editPath(base + "/古风人像")
	folderBrowserKey(message{Window: b.address, ID: 0x100, WParam: 13})
	wait(b)
	if b.current != base+"/古风人像" {
		t.Fatal("address bar", b.notice)
	}
	action("select", "庭院光影", false)
	if err = s.sftp.RemoveDirectory(base + "/古风人像/庭院光影"); err != nil {
		t.Fatal(err)
	}
	send(h, wmCommand, fbUse, 0)
	wait(b)
	if b.notice == "" || endpointUI == nil || editText(u.controls[25]) != base {
		t.Fatal("stale target accepted")
	}
	action("current", "", false)
	send(h, wmCommand, fbUse, 0)
	wait(b)
	if endpointUI != nil || editText(u.controls[25]) != base+"/古风人像" || !u.dirty || syncManager.meter != nil || len(syncManager.Tasks) != 0 {
		t.Fatal("must only update draft")
	}
	if newRemoteNavigation(ep).places.Recent[0] != base+"/古风人像" {
		t.Fatal("recent")
	}
	captureSettings(t, u.h, "02-回填任务")
	setText(u.controls[25], "/missing")
	b = open()
	wait(b)
	if b.notice == "" || !b.editing || len(b.sideRows) == 0 {
		t.Fatal("missing initial path must be recoverable")
	}
	b.editPath(base)
	b.goPath()
	wait(b)
	if err = privacySave(privacyPolicy{Mode: 0, Days: 7}); err != nil {
		t.Fatal(err)
	}
	send(b.d.h, wmTimer, 1, 0)
	if endpointUI == nil || endpointUI.browser != nil || b.ctx.Err() == nil {
		t.Fatal("permission revocation")
	}
}

func TestFolderBrowserFTP(t *testing.T) {
	privateTest(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "图库", "旅行"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "other.jpg"), []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	ep := syncTestFTP(t, root)
	if err := privacySave(privacyPolicy{Mode: 2, FileSync: true, Days: 7}); err != nil {
		t.Fatal(err)
	}
	g, err := issuePermit(networkSync, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop, err := syncNetworkContext(context.Background(), g)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	r := newRemoteReader(ctx, ep)
	defer r.cancel()
	for _, tc := range []struct{ dir, want string }{{"/", "图库"}, {"/图库", "旅行"}, {"/图库/旅行", ""}} {
		r.requests <- remoteQuery{dir: tc.dir}
		select {
		case res := <-r.replies:
			if res.err != nil || tc.want == "" && len(res.rows) != 0 || tc.want != "" && (len(res.rows) != 1 || res.rows[0].name != tc.want) {
				t.Fatal(tc, res.err, res.rows)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("timeout")
		}
	}
}
