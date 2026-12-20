//go:build releasecheck

package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Explicit opt-in, disposable profile, local input only. Do not report
// filenames, photo contents, timestamps, tags, OCR text or embeddings.
func TestPortraitReferenceAudit(t *testing.T) {
	root, model := os.Getenv("WF_REFERENCE_ROOT"), os.Getenv("WALLPAPERFLOW_CLIP_TEST")
	if root == "" || model == "" {
		t.Skip("set WF_REFERENCE_ROOT and WALLPAPERFLOW_CLIP_TEST")
	}
	isolatedSession(t)
	if !privacyLocalPath(root) || !privacyLocalPath(model) {
		t.Fatal("requires local storage")
	}
	ctx := context.Background()
	if e := installClip(ctx, clipPath(), model, false, func(string) {}); e != nil {
		t.Fatal("cannot prepare local model")
	}
	defer portraitReference.Store(nil)
	var p *portraitSamples
	var e error
	var seed map[string]portraitSeedEntry
	output := os.Getenv("WF_REFERENCE_PREPARE")
	if output != "" {
		if !privacyLocalPath(output) || filepath.Base(output) != portraitSeedName {
			t.Fatal("require a new local seed file")
		}
		if _, err := os.Lstat(output); !os.IsNotExist(err) {
			t.Fatal("target already exists")
		}
		seed = map[string]portraitSeedEntry{}
		p, e = portraitBuildBatch(ctx, root, nil, nil, 4096, seed)
	} else {
		p, e = portraitBuild(ctx, root, nil, nil)
	}
	if e != nil {
		t.Fatal("sample preparation failed")
	}
	t.Logf("reviewed=%d prepared=%d portraits=%d styles=%d errors=%d", p.scanned, len(seed), p.accepted, len(p.clusters), p.failed)
	if output != "" && p.accepted > 0 {
		b, e := json.Marshal(seed)
		if e != nil {
			t.Fatal("encoding")
		}
		cipher, e := protectLocal(b)
		clear(b)
		if e != nil {
			t.Fatal("protection")
		}
		if e = os.WriteFile(dataPath(portraitSeedName), cipher, 0600); e != nil {
			t.Fatal("writing")
		}
		if len(readPortraitSeed()) != len(seed) {
			t.Fatal("seed round-trip")
		}
		check, err := portraitBuild(ctx, root, nil, nil)
		if err != nil || check.reused < len(seed) || check.accepted != p.accepted {
			t.Fatal("cached ranking mismatch")
		}
		t.Logf("reused=%d", check.reused)
		file, err := os.OpenFile(output, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal("create")
		}
		_, err = file.Write(cipher)
		if file.Close() != nil || err != nil {
			t.Fatal("write")
		}
	}
	if p.failed > 0 && p.accepted == 0 {
		t.Fatal("no usable images")
	}
}
