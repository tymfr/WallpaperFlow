package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"unsafe"
)

func TestPeopleToolbarResize(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !peopleRegistered {
		if e := register(peopleClass, peopleProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		peopleRegistered = true
	}
	h, e := createWindow(0x08000080, peopleClass, "", wsPopup|0x02000000, -18000, -18000, 962, 608, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer peopleStop()
	setupPeople(h)
	u := peopleView
	people.mode = 2
	u.reset()
	u.caption(pmReview, "待确认 146789")
	user.NewProc("ShowWindow").Call(h, 4)
	redraw := user.NewProc("RedrawWindow")
	redraw.Call(h, 0, 0, 0x181)
	for _, width := range []uintptr{2560, 900, 1130, 962, 2560} {
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, width, 1369, 0x16)
		// Validate the entire shape, not just the bounding box of a region
		// with holes left by copying a sibling's old pixels during a move.
		for _, id := range []uintptr{pmAlbumFull, pmManage95, pmScan, pmReview} {
			b := u.buttons[id]
			var client, dirty rect
			user.NewProc("GetClientRect").Call(b, uintptr(unsafe.Pointer(&client)))
			rgn, _, _ := gdi.NewProc("CreateRectRgn").Call(0, 0, 0, 0)
			kind, _, _ := user.NewProc("GetUpdateRgn").Call(b, rgn, 0)
			gdi.NewProc("GetRgnBox").Call(rgn, uintptr(unsafe.Pointer(&dirty)))
			gdi.NewProc("DeleteObject").Call(rgn)
			if kind != 2 || dirty != client {
				t.Errorf("width %d: button %d damage %v (kind %d), want complete %v", width, id, dirty, kind, client)
			}
			dc, _, _ := user.NewProc("GetDC").Call(b)
			old, _, _ := gdi.NewProc("SelectObject").Call(dc, font)
			var text rect
			user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(editText(b)))), 0xffffffff, uintptr(unsafe.Pointer(&text)), 0x420)
			gdi.NewProc("SelectObject").Call(dc, old)
			user.NewProc("ReleaseDC").Call(b, dc)
			if text.Right+8 > client.Right {
				t.Errorf("width %d: %q needs %d px, available %d", width, editText(b), text.Right+8, client.Right)
			}
		}
		redraw.Call(h, 0, 0, 0x180)
		if dir := os.Getenv("WF_PEOPLE_TOOLBAR_CAPTURE"); dir != "" {
			func() {
				old := mainWindow
				mainWindow = h
				defer func() { mainWindow = old }()
				capturePlayer(t, filepath.Join(dir, fmt.Sprintf("toolbar-%d.png", width)), int(width), 132)
			}()
		}
	}
}

func TestPeopleGrid(t *testing.T) {
	for _, tc := range []struct {
		w, h int32
		want int
	}{
		{962, 608, 8}, {1920, 1080, 40}, {2560, 1440, 70}, {3840, 2160, 96}, {1080, 1920, 32}, {900, 530, 3},
	} {
		g := peopleGrid(tc.w, tc.h)
		if n := g.size(); n != tc.want {
			t.Fatalf("%+v got %d", tc, n)
		}
		for i := 0; i < g.size(); i++ {
			r := g.tile(i)
			if r.Left < 22 || r.Top < 133 || r.Right > tc.w-22 || r.Bottom > tc.h-134 || r.Bottom-r.Top < 154 || r.Right-r.Left < 220 {
				t.Fatalf("%+v: tile %d %+v", tc, i, r)
			}
			for j := 0; j < i; j++ {
				p := g.tile(j)
				if p.Right > r.Left && p.Bottom > r.Top && r.Right > p.Left && r.Bottom > p.Top {
					t.Fatal("overlap")
				}
			}
		}
		for i := 0; i < 201; i++ {
			a, b := g.page(i, 201)
			if a > i || i >= b || b > 201 || b-a > g.size() || a%g.size() != 0 {
				t.Fatal(i, a, b)
			}
		}
	}
}

func TestPeopleManageFullscreen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !peopleRegistered {
		if e := register(peopleClass, peopleProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		peopleRegistered = true
	}
	h, e := createWindow(0x08000080, peopleClass, "", peopleStyle, 60, 60, 980, 653, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer peopleStop()
	setupPeople(h)
	u := peopleView
	people.mode = 2
	u.reset()
	var rows []personMember
	for i := 0; i < 103; i++ {
		r := c.rows[c.paths[i%6]]
		rows = append(rows, personMember{Path: r.Path, Digest: r.Digest, Key: fmt.Sprint(i), Name: "Example"})
	}
	u.show(rows)
	setSelection(u.choice, 2)
	u.filter(2)
	u.selectItem(55)
	setText(u.edit, "draft")
	send(u.edit, 0xb9, 1, 0)
	resize := func(w, hgt uintptr) { user.NewProc("SetWindowPos").Call(h, 0, 0, 0, w, hgt, 0x16) }
	resize(1920, 1080)
	if u.pick != 55 || editText(u.edit) != "draft" || u.grid.cols < 1 || u.grid.rows < 1 {
		t.Fatal("resize", u.pick, u.grid)
	}
	u.show(rows)
	if u.pick != 55 || editText(u.edit) != "draft" || u.focus != "Example" {
		t.Fatal("background update")
	}
	// Even with keyboard focus on a child control, F11 should manage the album.
	area := u.screen()
	if !peopleKeyMessage(message{Window: u.edit, ID: 0x100, WParam: vkFullscreen}) || u.restore == nil {
		t.Fatal("enter")
	}
	if b := windowBounds(h); b != area {
		t.Fatal("screen", b, area)
	}
	send(h, 0x100, vkFullscreen, 1<<30)
	if u.restore == nil || u.pick != 55 || editText(u.edit) != "draft" {
		t.Fatal("repeat or lost edit")
	}
	send(h, 0x100, 27, 0)
	if u.restore != nil || peopleView != u || u.pick != 55 || editText(u.edit) != "draft" {
		t.Fatal("exit")
	}
	resize(980, 653)
	if u.grid.size() != 8 {
		t.Fatal(u.grid)
	}
	u.action(pmNext)
	if u.pick != 56 {
		t.Fatal("next", u.pick)
	}
	u.action(pmPrev)
	if u.pick != 48 {
		t.Fatal("previous", u.pick)
	}
	// Windows may clamp a framed window to the runner's desktop. Hit the
	// final visible tile on both a small desktop and a larger display.
	for _, size := range [][2]uintptr{{1024, 768}, {1920, 1080}} {
		resize(size[0], size[1])
		start, end := u.grid.page(u.pick, len(u.indexes))
		if end-start < 2 {
			t.Fatal("missing tiles", u.grid)
		}
		b := u.grid.tile(end - start - 1)
		send(h, 0x201, 0, uintptr(b.Left+5)|uintptr(b.Top+5)<<16)
		if u.pick != end-1 {
			t.Fatal("hit test", u.pick, start, end, u.grid)
		}
	}
	u.selectItem(102)
	u.action(pmNext)
	if u.pick != 102 {
		t.Fatal("last page")
	}
	if err := u.action(pmAlbumFull); err != nil || u.restore == nil {
		t.Fatal("button", err)
	}
	peoplePrivate()
	if peopleView != nil {
		t.Fatal("private mode left fullscreen open")
	}
}
