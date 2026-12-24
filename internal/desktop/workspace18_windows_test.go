package desktop

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"

	"testing"
)

func TestFeedback18(t *testing.T) {
	privateTest(t)
	own := inspirationShot{Digest: "own", Own: true, Path: filepath.Join(t.TempDir(), "photo.jpg"), Stage18: 2}
	ref := inspirationShot{Digest: "ref"}
	p := inspirationProject{Shots: []inspirationShot{own, ref}}
	code := proofID18(own)
	for _, s := range []string{"", "WF18", "WF18 " + code + " unknown", "WF18 " + code + " " + code, "WF18 " + proofID18(ref)} {
		if _, err := receive18(&p, s); err == nil || p.Shots[0].Pick18 {
			t.Fatal("non-atomic", s)
		}
	}
	if n, e := receive18(&p, "WF18 "+code); e != nil || n != 1 || !p.Shots[0].Pick18 || p.Shots[0].Stage18 != 2 {
		t.Fatal(e)
	}
}
func TestPreview18(t *testing.T) {
	src := bytes.Repeat([]byte{250, 250, 250, 255}, 25)
	orig := bytes.Clone(src)
	for i := 1; i <= 3; i++ {
		out := localMap18(src, 5, 5, i)
		if out[0] == src[0] || !bytes.Equal(src, orig) {
			t.Fatal(i)
		}
		if i != 3 && out[48] != src[48] {
			t.Fatal("changed center")
		}
	}
	pool := framePool18{}
	for i := 0; i < 30; i++ {
		pool.put(frameKey18{size: renderSize{i, 1}}, cullFrame{pixels: []byte{1}})
	}
	if len(pool.frames) != 20 {
		t.Fatal(len(pool.frames))
	}
	if _, ok := pool.get(frameKey18{size: renderSize{0, 1}}); ok {
		t.Fatal("old entry retained")
	}
	if _, ok := pool.get(frameKey18{size: renderSize{29, 1}}); !ok {
		t.Fatal("recent entry missing")
	}
}
func TestBundle18(t *testing.T) {
	privateTest(t)
	dir := t.TempDir()
	for _, n := range []string{"sample.gguf", "mmproj-test.gguf", "llama-mtmd-cli.exe"} {
		if e := os.WriteFile(filepath.Join(dir, n), []byte("GGUF test fixture"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	if m, e := bundle18(dir); e != nil || m.exe == "" || m.weights == m.projector {
		t.Fatal(m, e)
	}
	if e := os.WriteFile(filepath.Join(dir, "second.gguf"), []byte("GGUF fixture"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := bundle18(dir); e == nil {
		t.Fatal("ambiguous package")
	}
}
func TestProof18Integration(t *testing.T) {
	privateTest(t)
	paths := journalFixtures(t, 0)
	path := paths[0]
	src, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	s := inspirationShot{Own: true, Digest: hashProofTest18(src), Path: path, Stage18: 2}
	b := proofImage18(s)
	if len(b) == 0 || bytes.Contains(b, []byte("Exif")) || bytes.Contains(b, []byte("GPS")) {
		t.Fatal("invalid metadata")
	}
	c, e := jpeg.DecodeConfig(bytes.NewReader(b))
	if e != nil || max(c.Width, c.Height) > 1440 {
		t.Fatal(c, e)
	}
	s.Digest = "changed"
	if proofImage18(s) != nil {
		t.Fatal("exported replaced image")
	}
}
func hashProofTest18(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func TestTechnical18(t *testing.T) {
	if !slowShutter18(.025, 85, 35) || slowShutter18(.001, 85, 35) || slowShutter18(.5, 0, 0) || slowShutter18(0, 85, 35) {
		t.Fatal("EXIF shutter cue")
	}
}
