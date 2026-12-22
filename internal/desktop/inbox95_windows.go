package desktop

import (
	"fmt"
	"slices"
	"time"
)

const inboxClass95 = "WallpaperFlowInbox"
const inboxFile95 = "inbox.json"

var registeredInbox95 bool

type incoming95 struct {
	paths [8][]string
	until int64
}

func collectInbox95(now time.Time, after int64, period int, root string, slot int) (out incoming95) {
	c := catalogLive.Load()
	if c == nil || privateMode() || !vaultGalleryAllowed() {
		return
	}
	dirs := slotDirectory(slot)
	rule, _ := rule95(slot)
	c.mu.RLock()
	defer c.mu.RUnlock()
	out.until = now.UnixNano()
	if period < 0 || period > 3 {
		return incoming95{}
	}
	if period > 0 {
		midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		after = midnight.AddDate(0, 0, 1-[]int{0, 1, 7, 30}[period]).UnixNano() - 1
	}
	for _, key := range c.paths {
		v := c.rows[key]
		if v == nil {
			continue
		}
		stamp := v.Ingested95
		if stamp == 0 {
			stamp = v.Added * 1e9
		}
		if stamp <= after || stamp > out.until || vaultHidden(v.Path) || sensitivePending(v.Digest) || root != "" && !pathUnder(v.Path, []string{root}) {
			continue
		}
		add := func(i int) { out.paths[i] = append(out.paths[i], v.Path) }
		if v.Broken {
			add(7)
			continue
		}
		if v.Digest == "" {
			continue
		}
		add(0)
		if v.AI == nil || v.AI.Version != aiVersion {
			add(1)
		} else {
			add(2)
		}
		if v.DuplicateOf != "" {
			add(3)
		}
		if v.SimilarTo != "" {
			add(4)
		}
		if len(v.AutoTags) > 0 || v.Predicted != "" {
			add(5)
		}
		if allowed(v.Path) && albumSlotAllows(slot, v.Path) && (len(dirs) == 0 || pathUnder(v.Path, dirs)) && (!rule.Unseen || v.LastPlayed <= now.Unix()-month95) && (!rule.Gate.active() || rule.Gate.acceptsRow(v)) {
			add(6)
		}
	}
	return
}

type inboxForm95 struct {
	h, period, dir, note, status, catalog, automatic, ai, mark uintptr
	revision                                                   uint64
	slot                                                       int
	counts                                                     [8]uintptr
	dirs                                                       []string
	report                                                     incoming95
	after                                                      int64
}

var inbox95 inboxForm95

