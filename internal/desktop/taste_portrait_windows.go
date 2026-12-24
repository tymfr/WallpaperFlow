package desktop

import (
	"fmt"
	"photo-rotator/internal/preference"
	"photo-rotator/internal/rotation"
	"slices"
	"strconv"
	"time"
)

const (
	tastePortraitClass = "WallpaperFlow.TastePortrait"
	portraitW          = 934
	portraitH          = 584
	portraitPage       = 6
)
const (
	tpGroup = 16921 + iota
	tpLiked
	tpAll
	tpPause
	tpBack
	tpNext
	tpOpen
	tpDiscover
	tpRatio
	tpApply
	tpTimer
	tpPractice
	tpReports
)

type tastePortraitUI struct {
	h, group, pause, ratio uintptr
	report                 photoReport
	status                 photoProgress
	axis, index            int
	notice                 string
}

var personalPortrait *tastePortraitUI
var tastePortraitRegistered bool

func tastePortraitWindow() uintptr {
	if personalPortrait != nil {
		return personalPortrait.h
	}
	return 0
}
func closeTastePortrait() {
	if h := tastePortraitWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}

func openTastePortrait() error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if personalPortrait == nil {
		if !tastePortraitRegistered {
			if err := register(tastePortraitClass, tastePortraitProc, whiteBrush); err != nil {
				return err
			}
			tastePortraitRegistered = true
		}
		h, err := centered(tastePortraitClass, iqText("拾景 · 个人审美", "WallpaperFlow · Personal taste"), portraitW, portraitH, 0x02c80000)
		if err != nil {
			return err
		}
		setupTastePortrait(h)
	}
	personalPortrait.refresh(true)
	displayForm(personalPortrait.h)
	return nil
}

func setupTastePortrait(h uintptr) {
	u := &tastePortraitUI{h: h}
	personalPortrait = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id uintptr, t string, x, y, w int32) uintptr {
		return formControl(h, "BUTTON", tr(t), 0x1000b, x, y, w, 35, id)
	}
	for i, group := range []struct {
		title string
		links []navItem
	}{{iqText("训练偏好", "Training"), tastePractice}, {iqText("档案与报告", "Profiles"), tasteReports}} {
		names := []string{group.title}
		for _, it := range group.links {
			label := tr(it.label)
			switch it.id {
			case idTrain85:
				label = iqText("两张对比", "Compare pairs")
			case idNavTaste:
				label = iqText("推荐权重", "Weights")
			case idPersonalLab:
				label = iqText("行为学习", "Activity")
			case idSalonTaste:
				label = iqText("审美画像", "Taste profile")
			}
			names = append(names, label)
		}
		c := formCombo(h, 170+int32(i)*159, 17, 153, names, tpPractice+uintptr(i))
		setSelection(c, 0)
	}
	btn(tpLiked, "分析喜欢的", 501, 19, 139)
	btn(tpAll, "分析全库", 650, 19, 125)
	u.pause = btn(tpPause, "暂停分析", 785, 19, 129)
	u.group = formCombo(h, 37, 119, 155, photoGroups, tpGroup)
	btn(tpBack, "‹", 381, 438, 47)
	btn(tpNext, "›", 437, 438, 47)
	btn(tpOpen, "查看样片", 495, 438, 113)
	btn(tpDiscover, "查看建议样片", 665, 250, 225)
	p := 20
	if prefs.Rotation.Valid() && prefs.Rotation.Mode == rotation.Aesthetic {
		p = prefs.Rotation.Ratio[1]
	}
	u.ratio = formControl(h, "EDIT", strconv.Itoa(p), 0x00812001, 812, 360, 70, 30, tpRatio)
	send(u.ratio, 0xc5, 3, 0)
	btn(tpApply, "应用审美探索", 665, 435, 225)
	photoLibraryResume()
	u.refresh(true)
	user.NewProc("SetTimer").Call(h, tpTimer, 750, 0)
}

func (u *tastePortraitUI) current() preference.Axis {
	if u.axis < 0 || u.axis >= len(u.report.Axes) {
		return preference.Axis{Favorite: -1, Suggestion: -1}
	}
	return u.report.Axes[u.axis]
}
func (u *tastePortraitUI) redraw() { user.NewProc("InvalidateRect").Call(u.h, 0, 0) }
func (u *tastePortraitUI) refresh(force bool) {
	if privateMode() || !vaultGalleryAllowed() {
		closeTastePortrait()
		return
	}
	report, p := photoLibraryReport(), photoLibraryStatus()
	if !force && p == u.status && len(report.Axes) == len(u.report.Axes) && (len(report.Axes) == 0 || &report.Axes[0] == &u.report.Axes[0]) {
		return
	}
	rows := u.current().Entries
	name := ""
	if u.index >= 0 && u.index < len(rows) {
		name = rows[u.index].Name
	}
	u.report, u.status = report, p
	rows = u.current().Entries
	u.index = 0
	if name != "" {
		u.index = max(0, slices.IndexFunc(rows, func(e preference.Entry) bool { return e.Name == name }))
	}
	if p.Paused {
		setText(u.pause, tr("继续分析"))
	} else {
		setText(u.pause, tr("暂停分析"))
	}
	enabled := uintptr(0)
	if p.Running {
		enabled = 1
	}
	user.NewProc("EnableWindow").Call(u.pause, enabled)
	u.redraw()
}

