//go:build curationstress

package desktop

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLargeCuratedRepeat(t *testing.T) {
	const count = 1000
	dest := curatedDir([]string{t.TempDir()})
	src := t.TempDir()
	q := curationRequest{source: src, dest: dest, screens: []renderSize{{320, 180}}, rule: curationRules[0], skipFlat: true}
	// Vary the file bytes independently of the pixels to exercise exact-file deduplication.
	for i := 0; i < count; i++ {
		name := fmt.Sprintf("测试图片-%04d.png", i)
		data := curationBytes(t, curationFixture(t, src, name, byte(i)))
		if err := os.WriteFile(filepath.Join(src, name), append(data, byte(i>>8)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	start := time.Now()
	s, err := q.run(context.Background(), func(curationStats) {})
	if err != nil || s.copied != count || s.failed != 0 {
		t.Fatal(s, err)
	}
	t.Logf("First pass: %d copied, %d failed, %s", s.copied, s.failed, time.Since(start))
	times := map[string]time.Time{}
	sums := map[string][32]byte{}
	entries, err := os.ReadDir(dest)
	if err != nil || len(entries) != count {
		t.Fatal(len(entries), err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		times[e.Name()] = info.ModTime()
		sums[e.Name()] = sha256.Sum256(curationBytes(t, filepath.Join(dest, e.Name())))
	}
	start = time.Now()
	s, err = q.run(context.Background(), func(curationStats) {})
	if err != nil || s.copied != 0 || s.failed != 0 || s.duplicate != count {
		t.Fatal(s, err)
	}
	t.Logf("Repeat pass: %d skipped, %d copied, %d failed, %s", s.duplicate, s.copied, s.failed, time.Since(start))
	// The managed queue must recognize a pre-existing folder produced by
	// the earlier standalone version, then reuse its own SQLite decisions.
	base := t.TempDir()
	spec := jobSpec{Source: src, Destination: dest, Kind: jobCuration, Quality: qualityRules{Weights: qualityDefaults}}
	warm := jobTestRun(t, base, spec, "migration")
	if warm.Duplicate != count || warm.Copied != 0 || warm.Failed != 0 {
		t.Fatal(warm)
	}
	start = time.Now()
	cached := jobTestRun(t, base, spec, "repeat")
	if cached.Skipped != count || cached.Copied != 0 || cached.Failed != 0 {
		t.Fatal(cached)
	}
	t.Logf("Incremental: %d reused, %d copied, %d failed, %s", cached.Skipped, cached.Copied, cached.Failed, time.Since(start))
	entries, err = os.ReadDir(dest)
	if err != nil || len(entries) != count {
		t.Fatal(len(entries), err)
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.ModTime().Equal(times[e.Name()]) || sums[e.Name()] != sha256.Sum256(curationBytes(t, filepath.Join(dest, e.Name()))) {
			t.Fatal("file changed", e.Name(), err)
		}
	}
}
