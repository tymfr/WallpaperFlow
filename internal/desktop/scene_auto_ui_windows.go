package desktop

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const (
	sceneFormClass = "WallpaperFlowSceneManager"
	sceneW         = 824
	sceneH         = 548
	sMode          = 9600 + iota
	sDesktop
	sGame
	sBattery
	sMeeting
	sShare
	sProject
	sBase
	sDetails
	sProtect
	sArt
	sSave
	aTheme
	aSeconds
	aIdle
	aZoom
	aFade
	aInfo
	aFilm
	aFit
	aMirror
	aSaver
	aMusic
	aClear
	aSave
	aPlay
	aInstall
	aRebuild
	aClock
	aDate
)

type sceneForm struct {
	h                   uintptr
	art                 bool
	controls            map[uintptr]uintptr
	desktop             virtualDesktop
	status, note, music string
	program             artProgram
	task                <-chan artProgram
	cancel              context.CancelFunc
	previews            [3]deskPreview
}

var sceneRegistered bool
var sceneUI, artUI *sceneForm

func sceneDialogWindow() uintptr {
	if sceneUI != nil {
		return sceneUI.h
	}
	return 0
}
func artGalleryWindow() uintptr {
	if artUI != nil {
		return artUI.h
	}
	if artStage != nil && len(artStage.screens) > 0 {
		return artStage.screens[0].hwnd
	}
	return 0
}
func closeArtGallery() {
	artIdle.stop()
	artStop()
	if artUI != nil {
		user.NewProc("DestroyWindow").Call(artUI.h)
	}
}
func openSmartScenes() error { return openSceneForm(false) }
func openArtGallery() error {
	if privateMode() {
		return errors.New(tr("请先退出安全模式。"))
	}
	if !vaultGalleryAllowed() {
		return vaultArtPrompt()
	}
	return openSceneForm(true)
}
func openSceneForm(art bool) error {
	if autoEngine.path == "" {
		return errors.New(tr("请先加载自动化配置"))
	}
	if !sceneRegistered {
		if e := register(sceneFormClass, sceneProc, whiteBrush); e != nil {
			return e
		}
		sceneRegistered = true
	}
	ui, title := sceneUI, "智能场景"
	if art {
		ui, title = artUI, "艺术画廊"
	}
	if ui == nil {
		h, e := centered(sceneFormClass, "拾景  ·  "+tr(title), sceneW, sceneH, 0x02ca0000)
		if e != nil {
			return e
		}
		ui = setupSceneForm(h, art)
	}
	displayForm(ui.h)
	return nil
}
func setupSceneForm(h uintptr, art bool) *sceneForm {
	u := &sceneForm{h: h, art: art, controls: map[uintptr]uintptr{}, desktop: displays.desktop}
	setWindowIcons(h)
	themeFrame(h)
	if art {
		artUI = u
		o := autoEngine.rules.Art.normalized()
		u.music = o.Music
		u.combo(aTheme, 40, 126, 335, artThemes, o.Theme)
		u.button(aRebuild, "重新策展", 638, 13, 153)
		u.edit(aSeconds, 221, 335, 149, o.Seconds)
		u.edit(aIdle, 221, 385, 149, o.Idle)
		u.check(aSaver, "屏保使用本次展览", 40, 429, 330, o.Saver)
		u.check(aZoom, "缓慢推进", 449, 123, 150, o.Zoom)
		u.check(aFade, "淡入淡出", 621, 123, 149, o.Dissolve)
		u.check(aInfo, "摄影信息", 449, 168, 150, o.Info)
		u.check(aFilm, "胶片质感", 621, 168, 149, o.Film)
		u.check(aFit, "保留全图", 449, 213, 150, o.Fit)
		u.check(aMirror, "各屏同图", 621, 213, 149, o.Mirror)
		u.check(aClock, "时钟 · T", 449, 248, 150, o.Clock)
		u.check(aDate, "日期 · D", 621, 248, 149, o.Date)
		u.button(aMusic, "选择音乐", 449, 329, 145)
		u.button(aClear, "关闭音乐", 616, 329, 146)
		u.button(aInstall, "设置屏保", 306, 490, 146)
		u.button(aSave, "保存设置", 468, 490, 146)
		u.button(aPlay, "全屏播放", 630, 490, 162)
		u.rebuild()
	} else {
		sceneUI = u
		p := autoEngine.rules.Smart
		u.combo(sMode, 40, 126, 327, sceneNames, p.Mode)
		override := 0
		if mode, ok := p.Desktops[u.desktop.id]; ok {
			override = mode + 1
		}
		u.combo(sDesktop, 40, 207, 327, append([]string{"跟随全局策略"}, sceneNames...), override)
		if u.desktop.id == "" {
			user.NewProc("EnableWindow").Call(u.controls[sDesktop], 0)
		}
		u.check(sGame, "游戏或全屏应用时暂停轮换与 AI", 40, 355, 340, p.Game)
		u.check(sBattery, "使用电池时进入极致节能", 40, 401, 340, p.Battery)
		u.check(sMeeting, "视频会议应用在前台时启用保护", 448, 119, 340, p.Meeting)
		u.check(sShare, "尝试识别屏幕共享与演示", 448, 165, 340, p.Sharing)
		u.check(sProject, "投影或增加屏幕时启用商务安全", 448, 211, 340, p.Project)
		baseline := p.Baseline
		if baseline == 0 {
			baseline = max(1, len(displays.screens))
		}
		u.edit(sBase, 640, 257, 118, baseline)
		u.button(sProtect, "立即保护", 630, 391, 139)
		u.button(sDetails, "高级规则", 463, 13, 154)
		u.button(sArt, "艺术画廊", 633, 13, 158)
		u.button(sSave, "保存并应用", 624, 490, 168)
		sceneRefresh()
	}
	return u
}
func (u *sceneForm) combo(id uintptr, x, y, w int32, names []string, value int) {
	c := formCombo(u.h, x, y, w, names, id)
	u.controls[id] = c
	setSelection(c, value)
}
func (u *sceneForm) button(id uintptr, s string, x, y, w int32) {
	u.controls[id] = formControl(u.h, "BUTTON", tr(s), 0x1000b, x, y, w, 38, id)
}
func (u *sceneForm) check(id uintptr, s string, x, y, w int32, value bool) {
	h := formControl(u.h, "BUTTON", tr(s), 0x10003, x, y, w, 30, id)
	u.controls[id] = h
	setTick(h, value)
}
func (u *sceneForm) edit(id uintptr, x, y, w int32, value int) {
	u.controls[id] = formControl(u.h, "EDIT", strconv.Itoa(value), 0x812081, x, y, w, 30, id)
}
func (u *sceneForm) number(id uintptr) int {
	n, err := strconv.Atoi(strings.TrimSpace(editText(u.controls[id])))
	if err != nil {
		return -1
	}
	return n
}
func (u *sceneForm) invalidate() {
	user.NewProc("InvalidateRect").Call(u.h, 0, 0)
}
func sceneRefresh() {
	if artUI != nil && (privateMode() || !vaultGalleryAllowed()) {
		closeArtGallery()
	}
	u := sceneUI
	if u == nil {
		return
	}
	state := sceneStatus()
	if u.status != state {
		u.status = state
		if privateMode() && u.note == tr("已保存") {
			u.note = ""
		}
		title := "立即保护"
		if privateMode() {
			title = "确认解除"
		}
		setText(u.controls[sProtect], tr(title))
		u.invalidate()
	}
}
func (u *sceneForm) protect() error {
	if !privateMode() {
		return toggleSafety()
	}
	ok, _, _ := user.NewProc("MessageBoxW").Call(u.h, uintptr(unsafe.Pointer(wide(tr("会议、投影和屏幕共享都已结束，可以恢复个人壁纸吗？")))), uintptr(unsafe.Pointer(wide(tr("拾景 · 会议保护")))), 0x134)
	if ok != 6 || u != sceneUI || vaultLocked() {
		return nil
	}
	sceneRuntime.held, sceneRuntime.notified = "", ""
	updatePlan(automationPoll(len(displays.screens)))
	if plan.Safe {
		return errors.New(tr("自动保护仍在生效，请先结束投影、共享或关闭对应规则。"))
	}
	if prefs.Safety {
		return toggleSafety()
	}
	return nil
}
func (u *sceneForm) smartPolicy() (scenePolicy, error) {
	p := autoEngine.rules.Smart
	p.Mode = selected(u.controls[sMode])
	p.Game, p.Battery = ticked(u.controls[sGame]), ticked(u.controls[sBattery])
	p.Meeting, p.Sharing, p.Project = ticked(u.controls[sMeeting]), ticked(u.controls[sShare]), ticked(u.controls[sProject])
	p.Baseline = u.number(sBase)
	if p.Baseline < 1 || p.Baseline > 64 {
		return p, errors.New(tr("常用屏幕数请填 1 到 64"))
	}
	if id := u.desktop.id; id != "" {
		p.Desktops = maps.Clone(p.Desktops)
		override := selected(u.controls[sDesktop])
		if override == 0 {
			delete(p.Desktops, id)
		} else {
			if p.Desktops == nil {
				p.Desktops = map[string]int{}
			}
			p.Desktops[id] = override - 1
		}
	}
	return p, nil
}
func (u *sceneForm) options() (artOptions, error) {
	o := artOptions{Theme: selected(u.controls[aTheme]), Seconds: u.number(aSeconds), Idle: u.number(aIdle), Music: u.music}
	o.Clock, o.Date = ticked(u.controls[aClock]), ticked(u.controls[aDate])
	o.Zoom, o.Dissolve = ticked(u.controls[aZoom]), ticked(u.controls[aFade])
	o.Film, o.Info = ticked(u.controls[aFilm]), ticked(u.controls[aInfo])
	o.Fit, o.Mirror, o.Saver = ticked(u.controls[aFit]), ticked(u.controls[aMirror]), ticked(u.controls[aSaver])
	if o.Seconds < 5 || o.Seconds > 600 || o.Idle < 0 || o.Idle > 240 {
		return o, errors.New(tr("间隔 5–600 秒，空闲 0–240 分钟。"))
	}
	if !o.valid() {
		return o, errLocalOnly
	}
	return o, nil
}
func (u *sceneForm) save() error {
	r := autoEngine.rules
	var err error
	if u.art {
		r.Art, err = u.options()
	} else {
		r.Smart, err = u.smartPolicy()
	}
	if err != nil {
		return err
	}
	if err := storeRules(autoEngine.path, r); err != nil {
		return err
	}
	if old := autoEngine.rules.Smart; old.Project != r.Smart.Project || old.Sharing != r.Smart.Sharing {
		autoEngine.probe = nil
		autoEngine.probed = false
		autoEngine.last = ruleProbe{}
	}
	autoEngine.rules = r
	autoEngine.next = time.Time{}
	u.note = tr("已保存")
	if !u.art && services {
		updatePlan(automationPoll(len(displays.screens)))
	}
	return nil
}
func (u *sceneForm) act(id uintptr) error {
	if id == 2 {
		user.NewProc("DestroyWindow").Call(u.h)
		return nil
	}
	if u.art && (privateMode() || !vaultGalleryAllowed()) {
		closeArtGallery()
		return nil
	}
	u.note = ""
	switch id {
	case sProtect:
		return u.protect()
	case sDetails:
		return openAutomation()
	case sArt:
		return openArtGallery()
	case sSave, aSave:
		return u.save()
	case aRebuild:
		u.rebuild()
	case aTheme:
		u.showPreviews()
	case aMusic:
		path, err := chooseLocalFile(u.h, "art-music", u.music)
		if err != nil {
			return err
		}
		if path != "" {
			if !artAudioFile(path) {
				return errLocalOnly
			}
			u.music = path
		}
	case aClear:
		u.music = ""
	case aInstall:
		if err := u.save(); err != nil {
			return err
		}
		return command(idInstall)
	case aPlay:
		o, err := u.options()
		if err != nil {
			return err
		}
		if u.task != nil {
			return errors.New(tr("正在生成展览…"))
		}
		shots := u.program.selectTheme(o.Theme)
		if len(shots) == 0 {
			return errors.New(tr("本栏暂无可用图片。"))
		}
		return artLaunch(shots, o, artScreenBoxes(), false, false, true)
	}
	return nil
}

