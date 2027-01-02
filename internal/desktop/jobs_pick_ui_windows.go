package desktop

import (
	"errors"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	pickWidth  = 936
	pickHeight = 612
	pickClass  = "WFSmartPicker"
	pfList     = 25700 + iota
	pfSave
	pfSource
	pfDest
	pfRun
	pfDelete
	pfReview
	pfVirtual
	pfRows
	pfFilter
	pfPrev
	pfNext
	pfKeep
	pfReject
	pfHold
	pfPreview
	pfCompare
	pfApply
	pfExport
	pfReload
)

type pickForm struct {
	reviewWindow
	review                                                                                                  bool
	list, source, dest, name, album, include, exclude, clock, auto, virtual, rotate, all, portrait, enabled uintptr
	nums                                                                                                    [8]uintptr
	risks                                                                                                   [3]uintptr
	rows, filter, batch, learn                                                                              uintptr
	ids                                                                                                     []string
	page, total                                                                                             int
	data                                                                                                    []jobRecord
	compare                                                                                                 string
}

var rulesForm, reviewForm *pickForm
var pickRegistered bool

func pickRulesWindow() uintptr {
	if rulesForm != nil {
		return rulesForm.h
	}
	return 0
}
func pickReviewWindow() uintptr {
	if reviewForm != nil {
		return reviewForm.h
	}
	return 0
}
func closePickRules() {
	if rulesForm != nil {
		user.NewProc("DestroyWindow").Call(rulesForm.h)
	}
}
func closePickReview() {
	if reviewForm != nil {
		user.NewProc("DestroyWindow").Call(reviewForm.h)
	}
}
func openPickRules() error  { return openPickForm(false) }
func openPickReview() error { return openPickForm(true) }
func openPickForm(review bool) error {
	if privateMode() || vaultLocked() {
		return nil
	}
	if !jobs.live {
		return errors.New("请先启动任务中心")
	}
	h, title := pickRulesWindow(), "智能甄选 · 多规则计划"
	if review {
		h, title = pickReviewWindow(), "AI 甄选审核台"
	}
	if h == 0 {
		if !pickRegistered {
			if e := register(pickClass, pickFormProc, whiteBrush); e != nil {
				return e
			}
			pickRegistered = true
		}
		var e error
		h, e = centered(pickClass, tr(title), pickWidth, pickHeight, 0x02c80000)
		if e != nil {
			return e
		}
		setupPickForm(h, review)
	}
	displayForm(h)
	return nil
}
func setupPickForm(h uintptr, review bool) {
	u := &pickForm{review: review}
	u.start(h)
	themeFrame(h)
	if review {
		reviewForm = u
		u.setupReview()
	} else {
		rulesForm = u
		u.setupRules()
	}
	u.button(2, "关闭", 816, 554, 100, 38)
}
func (u *pickForm) label(s string, x, y, w int32) {
	formControl(u.h, "STATIC", tr(s), 0x80, x, y, w, 27, 0)
}
func (u *pickForm) edit(x, y, w int32) uintptr {
	return formControl(u.h, "EDIT", "", 0x810080, x, y, w, 28, 0)
}
func (u *pickForm) check(s string, x, y, w int32, id uintptr) uintptr {
	return formControl(u.h, "BUTTON", tr(s), 0x10003, x, y, w, 28, id)
}
func (u *pickForm) setupRules() {
	u.list = formCombo(u.h, 222, 20, 416, nil, pfList)
	u.button(pfDelete, "删除规则", 652, 14, 121, 38)
	u.button(pfReview, "AI 审核台", 782, 14, 134, 38)
	u.label("规则名称", 24, 83, 95)
	u.name = u.edit(124, 78, 258)
	u.enabled = u.check("每日运行", 410, 78, 120, 0)
	u.clock = u.edit(535, 78, 88)
	u.portrait = u.check("仅选人像 · 参考本机样本", 650, 78, 264, 0)
	u.label("来源目录", 24, 132, 98)
	u.source = u.edit(124, 127, 660)
	u.button(pfSource, "浏览…", 795, 124, 120, 34)
	u.virtual = u.check("仅建相册", 24, 177, 100, pfVirtual)
	u.dest = u.edit(124, 177, 660)
	u.button(pfDest, "输出目录", 795, 174, 120, 34)
	u.label("相册名称", 24, 230, 95)
	u.album = u.edit(124, 225, 256)
	u.rotate = u.check("设为轮换相册", 408, 225, 171, 0)
	u.auto = u.check("自动发布（风险项按下方处理）", 593, 225, 325, 0)
	u.label("同时包含", 24, 278, 95)
	u.include = u.edit(124, 273, 333)
	u.label("排除任一", 474, 278, 100)
	u.exclude = u.edit(577, 273, 338)
	for i, t := range []string{"最低总分", "个人喜好", "人像风格", "技术质量", "最小长边", "最小短边", "系列前 N", "总数上限"} {
		x := int32(24 + i*113)
		u.label(t, x, 318, 105)
		u.nums[i] = u.edit(x, 349, 99)
	}
	for i, t := range []string{"头部贴边", "疑似闭眼", "疑似水印"} {
		x := int32(24 + i*300)
		u.label(t, x, 406, 92)
		u.risks[i] = formCombo(u.h, x+99, 400, 183, []string{"不限制", "待审核", "淘汰"}, 0)
	}
	u.label("标签用逗号隔开。长短边按像素计算，横竖通用。0 不限。闭眼仅依据已授权的眼睑比例。", 24, 448, 891)
	u.label("默认只送审。虚拟相册追加路径，不复制文件。轮换只使用已绑定目录中的图片。计划按本机时间补跑一次。", 24, 479, 900)
	u.button(pfSave, "保存规则", 24, 554, 148, 38)
	u.button(pfRun, "立即运行", 185, 554, 148, 38)
	u.button(pfReload, "任务中心", 345, 554, 146, 38)
	u.rulesMenu(0)
}
func (u *pickForm) rulesMenu(n int) {
	names := []string{"＋ 新建规则"}
	for _, p := range jobs.Rules {
		name := "配置异常"
		if p.Spec.Pipeline != nil {
			name = p.Spec.Pipeline.Name
		}
		when := "手动"
		if p.Enabled {
			when = "每日 " + p.At
		}
		names = append(names, when+"  ·  "+name)
	}
	setRawChoices(u.list, names)
	setSelection(u.list, n)
	u.loadRule()
}
func (u *pickForm) loadRule() {
	s := jobSpec{Pipeline: &pickPipeline{Album: "我的甄选", Review: true, Head: 1, Eyes: 1, Watermark: 1, Long: 1920, Short: 1080, Technical: 55}, Virtual: true, Quality: qualityRules{Minimum: 70}, SeriesN: 1}
	at, enabled := "08:30", false
	i := selected(u.list) - 1
	if i >= 0 && i < len(jobs.Rules) && jobs.Rules[i].Spec.Pipeline != nil {
		r := jobs.Rules[i]
		s, at, enabled = r.Spec, r.At, r.Enabled
	}
	p := s.Pipeline
	dest := s.Destination
	if dest == "" {
		dest = curatedDir(current.Directories)
	}
	for h, v := range map[uintptr]string{u.name: p.Name, u.album: p.Album, u.source: s.Source, u.dest: dest, u.include: p.Include, u.exclude: p.Exclude, u.clock: at} {
		setText(h, v)
	}
	for h, v := range map[uintptr]bool{u.enabled: enabled, u.portrait: s.AI == pickPortrait, u.rotate: p.Rotate, u.virtual: s.Virtual, u.auto: !p.Review} {
		setTick(h, v)
	}
	for k, v := range []int{s.Quality.Minimum, p.Personal, p.Portrait, p.Technical, p.Long, p.Short, s.SeriesN, s.MaxPicks} {
		setText(u.nums[k], strconv.Itoa(v))
	}
	for k, v := range []int{p.Head, p.Eyes, p.Watermark} {
		setSelection(u.risks[k], v)
	}
	u.toggleDest()
}
func (u *pickForm) toggleDest() {
	on := uintptr(1)
	if ticked(u.virtual) {
		on = 0
	}
	user.NewProc("EnableWindow").Call(u.dest, on)
	user.NewProc("EnableWindow").Call(u.buttons[pfDest], on)
}
func (u *pickForm) rule() (pickRule, error) {
	var nums [8]int
	for i, h := range u.nums {
		n, e := strconv.Atoi(strings.TrimSpace(editText(h)))
		if e != nil || n < 0 {
			return pickRule{}, errors.New("请填写非负整数")
		}
		nums[i] = n
	}
	val := func(h uintptr) string { return strings.TrimSpace(editText(h)) }
	p := &pickPipeline{Name: val(u.name), Album: val(u.album), Review: !ticked(u.auto), Rotate: ticked(u.rotate), Include: val(u.include), Exclude: val(u.exclude), Head: selected(u.risks[0]), Eyes: selected(u.risks[1]), Watermark: selected(u.risks[2]), Personal: nums[1], Portrait: nums[2], Technical: nums[3], Long: nums[4], Short: nums[5]}
	s := jobSpec{Source: filepath.Clean(strings.Trim(val(u.source), "\"")), Quality: qualityRules{Minimum: nums[0], Weights: personalWeights, Best: true, Review: true}, AI: pickPersonal, Series: nums[6] > 0, SeriesN: nums[6], MaxPicks: nums[7], Kind: jobCuration, Virtual: ticked(u.virtual), Daily: true, Auto: true, Pipeline: p}
	if ticked(u.portrait) {
		s.AI = pickPortrait
	}
	if !s.Virtual {
		s.Destination = filepath.Clean(strings.Trim(val(u.dest), "\""))
	}
	return pickRule{dailyPickPlan: dailyPickPlan{At: val(u.clock), Spec: s}, Enabled: ticked(u.enabled)}, s.validate()
}
func (u *pickForm) ruleAction(id uintptr) error {
	index := selected(u.list) - 1
	switch id {
	case pfList:
		u.loadRule()
	case pfVirtual:
		u.toggleDest()
	case pfSource, pfDest:
		target := u.source
		if id == pfDest {
			target = u.dest
		}
		v, e := chooseFolder(u.h, "选择本机目录")
		if e != nil {
			return e
		}
		if v != "" && rulesForm == u {
			setText(target, v)
		}
	case pfDelete:
		if index >= 0 && index < len(jobs.Rules) && albumConfirm(u.h, "删除这条规则？历史和已排队的任务不受影响。") && rulesForm == u {
			if e := jobs.saveRules(slices.Delete(slices.Clone(jobs.Rules), index, index+1)); e != nil {
				return e
			}
			u.rulesMenu(0)
			u.notice = "规则已删除"
		}
	case pfReview:
		return openPickReview()
	case pfReload:
		return openJobs()
	case pfSave, pfRun:
		p, e := u.rule()
		if e != nil {
			return e
		}
		if !dailyLocal(p.Spec) {
			return errors.New("请检查本机来源与输出目录")
		}
		if !p.Spec.Pipeline.Review || p.Spec.Pipeline.Rotate {
			if !albumConfirm(u.h, "请确认输出策略。"+publishPrompt(&diskJob{Spec: p.Spec}, false, false)) || rulesForm != u {
				return nil
			}
		}
		if id == pfSave {
			if e = jobs.setRule(index, p, time.Now()); e != nil {
				return e
			}
			if index < 0 {
				index = len(jobs.Rules) - 1
			}
			u.rulesMenu(index + 1)
			u.notice = "规则已保存"
		} else {
			p.Spec.Auto, p.Spec.Daily = false, false
			if _, e = jobs.enqueue(p.Spec); e != nil {
				return e
			}
			jobs.dispatch()
			u.notice = "已加入任务中心，完成后可在 AI 审核台查看。"
		}
	}
	return nil
}
func pickFormProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	u := rulesForm
	if reviewForm != nil && reviewForm.h == h {
		u = reviewForm
	}
	if u != nil && u.h == h {
		switch msg {
		case wmPaint:
			reviewPaint(h, func(dc uintptr) {
				grid := editorGrid(u.h)
				box(dc, grid.area(rect{0, 0, pickWidth, pickHeight}), bg, bg, 0)
				if privateMode() || vaultLocked() {
					return
				}
				title := "智能甄选规则"
				if u.review {
					title = "AI 甄选审核台"
					u.paintReview(dc)
				}
				label(dc, grid.area(rect{22, 9, 218, 55}), title, desk.title, ink, 0)
				label(dc, grid.area(rect{24, 511, 917, 549}), u.notice, smallFont, teal, 0x8000)
			})
			return 0
		case 0x2b:
			return reviewButton(l, w == pfSave || w == pfKeep || w == pfApply)
		case 0x135, 0x138:
			return formBackground(w)
		case wmTimer:
			u.tick()
			return 0
		case wmCommand:
			id, ev := w&0xffff, w>>16
			if id == pfRows && ev == 2 {
				id = pfPreview
				ev = 0
			}
			if id == 2 {
				user.NewProc("DestroyWindow").Call(h)
				return 0
			}
			if id != 0 && ev <= 1 && !privateMode() && !vaultLocked() {
				var e error
				if u.review {
					e = u.reviewAction(id)
				} else {
					e = u.ruleAction(id)
				}
				if u.h != 0 {
					if e != nil {
						u.notice = e.Error()
					}
					u.redraw()
				}
			}
			return 0
		case wmDestroy:
			u.quit()
			if u.review {
				reviewForm = nil
			} else {
				rulesForm = nil
			}
			return 0
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
