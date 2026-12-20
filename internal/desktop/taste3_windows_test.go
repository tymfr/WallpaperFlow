package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"photo-rotator/internal/release"
	"slices"
	"testing"
)

func TestTaste3SemanticPrompts(t *testing.T) {
	axes := map[string]int{}
	for _, p := range stylePrompts() {
		if p.label == "" {
			continue
		}
		axes[p.axis]++
		labels := styleLabels(p.vector, []string{"人像", "近景人像"}, 2)
		if !slices.Contains(labels, p.label) || !slices.Contains(aiCategories()[styleGroup(p.axis)], p.label) {
			t.Fatal("missing", p.axis, p.label, labels)
		}
		if len(styleLabels(p.vector, []string{"人像"}, 3)) != 0 || len(styleLabels(p.vector, []string{"风景"}, 0)) != 0 {
			t.Fatal("spurious label")
		}
		if p.axis == "妆容" && slices.Contains(styleLabels(p.vector, []string{"人像", "环境人像"}, 2), p.label) {
			t.Fatal("face too distant")
		}
	}
	if len(axes) != 5 {
		t.Fatal(axes)
	}
}
func TestTaste3GazeAndJaw(t *testing.T) {
	p := mockMesh()
	for i, xy := range map[int][2]float32{468: {94, 101}, 473: {162, 101}, 150: {91, 195}, 379: {165, 195}, 149: {96, 199}, 378: {160, 199}, 176: {100, 204}, 400: {156, 204}} {
		p[3*i], p[3*i+1] = xy[0], xy[1]
	}
	a := meshRatios(p, 7)
	if a[4][0] != 25 || a[5][0] != 25 {
		t.Fatal(a)
	}
	b := a
	b[4] = [4]uint8{11, 25, 11, 25}
	c := contourCache{Advanced: true, Details: map[string]meshShape{"a": a, "b": b}}
	var m meshProfile
	m.train(c, tasteFile{Portraits: []tasteAnswer{{Left: "a", Right: "b", Choice: tasteLeft, Focus: focusGaze}}})
	n, why := m.adjust(a, focusGaze)
	if n <= 0 || why != "眼神方向接近偏好" {
		t.Fatal(n, why)
	}
	if n, _ = m.adjust(a, focusJaw); n != 0 {
		t.Fatal("focus leak")
	}
	p[3*468] = 10
	if meshRatios(p, 7)[4] != ([4]uint8{}) {
		t.Fatal("invalid iris")
	}
}
func TestTaste3HeldOutAndMigration(t *testing.T) {
	ratingFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	defer dnaStop()
	if e := atomicJSON(dataPath("dna.json"), dnaConfig{Enabled: true}); e != nil {
		t.Fatal(e)
	}
	a := meshRatios(mockMesh(), 7)
	oldShape := [4][4]uint8{a[0], a[1], a[2], a[3]}
	if e := atomicJSON(dataPath("contour.json"), map[string]any{"Advanced": true, "References": map[string]bool{"a": true}, "Details": map[string][4][4]uint8{"a": oldShape}}); e != nil {
		t.Fatal(e)
	}
	dnaStart()
	if on, _, _ := meshStatus(); on {
		t.Fatal("consent missing")
	}
	if e := meshSet(true); e != nil || !contourMissing("a") {
		t.Fatal("upgrade missing", e)
	}
	m := map[string]bool{"a": true}
	oldHold := auditHold.Swap(&m)
	defer auditHold.Store(oldHold)
	dnaReferences(map[string]bool{"a": true})
	if _, n, _ := meshStatus(); n != 0 {
		t.Fatal("held sample was trained")
	}
	auditHold.Store(nil)
	dnaLearn()
	if _, n, _ := meshStatus(); n != 1 {
		t.Fatal("temporary sample lost")
	}
}
func TestIncrementalReleaseIntegration(t *testing.T) {
	base := bytes.Repeat([]byte("previous signed payload "), 12000)
	target := append(bytes.Clone(base), []byte("updated")...)
	delta, err := release.MakeDelta(base, target)
	if err != nil {
		t.Fatal(err)
	}
	for _, corrupt := range []bool{false, true} {
		dir := t.TempDir()
		if err = os.WriteFile(filepath.Join(dir, "WallpaperFlow-1.0.0-x64.msi"), base, 0600); err != nil {
			t.Fatal(err)
		}
		makeAsset := func(name string, b []byte) map[string]any {
			return map[string]any{"state": "uploaded", "name": name, "size": len(b), "digest": fmt.Sprintf("sha256:%x", sha256.Sum256(b)), "browser_download_url": ghAssets + "v2.0.0/" + name}
		}
		metadata, _ := json.Marshal(map[string]any{"tag_name": "v2.0.0", "assets": []any{makeAsset("WallpaperFlow-2.0.0-x64.msi", target), makeAsset("WallpaperFlow-2.0.0-x64.wfdiff", delta)}})
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.ContentLength > 0 {
				t.Error("non-download")
			}
			switch filepath.Ext(r.URL.Path) {
			case ".msi":
				if !corrupt {
					t.Error("unnecessary full download")
				}
				w.Write(target)
			case ".wfdiff":
				if corrupt {
					w.Write([]byte("invalid"))
				} else {
					w.Write(delta)
				}
			default:
				w.Write(metadata)
			}
		}))
		client := srv.Client()
		to, _ := url.Parse(srv.URL)
		client.Transport = loopbackTransport{to, client.Transport}
		result, e := checkGithub(context.Background(), client, dir, "1.0.0", true)
		srv.Close()
		if e != nil || result.incremental == corrupt {
			t.Fatal(corrupt, e)
		}
		got, e := os.ReadFile(result.Path)
		if e != nil || !bytes.Equal(got, target) {
			t.Fatal("wrong installer")
		}
	}
}
func TestVersionRecoveryGuard(t *testing.T) {
	deskSession(t)
	prior := localProtection.Swap(true)
	defer localProtection.Store(prior)
	if err := rememberVersion(); err != nil {
		t.Fatal(err)
	}
	var item previousBuild
	if err := readJSON("previous-build.json", &item); err != nil {
		t.Fatal(err)
	}
	if _, _, e := verifiedPrevious(); e == nil {
		t.Fatal("same version allowed")
	}
	item.Version = "1.8.0"
	if e := atomicJSON(dataPath("previous-build.json"), item); e != nil {
		t.Fatal(e)
	}
	exe, _, err := verifiedPrevious()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(exe, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err = verifiedPrevious(); err == nil {
		t.Fatal("tamper")
	}
	done := sessionMarker(appBase)
	if _, e := os.Stat(dataPath("session-active.dat")); e != nil {
		t.Fatal(e)
	}
	sessionMarker(appBase)()
	done()
	if _, e := os.Stat(dataPath("session-active.dat")); !os.IsNotExist(e) {
		t.Fatal(e)
	}
}
