package desktop

import (
	"context"
	"encoding/base64"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGalleryClipPrompts(t *testing.T) {
	if len(clipBank) < 15 {
		t.Fatal("missing prompt vectors")
	}
	for _, p := range clipBank {
		data, err := base64.StdEncoding.DecodeString(p.vector)
		if err != nil || len(data) != 512 {
			t.Fatal(p.label, err)
		}
		var v [512]float32
		for i, x := range data {
			v[i] = float32(int8(x))
		}
		if result := clipPredict(v); len(result) < 1 || result[0] != p.label {
			t.Fatal("clip prompt lookup", p.label, result)
		}
	}
	tmp := t.TempDir()
	bad := filepath.Join(tmp, "bad.onnx")
	if err := os.WriteFile(bad, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := installClip(context.Background(), filepath.Join(tmp, "models", "clip.onnx"), bad, false, func(string) {}); err == nil {
		t.Fatal("corrupted model accepted")
	}
	if err := uninstallClip(bad); err == nil {
		t.Fatal("removed non-model file")
	}
}

func TestGalleryClipNativeModel(t *testing.T) {
	source := os.Getenv("WALLPAPERFLOW_CLIP_TEST")
	if source == "" {
		return
	}
	isolatedSession(t)
	ctx := context.Background()
	progress := func(s string) { t.Log(s) }
	if err := installClip(ctx, clipPath(), source, false, progress); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	p := catTestPNG(t, dir, "sky.png", 380, 200, color.RGBA{45, 175, 218, 255})
	curationFixture(t, dir, "gradient.png", 71)
	if err := catalogStart(appBase, []string{dir}); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catTestWait(t, 8, func(items []CatalogItem) bool { return len(items) == 2 && items[0].Thumb != "" && items[1].Thumb != "" })
	if err := catalogTags(p, []string{"人工标签"}); err != nil {
		t.Fatal(err)
	}
	text, err := scanWithClip(ctx, clipPath(), catalogItems(), progress)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(text)
	for _, item := range catalogItems() {
		if len(item.AutoTags) == 0 || item.AutoTags[0] == "" {
			t.Fatal("no generated tags", text)
		}
		if len(filterItems(catalogItems(), 2, 0, item.AutoTags[0])) == 0 {
			t.Fatal("model tag not searchable", item.AutoTags)
		}
	}
	catalogStop()
	if err := catalogStart(appBase, []string{dir}); err != nil {
		t.Fatal(err)
	}
	catTestWait(t, 5, func(items []CatalogItem) bool { return len(items) == 2 && len(items[0].AutoTags) > 0 })
	if err := clearClipTags(ctx); err != nil {
		t.Fatal(err)
	}
	if it, _ := catalogLookup(p); len(it.AutoTags) > 0 || !slices.Equal(it.Tags, []string{"人工标签"}) {
		t.Fatal("manual tags changed")
	}
	if err := uninstallClip(clipPath()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(clipPath()); !os.IsNotExist(err) {
		t.Fatal(err)
	}
}
