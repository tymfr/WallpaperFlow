package desktop

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestOrganizerCropAndWatermark(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 200, 200))
	for y := 0; y < 200; y++ {
		for x := 0; x < 200; x++ {
			v := uint8((x/25*43+y/30*74+x+y)%210 + 18)
			src.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	ref, _ := orgFingerprint(src)
	crop, _ := orgFingerprint(src.SubImage(image.Rect(20, 20, 180, 180)).(*image.RGBA))
	var packed bytes.Buffer
	if e := jpeg.Encode(&packed, src, &jpeg.Options{Quality: 37}); e != nil {
		t.Fatal(e)
	}
	decoded, e := jpeg.Decode(&packed)
	if e != nil {
		t.Fatal(e)
	}
	copyImage := image.NewRGBA(src.Bounds())
	draw.Draw(copyImage, copyImage.Bounds(), decoded, image.Point{}, draw.Src)
	compressed, _ := orgFingerprint(copyImage)
	pair := []orgPhoto{{digest: "initial"}, {digest: "compressed"}}
	if e = orgGroups(context.Background(), pair, []orgPrint{ref, compressed}); e != nil || pair[1].duplicate != "疑似压缩或缩放" {
		t.Fatal("JPEG", e, pair[1].duplicate)
	}
	for y := 180; y < 200; y++ {
		for x := 0; x < 100; x++ {
			src.SetRGBA(x, y, color.RGBA{255, 255, 255, 255})
		}
	}
	wm, _ := orgFingerprint(src)
	alt := ref
	for i, n := range alt.luma {
		alt.luma[i] = 255 - n
	}
	rows := []orgPhoto{{digest: "a"}, {digest: "b"}, {digest: "c", mark: true}, {digest: "d"}}
	if e := orgGroups(context.Background(), rows, []orgPrint{ref, crop, wm, alt}); e != nil {
		t.Fatal(e)
	}
	if rows[1].duplicate != "疑似裁剪版本" || rows[2].duplicate != "疑似水印版本" || rows[3].duplicate != "" {
		t.Fatal(rows[1].duplicate, rows[2].duplicate, rows[3].duplicate)
	}
}
func TestOrganizerSeriesAndQuery(t *testing.T) {
	now := time.Now()
	rows := []orgPhoto{{item: CatalogItem{Path: "img-01.png", Added: now.Unix(), Width: 2000, Height: 1200, AutoTags: []string{"人像", "汉服"}}, score: 90, vector: catVector{13}, digest: "a", cleanKnown: true}, {item: CatalogItem{Path: "img-02.png"}, vector: catVector{12}, digest: "b"}, {item: CatalogItem{Path: "other.png", Size: 77}, digest: "a", issues: []string{"疑似模糊"}}}
	if e := orgGroups(context.Background(), rows, nil); e != nil {
		t.Fatal(e)
	}
	if !rows[0].best || !rows[1].series || rows[1].keep != 0 {
		t.Fatal(rows)
	}
	r := orgReport{photos: rows}
	r.summarize()
	if r.duplicateSpace != 77 || r.poorSpace != 0 {
		t.Fatal("duplicate bytes counted twice")
	}
	q, e := parseOrgQuery("最近30天新增的横屏人像，无水印")
	if e != nil || !q.match(&rows[0], now) || q.match(&rows[1], now) {
		t.Fatal(e, q)
	}
	rows[0].mark = true
	if q.match(&rows[0], now) {
		t.Fatal("watermark")
	}
}
func TestOrganizerPrivacy(t *testing.T) {
	privateTest(t)
	dna.Lock()
	cfg, cache := dna.cfg, dna.cache
	dna.cfg.Enabled = true
	dna.cache = contourCache{Details: map[string]meshShape{"d": {3: {4, 9, 21, 0}}}}
	dna.Unlock()
	defer func() { dna.Lock(); dna.cfg, dna.cache = cfg, cache; dna.Unlock() }()
	if orgEyeIssue("d", nil) != "" {
		t.Fatal("unconsented")
	}
	dna.Lock()
	dna.cache.Advanced = true
	dna.Unlock()
	if orgEyeIssue("d", nil) != "疑似闭眼" || orgEyeIssue("none", nil) != "" {
		t.Fatal("eyelids")
	}
}
func TestOrganizerNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	dir := t.TempDir()
	current.Directories = []string{dir}
	a := catTestPNG(t, dir, "a.png", 128, 88, color.RGBA{66, 120, 135, 255})
	catTestPNG(t, dir, "b.png", 128, 88, color.RGBA{66, 120, 135, 255})
	if e := catalogStart(appBase, current.Directories); e != nil {
		t.Fatal(e)
	}
	defer catalogStop()
	catTestWait(t, 10, func(it []CatalogItem) bool { return len(it) == 2 && it[0].Quality > 0 && it[1].Quality > 0 })
	const cls = "WFOrganizerTest"
	if e := register(cls, organizerProc, whiteBrush); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, orgW, orgH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupOrganizer(h)
	defer closeOrganizer()
	u := organizer
	wait := func() {
		until := time.Now().Add(12 * time.Second)
		for u.done != nil && time.Now().Before(until) {
			time.Sleep(time.Millisecond * 10)
			u.poll()
		}
		if u.done != nil || len(u.report.photos) != 2 {
			t.Fatal(u.notice)
		}
	}
	wait()
	u.scan(true)
	wait()
	if !u.report.deep || u.report.counts[orgDup] != 1 {
		t.Fatal(u.notice)
	}
	x := u.current()
	if x == nil || !slices.Contains(x.folders, "画幅 · 横屏") {
		t.Fatal(x)
	}
	if e := orgChange(x, orgArchive); e != nil {
		t.Fatal(e)
	}
	if e := u.action(orgSave); e != nil {
		t.Fatal(e)
	}
	b, e := loadAlbums()
	if e != nil || b.Stages[orgKey(x.item.Path, x.digest)] != orgArchive || len(b.Albums[len(b.Albums)-1].Paths) != 2 {
		t.Fatal(e, b)
	}
	if raw, e := os.ReadFile(filepath.Join(appBase, "albums.json")); e != nil || !strings.HasPrefix(string(raw), privateHeader) {
		t.Fatal(e)
	}
	if _, e = os.Stat(a); e != nil {
		t.Fatal(e)
	}
}
