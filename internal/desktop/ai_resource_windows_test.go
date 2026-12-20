//go:build releasecheck

package desktop

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"testing"
	"time"
)

// Explicit opt-in, isolated profile, no paths or image contents in the log.
// Read only the requested photo files. No modifications or desktop changes.
func TestAIResource(t *testing.T) {
	if os.Getenv("WF_AI_RESOURCE") == "" {
		t.Skip("opt-in local resource benchmark")
	}
	deskSession(t)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	token, e := initGraphics()
	if e != nil {
		t.Fatal(e)
	}
	defer gdip.NewProc("GdiplusShutdown").Call(token)
	aiRuntimeStart()
	defer aiRuntimeStop()
	aiService.Lock()
	aiService.conf.Economy = true
	aiService.Unlock()
	root := os.Getenv("WF_AI_SAMPLE")
	if root == "" {
		root = fixturePath("internal/art/welcome")
	}
	n, _ := strconv.Atoi(os.Getenv("WF_AI_COUNT"))
	if n < 1 {
		n = 6
	}
	ctx := context.Background()
	var paths []string
	e = filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type().IsRegular() && photoFile(name) {
			if st, err := d.Info(); err == nil && st.Size() < 12<<20 {
				paths = append(paths, name)
			}
		}
		if len(paths) >= n {
			return fs.SkipAll
		}
		return nil
	})
	if e != nil || len(paths) < n {
		t.Fatal("sample size", len(paths))
	}
	if err := installClip(ctx, clipPath(), os.Getenv("WALLPAPERFLOW_CLIP_TEST"), false, func(string) {}); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"nima", "chinese"} {
		if e = installAIKit(ctx, kind, os.Getenv("WF_AI_KIT_TEST"), func(string) {}); e != nil {
			t.Fatal(e)
		}
	}
	start := releaseSampleNow(t)
	measure := func(phase string, n int) {
		sample := releaseSampleNow(t)
		seconds := sample.At.Sub(start.At).Seconds()
		cpu := float64(sample.CPU100ns-start.CPU100ns) * 1e-7
		var size int64
		for _, suffix := range []string{"", "-wal", "-shm"} {
			if st, err := os.Stat(dataPath("ai-features.sqlite3" + suffix)); err == nil {
				size += st.Size()
			}
		}
		t.Logf("%s n=%d elapsed=%.2fs process_cpu=%.2fs avg_machine=%.2f%% logical=%d working=%.1fMiB peak=%.1fMiB cache=%dB", phase, n, seconds, cpu, 100*cpu/seconds/float64(runtime.NumCPU()), runtime.NumCPU(), float64(sample.WorkingSet)/(1<<20), float64(sample.PeakWorkingSet)/(1<<20), size)
		start = sample
	}
	time.Sleep(2500 * time.Millisecond)
	measure("idle-before", 0)
	a, e := newAIAnalyzer(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer a.close()
	var aesthetic, technical, final []int
	var stamps []int64
	var digests, valid []string
	for _, p := range paths {
		st, e := os.Stat(p)
		if e != nil {
			continue
		}
		raw, e := curationHash(ctx, p)
		if e != nil {
			continue
		}
		hash := fmt.Sprintf("%x", raw)
		a.beforeDecode(p)
		img, w, h, e := catThumbnail(p)
		if e != nil {
			continue
		}
		q := qualityAnalyze(img, renderSize{w, h}, nil, qualityDefaults)
		result, e := a.analyze(p, hash, q)
		if e != nil {
			if len(valid) == 0 {
				t.Fatal("first sample failed", e)
			}
			continue
		}
		aesthetic = append(aesthetic, result.Aesthetic)
		technical = append(technical, result.Technical)
		final = append(final, result.Score)
		valid = append(valid, p)
		stamps = append(stamps, st.ModTime().UnixNano())
		digests = append(digests, hash)
		if len(valid)%100 == 0 {
			t.Logf("standard progress=%d", len(valid))
		}
	}
	if len(valid) < n*9/10 {
		t.Fatal("too few readable images", len(valid))
	}
	measure("standard", len(valid))
	for i, x := range [][]int{aesthetic, technical, final} {
		slices.Sort(x)
		t.Logf("%s min=%d p25=%d median=%d p75=%d max=%d", []string{"aesthetic", "technical", "combined"}[i], x[0], x[len(x)/4], x[len(x)/2], x[3*len(x)/4], x[len(x)-1])
	}
	a.release()
	for i, p := range valid {
		if err := a.chineseOnly(p, digests[i], stamps[i]); err != nil {
			t.Fatalf("chinese sample %d: %v", i, err)
		}
		if i%100 == 99 {
			t.Logf("chinese progress=%d", i+1)
		}
	}
	measure("chinese", len(valid))
	a.release()
	for i, p := range valid {
		if _, err := a.analyze(p, digests[i], qualityResult{}); err != nil {
			t.Fatal(err)
		}
		if err := a.chineseOnly(p, digests[i], stamps[i]); err != nil {
			t.Fatal(err)
		}
	}
	if a.held || a.clip != nil || a.cn != nil || a.nima != nil {
		t.Fatal("inference on cache hit")
	}
	measure("cache-hit", len(valid))
	a.close()
	time.Sleep(5 * time.Second)
	measure("idle-after", 0)
}
