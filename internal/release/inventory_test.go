package release

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"strings"
	"testing"
)

func TestInventorySignedBytes(t *testing.T) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	line := strings.Repeat("a", 64) + "  WallpaperFlow-4.5.0-x64.msi\r\n"
	for i, data := range []string{line, line + line, strings.Replace(line, "Flow-", "Flow-../", 1), "invalid"} {
		raw := []byte(data)
		h := sha256.Sum256(raw)
		sig, err := ecdsa.SignASN1(rand.Reader, k, h[:])
		if err != nil {
			t.Fatal(err)
		}
		files, err := verifyInventory(&k.PublicKey, raw, sig)
		if (err == nil) != (i == 0) || i == 0 && len(files) != 1 {
			t.Fatal(i, err)
		}
		if _, err = Inventory(raw, sig); err == nil {
			t.Fatal("untrusted signer")
		}
		raw[0] ^= 1
		if _, err = verifyInventory(&k.PublicKey, raw, sig); err == nil {
			t.Fatal("wrong content")
		}
	}
}
