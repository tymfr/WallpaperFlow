package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"photo-rotator/internal/photolab"
)

func waitPhotoLibrary(t *testing.T, until func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if until() {
			return
		}
		if p := photoLibraryStatus(); p.Error != "" {
			t.Fatal(p)
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timeout status=%+v report=%+v", photoLibraryStatus(), photoLibraryReport())
}

func TestPhotoLibraryLocalIntegration(t *testing.T) {
	privateTest(t)
	dir := t.TempDir()
	var first string
	for i := range 10 {
		p := catTestPNG(t, dir, fmt.Sprintf("摄影-%02d.png", i), 96, 80, color.RGBA{uint8(i * 20), 12, 190, 255})
		if i == 0 {
			first = p
		}
	}
	copyPath := catTestPNG(t, dir, "重复.png", 96, 80, color.RGBA{0, 12, 190, 255})
	prefs.Favorites = []string{copyPath}
	original, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(original))
	if err := catalogStart(appBase, []string{dir}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(catalogStop)
	t.Cleanup(photoLibraryClose)
	waitPhotoLibrary(t, func() bool { done, total, _ := catalogTaskStatus(); return done == 11 && total == 11 })
	photoLibraryResume()
	waitPhotoLibrary(t, func() bool {
		out, ok := photoLibraryRequest(first)
		if ok && (out.Error != "" || out.Digest != digest || out.Vision.Cols == 0 || out.EXIF != (photolab.EXIF{})) {
			t.Fatalf("bad result %q %q", out.Error, out.Digest)
		}
		return ok
	})
	waitPhotoLibrary(t, func() bool { return photoLibraryReport().Liked == 1 })
	if p := photoLibraryStatus(); p.Running || p.Done != 0 {
		t.Fatalf("automatic scan %+v", p)
	}
	// A second path reuses the same content and visual layers.
	waitPhotoLibrary(t, func() bool {
		out, ok := photoLibraryRequest(copyPath)
		if ok && (out.Error != "" || out.Digest != digest || out.Path != copyPath || out.Vision.Cols == 0) {
			t.Fatal("digest reuse failed")
		}
		return ok
	})
	if err := photoLibraryBatch(false); err != nil {
		t.Fatal(err)
	}
	waitPhotoLibrary(t, func() bool {
		p := photoLibraryStatus()
		return !p.Running && p.Total == 1 && p.Done == 1 && p.Failed == 0
	})
	if err := photoLibraryBatch(true); err != nil {
		t.Fatal(err)
	}
	photoLibraryPause(true)
	waitPhotoLibrary(t, func() bool { p := photoLibraryStatus(); return p.Paused && p.Total == 10 && p.Running })
	// An explicit local photo outside the catalogue still works during pause.
	other := catTestPNG(t, t.TempDir(), "单张.png", 44, 32, color.RGBA{42, 21, 90, 255})
	waitPhotoLibrary(t, func() bool {
		out, ok := photoLibraryRequest(other)
		if ok && out.Error != "" {
			t.Fatal(out.Error)
		}
		return ok
	})
	prev := photoLibraryStatus()
	photoLibraryClose()
	dbPath := filepath.Join(appBase, photoLibraryDB)
	raw, err := os.ReadFile(dbPath)
	if err != nil || bytes.Contains(raw, []byte(digest)) || bytes.Contains(raw, []byte("Composition")) || bytes.Contains(raw, []byte(first)) {
		t.Fatal("privacy protection", err)
	}
	photoLibraryResume()
	waitPhotoLibrary(t, func() bool {
		p := photoLibraryStatus()
		return p.Total == 10 && p.Paused && p.Running && p.Done == prev.Done
	})
	photoLibraryPause(false)
	waitPhotoLibrary(t, func() bool { p := photoLibraryStatus(); return p.Done == 10 && !p.Running && p.Failed == 0 })
	report := photoLibraryReport()
	if report.Count != 10 || report.Liked != 1 || len(report.Examples) != 1 || report.Examples[0] != copyPath || len(report.Stats) == 0 {
		t.Fatalf("%+v", report)
	}
	for _, s := range report.Stats {
		if s.Group == "ISO" || s.Group == "机身" {
			t.Fatal("invented EXIF")
		}
	}
	prefs.Safety = true
	if out, ok := photoLibraryRequest(first); !ok || out.Error == "" || photoLibraryReport().Count != 0 || photoLibraryBatch(true) == nil {
		t.Fatal("privacy")
	}
	prefs.Safety = false
	if out, _ := photoLibraryRequest("\\\\server\\share\\never.png"); out.Error == "" {
		t.Fatal("UNC input")
	}
	if err := photoLibraryClear(appBase); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatal("cache remains", err)
	}
	after, err := os.ReadFile(first)
	if err != nil || !bytes.Equal(original, after) {
		t.Fatal("original changed")
	}
}

