package desktop

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"unsafe"
)

const (
	curateClass = "PhotoRotatorCuration"
	curateW     = 636
	curateH     = 528
	curateStart = 950 + iota
	curateBrowse
	curateOpen
	curateGallery
	curateRule
	curateBackground
	curateJobs
	curatePause
	curateAdvanced
	curateAI
	curateStudio
	curateRules
	curateReview
	curateMode
	curateMore
)

type curationJob struct {
	cancel   context.CancelFunc
	progress chan curationStats
	done     chan struct{}
	final    curationStats
	err      error
}

var curateUI struct {
	mode, count                                                                        uintptr
	result                                                                             string
	window, source, browse, rule, hint, flat, dest, summary, detail, start, open, view uintptr
	registered                                                                         bool
	job                                                                                *curationJob
	background                                                                         uintptr
	backgroundState                                                                    string
	managedID                                                                          string
	pause                                                                              uintptr
}

func curationLabel() string {
	if curateUI.backgroundState != "" && !privateMode() {
		return tr(curateUI.backgroundState)
	}
	return tr("批量甄选")
}

func setCurationState(state string) {
	if curateUI.backgroundState == state {
		return
	}
	curateUI.backgroundState = state
	if mainWindow != 0 {
		if button := controlID(idCurate); button != 0 {
			setText(button, curationLabel())
		}
		refreshPanel()
	}
}

func openCuration() error {
	if curateUI.window == 0 {
		if !curateUI.registered {
			if err := register(curateClass, curationProc, whiteBrush); err != nil {
				return err
			}
			curateUI.registered = true
		}
		h, err := centered(curateClass, iqText("拾景 · 批量甄选", "WallpaperFlow · Batch selection"), curateW, curateH, 0x02c80000)
		if err != nil {
			return err
		}
		setupCuration(h)
	}
	setCurationState("")
	curationTick()
	displayAnalysisTool(curateUI.window, adCurate)
	return nil
}

func setupCuration(h uintptr) {
	curateUI.window = h
	label := func(value string, y int32, bold bool) uintptr {
		c := formControl(h, "STATIC", value, 0x4080, 24, y, 588, 26, 0)
		if bold {
			send(c, 0x30, boldFont, 1)
		}
		return c
	}
	button := func(id uintptr, title string, x, y, w int32) uintptr {
		return formControl(h, "BUTTON", title, 0x1000b, x, y, w, 36, id)
	}
	initial := ""
	if len(current.Directories) > 0 {
		initial = current.Directories[0]
	}
	curateUI.result = ""
	label("照片目录（含子文件夹）", 20, true)
	curateUI.source = formControl(h, "EDIT", initial, 0x810080, 24, 54, 468, 30, 0)
	curateUI.browse = button(curateBrowse, "浏览…", 504, 51, 108)
	formControl(h, "STATIC", "用途", 0x4080, 24, 105, 250, 26, 0)
	formControl(h, "STATIC", "想选多少张", 0x4080, 336, 105, 250, 26, 0)
	curateUI.mode = formCombo(h, 24, 139, 282, []string{"桌面精选", "拍摄选片"}, curateMode)
	curateUI.count = formControl(h, "EDIT", "", 0x812080, 336, 139, 78, 30, 0)
	formControl(h, "STATIC", tr("留空则选出全部符合条件的照片"), 0x4080, 422, 141, 190, 26, 0)
	var choices []string
	for _, r := range curationRules {
		choices = append(choices, r.name)
	}
	curateUI.rule = formCombo(h, 24, 141, 124, choices, curateRule)
	curateUI.hint = formControl(h, "STATIC", "", 0x4080, 24, 182, 588, 48, 0)
	curateUI.flat = formControl(h, "BUTTON", "跳过纯色和近乎纯色的图片", 0x10003, 24, 179, 570, 28, 0)
	setTick(curateUI.flat, true)
	user.NewProc("ShowWindow").Call(curateUI.rule, 0)
	user.NewProc("ShowWindow").Call(curateUI.flat, 0)
	updateCurationHint()
	label("输出位置  ·  只复制入选照片，保留原片", 230, true)
	curateUI.dest = formControl(h, "EDIT", curatedDir(current.Directories), 0x810880, 24, 259, 588, 30, 0)
	curateUI.summary = label("准备就绪", 311, true)
	curateUI.detail = formControl(h, "STATIC", "自动合并重复和近似照片。合格照片不足时，只输出符合要求的照片。", 0x4080, 24, 345, 588, 48, 0)
	curateUI.open = button(curateOpen, "打开结果", 24, 406, 144)
	button(curateMore, "更多工具 ▾", 180, 406, 144)
	curateUI.background = button(curateBackground, "后台运行", 352, 406, 124)
	curateUI.start = button(curateStart, "开始甄选", 488, 406, 124)
	curateUI.pause = button(curatePause, "暂停甄选", 488, 467, 124)
	curationBusy(false)
	if jobs.live && curateUI.managedID != "" {
		if j := jobs.find(curateUI.managedID); j != nil {
			setText(curateUI.source, j.Spec.Source)
			setText(curateUI.dest, j.Spec.Destination)
			setSelection(curateUI.rule, j.Spec.Rule)
			if j.Spec.QuickPick != 0 {
				setSelection(curateUI.mode, j.Spec.QuickPick-1)
				if j.Spec.MaxPicks > 0 {
					setText(curateUI.count, fmt.Sprint(j.Spec.MaxPicks))
				}
			}
			curateUI.result = j.Spec.Destination
			setTick(curateUI.flat, j.Spec.SkipFlat)
			updateCurationHint()
			curationBusy(true)
			user.NewProc("SetTimer").Call(h, 1, 250, 0)
			managedCurationTick()
		}
	}
}

