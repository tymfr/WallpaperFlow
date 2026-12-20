package desktop

import (
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Profiles apply to wallpaper selection only. Neither per-desktop overrides nor
// legacy manual scenes can turn off any of the global safety interlocks.
const (
	sceneDefault = iota
	sceneDaily
	sceneWork
	sceneNoon
	sceneNight
	sceneWeekend
	scenePause
	scenePrivacy
)

var sceneNames = []string{"沿用原有规则", "按时间自动切换", "专注工作", "午休自然", "晚间深色", "周末探索", "停止轮换与 AI", "商务安全"}

type scenePolicy struct {
	Mode                                     int
	Desktops                                 map[string]int
	Game, Meeting, Project, Sharing, Battery bool
	Baseline                                 int
}

func (p scenePolicy) valid() bool {
	if p.Mode < 0 || p.Mode >= len(sceneNames) || p.Baseline < 0 || p.Baseline > 64 || p.Project && p.Baseline == 0 || len(p.Desktops) > 512 {
		return false
	}
	for id, v := range p.Desktops {
		if _, err := hex.DecodeString(id); err != nil || len(id) != 32 || v < 0 || v >= len(sceneNames) {
			return false
		}
	}
	return true
}
func (p scenePolicy) mode(at time.Time, id string) int {
	mode := p.Mode
	if override, ok := p.Desktops[id]; ok {
		mode = override
	}
	if mode != sceneDaily {
		return mode
	}
	switch {
	case at.Hour() >= 19 || at.Hour() < 7:
		return sceneNight
	case at.Weekday() == time.Saturday || at.Weekday() == time.Sunday:
		return sceneWeekend
	case at.Hour() >= 12 && at.Hour() < 14:
		return sceneNoon
	case at.Hour() >= 9 && at.Hour() < 18:
		return sceneWork
	}
	return sceneDefault
}

type sceneResult struct {
	plan                   AutomationPlan
	mode                   int
	economy, game, suspend bool
	protect                string
}

func (p scenePolicy) apply(base AutomationPlan, f ruleInputs, sharing bool, id string) sceneResult {
	mode := p.mode(f.Now, id)
	out := sceneResult{mode: mode, economy: p.Battery && f.Battery}
	out.game = p.Game && f.Full && !appMatches(mediaApps+","+presentationApps+","+meetingApps, f.Foreground)
	if mode != sceneDefault && !base.Safe {
		base.Name = sceneNames[mode]
		switch mode {
		case sceneWork:
			base.Minutes, base.Fade = 45, false
		case sceneNoon:
			base.Minutes = 5
		case sceneNight:
			base.Minutes, base.Brightness = 20, 50
		case sceneWeekend:
			base.Minutes = 4
		case scenePause:
			base.Paused = true
		case scenePrivacy:
			base.Safe = true
		}
	}
	switch {
	case p.Project && (f.Projection || f.Screens > p.Baseline):
		out.protect = "外接投影"
	case p.Sharing && (sharing || f.Presenting):
		out.protect = "可能正在共享屏幕"
	case p.Meeting && appMatches(meetingApps, f.Foreground):
		out.protect = "视频会议"
	}
	if out.protect != "" {
		base.Name = out.protect
		base.Safe = true
	}
	if out.game && !base.Safe {
		base.Name = "全屏游戏"
	}
	base.Paused = base.Paused || base.Safe || out.game || out.economy
	out.suspend = base.Safe || out.game || out.economy || mode == scenePause
	out.plan = base
	return out
}

var sceneRuntime struct {
	sceneResult
	// A disappearing meeting toolbar is not evidence that sharing ended.
	held, notified string
	desktop        string
}
var sceneEco, sceneSuspended atomic.Bool

func sceneEconomyActive() bool { return sceneEco.Load() }
func sceneSuspendAI() bool     { return sceneSuspended.Load() }
func sceneResolve(r automationRules, f ruleInputs, sharing bool, id string) AutomationPlan {
	out := r.Smart.apply(r.resolve(f), f, sharing, id)
	if out.protect != "" {
		sceneRuntime.held = out.protect
	}
	if sceneRuntime.held != "" {
		out.plan.Name = sceneRuntime.held
		out.plan.Safe, out.plan.Paused, out.suspend = true, true, true
	}
	applySpace(&out, f, id)
	out.plan = withDaylight(out.plan, f.Now)
	changed := sceneRuntime.mode != out.mode || sceneRuntime.desktop != id
	if mainWindow != 0 {
		scenePublish(out.plan.Safe || prefs.Safety || vaultLocked())
	}
	sceneRuntime.sceneResult = out
	sceneRuntime.desktop = id
	sceneEco.Store(out.economy)
	sceneSuspended.Store(out.suspend)
	if changed && wall != nil && !out.plan.Safe && out.mode >= sceneWork && out.mode <= sceneWeekend {
		wall.clearPending()
		sceneOrder(wall.queue)
	}
	return out.plan
}
func sceneOrder(paths []string) []string {
	c := catalogLive.Load()
	mode := sceneRuntime.mode
	if c == nil || spaceMood == 0 && (mode < sceneWork || mode > sceneWeekend) || len(paths) < 2 {
		return paths
	}
	// Stable partition retains randomness, recommendations and all fallback
	// pictures when the library has too few tagged photographs.
	buckets := [3][]string{}
	c.mu.RLock()
	for _, p := range paths {
		rank := 2
		if r := c.rows[catKey(p)]; r != nil {
			rank = sceneRank(mode, r)
			if spaceMood != 0 {
				rank = spaceRank(spaceMood, r)
			}
		}
		buckets[rank] = append(buckets[rank], p)
	}
	c.mu.RUnlock()
	n := 0
	for _, b := range buckets {
		n += copy(paths[n:], b)
	}
	return paths
}
func sceneHas(r *catalogRow, keys ...string) bool {
	for _, k := range keys {
		if r.Category == k || slices.Contains(r.Tags, k) || slices.Contains(r.AutoTags, k) {
			return true
		}
	}
	return false
}
func sceneRank(mode int, r *catalogRow) int {
	switch mode {
	case sceneWork:
		if sceneHas(r, "极简", "简约", "办公", "低干扰", "留白") || r.AI != nil && r.AI.Clean >= 80 {
			return 0
		}
		if r.Brightness >= .2 && r.Brightness <= .6 {
			return 1
		}
	case sceneNoon:
		if sceneHas(r, "自然", "风光", "森林", "海洋", "山川", "山水", "风景", "花卉", "湖泊", "植物", "草原") {
			return 0
		}
		if sceneHas(r, "绿色", "蓝色", "绿意", "清新") {
			return 1
		}
	case sceneNight:
		if r.Brightness <= .33 || sceneHas(r, "夜景", "深色", "夜间桌面") {
			return 0
		}
		if r.Brightness <= .5 {
			return 1
		}
	case sceneWeekend:
		if r.Plays == 0 {
			return 0
		}
		if r.Plays < 3 {
			return 1
		}
	}
	return 2
}

// Use only a narrow set of on-screen status captions. Never capture pixels or
// persist window titles. This is a hint, not an OS-wide share detector.
func shareCaption(s string) bool {
	s = strings.ToLower(s)
	for _, t := range []string{"正在共享屏幕", "正在共享您的屏幕", "正在共享桌面", "正在分享螢幕", "正在共用畫面", "停止共享", "stop sharing", "you are sharing", "sharing your screen", "you're presenting", "you are presenting", "is sharing your screen"} {
		if strings.Contains(s, t) {
			return true
		}
	}
	return false
}

var sceneWindowProbe = syscall.NewCallback(func(h, _ uintptr) uintptr {
	if visible, _, _ := user.NewProc("IsWindowVisible").Call(h); visible == 0 {
		return 1
	}
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 || pid == uint32(os.Getpid()) {
		return 1
	}
	var title [384]uint16
	if n, _, _ := user.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title))); n > 0 && shareCaption(windows.UTF16ToString(title[:n])) {
		return 0
	}
	return 1
})

