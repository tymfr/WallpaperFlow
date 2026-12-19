//go:build releasecheck

package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

// Native release screenshots show actual ratings for the six bundled images.
// The test profile lives in a temporary directory; no live library or display
// settings, input simulation or model download are used.
func TestAIStudioLocal(t *testing.T) {
	dest := os.Getenv("WF_STUDIO_REAL")
	if dest == "" {
		t.Skip("requires local model files and a destination")
	}
	clip, kit := os.Getenv("WALLPAPERFLOW_CLIP_TEST"), os.Getenv("WF_AI_KIT_TEST")
	if !filepath.IsAbs(clip) || !filepath.IsAbs(kit) {
		t.Fatal("set WALLPAPERFLOW_CLIP_TEST and WF_AI_KIT_TEST")
	}
	if err := os.MkdirAll(dest, 0700); err != nil {
		t.Fatal(err)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, prior := mainWindow, studio
	defer func() { mainWindow, studio = old, prior }()
	aiRuntimeStart()
	defer aiRuntimeStop()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	standard := t.TempDir()
	for name, path := range map[string]string{"vision_model_quantized.onnx": clip, kitNima.name: filepath.Join(kit, kitNima.name)} {
		source, e := os.Open(path)
		if e != nil {
			t.Fatal(e)
		}
		target, e := os.Create(filepath.Join(standard, name))
		if e != nil {
			source.Close()
			t.Fatal(e)
		}
		_, e = io.Copy(target, source)
		source.Close()
		closeErr := target.Close()
		if e != nil || closeErr != nil {
			t.Fatal(e, closeErr)
		}
	}
	dir := t.TempDir()
	for i, name := range []string{"星河入梦", "日照金山", "林深见雾", "暮色来信", "月下潮汐", "琥珀沙丘"} {
		data, err := welcomeArt.ReadFile(fmt.Sprintf("internal/art/welcome/%d.jpg", i+1))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name+".jpg"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	current.Directories = []string{dir}
	if err := catalogStart(appBase, current.Directories); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catalogReady = true
	catTestWait(t, 12, func(items []CatalogItem) bool {
		if len(items) != 6 {
			return false
		}
		for _, it := range items {
			if it.Thumb == "" {
				return false
			}
		}
		return true
	})
	displays.screens = []monitor{{"demo", rect{0, 0, 1920, 1080}}}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	appearance.Theme = 2
	updateTheme()
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowAIStudioReleaseTest"
	if err := register(cls, studioProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	var err error
	mainWindow, err = createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, studioW, studioH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	setupStudio(mainWindow, aiQuery)
	u := studio
	defer func() { closeAIDesk(); <-u.thumbs.done }()
	user.NewProc("ShowWindow").Call(mainWindow, 4)
	wait := func() {
		t.Helper()
		for {
			u.pollResults()
			if !u.poll && u.incoming == nil {
				return
			}
			if ctx.Err() != nil {
				t.Fatal("render timeout", u.notice)
			}
			time.Sleep(time.Millisecond * 20)
		}
	}
	press := func(id uintptr) { send(u.controls[id], 0xf5, 0, 0) }
	shot := func(name string) {
		t.Helper()
		wait()
		capturePlayer(t, filepath.Join(dest, name+".png"), studioW, studioH)
	}
	wait()
	press(adModels)
	source := standard
	u.chooseModelDir = func(uintptr, string) (string, error) { return source, nil }
	for _, id := range []uintptr{adStandard, adChinese} {
		press(id)
		for aiStatus().Running {
			if ctx.Err() != nil {
				aiCancel()
				t.Fatal("install timeout", aiStatus())
			}
			time.Sleep(60 * time.Millisecond)
			aiDeskTick()
		}
		aiDeskTick()
		if !u.ready[0] || !u.ready[1] || u.ready[2] != (id == adChinese) {
			t.Fatal("import", id, u.status, u.ready)
		}
		source = kit
	}
	if !u.status.Economy || !u.ready[0] || !u.ready[1] || !u.ready[2] {
		t.Fatal("model options", u.status, u.ready)
	}
	press(adStart)
	for aiStatus().Running {
		if ctx.Err() != nil {
			aiCancel()
			t.Fatal("scan timeout", aiStatus())
		}
		time.Sleep(125 * time.Millisecond)
		aiDeskTick()
	}
	aiDeskTick()
	if u.status.Failed != 0 || u.status.Indexed != 6 {
		t.Fatal(u.notice, u.status)
	}
	t.Log(u.status)
	shot("ai-models")
	press(adPicks)
	wait()
	if len(u.cards) != 6 {
		t.Fatal("daily results", len(u.cards), u.notice)
	}
	for i, c := range u.cards {
		if !c.HasNima || len(c.Tags) == 0 || c.Score < 1 || c.Score > 100 {
			t.Fatal("missing analysis", i)
		}
		t.Log(filepath.Base(c.Item.Path), c.Score, c.Tags)
	}
	shot("ai-studio")
	press(adInspect)
	shot("ai-details")
	press(adInspect)
	source = u.cards[u.pick].Item.Path
	press(adSimilar)
	wait()
	if len(u.cards) != 5 || u.cards[0].Item.Path == source || u.cards[0].Similarity <= 0 {
		t.Fatal("nearest images", len(u.cards), u.notice)
	}
	shot("ai-similar")
	setText(u.controls[adText], "有星星和月亮的蓝色湖面")
	press(adFind)
	wait()
	if len(u.cards) == 0 || u.cards[0].Similarity <= 0 {
		t.Fatal("Chinese semantic search", len(u.cards), u.notice)
	}
	t.Logf("Top search result %s %.4f", filepath.Base(u.cards[0].Item.Path), u.cards[0].Similarity)
	shot("ai-search")
}
