package desktop

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"time"
)

type director105 struct {
	Hours  [6]int
	Styles [6]int
	Unseen bool
}

func (d director105) valid() bool {
	if d.Hours == [6]int{} && d.Styles == [6]int{} {
		return true
	}
	for i, v := range d.Hours {
		if v < 0 || v > 23 || i > 0 && v <= d.Hours[i-1] || d.Styles[i] < 0 || d.Styles[i] > 6 {
			return false
		}
	}
	return true
}
func (d director105) style(hour int) int {
	if !d.valid() {
		return 0
	}
	i := 5
	for j, v := range d.Hours {
		if hour < v {
			break
		}
		i = j
	}
	return d.Styles[i]
}
func directorRank105(r *catalogRow, style int) int {
	b := max(0, min(100, int(r.Brightness*100)))
	switch style {
	case 1:
		if pairScenery(r) {
			return 100 + b
		}
		return b
	case 2:
		if r.AI != nil {
			return r.AI.Clean + r.AI.Fit
		}
		return r.Quality
	case 3:
		sum := 0
		for j := 0; j < 48; j += 3 {
			sum += int(r.Vector[j]) - int(r.Vector[j+2])
		}
		return sum / 16
	case 4:
		if pairPerson(r) {
			return 100 + r.Quality
		}
		return r.Quality
	case 5:
		if r.AI != nil {
			return r.AI.Aesthetic + r.AI.Color
		}
		return r.Quality
	case 6:
		return 100 - b
	}
	return 0
}
func (d director105) order(paths []string, now time.Time) {
	s := d.style(now.Hour())
	if len(paths) < 2 || s == 0 && !d.Unseen {
		return
	}
	scores := make(map[string]int, len(paths))
	for _, p := range paths {
		v, ok := scoreRow(p)
		if !ok || v.Broken || sensitivePending(v.Digest) {
			scores[p] = -500
			continue
		}
		scores[p] = directorRank105(&v, s)
		if d.Unseen && v.LastPlayed <= now.Unix()-month95 {
			scores[p] += 1000
		}
	}
	slices.SortStableFunc(paths, func(a, b string) int { return cmp.Compare(scores[b], scores[a]) })
}

type coverage105 struct {
	all, eligible, seen int
	fresh               []string
}

func getCoverage105(p *playlist, slot int, now int64) coverage105 {
	var v coverage105
	if p == nil || !rotationEnabled() || privateMode() || !vaultGalleryAllowed() {
		return v
	}
	report := p.auditRotation(slot, now)
	for i, paths := range report {
		v.all += len(paths)
		if i != auditReady && i != auditCooling {
			continue
		}
		v.eligible += len(paths)
		for _, path := range paths {
			if r, ok := scoreRow(path); ok && r.LastPlayed > now-month95 {
				v.seen++
			} else {
				v.fresh = append(v.fresh, path)
			}
		}
	}
	return v
}

const directorClass105 = "WFDirector105"

var directorRegistered105 bool

type directorForm105 struct {
	h, period, unseen, mode, note, report, pair uintptr
	hours, styles                               [6]uintptr
}

var dirUI105 directorForm105