func sceneSharing() bool {
	ok, _, _ := user.NewProc("EnumWindows").Call(sceneWindowProbe, 0)
	return ok == 0
}
func sceneIdleTime() time.Duration {
	info := [2]uint32{8, 0}
	ok, _, _ := user.NewProc("GetLastInputInfo").Call(uintptr(unsafe.Pointer(&info[0])))
	if ok == 0 {
		return 0
	}
	now, _, _ := kernel.NewProc("GetTickCount").Call()
	return time.Duration(uint32(now)-info[1]) * time.Millisecond
}
func sceneStatus() string {
	switch {
	case privateMode() && safetyError != nil:
		return tr("安全壁纸切换失败，请停止共享并检查设置。")
	case sceneRuntime.held != "":
		return fmt.Sprintf(tr("保护中 · %s。请确认会议和共享已结束后再解除。"), tr(sceneRuntime.held))
	case privateMode():
		return tr("保护中 · 安全壁纸")
	case sceneEconomyActive():
		return tr("电池节能 · 轮换和 AI 已暂停")
	case sceneRuntime.game:
		return tr("全屏游戏 · 轮换和 AI 已暂停")
	case plan.Name != "":
		return tr(plan.Name) + "   ·   " + desktopLabel()
	}
	return tr("当前未保护") + "   ·   " + desktopLabel()
}
func scenesTick() {
	scenePublish(privateMode() || vaultLocked())
	if sceneRuntime.held != "" && privateMode() && mainWindow != 0 && sceneRuntime.notified != sceneRuntime.held {
		sceneRuntime.notified = sceneRuntime.held
		trayNotice(tr("拾景 · 会议保护"), sceneStatus())
	}
	sceneRefresh()
	artIdleTick()
}
func scenesStop() {
	scenePublish(false)
	closeArtGallery()
	artIdle = artIdleState{}
	artSessionLocked = false
	if h := sceneDialogWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
	sceneEco.Store(false)
	sceneSuspended.Store(false)
	sceneRuntime.sceneResult = sceneResult{}
	sceneRuntime.desktop, sceneRuntime.notified, sceneRuntime.held = "", "", ""
}

