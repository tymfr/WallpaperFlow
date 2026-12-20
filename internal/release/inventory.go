package release

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
)

// The release key is independent of the Windows Authenticode certificate.
// Neither verification mechanism grants the other one's installation rights.
const InventoryKey = "MFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAE/1RQbf9wkJldhFTKWvz9DNTjq/Y5SVjtZDPoRbHZH9iTHx7TJ5OlvCCHsYAbV+5oVgHojumeY/zUI9yDxaRh6A=="

var ErrSignature = errors.New("发布清单签名或摘要无效，已停止更新。")

func Inventory(raw, sig []byte) (map[string]string, error) {
	der, err := base64.StdEncoding.DecodeString(InventoryKey)
	if err != nil {
		return nil, ErrSignature
	}
	k, err := x509.ParsePKIXPublicKey(der)
	pub, ok := k.(*ecdsa.PublicKey)
	if err != nil || !ok {
		return nil, ErrSignature
	}
	return verifyInventory(pub, raw, sig)
}

func verifyInventory(key *ecdsa.PublicKey, raw, sig []byte) (map[string]string, error) {
	if len(raw) == 0 || len(raw) > 4096 || len(sig) > 128 {
		return nil, ErrSignature
	}
	hash := sha256.Sum256(raw)
	if !ecdsa.VerifyASN1(key, hash[:], sig) {
		return nil, ErrSignature
	}
	files := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		digest, name, ok := strings.Cut(strings.TrimSuffix(line, "\r"), "  ")
		if !ok || len(digest) != 64 || name == "" || files[name] != "" || strings.ContainsAny(name, "\\/:\r\n\x00 ") || !strings.HasPrefix(name, "WallpaperFlow") {
			return nil, ErrSignature
		}
		if _, err := hex.DecodeString(digest); err != nil {
			return nil, ErrSignature
		}
		files[name] = strings.ToLower(digest)
	}
	return files, nil
}
