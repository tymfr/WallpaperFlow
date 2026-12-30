package desktop

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

func TestCurationRules(t *testing.T) {
	screens := curationScreens([]monitor{{"wide", rect{-2560, 0, 0, 1440}}, {"portrait", rect{0, 0, 1080, 1920}}})
	for _, tc := range []struct {
		w, h, rule int
		want       bool
	}{
		{2560, 1440, 1, true}, {1080, 1920, 1, true}, {2048, 1152, 0, true}, {2047, 1152, 0, false},
		{1920, 1080, 0, false}, {1920, 1080, 2, true}, {4000, 4000, 0, false}, {4000, 4000, 2, true},
		{5120, 1440, 0, false}, {0, 0, 2, false},
	} {
		if curationRules[tc.rule].matches(renderSize{tc.w, tc.h}, screens) != tc.want {
			t.Error(tc)
		}
	}
	if curationScreens(nil)[0] != (renderSize{1920, 1080}) || curatedDir(nil) != "" || curatedDir([]string{"."}) != "" {
		t.Fatal("invalid defaults")
	}
}

func curationFixture(t *testing.T, dir, name string, n uint8) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := range 180 {
		for x := range 320 {
			img.SetRGBA(x, y, color.RGBA{byte(x), byte(y), n, 255})
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func curationBytes(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCurationCopyAndRepeat(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	dest := curatedDir([]string{first, second})
	if dest != filepath.Join(first, "甄选") {
		t.Fatal(dest)
	}
	a := curationFixture(t, first, "晴空.PNG", 1)
	b := curationFixture(t, filepath.Join(first, "分组"), "晴空.PNG", 2)
	curationFixture(t, first, "额外.png", 1)
	excluded := curationFixture(t, first, "排除.png", 3)
	renderTestImage(t, first, "低分辨率", 160, 90, color.RGBA{80, 20, 0, 255})
	renderTestImage(t, first, "纯色", 320, 180, color.RGBA{80, 20, 0, 255})
	if err := os.WriteFile(filepath.Join(first, "坏图.jpg"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	originalA, originalB := curationBytes(t, a), curationBytes(t, b)
	q := curationRequest{source: first, dest: dest, screens: []renderSize{{320, 180}}, rule: curationRules[0], skipFlat: true, excluded: []string{excluded}}
	run := func() curationStats {
		s, err := q.run(context.Background(), func(curationStats) {})
		if err != nil {
			t.Fatal(err)
		}
		if s.scanned != 7 || s.flat != 1 || s.mismatch != 1 || s.excluded != 1 || s.failed != 1 || s.lastError == "" {
			t.Fatalf("%+v", s)
		}
		return s
	}
	s := run()
	if s.copied != 2 || s.duplicate != 1 {
		t.Fatal(s)
	}
	if !bytes.Equal(curationBytes(t, a), originalA) || !bytes.Equal(curationBytes(t, b), originalB) {
		t.Fatal("originals changed")
	}
	if !bytes.Equal(curationBytes(t, filepath.Join(dest, "晴空.PNG")), originalB) || !bytes.Equal(curationBytes(t, filepath.Join(dest, "晴空 (2).PNG")), originalA) {
		t.Fatal("copy mismatch")
	}
	if err := os.Rename(filepath.Join(dest, "晴空.PNG"), filepath.Join(dest, "手动改名.PNG")); err != nil {
		t.Fatal(err)
	}
	if s = run(); s.existing != 2 || s.copied != 0 || s.duplicate != 3 {
		t.Fatal(s)
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	if _, err := os.Stat(filepath.Join(second, "甄选")); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestCurationSameNameAndSize(t *testing.T) {
	src, dest := t.TempDir(), curatedDir([]string{t.TempDir()})
	q := curationRequest{source: src, dest: dest, screens: []renderSize{{320, 180}}, rule: curationRules[1]}
	old := curationFixture(t, dest, "mountain.PNG", 1)
	fresh := curationFixture(t, src, "MOUNTAIN.png", 2)
	// Equalize file lengths without changing the decoded pixels.
	a, b := curationBytes(t, old), curationBytes(t, fresh)
	n := max(len(a), len(b))
	a = append(a, make([]byte, n-len(a))...)
	b = append(b, make([]byte, n-len(b))...)
	stamp := time.Unix(1700000000, 0)
	for path, data := range map[string][]byte{old: a, fresh: b} {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatal(err)
		}
	}
	run := func() curationStats {
		s, err := q.run(context.Background(), func(curationStats) {})
		if err != nil || s.failed != 0 {
			t.Fatal(s, err)
		}
		return s
	}
	if s := run(); s.copied != 1 || s.duplicate != 0 {
		t.Fatal(s)
	}
	numbered := filepath.Join(dest, "MOUNTAIN (2).png")
	if !bytes.Equal(curationBytes(t, old), a) || !bytes.Equal(curationBytes(t, numbered), b) {
		t.Fatal("name collision overwrote or lost a file")
	}
	// A repeat must be resolved before image decoding / resolution checks.
	q.screens = []renderSize{{3840, 2160}}
	if s := run(); s.duplicate != 1 || s.copied != 0 || s.mismatch != 0 {
		t.Fatal(s)
	}
	if err := os.WriteFile(fresh, a, 0600); err != nil {
		t.Fatal(err)
	}
	if s := run(); s.duplicate != 1 || s.copied != 0 || s.mismatch != 0 {
		t.Fatal(s)
	}
	info, err := os.Stat(old)
	if err != nil || !info.ModTime().Equal(stamp) {
		t.Fatal("original file was modified", err)
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
}

func TestCurationConcurrentCopy(t *testing.T) {
	dest := t.TempDir()
	path := curationFixture(t, t.TempDir(), "same.png", 6)
	digest, err := curationHash(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	curationFixture(t, dest, "same.png", 6)
	if copied, err := copyCurated(context.Background(), path, dest, digest, int64(len(curationBytes(t, path)))); copied || err != nil {
		t.Fatal(copied, err)
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
}

func TestCurationRejectUnsafePathsAndCancel(t *testing.T) {
	first, src := t.TempDir(), t.TempDir()
	dest := curatedDir([]string{first})
	q := curationRequest{source: src, dest: dest, screens: []renderSize{{320, 180}}, rule: curationRules[0]}
	noop := func(curationStats) {}
	file := curationFixture(t, src, "a.png", 0)
	curationFixture(t, src, "b.png", 1)
	for _, invalid := range []string{"", file, filepath.Join(src, "missing")} {
		q.source = invalid
		if _, err := q.run(context.Background(), noop); err == nil {
			t.Fatal(invalid)
		}
	}
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("output created for invalid source")
	}
	q.source = src
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s, err := q.run(ctx, func(curationStats) { cancel() })
	if !errors.Is(err, context.Canceled) || s.copied != 1 {
		t.Fatal(s, err)
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	for _, dir := range []string{dest, filepath.Join(dest, "child")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		q.source = dir
		if _, err = q.run(context.Background(), noop); err == nil {
			t.Fatal(dir)
		}
	}
	q.source = src
	q.dest = filepath.Join(first, "file")
	if err = os.WriteFile(q.dest, []byte("existing"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = q.run(context.Background(), noop); err == nil || string(curationBytes(t, q.dest)) != "existing" {
		t.Fatal(err)
	}
}

func TestCurationWindowAndGallery(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const class = "PhotoRotatorTestCuration"
	if err := register(class, curationProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0x80, class, title, wsPopup|0x02000000, -18000, -18000, curateW, curateH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if curateUI.window == h {
			user.NewProc("DestroyWindow").Call(h)
		}
	}()
	src := t.TempDir()
	current.Directories = []string{t.TempDir(), t.TempDir()}
	plan.Dirs = []string{t.TempDir()}
	displays.screens = []monitor{{"screen", rect{0, 0, 320, 180}}}
	setupCuration(h)
	for _, id := range []uintptr{curateMode, curateMore, curateStart} {
		if b, _, _ := user.NewProc("GetDlgItem").Call(h, id); b == 0 {
			t.Fatal("missing batch action", id)
		}
	}
	for _, id := range []uintptr{curateRules, curateReview, curateAI, curateStudio} {
		if b, _, _ := user.NewProc("GetDlgItem").Call(h, id); b != 0 {
			t.Fatal("advanced action outside menu", id)
		}
	}
	user.NewProc("ShowWindow").Call(h, 4)
	dest := curatedDir(current.Directories)
	if editText(curateUI.dest) != dest || editText(curateUI.source) != current.Directories[0] {
		t.Fatal("wrong default paths")
	}
	if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
		old := mainWindow
		mainWindow = h
		setText(curateUI.source, filepath.Join(filepath.Dir(examplePictures), "待筛选"))
		setText(curateUI.dest, curatedDir([]string{examplePictures}))
		capturePlayer(t, "curation.png", curateW, curateH)
		mainWindow = old
		setText(curateUI.dest, dest)
	}
	srcFile := curationFixture(t, src, "示例.png", 9)
	setText(curateUI.source, src)
	setSelection(curateUI.rule, 1)
	send(h, wmCommand, curateRule|1<<16, curateUI.rule)
	if !strings.Contains(editText(curateUI.hint), "100%") {
		t.Fatal("selection did not update")
	}
	send(h, wmCommand, curateStart, curateUI.start)
	if curateUI.job == nil {
		t.Fatal("worker did not start")
	}
	job := curateUI.job
	send(curateUI.background, 0xf5, 0, 0) // BM_CLICK
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(h); visible != 0 || curateUI.job != job || curationLabel() != "后台甄选中" {
		t.Fatal("background button did not preserve the task")
	}
	// Exercise an independent native edit while the curation window is hidden.
	other, err := createWindow(0x80, "EDIT", "", wsPopup, -18000, -18000, 140, 40, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(other)
	setText(other, "继续操作")
	if editText(other) != "继续操作" {
		t.Fatal("independent edit failed")
	}
	select {
	case <-curateUI.job.done:
	case <-time.After(10 * time.Second):
		t.Fatal("worker timeout")
	}
	// Verify the real timer still fires on a hidden window.
	deadline := time.Now().Add(3 * time.Second)
	for curateUI.job != nil && time.Now().Before(deadline) {
		var msg message
		if ok, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), h, wmTimer, wmTimer, 1); ok != 0 {
			user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		} else {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if curateUI.job != nil || curationLabel() != "甄选完成" || !strings.Contains(editText(curateUI.summary), "新增 1 张") {
		t.Fatal(editText(curateUI.summary), editText(curateUI.detail))
	}
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(h); visible != 0 {
		t.Fatal("background completion stole focus")
	}
	if err := command(idCurate); err != nil || curateUI.window != h || curationLabel() != "批量甄选" || editText(curateUI.source) != src || !strings.Contains(editText(curateUI.summary), "新增 1 张") {
		t.Fatal("reopen lost results", err)
	}
	p := filepath.Join(dest, "示例.png")
	if !bytes.Equal(curationBytes(t, srcFile), curationBytes(t, p)) {
		t.Fatal("wrong file")
	}
	tiles := filterItems([]CatalogItem{{Path: srcFile}, {Path: p}, {Path: filepath.Join(dest+"2", "other.png")}}, curatedFilter, 0, "")
	if len(tiles) != 1 || tiles[0].item.Path != p {
		t.Fatal(tiles)
	}
	if _, err := os.Stat(filepath.Join(plan.Dirs[0], "甄选")); !os.IsNotExist(err) {
		t.Fatal("used scene folder")
	}
	plan = AutomationPlan{}
	if err := catalogStart(t.TempDir(), activeDirs()); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catalogReady = true
	catTestWait(t, 8, func(items []CatalogItem) bool {
		tiles := filterItems(items, curatedFilter, 0, "")
		return len(tiles) == 1 && tiles[0].item.Path == p && tiles[0].item.Thumb != ""
	})
	queue, err := queueFor(activeDirs(), "")
	if err != nil || len(queue) != 1 || queue[0] != p {
		t.Fatal(queue, err)
	}
	send(h, wmCommand, curateStart, curateUI.start)
	job = curateUI.job
	send(curateUI.background, 0xf5, 0, 0)
	if err := command(idCurate); err != nil || curateUI.window != h || (curateUI.job != nil && curateUI.job != job) {
		t.Fatal("reopen started a second job", err)
	}
	if curateUI.job == nil {
		send(h, wmCommand, curateStart, curateUI.start)
	}
	send(h, wmCommand, curateStart, curateUI.start)
	send(curateUI.background, 0xf5, 0, 0)
	closePrivateViews()
	if curateUI.window != 0 || curateUI.job != nil || curateUI.backgroundState != "" {
		t.Fatal("private mode did not close curation")
	}
}
