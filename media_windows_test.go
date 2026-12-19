package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestMediaPowerCalendar(t *testing.T) {
	o := mediaOptions{PauseBattery: true, PauseFull: true}
	if mediaPause(o, false, false, false, true, true) == "" || mediaPause(o, false, false, true, false, false) == "" || mediaPause(o, true, false, false, false, false) == "" || mediaPause(o, false, true, false, false, false) == "" {
		t.Fatal("pause conditions ignored")
	}
	if mediaPause(o, false, false, false, true, false) != "" || mediaPause(o, false, false, false, false, true) != "" {
		t.Fatal("pause was not released")
	}
	if mediaPause(mediaOptions{}, false, false, true, true, true) != "" {
		t.Fatal("optional triggers")
	}
	if (mediaOptions{Video: true, Path: "https://example.invalid/file.mp4"}).validate() == nil {
		t.Fatal("url accepted")
	}
	if (mediaOptions{Clock: true}).validate() != nil || !(mediaOptions{Calendar: true}).active() {
		t.Fatal("clock should not require a video")
	}
	for _, tc := range []struct{ year, month, offset, count int }{{2024, 2, 3, 29}, {2025, 2, 5, 28}, {2026, 3, 6, 31}, {2027, 2, 0, 28}} {
		grid := monthGrid(time.Date(tc.year, time.Month(tc.month), 2, 9, 0, 0, 0, time.Local))
		if grid[tc.offset] != 1 || grid[tc.offset+tc.count-1] != tc.count || grid[tc.offset+tc.count] != 0 {
			t.Fatal(grid)
		}
	}
}
func TestMediaPlaybackLoop(t *testing.T) {
	for _, name := range []string{"bars.mp4", "bars.webm"} {
		t.Run(name, func(t *testing.T) {
			path, err := filepath.Abs(filepath.Join("testdata", "media", name))
			if err != nil {
				t.Fatal(err)
			}
			f := startMediaFeed(path)
			defer f.cancel()
			var previous mediaFrame
			for i := 0; i < 9; i++ {
				select {
				case frame := <-f.ready:
					if previous.data != nil {
						f.recycle <- previous.data
					}
					if i == 6 && frame.stamp >= previous.stamp {
						t.Fatal("did not loop")
					}
					previous = frame
				case <-f.done:
					requireMediaCodec(t, name, f.err)
					t.Fatal("playback stopped early", f.err)
				case <-time.After(10 * time.Second):
					t.Fatal("stalled")
				}
			}
			f.cancel()
			select {
			case <-f.done:
				if f.err != nil {
					t.Fatal(f.err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("not stopped")
			}
		})
	}
}

func TestMediaOffscreenHost(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	saved := mediaState
	defer func() { mediaReset(); mediaState = saved }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	h, err := createWindow(0x80, "STATIC", "", wsPopup|0x02000000, -18100, -18000, 1000, 500, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	monitors := []monitor{{"left", rect{-18100, -18000, -17600, -17500}}, {"right", rect{-17600, -18000, -17100, -17500}}}
	path, err := filepath.Abs(filepath.Join("testdata", "media", "bars.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	mediaState.options = mediaOptions{Path: path, Video: true}
	if err = attachMediaSurfaces(h, monitors); err != nil {
		t.Fatal(err)
	}
	if len(mediaState.surfaces) != 2 || mediaState.surfaces[1].bounds.Left != 500 {
		t.Fatal(mediaState.surfaces)
	}
	f := mediaState.feed
	end := time.Now().Add(10 * time.Second)
	for mediaState.frame.stamp == 0 && time.Now().Before(end) {
		mediaReadFrame()
		time.Sleep(10 * time.Millisecond)
	}
	if len(mediaState.frame.data) == 0 || mediaState.frame.stamp == 0 {
		t.Fatal("no frame delivered")
	}
	mediaReset()
	select {
	case <-f.done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not stop")
	}
	mediaState.options = mediaOptions{Clock: true, Screen: "right"}
	if err = attachMediaSurfaces(h, monitors); err != nil {
		t.Fatal(err)
	}
	if len(mediaState.surfaces) != 1 || mediaState.surfaces[0].bounds.Left != 664 || mediaState.feed != nil {
		t.Fatal(mediaState.surfaces)
	}
	mediaReset()
}
func TestMediaWindowAndWidgetPaint(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	saved := mediaState
	oldForm := mediaForm
	defer func() { mediaState = saved; mediaForm = oldForm }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const class = "MediaConfigOffscreen"
	if err := register(class, mediaProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	h, err := createWindow(0x80, class, title, wsPopup|0x02000000, -18000, -18000, mediaW, mediaH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	mediaStart()
	setupMedia(h)
	user.NewProc("ShowWindow").Call(h, 4)
	if os.Getenv("PHOTO_ROTATOR_CAPTURE") == "1" {
		old := mainWindow
		mainWindow = h
		capturePlayer(t, "media.png", mediaW, mediaH)
		mainWindow = old
	}
	plan.Paused = true
	setTick(mediaForm.clock, true)
	setTick(mediaForm.calendar, true)
	send(h, wmCommand, mediaSave, 0)
	if mediaState.host != 0 || mediaState.feed != nil || !mediaState.options.Calendar {
		t.Fatal("paused mode attached to desktop")
	}
	var restored mediaOptions
	if err := readJSON("media.json", &restored); err != nil || !restored.Calendar || !restored.Clock {
		t.Fatal(restored, err)
	}
	send(h, wmCommand, mediaOff, 0)
	if mediaWindow != 0 || mediaState.options.active() {
		t.Fatal("off did not detach")
	}
	dc, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, dc)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, 440, 405)
	defer gdi.NewProc("DeleteObject").Call(bmp)
	old, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, old)
	frame := mediaFrame{w: 8, h: 8, data: make([]byte, 8*8*4)}
	for i := 0; i < len(frame.data); i += 4 {
		frame.data[i] = 0x81
		frame.data[i+1] = 0x37
		frame.data[i+2] = 0x41
	}
	paintMedia(mem, rect{0, 0, 440, 405}, mediaOptions{Video: true, Date: true, Clock: true, Calendar: true}, frame, time.Now())
	a, _, _ := gdi.NewProc("GetPixel").Call(mem, 20, 20)
	b, _, _ := gdi.NewProc("GetPixel").Call(mem, 140, 80)
	if a != 0x813741 || a == b {
		t.Fatalf("wrong offscreen output %x %x", a, b)
	}
	mediaStop()
}