func directorStyles105() []string {
	return []string{iqText("沿用轮换顺序", "Default order"), iqText("明亮自然", "Bright nature"), iqText("简洁留白", "Clean"), iqText("温暖色彩", "Warm"), iqText("人像精选", "Portrait"), iqText("电影色彩", "Cinematic"), iqText("低亮夜景", "Dim")}
}
func (u *directorForm105) load(d director105) {
	if d.Hours == [6]int{} {
		d.Hours = [6]int{6, 9, 12, 14, 18, 22}
	}
	for i, v := range d.Hours {
		setText(u.hours[i], strconv.Itoa(v))
		setSelection(u.styles[i], d.Styles[i])
	}
	setTick(u.unseen, d.Unseen)
}
func (u *directorForm105) coverage() coverage105 {
	slot := max(0, flowSlot())
	v := getCoverage105(wall, slot, time.Now().Unix())
	text := fmt.Sprintf(iqText("屏幕 %d   ·   图库 %d    可轮换 %d    近 30 天已看 %d    未看 %d    覆盖 %.1f%%", "Screen %d  ·  Library %d   Eligible %d   Seen %d   Unseen %d   Coverage %.1f%%"), slot+1, v.all, v.eligible, v.seen, len(v.fresh), 100*float64(v.seen)/float64(max(1, v.eligible)))
	if !rotationEnabled() {
		text = iqText("请先应用标准轮换策略以统计覆盖率。", "Apply a rotation strategy to see coverage.")
	}
	setText(u.report, text)
	return v
}
func openDirector105() error {
	if privateMode() || !vaultGalleryAllowed() || wall == nil {
		return errPrivateData
	}
	u := &dirUI105
	if u.h != 0 {
		u.coverage()
		displayForm(u.h)
		return nil
	}
	if !directorRegistered105 {
		if e := register(directorClass105, directorProc105, whiteBrush); e != nil {
			return e
		}
		directorRegistered105 = true
	}
	h, e := centered(directorClass105, iqText("拾景 · 桌面导演", "WallpaperFlow · Director"), 742, 501, 0x02ca0000)
	if e != nil {
		return e
	}
	u.h = h
	themeFrame(h)
	setWindowIcons(h)
	txt := func(s string, y int32) uintptr { return formControl(h, "STATIC", s, 0x80, 22, y, 698, 30, 0) }
	btn := func(s string, x, y, w int32, id uintptr) { formControl(h, "BUTTON", s, 0x1000b, x, y, w, 36, id) }
	u.report = txt("", 21)
	btn(iqText("浏览未看", "Browse unseen"), 20, 58, 160, 3)
	btn(iqText("未入选原因", "Diagnostics"), 191, 58, 158, 4)
	btn(tr("轮换管理"), 360, 58, 167, 5)
	btn(iqText("刷新统计", "Refresh"), 538, 58, 178, 6)
	txt(iqText("时段偏好    /    输入起始小时 0–23，按从左到右、从上到下递增。", "Time preferences    /    Enter increasing start hours, 0–23, left to right."), 115)
	for i := range 6 {
		x, y := int32(22+355*(i%2)), int32(150+46*(i/2))
		u.hours[i] = formControl(h, "EDIT", "", 0x10802000, x, y, 56, 30, 0)
		send(u.hours[i], 0xc5, 2, 0)
		u.styles[i] = formCombo(h, x+66, y, 270, directorStyles105(), 0)
	}
	btn(iqText("推荐时段", "Suggested"), 20, 288, 158, 7)
	btn(iqText("关闭时段", "Disable"), 190, 288, 158, 8)
	u.unseen = formControl(h, "BUTTON", iqText("优先近 30 天未展示的照片", "Prefer unseen in last 30 days"), 0x10003, 374, 288, 340, 36, 0)
	txt(iqText("多屏搭配", "Pairing"), 350)
	u.pair = formCombo(h, 158, 344, 558, studioPairs, 0)
	setSelection(u.pair, aiPairMode())
	u.note = txt(iqText("时段只调整合格候选的顺序。跨屏搭配可能改变最终排序。", "Time slots only rank eligible candidates. Pairing may reorder results."), 393)
	btn(iqText("分屏规则", "Display rules"), 20, 440, 158, 9)
	btn(tr("关闭"), 392, 440, 140, 2)
	btn(tr("应用策略"), 548, 440, 168, 1)
	u.load(prefs.Director105)
	u.coverage()
	displayForm(h)
	return nil
}
func (u *directorForm105) action(id uintptr) error {
	if id == 2 {
		user.NewProc("DestroyWindow").Call(u.h)
		return nil
	}
	if privateMode() || !vaultGalleryAllowed() || wall == nil {
		return errPrivateData
	}
	switch id {
	case 3:
		return openGalleryPaths95(iqText("本屏 · 近 30 天未看", "Unseen on this feed"), u.coverage().fresh)
	case 4:
		return showRotationAudit(u.h, max(0, flowSlot()))
	case 5:
		return openRotationDashboard(mainWindow)
	case 6:
		u.coverage()
	case 7, 8:
		for i, h := range u.styles {
			n := 0
			if id == 7 {
				n = i + 1
			}
			setSelection(h, n)
		}
	case 9:
		return openProfiles95()
	case 1:
		var d director105
		d.Unseen = ticked(u.unseen)
		for i, h := range u.hours {
			n, err := strconv.Atoi(editText(h))
			if err != nil {
				n = -1
			}
			d.Hours[i] = n
			d.Styles[i] = selected(u.styles[i])
		}
		if !d.valid() || d.Hours == [6]int{} {
			return fmt.Errorf("%s", iqText("请填写六个递增的小时值，范围 0–23。", "Enter six increasing hours from 0 to 23."))
		}
		if !rotationEnabled() {
			return fmt.Errorf("%s", iqText("请先通过轮换管理应用轮换策略。", "Apply a rotation strategy first."))
		}
		next := prefs
		next.Director105 = d
		if err := next.save(); err != nil {
			return err
		}
		if n := selected(u.pair); n != aiPairMode() {
			if err := aiSetPair(n); err != nil {
				_ = prefs.save()
				return err
			}
		}
		prefs = next
		for _, p := range allLists() {
			p.clearPending()
			p.forward = nil
		}
		refreshPeek()
		refreshPanel()
		setText(u.note, iqText("已保存 · 当前时段", "Saved · Current slot")+"    "+directorStyles105()[d.style(time.Now().Hour())])
	}
	return nil
}
func directorProc105(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x2b:
		return drawControl(l)
	case 0x135, 0x138:
		return formBackground(w)
	case wmCommand:
		if id := w & 0xffff; id > 0 && w>>16 == 0 {
			if e := dirUI105.action(id); e != nil {
				setText(dirUI105.note, e.Error())
			}
		}
	case wmClose:
		user.NewProc("DestroyWindow").Call(h)
	case wmDestroy:
		dirUI105 = directorForm105{}
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
