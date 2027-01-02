package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func detailFixture(name, action string, l, r int64) syncChange {
	return syncChange{Left: syncFile{Path: name, Size: l, Pending: l > 0}, Right: syncFile{Path: name, Size: r, Pending: r > 0}, Action: action, Reverse: l == 0 && action == "新增" || r == 0 && action == "删除", KeepBoth: action == "保留双方"}
}

func TestFileSyncDetailsPaths(t *testing.T) {
	task := syncTask{A: "D:\\摄影", B: "E:\\备份"}
	c := detailFixture("山.jpg", "更新", 3, 1)
	c.Left.Path = "D:\\摄影\\秋\\山.jpg"
	c.Right.Path = "E:\\备份\\秋\\山.jpg"
	if got := task.inspectChange(c); got.paths != [2]string{c.Left.Path, c.Right.Path} {
		t.Fatal(got)
	}
	task.B = "/Photos"
	task.Ends[1] = syncEndpoint{Protocol: "SFTP", Host: "nas.home", Port: "22", User: "private", Pin: "private", Secret: "private"}
	c.Left.Path = "秋/山.jpg"
	c.Right.Path = "秋/山_v1.jpg"
	local, remote := "D:\\摄影\\秋\\山.jpg", "sftp://nas.home:22/Photos/秋/山_v1.jpg"
	if got := task.inspectChange(c); got.paths != [2]string{local, remote} {
		t.Fatal(got)
	}
	c.Reverse = true
	if got := task.inspectChange(c); got.paths != [2]string{remote, local} {
		t.Fatal(got)
	}
	if task.canResolve(c, 2) || task.canResolve(c, 5) {
		t.Fatal("one-way task offered invalid resolution")
	}
	c.Action = "删除"
	c.Left.Pending = false
	c.Reverse = false
	if got := task.inspectChange(c); got.paths != [2]string{remote, "sftp://nas.home:22/Photos/秋/.shijing-history"} {
		t.Fatal(got)
	}
	task.A = "/incoming"
	task.Ends[0] = syncEndpoint{Protocol: "FTP", Host: "source", Port: "21"}
	c.Left.Pending = true
	c.Right.Pending = false
	c.Reverse = true
	if got := task.inspectChange(c); got.paths != [2]string{"ftp://source:21/incoming/秋/山.jpg", "ftp://source:21/incoming/秋/.shijing-history"} {
		t.Fatal(got)
	}
	c.Action = "跳过"
	if got := task.inspectChange(c); got.paths[1] != "" {
		t.Fatal(got)
	}
}

func TestFileSyncDetailsProjection(t *testing.T) {
	task := syncTask{Both: true, B: "/", Ends: [2]syncEndpoint{{}, {Protocol: "FTP"}}}
	p := &syncPreview{Rows: []syncChange{
		detailFixture("B/2.jpg", "新增", 0, 4), detailFixture("A/Moon.jpg", "冲突", 3, 5), detailFixture("A/a.jpg", "新增", 7, 0), detailFixture("B/1.jpg", "删除", 0, 8), detailFixture("A/h.jpg", "跳过", 9, 0), detailFixture("B/k.jpg", "保留双方", 10, 1),
	}}
	d := newSyncDetails(task, p)
	if pos := d.rebuild(p); pos != 1 || d.selected != 2 || len(d.rows) != 8 || d.rows[0].count != 3 || d.bytes != 22 || d.executable() != 4 {
		t.Fatal(d)
	}
	d.folded["A"] = true
	if pos := d.rebuild(p); pos != 2 || d.selected != 3 || len(d.rows) != 5 {
		t.Fatal(d)
	}
	d.filter = detailLeft
	d.rebuild(p)
	if d.selected != 0 || len(d.rows) != 2 || d.executable() != 4 || d.bytes != 22 {
		t.Fatal(d)
	}
	clear(d.folded)
	d.filter = detailAll
	d.query = "moon"
	d.rebuild(p)
	if d.selected != 1 || len(d.rows) != 2 || d.rows[0].count != 1 {
		t.Fatal(d)
	}
	d.query = "absent"
	if d.rebuild(p) != -1 || d.selected != -1 || len(d.rows) != 0 {
		t.Fatal(d)
	}
}

func TestFileSyncDetailsNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	g := syncTestGrant(t)
	initStyle()
	defer freeStyle()
	old := syncManager
	syncManager = syncService{}
	defer func() { syncManager.stop(); syncManager = old }()
	local, remote := t.TempDir(), t.TempDir()
	var transfers atomic.Int32
	ep := syncTestFTPCommands(t, remote, func(op string) {
		if op == "RETR" || op == "STOR" {
			transfers.Add(1)
		}
	})
	for _, dir := range []string{local, remote} {
		syncTestWrite(t, filepath.Join(dir, "same.jpg"), "same")
	}
	syncTestWrite(t, filepath.Join(local, "up.jpg"), "local")
	syncTestWrite(t, filepath.Join(remote, "down.jpg"), "remote")
	syncTestWrite(t, filepath.Join(remote, "both.jpg"), "server")
	syncTestWrite(t, filepath.Join(local, "both.jpg"), "pc")
	if err := openFileSync(); err != nil {
		t.Fatal(err)
	}
	u := syncUI
	u.draft.Ends[1] = ep
	u.draft.Both = true
	setText(u.controls[24], local)
	setText(u.controls[25], "/")
	if err := u.action(39); err != nil {
		t.Fatal(err)
	}
	waitPhotoLibrary(t, func() bool { syncManager.tick(); return syncManager.result == nil })
	d := u.detail
	if d == nil || d.same != 1 || d.counts[detailConflict] != 1 || d.executable() != 2 {
		t.Fatal(d, u.notice)
	}
	cmd := func(id int) { send(u.h, wmCommand, uintptr(id), 0) }
	cmd(detailFirst + detailLeft)
	if !strings.HasSuffix(editText(u.controls[detailPathA]), "/down.jpg") || editText(u.controls[detailPathB]) != filepath.Join(local, "down.jpg") {
		t.Fatal("download paths")
	}
	cmd(detailFirst)
	setText(u.controls[detailSearch], "UP.JPG")
	if len(d.rows) != 2 || u.plan.Rows[d.selected].Left.Path != "up.jpg" {
		t.Fatal(d)
	}
	cmd(detailProcess)
	cmd(detailChoice + 3)
	if d.counts[detailSkipped] != 1 || d.executable() != 1 {
		t.Fatal(d)
	}
	setText(u.controls[detailSearch], "")
	cmd(detailFirst + detailConflict)
	cmd(detailProcess)
	cmd(detailChoice + 1)
	if d.selected != -1 || d.counts[detailLeft] != 2 || d.executable() != 2 || len(d.rows) != 0 {
		t.Fatal(d)
	}
	cmd(detailFirst)
	list := u.controls[detailList]
	for i := range 2 {
		send(list, 0x186, 0, 0)
		send(u.h, wmCommand, detailList|1<<16, list)
		if (i == 0) != (d.selected < 0) {
			t.Fatal("fold/unfold", d)
		}
	}
	cmd(detailBack)
	if u.detail != nil || u.plan == nil || transfers.Load() != 0 {
		t.Fatal("browsing triggered a transfer or lost plan", transfers.Load())
	}
	cmd(39)
	if u.detail == nil || u.detail.counts[detailSkipped] != 1 {
		t.Fatal("lost resolution")
	}
	cmd(detailFirst + detailSkipped)
	task := u.draft
	r, _ := syncMeasured(t, g, task, false, u.plan)
	if r.done != 2 {
		t.Fatal(r.done)
	}
	for name, want := range map[string]string{"down.jpg": "remote", "both.jpg": "server"} {
		b, err := os.ReadFile(filepath.Join(local, name))
		if err != nil || string(b) != want {
			t.Fatal(name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(remote, "up.jpg")); !os.IsNotExist(err) {
		t.Fatal("skipped file uploaded")
	}
}

func TestFileSyncDetailsSFTP(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	grant := syncTestGrant(t)
	ep := syncTestSFTP(t)
	task := syncTask{Name: "sftp", A: t.TempDir(), B: "/", Kind: 1, Recursive: true, Both: true, Ends: [2]syncEndpoint{{}, ep}}
	// Use the existing root and a nested path, including spaces and Unicode.
	folder := "山湖 01"
	file := "秋日.jpg"
	if err := os.Mkdir(filepath.Join(task.A, folder), 0700); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(task.A, folder, file)
	syncTestWrite(t, source, "sftp payload")
	plan, _ := syncMeasured(t, grant, task, true, nil)
	remote := "sftp://" + ep.address() + "/" + folder + "/" + file
	if len(plan.plan.Rows) != 1 || task.inspectChange(plan.plan.Rows[0]).paths != [2]string{source, remote} {
		t.Fatal("wrong upload target")
	}
	syncMeasured(t, grant, task, false, &plan.plan)
	task.A = t.TempDir()
	download, _ := syncMeasured(t, grant, task, true, nil)
	target := filepath.Join(task.A, folder, file)
	if len(download.plan.Rows) != 1 || task.inspectChange(download.plan.Rows[0]).paths != [2]string{remote, target} {
		t.Fatal("wrong download target")
	}
	syncMeasured(t, grant, task, false, &download.plan)
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "sftp payload" {
		t.Fatal("unexpected file", err)
	}
	equal, st := syncMeasured(t, grant, task, true, nil)
	d := newSyncDetails(task, &equal.plan)
	if d.rebuild(&equal.plan) != -1 || d.executable() != 0 || d.same != 1 || st.Verified != 0 {
		t.Fatal("unexpected matching plan", d, st)
	}
}

func TestFileSyncDetailsLarge(t *testing.T) {
	task := syncTask{Ends: [2]syncEndpoint{{}, {Protocol: "FTP"}}}
	p := &syncPreview{}
	for i := range 100000 {
		p.Rows = append(p.Rows, detailFixture(fmt.Sprintf("%03d/%06d.jpg", i/1000, i), "新增", 1, 0))
	}
	d := newSyncDetails(task, p)
	d.query = "099999"
	if d.rebuild(p) != 1 || len(d.rows) != 2 || d.selected != 99999 || d.bytes != 100000 {
		t.Fatal(d.selected, len(d.rows))
	}
}

// Exercise the actual embedded controls with a deterministic preview. All
// thumbnails are generated in memory. No connection to the example NAS.
func testEmbeddedSyncDetails(t *testing.T, u *syncWindow, take func(string), resize func(uintptr, uintptr)) {
	t.Helper()
	draft, plan, tasks, index, notice := u.draft, u.plan, syncManager.Tasks, u.index, u.notice
	setTask := func(task syncTask, preview *syncPreview, list []syncTask, i int, message string) {
		u.loading = true
		u.draft, u.plan, syncManager.Tasks, u.index, u.notice = task, preview, list, i, message
		setText(u.controls[20], task.Name)
		setText(u.controls[24], task.A)
		setText(u.controls[25], task.B)
		u.loading = false
		u.page = 0
		u.refresh()
	}
	defer setTask(draft, plan, tasks, index, notice)
	task := syncTask{Name: "旅行照片备份", A: "D:\\摄影\\旅行照片", B: "/Photos/Travel", Ends: [2]syncEndpoint{{}, {Protocol: "SFTP", Host: "nas.home", Port: "22"}}, Both: true, Delete: true, Recursive: true}
	p := &syncPreview{Same: map[string]string{}}
	for i := range 3000 {
		p.Same[fmt.Sprint(i)] = "fixture"
	}
	for i, dir := range []string{"01 川西 · 秋日", "02 云南 · 洱海", "03 海边日落", "04 城市夜景"} {
		for j := range 7 {
			name := fmt.Sprintf("%s/DSC_%04d.jpg", dir, 834+i*100+j)
			action, l, r := "新增", int64(6000000+i*830000+j*643200), int64(0)
			switch j {
			case 1, 5:
				l, r = 0, l
			case 2:
				action, r = "更新", l-1600000
			case 3:
				if i < 2 {
					action, r = "冲突", l+750000
				}
			case 6:
				if i >= 2 {
					action, l, r = "删除", 0, l
				}
			}
			p.Rows = append(p.Rows, detailFixture(name, action, l, r))
			if l > 0 {
				img := sampleScenery(144, 96, i*7+j)
				for k := 0; k < len(img.Pix); k += 4 {
					img.Pix[k], img.Pix[k+2] = img.Pix[k+2], img.Pix[k]
				}
				u.thumbs.mu.Lock()
				u.thumbs.cache[task.detailPath(0, name)] = img
				u.thumbs.mu.Unlock()
			}
		}
	}
	setTask(task, p, []syncTask{task}, 0, "已跳过 3000 个相同的文件")
	take("01-变更预览")
	resize(960, 650)
	for _, id := range []int{48, 37, 39} {
		b, page := windowBounds(u.controls[id]), windowBounds(u.h)
		if b.Left < page.Left || b.Right > page.Right || b.Top < page.Top || b.Bottom > page.Bottom {
			t.Fatalf("compact preview %d %v %v", id, b, page)
		}
	}
	take("05-小窗口同步预览")
	resize(1920, 1009)
	cmd := func(id int) { send(u.h, wmCommand, uintptr(id), 0) }
	cmd(39)
	if u.detail == nil || u.detail.executable() != 26 {
		t.Fatal("embedded detail preview")
	}
	check := func() {
		list := windowBounds(u.controls[detailList])
		step := int32(send(u.controls[detailList], 0x1a1, 0, 0))
		if step < detailStep || (list.Bottom-list.Top)%step != 0 {
			t.Fatal("partial list row", list, step)
		}
		path := windowBounds(u.controls[detailPathB])
		action := windowBounds(u.controls[48])
		if list.Right-list.Left < 700 || list.Bottom-list.Top < 140 || list.Bottom >= path.Top || path.Bottom >= action.Top {
			t.Fatal("embedded list overlaps inspector", list, path, action)
		}
	}
	check()
	take("02-同步详情")
	resize(960, 650)
	check()
	take("06-小窗口同步详情")
	resize(1920, 1009)
	cmd(detailFirst + detailConflict)
	cmd(detailProcess)
	if !u.detail.choosing || u.detail.selected != 3 {
		t.Fatal("wrong conflict")
	}
	check()
	take("03-冲突处理")
	resize(960, 650)
	check()
	if !u.detail.choosing || u.detail.selected != 3 {
		t.Fatal("resize lost conflict selection")
	}
	take("07-小窗口冲突处理")
	resize(1920, 1009)
	cmd(detailFirst + detailLeft)
	resize(1366, 768)
	check()
	take("04-下载方向")
	resize(1920, 1009)
	cmd(detailBack)
	if u.detail != nil || u.plan != p {
		t.Fatal("lost preview on return")
	}
}
