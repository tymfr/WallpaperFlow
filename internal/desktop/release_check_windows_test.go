//go:build releasecheck

package desktop

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type releaseSample struct {
	At                         time.Time
	WorkingSet, PeakWorkingSet uint64
	CPU100ns                   uint64
	Handles, GDI, USER         uint32
}

func releaseSampleNow(t *testing.T) releaseSample {
	t.Helper()
	process := windows.CurrentProcess()
	var counters struct {
		Size, PageFaultCount uint32
		Peak, Working        uintptr
		Others               [6]uintptr
	}
	counters.Size = uint32(unsafe.Sizeof(counters))
	ok, _, err := windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo").Call(uintptr(process), uintptr(unsafe.Pointer(&counters)), uintptr(counters.Size))
	if ok == 0 {
		t.Fatal(err)
	}
	var created, exit, k, u windows.Filetime
	if err = windows.GetProcessTimes(process, &created, &exit, &k, &u); err != nil {
		t.Fatal(err)
	}
	ticks := func(x windows.Filetime) uint64 { return uint64(x.HighDateTime)<<32 | uint64(x.LowDateTime) }
	s := releaseSample{At: time.Now(), WorkingSet: uint64(counters.Working), PeakWorkingSet: uint64(counters.Peak), CPU100ns: ticks(k) + ticks(u)}
	if ok, _, err := kernel.NewProc("GetProcessHandleCount").Call(uintptr(process), uintptr(unsafe.Pointer(&s.Handles))); ok == 0 {
		t.Fatal(err)
	}
	gdiCount, _, _ := user.NewProc("GetGuiResources").Call(uintptr(process), 0)
	userCount, _, _ := user.NewProc("GetGuiResources").Call(uintptr(process), 1)
	s.GDI = uint32(gdiCount)
	s.USER = uint32(userCount)
	return s
}

func releaseReport(t *testing.T, m map[string]any) {
	t.Helper()
	m["version"] = productVersion
	m["timestamp"] = time.Now().UTC()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	t.Log("WFREPORT", string(b))
}

// Exercise the full index schema and query path in SQLite's in-memory DB.
// This does not synthesize a misleading disk-throughput or image decode rate.
func TestReleaseCatalogScale(t *testing.T) {
	releaseCatalogRows(t, 100000)
}

func TestReleaseCatalogMillion(t *testing.T) { releaseCatalogRows(t, 1000000) }
func TestReleaseCatalog500k(t *testing.T) {
	releaseCatalogRows(t, 500000)
}

func releaseCatalogRows(t *testing.T, n int) {
	t.Helper()
	db, err := openCatDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	started := time.Now()
	if err = db.query("BEGIN", nil); err != nil {
		t.Fatal(err)
	}
	c := localCatalog{rows: make(map[string]*catalogRow, n), paths: make([]string, 0, n)}
	for i := range n {
		photo := fmt.Sprintf("C:\\Fixture\\%03d\\photo-%06d.jpg", i/1000, i)
		id := i
		if i%100 == 99 {
			id--
		}
		digest := sha256.Sum256([]byte(strconv.Itoa(id)))
		row := catalogRow{
			CatalogItem: CatalogItem{Path: photo, Width: 1920 + 1920*(i%2), Height: 1080 + 1080*(i%2), Quality: 75 + i%24, Size: int64(250000 + i)},
			Digest:      fmt.Sprintf("%x", digest), DHash: uint64(id) * 0x9e3779b97f4a7c15,
		}
		copy(row.Vector[:], digest[:])
		if i%10000 == 0 {
			row.Tags = []string{"test"}
		}
		if err = db.save(&row); err != nil {
			t.Fatal(err)
		}
		c.paths = append(c.paths, catKey(photo))
	}
	if err = db.query("COMMIT", nil); err != nil {
		t.Fatal(err)
	}
	written := time.Now()
	if err = db.read(c.rows); err != nil || len(c.rows) != n {
		t.Fatal(len(c.rows), err)
	}
	db.close()
	read := time.Now()
	c.rebuild(true)
	indexed := time.Now()
	ranked := catRank(c.paths, c.rows, true, time.Now().Unix())
	if len(ranked) != n-n/100 {
		t.Fatal("ranked", len(ranked))
	}
	sorted := time.Now()
	items := make([]CatalogItem, 0, n)
	for _, key := range c.paths {
		items = append(items, c.rows[key].CatalogItem)
	}
	assembled := time.Now()
	filtered := filterItems(items, 2, 1, "width>=3840")
	if len(filtered) != n/2 {
		t.Fatal("filter", len(filtered))
	}
	for _, item := range filtered {
		if item.item.Width < 3840 {
			t.Fatal("unexpected match", item.item.Path)
		}
	}
	filterDone := time.Now()
	var search quickIndex
	terms := []string{fmt.Sprintf("photo-%06d.jpg", n-1)}
	if found := search.find(context.Background(), &c, terms); len(found) != 1 {
		t.Fatal("search index build", len(found))
	}
	ready := time.Now()
	if found := search.find(context.Background(), &c, terms); len(found) != 1 {
		t.Fatal("warm search", len(found))
	}
	releaseReport(t, map[string]any{
		"warmSearchMs": time.Since(ready).Milliseconds(), "searchBuildMs": ready.Sub(filterDone).Milliseconds(), "searchCached": search.current.Load() != nil, "filterOnlyMs": filterDone.Sub(assembled).Milliseconds(),
		"kind": "sqlite-memory-synthetic", "records": n, "ranked": len(ranked), "matched": len(filtered),
		"insertMs": written.Sub(started).Milliseconds(), "readMs": read.Sub(written).Milliseconds(), "indexMs": indexed.Sub(read).Milliseconds(),
		"rankMs": sorted.Sub(indexed).Milliseconds(), "filterMs": filterDone.Sub(sorted).Milliseconds(), "sample": releaseSampleNow(t),
	})
	runtime.KeepAlive(&c)
	runtime.KeepAlive(items)
	runtime.KeepAlive(filtered)
}

