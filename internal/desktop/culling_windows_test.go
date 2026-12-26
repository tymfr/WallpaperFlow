package desktop

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"

	"photo-rotator/internal/culling"
)

func TestCullLayout(t *testing.T) {
	const resizeAndMaximize = 0x40000 | 0x10000
	if cullStyle&resizeAndMaximize != resizeAndMaximize {
		t.Fatal("missing resize or maximize style")
	}
	for _, cols := range []int{2, 4, 9} {
		for _, extra := range []int32{0, 1, 381, 940} {
			u := cullStudio{cols: cols, dx: extra, dy: extra}
			for i := 0; i < cols; i++ {
				r := u.tile(i)
				if r.Left < 18 || r.Top < 89 || r.Right > 748+extra || r.Bottom > 512+extra || r.Bottom-r.Top <= 65 {
					t.Fatal(cols, i, r)
				}
				for j := 0; j < i; j++ {
					b := u.tile(j)
					if r.Left < b.Right && r.Top < b.Bottom {
						t.Fatal("overlap", r, b)
					}
				}
			}
		}
	}
}
func TestCullViewport(t *testing.T) {
	a := cullViewport(renderSize{3000, 1500}, renderSize{360, 200}, 1, 0)
	if a != (renderBox{2640, 0, 360, 200}) {
		t.Fatal(a)
	}
	b := cullViewport(renderSize{30, 18}, renderSize{360, 200}, .1, .1)
	if b != (renderBox{0, 0, 30, 18}) {
		t.Fatal(b)
	}
	if cullDetail(make([]byte, 64), 4) != 0 {
		t.Fatal("constant data")
	}
}

func TestCullNativeIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	paths := journalFixtures(t, 0)
	dir := filepath.Dir(paths[0])
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "also.jpg"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "broken.png"), []byte("bad"), 0600); err != nil {
		t.Fatal(err)
	}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if e := register(cullClass, cullProc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
		t.Fatal(e)
	}
	cullRegistered = true
	h, e := createWindow(0x08000080, cullClass, title, wsPopup|0x02000000, -18000, -18000, cullW, cullH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	b, e := readCullBook()
	if e != nil {
		t.Fatal(e)
	}
	u := setupCull(h, b)
	defer closeCullingStudio()
	user.NewProc("ShowWindow").Call(h, 4)
	u.scan(dir)
	wait := func() {
		t.Helper()
		waitPhotoLibrary(t, func() bool { u.tick(); return u.stop == nil && u.view.pending == nil })
	}
	wait()
	if len(u.order) != 7 || u.set.duplicates != 1 || u.set.skipped != 1 {
		t.Fatalf("count %d, status %s", len(u.order), u.notice)
	}
	if len(u.view.frames) != 4 {
		t.Fatal("initial view should contain four tiles")
	}
	for _, f := range u.view.frames {
		if len(f.pixels) == 0 {
			t.Fatal("blank preview")
		}
	}
	user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
	if dest := os.Getenv("WF_CULL_PREVIEW"); dest != "" {
		old := mainWindow
		mainWindow = h
		defer func() { mainWindow = old }()
		capturePlayer(t, filepath.Join(dest, "culling.png"), cullW, cullH)
	}
	before := u.tile(0)
	for _, delta := range []int{320, 0} {
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, uintptr(cullW+delta), uintptr(cullH+delta), 6)
		wait()
		if dest := os.Getenv("WF_CULL_PREVIEW"); dest != "" && delta > 0 {
			old := mainWindow
			mainWindow = h
			user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
			capturePlayer(t, filepath.Join(dest, "culling-large.png"), cullW+delta, cullH+delta)
			mainWindow = old
		}
		if u.dx != int32(delta) || u.dy != int32(delta) || u.tile(0).Right != before.Right+int32(delta/2) || len(u.view.frames[0].pixels) == 0 {
			t.Fatal("resize", delta, u.tile(0))
		}
	}
	cmd := func(id uintptr) { send(h, wmCommand, id, 0) }
	cmd(cuRate)
	if catViewer.window == 0 || catViewer.rating.path != u.set.shots[u.order[u.pos]].Path || len(catViewer.sequence.paths) < 2 {
		t.Fatal("rating selection", u.notice)
	}
	closePhotoViewer()
	if u.advanced {
		t.Fatal("weights visible by default")
	}
	cmd(cuAdvanced)
	if !u.advanced {
		t.Fatal("cannot open weights")
	}
	cmd(cuAdvanced)
	setSelection(u.controls[cuPurpose], purposePhone)
	cmd(cuPurpose | (1 << 16))
	wait()
	if u.purpose != purposePhone || u.book.Weights != culling.Default() || len(u.suggested) == 0 {
		t.Fatal("preset override")
	}
	setSelection(u.controls[cuBatch], 4)
	cmd(cuBatch | (1 << 16))
	if len(u.book.Marks) > 0 || selected(u.controls[cuBatch]) != 0 {
		t.Fatal("manual selection modified marks")
	}
	cmd(cuColumns)
	cmd(cuColumns)
	wait()
	if u.cols != 9 || len(u.view.frames) != 9 || len(u.view.frames[6].pixels) == 0 || u.exposure105() == "" {
		t.Fatal("nine-photo review")
	}
	u.edit105(5)
	if len(u.book.Stars) != 1 {
		t.Fatal("star not persisted")
	}
	u.edit105(-1)
	if len(u.book.Stars) != 0 {
		t.Fatal("undo failed")
	}
	cmd(cuColumns)
	cmd(cuColumns)
	cmd(cuOne)
	wait()
	if u.cols != 2 || u.zoom != 1 {
		t.Fatal("wrong view")
	}
	for _, f := range u.view.frames[:2] {
		if len(f.pixels) == 0 || f.size.w != f.crop.w || f.size.h != f.crop.h {
			t.Fatal("incorrect 1:1")
		}
	}
	cmd(cuEyes)
	wait()
	if u.view.frames[0].note == "" {
		t.Fatal("missing eye fallback")
	}
	setText(u.controls[cuWeight], "90")
	cmd(cuApply)
	if u.book.Weights[0] != 90 {
		t.Fatal("weight")
	}
	if !cullingMessage(message{ID: 0x100, Window: u.controls[cuColumns], WParam: 'P'}) {
		t.Fatal("shortcut")
	}
	kept := u.set.shots[u.order[0]]
	cmd(cuNext)
	cmd(cuReject)
	cmd(cuNext)
	cmd(cuMaybe)
	wait()
	after, e := readCullBook()
	if e != nil || len(after.Marks) != 3 || after.Marks[cullMarkKey(kept)] != cullKeep || after.Weights[0] != 90 {
		t.Fatal("marks or weights lost", e)
	}
	saved, e := os.ReadFile(dataPath(cullBookFile))
	if e != nil || !bytes.HasPrefix(saved, []byte(privateHeader)) {
		t.Fatal("review not protected")
	}
	setSelection(u.controls[cuFilter], 3)
	cmd(cuFilter)
	wait()
	if len(u.order) != 1 || u.kept != 1 {
		t.Fatal("keep filter", u.order)
	}
	dest := t.TempDir()
	ctx := context.Background()
	keptList := []culling.Shot{kept, kept}
	if result := cullExport(ctx, dest, keptList); result.copied != 1 || result.skipped != 1 {
		t.Fatal(result)
	}
	if result := cullExport(ctx, dest, keptList); result.skipped != 2 {
		t.Fatal(result)
	}
	keptList[0].Digest = string(bytes.Repeat([]byte("9"), 64))
	if result := cullExport(ctx, dest, keptList[:1]); result.failed != 1 {
		t.Fatal("changed file exported", result)
	}
	afterRaw, e := os.ReadFile(paths[0])
	if e != nil || !bytes.Equal(raw, afterRaw) {
		t.Fatal("source changed")
	}
	photoStudioPrivate()
	if cullingWindow() != 0 {
		t.Fatal("privacy close")
	}
}
