package desktop

import (
	"math"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

func flowContrast(a, b uintptr) float64 {
	lum := func(c uintptr) float64 {
		channel := func(s uint) float64 {
			v := float64(c>>s&255) / 255
			if v <= 0.04045 {
				return v / 12.92
			}
			return math.Pow((v+.055)/1.055, 2.4)
		}
		return .05 + .2126*channel(16) + .7152*channel(8) + .0722*channel(0)
	}
	x, y := lum(a), lum(b)
	return max(x, y) / min(x, y)
}
func TestFlowPaletteContrastAndPrivacy(t *testing.T) {
	deskSession(t)
	wall = &playlist{shown: photoSet{"scene"}}
	desk.selected = 0
	c := &desk.previews[0]
	c.file = "scene"
	for _, src := range []uintptr{0, 0xeeeeee, 0xf6fbff, 0x151008, 0x1155ff, 0xcc3055, 0x16eb5e, 0xe9ba94, 0xff00ff, 0x0000ff, 0xff0000, 0xfff006} {
		c.tone = flowSample([]byte{byte(src), byte(src >> 8), byte(src >> 16), 255})
		if (src == 0 || src == 0xf6fbff) && c.tone != flowColors[0] {
			t.Fatal("neutral fallback", src)
		}
		if flowContrast(flowAccent(), 0x081825) < 4.5 {
			t.Errorf("playback contrast %#x", src)
		}
		for _, dark := range []bool{true, false} {
			darkUI = dark
			if flowContrast(flowInk(), flowWash()) < 4.5 {
				t.Errorf("tab contrast %#x dark %t", src, dark)
			}
		}
	}
	appearance.NoTint = true
	for i, color := range flowColors {
		appearance.FixedColor = i
		if flowAccent() != color {
			t.Fatal("ignored fixed color")
		}
	}
	prefs.Safety = true
	if flowAccent() != flowColors[0] || flowPath(0) != "" {
		t.Fatal("private color or file leaked")
	}
	prefs.Safety = false
	appearance.FixedColor = -1
	if flowAccent() != flowColors[0] {
		t.Fatal("malformed color did not fall back")
	}
}
func TestFlowFramePrivacyAndReducedMotion(t *testing.T) {
	deskSession(t)
	frame := deskPreview{pixels: []byte{2, 3, 4, 5}, old: []byte{11, 12, 13, 14}, blend: make([]byte, 4), since: time.Now()}
	appearance.ReduceMotion = true
	if !slices.Equal(flowFrame(&frame), frame.pixels) || frame.old != nil || frame.blend != nil {
		t.Fatal("reduced motion retained old pixels")
	}
	prefs.Safety = true
	if flowFrame(&frame) != nil {
		t.Fatal("sensitive frame")
	}
	flowLoad(&frame, "stale", 1, 1, false)
	if frame.pixels != nil || frame.file != "" {
		t.Fatal("stale result")
	}
}
func TestFlowAppearanceRoundTrip(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	saved := hub
	defer func() { hub = saved }()
	const cls = "FlowEffectsTest"
	if err := register(cls, hubProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	h, err := createWindow(0x08000080, cls, "", wsPopup|0x02000000, -18000, -18000, hubWidth, hubHeight, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupHub(h, idAppearance)
	for _, check := range []uintptr{hub.backdrop, hub.tint, hub.glow, hub.motion} {
		if !ticked(check) {
			t.Fatal("old settings should default to enabled")
		}
		setTick(check, false)
	}
	setSelection(hub.fixed, 2)
	setSelection(hub.language, 2)
	setSelection(hub.theme, 2)
	if err = hubSave(); err != nil {
		t.Fatal(err)
	}
	if !appearance.NoBackdrop || !appearance.NoTint || !appearance.NoGlow || !appearance.ReduceMotion || appearance.Language != 0 || !darkUI || flowAccent() != flowColors[2] {
		t.Fatal(appearance)
	}
	appearance = appearanceSettings{}
	loadAppearance()
	if appearance.Language != 2 || !appearance.NoBackdrop || !appearance.NoGlow || !appearance.NoTint || !appearance.ReduceMotion || flowAccent() != flowColors[2] {
		t.Fatal("missing persisted appearance", appearance)
	}
}
