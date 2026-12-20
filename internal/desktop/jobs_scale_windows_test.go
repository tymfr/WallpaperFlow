//go:build curationstress

package desktop

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// Exercise actual filesystem traversal, WIC/GDI+ decode, SHA-256, SQLite
// checkpoints and watch-mode reuse. All data lives inside t.TempDir().
func TestJobScale100kPlus500(t *testing.T) {
	const baseline = 100000
	const masters = 250
	const extra = 500
	base := t.TempDir()
	root, err := windows.UTF16PtrFromString(base)
	if err != nil {
		t.Fatal(err)
	}
	var free uint64
	if err = windows.GetDiskFreeSpaceEx(root, &free, nil, nil); err != nil {
		t.Fatal(err)
	}
	if free < 4<<30 {
		t.Skipf("Need 4 GiB of temporary storage, have %d MiB", free>>20)
	}
	t.Logf("Preflight: %d MiB free on temp volume", free>>20)
	src, dest := filepath.Join(base, "input"), filepath.Join(base, "甄选")
	spec := jobSpec{Source: src, Destination: dest, Kind: jobCuration, Auto: true, SkipFlat: true, Quality: qualityRules{Weights: qualityDefaults}}
	start := time.Now()
	original := make([]string, masters)
	write := func(id int, path string) {
		img := image.NewRGBA(image.Rect(0, 0, 32, 18))
		for y := range 18 {
			for x := range 32 {
				img.SetRGBA(x, y, color.RGBA{byte(x*8 + id), byte(y*13 + id/256), byte(x*7 + y*11), 255})
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for i := range masters {
		p := filepath.Join(base, fmt.Sprintf("master-%03d.png", i))
		write(i, p)
		original[i] = p
	}
	for i := range baseline {
		dir := filepath.Join(src, fmt.Sprintf("group-%03d", i/1000))
		if i%1000 == 0 {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Link(original[i%masters], filepath.Join(dir, fmt.Sprintf("%06d.png", i))); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("Setup: %d legal PNG paths, %d masters x %d links, %s", baseline, masters, baseline/masters, time.Since(start))
	run := func(id string) jobStats {
		runtime.GC()
		w := &jobWork{id: id, update: make(chan jobStats, 1)}
		start := time.Now()
		done := make(chan struct{})
		go func() {
			defer close(done)
			w.stats, w.err = managedJob(context.Background(), w, base, spec, []renderSize{{32, 18}}, nil)
		}()
		var peak uint64
		timer := time.NewTicker(100 * time.Millisecond)
		defer timer.Stop()
		var next = 20000
		for {
			select {
			case <-timer.C:
				var ms runtime.MemStats
				runtime.ReadMemStats(&ms)
				peak = max(peak, ms.HeapAlloc)
			case s := <-w.update:
				if s.Scanned >= next {
					t.Logf("%s checkpoint: %d files after %s", id, s.Scanned, time.Since(start))
					next += 20000
				}
			case <-done:
				if w.err != nil {
					t.Fatal(w.err)
				}
				t.Logf("%s: scanned=%d copied=%d reused=%d duplicates=%d failures=%d wall=%s peak sampled Go heap=%.1f MiB", id, w.stats.Scanned, w.stats.Copied, w.stats.Skipped, w.stats.Duplicate, w.stats.Failed, time.Since(start), float64(peak)/(1<<20))
				return w.stats
			}
		}
	}
	a := run("first")
	if a.Copied != masters || a.Duplicate != baseline-masters || a.Failed != 0 || a.Scanned != baseline {
		t.Fatal(a)
	}
	for i := range extra {
		write(i+masters, filepath.Join(src, fmt.Sprintf("new-%03d.png", i)))
	}
	b := run("increment")
	if b.Scanned != baseline+extra || b.Skipped != baseline || b.Copied != extra || b.Failed != 0 || b.Duplicate != 0 {
		t.Fatal(b)
	}
	if entries, err := os.ReadDir(dest); err != nil || len(entries) != masters+extra {
		t.Fatal(err, len(entries))
	}
}