func releaseMonitorScale(t *testing.T, h uintptr) (uint32, int) {
	t.Helper()
	var scale int32
	monitor, _, _ := user.NewProc("MonitorFromWindow").Call(h, 2)
	rc, _, _ := windows.NewLazySystemDLL("shcore.dll").NewProc("GetScaleFactorForMonitor").Call(monitor, uintptr(unsafe.Pointer(&scale)))
	if rc != 0 || scale <= 0 {
		t.Fatalf("monitor scale unavailable (%x)", rc)
	}
	proc := user.NewProc("GetDpiForWindow")
	if proc.Find() != nil {
		return 0, int(scale)
	}
	dpi, _, _ := proc.Call(h)
	return uint32(dpi), int(scale)
}

func releaseCheckLayout(t *testing.T, h uintptr) {
	t.Helper()
	r := windowBounds(h)
	ids := []uintptr{idStart, idNext, idPrev, idPeek, idSafe, idHide, idMini}
	for _, link := range deskLinks {
		ids = append(ids, link.id)
	}
	for _, id := range ids {
		c, _, _ := user.NewProc("GetDlgItem").Call(h, id)
		child := windowBounds(c)
		if c == 0 || child.Left < r.Left || child.Right > r.Right || child.Top < r.Top || child.Bottom > r.Bottom || child.Right <= child.Left || child.Bottom <= child.Top {
			t.Fatalf("button %d outside panel %+v %+v", id, child, r)
		}
	}
}

// Render the real dashboard into a private bitmap, never showing a
// window or taking a screenshot of the user's desktop.
func releaseDashboardBytes(t *testing.T) uint64 {
	t.Helper()
	dc, _, _ := user.NewProc("GetDC").Call(mainWindow)
	defer user.NewProc("ReleaseDC").Call(mainWindow, dc)
	mem, _, _ := gdi.NewProc("CreateCompatibleDC").Call(dc)
	defer gdi.NewProc("DeleteDC").Call(mem)
	bmp, _, _ := gdi.NewProc("CreateCompatibleBitmap").Call(dc, panelW, panelH)
	defer gdi.NewProc("DeleteObject").Call(bmp)
	if dc == 0 || mem == 0 || bmp == 0 {
		t.Fatal("offscreen bitmap allocation failed")
	}
	prior, _, _ := gdi.NewProc("SelectObject").Call(mem, bmp)
	defer gdi.NewProc("SelectObject").Call(mem, prior)
	desk.settings = false
	deadline := time.Now().Add(8 * time.Second)
	var peak uint64
	for {
		paintDashboard(mem)
		peak = max(peak, releaseSampleNow(t).WorkingSet)
		if len(desk.previews[0].pixels) > 0 && len(flowDecoders) == 0 {
			return peak
		}
		if time.Now().After(deadline) {
			t.Fatal("synthetic preview unavailable")
		}
		time.Sleep(30 * time.Millisecond)
	}
}

