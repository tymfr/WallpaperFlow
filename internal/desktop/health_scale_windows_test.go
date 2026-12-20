//go:build releasecheck

package desktop

import (
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

// 20k distinct catalog records, one synthetic 8K original and its real
// thumbnail. This isolates indexing, scan and UI costs. It is not a 20k
// original-file ingest benchmark. No files are moved or deleted.
func TestHealth20000(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := reviewFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "TestWFHealthScale"
	if err := register(cls, healthProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, healthWidth, healthHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	old := mainWindow
	mainWindow = h
	defer func() { mainWindow = old }()
	setupHealth(h)
	defer closeHealth()
	user.NewProc("ShowWindow").Call(h, 4)
	root := t.TempDir()
	path := filepath.Join(root, "八千像素.jpg")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	pic := image.NewGray(image.Rect(0, 0, 7680, 4320))
	for y := range 4320 {
		for x := range 7680 {
			pic.Pix[pic.PixOffset(x, y)] = byte((x*3 + y) / 25)
		}
	}
	if err = jpeg.Encode(f, pic, &jpeg.Options{Quality: 82}); err != nil {
		t.Fatal(err)
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	token, err := initGraphics()
	if err != nil {
		t.Fatal(err)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	file, err := jobFileInfo(path)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	r, err := catBuild(root, catFile{path: path, size: file.Size, stamp: file.Stamp})
	if err != nil || r.Broken || r.Width != 7680 || r.Height != 4320 || r.HealthDetail == 0 {
		t.Fatal(r, err)
	}
	t.Logf("8K synthetic original, initial index %s. Thumbnail %s", time.Since(start), filepath.Base(r.Thumb))
	c.paths = nil
	c.rows = map[string]*catalogRow{}
	for i := 0; i < 20000; i++ {
		x := r
		x.Path = filepath.Join(root, fmt.Sprintf("画面-%05d.jpg", i))
		x.Digest = fmt.Sprintf("%064x", i%19000)
		x.DHash = uint64(i%19000) * 0x9e3779b97f4a7c15
		x.HealthMark = i%5 == 0
		key := catKey(x.Path)
		c.paths = append(c.paths, key)
		c.rows[key] = &x
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	u := healthView
	start = time.Now()
	if err = u.scan(); err != nil {
		t.Fatal(err)
	}
	dispatch := time.Since(start)
	var ticks []time.Duration
	until := time.Now().Add(35 * time.Second)
	for u.done != nil && time.Now().Before(until) {
		then := time.Now()
		u.poll()
		ticks = append(ticks, time.Since(then))
		time.Sleep(10 * time.Millisecond)
	}
	if u.done != nil || u.report.checked != 20000 || u.report.counts[0] != 1000 {
		t.Fatal(u.notice, u.report.checked, u.report.counts)
	}
	elapsed := time.Since(start)
	runtime.ReadMemStats(&after)
	var pages []time.Duration
	for i := range 25 {
		now := time.Now()
		u.action(checkNext)
		user.NewProc("RedrawWindow").Call(h, 0, 0, 0x101)
		pages = append(pages, time.Since(now))
		if u.page != i+1 {
			t.Fatal("page", u.page, i)
		}
	}
	slices.Sort(ticks)
	slices.Sort(pages)
	t.Logf("20,000 rows, %d candidates, %d exact copies, scan wall %s; Go alloc %.1f MiB", len(u.report.entries), u.report.counts[0], elapsed, float64(after.TotalAlloc-before.TotalAlloc)/(1<<20))
	t.Logf("UI dispatch %s, poll p95 %s max %s, page+paint p50 %s p95 %s max %s", dispatch, ticks[(len(ticks)-1)*95/100], ticks[len(ticks)-1], pages[12], pages[23], pages[24])
}
