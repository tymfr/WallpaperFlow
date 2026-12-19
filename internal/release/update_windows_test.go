package release

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func updateManifest(t *testing.T, v string, content []byte) Manifest {
	t.Helper()
	return Manifest{Product: "WallpaperFlow", Version: v, File: "WallpaperFlow-" + v + "-x64.msi", SHA256: fmt.Sprintf("%x", sha256.Sum256(content)), Notes: "测试更新"}
}

func TestManifestComparison(t *testing.T) {
	for _, tc := range []struct {
		candidate, current string
		newer              bool
	}{
		{"1.0.0", "1.0.0-beta.1", true}, {"1.0.0-beta.11", "1.0.0-beta.2", true},
		{"1.0.0-beta.12", "1.0.0", false}, {"1.0.0-beta.1", "1.0.0-beta.1", false},
		{"1.2.10", "1.2.9", true}, {"1.1.1", "1.2.0", false}, {"2.0.0", "1.255.654", true},
	} {
		m := updateManifest(t, tc.candidate, nil)
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		r, err := ReadManifest(strings.NewReader(string(b)), tc.current)
		if err != nil || r.Newer != tc.newer {
			t.Error(tc, r, err)
		}
	}
}

func TestRejectInvalidManifest(t *testing.T) {
	for _, v := range []string{"", "1.0", "1.0.0.1", "1.0.655", "1.0.0-beta.99", "1.0.1-beta.001", "1.0.0-rc", "-1.2.3", "1.2.3/../../"} {
		if _, err := version(v); err == nil {
			t.Errorf("accepted %q", v)
		}
	}
	m := updateManifest(t, "1.0.0", nil)
	for _, bad := range []func(*Manifest){
		func(x *Manifest) { x.File = filepath.Join("..", m.File) },
		func(x *Manifest) { x.File = "evil.exe" },
		func(x *Manifest) { x.Product = "Other" },
		func(x *Manifest) { x.Notes = "bad\x00message" },
		func(x *Manifest) { x.SHA256 = "abc" },
	} {
		clone := m
		bad(&clone)
		b, _ := json.Marshal(clone)
		if _, err := ReadManifest(strings.NewReader(string(b)), "0.0.1"); err == nil {
			t.Errorf("accepted %+v", clone)
		}
	}
	if _, err := ReadManifest(strings.NewReader(strings.Repeat("x", 65537)), "0.0.1"); err == nil {
		t.Fatal("oversize")
	}
}

func TestOfflineRelease(t *testing.T) {
	dir := t.TempDir()
	data := []byte("isolated package")
	m := updateManifest(t, "1.0.1", data)
	manifest := filepath.Join(dir, "WallpaperFlow.json")
	payload := filepath.Join(dir, m.File)
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(manifest, b, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = Check(manifest, "", dir, "1.0.0"); err == nil {
		t.Fatal("missing package")
	}
	if err = os.WriteFile(payload, data, 0600); err != nil {
		t.Fatal(err)
	}
	r, err := Check(manifest, "", dir, "1.0.0")
	if err != nil || r.Path != payload || !r.Newer {
		t.Fatal(r, err)
	}
	if err = os.WriteFile(payload, []byte("rewritten"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = VerifyFile(payload, r.SHA256); err == nil {
		t.Fatal("tampering after check accepted")
	}
	if _, err = Check(manifest, "", dir, "1.0.0"); err == nil {
		t.Fatal("invalid hash accepted")
	}
	if err = signedFile(payload); err == nil {
		t.Fatal("unsigned file accepted")
	}
}

func TestReleaseRejectsUntrustedSources(t *testing.T) {
	for _, source := range []string{"http://localhost/feed", "https://name@example.invalid/feed", "https://example.invalid:444/feed"} {
		if _, err := Check(source, source, t.TempDir(), "1.0.0"); err == nil {
			t.Fatalf("accepted %s", source)
		}
	}
	for _, source := range []string{"https://example.invalid/feed", "relative.json", "\\\\server\\share\\update.json"} {
		if _, err := Check(source, "", t.TempDir(), "1.0.0"); err == nil {
			t.Fatalf("accepted %s", source)
		}
	}
}
