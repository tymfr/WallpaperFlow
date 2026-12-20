package desktop

import (
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestDesktopLanguagesAndPrivacy(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old := curateUI.backgroundState
	defer func() { curateUI.backgroundState = old }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	readMenu := func(menu uintptr, index uintptr) string {
		var b [160]uint16
		user.NewProc("GetMenuStringW").Call(menu, index, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0x400)
		return syscall.UTF16ToString(b[:])
	}
	wall = &playlist{shown: photoSet{"a.png", "b.png"}, locks: map[int]string{0: "a.png"}}
	plan.Minutes = 17
	current.Mirror = false
	for i, lang := range []string{"zh-Hans", "zh-Hant", "en"} {
		t.Run(lang, func(t *testing.T) {
			runtime.LockOSThread()
			defer runtime.UnlockOSThread()
			appearance.Language = i
			host, err := createWindow(0x08000080, "STATIC", "", wsPopup, -18000, -18000, 360, 220, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			defer user.NewProc("DestroyWindow").Call(host)
			combo := formCombo(host, 0, 0, 320, nil, 0)
			prefs.Safety = false
			curateUI.backgroundState = ""
			tip := trayTooltip()
			if got := syscall.UTF16ToString(tip[:]); !strings.Contains(got, []string{"17 分钟", "17 分鐘", "17 min"}[i]) {
				t.Fatal(got)
			}
			menu, _, _ := user.NewProc("CreatePopupMenu").Call()
			if menu == 0 {
				t.Fatal("popup menu")
			}
			defer user.NewProc("DestroyMenu").Call(menu)
			screenMenus(menu)
			if label := readMenu(menu, 0); !strings.Contains(label, []string{"已锁定", "已鎖定", "Locked"}[i]) {
				t.Fatalf("screen caption %q", label)
			}
			sub, _, _ := user.NewProc("GetSubMenu").Call(menu, 0)
			if got := readMenu(sub, 0); got != tr("只换此屏") {
				t.Fatalf("action %q", got)
			}
			// A scene called "图片甄选" must retain its actual name in every language.
			ruleCombo(combo, 0, []string{"图片甄选", "桌面"})
			if got := editText(combo); got != "图片甄选" {
				t.Fatal("name translated", got)
			}
			const folder = "C:\\相册\\云雾与山林"
			setRawChoices(combo, []string{folder})
			if got := editText(combo); got != folder {
				t.Fatal("path translated", got)
			}
			if fixedMessage("error "+folder) != "error "+folder {
				t.Fatal("path altered")
			}
			choice, err := makeFileChoice("import", folder)
			if err != nil || choice.title != tr("导入设置") || !strings.HasSuffix(choice.filter, "\x00*.json\x00\x00") {
				t.Fatal(choice, err)
			}
			curateUI.backgroundState = strings.Repeat("🌄", 50)
			tip = trayTooltip()
			if tip[len(tip)-1] != 0 || strings.ContainsRune(syscall.UTF16ToString(tip[:]), '\uFFFD') {
				t.Fatal("invalid tray UTF-16")
			}
			prefs.Safety = true
			tip = trayTooltip()
			if got := syscall.UTF16ToString(tip[:]); got != tr("拾景 · 已暂停") {
				t.Fatal("private tray exposed activity", got)
			}
		})
	}
}
