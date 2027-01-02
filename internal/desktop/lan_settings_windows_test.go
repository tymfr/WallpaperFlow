package desktop

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"photo-rotator/internal/lanshare"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"
)

func captureSettings(t *testing.T, h uintptr, name string) {
	t.Helper()
	out := os.Getenv("WF_SETTINGS_CAPTURE")
	if out == "" {
		return
	}
	old := mainWindow
	mainWindow = h
	defer func() { mainWindow = old }()
	var b rect
	user.NewProc("GetClientRect").Call(h, uintptr(unsafe.Pointer(&b)))
	capturePlayer(t, filepath.Join(out, name+".png"), int(b.Right), int(b.Bottom))
}
func TestLANResponsiveMetrics(t *testing.T) {
	for w := int32(lanMinW); w < 2000; w += 120 {
		for h := int32(lanMinH); h < 1600; h += 3 {
			for _, expanded := range []string{"", "local"} {
				u := lanWindow{lanLayout: lanLayout{width: w, height: h, expanded: expanded}}
				m := u.metrics()
				if m.x <= m.rail || m.x+m.w > w || m.navY(5)+42 >= h-72 || m.row < 50 || m.top()+int32(m.capacity)*m.row+m.editor+m.head+m.summary > h-33 || m.y+7*m.step+2*m.head > h-33 {
					t.Fatalf("geometry %d×%d %+v", w, h, m)
				}
			}
		}
	}
}
func TestLANSettingsFirstUse(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	autoFixture(t)
	prior := recentLAN
	recentLAN = nil
	defer func() { recentLAN = prior }()
	initStyle()
	defer freeStyle()
	defer closeLANShare()
	if err := openLANShare(); err != nil {
		t.Fatal(err)
	}
	u := &lanForm
	if u.page != lanHub20 || sharing != nil || ticked(u.auto) {
		t.Fatal("unexpected first-run state")
	}
	send(u.buttons[lanStart], 0xf5, 0, 0)
	if u.page != lanConnection || sharing != nil {
		t.Fatal("empty code should open setup without starting a session")
	}
	send(u.buttons[lanNew], 0xf5, 0, 0)
	code := editText(u.codeField())
	if !u.revealed || len(code) != 26 {
		t.Fatal("missing generated code")
	}
	send(u.buttons[lanManage], 0xf5, 0, 0)
	if ld == nil || u.revealed || editText(u.plain) != "" || editText(u.code) != code {
		t.Fatal("failed to protect draft code")
	}
	send(ld.h, wmCommand, ldNone, 0)
	if len(ld.choices) != 0 || ld.apply() == nil {
		t.Fatal("empty folder selection accepted")
	}
	send(ld.h, wmCommand, 2, 0)
	if u.page != lanHub20 || len(u.selection.Dirs) != 1 || sharing != nil {
		t.Fatal("cancel changed selection")
	}
	send(u.buttons[lanAdd], 0xf5, 0, 0)
	if u.page != lanConnection || u.revealed || editText(u.code) != code {
		t.Fatal("draft lost after cancel")
	}
	send(u.h, wmClose, 0, 0)
	if _, err := os.Stat(dataPath(lanSettings)); !os.IsNotExist(err) {
		t.Fatal("unconfirmed code persisted", err)
	}
}

func TestLANSettingsNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cfg := autoFixture(t)
	old, prior, prev := sharing, recentLAN, autoStart
	recentLAN = nil
	autoStart = true
	defer func() { sharing, recentLAN, autoStart = old, prior, prev }()
	initStyle()
	defer freeStyle()
	j := lanHistory()
	if e := j.saveName("", "书房台式机"); e != nil {
		t.Fatal(e)
	}
	current.Directories = append(current.Directories, t.TempDir(), t.TempDir())
	cfg.Dirs = current.Directories[:2]
	if e := atomicJSON(dataPath(lanSettings), cfg); e != nil {
		t.Fatal(e)
	}
	lanAuto.cfg = cfg
	d := lanNewDisk(cfg.Dirs)
	if e := d.initCloud20(cfg.Code); e != nil {
		t.Fatal(e)
	}
	c := d.cloud
	c.files = map[string]string{"1": "a", "2": "b"}
	for i, name := range []string{"客厅电脑", "旅行笔记本"} {
		id := lanshare.NewCode()
		addr := fmt.Sprintf("192.0.2.%d", i+2)
		c.cfg.Seen[id] = cloudSeen20{Kind: []string{"desktop", "laptop"}[i], Name: name, Address: addr, Count: 20351, At: time.Now()}
		for n := range 4 {
			j.add(lanRecord{Transfer: lanshare.Transfer{Device: id, Address: addr, Name: name, Digest: strings.Repeat("a", 64), Received: n%2 == 0, Confirmed: n%2 == 1, Size: 2700000}, Path: filepath.Join(cfg.Dirs[0], []string{"林间晨雾.jpg", "城市夜色.jpg", "日落时分.jpg", "古镇雨巷.jpg"}[n])})
		}
	}
	sharing = &lanJob{disk: d, session: &lanshare.Session{}, network: lanshare.Binding{Prefix: netip.MustParsePrefix("192.0.2.1/24")}}
	defer func() { sharing = nil; closeLANShare() }()
	if err := openLANShare(); err != nil {
		t.Fatal(err)
	}
	u := &lanForm
	setRawChoices(u.network, []string{"192.0.2.1/24 · 以太网"})
	if len(u.devices) != 3 || u.totals != [3]int{4, 4, 0} {
		t.Fatal("device totals", u.devices, u.totals)
	}
	resize := func(w, h int32) {
		b := rect{Right: w, Bottom: h}
		user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&b)), settingsFrame, 0)
		settingMove(u.h, -16000, -16000, b.Right-b.Left, b.Bottom-b.Top)
		if u.width != w || u.height != h {
			t.Fatalf("size %d×%d wanted %d×%d", u.width, u.height, w, h)
		}
	}
	resize(1232, 800)
	style, _, _ := user.NewProc("GetWindowLongW").Call(u.h, ^uintptr(15))
	if style&0x50000 != 0x50000 {
		t.Fatal("missing resize or maximize style")
	}
	captureSettings(t, u.h, "01-共享概览")
	send(u.buttons[lanRows+1], 0xf5, 0, 0)
	captureSettings(t, u.h, "02-展开设备")
	if u.expanded == "" {
		t.Fatal("did not expand")
	}
	send(u.buttons[lanAdd], 0xf5, 0, 0)
	send(u.show, 0xf5, 0, 0)
	if !u.revealed {
		t.Fatal("code not shown")
	}
	send(u.buttons[lanManage], 0xf5, 0, 0)
	if u.revealed || editText(u.plain) != "" || ld == nil {
		t.Fatal("code not cleared")
	}
	folder := ld
	send(folder.list, 0x185, 1, 2)
	folder.pickRoots()
	send(u.buttons[lanRecords], 0xf5, 0, 0)
	if ld == nil || ld == folder {
		t.Fatal("records")
	}
	records := ld
	send(u.buttons[lanManage], 0xf5, 0, 0)
	if ld != folder || len(ld.choices) != 3 {
		t.Fatal("draft lost")
	}
	send(u.buttons[chProfile], 0xf5, 0, 0)
	if pForm20 == nil {
		t.Fatal("missing personal panel")
	}
	send(u.buttons[chReview], 0xf5, 0, 0)
	if hub20 == nil {
		t.Fatal("missing review")
	}
	for _, child := range []uintptr{folder.h, records.h, pForm20.h, hub20.h} {
		if parent, _, _ := user.NewProc("GetParent").Call(child); parent != u.h {
			t.Fatal("nested popup")
		}
	}
	for _, sz := range []point{{lanMinW, lanMinH}, {1510, 892}, {1232, 800}} {
		resize(sz.X, sz.Y)
		for _, tab := range lanSections {
			send(u.buttons[tab.id], 0xf5, 0, 0)
			if u.page != tab.id {
				t.Fatal("navigation", tab.title)
			}
			if sz.X == 1232 && os.Getenv("WF_SETTINGS_CAPTURE") != "" {
				switch tab.id {
				case chReview:
					captureSettings(t, u.h, "14-待确认")
				case lanRecords:
					setText(records.details, "")
					captureSettings(t, u.h, "04-收发记录")
				case chProfile:
					captureSettings(t, u.h, "05-同步内容")
				case lanConnection:
					captureSettings(t, u.h, "06-连接与启动")
				case lanManage:
					folder.lastLines = []string{"D:\\图片\\桌面壁纸", "E:\\摄影\\摄影精选", "D:\\图片\\人像习作"}
					folder.roots = folder.lastLines
					setRawChoices(folder.combo, []string{"桌面壁纸"})
					setText(folder.details, "可用 216 GB   ·   D:\\图片\\桌面壁纸\\局域网同享")
					captureSettings(t, u.h, "03-共享目录")
					folder.roots = current.Directories
				}
			}
		}
	}
	u.navigate(lanHub20)
	resize(lanMinW, lanMinH)
	for i := 0; i < 5; i++ {
		u.devices = append(u.devices, lanDeviceRow{key: fmt.Sprint(i)})
	}
	u.editDevice("local")
	visible := u.metrics().capacity
	u.deviceCommand(lanNext)
	if u.offset != visible || u.expanded != "" {
		t.Fatalf("pagination skipped a device: %d after %d", u.offset, visible)
	}
	u.deviceCommand(lanPrev)
	if u.offset != 0 {
		t.Fatal("failed to return to first page")
	}
	send(u.h, wmClose, 0, 0)
	if u.h != 0 || ld != nil || pForm20 != nil || hub20 != nil || sharing == nil {
		t.Fatal("close did not preserve background sharing")
	}
}