func updateCurationHint() {
	if selected(curateUI.mode) == 1 {
		note := "未安装 CLIP，未标记的人像可能漏检。"
		if aiModelReady("clip") {
			note = "AI 识别人像可能漏检。"
		}
		setText(curateUI.hint, tr("同景连拍择优，跳过疑似模糊和无法确认睁眼的人像。")+"\r\n"+tr(note)+tr("每次单独建文件夹。"))
		return
	}
	r := curationRules[selected(curateUI.rule)]
	setText(curateUI.hint, fmt.Sprintf(tr("按屏幕适配度和画质择优，结果追加到甄选目录。\r\n宽高达到屏幕的 %d%%，铺满后保留至少 %d%% 画面"), r.resolution, r.retain))
}

func curationBusy(busy bool) {
	enable := uintptr(1)
	caption := "开始甄选"
	if busy {
		enable = 0
		caption = "取消甄选"
	}
	for _, h := range []uintptr{curateUI.source, curateUI.browse, curateUI.rule, curateUI.flat, curateUI.mode, curateUI.count} {
		user.NewProc("EnableWindow").Call(h, enable)
	}
	user.NewProc("EnableWindow").Call(curateUI.background, 1-enable)
	user.NewProc("EnableWindow").Call(curateUI.pause, 1-enable)
	for _, h := range []uintptr{curateUI.pause, curateUI.background} {
		user.NewProc("ShowWindow").Call(h, 5*(1-enable))
	}
	user.NewProc("ShowWindow").Call(curateUI.open, 5*enable)
	setText(curateUI.start, caption)
}

