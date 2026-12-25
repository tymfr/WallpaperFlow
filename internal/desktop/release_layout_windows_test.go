//go:build releasecheck

package desktop

import (
	"fmt"
	"runtime"
	"syscall"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Place an invisible native host on each attached display. Its children have
// the real control styles. No window is foregrounded and no mode is changed.
func TestReleaseDisplayLayout(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	if err := windows.CoInitializeEx(0, 2); err != nil {
		t.Fatal(err)
	}
	defer windows.CoUninitialize()
	screens, err := detectMonitors()
	if err != nil || len(screens) == 0 {
		t.Fatal("no connected displays", err)
	}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	old := mainWindow
	defer func() { mainWindow = old }()
	initStyle()
	defer freeStyle()
	previous := map[uintptr]bool{}
	for index, screen := range screens {
		b := screen.bounds
		h, e := createWindow(0x08000080, "STATIC", "", wsPopup|0x02000000, b.Left+(b.Right-b.Left-panelW)/2, b.Top+(b.Bottom-b.Top-panelH)/2, panelW, panelH, 0, 0)
		if e != nil {
			t.Fatal(e)
		}
		handle, _, _ := user.NewProc("MonitorFromWindow").Call(h, 0)
		dpi, scale := releaseMonitorScale(t, h)
		user.NewProc("DestroyWindow").Call(h)
		if handle == 0 || previous[handle] {
			t.Fatal("display placement was ambiguous", index)
		}
		previous[handle] = true
		t.Logf("physical screen %d: %dx%d, Windows scale %d%%, DPI visible to app %d", index+1, b.Right-b.Left, b.Bottom-b.Top, scale, dpi)
		for lang := 0; lang < 3; lang++ {
			appearance.Language = lang
			displays.screens = screens
			h, e = createWindow(0x08000080, "STATIC", "", wsPopup|0x02000000, b.Left+(b.Right-b.Left-panelW)/2, b.Top+(b.Bottom-b.Top-panelH)/2, panelW, panelH, 0, 0)
			if e != nil {
				t.Fatal(e)
			}
			mainWindow = h
			func() {
				defer user.NewProc("DestroyWindow").Call(h)
				buildControls()
				if visible, _, _ := user.NewProc("IsWindowVisible").Call(h); visible != 0 {
					t.Fatal("test host visible")
				}
				releaseCheckLayout(t, h)
				for _, link := range deskLinks {
					checkDeskButton(t, h, link.id, 108)
				}
				for _, id := range []uintptr{idMini, idHide, idPrev, idStart, idNext, idPeek, idHomeRate, idHomeExif, idPickStar, idSafe, idDisplaySettings, idRotationHub, idSpaces, idVisionHub, idCullHub, idFlowAdd, idFlowTheme, idFlowLibrary, idFlowExclude, idFlowLock, idFlowDelete, idFlowFocus, idFlowTile, idFlowTile + 1, idFlowTile + 2, idFlowTile + 3, idFlowTile + 4} {
					checkDeskButton(t, h, id, 0)
				}
				showDeskPage(true)
				for _, id := range []uintptr{idBrowse, idRemove, idPreview, idInstall, idWelcome, idSave} {
					checkDeskButton(t, h, id, 0)
				}
				for _, id := range []uintptr{idAuto, idDifferent, idIndependent} {
					checkDeskButton(t, h, id, 100)
				}
				showDeskPage(false)
				for _, count := range []int{1, 2, 3, 4, 7, 3, 1} {
					displays.screens = make([]monitor, count)
					for i := range displays.screens {
						w, h := int32(1920), int32(1080)
						if i == 1 {
							w, h = h, w
						}
						x := int32(i-1) * 1920
						displays.screens[i] = monitor{fmt.Sprint(i), rect{x, -60, x + w, h - 60}}
					}
					layoutMonitors()
					if desk.offset < 0 || desk.offset >= count || desk.selected < desk.offset || desk.selected >= min(desk.offset+3, count) {
						t.Fatal("stale selection on monitor change")
					}
					if layoutButtonShown(controlID(idFlowPair)) != (min(3, count-desk.offset) > 1) {
						t.Fatal("invalid side by side switch")
					}
					start := desk.offset
					for page := 0; page < (count+2)/3; page++ {
						for _, id := range []uintptr{idMoreScreen, idPrevScreen} {
							if layoutButtonShown(controlID(id)) != (count > 3) {
								t.Fatal("incorrect paging controls", count)
							}
						}
						r := windowBounds(h)
						edge := r.Left + 184
						// Page arrows, monitor tabs and actions must have disjoint hit regions.
						var header []rect
						for _, id := range []uintptr{idDeskScreen, idDeskScreen + 1, idDeskScreen + 2, idFlowPair, idPrevScreen, idMoreScreen, idHomeRate, idHomeExif, idPickStar, idFlowFocus, idAskLibrary, idFlowAdd, idFlowTheme, idHomeFullscreen, idMini, idHide} {
							c := controlID(id)
							if !layoutButtonShown(c) {
								continue
							}
							b := windowBounds(c)
							for _, a := range header {
								if b.Left < a.Right && b.Right > a.Left && b.Top < a.Bottom && b.Bottom > a.Top {
									t.Fatalf("overlap on %d screens for header %d", count, id)
								}
							}
							header = append(header, b)
						}
						for slot, button := range desk.cards {
							if layoutButtonShown(button) != (desk.offset+slot < count) {
								t.Fatal("wrong card visibility", count, slot)
							}
							if desk.offset+slot >= count {
								continue
							}
							b := windowBounds(button)
							if b.Left < edge || b.Right > r.Right || b.Right <= b.Left {
								t.Fatal("cards overlap or exceed the panel", count, b)
							}
							edge = b.Right
							if editText(button) != fmt.Sprintf(tr("显示器 %d"), desk.offset+slot+1) {
								t.Fatal("wrong screen label", editText(button))
							}
							if handled, e := deskCommand(idDeskScreen + uintptr(slot)); !handled || e != nil || desk.selected != desk.offset+slot {
								t.Fatal("card cannot be selected", slot, e)
							}
						}
						if count > 3 {
							deskCommand(idMoreScreen)
						}
					}
					if desk.offset != start {
						t.Fatal("page did not wrap", count)
					}
					if count > 3 {
						deskCommand(idPrevScreen)
					}
				}
			}()
			mainWindow = 0
			t.Logf("screen %d language %d: dashboard, settings, 1/2/3/4/7 simulated displays and removal passed", index+1, lang)
		}
	}
}

func layoutButtonShown(h uintptr) bool {
	style, _, _ := user.NewProc("GetWindowLongW").Call(h, ^uintptr(15))
	return h != 0 && style&wsVisible != 0
}

func checkDeskButton(t *testing.T, h, id uintptr, limit int32) {
	t.Helper()
	child := controlID(id)
	bounds, parent := windowBounds(child), windowBounds(h)
	if !layoutButtonShown(child) || bounds.Left < parent.Left || bounds.Right > parent.Right || bounds.Top < parent.Top || bounds.Bottom > parent.Bottom {
		t.Fatalf("button %d outside page", id)
	}
	if limit == 0 {
		limit = bounds.Right - bounds.Left
	}
	text := editText(child)
	if text == "" {
		t.Fatal("empty button", id)
	}
	// Owner-drawn transport controls expose a localized accessible name
	// while displaying a 24px glyph within a keyboard focus ring.
	if flowIconOnly(id) {
		if min(bounds.Right-bounds.Left, bounds.Bottom-bounds.Top) < 36 {
			t.Errorf("icon %d too small", id)
		}
		return
	}
	dc, _, _ := user.NewProc("GetDC").Call(child)
	defer user.NewProc("ReleaseDC").Call(child, dc)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, font)
	defer gdi.NewProc("SelectObject").Call(dc, old)
	var size rect
	utf, err := syscall.UTF16FromString(text)
	if err != nil {
		t.Fatal(err)
	}
	ok, _, _ := user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(&utf[0])), uintptr(len(utf)-1), uintptr(unsafe.Pointer(&size)), 0xc20)
	if ok == 0 || size.Right > limit || size.Bottom > bounds.Bottom-bounds.Top {
		t.Errorf("button %q needs %dx%d in %dx%d", text, size.Right, size.Bottom, limit, bounds.Bottom-bounds.Top)
	}
}

