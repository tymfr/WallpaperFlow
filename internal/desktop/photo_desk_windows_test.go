package desktop

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func TestPhotoDeskRoutes(t *testing.T) {
	seen := map[uintptr]bool{}
	for _, slot := range []int{1, 3} {
		for _, group := range navigation[slot] {
			for _, it := range group.items {
				_, sec, ok := workLookup(it.id)
				if !ok || sec != -1 && sec != slot/2 {
					t.Errorf("missing %v", it)
				}
			}
		}
	}
	for _, g := range workNav {
		for _, a := range g {
			if seen[a.id] {
				t.Fatal("duplicate", a)
			}
			seen[a.id] = true
		}
	}
}
func TestPhotoDeskCompareGeometry(t *testing.T) {
	for _, s := range []point{{660, 480}, {729, 596}, {1216, 870}, {1600, 940}} {
		for _, advanced := range []bool{false, true} {
			a := deskCullSize(s.X, s.Y, advanced)
			for _, n := range deskColumns {
				for i := range n {
					b := a.tile(i, n)
					if b.Top < 60 || b.Left < 16 || b.Bottom > a.bar || b.Right > a.right || b.Bottom-b.Top <= 65 || b.Right-b.Left <= 8 {
						t.Fatal(a, b)
					}
					for j := range i {
						r := a.tile(j, n)
						if b.Left < r.Right && b.Right > r.Left && b.Top < r.Bottom && b.Bottom > r.Top {
							t.Fatal("overlap", a, r, b)
						}
					}
				}
			}
			if a.film > 0 {
				for _, first := range []int{0, 9, 18, 27} {
					start, n := a.strip(first, 29)
					if start > first || start+n < min(first+9, 29) || start+n > 29 || a.thumb(n-1).Right > a.w-16 {
						t.Fatal(a, first, start, n)
					}
				}
			}
		}
	}
}
func TestPhotoDeskSelectionCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var n atomic.Int64
	set := scanWorkSelection(ctx, []string{"missing.png"}, &n)
	if set.err != context.Canceled || len(set.shots) > 0 || n.Load() != 0 {
		t.Fatal(set.err, n.Load())
	}
}
func TestPhotoDeskNative(t *testing.T) {
	// The application owns process-wide Win32 classes and worker registries.
	if os.Getenv("WF_PHOTO_DESK_CHILD") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPhotoDeskNative$", "-test.timeout=90s", "-test.v")
		cmd.Env = append(os.Environ(), "WF_PHOTO_DESK_CHILD=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("native desk: %v\n%s", err, out)
		}
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	oldSync := syncManager
	syncManager = syncService{}
	defer func() { syncManager.stop(); syncManager = oldSync }()
	if err := privacySave(privacyPolicy{Mode: 2, FileSync: true, Days: 7}); err != nil {
		t.Fatal(err)
	}
	oldJobs, oldJobsUI := jobs, jobsUI
	jobs = jobsState{}
	jobsStart()
	defer func() { jobsPrivate(); jobsStop(); jobs, jobsUI = oldJobs, oldJobsUI; photoLibraryClose() }()
	old, oldBoard, oldHero, oldBounds, oldFlow, oldSetup, oldReady := mainWindow, board, hero, setupBounds, flow, needsSetup, catalogReady
	defer func() {
		mainWindow, board, hero, setupBounds, flow, needsSetup, catalogReady = old, oldBoard, oldHero, oldBounds, oldFlow, oldSetup, oldReady
	}()
	needsSetup = false
	dir := t.TempDir()
	for i := range 14 {
		f, err := os.Create(filepath.Join(dir, fmt.Sprintf("山湖-%02d.png", i)))
		if err != nil {
			t.Fatal(err)
		}
		err = png.Encode(f, sampleScenery(640, 420, i))
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	current.Directories = []string{dir}
	if err := catalogStart(t.TempDir(), current.Directories); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catTestWait(t, 10, func(items []CatalogItem) bool {
		if len(items) != 14 {
			return false
		}
		for _, item := range items {
			if item.Thumb == "" {
				return false
			}
		}
		return true
	})
	catalogReady = true
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const cls = "WallpaperFlowPhotoDeskTest"
	if err := register(cls, func(h uintptr, m uint32, w, l uintptr) uintptr {
		if m == wmDestroy {
			return 0
		}
		return panelProc(h, m, w, l)
	}, 0); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, 1496, 938, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	initStyle()
	defer freeStyle()
	defer user.NewProc("DestroyWindow").Call(h)
	defer photoUI.reset()
	displays.screens = []monitor{{"1", rect{0, 0, 1920, 1080}}}
	wall, e = newPlaylist(current)
	if e != nil {
		t.Fatal(e)
	}
	buildControls()
	deskShow(h, true)
	u := &photoUI
	check := func(id uintptr) {
		t.Helper()
		root, _, _ := user.NewProc("GetAncestor").Call(u.active, 2)
		visible, _, _ := user.NewProc("IsWindowVisible").Call(u.active)
		if !workVisible() || u.page != id || u.active == 0 || root != h || visible == 0 {
			t.Fatalf("page=%d want %d, root %d/%d, visible %d, %s", u.page, id, root, h, visible, u.message)
		}
		for key := range u.pages {
			if key != u.active {
				if v, _, _ := user.NewProc("IsWindowVisible").Call(key); v != 0 {
					t.Fatal("two pages visible", key, id)
				}
			}
		}
	}
	click := func(id uintptr) { send(u.controls[id], 0xf5, 0, 0) }
	send(controlID(idLibrary), 0xf5, 0, 0)
	check(idLibrary)
	if len(gallery.tiles) != 14 {
		t.Fatal(len(gallery.tiles))
	}
	v := gallery.view
	take := func(n string) {
		t.Helper()
		if c := cullUI; c != nil && c.h == u.active {
			until := time.Now().Add(12 * time.Second)
			for c.view.pending != nil || c.view.film != nil {
				if time.Now().After(until) {
					t.Fatal("preview timeout", n)
				}
				time.Sleep(10 * time.Millisecond)
				c.tick()
			}
		}
		user.NewProc("RedrawWindow").Call(h, 0, 0, 0x181)
		captureSettings(t, h, n)
	}
	take("图库")
	resize := func(w, hgt uintptr) { user.NewProc("SetWindowPos").Call(h, 0, 0, 0, w, hgt, 2|4|swpNoActivate) }
	resize(960, 650)
	check(idLibrary)
	take("小窗口图库")
	tap := func(i int) {
		t.Helper()
		r := v.bounds(i)
		pt := uintptr((r.Left+r.Right)/2) | uintptr((r.Top+r.Bottom)/2)<<16
		send(gallery.window, 0x201, 0, pt)
		send(gallery.window, 0x202, 0, pt)
	}
	tap(0)
	tap(2)
	if len(v.sel.paths) != 2 {
		t.Fatal("selection", v.sel)
	}
	tap(2)
	check(workViewer)
	click(workRestore)
	check(idLibrary)
	if len(v.sel.paths) != 2 {
		t.Fatal("viewer lost selection")
	}
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(galleryChild(gBatch85)); visible == 0 || v.barCount != 2 {
		t.Fatal("selection toolbar", v.barCount)
	}
	take("多选")
	tap(0)
	tap(0)
	check(workViewer)
	click(workRestore)
	check(idLibrary)
	if gallery.pick != 0 || len(v.sel.paths) != 2 {
		t.Fatal("double-click changed selection", gallery.pick, v.sel)
	}
	click(workFocus)
	if !u.focus || u.left != 0 {
		t.Fatal("focus")
	}
	click(workFocus)
	click(workFolders)
	check(workFolders)
	if len(u.folders) != 2 {
		t.Fatal(u.folders)
	}
	setSelection(u.controls[workFolderList], 1)
	send(u.root, wmCommand, workFolderList|1<<16, u.controls[workFolderList])
	if v.scope.folder != dir {
		t.Fatal(v.scope.folder, dir)
	}
	click(workNavPrev)
	check(idLibrary)
	if v.scope.folder != "" || len(v.sel.paths) != 2 {
		t.Fatal("folder selection leaked", v.scope, len(v.sel.paths))
	}
	v.scrollTo(90)
	offset := v.grid.offset
	click(workChoose)
	check(idCullHub)
	if windowBounds(cullUI.controls[cuOpen]) != windowBounds(cullUI.controls[cuCancel]) {
		t.Fatal("stop should replace open")
	}
	resize(1496, 938)
	c := cullUI
	until := time.Now().Add(12 * time.Second)
	for (c.stop != nil || c.view.pending != nil) && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
		c.tick()
	}
	if len(c.order) != 2 || c.stop != nil {
		t.Fatalf("cull %d %s", len(c.order), c.notice)
	}
	for _, i := range []int{0, 2, 3, 1} {
		setSelection(c.controls[cuDeskLayout], i)
		send(c.h, wmCommand, cuDeskLayout|1<<16, c.controls[cuDeskLayout])
		if c.cols != deskColumns[i] || len(c.view.frames) != c.cols {
			t.Fatal("compare layout", i, c.cols)
		}
	}
	c.action(cuKeep)
	c.edit105(-1)
	if c.kept != 0 {
		t.Fatal("undo keep", c.notice)
	}
	c.action(cuKeep)
	if c.kept != 1 {
		t.Fatal(c.notice)
	}
	for (c.view.pending != nil || c.view.film != nil) && time.Now().Before(until) {
		time.Sleep(10 * time.Millisecond)
		c.tick()
	}
	if len(c.view.strip) != 2 || len(c.view.frames[0].pixels) == 0 {
		t.Fatal("missing filmstrip or comparison")
	}
	take("选片")
	c.action(cuAdvanced)
	take("权重")
	c.action(cuAdvanced)
	resize(960, 650)
	take("小窗口选片")
	click(workNavPrev)
	check(idLibrary)
	if v != gallery.view || v.grid.offset != offset || len(v.sel.paths) != 2 {
		t.Fatal("lost gallery state")
	}
	resize(1496, 938)
	click(workNavNext)
	check(idCullHub)
	click(workResults)
	check(workResults)
	if len(c.order) != 1 {
		t.Fatal("kept filter", c.order)
	}
	click(workReturn)
	check(workKept)
	if len(gallery.tiles) != 1 {
		t.Fatal("result", len(gallery.tiles))
	}
	tabCount := len(v.browser.tabs)
	click(workNavPrev)
	check(workResults)
	click(workReturn)
	check(workKept)
	if len(v.browser.tabs) != tabCount {
		t.Fatal("duplicate result tab")
	}
	click(workNavPrev)
	check(workResults)
	click(workNavPrev)
	check(idCullHub)
	click(workNavPrev)
	check(idLibrary)
	if len(gallery.tiles) != 14 || len(v.sel.paths) != 2 {
		t.Fatal("result overwrote original tab", len(gallery.tiles), len(v.sel.paths))
	}
	resize(1920, 1009)
	// Exercise the actual album, not the first-use permissions page.
	oldMode := people.mode
	people.mode = 1
	defer func() { people.mode = oldMode }()
	for _, id := range []uintptr{workFolders, idFavorites, workExcluded, workBasket, idAlbums, idPeople, idSmartShelf, idAssets, idSeries105, idAsset105, idAssets95, idMatch111, idArchiveDesk, idDedup, idOrganizer, idClean85, idRecycle85, idFileSync, idOffline, idInbox95, idCurate, idPickReview6, idScoreBrowser, idMyTaste, idAIStudio, idPhotoStudio, idRetouch, idQuickSearch, idJobs} {
		t.Log("opening", id)
		if err := u.show(id, true); err != nil {
			t.Fatal(err)
		}
		if id == idPeople && (peopleView == nil || u.active != peopleView.h) {
			t.Fatal("expected people album")
		}
		if id == idAsset105 && u.active == 0 && u.message != "" {
			continue
		}
		check(id)
		a, _, _ := workLookup(id)
		p := u.pages[u.active]
		verifyFit := func() {
			t.Helper()
			b := windowBounds(u.active)
			view := windowBounds(u.view)
			if b.Left != view.Left || b.Top != view.Top || b.Right-b.Left != max(u.viewport.X, p.min.X) || b.Bottom-b.Top != max(u.viewport.Y, p.min.Y) {
				t.Fatalf("route %d %s frame %v view %v min %v", id, a.name, b, view, p.min)
			}
		}
		verifyFit()
		start := windowBounds(u.active)
		resize(960, 650)
		verifyFit()
		if u.limit != (point{}) {
			t.Errorf("cropped %d %s: %v", id, a.name, u.limit)
		}
		if u.compact && !u.focus {
			if on, _, _ := user.NewProc("IsWindowVisible").Call(u.controls[workMenu]); on == 0 {
				t.Error("missing compact navigation", a.name)
			}
		}
		if os.Getenv("WF_COMPACT_CAPTURE") != "" {
			take(fmt.Sprintf("小窗口-%d-%s", id, a.name))
		}
		resize(1920, 1009)
		verifyFit()
		if windowBounds(u.active) != start {
			t.Fatal("layout drift", a.name)
		}
		if !p.grow {
			for _, ctrl := range p.flow.controls {
				if on, _, _ := user.NewProc("IsWindowVisible").Call(ctrl.h); on != 0 {
					b := windowBounds(ctrl.h)
					if b.Left < start.Left || b.Top < start.Top || b.Bottom > start.Bottom || b.Right > start.Right {
						t.Errorf("out of bounds %s %v %v", a.name, b, start)
					}
				}
			}
		}
		t.Logf("route %d %s viewport=%v", id, a.name, u.viewport)
		if os.Getenv("WF_SETTINGS_CAPTURE") != "" {
			take(fmt.Sprintf("%d-%s", id, a.name))
		}
		if id == idFileSync {
			if syncUI.rowsPerPage() < 8 {
				t.Fatal("sync list did not expand", syncUI.rowsPerPage())
			}
			ep := syncTestSFTP(t)
			syncUI.draft.Ends[1] = ep
			syncUI.plan = &syncPreview{}
			for i := range 21 {
				syncUI.plan.Rows = append(syncUI.plan.Rows, syncChange{Left: syncFile{Path: fmt.Sprintf("旅行相册 / 山湖-%02d.png", i), Size: 5235000, Pending: true}, Action: "新增"})
			}
			syncUI.refresh()
			take("同步预览")
			testEmbeddedSyncDetails(t, syncUI, take, resize)
			syncUI.page = 1
			oldRow := syncUI.rowsPerPage()
			resize(1280, 740)
			if rows := syncUI.rowsPerPage(); rows >= oldRow || rows < 4 || syncUI.page != oldRow/rows {
				t.Fatalf("lost row %d %d %d", oldRow, syncUI.page, syncUI.rowsPerPage())
			}
			resize(1920, 1009)
			syncUI.page = 0
			syncUI.plan = nil
			syncUI.refresh()
			setText(syncUI.controls[25], "/")
			if err := syncUI.editEndpoint(1, "SFTP"); err != nil {
				t.Fatal(err)
			}
			check(idFileSync)
			d := endpointUI
			take("连接设置")
			resize(panelW, panelH)
			if u.limit != (point{}) {
				t.Errorf("连接设置 clipped at minimum size: %v", u.limit)
			}
			take("小窗口-连接设置")
			resize(1920, 1009)
			send(d.h, wmCommand, 73, 0)
			if d.browser == nil || !u.endpoint() {
				t.Fatal("embedded remote browser", editText(d.status))
			}
			b := d.browser
			until := time.Now().Add(8 * time.Second)
			for b.pending != nil && time.Now().Before(until) {
				time.Sleep(time.Millisecond * 10)
				b.poll()
			}
			if b.current != "/" {
				t.Fatal("remote path", b.current, b.notice)
			}
			take("远程浏览")
			resize(panelW, panelH)
			if u.limit != (point{}) {
				t.Errorf("远程浏览 clipped at minimum size: %v", u.limit)
			}
			take("小窗口-远程浏览")
			resize(1920, 1009)
			click(workRestore)
			if d.browser != nil {
				t.Fatal("browser back")
			}
			d.useFolder(ep, "/Photos")
			send(u.view, workClosed, idFileSync, 0)
			check(idFileSync)
			if editText(syncUI.controls[25]) != "/Photos" {
				t.Fatal("path not filled")
			}
		}
	}
	click(idLayout)
	if workVisible() || !desk.settings {
		t.Fatal("settings route")
	}
}
