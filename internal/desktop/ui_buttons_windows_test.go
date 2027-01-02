package desktop

import (
	"runtime"
	"testing"
	"unsafe"
)

func TestNativeButtonRouting(t *testing.T) {
	for _, c := range []struct {
		class       string
		style, want uintptr
	}{
		{"BUTTON", 0x10000, uiPush}, {"BUTTON", 0x10001, uiPush}, {"BUTTON", 0x10003, uiCheck},
		{"BUTTON", 0x1000b, 0}, {"BUTTON", 0x1400b, 0}, {"COMBOBOX", 0x210003, uiDropdown},
		{"COMBOBOX", 0x210002, 0}, {"COMBOBOX", 0x210013, 0}, {"EDIT", 0x10003, 0},
	} {
		if nativeButtonKind(c.class, c.style) != c.want {
			t.Fatal(c)
		}
	}
}

func TestNativeButtonInteraction(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	parent, err := createWindow(0x08000080, "STATIC", "", wsPopup|0x02000000, -18000, -18000, 440, 210, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer user.NewProc("DestroyWindow").Call(parent)
	push := formControl(parent, "BUTTON", "智能搜索", 0x10000, 10, 12, 128, 35, 1)
	ck := formControl(parent, "BUTTON", "自动分析新片", 0x10003, 160, 12, 200, 35, 2)
	list := formCombo(parent, 12, 62, 228, []string{"随机不重复", "按顺序"}, 3)
	toggle := settingCheck(parent, 4, "自动启动", 12, 103, 226, 34)
	deskShow(parent, true)
	if ticked(ck) || ticked(toggle) {
		t.Fatal("initial state")
	}
	send(ck, 0xf5, 0, 0)
	send(toggle, 0xf5, 0, 0)
	if !ticked(ck) || !ticked(toggle) {
		t.Fatal("mouse activation lost")
	}
	send(ck, 0x100, 32, 0)
	send(ck, 0x101, 32, 0)
	if ticked(ck) {
		t.Fatal("space key did not toggle")
	}
	setTick(ck, true)
	if !systemContrastButtons() {
		info := [10]int32{40, 244, -38, 1 | 32<<16}
		var bits *uint32
		dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
		defer gdi.NewProc("DeleteDC").Call(dc)
		bmp, _, _ := gdi.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
		if bmp == 0 || bits == nil {
			t.Fatal("DIB")
		}
		defer gdi.NewProc("DeleteObject").Call(bmp)
		old, _, _ := gdi.NewProc("SelectObject").Call(dc, bmp)
		defer gdi.NewProc("SelectObject").Call(dc, old)
		for _, tc := range []struct {
			h    uintptr
			x, y int
			want uintptr
		}{{ck, 8, 12, teal}, {toggle, 190, 17, settingsBlue}, {push, 16, 12, white}, {list, 88, 11, white}} {
			pixels := unsafe.Slice(bits, 244*38)
			clear(pixels)
			send(tc.h, 0x318, dc, 4)
			gdi.NewProc("GdiFlush").Call()
			if got := uintptr(pixels[tc.y*244+tc.x]) & 0xffffff; got != themeColor(tc.want) {
				t.Errorf("native control %d pixel %06x want %06x", send(tc.h, 0x0e, 0, 0), got, themeColor(tc.want))
			}
		}
	}
	send(list, 0x100, 40, 0)
	if selected(list) != 1 || editText(list) != "按顺序" {
		t.Fatal("combo keyboard or text", selected(list), editText(list))
	}
	setSelection(list, 0)
	send(list, 0x14f, 1, 0)
	if send(list, 0x157, 0, 0) == 0 {
		t.Fatal("dropdown did not open")
	}
	send(list, 0x14f, 0, 0)
	if selected(list) != 0 || editText(push) != "智能搜索" {
		t.Fatal("lost selection or accessible name")
	}
	disabled := formControl(parent, "BUTTON", "不可用", 0x10000, 274, 60, 124, 35, 5)
	user.NewProc("EnableWindow").Call(disabled, 0)
	captureSettings(t, parent, "按钮状态")
	if !ticked(ck) || !ticked(toggle) || editText(list) != "随机不重复" {
		t.Fatal("painting mutated controls")
	}
}
