package release

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"math/rand"
	"testing"
)

func TestDelta(t *testing.T) {
	base := make([]byte, 2<<20)
	rand.New(rand.NewSource(7)).Read(base)
	target := append(append([]byte("new header"), base[:75272]...), base[76171:]...)
	digest := fmt.Sprintf("%x", sha256.Sum256(target))
	patch, err := MakeDelta(base, target)
	if err != nil || len(patch) >= len(target)/4 {
		t.Fatal(err, len(patch))
	}
	apply := func(b, p []byte, ctx context.Context) error {
		var out bytes.Buffer
		err := ApplyDelta(ctx, bytes.NewReader(b), bytes.NewReader(p), &out, int64(len(target)), digest)
		if err == nil && !bytes.Equal(target, out.Bytes()) {
			t.Fatal("corrupt output")
		}
		return err
	}
	ctx := context.Background()
	if err = apply(base, patch, ctx); err != nil {
		t.Fatal(err)
	}
	bad := bytes.Clone(patch)
	bad[50] ^= 1
	for _, p := range [][]byte{nil, patch[:43], patch[:len(patch)-1], append(bytes.Clone(patch), 0), bad} {
		if apply(base, p, ctx) == nil {
			t.Fatal("accepted malformed patch")
		}
	}
	if apply(target, patch, ctx) == nil {
		t.Fatal("wrong version accepted")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if apply(base, patch, cancelCtx) != context.Canceled {
		t.Fatal("not canceled")
	}
}
