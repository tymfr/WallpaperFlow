// Build a release patch from two locally verified installers.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"log"
	"os"
	"photo-rotator/internal/release"
)

func main() {
	if len(os.Args) != 4 {
		log.Fatal("usage: delta old.msi new.msi update.wfdiff")
	}
	load := func(path string) []byte {
		b, e := os.ReadFile(path)
		if e != nil {
			log.Fatal(e)
		}
		return b
	}
	old, now := load(os.Args[1]), load(os.Args[2])
	patch, e := release.MakeDelta(old, now)
	if e != nil {
		log.Fatal(e)
	}
	if e = release.ApplyDelta(context.Background(), bytes.NewReader(old), bytes.NewReader(patch), io.Discard, int64(len(now)), fmt.Sprintf("%x", sha256.Sum256(now))); e != nil {
		log.Fatal(e)
	}
	if len(patch) >= len(now) {
		fmt.Println("Full installer is smaller. Omitting patch.")
		return
	}
	if e = os.WriteFile(os.Args[3], patch, 0600); e != nil {
		log.Fatal(e)
	}
	fmt.Printf("Verified delta %d of %d bytes\n", len(patch), len(now))
}
