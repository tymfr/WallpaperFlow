package desktop

import (
	"fmt"
	"image"
	"runtime"
	"testing"
	"unsafe"
)

func TestPeopleRefreshBursts(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !peopleRegistered {
		if err := register(peopleClass, peopleProc, whiteBrush); err != nil {
			t.Fatal(err)
		}
		peopleRegistered = true
	}
	h, err := createWindow(0x08000080, peopleClass, "", wsPopup|0x02000000, -18000, -18000, 2560, 1369, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer peopleStop()
	setupPeople(h)
	u := peopleView
	people.mode = 2
	u.reset()
	rows := make([]personMember, 14983)
	for i := range rows {
		r := c.rows[c.paths[i%6]]
		rows[i] = personMember{Path: r.Path, Digest: r.Digest, Name: fmt.Sprintf("人物%05d", i)}
	}
	u.show(rows)
	for _, q := range []string{"人", "人物", "人物1", "人物14", "人物1498"} {
		setText(u.search, q)
		if !u.searchPending || len(u.albums) != len(rows) {
			t.Fatal("re-filtered while typing", q)
		}
	}
	send(h, wmTimer, peopleSearchTimer, 0)
	if len(u.albums) != 3 || u.searchPending {
		t.Fatal("latest search not applied", len(u.albums))
	}
	setText(u.search, "人物01234")
	if !u.quickKey(message{Window: u.search, WParam: 13}, false) || u.focus != "人物01234" {
		t.Fatal("Enter used stale results", u.focus)
	}
	send(h, wmTimer, peopleSearchTimer, 0)
	if u.focus != "人物01234" {
		t.Fatal("stale search timer changed selection")
	}
	send(h, wmCommand, pmAll, 0)
	wheel := func(delta int) { send(h, 0x20a, uintptr(uint16(delta))<<16, 0) }
	for range 12 {
		wheel(-30)
	}
	if u.pick != 0 {
		t.Fatal("intermediate pages rendered")
	}
	send(h, wmTimer, peopleWheelTimer, 0)
	if u.pick != 3*u.grid.size() {
		t.Fatal("wrong wheel destination", u.pick)
	}
	wheel(120)
	setText(u.search, "人物0")
	send(h, wmTimer, peopleSearchTimer, 0)
	send(h, wmTimer, peopleWheelTimer, 0)
	if u.pick != 0 || len(u.albums) != 10000 {
		t.Fatal("stale wheel event", u.pick, len(u.albums))
	}

	// Exercise a real Win32 update region, with a deterministic decoder.
	decoder := u.thumbs
	defer func() { u.thumbs = decoder }()
	u.thumbs = &galleryThumbs{cache: map[string]*image.RGBA{"done": image.NewRGBA(image.Rect(0, 0, 2, 2))}, dirty: true, loading: "pending"}
	u.waiting = map[string][]int{"done": {3}, "pending": {4}}
	user.NewProc("ShowWindow").Call(h, 4)
	user.NewProc("ValidateRect").Call(h, 0)
	send(h, wmTimer, 1, 0)
	var r rect
	user.NewProc("GetUpdateRect").Call(h, uintptr(unsafe.Pointer(&r)), 0)
	if r != u.grid.tile(3) || len(u.waiting) != 1 {
		t.Fatalf("invalidated %+v, want only %+v", r, u.grid.tile(3))
	}
	user.NewProc("UpdateWindow").Call(h)
	send(h, wmTimer, 1, 0)
	if dirty, _, _ := user.NewProc("GetUpdateRect").Call(h, 0, 0); dirty != 0 {
		t.Fatal("repeated painting with no new thumbnail")
	}
}

func TestPeopleBufferedRegion(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := user.NewProc("GetDC").Call(0)
	defer user.NewProc("ReleaseDC").Call(0, screen)
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(screen)
	defer gdi.NewProc("DeleteDC").Call(dc)
	bitmap, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(screen, 160, 120)
	defer gdi.NewProc("DeleteObject").Call(bitmap)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, bitmap)
	defer gdi.NewProc("SelectObject").Call(dc, old)
	pixel := func(x, y uintptr) uintptr {
		v, _, _ := gdi.NewProc("GetPixel").Call(dc, x, y)
		return v
	}
	box(dc, rect{0, 0, 160, 120}, ink, ink, 0)
	r := rect{35, 50, 115, 100}
	bufferedRect(dc, r, func(mem uintptr) {
		var clip rect
		gdi.NewProc("GetClipBox").Call(mem, uintptr(unsafe.Pointer(&clip)))
		if mem == dc || clip != r {
			t.Fatal("wrong buffer", clip)
		}
		box(mem, r, bg, bg, 0)
		if pixel(60, 80) != rgb(ink) {
			t.Fatal("background reached the screen before the finished frame")
		}
		box(mem, r, teal, teal, 0)
	})
	if pixel(60, 80) != rgb(teal) || pixel(10, 10) != rgb(ink) {
		t.Fatal("partial frame copied to wrong position")
	}
}