func beginCuration() error {
	if curateUI.managedID != "" {
		return jobs.control(curateUI.managedID, jobCancelled)
	}
	if j := curateUI.job; j != nil {
		j.cancel()
		setText(curateUI.start, "正在取消…")
		return nil
	}
	dest := curatedDir(current.Directories)
	if dest == "" {
		return errors.New("请先在主窗口保存一个壁纸目录。")
	}
	if editText(curateUI.dest) != dest && !(editText(curateUI.dest) == curateUI.result && pathUnder(curateUI.result, []string{dest})) {
		setText(curateUI.dest, dest)
		return errors.New("已保存的第一目录有变动，请确认新的复制位置后再开始。")
	}
	q := curationRequest{
		source: strings.Trim(editText(curateUI.source), "\""), dest: dest,
		screens: curationScreens(displays.screens), rule: curationRules[selected(curateUI.rule)],
		skipFlat: ticked(curateUI.flat), excluded: append([]string(nil), prefs.Excluded...),
	}
	if jobs.live {
		spec, err := quickSpec(q.source, dest, selected(curateUI.mode)+1, editText(curateUI.count), aiModelReady("clip"))
		if err != nil {
			return err
		}
		if spec.QuickPick == quickShoot {
			if info, err := os.Stat(spec.Source); err != nil || !info.IsDir() {
				return errors.New("请选择有效的照片目录")
			}
			spec.Destination, err = shootingFolder(dest)
			if err != nil {
				return err
			}
		}
		return startManagedPick(spec)
	}
	if id, _, err := user.NewProc("SetTimer").Call(curateUI.window, 1, 180, 0); id == 0 {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	j := &curationJob{cancel: cancel, done: make(chan struct{}), progress: make(chan curationStats, 1)}
	curateUI.job = j
	curationBusy(true)
	setText(curateUI.summary, "正在检查甄选目录…")
	setText(curateUI.detail, tr("点击“后台运行”隐藏窗口，可从主窗口或托盘查看进度。关闭窗口会停止甄选。"))
	go func() {
		defer close(j.done)
		j.final, j.err = q.run(ctx, func(s curationStats) {
			select {
			case j.progress <- s:
			default:
			}
		})
	}()
	return nil
}

func stopCuration() {
	if j := curateUI.job; j != nil {
		j.cancel()
		<-j.done
		curateUI.job = nil
	}
}

func curationTick() {
	if curateUI.managedID != "" {
		managedCurationTick()
		return
	}
	j := curateUI.job
	if j == nil {
		return
	}
	var s curationStats
	state := "正在甄选"
	var updated bool
	select {
	case s = <-j.progress:
		updated = true
	default:
	}
	// Completion wins over a stale progress update from the same tick.
	select {
	case <-j.done:
		j.cancel()
		curateUI.job = nil
		user.NewProc("KillTimer").Call(curateUI.window, 1)
		curationBusy(false)
		s = j.final
		state = "甄选完成"
		if errors.Is(j.err, context.Canceled) {
			state = "已取消"
		} else if j.err != nil {
			state = "未完成"
			s.lastError = j.err.Error()
		} else if s.scanned == 0 {
			state = "未找到支持的图片"
		}
		if s.copied > 0 {
			rescan()
		}
		if curateUI.backgroundState != "" {
			switch {
			case j.err != nil || s.failed > 0:
				setCurationState("查看甄选结果")
			default:
				setCurationState("甄选完成")
			}
		}
	default:
		if !updated {
			return
		}
		if s.scanned == 0 {
			setText(curateUI.summary, fmt.Sprintf(tr("已登记 %d 张现有图片"), s.existing))
			return
		}
	}
	setText(curateUI.summary, fmt.Sprintf(tr("%s  ·  检查 %d 张  ·  新增 %d 张  ·  跳过重复 %d 张"), tr(state), s.scanned, s.copied, s.duplicate))
	detail := fmt.Sprintf(tr("尺寸或比例不符 %d   ·   近纯色 %d   ·   已排除 %d   ·   失败 %d"), s.mismatch, s.flat, s.excluded, s.failed)
	if s.lastError != "" {
		detail += "\r\n" + localizedJobMessage(s.lastError)
	} else if curateUI.job != nil {
		detail += "\r\n" + tr("可从主窗口或托盘查看后台进度。关闭此窗口会停止甄选。")
	}
	setText(curateUI.detail, detail)
}

func startManagedPick(spec jobSpec) error {
	if id, _, err := user.NewProc("SetTimer").Call(curateUI.window, 1, 250, 0); id == 0 {
		return err
	}
	id, err := jobs.enqueue(spec)
	if err != nil {
		user.NewProc("KillTimer").Call(curateUI.window, 1)
		return err
	}
	curateUI.result = spec.Destination
	setText(curateUI.dest, spec.Destination)
	curateUI.managedID = id
	jobs.dispatch()
	curationBusy(true)
	managedCurationTick()
	return nil
}
func curationAction(id uintptr) error {
	h := curateUI.window
	switch id {
	case 2:
		send(h, wmClose, 0, 0)
	case curateMore:
		ids := []uintptr{curateGallery, curateJobs, curateStudio, curateRules, curateReview, curateAI, curateAdvanced}
		if i := pickMenu(h, []string{"图库中的甄选照片", "任务中心", "智能甄选", "甄选规则", "甄选审核台", "AI 人像甄选", "评分、模板与监听"}); i > 0 {
			return curationAction(ids[i-1])
		}
	case curateBrowse:
		path, err := chooseFolder(h, tr("选择要甄选的来源文件夹"))
		if err != nil {
			return err
		}
		if path != "" && curateUI.window == h {
			setText(curateUI.source, path)
		}
	case curateStart:
		return beginCuration()
	case curatePause:
		if j := jobs.find(curateUI.managedID); j != nil {
			if j.State == jobPaused {
				return jobs.control(j.ID, jobQueued)
			}
			return jobs.control(j.ID, jobPaused)
		}
	case curateRules:
		fresh := rulesForm == nil
		if err := command(idPickRules6); err != nil {
			return err
		}
		if fresh && rulesForm != nil && selected(rulesForm.list) == 0 && editText(rulesForm.source) == "" {
			setText(rulesForm.source, editText(curateUI.source))
		}
		return nil
	case curateReview:
		return command(idPickReview6)
	case curateJobs, curateAdvanced, curateAI, curateStudio:
		if err := openJobs(); err != nil {
			return err
		}
		if id == curateAdvanced || id == curateAI || id == curateStudio {
			setText(jobView.src, editText(curateUI.source))
			setTick(jobView.flat, ticked(curateUI.flat))
			setSelection(jobView.kind, 0)
			setSelection(jobView.rule, selected(curateUI.rule))
			if id == curateStudio {
				setSelection(jobView.ai, pickStudio)
				studioPreset()
			} else if id == curateAI {
				setSelection(jobView.ai, pickPortrait)
				setSelection(jobView.level, 0)
				switchPickMode(true)
				setTick(jobView.review, true)
				setTick(jobView.best, true)
				setText(jobView.cutoff, "55")
			} else {
				setSelection(jobView.ai, 0)
				switchPickMode(false)
			}
			jobPage(1)
		} else {
			jobView.key = curateUI.managedID
			jobView.items = nil
			jobPage(0)
		}
	case curateBackground:
		if curateUI.job != nil || curateUI.managedID != "" {
			// The hidden window keeps its timer and receives completion.
			setCurationState("后台甄选中")
			user.NewProc("ShowWindow").Call(h, 0)
			if studio != nil && studio.tab == adCurate && belongs(studio.h, h) {
				studio.setTab(adPicks)
			}
		}
	case curateOpen, curateGallery:
		dir := editText(curateUI.dest)
		if id == curateGallery {
			dir = curatedDir(current.Directories)
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return errors.New("请先开始甄选，程序会自动创建甄选目录。")
		}
		if id == curateOpen {
			result, _, _ := shell.NewProc("ShellExecuteW").Call(h, uintptr(unsafe.Pointer(wide("open"))), uintptr(unsafe.Pointer(wide(dir))), 0, 0, 1)
			if result <= 32 {
				return errors.New("无法打开甄选目录。")
			}
			return nil
		}
		if !pathUnder(dir, activeDirs()) || dir != curatedDir(current.Directories) {
			return errors.New("当前图库未包含此目录，请通过“打开甄选目录”查看。")
		}
		return openLibrarySection(curatedFilter)
	}
	return nil
}

func curationProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		return drawControl(l)
	case wmCommand:
		if (w&0xffff == curateRule || w&0xffff == curateMode) && w>>16 == 1 {
			if w&0xffff == curateMode {
				setText(curateUI.dest, curatedDir(current.Directories))
				setText(curateUI.summary, "准备就绪")
				setText(curateUI.detail, "自动合并重复和近似照片。合格照片不足时，只输出符合要求的照片。")
			}
			updateCurationHint()
		}
		if w>>16 == 0 && !privateMode() {
			if err := curationAction(w & 0xffff); err != nil {
				popupText(h, localizedJobMessage(err.Error()))
			}
		}
	case wmTimer:
		curationTick()
	case wmClose:
		if curateUI.managedID != "" {
			_ = curationAction(curateBackground)
			return 0
		}
		user.NewProc("DestroyWindow").Call(h)
	case wmDestroy:
		panelClosed(h)
		stopCuration()
		curateUI.window = 0
		setCurationState("")
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}