func (u *tastePortraitUI) apply() error {
	if wall == nil || !services {
		return fmt.Errorf("%s", tr("请先完成轮换设置。"))
	}
	n, err := strconv.Atoi(editText(u.ratio))
	if err != nil || n < 0 || n > 100 {
		return fmt.Errorf("%s", tr("请填写 0 至 100 的整数。"))
	}
	cfg := prefs.Rotation
	if !cfg.Valid() {
		cfg = rotation.Default()
	}
	cfg.Mode = rotation.Aesthetic
	cfg.Ratio = [3]int{100 - n, n, 0}
	if err = changeRotation(cfg, false); err != nil {
		return err
	}
	if dashboardRotation.h != 0 {
		d := &dashboardRotation
		setSelection(d.mode, int(cfg.Mode-1))
		setSelection(d.days, slices.Index(cooldown, cfg.Days))
		for i, h := range d.ratio {
			setText(h, strconv.Itoa(cfg.Ratio[i]))
		}
		rotationRatioState()
		refreshRotation()
	}
	u.notice = fmt.Sprintf(tr("已应用偏好 %d%% 与探索 %d%%。下一张生效，保留当前来源。"), 100-n, n)
	return nil
}

func (u *tastePortraitUI) action(id uintptr) error {
	u.notice = ""
	a := u.current()
	switch id {
	case tpLiked, tpAll:
		return photoLibraryBatch(id == tpAll)
	case tpPause:
		p := photoLibraryStatus()
		if p.Running {
			photoLibraryPause(!p.Paused)
		}
	case tpGroup:
		u.axis = selected(u.group)
		u.index = 0
	case tpBack, tpNext:
		pages := max(1, (len(a.Entries)+portraitPage-1)/portraitPage)
		d := 1
		if id == tpBack {
			d = -1
		}
		u.index = ((u.index/portraitPage + pages + d) % pages) * portraitPage
	case tpOpen, tpDiscover:
		i := u.index
		if id == tpDiscover {
			i = a.Suggestion
		}
		if i < 0 || i >= len(a.Entries) {
			return fmt.Errorf("%s", tr("样本不足，暂无可浏览的作品。"))
		}
		u.index = i
		paths := photoLibraryExamples(photoGroups[u.axis], a.Entries[i].Name)
		paths = slices.DeleteFunc(paths, func(p string) bool {
			if !studyAllowed(p) || pathIndex(prefs.Excluded, p) >= 0 {
				return true
			}
			if id != tpDiscover {
				return false
			}
			c := catalogLive.Load()
			if c == nil {
				return true
			}
			c.mu.RLock()
			defer c.mu.RUnlock()
			r := c.rows[catKey(p)]
			return r == nil || skipRecommendation(r.Digest) || r.Snooze > time.Now().Unix()
		})
		if len(paths) == 0 {
			return fmt.Errorf("%s", tr("样本不足，暂无可浏览的作品。"))
		}
		return openGalleryPaths95(tr("个人审美")+" · "+a.Entries[i].Name, paths)
	case tpApply:
		return u.apply()
	}
	return nil
}

func tastePortraitProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := personalPortrait; u != nil && u.h == h {
		if msg != wmDestroy && (msg == wmPaint || msg == wmTimer || msg == wmCommand || msg == 0x201) && (privateMode() || !vaultGalleryAllowed()) {
			closeTastePortrait()
			return 0
		}
		switch msg {
		case wmDestroy:
			user.NewProc("KillTimer").Call(h, tpTimer)
			personalPortrait = nil
			return 0
		case wmTimer:
			if w == tpTimer {
				u.refresh(false)
			}
			return 0
		case 0x2b:
			return reviewButton(l, w == tpApply || w == tpAll)
		case wmPaint:
			reviewPaint(h, u.paint)
			return 0
		case 0x201:
			p := point{int32(int16(l)), int32(int16(l >> 16))}
			if p.X >= 29 && p.X < 612 && p.Y >= 166 && p.Y < 430 {
				i := u.index/portraitPage*portraitPage + int(p.Y-166)/44
				if i < len(u.current().Entries) {
					u.index = i
					u.redraw()
				}
			}
			return 0
		case wmCommand:
			id := w & 0xffff
			if id == tpPractice || id == tpReports {
				if w>>16 == 1 && l != 0 {
					items := tastePractice
					if id == tpReports {
						items = tasteReports
					}
					i := selected(l) - 1
					setSelection(l, 0)
					if i >= 0 && i < len(items) {
						describeError(command(items[i].id))
					}
				}
				return 0
			}
			if (id == tpGroup && w>>16 == 1) || (id != tpGroup && id != tpRatio && w>>16 == 0) {
				if err := u.action(id); err != nil {
					u.notice = fixedMessage(err.Error())
				}
				if personalPortrait == u {
					u.refresh(true)
				}
			}
			return 0
		}
	}
	r, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return r
}