// Isolated Win32 harness. No Run key, tray, hotkeys, process singleton,
// live display mutation, installed user state, or production image paths.
func TestReleaseResidence(t *testing.T) {
	duration, err := time.ParseDuration(os.Getenv("WF_RELEASE_DURATION"))
	if err != nil || duration < time.Second {
		t.Fatal("run release-check.ps1 with a duration")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	current.Directories = []string{t.TempDir()}
	count := 12
	if raw := os.Getenv("WF_RELEASE_PICTURES"); raw != "" {
		count, err = strconv.Atoi(raw)
		if err != nil || count < 2 || count > 10000 {
			t.Fatal("invalid fixture count")
		}
	}
	for i := range count {
		if count == 12 {
			curationFixture(t, current.Directories[0], fmt.Sprintf("%02d.png", i), byte(i))
			continue
		}
		im := image.NewRGBA(image.Rect(0, 0, 320, 180))
		for y := range 180 {
			for x := range 320 {
				im.SetRGBA(x, y, color.RGBA{byte(x + i/256), byte(y), byte(i), 255})
			}
		}
		f, e := os.Create(filepath.Join(current.Directories[0], fmt.Sprintf("sample-%05d.png", i)))
		if e != nil {
			t.Fatal(e)
		}
		e = png.Encode(f, im)
		if closeErr := f.Close(); e == nil {
			e = closeErr
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	current.Minutes = 5
	folders = current.Directories
	if err = current.save(); err != nil {
		t.Fatal(err)
	}
	writes := 0
	applyGroup = func(_ []monitor, paths []string) error {
		for _, p := range paths {
			if !pathUnder(p, folders) {
				return fmt.Errorf("out-of-scope apply %s", p)
			}
		}
		writes++
		return nil
	}
	applySafetyGroup = applyGroup
	applyWallpaper = func(string) error { return fmt.Errorf("unexpected legacy output path") }
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const cls = "WallpaperFlowIsolatedResidence"
	if err = register(cls, func(h uintptr, msg uint32, w, l uintptr) uintptr {
		// Avoid dispatching real input and environment-change notifications.
		switch msg {
		case wmPaint, 0x2b, 0x14, 0x133, 0x134:
			return panelProc(h, msg, w, l)
		case wmTimer:
			if w == serviceTimer {
				serviceTick()
			}
			return 0
		}
		result, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return result
	}, 0); err != nil {
		t.Fatal(err)
	}
	startup := func() time.Duration {
		start := time.Now()
		if err := prepareProfile(appBase); err != nil {
			t.Fatal(err)
		}
		mainWindow, err = createWindow(0x80, cls, title, wsPopup|0x02000000, -18000, -18000, panelW, panelH, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		loadAppearance()
		initStyle()
		buildControls()
		startServices("settings")
		if !catalogReady || renderer == nil {
			t.Fatal(loadWarning)
		}
		if err = command(idStart); err != nil {
			t.Fatal(err)
		}
		releaseCheckLayout(t, mainWindow)
		if editText(startBtn) == "" || !rotating() {
			t.Fatal("panel did not become interactive")
		}
		return time.Since(start)
	}
	cleanup := func() {
		shutdownServices()
		if mainWindow != 0 {
			user.NewProc("DestroyWindow").Call(mainWindow)
			mainWindow = 0
		}
		freeStyle()
	}
	defer cleanup()
	cold := startup()
	ready := func() {
		t.Helper()
		deadline := time.Now().Add(2 * time.Minute)
		for {
			indexed, total, _ := catalogTaskStatus()
			if indexed == count && total == count {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("catalog failed to become ready", catalogProgress())
			}
			time.Sleep(50 * time.Millisecond)
		}
		thumbs := make(map[string]bool, count)
		for _, row := range catalogItems() {
			if row.Broken || row.Thumb == "" || thumbs[row.Thumb] {
				t.Fatal("invalid or duplicate fixture")
			}
			thumbs[row.Thumb] = true
		}
		if len(thumbs) != count {
			t.Fatal("incomplete gallery", len(thumbs))
		}
	}
	ready()
	coldPeak := releaseSampleNow(t)
	cleanup()
	warm := startup()
	ready()
	dpi, scale := releaseMonitorScale(t, mainWindow)
	major, minor, build := windows.RtlGetNtVersionNumbers()
	osName := "Windows 10"
	if build >= 22000 {
		osName = "Windows 11"
	}
	if major != 10 {
		osName = "other"
	}
	releaseReport(t, map[string]any{
		"kind": "isolated-panel", "system": osName, "build": fmt.Sprintf("%d.%d.%d", major, minor, build), "monitorScale": scale, "windowDPI": dpi,
		"coldMs": cold.Milliseconds(), "warmMs": warm.Milliseconds(), "firstPeakBytes": coldPeak.PeakWorkingSet, "panelWidth": panelW, "panelHeight": panelH, "items": count,
	})
	if expect := os.Getenv("WF_REQUIRE_WINDOWS"); expect != "" && !strings.HasSuffix(osName, " "+expect) {
		t.Fatal("wrong OS for requested validation")
	}
	if expect := os.Getenv("WF_REQUIRE_SCALE"); expect != "" && strconv.Itoa(scale) != expect {
		t.Fatal("wrong monitor scale for requested validation")
	}
	if writes < 1 {
		t.Fatal("no simulated wallpaper applied")
	}
	syncCatalog()
	serviceTick()
	panelPeak := releaseDashboardBytes(t)
	flowEvent(0x18, 0, 0)
	if len(desk.previews[0].pixels) != 0 || len(flow.queue[0].pixels) != 0 || len(glass.frame) > 0 {
		t.Fatal("preview retained after hiding")
	}
	waitUntil := time.Now().Add(10 * time.Second)
	for panelReclaiming.Load() {
		if time.Now().After(waitUntil) {
			t.Fatal("tray reclamation stalled")
		}
		time.Sleep(10 * time.Millisecond)
	}
	start := releaseSampleNow(t)
	last := start
	beat := start.At
	lastRotation := start.At
	rotations := 0
	maxWorking := start.WorkingSet
	var samples int
	peakHandles := start.Handles
	for time.Since(start.At) < duration {
		var msg message
		ok, _, _ := user.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&msg)), mainWindow, wmTimer, wmTimer, 1)
		if ok != 0 {
			if msg.WParam == serviceTimer {
				beat = time.Now()
			}
			if msg.WParam == 1 {
				before := writes
				if err = advanceDueDisplays(time.Now()); err != nil || writes <= before {
					t.Fatal("rotation stalled", err)
				}
				lastRotation = time.Now()
				rotations++
			}
			user.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
		}
		if time.Since(beat) > 10*time.Second {
			t.Fatal("service timer stalled or host suspended")
		}
		if time.Since(lastRotation) > 5*time.Minute+10*time.Second || !rotating() || !catalogReady || privateMode() {
			t.Fatal("invalid playback state or rotation timer overdue")
		}
		if time.Since(last.At) >= time.Second {
			last = releaseSampleNow(t)
			maxWorking = max(maxWorking, last.WorkingSet)
			peakHandles = max(peakHandles, last.Handles)
			samples++
			if samples%60 == 0 {
				releaseReport(t, map[string]any{"kind": "heartbeat", "sample": last, "writes": writes, "items": len(catalogItems()), "tasks": len(jobs.List), "worker": jobs.worker != nil, "rotations": rotations})
			}
		}
		time.Sleep(45 * time.Millisecond)
	}
	end := releaseSampleNow(t)
	maxWorking = max(maxWorking, end.WorkingSet)
	elapsed := end.At.Sub(start.At)
	releaseReport(t, map[string]any{
		"kind": "residence", "dashboardSampleBytes": panelPeak, "seconds": elapsed.Seconds(), "writes": writes, "items": len(catalogItems()), "first": start, "last": end,
		"cpuPercent": cpuPercent(elapsed, end.CPU100ns-start.CPU100ns, runtime.NumCPU()), "peakSampleBytes": maxWorking, "peakSampleHandles": peakHandles,
		"processors": runtime.NumCPU(), "samples": samples, "rotations": rotations, "tasks": len(jobs.List),
	})
	if duration >= 5*time.Minute+10*time.Second && rotations < 1 {
		t.Fatal("no rotation in interval")
	}
	if duration >= 168*time.Hour && elapsed < 168*time.Hour {
		t.Fatal("incomplete soak run")
	}

}