// Measure the font at each target scale without changing Windows settings.
// This checks text fit in the dashboard, not OS-level DPI switching.
func TestReleaseScaledDashboardText(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	dc, _, _ := gdi.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		t.Fatal("missing text DC")
	}
	defer gdi.NewProc("DeleteDC").Call(dc)
	for _, pct := range []int32{100, 125, 150, 175, 200} {
		scale := func(v int32) int32 { return (v*pct + 50) / 100 }
		for _, size := range []int32{14, 16} {
			h := -scale(size)
			face, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(h), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("Microsoft YaHei UI"))))
			if face == 0 {
				t.Fatal("missing font", pct)
			}
			old, _, _ := gdi.NewProc("SelectObject").Call(dc, face)
			check := func(name string, width, height int32) {
				var bounds rect
				ok, _, _ := user.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(name))), 0xffffffff, uintptr(unsafe.Pointer(&bounds)), 0xc20)
				if ok == 0 || bounds.Right > scale(width) || bounds.Bottom > scale(height) {
					t.Errorf("%d%% %q requires %dx%d in %dx%d", pct, name, bounds.Right, bounds.Bottom, scale(width), scale(height))
				}
			}
			for lang := range 3 {
				appearance.Language = lang
				if size == 16 {
					for _, l := range deskLinks {
						check(tr(l.name), 108, 38)
					}
				} else {
					for _, name := range []string{"显示器设置", "动态桌面", "外观与语言", "偏好设置", "快捷键", "安全壁纸", "恢复壁纸"} {
						check(tr(name), 113, 38)
					}
					for _, name := range []string{"双屏同览", "多屏同览"} {
						check(tr(name), 105, 38)
					}
					for _, name := range []string{"正在轮换", "已暂停", "安全模式", "已锁定"} {
						check(tr(name), 77, 33)
					}
					check(fmt.Sprintf(tr("显示器 %d"), 7), 65, 38)
					check("＋ "+tr("添加照片"), 112, 38)
					check(tr("查看图库")+"  ›", 122, 32)
				}
			}
			gdi.NewProc("SelectObject").Call(dc, old)
			gdi.NewProc("DeleteObject").Call(face)
		}
		t.Logf("GDI font and bounds at %d%% for three languages", pct)
	}
}
