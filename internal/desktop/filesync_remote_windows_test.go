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
	return syncLoopback(t, "FTP", func(c net.Conn) {
		r := bufio.NewScanner(c)
		reply := func(s string) { fmt.Fprint(c, s+"\r\n") }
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
