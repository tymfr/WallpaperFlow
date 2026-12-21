package desktop

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// NOTIFYICONDATAW v2. No file paths or thumbnails in desktop notifications.
func notifyJobResult(j *diskJob) {
	trayNotice(fmt.Sprintf(tr("拾景 · %s%s"), tr(j.Spec.Kind), tr(j.State)), fmt.Sprintf(tr("新增 %d  ·  待复核 %d  ·  失败 %d。打开任务中心查看明细。"), j.Stats.Copied, j.Stats.Review, j.Stats.Failed))
}
func trayNotice(title, info string) {
	var n struct {
		Size                uint32
		Window              uintptr
		ID, Flags, Callback uint32
		Icon                uintptr
		Tip                 [128]uint16
		State, Mask         uint32
		Info                [256]uint16
		Timeout             uint32
		Title               [64]uint16
		InfoFlags           uint32
	}
	n.Size = uint32(unsafe.Offsetof(n.InfoFlags)) + 4
	n.Window = mainWindow
	n.ID = 1
	n.Flags = 0x10
	n.InfoFlags = 0x81
	copy(n.Title[:], syscall.StringToUTF16(title))
	copy(n.Info[:], syscall.StringToUTF16(info))
	shell.NewProc("Shell_NotifyIconW").Call(1, uintptr(unsafe.Pointer(&n)))
}

