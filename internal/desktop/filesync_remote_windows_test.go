package desktop

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func syncLoopback(t *testing.T, proto string, serve func(net.Conn)) syncEndpoint {
	t.Helper()
	l, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			go func() { defer c.Close(); c.SetDeadline(time.Now().Add(45 * time.Second)); serve(c) }()
		}
	}()
	host, port, _ := net.SplitHostPort(l.Addr().String())
	b, e := protectLocal([]byte("fixture-password"))
	if e != nil {
		t.Fatal(e)
	}
	return syncEndpoint{Protocol: proto, Host: host, Port: port, User: "fixture", Secret: base64.StdEncoding.EncodeToString(b)}
}
func syncTestSFTP(t *testing.T) syncEndpoint {
	_, k, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	key, e := ssh.NewSignerFromKey(k)
	if e != nil {
		t.Fatal(e)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(c ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
		if c.User() != "fixture" || string(p) != "fixture-password" {
			return nil, errors.New("bad login")
		}
		return nil, nil
	}}
	cfg.AddHostKey(key)
	fs := sftp.InMemHandler()
	ep := syncLoopback(t, "SFTP", func(c net.Conn) {
		conn, chans, reqs, err := ssh.NewServerConn(c, cfg)
		if err != nil {
			return
		}
		defer conn.Close()
		go ssh.DiscardRequests(reqs)
		for nc := range chans {
			ch, requests, e := nc.Accept()
			if e != nil {
				return
			}
			for req := range requests {
				if req.Type != "subsystem" {
					req.Reply(false, nil)
					continue
				}
				req.Reply(true, nil)
				server := sftp.NewRequestServer(ch, fs)
				server.Serve()
				server.Close()
				return
			}
		}
	})
	ep.Pin = ssh.FingerprintSHA256(key.PublicKey())
	return ep
}
func syncTestFTP(t *testing.T, root string) syncEndpoint {
	return syncTestFTPCommands(t, root, nil)
}
func syncTestFTPCommands(t *testing.T, root string, command func(string)) syncEndpoint {
	return syncTestFTPServer(t, root, command, nil)
}
func syncTestFTPServer(t *testing.T, root string, command func(string), accept func() bool) syncEndpoint {
	return syncLoopback(t, "FTP", func(c net.Conn) {
		r := bufio.NewScanner(c)
		reply := func(s string) { fmt.Fprint(c, s+"\r\n") }
		if accept != nil && !accept() {
			reply("421 connection limit")
			return
		}
		reply("220 test")
		var ln net.Listener
		var old string
		defer func() {
			if ln != nil {
				ln.Close()
			}
		}()
		line := func(i os.FileInfo) string {
			typ := "file"
			if i.IsDir() {
				typ = "dir"
			}
			return fmt.Sprintf("Type=%s;Size=%d;Modify=%s; %s", typ, i.Size(), i.ModTime().UTC().Format("20060102150405"), i.Name())
		}
		for r.Scan() {
			cmd, arg, _ := strings.Cut(r.Text(), " ")
			if command != nil {
				command(cmd)
			}
			if strings.Contains(arg, "..") || strings.ContainsAny(arg, "\\:") {
				return
			}
			file := filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(arg, "/")))
			switch cmd {
			case "USER":
				reply("331 password")
			case "PASS":
				if arg != "fixture-password" {
					reply("530 rejected")
					return
				}
				reply("230 ready")
			case "FEAT":
				reply("211-Features\r\n MLST Type*;Size*;Modify*;\r\n211 End")
			case "TYPE", "OPTS":
				reply("200 OK")
			case "EPSV":
				var e error
				ln, e = net.Listen("tcp", "127.0.0.1:0")
				if e != nil {
					return
				}
				ln.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second))
				reply(fmt.Sprintf("229 Entering Extended Passive Mode (|||%d|)", ln.Addr().(*net.TCPAddr).Port))
			case "MLST":
				i, e := os.Stat(file)
				if e != nil {
					reply("550 missing")
				} else {
					reply("250-File\r\n " + line(i) + "\r\n250 end")
				}
			case "MLSD", "RETR", "STOR":
				if ln == nil {
					return
				}
				d, e := ln.Accept()
				ln.Close()
				ln = nil
				if e != nil {
					return
				}
				d.SetDeadline(time.Now().Add(15 * time.Second))
				reply("150 transfer")
				switch cmd {
				case "MLSD":
					var entries []os.DirEntry
					entries, e = os.ReadDir(file)
					for _, entry := range entries {
						if i, err := entry.Info(); err == nil {
							fmt.Fprint(d, line(i)+"\r\n")
						}
					}
				case "RETR":
					var f *os.File
					f, e = os.Open(file)
					if e == nil {
						_, e = io.Copy(d, f)
						f.Close()
					}
				case "STOR":
					if strings.HasSuffix(filepath.Dir(file), "断流") {
						io.CopyN(io.Discard, d, 1)
						d.Close()
						reply("426 transfer aborted")
						continue
					}
					var f *os.File
					f, e = os.Create(file)
					if e == nil {
						_, e = io.Copy(f, d)
						f.Close()
					}
				}
				d.Close()
				if e != nil {
					reply("550 failed")
				} else {
					reply("226 OK")
				}
			case "RNFR":
				old = file
				reply("350 ready")
			case "RNTO":
				if os.Rename(old, file) != nil {
					reply("550 failed")
				} else {
					reply("250 OK")
				}
			case "MKD":
				if os.Mkdir(file, 0700) != nil {
					reply("550 failed")
				} else {
					reply("257 created")
				}
			case "DELE":
				os.Remove(file)
				reply("250 OK")
			case "QUIT":
				reply("221 bye")
				return
			default:
				reply("502 unsupported")
			}
		}
	})
}
func TestRemoteSyncMatrix(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	if _, e := issuePermit(networkSync, true, nil); e == nil {
		t.Fatal("offline permit")
	}
	if e := privacySave(privacyPolicy{Mode: 2, FileSync: true, Days: 7}); e != nil {
		t.Fatal(e)
	}
	g, e := issuePermit(networkSync, false, nil)
	if e != nil {
		t.Fatal(e)
	}
	a, b := t.TempDir(), t.TempDir()
	ftpA, ftpB := syncTestFTP(t, a), syncTestFTP(t, b)
	sshA, sshB := syncTestSFTP(t), syncTestSFTP(t)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	run := func(task syncTask, preview bool, plan *syncPreview) syncResult {
		t.Helper()
		r := syncResult{preview: preview}
		if err := task.runRemote(ctx, g, plan, &r); err != nil {
			t.Fatalf("%s to %s: %v", task.Ends[0].label(), task.Ends[1].label(), err)
		}
		return r
	}
	source := t.TempDir()
	if e := os.Mkdir(filepath.Join(source, "旅行"), 0700); e != nil {
		t.Fatal(e)
	}
	photo := filepath.Join("旅行", "日落.jpg")
	syncTestWrite(t, filepath.Join(source, photo), "sunset")
	task := syncTask{Name: "远程", A: source, B: "/", Kind: 1, Recursive: true, Ends: [2]syncEndpoint{{}, ftpA}}
	pre := run(task, true, nil)
	if len(pre.plan.Rows) != 1 {
		t.Fatal(pre)
	}
	if _, e := os.Stat(filepath.Join(a, photo)); !os.IsNotExist(e) {
		t.Fatal("preview wrote")
	}
	run(task, false, &pre.plan)
	syncTestRead(t, filepath.Join(a, photo), "sunset")
	task.A = "/"
	for _, pair := range [][2]syncEndpoint{{ftpA, sshA}, {sshA, sshB}, {sshB, ftpB}, {ftpB, ftpA}} {
		task.Ends = pair
		task.Base = nil
		r := run(task, false, nil)
		if r.done+r.identical != 1 {
			t.Fatal(r)
		}
		if r = run(task, false, nil); r.identical != 1 || r.done != 0 {
			t.Fatal(r)
		}
	}
	syncTestRead(t, filepath.Join(b, photo), "sunset")
	task.Ends = [2]syncEndpoint{sshA, {}}
	task.B = t.TempDir()
	task.Both = true
	r := run(task, false, nil)
	task.Base = r.plan.Same
	syncTestRead(t, filepath.Join(task.B, photo), "sunset")
	syncTestWrite(t, filepath.Join(task.B, photo), "changed photo")
	r = run(task, false, nil)
	if r.done != 1 {
		t.Fatal(r)
	}
	r = run(task, false, nil)
	if r.identical != 1 {
		t.Fatal(r)
	}
	task.Ends[0].Pin = "SHA256:wrong"
	if err := task.runRemote(ctx, g, nil, &syncResult{}); err == nil {
		t.Fatal("wrong host accepted")
	}
	task.Ends[0].Pin = "probe"
	var pin *syncHostKey
	if err := task.runRemote(ctx, g, nil, &syncResult{}); !errors.As(err, &pin) || pin.pin != sshA.Pin {
		t.Fatalf("host key: %v", err)
	}
	if e = privacySave(defaultPrivacy()); e != nil {
		t.Fatal(e)
	}
	if e = task.runRemote(ctx, g, nil, &syncResult{}); !errors.Is(e, errOffline) {
		t.Fatal(e)
	}
}
func TestRemoteSyncInterruption(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	if e := privacySave(privacyPolicy{Mode: 2, FileSync: true, Days: 7}); e != nil {
		t.Fatal(e)
	}
	grant, e := issuePermit(networkSync, true, nil)
	if e != nil {
		t.Fatal(e)
	}
	local, remote := t.TempDir(), t.TempDir()
	ep := syncTestFTP(t, remote)
	task := syncTask{Name: "故障测试", A: local, B: "/", Kind: 1, Ends: [2]syncEndpoint{{}, ep}, Recursive: true}
	ctx := context.Background()
	for _, root := range []string{local, remote} {
		if e := os.Mkdir(filepath.Join(root, "断流"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	src := filepath.Join(local, "断流", "demo.txt")
	dst := filepath.Join(remote, "断流", "demo.txt")
	syncTestWrite(t, src, "new version")
	syncTestWrite(t, dst, "old")
	preview := syncResult{preview: true}
	if e = task.runRemote(ctx, grant, nil, &preview); e != nil {
		t.Fatal(e)
	}
	syncTestWrite(t, dst, "edited outside")
	if e = task.runRemote(ctx, grant, &preview.plan, &syncResult{}); e == nil || !strings.Contains(e.Error(), "已变化") {
		t.Fatal(e)
	}
	syncTestRead(t, dst, "edited outside")
	if e = task.runRemote(ctx, grant, nil, &syncResult{}); e == nil {
		t.Fatal("broken transfer succeeded")
	}
	syncTestRead(t, dst, "edited outside")
	scoped, stop, e := syncNetworkContext(ctx, grant)
	if e != nil {
		t.Fatal(e)
	}
	defer stop()
	if e = privacySave(defaultPrivacy()); e != nil {
		t.Fatal(e)
	}
	select {
	case <-scoped.Done():
	case <-time.After(time.Second):
		t.Fatal("live grant not revoked")
	}
}
func TestRemoteSyncDialog(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	initStyle()
	defer freeStyle()
	old := syncManager
	syncManager = syncService{}
	defer func() { syncManager.stop(); syncManager = old }()
	if e := openFileSync(); e != nil {
		t.Fatal(e)
	}
	u := syncUI
	if e := u.action(38); e != nil {
		t.Fatal(e)
	}
	if privacyView == nil || privacyView.page != pvNetwork {
		t.Fatal("permissions page")
	}
	setSelection(privacyView.controls[pvMode], 2)
	send(privacyView.h, wmCommand, pvMode|1<<16, 0)
	setTick(privacyView.controls[pvSync], true)
	send(privacyView.h, wmCommand, pvSync, 0)
	closePrivacyCenter()
	if !networkPolicy().allows(networkSync, false) {
		t.Fatal("custom sync permission failed")
	}
	ep := syncTestSFTP(t)
	setText(u.controls[24], t.TempDir())
	if e := u.editEndpoint(1, "SFTP"); e != nil {
		t.Fatal(e)
	}
	d := endpointUI
	for i, v := range []string{ep.Host, ep.Port, ep.User, "fixture-password", "/", ep.Pin} {
		setText(d.fields[i], v)
	}
	send(d.h, wmCommand, 70, 0)
	waitPhotoLibrary(t, func() bool { send(d.h, wmTimer, 1, 0); return d.done == nil })
	if !strings.Contains(editText(d.status), "成功") {
		t.Fatal(editText(d.status))
	}
	send(d.h, wmCommand, 72, 0)
	if endpointUI != nil || !u.draft.remote() {
		t.Fatal("connection selection failed")
	}
	if selected(u.controls[49]) != 3 {
		t.Fatal("default worker count")
	}
	setSelection(u.controls[49], 1)
	send(u.h, wmCommand, 49|1<<16, 0)
	send(u.h, wmCommand, 50, 0)
	if err := u.save(); err != nil {
		t.Fatal(err)
	}
	data, err := privacyReadFile(dataPath(syncSettings))
	if err != nil || strings.Contains(string(data), "fixture-password") {
		t.Fatal("credential was not sealed")
	}
	var restored syncService
	if err = restored.load(); err != nil || len(restored.Tasks) != 1 {
		t.Fatal(err)
	}
	if restored.Tasks[0].RemoteWorkers != 2 || !restored.Tasks[0].FullCheck {
		t.Fatal("remote options not persisted")
	}
	grant, err := issuePermit(networkSync, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err = restored.Tasks[0].runRemote(context.Background(), grant, nil, &syncResult{preview: true}); err != nil {
		t.Fatal(err)
	}
	if dest := os.Getenv("WF_REMOTE_CAPTURE"); dest != "" {
		oldWindow := mainWindow
		mainWindow = u.h
		defer func() { mainWindow = oldWindow }()
		capturePlayer(t, dest, syncWidth, syncHeight)
	}
}

func syncTestGrant(t *testing.T) networkPermit {
	t.Helper()
	privateTest(t)
	if e := privacySave(privacyPolicy{Mode: 2, FileSync: true, Days: 7}); e != nil {
		t.Fatal(e)
	}
	g, e := issuePermit(networkSync, true, nil)
	if e != nil {
		t.Fatal(e)
	}
	return g
}

func syncMeasured(t *testing.T, g networkPermit, task syncTask, preview bool, plan *syncPreview) (syncResult, syncStats) {
	t.Helper()
	m := &syncMeter{}
	ctx, cancel := context.WithTimeout(context.WithValue(context.Background(), syncMeterKey{}, m), 45*time.Second)
	defer cancel()
	r := syncResult{preview: preview}
	if e := task.runRemote(ctx, g, plan, &r); e != nil {
		t.Fatal(e)
	}
	return r, m.snapshot()
}

func TestRemoteSyncIncremental(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := syncTestGrant(t)
	for _, ep := range []syncEndpoint{syncTestFTP(t, t.TempDir()), syncTestSFTP(t)} {
		task := syncTask{Name: "loopback", A: t.TempDir(), B: "/", Kind: 1, Recursive: true, Both: true, Ends: [2]syncEndpoint{{}, ep}}
		payload := strings.Repeat("abc123", 16000)
		const files = 16
		for i := range files {
			dir := filepath.Join(task.A, "shared", fmt.Sprint(i%4))
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			syncTestWrite(t, filepath.Join(dir, fmt.Sprintf("%d.jpg", i)), payload)
		}
		plan, _ := syncMeasured(t, g, task, true, nil)
		if len(plan.plan.Rows) != files {
			t.Fatal("missing preview additions")
		}
		first, st := syncMeasured(t, g, task, false, &plan.plan)
		if first.done != files || len(first.plan.Same) != files || st.Applied != files || st.Bytes != int64(files*len(payload)) || st.Workers != 4 {
			t.Fatal(ep.Protocol, st)
		}
		task.Base = first.plan.Same
		warm, st := syncMeasured(t, g, task, false, nil)
		if st.Reused != files || st.Verified != 0 || st.Bytes != 0 || warm.identical != files || len(warm.plan.Rows) > 0 {
			t.Fatal(ep.Protocol, st)
		}
		task.FullCheck = true
		full, st := syncMeasured(t, g, task, false, nil)
		if st.Compared != files || st.Verified != int64(2*files*len(payload)) || full.identical != files {
			t.Fatal(ep.Protocol, st)
		}
		task.FullCheck = false
		task.Base = full.plan.Same
		name := filepath.Join(task.A, "shared", "0", "0.jpg")
		changed := "x" + payload[1:]
		syncTestWrite(t, name, changed)
		later := time.Now().Add(time.Minute)
		if err := os.Chtimes(name, later, later); err != nil {
			t.Fatal(err)
		}
		quick, st := syncMeasured(t, g, task, false, nil)
		if quick.done != 0 || quick.identical != files || st.Reused != files || st.Compared != 0 || st.Bytes != 0 || st.Verified != 0 {
			t.Fatal("same length with a new modification time", ep.Protocol, st)
		}
		task.Base = quick.plan.Same
		task.FullCheck = true
		delta, st := syncMeasured(t, g, task, false, nil)
		if delta.done != 1 || st.Reused != 0 || st.Compared != files || st.Bytes != int64(len(payload)) {
			t.Fatal(ep.Protocol, st)
		}
		task.Base = delta.plan.Same
		task.FullCheck = true
		final, _ := syncMeasured(t, g, task, true, nil)
		if final.identical != files {
			t.Fatal("incorrect upload", ep.Protocol)
		}
		// Download through the reverse direction, including multi-packet
		// reads and creation of shared parent directories.
		download := task
		download.Base = nil
		download.A = t.TempDir()
		received, rx := syncMeasured(t, g, download, false, nil)
		if received.done != files || rx.Bytes != int64(files*len(payload)) {
			t.Fatal("incomplete reverse transfer", rx)
		}
		syncTestRead(t, filepath.Join(download.A, "shared", "0", "0.jpg"), changed)
		// Same length and preserved mtime: full mode still sees the edit.
		syncTestWrite(t, name, payload)
		if err := os.Chtimes(name, later, later); err != nil {
			t.Fatal(err)
		}
		task.Base = final.plan.Same
		manual, _ := syncMeasured(t, g, task, true, nil)
		if len(manual.plan.Rows) != 1 || manual.plan.Rows[0].Action != "更新" {
			t.Fatal("missed preserved timestamp edit")
		}
	}
}

func TestRemoteSyncQuickFirstScan(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	grant := syncTestGrant(t)
	for _, ep := range []syncEndpoint{syncTestFTP(t, t.TempDir()), syncTestSFTP(t)} {
		task := syncTask{Name: "first", A: t.TempDir(), B: "/", Kind: 1, Recursive: true, Ends: [2]syncEndpoint{{}, ep}}
		name := filepath.Join(task.A, "same.jpg")
		syncTestWrite(t, name, "old")
		syncTestWrite(t, filepath.Join(task.A, "empty.jpg"), "")
		seed, _ := syncMeasured(t, grant, task, false, nil)
		if seed.done != 2 {
			t.Fatal("seed", ep.Protocol, seed.done)
		}
		syncTestWrite(t, name, "new")
		for _, both := range []bool{false, true} {
			task.Both = both
			for _, preview := range []bool{true, false} {
				result, st := syncMeasured(t, grant, task, preview, nil)
				if len(result.plan.Rows) != 0 || result.identical != 2 || st.Reused != 2 || st.Compared != 0 || st.Verified != 0 || st.Bytes != 0 {
					t.Fatal("cold quick scan", ep.Protocol, both, preview, st)
				}
				if preview {
					continue
				}
				strict := task
				strict.Base = result.plan.Same
				strict.FullCheck = true
				full, st := syncMeasured(t, grant, strict, true, nil)
				if len(full.plan.Rows) != 1 || full.plan.Rows[0].Action != "冲突" || st.Compared != 2 || st.Verified != 6 || st.Bytes != 0 {
					t.Fatal("false match must be reviewable", ep.Protocol, full.plan.Rows, st)
				}
			}
		}
		first, _ := syncMeasured(t, grant, task, false, nil)
		task.Base = first.plan.Same
		task.Delete = true
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
		r, _ := syncMeasured(t, grant, task, true, nil)
		if len(r.plan.Rows) != 1 || r.plan.Rows[0].Action != "冲突" {
			t.Fatal("quick match allowed delete", r.plan.Rows)
		}
		if err := os.Mkdir(filepath.Join(task.A, "other"), 0700); err != nil {
			t.Fatal(err)
		}
		syncTestWrite(t, filepath.Join(task.A, "other", "same.jpg"), "new")
		task.Delete = false
		r, _ = syncMeasured(t, grant, task, true, nil)
		if len(r.plan.Rows) != 2 || r.plan.Rows[0].Action != "新增" || r.plan.Rows[1].Action != "新增" {
			t.Fatal("different folders", r.plan.Rows)
		}
	}
}

func TestRemoteSyncPartialBaseline(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	old := map[string]string{"unchanged": "previous", "unseen": "keep"}
	task := syncTask{Name: "partial", A: t.TempDir(), B: "/", Base: old, Ends: [2]syncEndpoint{{}, syncTestFTP(t, t.TempDir())}}
	s := syncService{syncSettingsData: syncSettingsData{Tasks: []syncTask{task}}, cancel: func() {}}
	s.meter = &syncMeter{stats: syncStats{Verified: 4096, Bytes: 512}}
	s.finish(syncResult{err: context.Canceled, plan: syncPreview{Same: map[string]string{"unchanged": "checked", "completed": "copied", syncAlias + "miss": "unfinished"}}})
	if len(s.History) != 1 || !strings.Contains(s.History[0], "校验读取 4.0 KiB · 传输 512 B") {
		t.Fatal("cancelled sync traffic missing", s.History)
	}
	got := s.Tasks[0].Base
	if len(got) != 3 || got["unchanged"] != "checked" || got["unseen"] != "keep" || got["completed"] != "copied" || old["unchanged"] != "previous" {
		t.Fatal(got)
	}
}

func TestRemoteSyncDirectoryPlan(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := syncTestGrant(t)
	a, b := t.TempDir(), t.TempDir()
	for _, root := range []string{a, b} {
		if e := os.Mkdir(filepath.Join(root, "nested"), 0700); e != nil {
			t.Fatal(e)
		}
	}
	syncTestWrite(t, filepath.Join(a, "new.jpg"), "new")
	syncTestWrite(t, filepath.Join(a, "nested", "invalid"), "file")
	if e := os.Mkdir(filepath.Join(b, "nested", "invalid"), 0700); e != nil {
		t.Fatal(e)
	}
	task := syncTask{Name: "plan", A: a, B: "/", Recursive: true, Kind: 1, Ends: [2]syncEndpoint{{}, syncTestFTP(t, b)}}
	if err := task.runRemote(context.Background(), g, nil, &syncResult{}); err == nil || !strings.Contains(err.Error(), "重名") {
		t.Fatal(err)
	}
	if _, e := os.Stat(filepath.Join(b, "new.jpg")); !os.IsNotExist(e) {
		t.Fatal("published before scan completed")
	}
}

func TestRemoteSyncParallelFTP(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := syncTestGrant(t)
	a, b := t.TempDir(), t.TempDir()
	const files = 24
	for i := range files {
		for _, dir := range []string{a, b} {
			syncTestWrite(t, filepath.Join(dir, fmt.Sprintf("%d.txt", i)), "fixture")
		}
	}
	var reads, lists, active, peak atomic.Int32
	ep := syncTestFTPCommands(t, b, func(cmd string) {
		switch cmd {
		case "MLSD":
			lists.Add(1)
		case "RETR":
			reads.Add(1)
			n := active.Add(1)
			for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			time.Sleep(25 * time.Millisecond)
			active.Add(-1)
		}
	})
	task := syncTask{Name: "parallel", A: a, B: "/", Kind: 1, Ends: [2]syncEndpoint{{}, ep}}
	for _, workers := range []int{1, 4, 4} {
		peak.Store(0)
		reads.Store(0)
		lists.Store(0)
		task.RemoteWorkers = workers
		task.FullCheck = task.Base == nil
		start := time.Now()
		r, st := syncMeasured(t, g, task, false, nil)
		t.Logf("workers=%d elapsed=%v simultaneous=%d listings=%d reads=%d reused=%d", workers, time.Since(start), peak.Load(), lists.Load(), reads.Load(), st.Reused)
		if r.identical != files || lists.Load() != 1 {
			t.Fatal(st)
		}
		if task.Base != nil {
			if reads.Load() != 0 || st.Reused != files {
				t.Fatal("read unmodified content", st)
			}
		} else if reads.Load() != files || peak.Load() > int32(workers) || workers > 1 && peak.Load() < 2 {
			t.Fatal("unexpected concurrency", peak.Load())
		}
		if workers == 4 {
			task.Base = r.plan.Same
		}
	}
}

func TestRemoteSyncQuickTraffic(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := syncTestGrant(t)
	a, b := t.TempDir(), t.TempDir()
	const count = 64
	data := strings.Repeat("x", 256<<10)
	for i := range count {
		for _, dir := range []string{a, b} {
			syncTestWrite(t, filepath.Join(dir, fmt.Sprintf("%d.jpg", i)), data)
		}
	}
	var reads, writes atomic.Int32
	ep := syncTestFTPCommands(t, b, func(cmd string) {
		switch cmd {
		case "RETR":
			reads.Add(1)
		case "STOR":
			writes.Add(1)
		}
	})
	task := syncTask{Name: "traffic", A: a, B: "/", Kind: 1, Ends: [2]syncEndpoint{{}, ep}}
	for _, full := range []bool{false, true} {
		task.FullCheck = full
		reads.Store(0)
		start := time.Now()
		result, st := syncMeasured(t, g, task, false, nil)
		t.Logf("full=%v files=%d FTP reads=%d uploads=%d both sides verified=%d copied=%d elapsed=%s", full, count, reads.Load(), writes.Load(), st.Verified, st.Bytes, time.Since(start))
		if result.identical != count || result.done != 0 || st.Bytes != 0 || writes.Load() != 0 {
			t.Fatal("unexpected copy", st)
		}
		if !full && (reads.Load() != 0 || st.Verified != 0) || full && (reads.Load() != count || st.Verified != int64(count*2*len(data))) {
			t.Fatal("unexpected content reads", st)
		}
	}
	task.FullCheck = false
	reads.Store(0)
	syncTestWrite(t, filepath.Join(a, "new.jpg"), "new")
	result, st := syncMeasured(t, g, task, false, nil)
	if result.done != 1 || reads.Load() != 0 || writes.Load() != 1 || st.Bytes != 3 || st.Verified != 0 {
		t.Fatal("only copy missing file", st)
	}
}

func TestRemoteSyncQuickSFTP(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := syncTestGrant(t)
	task := syncTask{Name: "sftp", A: t.TempDir(), B: "/", Both: true, Kind: 1, Ends: [2]syncEndpoint{{}, syncTestSFTP(t)}}
	const count = 64
	data := strings.Repeat("x", 256<<10)
	for i := range count {
		syncTestWrite(t, filepath.Join(task.A, fmt.Sprintf("%d.jpg", i)), data)
	}
	seed, _ := syncMeasured(t, g, task, false, nil)
	if seed.done != count {
		t.Fatal("seed", seed.done)
	}
	// Deliberately compare without any saved history, as on a new computer.
	for _, full := range []bool{false, true} {
		task.FullCheck = full
		start := time.Now()
		r, st := syncMeasured(t, g, task, false, nil)
		t.Logf("SFTP full=%v files=%d both sides verified=%d copied=%d elapsed=%s", full, count, st.Verified, st.Bytes, time.Since(start))
		if r.identical != count || st.Bytes != 0 || r.done != 0 || !full && (st.Verified != 0 || st.Reused != count) || full && st.Verified != int64(2*count*len(data)) {
			t.Fatal(st)
		}
	}
}

func TestRemoteSyncSessionLimit(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := syncTestGrant(t)
	local, remote := t.TempDir(), t.TempDir()
	var connections atomic.Int32
	ep := syncTestFTPServer(t, remote, nil, func() bool { return connections.Add(1) <= 2 })
	task := syncTask{Name: "capacity", A: local, B: "/", Kind: 1, Recursive: true, RemoteWorkers: 8, Ends: [2]syncEndpoint{{}, ep}}
	for i := range 8 {
		dir := filepath.Join(local, fmt.Sprint(i))
		if e := os.Mkdir(dir, 0700); e != nil {
			t.Fatal(e)
		}
		syncTestWrite(t, filepath.Join(dir, "new.jpg"), "new")
	}
	r, st := syncMeasured(t, g, task, false, nil)
	if connections.Load() != 3 || r.done != 8 || st.Workers != 2 {
		t.Fatal("session limit not respected", connections.Load(), st)
	}
	for i := range 8 {
		syncTestRead(t, filepath.Join(remote, fmt.Sprint(i), "new.jpg"), "new")
	}
}

func TestRemoteSyncCancelDuringComparison(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := syncTestGrant(t)
	local, remote := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ep := syncTestFTPCommands(t, remote, func(cmd string) {
		if cmd == "RETR" {
			cancel()
		}
	})
	task := syncTask{Name: "cancel", FullCheck: true, A: local, B: "/", Kind: 1, Ends: [2]syncEndpoint{{}, ep}}
	for i := range 12 {
		for _, dir := range []string{local, remote} {
			syncTestWrite(t, filepath.Join(dir, fmt.Sprint(i)), "test")
		}
	}
	syncTestWrite(t, filepath.Join(local, "new.jpg"), "new")
	r := syncResult{}
	if e := task.runRemote(ctx, g, nil, &r); e == nil || ctx.Err() != context.Canceled || r.done != 0 {
		t.Fatal(e, r.done)
	}
	if _, e := os.Stat(filepath.Join(remote, "new.jpg")); !os.IsNotExist(e) {
		t.Fatal("cancelled comparison published a file")
	}
}
