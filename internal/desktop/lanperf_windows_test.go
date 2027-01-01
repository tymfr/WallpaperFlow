package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"photo-rotator/internal/lanshare"
)

func TestLANInterruptedDiskResume(t *testing.T) {
	privateTest(t)
	disk := lanNewDisk([]string{t.TempDir()})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	data := append([]byte("\xff\xd8\xff"), bytes.Repeat([]byte("test"), 65536)...)
	id := sha256.Sum256(data)
	size := int64(len(data))
	if e := disk.SaveRange(ctx, id, ".jpg", size, 0, bytes.NewReader(data[:100])); !errors.Is(e, io.ErrUnexpectedEOF) {
		t.Fatal(e)
	}
	if disk.Has(id) || disk.Offset(id) != 100 {
		t.Fatal("incomplete file was committed")
	}
	other := lanNewDisk(disk.dirs)
	if _, e := other.scan(ctx); e != nil || len(other.List()) != 0 || other.Offset(id) != 0 {
		t.Fatal("new session reused or exposed partial file")
	}
	if e := disk.SaveRange(ctx, id, ".jpg", size, 100, bytes.NewReader(data[100:5000])); !errors.Is(e, io.ErrUnexpectedEOF) || disk.Offset(id) != 5000 {
		t.Fatal("second interruption did not advance", e)
	}
	if e := disk.SaveRange(ctx, id, ".jpg", size, 5000, bytes.NewReader(data[5000:])); e != nil {
		t.Fatal(e)
	}
	if disk.Offset(id) != 0 || !disk.Has(id) {
		t.Fatal("did not finalize resume")
	}
	file, ext, total, e := disk.Open(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	got, e := io.ReadAll(file)
	file.Close()
	if e != nil || ext != ".jpg" || total != size || !bytes.Equal(got, data) {
		t.Fatal("incorrect resumed file", e)
	}
	// A bad final chunk must invalidate the entire cached prefix.
	disk = lanNewDisk([]string{t.TempDir()})
	if e := disk.SaveRange(ctx, id, ".jpg", size, 0, bytes.NewReader(data[:200])); e == nil {
		t.Fatal("unexpected success")
	}
	tail := bytes.Clone(data[200:])
	tail[0] ^= 1
	if e := disk.SaveRange(ctx, id, ".jpg", size, 200, bytes.NewReader(tail)); e == nil || disk.Has(id) || disk.Offset(id) != 0 {
		t.Fatal("accepted unverified tail")
	}
	if e := disk.SaveRange(ctx, id, ".jpg", size, 0, bytes.NewReader(data[:200])); e == nil {
		t.Fatal("unexpected success")
	}
	// A legacy peer may ignore Range and return the complete image.
	if e := disk.SaveRange(ctx, id, ".jpg", size, 0, bytes.NewReader(data)); e != nil {
		t.Fatal(e)
	}
}

func TestLANPartialLifetimeAndBlock(t *testing.T) {
	privateTest(t)
	disk := lanNewDisk([]string{t.TempDir()})
	disk.cloud = &cloudState20{blocked: map[lanshare.ID]bool{}}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	payload := append([]byte("\xff\xd8\xff"), make([]byte, 90)...)
	id := sha256.Sum256(payload)
	disk.cloud.blocked[id] = true
	if !disk.Has(id) || disk.SaveRange(ctx, id, ".jpg", int64(len(payload)), 0, bytes.NewReader(payload)) == nil {
		t.Fatal("downloaded blocked file")
	}
	delete(disk.cloud.blocked, id)
	for i := range 7 {
		payload[5] = byte(i)
		key := sha256.Sum256(payload)
		if disk.SaveRange(ctx, key, ".jpg", int64(len(payload)), 0, bytes.NewReader(payload[:80])) == nil {
			t.Fatal("accepted incomplete transfer")
		}
	}
	if items, e := os.ReadDir(disk.out); e != nil || len(items) != 4 {
		t.Fatal("unbounded parts", e, len(items))
	}
	cancel()
	deadline := time.Now().Add(3 * time.Second)
	for {
		items, e := os.ReadDir(disk.out)
		if e != nil {
			t.Fatal(e)
		}
		if len(items) == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("canceled session leaked incomplete files")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestLANRateGovernor(t *testing.T) {
	disk := lanNewDisk([]string{t.TempDir()})
	disk.perf.battery = true
	disk.perf.powerCheck = time.Now().Add(time.Hour)
	if disk.Parallelism() != 1 {
		t.Fatal("battery did not reduce concurrency")
	}
	disk.setLANSpeed(2, false)
	if disk.Parallelism() != 3 {
		t.Fatal("manual limit ignored")
	}
	if e := disk.Throttle(t.Context(), 1<<20); e != nil {
		t.Fatal(e)
	}
	if time.Until(disk.perf.next) < 300*time.Millisecond {
		t.Fatal("limit not applied")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(disk.Throttle(ctx, 200), context.Canceled) {
		t.Fatal("did not cancel rate wait")
	}
	disk.setLANSpeed(0, false)
	if !disk.perf.next.IsZero() {
		t.Fatal("old speed retained")
	}
}
func TestLANIncrementalManifest(t *testing.T) {
	privateTest(t)
	root := t.TempDir()
	disk := lanNewDisk([]string{root})
	file := catTestPNG(t, root, "a.png", 10, 10, color.RGBA{R: 1, A: 255})
	scan := func(n int) {
		t.Helper()
		if _, e := disk.scan(t.Context()); e != nil || len(disk.List()) != n {
			t.Fatal(n, len(disk.List()), e)
		}
	}
	scan(1)
	old := disk.List()[0]
	scan(1)
	if disk.List()[0] != old {
		t.Fatal("idle rescan changed digest")
	}
	if e := os.Rename(file, filepath.Join(root, "b.png")); e != nil {
		t.Fatal(e)
	}
	catTestPNG(t, root, "c.png", 20, 10, color.RGBA{R: 2, A: 255})
	scan(2)
	if !disk.Has(old) {
		t.Fatal("rename lost file")
	}
	disk.cloud = &cloudState20{blocked: map[lanshare.ID]bool{old: true}}
	scan(1)
	if _, e := disk.Sizes()[old]; e {
		t.Fatal("announced blocked file")
	}
	if _, _, _, e := disk.Open(t.Context(), old); e == nil {
		t.Fatal("sent blocked file")
	}
	delete(disk.cloud.blocked, old)
	scan(2)
	if e := os.Remove(filepath.Join(root, "b.png")); e != nil {
		t.Fatal(e)
	}
	scan(1)
	if disk.Has(old) {
		t.Fatal("stale deleted file")
	}
}

func TestLANRecycleRacesCommit(t *testing.T) {
	privateTest(t)
	root := t.TempDir()
	disk := lanNewDisk([]string{root})
	disk.cloud = &cloudState20{blocked: map[lanshare.ID]bool{}}
	old := sharing
	sharing = &lanJob{disk: disk}
	defer func() { sharing = old }()
	ctx := t.Context()
	if _, e := disk.scan(ctx); e != nil {
		t.Fatal(e)
	}
	data := append([]byte("\xff\xd8\xff"), bytes.Repeat([]byte("test"), 1000)...)
	id := sha256.Sum256(data)
	digest := hex.EncodeToString(id[:])
	r, w := io.Pipe()
	defer r.Close()
	defer w.Close()
	done := make(chan error, 1)
	go func() { done <- disk.SaveRange(ctx, id, ".jpg", int64(len(data)), 0, r) }()
	if _, e := w.Write(data[:200]); e != nil {
		t.Fatal(e)
	}
	cloudRecycled20(digest, true)
	if _, e := w.Write(data[200:]); e != nil {
		t.Fatal(e)
	}
	w.Close()
	if e := <-done; e == nil {
		t.Fatal("recycled photo committed by in-flight download")
	}
	if imgs, e := os.ReadDir(disk.out); e != nil || len(imgs) > 0 {
		t.Fatal("unexpected download", e)
	}
	if !disk.Has(id) || disk.Offset(id) > 0 {
		t.Fatal("missing block after recycle")
	}
	if e := os.WriteFile(filepath.Join(root, "restored.jpg"), data, 0600); e != nil {
		t.Fatal(e)
	}
	cloudRecycled20(digest, false)
	if !disk.Has(id) || disk.cloudBlocked(id) {
		t.Fatal("restored photo should not be re-fetched before the next scan")
	}
	disk.installScan20(map[lanshare.ID]lanFile{}, 0)
	if !disk.Has(id) {
		t.Fatal("stale scanner removed restoration guard")
	}
	if _, e := disk.scan(ctx); e != nil {
		t.Fatal(e)
	}
	if len(disk.List()) != 1 || !disk.Has(id) || len(disk.perf.restored) > 0 {
		t.Fatal("restored photo not re-indexed")
	}
}
