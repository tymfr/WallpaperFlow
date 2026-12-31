package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"photo-rotator/internal/lanshare"
)

func TestLANDiskSync(t *testing.T) {
	privateTest(t)
	ctx := t.Context()
	a, b, c := t.TempDir(), t.TempDir(), t.TempDir()
	first := catTestPNG(t, a, "相同.png", 40, 40, color.RGBA{20, 30, 50, 255})
	data, e := os.ReadFile(first)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(b, "已改名.png"), data, 0600); e != nil {
		t.Fatal(e)
	}
	catTestPNG(t, a, "另一个.png", 50, 42, color.RGBA{230, 30, 50, 255})
	original := catTestPNG(t, b, "另一个.png", 50, 42, color.RGBA{20, 220, 50, 255})
	old, _ := os.ReadFile(original)
	skip := filepath.Join(b, ".WallpaperFlow-Recycle")
	if e = os.Mkdir(skip, 0700); e != nil {
		t.Fatal(e)
	}
	catTestPNG(t, skip, "回收.png", 50, 42, color.RGBA{1, 2, 3, 255})
	x, y, z := lanNewDisk([]string{a}), lanNewDisk([]string{b}), lanNewDisk([]string{c})
	scan := func(d *lanDisk) {
		t.Helper()
		if n, e := d.scan(ctx); n != 0 || e != nil {
			t.Fatal(n, e)
		}
	}
	scan(x)
	scan(y)
	scan(z)
	move := func(to, from *lanDisk) int {
		t.Helper()
		count := 0
		for _, id := range from.List() {
			if to.Has(id) {
				continue
			}
			r, ext, size, e := from.Open(ctx, id)
			if e != nil {
				t.Fatal(e)
			}
			e = to.Save(ctx, id, ext, size, r)
			r.Close()
			if e != nil {
				t.Fatal(e)
			}
			count++
		}
		return count
	}
	if move(y, x) != 1 || move(x, y) != 1 || move(z, y) != 3 {
		t.Fatal("union or deduplication")
	}
	scan(z)
	scan(x)
	scan(y)
	if now, e := os.ReadFile(original); e != nil || !bytes.Equal(now, old) {
		t.Fatal("overwrote existing photo")
	}
	if move(y, x) != 0 || move(z, x) != 0 || len(z.List()) != 3 {
		t.Fatal("repeated transfer")
	}
	// The file remains locally usable with no peer running.
	if paths, e := scanPhotos(c); e != nil || len(paths) != 3 {
		t.Fatal(paths, e)
	}
	id := sha256.Sum256(data)
	if _, _, _, e := z.Open(ctx, lanshare.ID{}); e == nil {
		t.Fatal("unknown request")
	}
	r, _, _, e := z.Open(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if got, e := io.ReadAll(r); e != nil || !bytes.Equal(got, data) {
		t.Fatal("changed bytes")
	}
}
func TestLANRejectBrokenAndCollision(t *testing.T) {
	privateTest(t)
	root := t.TempDir()
	d := lanNewDisk([]string{root})
	file := catTestPNG(t, t.TempDir(), "photo.png", 70, 60, color.RGBA{54, 27, 200, 255})
	b, _ := os.ReadFile(file)
	id := sha256.Sum256(b)
	ctx := t.Context()
	for _, bad := range []struct {
		key  lanshare.ID
		ext  string
		data []byte
	}{{id, ".png", b[:17]}, {lanshare.ID{}, ".png", b}, {id, ".exe", b}, {id, "../.png", b}} {
		if e := d.Save(ctx, bad.key, bad.ext, int64(len(b)), bytes.NewReader(bad.data)); e == nil {
			t.Fatal("bad transfer")
		}
	}
	files, _ := os.ReadDir(d.out)
	if len(files) != 0 {
		t.Fatal("partial files on disk")
	}
	collision := filepath.Join(d.out, fmt.Sprintf("%x.png", id))
	if e := os.WriteFile(collision, []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := d.Save(ctx, id, ".png", int64(len(b)), bytes.NewReader(b)); e != nil {
		t.Fatal(e)
	}
	if old, _ := os.ReadFile(collision); string(old) != "original" {
		t.Fatal("collision overwrote the file")
	}
}
func TestLANWindowAndPermissions(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	initStyle()
	defer freeStyle()
	defer closeLANShare()
	if ok, e := navCommand(idLANShare); !ok || e != nil || lanForm.h == 0 {
		t.Fatal(e)
	}
	send(lanForm.h, wmCommand, lanNew, 0)
	if len(editText(lanForm.codeField())) != 26 {
		t.Fatal("code generation")
	}
	if e := lanBegin(); e == nil || sharing != nil {
		t.Fatal("offline session")
	}
	if e := privacySave(privacyPolicy{Mode: 1, Days: 7}); e != nil {
		t.Fatal(e)
	}
	if _, e := issuePermit(networkLAN, true, func() bool { return false }); !errors.Is(e, errOffline) {
		t.Fatal(e)
	}
	grant, e := issuePermit(networkLAN, true, func() bool { return true })
	if e != nil {
		t.Fatal(e)
	}
	ctx, stop, e := syncNetworkContext(context.Background(), grant)
	if e != nil {
		t.Fatal(e)
	}
	defer stop()
	if e = privacySave(defaultPrivacy()); e != nil {
		t.Fatal(e)
	}
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("network grant not revoked")
	}
	closePrivateViews()
	if lanForm.h != 0 {
		t.Fatal("private view not closed")
	}
}
