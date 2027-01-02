package desktop

import (
	"fmt"
	"path/filepath"
	"photo-rotator/internal/rotation"
	"slices"
	"strconv"
	"time"
)

const rotationClass = "WallpaperFlowRotation"

var rotationRegistered bool
var rotationModes = []string{"随机不重复", "全库随机", "AI 精选", "私人推荐", "探索发现", "混合推荐", "审美探索"}
var cooldown = []int{0, 7, 30, 90}
var dashboardRotation struct {
	basis, minimum, hideUnknown                   uintptr
	h, source, progress, reason, mode, days, note uintptr
	numbers                                       [4]uintptr
	ratio                                         [3]uintptr
	photos                                        [4][]string
	path                                          string
}

func closeRotationDashboard() {
	if h := dashboardRotation.h; h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func openRotationDashboard(owner uintptr) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if wall == nil {
		return fmt.Errorf("请先完成轮换设置。")
	}
	u := &dashboardRotation
	if u.h != 0 {
		refreshRotation()
		displayForm(u.h)
		return nil
	}
	if !rotationRegistered {
		if err := register(rotationClass, rotationProc, whiteBrush); err != nil {
			return err
		}
		rotationRegistered = true
	}
	h, e := createSettingsForm(1, rotationClass, tr("轮换管理"), sheetW, sheetH, settingsFrame, owner)
	if e != nil {
		return e
	}
	u.h = h
	setWindowIcons(h)
	themeFrame(h)
	label := func(t string, x, y, w, height int32) uintptr {
		a := formControl(h, "STATIC", tr(t), 0x80, x+36, y+22, w, height, 0)
		send(a, 0x30, smallFont, 1)
		return a
	}
	button := func(t string, x, y, w, height int32, id uintptr) uintptr {
		return formControl(h, "BUTTON", tr(t), 0x1000b, x+36, y+22, w, height, id)
	}
	u.source = label("", 3, 53, 715, 29)
	button(iqText("我的高分优先", "My top ratings"), 360, 9, 170, 36, 16127)
	button(iqText("更多操作  ⌄", "More  ⌄"), 540, 9, 166, 36, 16128)
	send(u.source, 0x30, boldFont, 1)
	for i := range u.numbers {
		u.numbers[i] = button("", 22+int32(i)*173, 86, 165, 42, 16101+uintptr(i))
	}
	u.progress = label("", 24, 131, 682, 36)
	label("轮换策略", 24, 181, 76, 24)
	u.mode = formCombo(h, 136, 199, 184, rotationModes, 16120)
	label("近期避重", 356, 181, 90, 24)
	u.days = formCombo(h, 482, 199, 255, []string{"关闭", "最近 7 天", "最近 30 天", "最近 90 天"}, 0)
	cfg := prefs.Rotation
	if !cfg.Valid() {
		cfg = rotation.Default()
	}
	send(u.mode, 0x14e, uintptr(cfg.Mode-1), 0)
	send(u.days, 0x14e, uintptr(slices.Index(cooldown, cfg.Days)), 0)
	label("混合比例", 24, 231, 76, 24)
	for i, t := range []string{"偏好 %", "探索 %", "新增 %"} {
		x := int32(i)*201 + 100
		label(t, x, 231, 80, 24)
		u.ratio[i] = formControl(h, "EDIT", strconv.Itoa(cfg.Ratio[i]), 0x10802000, x+116, 248, 72, 30, 0)
		send(u.ratio[i], 0xc5, 3, 0)
	}
	label(iqText("轮换最低分", "Score floor"), 24, 282, 113, 26)
	u.minimum = formControl(h, "EDIT", strconv.Itoa(prefs.ScoreGate.Minimum), 0x10802000, 178, 299, 61, 31, 16121)
	send(u.minimum, 0xc5, 3, 0)
	u.basis = formCombo(h, 248, 301, 142, scoreBasisNames(), 16124)
	setSelection(u.basis, prefs.ScoreGate.Basis)
	u.hideUnknown = settingCheck(h, 16122, iqText("跳过未评分", "Skip unscored"), 396, 299, 145, 31)
	setTick(u.hideUnknown, prefs.ScoreGate.HideUnknown)
	button(iqText("AI 评分浏览器", "AI score browser"), 510, 273, 197, 39, 16123)
	u.reason = label("", 24, 330, 680, 75)
	button(iqText("当前壁纸反馈  ⌄", "Wallpaper feedback  ⌄"), 22, 407, 196, 36, 16129)
	u.note = label(iqText("低于最低分的图片不参与自动轮换。0 分不限，未评分可单独跳过。", "Below the floor is skipped in rotation. Set 0 to disable the floor."), 24, 458, 680, 46)

	button("关闭", 426, 519, 120, 40, 2)
	button("应用策略", 557, 519, 150, 40, 1)
	attachSheet(h, "轮换管理", 1, sheetGroup{190, 50, 3})
	rotationRatioState()
	refreshRotation()
	displayForm(h)
	return nil
}
func rotationRatioState() {
	u := &dashboardRotation
	on := uintptr(0)
	if selected(u.mode) == int(rotation.Mix-1) || selected(u.mode) == int(rotation.Aesthetic-1) {
		on = 1
	}
	for _, h := range u.ratio {
		user.NewProc("EnableWindow").Call(h, on)
	}
}
func refreshRotation() {
	u := &dashboardRotation
	if u.h == 0 {
		return
	}
	if privateMode() || vaultLocked() || wall == nil {
		closeRotationDashboard()
		return
	}
	slot := max(0, flowSlot())
	source := currentSource(slot)
	setText(u.source, fmt.Sprintf(tr("显示器 %d · %s · %s"), slot+1, source.kind, source.name))
	u.photos = [4][]string{}
	for _, v := range catalogPlayRefs(false) {
		if !v.Broken {
			u.photos[0] = append(u.photos[0], v.Path)
		}
	}
	u.path = ""
	if slot < len(wall.shown) {
		u.path = wall.shown[slot]
	}
	if !rotationEnabled() {
		setText(u.progress, tr("沿用原有推荐或 AI 播放排序。点击应用策略可切换到新版轮换，保留当前图片。"))
		setText(u.reason, source.detail)
	} else {
		pool := wall.rotationDeck()
		feed := rotationFeed(slot)
		d := pool.decks[feed]
		recent := 0
		now := time.Now().Unix()
		if d != nil {
			for _, it := range d.Items {
				u.photos[1] = append(u.photos[1], it.Path)
				k := 3
				if wall.rounds[feed][it.ID] {
					k = 2
				}
				u.photos[k] = append(u.photos[k], it.Path)
				if pool.cfg.Days > 0 && it.Last > now-int64(pool.cfg.Days)*86400 {
					recent++
				}
			}
		}
		n := len(u.photos[1])
		unlocked := 0
		for i := 0; i < screenCount(); i++ {
			if rotationFeed(i) == feed && wall.locks[i] == "" {
				unlocked++
			}
		}
		eta := tr("独立计时或暂停")
		if unlocked > 0 && rotating() && len(perScreenPeriods()) == 0 && pool.cfg.Mode != rotation.Random {
			eta = fmt.Sprintf(tr("约 %d 分钟完成"), (len(u.photos[3])+unlocked-1)/unlocked*interval())
		}
		if pool.cfg.Mode == rotation.Random {
			eta = tr("有放回抽取")
		}
		hint := source.detail
		if n == 0 {
			hint += tr(" · 暂无候选，请检查目录、相册及排除条件")
		} else if n < unlocked || n-recent < unlocked {
			hint += tr(" · 图片不足，避重可能放宽")
		}
		setText(u.progress, fmt.Sprintf(tr("%s  ·  覆盖 %.1f%%  ·  近期 %d 张  ·  %s"), tr(rotationModes[pool.cfg.Mode-1]), float64(len(u.photos[2]))*100/float64(max(1, n)), recent, eta)+"\r\n"+hint)
		reason := tr("当前图片不在有效来源内或仍在索引。")
		if it, ok := pool.entries[u.path]; ok {
			reason = []string{"按内容去重，每轮展示一次", "从全部候选随机抽取", "优先综合质量高的图片", "优先个人匹配度高的图片", "优先从未展示或最久未展示的图片", "按偏好、探索和入库时间交替选择", "依据喜欢与图库的分布差异，交替展示偏好、探索和新增作品"}[pool.cfg.Mode-1]
			reason = tr(reason)
			if pool.cfg.Mode >= rotation.Quality {
				if it.AI {
					reason += fmt.Sprintf(tr(" · 综合 %d · 匹配 %d"), it.Quality, it.Affinity)
				} else {
					reason += tr(" · 未分析，使用基础质量和标签")
				}
			}
		}
		if u.path != "" {
			reason = filepath.Base(u.path) + "\r\n" + tr("当前策略依据") + "  ·  " + reason
		}
		setText(u.reason, reason)
	}
	for i, t := range []string{"图库", "可轮换", "本轮已看", "本轮未看"} {
		value := strconv.Itoa(len(u.photos[i]))
		if i > 0 && !rotationEnabled() {
			value = "–"
		}
		setText(u.numbers[i], tr(t)+"  "+value)
	}
}