func jobsConfirm(msg string) bool {
	answer, _, _ := user.NewProc("MessageBoxW").Call(jobsUI.window, uintptr(unsafe.Pointer(wide(msg))), uintptr(unsafe.Pointer(wide(tr("拾景 · 任务中心")))), 0x124)
	return answer == 6
}
func jobAdd(s jobSpec) error {
	id, err := jobs.enqueue(s)
	if err != nil {
		return err
	}
	jobs.notice = "已加入队列"
	jobView.key = id
	jobs.dispatch()
	jobPage(0)
	return nil
}
func jobsAction(action uintptr) error {
	j := jobs.find(jobView.key)
	switch action {
	case 2:
		send(jobsUI.window, wmClose, 0, 0)
	case jPickRules:
		return openPickRules()
	case jPickReview:
		return openPickReview()
	case jQueue:
		jobPage(0)
	case jNew:
		jobPage(1)
	case jDetails:
		jobView.offset = 0
		setSelection(jobView.filter, 0)
		return showJobReport()
	case jHistory:
		n := jobSelection(jobView.list)
		if n >= 0 && n < len(jobView.ids) {
			jobView.key = jobView.ids[n]
		}
	case jPause, jCancel, jPriority:
		target := jobCancelled
		if action == jPause {
			target = jobPaused
			if j != nil && j.State == jobPaused {
				target = jobQueued
			}
		}
		if action == jPriority {
			target = "优先"
		}
		return jobs.control(jobView.key, target)
	case jRetry, jRepeat:
		if j == nil {
			return errors.New("请先选中历史记录。")
		}
		spec := j.Spec
		spec.Auto = false
		spec.Daily = false
		if action == jRetry {
			if j.Stats.Failed == 0 {
				return errors.New("没有失败文件。若整个任务未能启动，请点“再次运行”。")
			}
			spec.Retry = j.ID
		} else {
			spec.Retry = ""
		}
		if spec.Kind == jobCuration && spec.Pipeline == nil {
			spec.Destination = curatedDir(current.Directories)
		}
		return jobAdd(spec)
	case jClean:
		if j == nil || j.Finished.IsZero() {
			return errors.New("请选择已结束的任务记录。")
		}
		if slices.ContainsFunc(jobs.List, func(k diskJob) bool { return k.Finished.IsZero() && (k.Spec.Retry == j.ID || k.Spec.Approval == j.ID) }) {
			return errors.New("仍有任务需要此报告。")
		}
		if !jobsConfirm(tr("删除所选任务和报告？已复制的图片和增量缓存将保留。")) {
			return nil
		}
		return jobs.startMaintenance(j.ID, "")
	case jIndexPause:
		_, _, pause := catalogTaskStatus()
		catalogPause(!pause)
	case jIndexRun:
		catalogPause(false)
		catalogScan(activeDirs())
	case jIndexStop:
		catalogCancel()
	case jSpeed:
		jobs.Limit = selected(jobView.speed)
		if jobs.worker != nil {
			jobs.worker.limit.Store(int32(jobs.Limit))
		}
		catalogThrottle([3]int{0, 45, 180}[jobs.Limit])
		return jobs.save()
	case jDuplicate:
		return openDuplicates()
	case jChoose:
		h := jobsUI.window
		path, e := chooseFolder(h, tr("选择要分析的文件夹"))
		if e != nil {
			return e
		}
		if path != "" && jobsUI.window == h {
			setText(jobView.src, path)
		}
	case jDailySave:
		spec, err := readOutputSpec(ticked(jobView.dailyVirtual))
		if err != nil {
			return err
		}
		h := jobsUI.window
		if !spec.Virtual && !spec.Quality.Review {
			if !jobsConfirm(tr("保存每日增量计划？将替换已有计划，按当前设置复制入选文件。")) {
				return nil
			}
		} else if jobs.Daily != nil && !jobsConfirm(tr("替换已有每日甄选计划？")) {
			return nil
		}
		if h != jobsUI.window || privateMode() || vaultLocked() {
			return nil
		}
		if err := jobs.scheduleDaily(spec, strings.TrimSpace(editText(jobView.clock)), time.Now()); err != nil {
			return err
		}
		showDailyPlan()
		jobs.notice = "已保存每日增量甄选计划"
	case jDailyLoad:
		if jobs.Daily == nil {
			return errors.New("请先保存每日计划。")
		}
		loadJobSpec(jobs.Daily.Spec)
		showDailyPlan()
	case jDailyClear:
		if err := jobs.replaceDaily(nil); err != nil {
			return err
		}
		showDailyPlan()
		jobs.notice = "已清除每日计划，现有任务保留"
	case jRejudge:
		if j == nil || j.Finished.IsZero() {
			return errors.New("请选择已结束的任务。")
		}
		spec := j.Spec.rejudge()
		if jobs.activeSource(spec.Source) {
			return errors.New("该来源已有未结束任务。")
		}
		if !aiModelReady("clip") {
			return errors.New(pickModelMissing)
		}
		h := jobsUI.window
		if !jobsConfirm(tr("按最新个人评分与本机模型重新甄选整个来源目录？仅生成虚拟相册，原文件和旧报告保留。")) || jobsUI.window != h || privateMode() || vaultLocked() {
			return nil
		}
		return jobAdd(spec)
	case jRun, jTemplateSave, jWatch:
		spec, err := readJobSpec()
		if err != nil {
			return err
		}
		switch action {
		case jRun:
			if spec.aiEnabled() && !aiModelReady("clip") {
				return errors.New(pickModelMissing)
			}
			jobs.Defaults = spec
			return jobAdd(spec)
		case jTemplateSave:
			name := editText(jobView.name)
			if name == "" {
				return errors.New("请在模板列表右侧填写名称。")
			}
			spec.Source = ""
			spec.Destination = ""
			jobs.Templates = slices.DeleteFunc(jobs.Templates, func(t jobTemplate) bool { return strings.EqualFold(t.Name, name) })
			jobs.Templates = append(jobs.Templates, jobTemplate{name, spec})
			resetJobMenus()
			setSelection(jobView.templates, len(jobs.Templates))
			jobs.notice = "模板已保存"
		case jWatch:
			if jobs.Daily != nil && catKey(jobs.Daily.Spec.Source) == catKey(spec.Source) {
				return errors.New("同一来源不能同时监听和定时甄选。")
			}
			if spec.aiEnabled() && !aiModelReady("clip") {
				return errors.New(pickModelMissing)
			}
			spec.Auto = true
			spec.Kind = jobCuration
			spec.Full = false
			if err := spec.validate(); err != nil {
				return err
			}
			jobs.Watches = slices.DeleteFunc(jobs.Watches, func(t jobSpec) bool { return strings.EqualFold(t.Source, spec.Source) })
			jobs.Watches = append(jobs.Watches, spec)
			jobs.resetWatch()
			resetJobMenus()
			setSelection(jobView.watches, len(jobs.Watches)-1)
			jobs.notice = "已启用增量监听"
			if err := jobs.save(); err != nil {
				return err
			}
			return jobAdd(spec)
		}
		return jobs.save()
	case jInclude, jExclude:
		r, ok := selectedRecord()
		if !ok {
			return errors.New("请选择待复核图片。")
		}
		err := revisePick(j, r, action == jInclude)
		return errors.Join(err, showJobReport())
	case jLevel:
		if level := selected(jobView.level); level > 0 && level < len(pickFloors) {
			setText(jobView.cutoff, fmt.Sprint(pickFloors[level]))
			setTick(jobView.review, true)
			setTick(jobView.best, true)
		}
	case jPurpose:
		applyPurpose(selected(jobView.purpose))
	case jAIPick:
		setSelection(jobView.purpose, 0)
		mode := selected(jobView.ai)
		if mode == pickStudio {
			studioPreset()
			break
		}
		switchPickMode(true)
		if mode == pickPortrait || mode == pickPersonal {
			setSelection(jobView.level, 0)
			setText(jobView.cutoff, "55")
			setTick(jobView.review, true)
			setTick(jobView.best, true)
		}
	case jModelPick:
		return openGalleryAI()
	case jSavePick:
		if j != nil && j.Spec.Pipeline != nil && j.Spec.Approval == "" {
			return errors.New("请在 AI 审核台选择保留并确认发布。")
		}
		if j == nil || j.Finished.IsZero() {
			return errors.New("请选择已结束的任务。")
		}
		if !jobsConfirm(tr("将本次入选的全部图片保存为虚拟相册？图库外的图片绑定目录后可见。")) {
			return nil
		}
		return jobs.startAlbum(j)
	case jDefaults:
		setSelection(jobView.purpose, 0)
		setSelection(jobView.level, 0)
		switchPickMode(true)
		setText(jobView.cutoff, "60")
	case jUnwatch:
		i := selected(jobView.watches)
		if i >= len(jobs.Watches) {
			return nil
		}
		jobs.Watches = slices.Delete(jobs.Watches, i, i+1)
		jobs.resetWatch()
		resetJobMenus()
		jobs.notice = "已停止监听，现有任务继续运行"
		return jobs.save()
	case jWatchList:
		i := selected(jobView.watches)
		if i < len(jobs.Watches) {
			loadJobSpec(jobs.Watches[i])
		}
	case jTemplate, jTemplateDelete:
		i := selected(jobView.templates) - 1
		if i < 0 || i >= len(jobs.Templates) {
			loadJobSpec(jobs.Defaults)
			setText(jobView.name, "")
			return nil
		}
		if action == jTemplateDelete {
			jobs.Templates = slices.Delete(jobs.Templates, i, i+1)
			resetJobMenus()
			return jobs.save()
		}
		loadJobSpec(jobs.Templates[i].Spec)
		setText(jobView.name, jobs.Templates[i].Name)
	case jSource:
		jobReportDetail()
	case jPrevious, jNext, jFilter:
		if action == jPrevious {
			jobView.offset--
		} else if action == jNext {
			jobView.offset++
		} else {
			jobView.offset = 0
		}
		return showJobReport()
	case jPreview:
		if _, ok := selectedRecord(); ok {
			return pageSequence(len(jobView.records), jobSelection(jobView.report), func(i int) string { return jobView.records[i].Source.Path }).open(catFullScreen(), nil)
		}
	case jReport:
		if j != nil {
			return exportJob(j)
		}
	case jApprove, jApproveAll:
		if j == nil || j.Finished.IsZero() {
			return errors.New("请等待甄选任务结束再复核。")
		}
		if j.Spec.Pipeline != nil {
			only := ""
			if action == jApprove {
				r, ok := selectedRecord()
				if !ok || r.Reason != resultReview {
					return errors.New("请选择待复核图片。")
				}
				only = r.Source.Path
			}
			id := j.ID
			if !jobsConfirm(publishPrompt(j, only != "", false)) {
				return nil
			}
			return approvePick(jobs.find(id), only)
		}
		spec := j.Spec
		spec.Virtual = false
		spec.Auto, spec.Daily = false, false
		spec.Approval = j.ID
		spec.Retry = ""
		spec.Destination = curatedDir(current.Directories)
		if action == jApprove {
			r, ok := selectedRecord()
			if !ok || r.Reason != resultReview {
				return errors.New("请选择待复核图片。")
			}
			if j.Spec.Virtual && !jobsConfirm("此任务原本只建立虚拟相册。现在复制所选文件到甄选目录？") {
				return nil
			}
			spec.Only = r.Source.Path
		} else if j.Stats.Review == 0 || !jobsConfirm(fmt.Sprintf(tr("复制本次任务全部 %d 张待复核图片到 %s？"), j.Stats.Review, spec.Destination)) {
			return nil
		}
		return jobAdd(spec)
	}
	return nil
}
func jobsProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case 0x135, 0x138:
		return formBackground(w)
	case 0x2b:
		if w == 6599 {
			d := *(**drawItem)(unsafe.Pointer(&l))
			box(d.DC, d.Bounds, pale, pale, 3)
			if j := jobs.find(jobView.key); j != nil && j.Stats.Total > 0 {
				r := d.Bounds
				r.Right = int32(int(r.Right) * j.Stats.Scanned / j.Stats.Total)
				if r.Right > 0 {
					box(d.DC, r, teal, teal, 3)
				}
			}
			return 1
		}
		return drawControl(l)
	case wmCommand:
		if jobsUI.window != h || privateMode() {
			return 0
		}
		action, event := w&0xffff, w>>16
		if action == 0 {
			return 0
		}
		if event == 2 && action == jSource {
			action = jPreview
			event = 0
		}
		if event == 2 && action == jHistory {
			action = jDetails
			event = 0
		}
		if event == 0 || event == 1 {
			if err := jobsAction(action); err != nil {
				popupText(h, localizedJobMessage(err.Error()))
			}
			refreshJobs()
		}
	case wmDestroy:
		jobsUI.window = 0
		jobView.records = nil
		jobView.items = nil
		jobView.ids = nil
	default:
		v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
		return v
	}
	return 0
}