// The screen saver is a separate process. A session-local event advertises a
// temporary meeting hold without persisting meeting state or window titles.
var sceneSignal windows.Handle

const sceneSignalName = "Local\\WallpaperFlow.Exhibition.Paused"

func scenePublish(protect bool) {
	if protect && sceneSignal == 0 {
		h, e := windows.CreateEvent(nil, 1, 1, wide(sceneSignalName))
		if h != 0 && (e == nil || e == windows.ERROR_ALREADY_EXISTS) {
			sceneSignal = h
		}
	} else if !protect && sceneSignal != 0 {
		windows.CloseHandle(sceneSignal)
		sceneSignal = 0
	}
}
func saverProtected() bool {
	if privateMode() || !vaultGalleryAllowed() {
		return true
	}
	h, e := windows.OpenEvent(windows.SYNCHRONIZE, false, wide(sceneSignalName))
	if e != nil {
		return e != windows.ERROR_FILE_NOT_FOUND
	}
	windows.CloseHandle(h)
	return true
}

var artSaverBounds []rect
var artSaverMonitor = syscall.NewCallback(func(_, _ uintptr, b *rect, _ uintptr) uintptr {
	artSaverBounds = append(artSaverBounds, *b)
	return 1
})

func artSaverBoxes() []rect {
	artSaverBounds = nil
	user.NewProc("EnumDisplayMonitors").Call(0, 0, artSaverMonitor, 0)
	return artSaverBounds
}