func changeRotation(cfg rotation.Config, reset bool) error {
	return changeRotationGate(cfg, reset, prefs.ScoreGate)
}
func changeRotationGate(cfg rotation.Config, reset bool, gate scoreGate) error {
	if gate.Basis < 0 || gate.Basis >= scoreBasisCount || gate.Minimum < 0 || gate.Minimum > 100 {
		return fmt.Errorf("评分必须为 0–100")
	}
	if !cfg.Valid() {
		return fmt.Errorf("三个比例均须在 0～100 之间且合计 100。")
	}
	next := prefs
	next.ScoreGate = gate
	next.Rotation = cfg
	next.Recommend = false
	if err := next.save(); err != nil {
		return err
	}
	if aiPlayingMode() != "" {
		if err := aiPlayMode(""); err != nil {
			_ = prefs.save()
			return err
		}
	}
	prefs = next
	if personalPortrait != nil {
		personalPortrait.refresh(true)
	}
	if opts.window != 0 {
		setTick(opts.smart, false)
	}
	for _, p := range allLists() {
		p.deck = nil
		if reset {
			p.rounds = nil
		}
		p.clearPending()
		p.forward = nil
		shuffle(p.queue, p.last)
	}
	known = nil
	catalogVersion = 0
	syncPlaybackCatalog(true)
	refreshPeek()
	refreshPanel()
	checkpoint()
	return nil
}