func artCollectAsync() (<-chan artProgram, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	b, c := newArtBuilder(activeDirs()), catalogLive.Load()
	ch := make(chan artProgram, 1)
	go func() { ch <- b.collect(ctx, c) }()
	return ch, cancel
}
func (u *sceneForm) rebuild() {
	if u.cancel != nil {
		u.cancel()
	}
	u.previews = [3]deskPreview{}
	u.program = artProgram{}
	u.task, u.cancel = artCollectAsync()
	u.note = tr("正在生成展览…")
	user.NewProc("SetTimer").Call(u.h, artTimer, 115, 0)
}
func (u *sceneForm) showPreviews() {
	shots := u.program.selectTheme(selected(u.controls[aTheme]))
	u.previews = [3]deskPreview{}
	for i := 0; i < min(3, len(shots)); i++ {
		u.previews[i].file = shots[i*len(shots)/min(3, len(shots))].path
	}
	user.NewProc("SetTimer").Call(u.h, artTimer, 115, 0)
}
func (u *sceneForm) poll() {
	if privateMode() || !vaultGalleryAllowed() {
		closeArtGallery()
		return
	}
	if u.task != nil {
		select {
		case u.program = <-u.task:
			u.cancel()
			u.task = nil
			u.cancel = nil
			n := selected(u.controls[aTheme])
			var choices []string
			for i, title := range artThemes {
				choices = append(choices, fmt.Sprintf("%s   ·   %d", tr(title), u.program.count[i]))
			}
			setRawChoices(u.controls[aTheme], choices)
			setSelection(u.controls[aTheme], n)
			u.showPreviews()
			u.note = ""
			if len(u.program.shots) == 0 {
				u.note = tr("暂无可用图片，请先完成图库索引。")
			}
			u.invalidate()
		default:
			return
		}
	}
	waiting := false
	for i := range u.previews {
		p := &u.previews[i]
		if p.file == "" || p.failed || len(p.pixels) > 0 {
			continue
		}
		if !allowed(p.file) || !privacyLocalPath(p.file) {
			p.failed = true
			continue
		}
		if p.ready == nil {
			p.ready = originalPreview(p.file, 106, 110, false)
		}
		select {
		case frame := <-p.ready:
			p.ready = nil
			p.pixels = frame.image
			p.failed = len(p.pixels) == 0
			u.invalidate()
		default:
			waiting = true
		}
	}
	if !waiting {
		user.NewProc("KillTimer").Call(u.h, artTimer)
	}
}

