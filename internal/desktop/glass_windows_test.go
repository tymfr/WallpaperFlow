package desktop

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func glassPixels(b, g, r byte) []byte {
	return bytes.Repeat([]byte{b, g, r, 255}, glassWidth*glassHeight)
}

func TestGlassWallpaperAndContrast(t *testing.T) {
	deskSession(t)
	oldGlass := glass
	defer func() { glass = oldGlass }()
	for _, dark := range []bool{false, true} {
		darkUI = dark
		for _, px := range [][]byte{{0, 0, 0}, {255, 255, 255}, {255, 0, 0}, {0, 255, 0}, {0, 0, 255}, {90, 130, 205}} {
			raw := glassPixels(px[0], px[1], px[2])
			glass.frame = glassMaterial(raw, flowSample(raw), dark, true)
			if len(glass.frame) != glassBytes || bytes.Equal(glass.frame, raw) {
				t.Fatal("invalid backdrop")
			}
			for i := 0; i < len(glass.frame); i += 4 * 31 {
				p := glass.frame[i:]
				c := uintptr(p[0]) | uintptr(p[1])<<8 | uintptr(p[2])<<16
				if flowContrast(c, glassText()) < 4.5 {
					t.Fatalf("insufficient contrast: dark=%t text=%x surface=%x", dark, glassText(), c)
				}
			}
		}
	}
	raw := glassPixels(80, 31, 184)
	copy(raw[glassBytes/2:], glassPixels(163, 50, 14))
	renderSoften(raw, renderSize{glassWidth, glassHeight})
	p := glassMaterial(raw, flowColors[0], true, false)
	if p[2] <= p[0] || p[len(p)-4] <= p[len(p)-2] || p[glassBytes/2] == p[0] {
		t.Fatal("lost spatial information")
	}
}
func TestGlassChangesAndPrivacy(t *testing.T) {
	deskSession(t)
	var bg wallpaperGlass
	a := deskPreview{file: "night", mist: glassPixels(181, 60, 5), tone: 0x7dcefe}
	b := deskPreview{file: "day", mist: glassPixels(20, 60, 200), tone: 0xffab78}
	t0 := time.Now()
	bg.update(&a, t0)
	if !bg.visible() || bg.tone != a.tone {
		t.Fatal("no initial background")
	}
	first := bytes.Clone(bg.frame)
	bg.update(&b, t0)
	bg.update(&b, t0.Add(160*time.Millisecond))
	if flowMotion() && (bytes.Equal(bg.frame, first) || bytes.Equal(bg.frame, bg.to) || bg.tone == b.tone) {
		t.Fatal("missed midpoint")
	}
	bg.update(&b, t0.Add(330*time.Millisecond))
	if bytes.Equal(bg.frame, first) || bg.tone != b.tone || bg.from != nil {
		t.Fatal("failed to complete")
	}
	appearance.ReduceMotion = true
	bg.update(&a, t0)
	if bg.from != nil || !bytes.Equal(bg.frame, first) {
		t.Fatal("unexpected transition")
	}
	appearance.NoTint = true
	appearance.FixedColor = 2
	bg.update(&b, t0)
	if bg.tone != flowColors[2] || bytes.Equal(bg.frame, first) {
		t.Fatal("fixed color disabled background")
	}
	appearance.NoBackdrop = true
	bg.update(&a, t0)
	if bg.visible() || bg.frame != nil {
		t.Fatal("background switch ignored")
	}
	appearance.NoBackdrop = false
	bg.update(&a, t0)
	plan.Safe = true
	bg.update(&b, t0)
	if bg.visible() || bg.source != nil || bg.tone != 0 || bg.from != nil || bg.to != nil || bg.key.file != "" {
		t.Fatal("privacy leak")
	}
}
func TestGlassMonitorSource(t *testing.T) {
	deskSession(t)
	old, photos := renderer, systemPhotos
	defer func() { renderer = old; systemPhotos = photos }()
	systemPhotos = nil
	original := photoSet{"C:\\library\\pano.jpg"}
	current.Mirror = true
	wall = &playlist{shown: original}
	renderer = &renderService{dir: "C:\\render", originals: original, last: renderJob{screens: displays.screens, paths: photoSet{"C:\\render\\left.jpg", "C:\\render\\right.jpg"}}}
	if wallpaperImage(1) != renderer.last.paths[1] || flowPath(1) != original[0] {
		t.Fatal("wrong panorama slice or favorite target")
	}
	read := func(id string) (string, error) {
		if id == "screenB" {
			return "C:\\images\\other.png", nil
		}
		return "", errors.New("unavailable")
	}
	syncSystemPhotos(read)
	if wallpaperImage(1) != "C:\\images\\other.png" || wallpaperImage(0) != renderer.last.paths[0] || wall.shown[0] != original[0] {
		t.Fatal("OS wallpaper override")
	}
	displays.desktop.id = "desktop2"
	if wallpaperImage(1) != renderer.last.paths[1] {
		t.Fatal("old virtual desktop retained")
	}
	wall.shown = photoSet{"C:\\library\\new.jpg"}
	if wallpaperImage(1) != wall.shown[0] {
		t.Fatal("stale output")
	}
	prefs.Safety = true
	syncSystemPhotos(func(string) (string, error) { t.Fatal("queried in private mode"); return "", nil })
	if wallpaperImage(1) != "" || systemPhotos != nil {
		t.Fatal("private source exposed")
	}
}