func inboxTitles95() []string {
	return []string{
		iqText("新入库", "New arrivals"), iqText("待 AI 分析", "Awaiting AI"), iqText("已分析", "Analyzed"), iqText("重复副本", "Duplicates"),
		iqText("相似片", "Similar"), iqText("自动分类", "Classified"), iqText("符合本屏筛选", "Display matches"), iqText("异常 · 体检", "Errors · Health"),
	}
}
func openInbox95() error {
	if privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	u := &inbox95
	if u.h != 0 {
		u.refresh()
		displayForm(u.h)
		return nil
	}
	if !registeredInbox95 {
		if e := register(inboxClass95, inboxProc95, whiteBrush); e != nil {
			return e
		}
		registeredInbox95 = true
	}
	if e := readJSON(inboxFile95, &u.after); e != nil {
		return e
	}
	h, e := centered(inboxClass95, iqText("拾景 · 新片收件箱", "WallpaperFlow · Inbox"), 740, 460, 0x02ca0000)
	if e != nil {
		return e
	}
	u.h = h
	setWindowIcons(h)
	themeFrame(h)
	u.period = formCombo(h, 20, 20, 183, []string{iqText("未读", "Unread"), iqText("今天", "Today"), tr("最近 7 天"), tr("最近 30 天")}, 10)
	if u.after == 0 {
		setSelection(u.period, 1)
	} else {
		setSelection(u.period, 0)
	}
	u.dirs = append([]string{""}, current.Directories...)
	options := slices.Clone(u.dirs)
	options[0] = iqText("全部目录", "All folders")
	u.dir = formCombo(h, 215, 20, 365, options, 11)
	setSelection(u.dir, 0)
	btn := func(t string, x, y, w, ht int32, id uintptr) uintptr {
		return formControl(h, "BUTTON", t, 0x1000b, x, y, w, ht, id)
	}
	btn(tr("刷新数据"), 592, 15, 125, 37, 12)
	for i := range u.counts {
		u.counts[i] = btn("", 20+177*int32(i%4), 68+62*int32(i/4), 166, 52, uintptr(20+i))
	}
	u.status = formControl(h, "STATIC", "", 0x80, 22, 197, 690, 48, 0)
	btn(iqText("重新扫描", "Rescan"), 20, 255, 163, 37, 31)
	u.catalog = btn("", 197, 255, 163, 37, 32)
	u.ai = btn("", 374, 255, 163, 37, 33)
	btn(iqText("停止本轮 AI", "Cancel AI"), 551, 255, 163, 37, 34)
	u.automatic = formControl(h, "BUTTON", iqText("自动分析新片（本机 CLIP）", "Auto analyze · local CLIP"), 0x10003, 22, 307, 272, 35, 35)
	btn(tr("人物相册"), 304, 306, 121, 36, 36)
	btn(tr("AI 工作台"), 437, 306, 133, 36, 37)
	btn(tr("任务中心"), 582, 306, 131, 36, 38)
	u.note = formControl(h, "STATIC", iqText("统计可重叠。后台任务在关闭窗口后继续。", "Counts overlap. Tasks continue after closing."), 0x80, 22, 362, 684, 28, 0)
	u.mark = btn(iqText("全部未读标为已读", "Mark all as read"), 20, 398, 203, 37, 39)
	btn(iqText("后台运行", "Run in background"), 505, 398, 208, 37, 2)
	u.refresh()
	user.NewProc("SetTimer").Call(h, 1, 1800, 0)
	displayForm(h)
	return nil
}
func (u *inboxForm95) progress() {
	done, total, paused := catalogTaskStatus()
	s := aiStatus()
	txt := iqText("未启用", "Off")
	if people.mode != 0 {
		txt = peopleState()
	}
	update := func(h uintptr, t string) {
		if editText(h) != t {
			setText(h, t)
		}
	}
	update(u.status, fmt.Sprintf(iqText("索引 %d / %d    ·    AI %d / %d    ·    人物 %s\r\n%s", "Index %d / %d    ·    AI %d / %d    ·    People %s\r\n%s"), done, total, s.Done, s.Total, txt, s.Message))
	if paused {
		update(u.catalog, iqText("继续索引", "Resume index"))
	} else {
		update(u.catalog, iqText("暂停索引", "Pause index"))
	}
	if s.Paused {
		update(u.ai, iqText("继续 AI", "Resume AI"))
	} else if s.Running {
		update(u.ai, iqText("暂停 AI", "Pause AI"))
	} else {
		update(u.ai, iqText("增量分析", "Analyze new"))
	}
	if ticked(u.automatic) != s.Auto {
		setTick(u.automatic, s.Auto)
	}
}
func (u *inboxForm95) refresh() {
	period, d := selected(u.period), selected(u.dir)
	if d < 0 || d >= len(u.dirs) || period < 0 || period > 3 {
		return
	}
	u.slot = max(0, flowSlot())
	u.revision = catalogRevision()
	u.report = collectInbox95(time.Now(), u.after, period, u.dirs[d], u.slot)
	var enabled uintptr
	if period == 0 && d == 0 {
		enabled = 1
	}
	user.NewProc("EnableWindow").Call(u.mark, enabled)
	setText(u.note, fmt.Sprintf(iqText("显示器 %d · 统计可重叠。切到「未读 / 全部目录」可标为已读。", "Display %d · Counts overlap. Choose Unread / All folders to mark as read."), u.slot+1))
	for i, t := range inboxTitles95() {
		setText(u.counts[i], fmt.Sprintf("%s  %d", t, len(u.report.paths[i])))
	}
	u.progress()
}
func (u *inboxForm95) action(id uintptr) error {
	if id == 2 {
		user.NewProc("DestroyWindow").Call(u.h)
		return nil
	}
	if privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	if id >= 20 && id < 27 {
		i := int(id - 20)
		return openGalleryPaths95(inboxTitles95()[i], u.report.paths[i])
	}
	switch id {
	case 10, 11, 12:
		u.refresh()
	case 27:
		return openHealth()
	case 31:
		rescan()
	case 32:
		_, _, paused := catalogTaskStatus()
		catalogPause(!paused)
	case 33:
		s := aiStatus()
		if s.Paused || s.Running {
			aiPause(!s.Paused)
		} else {
			return aiStartWithPolicy(true)
		}
	case 34:
		aiCancel()
	case 35:
		s := aiStatus()
		s.Auto = ticked(u.automatic)
		if s.Auto && (!aiModelReady("clip") || productMode() == 0) {
			setTick(u.automatic, false)
			return fmt.Errorf("%s", iqText("请先在 AI 工作台安装 CLIP 并启用后台分析。", "Install CLIP and enable background analysis first."))
		}
		if e := aiOptions(s); e != nil {
			setTick(u.automatic, !s.Auto)
			return e
		}
	case 36:
		return openPeople(false)
	case 37:
		return openAIDesk()
	case 38:
		return openJobs()
	case 39:
		if selected(u.period) != 0 || selected(u.dir) != 0 || u.report.until <= 0 {
			return fmt.Errorf("%s", iqText("请选择「未读」和「全部目录」再标为已读。", "Choose Unread and All folders first."))
		}
		if e := atomicJSON(dataPath(inboxFile95), u.report.until); e != nil {
			return e
		}
		u.after = u.report.until
		u.refresh()
		setText(u.note, iqText("已标为已读，仍可按日期回看。", "Read. Browse by date to review again."))
	}
	return nil
}
func inboxProc95(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x2b:
		return drawControl(l)
	case 0x135, 0x138:
		return formBackground(w)
	case wmCommand:
		if w>>16 <= 1 {
			if e := inbox95.action(w & 0xffff); e != nil {
				setText(inbox95.note, e.Error())
			}
		}
	case wmTimer:
		if privateMode() || !vaultGalleryAllowed() {
			user.NewProc("DestroyWindow").Call(h)
		} else {
			done, total, _ := catalogTaskStatus()
			if inbox95.slot != max(0, flowSlot()) || (done >= total && inbox95.revision != catalogRevision() && !aiStatus().Running) {
				inbox95.refresh()
			} else {
				inbox95.progress()
			}
		}
	case wmClose:
		user.NewProc("DestroyWindow").Call(h)
	case wmDestroy:
		inbox95 = inboxForm95{}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