func TestPhotoLibraryStatistics(t *testing.T) {
	l := &photoService{ctx: context.Background(), summaries: map[string]photoSample{}}
	for i := range 4 {
		digest := strings.Repeat(fmt.Sprint(i), 64)
		m := photoMember{path: fmt.Sprint(i), digest: digest, liked: i < 2, added: time.Date(2026, time.Month(i+1), 1, 12, 0, 0, 0, time.Local).Unix()}
		l.rows = append(l.rows, m)
		l.summaries[digest] = photoSample{Digest: digest, Composition: "中心", Tone: "暖色", EXIF: photolab.EXIF{Focal: []float64{85, 0, 135, 135}[i]}}
	}
	l.makeReport()
	report := l.report
	i := slices.IndexFunc(report.Stats, func(s photoStat) bool { return s.Group == "焦距" })
	if i < 0 || report.Stats[i] != (photoStat{"焦距", "85 mm", 1, 1, 3, 1}) || len(report.Trend) != 4 || !strings.Contains(report.Trend[0], "2026-04") {
		t.Fatalf("%+v", report)
	}
}
func TestPhotoLibraryLabels(t *testing.T) {
	row := &catalogRow{CatalogItem: CatalogItem{Path: "室内棚拍.jpg", Category: "人像", Tags: []string{"半身"}, AutoTags: []string{"近景人像", "室内", "摄影", "胶片"}}}
	var m photoMember
	m.readLabels(row)
	if m.style != "胶片" || m.framing != "半身" || m.environment != "室内" {
		t.Fatal(m)
	}
	row.Tags = nil
	row.AutoTags = []string{"摄影", "未知", "人物"}
	m = photoMember{}
	m.readLabels(row)
	if m.style != "" || m.framing != "" || m.environment != "" {
		t.Fatal("invented evidence", m)
	}
}
func BenchmarkPhotoLibrary20k(b *testing.B) {
	l := &photoService{ctx: context.Background(), summaries: make(map[string]photoSample, 20000)}
	c := &localCatalog{rows: make(map[string]*catalogRow, 20000)}
	for i := range 20000 {
		digest := fmt.Sprintf("%064d", i)
		path := catKey(fmt.Sprintf("C:/benchmark/%05d.jpg", i))
		c.paths = append(c.paths, path)
		c.rows[path] = &catalogRow{Digest: digest, CatalogItem: CatalogItem{Path: path, Added: 1760000000 + int64(i), AutoTags: []string{"人像", "近景人像", "棚拍", "胶片"}}}
		l.favorites = append(l.favorites, path)
		l.summaries[digest] = photoSample{Digest: digest, Composition: "三分", Tone: "暖调", Light: "侧光", EXIF: photolab.EXIF{Focal: float64(i%160) + 24, Aperture: float64(i%4) + 1.4, Shutter: 1 / float64(i%100+1), ISO: i%400 + 100, Camera: "机身", Lens: "镜头"}}
	}
	l.collect(c)
	l.makeReport()
	if l.report.Count != 20000 || l.report.Liked != 20000 {
		b.Fatal("incomplete")
	}
	b.Run("snapshot", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			l.collect(c)
		}
	})
	b.Run("report", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			l.makeReport()
		}
	})
}
func TestPhotoLibraryGDIChannels(t *testing.T) {
	privateTest(t)
	t.Cleanup(photoLibraryClose)
	for i, swatch := range []color.RGBA{{255, 0, 0, 255}, {0, 0, 255, 255}} {
		path := catTestPNG(t, t.TempDir(), "channel.png", 440, 320, swatch)
		waitPhotoLibrary(t, func() bool {
			result, ok := photoLibraryRequest(path)
			if !ok {
				return false
			}
			v := result.Vision
			if result.Error != "" || len(v.Palette) == 0 || v.Red[swatch.R] == 0 || v.Blue[swatch.B] == 0 || v.Palette[0].R != swatch.R || v.Palette[0].B != swatch.B {
				t.Fatalf("%d: got %v R255=%d B255=%d %s", i, v.Palette, v.Red[255], v.Blue[255], result.Error)
			}
			return true
		})
	}
}
func TestPhotoLibraryWaitingRestart(t *testing.T) {
	privateTest(t)
	path := catTestPNG(t, t.TempDir(), "waiting.png", 64, 80, color.RGBA{40, 110, 80, 255})
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	key := catKey(path)
	c := &localCatalog{total: 1, rows: map[string]*catalogRow{}, paths: []string{key}}
	c.revision.Store(1)
	old := catalogLive.Swap(c)
	t.Cleanup(func() { photoLibraryClose(); catalogLive.Store(old) })
	// Replacing a paused request during indexing must not revive the old scope.
	if err = photoLibraryBatch(false); err != nil {
		t.Fatal(err)
	}
	photoLibraryPause(true)
	photoLibraryClose()
	photoLibraryResume()
	waitPhotoLibrary(t, func() bool { p := photoLibraryStatus(); return p.Running && p.Paused && !p.All })
	if err = photoLibraryBatch(true); err != nil {
		t.Fatal(err)
	}
	photoLibraryClose()
	photoLibraryResume()
	waitPhotoLibrary(t, func() bool { p := photoLibraryStatus(); return p.Running && !p.Paused && p.All })
	c.mu.Lock()
	c.rows[key] = &catalogRow{Digest: fmt.Sprintf("%x", sha256.Sum256(b)), CatalogItem: CatalogItem{Path: path}}
	c.indexed = 1
	c.revision.Add(1)
	c.mu.Unlock()
	waitPhotoLibrary(t, func() bool {
		p := photoLibraryStatus()
		return !p.Running && p.Total == 1 && p.Done == 1 && p.Failed == 0
	})
}
