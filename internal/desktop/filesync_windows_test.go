package desktop

import (
	"context"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func syncTestWrite(t *testing.T, path, data string) {
	t.Helper()
	if e := os.WriteFile(path, []byte(data), 0600); e != nil {
		t.Fatal(e)
	}
}
func syncTestRead(t *testing.T, path, want string) {
	t.Helper()
	if b, e := os.ReadFile(path); e != nil || string(b) != want {
		t.Fatal(path, string(b), e)
	}
}
func TestFileSyncChanges(t *testing.T) {
	ctx := context.Background()
	a, b := t.TempDir(), t.TempDir()
	task := syncTask{Name: "测试", A: a, B: b, Recursive: true}
	x, y := filepath.Join(a, "a.JPG"), filepath.Join(b, "a.JPG")
	syncTestWrite(t, x, "initial")
	syncTestWrite(t, filepath.Join(a, "skip.txt"), "skip")
	run := func(action string, reverse bool) {
		t.Helper()
		p, e := task.scan(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if action == "" {
			if len(p.Rows) != 0 {
				t.Fatal(p.Rows)
			}
		} else if len(p.Rows) != 1 || p.Rows[0].Action != action || p.Rows[0].Reverse != reverse {
			t.Fatal(p.Rows)
		}
		if _, _, e = p.apply(ctx, task); e != nil {
			t.Fatal(e)
		}
		task.Base = p.Same
	}
	run("新增", false)
	syncTestRead(t, y, "initial")
	run("", false)
	task.Both = true
	syncTestWrite(t, y, "changed")
	run("更新", true)
	syncTestRead(t, x, "changed")
	syncTestWrite(t, x, "left")
	syncTestWrite(t, y, "rght")
	run("冲突", false)
	syncTestRead(t, x, "left")
	syncTestRead(t, y, "rght")
	syncTestWrite(t, y, "left")
	run("", false)
	task.Delete = true
	if e := os.Remove(y); e != nil {
		t.Fatal(e)
	}
	run("删除", true)
	backups, err := filepath.Glob(filepath.Join(a, syncArchive, "*", "a.JPG"))
	if err != nil || len(backups) != 2 {
		t.Fatal("expected distinct update and deletion archives", backups, err)
	}
	run("", false)
	if _, e := os.Stat(x); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	task.Kind = 2
	task.Extensions = "*.TXT, png"
	run("新增", false)
	syncTestRead(t, filepath.Join(b, "skip.txt"), "skip")
}
func TestFileSyncStalePreview(t *testing.T) {
	ctx := context.Background()
	a, b := t.TempDir(), t.TempDir()
	task := syncTask{Name: "测试", A: a, B: b, Kind: 1}
	x, y := filepath.Join(a, "data"), filepath.Join(b, "data")
	syncTestWrite(t, x, "first")
	p, e := task.scan(ctx)
	if e != nil {
		t.Fatal(e)
	}
	syncTestWrite(t, y, "later")
	if _, _, e = p.apply(ctx, task); e == nil {
		t.Fatal("stale write")
	}
	syncTestRead(t, y, "later")
	p, e = task.scan(ctx)
	if e != nil || len(p.Rows) != 1 || p.Rows[0].Action != "冲突" {
		t.Fatal(p, e)
	}
	p.Rows[0].Action = "更新"
	syncTestWrite(t, y, "newer")
	if _, _, e = p.apply(ctx, task); e == nil {
		t.Fatal("stale overwrite")
	}
	syncTestRead(t, y, "newer")
	task.B = filepath.Join(a, "sub")
	if _, e = task.scan(ctx); e == nil {
		t.Fatal("nested folders")
	}
}
func TestFileSyncNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	initStyle()
	defer freeStyle()
	old := syncManager
	syncManager = syncService{}
	defer func() { syncManager.stop(); syncManager = old }()
	if ok, e := navCommand(idFileSync); !ok || e != nil {
		t.Fatal(ok, e)
	}
	u := syncUI
	a, b := t.TempDir(), t.TempDir()
	for i, name := range []string{"雪山.jpg", "湖畔.png", "极光.jpg"} {
		catTestPNG(t, a, name, 88+i, 64, color.RGBA{80, 155, 185, 255})
	}
	raw, err := os.ReadFile(filepath.Join(a, "极光.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-1] ^= 1
	syncTestWrite(t, filepath.Join(b, "极光.jpg"), string(raw))
	setText(u.controls[24], a)
	setText(u.controls[25], b)
	send(u.h, wmCommand, 21, 0)
	if len(syncManager.Tasks) != 1 {
		t.Fatal(u.notice)
	}
	syncManager.stop()
	syncManager = syncService{}
	if e := openFileSync(); e != nil {
		t.Fatal(e)
	}
	u = syncUI
	if u.index != 0 || editText(u.controls[24]) != a {
		t.Fatal("task not restored")
	}
	send(u.h, wmCommand, 37, 0)
	waitPhotoLibrary(t, func() bool { syncManager.tick(); return syncManager.result == nil })
	if u.plan == nil || len(u.plan.Rows) != 3 {
		t.Fatal(u.notice, u.plan)
	}
	if _, ok := themeWindows.Load(u.h); !ok {
		t.Fatal("sync window does not receive theme changes")
	}
	previous := appearance
	defer func() { appearance = previous; repaintTheme() }()
	for _, theme := range []struct{ mode, preset int }{{2, 0}, {1, 1}, {1, 0}} {
		appearance.Theme, appearance.Preset = theme.mode, theme.preset
		repaintTheme()
		dc, _, _ := user.NewProc("GetDC").Call(u.h)
		brush := send(u.h, 0x133, dc, u.controls[24])
		color, _, _ := gdi.NewProc("GetBkColor").Call(dc)
		user.NewProc("ReleaseDC").Call(u.h, dc)
		if brush == 0 || color != rgb(white) || darkUI != (theme.mode == 2) {
			t.Fatalf("sync input did not follow theme %+v", theme)
		}
	}
	if path := os.Getenv("WF_SYNC_CAPTURE"); path != "" {
		time.Sleep(250 * time.Millisecond)
		oldWindow := mainWindow
		mainWindow = u.h
		defer func() { mainWindow = oldWindow }()
		capturePlayer(t, path, syncWidth, syncHeight)
	}
	u.selectTask(0)
	if editText(u.controls[48]) != "启动同步" {
		t.Fatal("start action unavailable")
	}
	send(u.h, wmCommand, 48, 0)
	if syncManager.result == nil || editText(u.controls[47]) != "取消" {
		t.Fatal("no active transfer")
	}
	if path := os.Getenv("WF_SYNC_PROGRESS"); path != "" {
		oldWindow := mainWindow
		mainWindow = u.h
		defer func() { mainWindow = oldWindow }()
		capturePlayer(t, path, syncWidth, syncHeight)
	}
	waitPhotoLibrary(t, func() bool { syncManager.tick(); return syncManager.result == nil })
	if len(syncManager.History) != 1 || len(syncManager.Tasks[0].Base) != 2 {
		t.Fatal(u.notice)
	}
	syncTestRead(t, filepath.Join(b, "极光.jpg"), string(raw))
}
func TestFileSyncDeleteAndModify(t *testing.T) {
	for _, both := range []bool{false, true} {
		task := syncTask{Name: "照片", A: t.TempDir(), B: t.TempDir(), Both: both, Delete: true}
		ctx := context.Background()
		a, b := filepath.Join(task.A, "a.jpg"), filepath.Join(task.B, "a.jpg")
		syncTestWrite(t, a, "image")
		syncTestWrite(t, b, "image")
		p, e := task.scan(ctx)
		if e != nil {
			t.Fatal(e)
		}
		task.Base = p.Same
		if e = os.Remove(a); e != nil {
			t.Fatal(e)
		}
		original, err := os.Stat(b)
		if err != nil {
			t.Fatal(err)
		}
		syncTestWrite(t, b, "edited")
		p, e = task.scan(ctx)
		if e != nil || len(p.Rows) != 1 || p.Rows[0].Action != "冲突" {
			t.Fatal(p, e)
		}
		if _, skip, e := p.apply(ctx, task); e != nil || skip != 1 {
			t.Fatal(skip, e)
		}
		syncTestRead(t, b, "edited")
		syncTestWrite(t, b, "image")
		if err := os.Chtimes(b, original.ModTime(), original.ModTime()); err != nil {
			t.Fatal(err)
		}
		p, e = task.scan(ctx)
		if e != nil || len(p.Rows) != 1 || p.Rows[0].Action != "删除" {
			t.Fatal(p, e)
		}
		if _, _, e = p.apply(ctx, task); e != nil {
			t.Fatal(e)
		}
		files, e := filepath.Glob(filepath.Join(task.B, syncArchive, "*", "a.jpg"))
		if e != nil || len(files) != 1 {
			t.Fatal(files, e)
		}
		syncTestRead(t, files[0], "image")
	}
}
func TestFileSyncRestart(t *testing.T) {
	task := syncTask{Name: "全部", A: t.TempDir(), B: t.TempDir(), Recursive: true, Kind: 1, Both: true}
	ctx := context.Background()
	for _, root := range []string{task.A, task.B} {
		if e := os.Mkdir(filepath.Join(root, "子目录"), 0755); e != nil {
			t.Fatal(e)
		}
	}
	a, b := filepath.Join(task.A, "子目录", "test.txt"), filepath.Join(task.B, "子目录", "test.txt")
	syncTestWrite(t, a, "version A")
	syncTestWrite(t, b, "version B")
	p, e := task.scan(ctx)
	if e != nil || len(p.Rows) != 1 {
		t.Fatal(p, e)
	}
	p.Rows[0].KeepBoth = true
	p.Rows[0].Action = "保留双方"
	if _, _, e = p.apply(ctx, task); e != nil {
		t.Fatal(e)
	}
	task.Base = p.Same
	for _, root := range []string{task.A, task.B} {
		syncTestRead(t, filepath.Join(root, "子目录", "test_v1.txt"), "version A")
		syncTestRead(t, filepath.Join(root, "子目录", "test_v2.txt"), "version B")
	}
	a = filepath.Join(task.A, "子目录", "test_v1.txt")
	b = filepath.Join(task.B, "子目录", "test_v1.txt")
	p, e = task.scan(ctx)
	if e != nil || len(p.Rows) != 0 || len(p.Same) != 2 {
		t.Fatal(p, e)
	}
	syncTestWrite(t, a, "modified")
	p, e = task.scan(ctx)
	if e != nil || len(p.Rows) != 1 || p.Rows[0].Action != "更新" {
		t.Fatal(p, e)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, _, e = p.apply(canceled, task); e == nil {
		t.Fatal("canceled task executed")
	}
	syncTestRead(t, b, "version A")
}
func TestFileSyncSchedule(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	s := syncService{}
	if e := s.load(); e != nil {
		t.Fatal(e)
	}
	defer s.stop()
	task := syncTask{Name: "定时同步", A: t.TempDir(), B: t.TempDir(), Kind: 1, Frequency: 1}
	s.Tasks = []syncTask{task}
	s.schedule(0)
	syncTestWrite(t, filepath.Join(task.A, "a.txt"), "one")
	s.tick()
	if s.result != nil {
		t.Fatal("ran before due")
	}
	s.due[0] = time.Now().Add(-time.Second)
	s.tick()
	waitPhotoLibrary(t, func() bool { s.tick(); return s.result == nil })
	syncTestRead(t, filepath.Join(task.B, "a.txt"), "one")
	s.Tasks[0].Frequency = 3
	s.schedule(0)
	if len(s.watches[0]) != 2 {
		t.Fatal("notifications not registered")
	}
	syncTestWrite(t, filepath.Join(task.A, "a.txt"), "two")
	waitPhotoLibrary(t, func() bool { s.tick(); return s.due[0].Before(time.Now().Add(5 * time.Second)) })
	s.due[0] = time.Now().Add(-time.Second)
	waitPhotoLibrary(t, func() bool { s.tick(); return s.result == nil && len(s.History) >= 2 })
	syncTestRead(t, filepath.Join(task.B, "a.txt"), "two")
}

// An exclusive lock on an existing pair makes any premature hash pass fail.
func TestFileSyncMissingBeforeHash(t *testing.T) {
	task := syncTask{Name: "资料", A: t.TempDir(), B: t.TempDir(), Both: true, Recursive: true, Kind: 1}
	for _, dir := range []string{task.A, task.B} {
		syncTestWrite(t, filepath.Join(dir, "a.bin"), "same")
	}
	locked := filepath.Join(task.A, "a.bin")
	h, err := syscall.CreateFile(wide(locked), syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)
	if err = os.Mkdir(filepath.Join(task.A, "nested"), 0755); err != nil {
		t.Fatal(err)
	}
	syncTestWrite(t, filepath.Join(task.A, "nested", "z.bin"), "hello")
	syncTestWrite(t, filepath.Join(task.B, "b.txt"), "world")
	meter := &syncMeter{}
	ctx := context.WithValue(context.Background(), syncMeterKey{}, meter)
	var r syncResult
	p, err := task.compare(ctx, &r)
	if err == nil || r.done != 2 || len(p.Same) != 2 {
		t.Fatal(err, r.done, p)
	}
	syncTestRead(t, filepath.Join(task.B, "nested", "z.bin"), "hello")
	syncTestRead(t, filepath.Join(task.A, "b.txt"), "world")
	st := meter.snapshot()
	if st.Found != 3 || st.Bytes != 10 || st.Done != 2 || st.Pairs != 1 {
		t.Fatal(st)
	}
}
func TestFileSyncStreamingProgress(t *testing.T) {
	task := syncTask{Name: "照片", A: t.TempDir(), B: t.TempDir(), Kind: 1}
	src := filepath.Join(task.A, "photo.raw")
	if err := os.WriteFile(src, make([]byte, 8<<20), 0600); err != nil {
		t.Fatal(err)
	}
	meter := &syncMeter{}
	ctx := context.WithValue(context.Background(), syncMeterKey{}, meter)
	p, e := task.scan(ctx)
	if e != nil || len(p.Rows) != 1 || !p.Rows[0].Left.Pending || meter.snapshot().Current != 0 {
		t.Fatal(p, e)
	}
	if _, e = os.Stat(filepath.Join(task.B, "photo.raw")); !os.IsNotExist(e) {
		t.Fatal("preview wrote a file")
	}
	n, _, e := p.apply(ctx, task)
	st := meter.snapshot()
	if e != nil || n != 1 || st.Bytes != 8<<20 || st.Current != st.Size || st.Done != 1 || p.Same["photo.raw"] == "" || p.Same["photo.raw"][len(p.Same["photo.raw"])-1] != '|' {
		t.Fatal(st, e)
	}
	task.Base = p.Same
	var r syncResult
	meter = &syncMeter{}
	ctx = context.WithValue(context.Background(), syncMeterKey{}, meter)
	p, e = task.compare(ctx, &r)
	if e != nil || len(p.Rows) != 0 || r.identical != 1 || meter.snapshot().Bytes != 0 || meter.snapshot().Compared != 1 {
		t.Fatal(e, r, meter.snapshot())
	}
}
func TestFileSyncSizeBeforeHash(t *testing.T) {
	task := syncTask{Name: "大小比较", A: t.TempDir(), B: t.TempDir(), Kind: 1}
	a, b := filepath.Join(task.A, "same.bin"), filepath.Join(task.B, "same.bin")
	syncTestWrite(t, a, "large")
	syncTestWrite(t, b, "tiny")
	h, e := syscall.CreateFile(wide(b), syscall.GENERIC_READ, 0, nil, syscall.OPEN_EXISTING, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	p, e := task.scan(ctx)
	syscall.CloseHandle(h)
	if e != nil || len(p.Rows) != 1 || p.Rows[0].Action != "更新" || p.Rows[0].Left.Hash != "" || p.Rows[0].Right.Hash != "" {
		t.Fatal(p, e)
	}
	if _, _, e = p.apply(ctx, task); e != nil {
		t.Fatal(e)
	}
	syncTestRead(t, b, "large")
	task.Base = p.Same
	task.Both = true
	syncTestWrite(t, b, "longer")
	p, e = task.scan(ctx)
	if e != nil || len(p.Rows) != 1 || p.Rows[0].Action != "更新" || !p.Rows[0].Reverse {
		t.Fatal(p, e)
	}
	task.Base = nil
	p, e = task.scan(ctx)
	if e != nil || len(p.Rows) != 1 || p.Rows[0].Action != "冲突" {
		t.Fatal(p, e)
	}
}
func TestFileSyncOneWayVersions(t *testing.T) {
	task := syncTask{Name: "备份", A: t.TempDir(), B: t.TempDir(), Kind: 1}
	ctx := context.Background()
	syncTestWrite(t, filepath.Join(task.A, "x.jpg"), "left")
	syncTestWrite(t, filepath.Join(task.B, "x.jpg"), "else")
	syncTestWrite(t, filepath.Join(task.B, "x_v1.jpg"), "old")
	p, e := task.scan(ctx)
	if e != nil || len(p.Rows) != 1 {
		t.Fatal(p, e)
	}
	p.Rows[0].Action = "保留双方"
	p.Rows[0].KeepBoth = true
	if _, _, e = p.apply(ctx, task); e != nil {
		t.Fatal(e)
	}
	task.Base = p.Same
	syncTestRead(t, filepath.Join(task.A, "x.jpg"), "left")
	syncTestRead(t, filepath.Join(task.B, "x_v1.jpg"), "old")
	syncTestRead(t, filepath.Join(task.B, "x_v2.jpg"), "left")
	syncTestRead(t, filepath.Join(task.B, "x_v3.jpg"), "else")
	p, e = task.scan(ctx)
	if e != nil || len(p.Rows) != 0 {
		t.Fatal(p, e)
	}
}
func TestFileSyncPipeline(t *testing.T) {
	a, b := filepath.Join(t.TempDir(), "in"), filepath.Join(t.TempDir(), "out")
	syncTestWrite(t, a, "1234567890123456789")
	src, e := os.Open(a)
	if e != nil {
		t.Fatal(e)
	}
	defer src.Close()
	dst, e := os.Create(b)
	if e != nil {
		t.Fatal(e)
	}
	n, e := syncPipeline(src, dst, make([]byte, 8))
	dst.Close()
	if e != nil || n != 19 {
		t.Fatal(n, e)
	}
	syncTestRead(t, b, "1234567890123456789")
}
