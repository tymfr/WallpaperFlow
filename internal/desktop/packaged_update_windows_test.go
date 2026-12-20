//go:build packaged

package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"photo-rotator/internal/release"
)

// Verify the current MSI and a retained earlier MSI without starting msiexec.
func TestPackagedUpdatePair(t *testing.T) {
	if len(releaseHistory) < 2 || releaseHistory[0].version != productVersion {
		t.Fatal("release history missing current or previous entry")
	}
	previous := releaseHistory[1].version
	dir, err := filepath.Abs(fixturePath("dist"))
	if err != nil {
		t.Fatal(err)
	}
	oldManifest := filepath.Join(dir, previous, "WallpaperFlow.json")
	newManifest := filepath.Join(dir, "WallpaperFlow.json")
	scratch := t.TempDir()
	for _, tc := range []struct {
		source, from, want string
		offer              bool
	}{
		{newManifest, previous, productVersion, true},
		{newManifest, productVersion, productVersion, false},
		{oldManifest, productVersion, previous, false},
	} {
		r, err := release.Check(tc.source, "", scratch, tc.from)
		if err != nil || r.Version != tc.want || r.Newer != tc.offer || (r.Path != "") != tc.offer {
			t.Fatal(tc, r, err)
		}
		file := filepath.Join(filepath.Dir(tc.source), r.File)
		if err = release.VerifyFile(file, r.SHA256); err != nil {
			t.Fatal(err)
		}
		t.Logf("running %s, manifest %s, offered=%v", tc.from, tc.want, tc.offer)
	}
	r, err := release.Check(newManifest, "", scratch, previous)
	if err != nil {
		t.Fatal(err)
	}
	// Swap only a private test copy. A real Windows Installer database with a
	// matching filename but different version must fail the final digest check.
	changed := filepath.Join(scratch, r.File)
	b, err := os.ReadFile(filepath.Join(dir, previous, "WallpaperFlow-"+previous+"-x64.msi"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(changed, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err = release.VerifyFile(changed, r.SHA256); err == nil {
		t.Fatal("old MSI accepted after substitution")
	}
	t.Log("substituted MSI rejected")
}
