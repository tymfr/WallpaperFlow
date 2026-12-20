//go:build releasecheck && catalogstress

package desktop

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// This test uses a real on-disk database, GDI+, and independent PNG files.
// Unlike the file-copy stress case, no two original images are hard links.
// Only the last batch is deliberately byte-identical to existing photos.
func TestDiskCatalogSmoke(t *testing.T) { diskCatalogRun(t, 200, 20, 10) }
func TestDiskCatalog100k(t *testing.T)  { diskCatalogRun(t, 100000, 500, 1000) }

type pngCache struct{ buffer *png.EncoderBuffer }

func (p *pngCache) Get() *png.EncoderBuffer  { return p.buffer }
func (p *pngCache) Put(b *png.EncoderBuffer) { p.buffer = b }

func diskCatalogRun(t *testing.T, n, added, copies int) {
	isolatedSession(t)
	root := t.TempDir()
	vol, err := windows.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	var free uint64
	if err := windows.GetDiskFreeSpaceEx(vol, &free, nil, nil); err != nil {
		t.Fatal(err)
	}
	if n >= 100000 && free < 5<<30 {
		t.Fatal("insufficient temporary space for catalog stress test")
	}
	base, src := filepath.Join(root, "测试 数据"), filepath.Join(root, "独立图片")
	current.Directories = []string{src}
	filename := func(i int) string { return filepath.Join(src, fmt.Sprintf("%03d", i/1000), fmt.Sprintf("%06d.png", i)) }
	hashes := make(map[string]string, n+added+copies)
	unique := make(map[string]bool, n+added)
	var inputBytes int64
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed, BufferPool: &pngCache{}}
	images := [2]*image.RGBA{image.NewRGBA(image.Rect(0, 0, 64, 36)), image.NewRGBA(image.Rect(0, 0, 36, 64))}
	write := func(i int, data []byte, dup bool) {
		path := filename(i)
		if i%1000 == 0 {
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
		}
		digest := fmt.Sprintf("%x", sha256.Sum256(data))
		if unique[digest] != dup {
			t.Fatal("fixture digest collision or missing original", i)
		}
		unique[digest] = true
		hashes[path] = digest
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		inputBytes += int64(len(data))
	}
	produce := func(start, count int) {
		begin := time.Now()
		for i := start; i < start+count; i++ {
			im := images[i%2]
			// Vary the palette and gradient of each image. The first RGB pixel
			// independently encodes its identity in the decoded content.
			key := sha256.Sum256([]byte(fmt.Sprint(i)))
			for y := range im.Rect.Dy() {
				for x := range im.Rect.Dx() {
					p := im.Pix[y*im.Stride+x*4:]
					p[0] = key[0] + byte(x)*key[3]
					p[1] = key[1] + byte(y)*key[4]
					p[2] = key[2] + byte(x+y)*key[5]
					p[3] = 255
				}
			}
			binary.LittleEndian.PutUint32(im.Pix, uint32(i)|0xff000000)
			buf.Reset()
			if err := encoder.Encode(&buf, im); err != nil {
				t.Fatal(err)
			}
			write(i, buf.Bytes(), false)
			if (i+1)%20000 == 0 {
				t.Logf("generated %d independent PNGs after %s", i+1, time.Since(begin))
			}
		}
	}
	produce(0, n)
	measure := func(phase string, expectedBuild, exact int) {
		runtime.GC()
		start := time.Now()
		if err := catalogStart(base, current.Directories); err != nil {
			t.Fatal(err)
		}
		defer catalogStop()
		c := catalogLive.Load()
		// One revision for the initial scan, one for each freshly built row,
		// and one for the final duplicate pass when new photos were found.
		wantRev := uint64(1)
		if expectedBuild > 0 {
			wantRev += uint64(expectedBuild) + 1
		}
		last := start
		for {
			done, total, paused := catalogTaskStatus()
			if paused || total > len(hashes) {
				t.Fatal("unexpected catalog state", done, total, paused)
			}
			if done == len(hashes) && total == done && catalogRevision() >= wantRev {
				break
			}
			if time.Since(last) > 30*time.Second {
				last = time.Now()
				t.Logf("%s %d/%d after %s", phase, done, total, time.Since(start))
			}
			if time.Since(start) > 90*time.Minute {
				t.Fatal("catalog stalled", catalogProgress())
			}
			select {
			case <-c.done:
				t.Fatal("indexer exited", catalogProgress())
			case <-time.After(100 * time.Millisecond):
			}
		}
		ready := time.Since(start)
		if got := catalogRevision(); got != wantRev {
			t.Fatalf("%s rebuilt unexpected rows, revision got %d want %d", phase, got, wantRev)
		}
		c.mu.RLock()
		problem := c.lastError
		c.mu.RUnlock()
		if problem != nil {
			t.Fatal(problem)
		}
		scan := time.Now()
		rows := catalogItems()
		if len(rows) != len(hashes) {
			t.Fatal("wrong gallery count", len(rows))
		}
		paths := make([]string, 0, len(rows))
		seen := make(map[string]bool, len(rows))
		for _, row := range rows {
			digest, ok := hashes[row.Path]
			if !ok || seen[row.Path] || row.Broken || row.Width*row.Height != 64*36 || row.Thumb != filepath.Join(base, "thumbs-v1", digest+".jpg") {
				t.Fatalf("invalid entry %s", filepath.Base(row.Path))
			}
			seen[row.Path] = true
			paths = append(paths, row.Path)
		}
		verified := time.Since(scan)
		startQuery := time.Now()
		matches := filterItems(rows, 2, 1, "width>=64")
		if len(matches) != len(rows)/2 {
			t.Fatal("wrong query count", len(matches))
		}
		for _, m := range matches {
			if m.item.Width != 64 {
				t.Fatal("wrong orientation")
			}
		}
		query := time.Since(startQuery)
		duplicates := filterItems(rows, 7, 1, "")
		if len(duplicates) != exact {
			t.Fatal("wrong duplicate count", len(duplicates), exact)
		}
		for _, dupe := range duplicates {
			if dupe.item.Path == dupe.item.DuplicateOf || hashes[dupe.item.Path] != hashes[dupe.item.DuplicateOf] {
				t.Fatal("invalid duplicate pair")
			}
		}
		orderStart := time.Now()
		ranked := catalogOrder(paths, true)
		if len(ranked) != len(unique) {
			t.Fatal("wrong recommendation count", len(ranked))
		}
		order := time.Since(orderStart)
		sample := releaseSampleNow(t)
		catalogStop()
		// Count real files after closing SQLite. Report file lengths, not a
		// free-space delta that could include unrelated processes on this PC.
		var thumbs, store int64
		count := 0
		err := filepath.WalkDir(base, func(path string, d fs.DirEntry, e error) error {
			if e != nil {
				return e
			}
			if d.IsDir() {
				return nil
			}
			info, e := d.Info()
			if e != nil {
				return e
			}
			if filepath.Dir(path) == filepath.Join(base, "thumbs-v1") {
				if !strings.HasSuffix(d.Name(), ".jpg") || !unique[strings.TrimSuffix(d.Name(), ".jpg")] || info.Size() <= 0 {
					return fmt.Errorf("unexpected thumbnail %s", d.Name())
				}
				count++
				thumbs += info.Size()
			} else {
				store += info.Size()
			}
			return nil
		})
		if err != nil || count != len(unique) || store == 0 {
			t.Fatal("disk state", err, count, store)
		}
		releaseReport(t, map[string]any{
			"kind": "disk-catalog", "phase": phase, "paths": len(rows), "built": expectedBuild, "reused": len(rows) - expectedBuild,
			"duplicates": len(duplicates), "thumbs": count, "matched": len(matches), "ranked": len(ranked),
			"indexMs": ready.Milliseconds(), "validateMs": verified.Milliseconds(), "queryMs": query.Milliseconds(), "orderMs": order.Milliseconds(),
			"inputBytes": inputBytes, "databaseBytes": store, "thumbnailBytes": thumbs, "sample": sample,
		})
	}
	measure("cold", n, 0)
	produce(n, added)
	measure("increment", added, 0)
	for i := 0; i < copies; i++ {
		b, err := os.ReadFile(filename(i))
		if err != nil {
			t.Fatal(err)
		}
		write(n+added+i, b, true)
	}
	measure("copies", copies, copies)
	measure("warm", 0, copies)
}