type artIdleState struct {
	task   <-chan artProgram
	cancel context.CancelFunc
	tried  bool
	at     time.Time
}

var artIdle artIdleState
var artSessionLocked bool

func artIdleAllowed(o artOptions) bool {
	return o.Idle > 0 && services && !artSessionLocked && !privateMode() && vaultGalleryAllowed() && artStage == nil && catalogReady && !sceneSuspendAI() && !plan.Paused
}

func (s *artIdleState) stop() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
		s.task = nil
	}
}
func artIdleTick() {
	s := &artIdle
	o := autoEngine.rules.Art
	if time.Since(s.at) < time.Second {
		return
	}
	s.at = time.Now()
	if !artIdleAllowed(o) {
		s.stop()
		return
	}
	if sceneIdleTime() < time.Duration(o.Idle)*time.Minute {
		s.tried = false
		s.stop()
		return
	}
	if s.tried {
		return
	}
	if _, full := foregroundRuleApp(); full {
		s.stop()
		return
	}
	if s.task == nil {
		s.task, s.cancel = artCollectAsync()
		return
	}
	select {
	case p := <-s.task:
		s.stop()
		s.tried = true
		if artIdleAllowed(o) && sceneIdleTime() >= time.Duration(o.Idle)*time.Minute {
			_ = artLaunch(p.selectTheme(o.Theme), o, artScreenBoxes(), true, false, true)
		}
	default:
	}
}
func sceneProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := sceneUI
	if artUI != nil && h == artUI.h {
		u = artUI
	}
	if u != nil && h == u.h {
		switch msg {
		case 0x135, 0x138:
			return formBackground(w)
		case wmDestroy:
			if u.cancel != nil {
				u.cancel()
			}
			user.NewProc("KillTimer").Call(h, artTimer)
			if u.art {
				artUI = nil
				artStop()
				vaultGalleryClosed()
			} else {
				sceneUI = nil
			}
			return 0
		case wmPaint:
			u.paint()
			return 0
		case 0x14:
			return 1
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d != nil && d.Type == 4 {
				u.draw(*d)
				return 1
			}
		case wmCommand:
			if w>>16 == 0 || w>>16 == 1 {
				if err := u.act(w & 0xffff); err != nil {
					u.note = err.Error()
				}
				if u == sceneUI || u == artUI {
					u.invalidate()
					sceneRefresh()
				}
			}
			return 0
		case wmTimer:
			if w == artTimer && u.art {
				u.poll()
				return 0
			}
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
func (u *sceneForm) musicName() string {
	if u.music == "" {
		return tr("无背景音乐")
	}
	return filepath.Base(u.music)
}