func managedCurationTick() {
	j := jobs.find(curateUI.managedID)
	if j == nil {
		curateUI.managedID = ""
		curationBusy(false)
		user.NewProc("KillTimer").Call(curateUI.window, 1)
		return
	}
	s := j.Stats
	setText(curateUI.summary, fmt.Sprintf(tr("%s  ·  %d / %d   ·  新增 %d   ·  复用 %d   ·  重复 %d"), tr(j.State), s.Scanned, s.Total, s.Copied, s.Skipped, s.Duplicate))
	msg := "可在任务中心查看明细。关闭窗口后会继续在后台处理。"
	if j.State == jobPaused {
		setText(curateUI.pause, "继续甄选")
	} else {
		setText(curateUI.pause, "暂停甄选")
	}
	if !j.Finished.IsZero() {
		user.NewProc("KillTimer").Call(curateUI.window, 1)
		curateUI.managedID = ""
		curationBusy(false)
		msg = "请到任务中心查看报告或重试失败文件。"
		if curateUI.backgroundState != "" {
			if j.State == jobDone {
				setCurationState("甄选完成")
			} else {
				setCurationState("查看甄选结果")
			}
		}
	}
	if j.State == jobDone && j.Spec.QuickPick != 0 {
		n := s.Copied + s.Duplicate
		if j.Spec.MaxPicks == 0 {
			setText(curateUI.summary, fmt.Sprintf(tr("已选 %d 张  ·  新增 %d 张"), n, s.Copied))
		} else {
			setText(curateUI.summary, fmt.Sprintf(tr("已选 %d / %d 张  ·  新增 %d 张"), n, j.Spec.MaxPicks, s.Copied))
		}
		if n < j.Spec.MaxPicks {
			msg = "合格照片不足，未用重复或未通过筛选的照片补齐。"
		} else {
			msg = "点击「打开结果」查看照片。"
		}
	}
	if s.Message != "" {
		msg = s.Message
	}
	setText(curateUI.detail, fmt.Sprintf(tr("未入选 %d   ·   失败 %d\r\n%s"), s.Rejected, s.Failed, localizedJobMessage(msg)))
}