func rotationAction(id uintptr) error {
	u := &dashboardRotation
	if privateMode() || vaultLocked() || wall == nil {
		closeRotationDashboard()
		return nil
	}
	switch id {
	case 16128, 16129:
		owner := u.h
		items := []navItem{{16108, "刷新数据"}, {16126, "显示器设置"}, {16125, "轮换诊断"}, {16109, "重新洗牌"}}
		if id == 16129 {
			items = []navItem{{16105, "喜欢这种风格"}, {16106, "减少此类推荐"}, {16107, "不再展示"}}
		}
		action := settingMenu(owner, settingID(owner, id), items)
		if action != 0 && owner == u.h {
			return rotationAction(action)
		}
		return nil
	case 1, 16109:
		cfg := rotation.Default()
		cfg.Mode = rotation.Mode(selected(u.mode) + 1)
		day := selected(u.days)
		if day < 0 || day >= len(cooldown) {
			return fmt.Errorf("请选择近期避重时长。")
		}
		cfg.Days = cooldown[day]
		if cfg.Mode != rotation.Mix && cfg.Mode != rotation.Aesthetic {
			if prefs.Rotation.Valid() {
				cfg.Ratio = prefs.Rotation.Ratio
			}
		} else {
			for i, h := range u.ratio {
				n, err := strconv.Atoi(editText(h))
				if err != nil {
					return fmt.Errorf("请填写整数百分比。")
				}
				cfg.Ratio[i] = n
			}
		}
		floor, err := scoreNumber(editText(u.minimum))
		if err != nil {
			return err
		}
		if err := changeRotationGate(cfg, id == 16109, scoreGate{Basis: selected(u.basis), Minimum: floor, HideUnknown: ticked(u.hideUnknown)}); err != nil {
			return err
		}
		setText(u.note, tr("策略已应用。下一次换图生效，当前图片保持不变。"))
	case 2:
		closeRotationDashboard()
		return nil
	case 16101, 16102, 16103, 16104:
		paths := u.photos[id-16101]
		if len(paths) == 0 {
			return fmt.Errorf("该分组暂无可浏览图片。")
		}
		return photoSequence(paths, 0).open(catFullScreen(), nil)
	case 16105, 16106, 16107:
		if u.path == "" || vaultHidden(u.path) || !slices.Contains(wall.shown, u.path) {
			refreshRotation()
			return fmt.Errorf("图片已改变，请确认后再试。")
		}
		if id == 16107 && pathIndex(prefs.Excluded, u.path) >= 0 {
			return fmt.Errorf("该图片已排除。")
		}
		if id == 16107 {
			if err := excludePhoto(u.path); err != nil {
				return err
			}
		} else {
			delta := 10
			if id == 16106 {
				delta = -10
			}
			if err := aiPrefer(u.path, delta); err != nil {
				return err
			}
			for _, p := range allLists() {
				p.deck = nil
				p.clearPending()
			}
		}
		setText(u.note, tr("已记录反馈。"))
	case 16127:
		setSelection(u.mode, int(rotation.Personal-1))
		setSelection(u.basis, scoreManual)
		setTick(u.hideUnknown, true)
		rotationRatioState()
		setText(u.note, iqText("仅用我评，低于 60 分或所设最低分的照片不参与推荐。保留避重天数，点击「应用策略」生效。", "Use my ratings only, highest first. Keep the floor and cooldown. Click Apply to save."))
		return nil
	case 16126:
		return openHub(idDisplaySettings)
	case 16125:
		return showRotationAudit(u.h, max(0, flowSlot()))
	case 16123:
		floor, err := scoreNumber(editText(u.minimum))
		if err != nil {
			return err
		}
		return openScoreBrowser(floor)
	case 16108:
	default:
		return nil
	}
	refreshRotation()
	return nil
}

func rotationProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if ok, res := sheetMessage(h, msg, w, l); ok {
		return res
	}
	switch msg {
	case 0x2b:
		return drawControl(l)
	case 0x135, 0x138:
		return formBackground(w)
	case wmCommand:
		if w&0xffff == 16120 {
			rotationRatioState()
			return 0
		}
		if err := rotationAction(w & 0xffff); err != nil {
			setText(dashboardRotation.note, err.Error())
		}
	case wmClose:
		closeRotationDashboard()
	case wmDestroy:
		dashboardRotation.h = 0
		dashboardRotation.photos = [4][]string{}
		dashboardRotation.path = ""
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
