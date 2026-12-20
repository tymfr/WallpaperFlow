package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestProtectedThumbReaderCollision(t *testing.T) {
	privateTest(t)
	dir := filepath.Join(appBase, "thumbs-v1")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, strings.Repeat("d", 64)+".jpg")
	key, e := loadIndexCipher(appBase, true)
	if e != nil {
		t.Fatal(e)
	}
	original := []byte("sample one")
	save := func(b []byte) {
		t.Helper()
		if e := saveProtectedThumb(path, key, b); e != nil {
			t.Fatal(e)
		}
	}
	save(original)
	ciphertext, _ := os.ReadFile(path)
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	save(original)
	same, _ := os.ReadFile(path)
	if !bytes.Equal(ciphertext, same) || len(same) == 0 || bytes.Contains(same, original) {
		t.Fatal("duplicate replaced or exposed")
	}
	next := []byte("sample two")
	var done sync.WaitGroup
	done.Add(1)
	go func() { defer done.Done(); time.Sleep(65 * time.Millisecond); f.Close() }()
	save(next)
	done.Wait()
	if !matchingThumb(path, key, next) || matchingThumb(path, key, original) {
		t.Fatal("stale image")
	}
	damaged, _ := os.ReadFile(path)
	damaged[len(damaged)-1] ^= 1
	if e = os.WriteFile(path, damaged, 0600); e != nil {
		t.Fatal(e)
	}
	if matchingThumb(path, key, next) {
		t.Fatal("accepted corrupt entry")
	}
	save(next)
	if !matchingThumb(path, key, next) {
		t.Fatal("could not repair")
	}
}
