package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestHomeMenuRouting(t *testing.T) {
	deskSession(t)
	seen := map[uintptr]bool{}
	if len(navigation) != 4 {
		t.Fatal("primary navigation")
	}
	for _, g := range []int{0, 1, 3, 6} {
		sections := navigation[g]
		if len(sections) == 0 || sections[0].title != "" {
			t.Fatal(g)
		}
		for _, section := range sections {
			for _, item := range section.items {
				if item.id == 0 || seen[item.id] || item.label == "" {
					t.Fatal(g, item)
				}
				seen[item.id] = true
			}
		}
	}
	for _, group := range toolGroups {
		for _, item := range group.items {
			if seen[item.id] {
				t.Fatal("duplicate studio tool", item)
			}
			seen[item.id] = true
			results := quickActions([]string{item.label})
			if !slices.ContainsFunc(results, func(q quickItem) bool { return q.action == item.id }) {
				t.Fatal(item)
			}
		}
	}
	if len(seen) != 94 || !seen[idBrief20] || !seen[idFileSync] || !seen[idRetouch] || !seen[idLANShare] {
		t.Fatal("missing actions", len(seen))
	}
	if !slices.ContainsFunc(settingsButtons, func(item navItem) bool { return item.id == idLANShare }) {
		t.Fatal("LAN sharing missing in settings")
	}
	for _, word := range []string{"局域网同享", "局域网共享", "自动共享"} {
		if rows := quickActions([]string{word}); len(rows) != 1 || rows[0].action != idLANShare {
			t.Fatal(word, rows)
		}
	}
	for _, word := range []string{"轮换设置", "导入配置", "恢复备份", "便携模式", "摄影级选片", "专业选片", "本屏搭配与主体避让"} {
		if rows := quickActions([]string{word}); len(rows) != 1 {
			t.Fatal(word, rows)
		}
	}
	for hour, expect := range map[int]string{0: "晚上好", 5: "早上好", 11: "早上好", 12: "下午好", 17: "下午好", 18: "晚上好"} {
		if homeGreeting(time.Date(2026, 1, 1, hour, 0, 0, 0, time.UTC)) != expect {
			t.Fatal(hour)
		}
	}
}

func TestHomeResizeNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, oldBoard, oldHero, oldBounds, oldFlow := mainWindow, board, hero, setupBounds, flow
	defer func() { mainWindow, board, hero, setupBounds, flow = old, oldBoard, oldHero, oldBounds, oldFlow }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const cls = "WallpaperFlowAdaptiveTest"
	if e := register(cls, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		if msg == wmDestroy {
			return 0
		}
		return panelProc(h, msg, w, l)
	}, 0); e != nil && e != syscall.Errno(1410) {
		t.Fatal(e)
	}
	h, e := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, panelW, panelH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	mainWindow = h
	initStyle()
	defer freeStyle()
	defer user.NewProc("DestroyWindow").Call(h)
	displays.screens = make([]monitor, 5)
	for i := range displays.screens {
		displays.screens[i] = monitor{fmt.Sprint(i), rect{0, 0, 1920, 1080}}
	}
	buildControls()
	check := func(ids ...uintptr) {
		var boxes []rect
		for i, id := range ids {
			h := controlID(id)
			r := flowControlRect(h)
			if h == 0 || r.Left < 0 || r.Top < 0 || r.Right > board.Right || r.Bottom > board.Bottom || r.Bottom <= r.Top || r.Right <= r.Left {
				t.Fatalf("button %d %v outside %v", id, r, board)
			}
			for j, b := range boxes {
				if b.Left < r.Right && r.Left < b.Right && b.Top < r.Bottom && r.Top < b.Bottom {
					t.Fatalf("overlap %d %d %v %v", ids[j], ids[i], b, r)
				}
			}
			boxes = append(boxes, r)
		}
	}
	for _, sz := range []point{{1260, 824}, {1920, 1200}, {2560, 1440}, {3840, 2160}, {1080, 1920}, {960, 650}} {
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, uintptr(sz.X), uintptr(sz.Y), 2|4|swpNoActivate)
		if board.Right != sz.X || board.Bottom != sz.Y {
			t.Fatal("resize", sz, board)
		}
		for _, compact := range []bool{true, false} {
			appearance.CompactRail = compact
			showDeskPage(false)
			check(idHomeMode, idBrief20, idBriefCloud20, idAskLibrary, idHomeFullscreen, idFlowAdd, idAppearance, idMini, idHide, idFlowTheme, idRotationSource, idSourceAction, idDeskScreen, idDeskScreen+1, idDeskScreen+2, idFlowPair, idPrevScreen, idMoreScreen, idHomeRate, idHomeExif, idPickStar, idFlowFocus, idFlowExclude, idFlowLock, idFlowDelete, idPrev, idStart, idNext, idPeek, idJournalCover, idFlowLibrary, idFlowTile, idFlowTile+4, idSafe, idRotationHub)
			showDeskPage(true)
			ids := []uintptr{idFolders, idBrowse, idRemove, idAuto, idWelcome, idSave, idMini, idHide, idDifferent, idIndependent, idPreview, idInstall}
			for i := range settingsButtons {
				ids = append(ids, settingsButton+uintptr(i))
			}
			check(ids...)
			if flowControlRect(folderList).Left <= railWidth() {
				t.Fatal("settings under rail")
			}
		}
	}
	shown := func(id uintptr) bool {
		v, _, _ := user.NewProc("GetWindowLongW").Call(controlID(id), ^uintptr(15))
		return v&wsVisible != 0
	}
	for _, layout := range []homeLayout{{Simple: true}, {HideRail: true, HideShortcuts: true}, {HideQueue: true}, {HideShortcuts: true}, {}} {
		appearance.Home = layout
		showDeskPage(false)
		if !shown(idHomeMode) || !shown(idRotationSource) || shown(idOverview) == hideHomeRail() || shown(idFlowTile) != showHomeQueue() || shown(idSafe) != showHomeShortcuts() {
			t.Fatal("layout visibility", layout)
		}
		if layout.Simple && (hero.Left != 17 || hero.Bottom != board.Bottom-16) {
			t.Fatal("lost photo area", hero)
		}
		if showHomeQueue() && flowControlRect(controlID(idFlowTile)).Bottom > board.Bottom {
			t.Fatal("queue clipped")
		}
		showDeskPage(true)
		if !shown(idOverview) || !shown(idFolders) {
			t.Fatal("settings cannot return home")
		}
	}
	showDeskPage(false)
	if target := os.Getenv("WF_HOME_PREVIEW"); target != "" {
		if e = renderInit(appBase); e != nil {
			t.Fatal(e)
		}
		defer renderStop()
		root := filepath.Join(t.TempDir(), "山川与湖泊")
		if e = os.Mkdir(root, 0700); e != nil {
			t.Fatal(e)
		}
		pairTarget := os.Getenv("WF_EXPOSURE_PREVIEW")
		var paths photoSet
		for i, name := range []string{"星河入梦", "日照金山", "林深见雾", "暮色来信", "月下潮汐", "琥珀沙丘"} {
			b, e := welcomeArt.ReadFile(fmt.Sprintf("welcome/%d.jpg", i+1))
			if e != nil {
				t.Fatal(e)
			}
			if pairTarget != "" {
				switch i {
				case 0:
					b = exposureFixture(t, b, 400, 28, 500, 85)
				case 1:
					b = exposureFixture(t, b, 100, 80, 125, 35)
				}
			}
			file := filepath.Join(root, name+".jpg")
			if e = os.WriteFile(file, b, 0600); e != nil {
				t.Fatal(e)
			}
			paths = append(paths, file)
		}
		displays.screens = displays.screens[:1]
		current.Directories = []string{root}
		wall = &playlist{dirs: current.Directories, shown: paths[:1], queue: paths[1:]}
		if e = catalogStart(appBase, current.Directories); e != nil {
			t.Fatal(e)
		}
		defer catalogStop()
		catTestWait(t, 12, func(items []CatalogItem) bool { return len(items) == 6 })
		catalogReady = true
		syncCatalog()
		previous, after := rotationStart, nextChange
		defer func() { rotationStart, nextChange = previous, after }()
		rotationStart, nextChange = time.Now().Add(-90*time.Second), time.Now().Add(210*time.Second)
		appearance.choosePreset(2)
		updateTheme()
		defer func() { appearance.choosePreset(1); updateTheme() }()
		showDeskPage(false)
		syncControls()
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, 1120, 756, 2|4|swpNoActivate|swpShow)
		deadline := time.Now().Add(time.Second * 7)
		for {
			user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
			pollHomeImages()
			if len(desk.previews[0].pixels) > 0 && flow.shots[0].done && !slices.ContainsFunc(flow.queue[:], func(p deskPreview) bool { return len(p.pixels) == 0 }) {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("missing previews")
			}
			time.Sleep(time.Millisecond * 20)
		}
		user.NewProc("RedrawWindow").Call(h, 0, 0, 0x181)
		capturePlayer(t, target, int(board.Right), int(board.Bottom))
		if pairTarget != "" {
			displays.screens = append(displays.screens, monitor{"right", rect{1920, 0, 4480, 1440}})
			wall = &playlist{dirs: current.Directories, shown: paths[:2], queue: paths[2:]}
			current.Mirror = false
			flow.pair = true
			showDeskPage(false)
			for _, size := range []struct {
				w, h uintptr
				name string
			}{{1920, 1000, pairTarget}, {960, 650, os.Getenv("WF_NARROW_EXPOSURE_PREVIEW")}} {
				if size.name == "" {
					continue
				}
				user.NewProc("SetWindowPos").Call(h, 0, 0, 0, size.w, size.h, 2|4|swpNoActivate|swpShow)
				deadline = time.Now().Add(12 * time.Second)
				for {
					user.NewProc("RedrawWindow").Call(h, 0, 0, 0x181)
					pollHomeImages()
					if flow.shots[0].done && flow.shots[1].done && !desk.previews[0].waiting && !desk.previews[1].waiting {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("missing per-screen exposure")
					}
					time.Sleep(20 * time.Millisecond)
				}
				if flow.shots[0].text != "ISO 400  ·  f/2.8  ·  1/500 s  ·  85 mm" || flow.shots[1].text != "ISO 100  ·  f/8  ·  1/125 s  ·  35 mm" {
					t.Fatal("wrong display parameters", flow.shots)
				}
				user.NewProc("RedrawWindow").Call(h, 0, 0, 0x181)
				capturePlayer(t, size.name, int(board.Right), int(board.Bottom))
			}
		}
		if dest := os.Getenv("WF_SIMPLE_PREVIEW"); dest != "" {
			appearance.Home = homeLayout{Simple: true}
			showDeskPage(false)
			deadline = time.Now().Add(8 * time.Second)
			for {
				user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
				if len(desk.previews[0].pixels) > 0 {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("minimal preview timeout")
				}
				time.Sleep(20 * time.Millisecond)
			}
			capturePlayer(t, dest, int(board.Right), int(board.Bottom))
		}
	}
}
