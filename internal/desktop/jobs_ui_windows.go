package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

const (
	jobsClass  = "WallpaperFlowJobs"
	jobsWidth  = 778
	jobsHeight = 594
	jQueue     = 6400 + iota
	jNew
	jDetails
	jPause
	jCancel
	jPriority
	jRetry
	jHistory
	jClean
	jIndexPause
	jIndexStop
	jIndexRun
	jSpeed
	jChoose
	jRun
	jTemplateSave
	jTemplateDelete
	jTemplate
	jWatch
	jUnwatch
	jWatchList
	jFilter
	jPrevious
	jNext
	jPreview
	jApprove
	jApproveAll
	jReport
	jSource
	jDefaults
	jRepeat
	jDuplicate
	jAIPick
	jModelPick
	jSavePick
	jLevel
	jInclude
	jExclude
	jDailySave
	jDailyLoad
	jDailyClear
	jRejudge
	jPickRules
	jPickReview
	jPurpose
)

var jobView struct {
	purpose                                                                     uintptr
	pickHint                                                                    uintptr
	target                                                                      uintptr
	targets                                                                     []renderSize
	clock, dailyVirtual, dailyInfo, seriesN                                     uintptr
	breakdown                                                                   uintptr
	virtual                                                                     uintptr
	level, maxPicks, series                                                     uintptr
	ai, aiHelp                                                                  uintptr
	criteria                                                                    [7]uintptr
	aiSelected                                                                  bool
	revision                                                                    uint64
	groups                                                                      [3][]uintptr
	page                                                                        int
	key                                                                         string
	list, summary, info, notice, index, bar, speed, indexToggle, pause          uintptr
	ids                                                                         []string
	items                                                                       []string
	src, kind, rule, mode, cutoff, best, review, flat, name, templates, watches uintptr
	weights                                                                     [7]uintptr
	report, filter, heading, pageLabel, detail                                  uintptr
	records                                                                     []jobRecord
	offset                                                                      int
}

func showJobs() error {
	if jobsUI.window == 0 {
		if !jobsUI.registered {
			if err := register(jobsClass, jobsProc, whiteBrush); err != nil {
				return err
			}
			jobsUI.registered = true
		}
		h, err := centered(jobsClass, "拾景 · 任务中心", jobsWidth, jobsHeight, 0x02c80000)
		if err != nil {
			return err
		}
		setupJobs(h)
	}
	refreshJobs()
	displayForm(jobsUI.window)
	return nil
}

func setupJobs(h uintptr) {
	jobsUI.window = h
	for i := range jobView.groups {
		jobView.groups[i] = nil
	}
	jobView.items = nil
	jobView.ids = nil
	jobView.key = ""
	jobView.records = nil
	page := -1
	makeControl := func(class, caption string, flags uintptr, x, y, w, height int32, id uintptr) uintptr {
		c := formControl(h, class, caption, flags, x, y, w, height, id)
		if page >= 0 {
			jobView.groups[page] = append(jobView.groups[page], c)
		}
		return c
	}
	label := func(s string, x, y, w int32) uintptr { return makeControl("STATIC", s, 0x4080, x, y, w, 24, 0) }
	head := func(s string, x, y, w int32) uintptr { c := label(s, x, y, w); send(c, 0x30, boldFont, 1); return c }
	btn := func(id uintptr, s string, x, y, w int32) uintptr {
		return makeControl("BUTTON", s, 0x1000b, x, y, w, 34, id)
	}
	combo := func(id uintptr, items []string, x, y, w int32) uintptr {
		c := formCombo(h, x, y, w, items, id)
		jobView.groups[page] = append(jobView.groups[page], c)
		return c
	}
	check := func(s string, x, y, w int32) uintptr { return makeControl("BUTTON", s, 0x10003, x, y, w, 27, 0) }
	edit := func(x, y, w int32) uintptr { return makeControl("EDIT", "", 0x810080, x, y, w, 29, 0) }
	list := func(id uintptr, x, y, w, height int32) uintptr {
		return makeControl("LISTBOX", "", 0xa10101, x, y, w, height, id)
	}
	btn(jQueue, "任务与进度", 22, 16, 128)
	btn(jNew, "新建任务", 159, 16, 116)
	btn(jDetails, "查看报告", 284, 16, 115)
	jobView.notice = label("", 415, 23, 343)
	page = 0
	head("后台队列与历史", 22, 72, 158)
	btn(jPickRules, "甄选规则", 188, 64, 124)
	btn(jPickReview, "AI 审核台", 322, 64, 131)
	label("资源使用", 474, 72, 80)
	jobView.speed = combo(jSpeed, []string{"标准", "均衡 · 24 MB/s", "节能 · 6 MB/s"}, 564, 68, 192)
	setSelection(jobView.speed, jobs.Limit)
	jobView.list = list(jHistory, 22, 105, 734, 154)
	jobView.summary = head("", 22, 273, 734)
	jobView.info = label("", 22, 305, 734)
	jobView.bar = makeControl("STATIC", "", 0x0d, 22, 337, 734, 8, 6599)
	jobView.pause = btn(jPause, "暂停", 22, 361, 92)
	btn(jCancel, "取消任务", 123, 361, 110)
	btn(jPriority, "优先执行", 242, 361, 110)
	btn(jRetry, "仅重试失败", 361, 361, 126)
	btn(jRepeat, "再次运行", 496, 361, 112)
	btn(jClean, "清理记录", 617, 361, 139)
	head("图库索引", 22, 428, 132)
	jobView.index = label("", 155, 428, 601)
	jobView.indexToggle = btn(jIndexPause, "暂停索引", 22, 462, 130)
	btn(jIndexStop, "取消索引", 163, 462, 130)
	btn(jIndexRun, "重新扫描", 304, 462, 130)
	btn(jDuplicate, "管理重复图片", 445, 462, 154)
	btn(jRejudge, "按审美重评", 611, 462, 145)
	makeControl("STATIC", "关闭任务中心不会中断处理。退出程序会保存进度，下次启动自动继续。\r\n排队任务按顺序执行，手动暂停的任务需点“继续”。", 0x80, 22, 521, 734, 56, 0)
	page = 1
	head("选择文件夹", 22, 70, 146)
	jobView.ai = combo(jAIPick, pickModes, 186, 65, 199)
	jobView.aiHelp = label("", 394, 70, 234)
	btn(jModelPick, "AI 模型", 638, 61, 118)
	jobView.src = edit(22, 101, 614)
	btn(jChoose, "浏览…", 647, 98, 109)
	jobView.kind = combo(0, []string{jobCuration, jobQuality, jobDuplicates}, 22, 150, 159)
	jobView.mode = combo(0, []string{"增量", "全量"}, 193, 150, 112)
	jobView.rule = combo(0, []string{"推荐", "严格", "宽松"}, 317, 150, 112)
	label("最低分", 465, 154, 70)
	jobView.cutoff = edit(537, 150, 70)
	btn(jDefaults, "恢复权重", 619, 146, 137)
	jobView.flat = check("跳过近纯色", 22, 193, 158)
	jobView.best = check("相似组优先最高分", 193, 193, 219)
	jobView.review = check("先复核，再复制", 421, 193, 156)
	jobView.virtual = check("仅建虚拟相册", 590, 193, 166)
	label("甄选强度", 22, 235, 90)
	jobView.level = combo(jLevel, pickLevels, 117, 231, 120)
	label("上限（0 不限）", 250, 235, 127)
	jobView.maxPicks = edit(382, 231, 85)
	jobView.series = check("同系列保留前", 482, 231, 164)
	jobView.seriesN = edit(649, 231, 61)
	label("张", 718, 235, 38)
	for i, name := range qualityCriteria {
		x := int32(22 + i*106)
		jobView.criteria[i] = label(name, x, 269, 104)
		jobView.weights[i] = edit(x, 296, 91)
	}
	jobView.templates = combo(jTemplate, []string{"默认规则"}, 22, 349, 194)
	jobView.name = edit(227, 349, 198)
	btn(jTemplateSave, "保存为模板", 436, 346, 150)
	btn(jTemplateDelete, "删除模板", 598, 346, 158)
	head("监听目录", 22, 405, 109)
	jobView.watches = combo(jWatchList, nil, 137, 401, 335)
	btn(jWatch, "启用监听", 484, 397, 132)
	btn(jUnwatch, "停止监听", 627, 397, 129)
	head("每日计划", 22, 458, 109)
	jobView.clock = edit(137, 452, 80)
	jobView.dailyVirtual = check("默认仅建相册", 228, 452, 150)
	btn(jDailySave, "保存计划", 382, 449, 116)
	btn(jDailyLoad, "读取计划", 510, 449, 116)
	btn(jDailyClear, "清除计划", 638, 449, 118)
	jobView.dailyInfo = label("", 22, 503, 226)
	head("适配屏幕", 260, 503, 80)
	jobView.target = combo(0, nil, 346, 496, 202)
	jobView.pickHint = label("计划按本机时间增量甄选，错过后启动补跑一次。", 22, 535, 530)
	jobView.purpose = combo(jPurpose, pickPurposeNames(), 562, 496, 194)
	setSelection(jobView.purpose, 0)
	showDailyPlan()
	btn(jRun, "加入任务队列", 565, 530, 191)
	page = 2
	jobView.heading = head("", 22, 70, 734)
	jobView.filter = combo(jFilter, []string{"全部", resultReview, resultFailure, resultCopy, resultDuplicate, resultReject, resultWeak, "已分析", resultAccepted}, 22, 106, 191)
	btn(jPrevious, "上一页", 225, 101, 106)
	btn(jNext, "下一页", 341, 101, 106)
	jobView.pageLabel = label("", 460, 110, 167)
	btn(jReport, "导出明细", 641, 101, 115)
	jobView.report = list(jSource, 22, 154, 734, 210)
	jobView.detail = makeControl("EDIT", "", 0xa10844, 22, 375, 734, 115, 0)
	btn(jPreview, "全屏预览", 22, 512, 107)
	btn(jInclude, "补选", 137, 512, 77)
	btn(jExclude, "去选", 222, 512, 77)
	btn(jApprove, "通过所选", 307, 512, 115)
	btn(jApproveAll, "通过全部待复核", 430, 512, 162)
	btn(jSavePick, "保存虚拟相册", 600, 512, 156)
	jobView.breakdown = label("", 22, 558, 734)
	loadJobSpec(jobs.Defaults)
	resetJobMenus()
	jobPage(0)
}
func jobPage(n int) {
	jobView.page = n
	for i, g := range jobView.groups {
		visible := uintptr(0)
		if i == n {
			visible = 5
		}
		for _, h := range g {
			user.NewProc("ShowWindow").Call(h, visible)
		}
	}
	refreshJobs()
}
func resetJobMenus() {
	names := []string{tr("默认规则")}
	for _, t := range jobs.Templates {
		names = append(names, t.Name)
	}
	setRawChoices(jobView.templates, names)
	names = nil
	for _, s := range jobs.Watches {
		names = append(names, s.Source)
	}
	if len(names) == 0 {
		names = []string{tr("未设置监听")}
	}
	setRawChoices(jobView.watches, names)
}
func loadJobSpec(spec jobSpec) {
	setSelection(jobView.purpose, 0)
	setSelection(jobView.ai, spec.AI)
	showPickTargets(spec)
	setSelection(jobView.level, spec.Selectivity)
	setTick(jobView.series, spec.Series)
	setText(jobView.seriesN, strconv.Itoa(spec.seriesLimit()))
	setText(jobView.maxPicks, strconv.Itoa(spec.MaxPicks))
	switchPickMode(false)
	if spec.Source != "" {
		setText(jobView.src, spec.Source)
	} else if editText(jobView.src) == "" && len(current.Directories) > 0 {
		setText(jobView.src, current.Directories[0])
	}
	setSelection(jobView.kind, slices.Index([]string{jobCuration, jobQuality, jobDuplicates}, spec.Kind))
	setSelection(jobView.rule, spec.Rule)
	setSelection(jobView.mode, 0)
	if spec.Full {
		setSelection(jobView.mode, 1)
	}
	setTick(jobView.flat, spec.SkipFlat)
	setTick(jobView.best, spec.Quality.Best)
	setTick(jobView.review, spec.Quality.Review && !spec.Virtual)
	setTick(jobView.virtual, spec.Virtual)
	setText(jobView.cutoff, strconv.Itoa(spec.Quality.Minimum))
	for i, h := range jobView.weights {
		setText(h, strconv.Itoa(spec.Quality.Weights[i]))
	}
}
func readJobSpec() (jobSpec, error) { return readOutputSpec(false) }
func readOutputSpec(albumOnly bool) (jobSpec, error) {
	spec := jobSpec{AI: selected(jobView.ai), Source: strings.Trim(editText(jobView.src), "\""), Destination: curatedDir(current.Directories), Full: selected(jobView.mode) == 1, SkipFlat: ticked(jobView.flat), Rule: selected(jobView.rule), Kind: []string{jobCuration, jobQuality, jobDuplicates}[selected(jobView.kind)]}
	if i := selected(jobView.target); i > 0 && i < len(jobView.targets) {
		spec.ScreenW, spec.ScreenH = jobView.targets[i].w, jobView.targets[i].h
	}
	spec.Quality.Best = ticked(jobView.best)
	spec.Virtual = albumOnly || ticked(jobView.virtual)
	spec.Quality.Review = ticked(jobView.review) || spec.Virtual
	var err error
	spec.Selectivity = selected(jobView.level)
	spec.Series = ticked(jobView.series)
	if spec.Series {
		n, e := strconv.Atoi(editText(jobView.seriesN))
		if e != nil || n < 1 || n > 99 {
			return spec, errors.New("每个系列保留 1 至 99 张。")
		}
		if n > 1 {
			spec.SeriesN = n
		}
	}
	spec.MaxPicks, err = strconv.Atoi(editText(jobView.maxPicks))
	if err != nil {
		return spec, errors.New("请核对甄选强度和数量上限（0–1000000）。")
	}
	spec.Quality.Minimum, err = strconv.Atoi(editText(jobView.cutoff))
	if err != nil {
		return spec, errors.New("请填写最低分。")
	}
	for i, h := range jobView.weights {
		spec.Quality.Weights[i], err = strconv.Atoi(editText(h))
		if err != nil {
			criteria := qualityCriteria
			if spec.aiEnabled() {
				criteria = pickCriteria
			}
			if spec.AI == pickStudio {
				criteria = studioCriteria
			}
			return spec, fmt.Errorf(tr("请填写%s权重。"), tr(criteria[i]))
		}
	}
	return spec, spec.validate()
}
func jobListSet(h uintptr, lines []string, n int) {
	send(h, 0xb, 0, 0)
	send(h, 0x184, 0, 0)
	for _, s := range lines {
		user.NewProc("SendMessageW").Call(h, 0x180, 0, uintptr(unsafe.Pointer(wide(s))))
	}
	if n >= 0 {
		send(h, 0x186, uintptr(n), 0)
	}
	send(h, 0xb, 1, 0)
	user.NewProc("InvalidateRect").Call(h, 0, 1)
}
func jobSelection(h uintptr) int { return int(int32(send(h, 0x188, 0, 0))) }
func refreshJobs() {
	if jobsUI.window == 0 {
		return
	}
	if notice := localizedJobNotice(jobs.notice); editText(jobView.notice) != notice {
		setText(jobView.notice, notice)
	}
	if jobView.page != 0 {
		if jobView.page == 1 && selected(jobView.ai) != pickOff {
			refreshPickHelp()
		}
		return
	}
	if jobView.revision != jobs.revision || jobView.items == nil {
		jobView.revision = jobs.revision
		var lines, ids []string
		add := func(j diskJob) {
			lines = append(lines, fmt.Sprintf("%s    %s    %s    %s", j.Created.Format("01-02 15:04"), tr(j.State), j.Spec.title(), filepath.Base(j.Spec.Source)))
			ids = append(ids, j.ID)
		}
		for _, j := range jobs.List {
			if j.Finished.IsZero() {
				add(j)
			}
		}
		for i := len(jobs.List) - 1; i >= 0; i-- {
			j := jobs.List[i]
			if !j.Finished.IsZero() {
				add(j)
			}
		}
		if !slices.Equal(lines, jobView.items) || !slices.Equal(ids, jobView.ids) {
			jobView.items = lines
			jobView.ids = ids
			n := max(0, slices.Index(ids, jobView.key))
			jobListSet(jobView.list, lines, n)
			if n < len(ids) {
				jobView.key = ids[n]
			} else {
				jobView.key = ""
			}
		}
	}
	j := jobs.find(jobView.key)
	title, info := tr("暂无任务"), tr("点击“新建任务”选择来源和评分规则。")
	pause := "暂停"
	if j != nil {
		s := j.Stats
		title = fmt.Sprintf(tr("%s · %s   %d / %d    新增 %d   复用 %d   重复 %d   失败 %d"), tr(j.Spec.Kind), tr(j.State), s.Scanned, s.Total, s.Copied, s.Skipped, s.Duplicate, s.Failed)
		info = fmt.Sprintf(tr("待复核 %d   未入选 %d    %s"), s.Review, s.Rejected, j.Spec.Source)
		if j.State == jobPaused {
			pause = "继续"
		}
		if w := jobs.worker; w != nil && w.id == j.ID && s.Scanned > 0 && s.Total > s.Scanned {
			left := time.Since(w.start) * time.Duration(s.Total-s.Scanned) / time.Duration(s.Scanned)
			info = fmt.Sprintf(tr("预计剩余 %s   %s"), left.Round(time.Second), info)
		}
		if s.Message != "" {
			info = localizedJobMessage(s.Message)
		}
	}
	setText(jobView.summary, title)
	setText(jobView.info, info)
	setText(jobView.pause, pause)
	user.NewProc("InvalidateRect").Call(jobView.bar, 0, 1)
	_, _, paused := catalogTaskStatus()
	label := "暂停索引"
	if paused {
		label = "继续索引"
	}
	setText(jobView.indexToggle, label)
	setText(jobView.index, galleryIndexProgress(catalogProgress()))
}
func showJobReport() error {
	j := jobs.find(jobView.key)
	if j == nil {
		return errors.New("请先在队列中选择记录。")
	}
	d, err := openJobData(jobs.base)
	if err != nil {
		return err
	}
	defer d.close()
	where := " WHERE job=?"
	args := []string{j.ID}
	if i := selected(jobView.filter); i > 0 {
		where += " AND reason=?"
		args = append(args, []string{"", resultReview, resultFailure, resultCopy, resultDuplicate, resultReject, resultWeak, "已分析", resultAccepted}[i])
	}
	count := 0
	if err = d.query("SELECT COUNT(*) FROM reports"+where, func(v string) { count, _ = strconv.Atoi(v) }, args...); err != nil {
		return err
	}
	const pageSize = 100
	jobView.offset = max(0, min(jobView.offset, (count-1)/pageSize))
	jobView.records = nil
	var lines []string
	order := "path"
	if j.Spec.AI != 0 {
		order = "CASE WHEN reason IN (?,?,?,?) THEN 0 ELSE 1 END,score DESC,path"
		args = append(args, resultReview, resultCopy, resultDuplicate, "已分析")
	}
	err = d.query("SELECT record FROM reports"+where+" ORDER BY "+order+" LIMIT 100 OFFSET ?", func(row string) {
		var r jobRecord
		if json.Unmarshal([]byte(row), &r) != nil {
			return
		}
		if vaultHidden(r.Source.Path) || vaultHidden(r.Target.Path) || sensitivePending(r.Digest) {
			return
		}
		jobView.records = append(jobView.records, r)
		score := "—"
		if r.AI != nil {
			score = fmt.Sprintf(tr("%s  %d 分"), aiGrade(r.AI.Score), r.AI.Score)
		} else if r.Width > 0 && j.Spec.AI == 0 {
			score = fmt.Sprintf(tr("%s  %d 分"), qualityGrade(r.Quality.Score), r.Quality.Score)
		}
		lines = append(lines, fmt.Sprintf("%s     %s     %s", tr(r.Reason), score, filepath.Base(r.Source.Path)))
	}, append(args, strconv.Itoa(jobView.offset*pageSize))...)
	if err != nil {
		return err
	}
	setText(jobView.pageLabel, fmt.Sprintf(tr("%d / %d   共 %d 项"), jobView.offset+1, max(1, (count+pageSize-1)/pageSize), count))
	heading := tr(j.Spec.Kind) + " · " + tr(j.State)
	if j.Spec.AI == pickStudio {
		heading = tr("智能甄选 4.0") + " · " + tr(j.State)
	}
	if j.Spec.ScreenW > 0 {
		heading += fmt.Sprintf("  ·  %d × %d", j.Spec.ScreenW, j.Spec.ScreenH)
	}
	setText(jobView.heading, heading+"    "+j.Spec.Source)
	setText(jobView.breakdown, j.reportSummary())
	jobListSet(jobView.report, lines, 0)
	jobReportDetail()
	jobPage(2)
	return nil
}
func selectedRecord() (jobRecord, bool) {
	n := jobSelection(jobView.report)
	if n < 0 || n >= len(jobView.records) {
		return jobRecord{}, false
	}
	return jobView.records[n], true
}
func jobReportDetail() {
	r, ok := selectedRecord()
	if !ok {
		setText(jobView.detail, tr("当前筛选条件下没有记录。"))
		return
	}
	lines := []string{r.Source.Path, tr(r.Reason) + "  " + localizedJobMessage(r.Error) + "  " + localizedJobNotes(r.Quality.Notes)}
	if r.ReviewHint != "" {
		lines = append(lines, r.ReviewHint)
	}
	if r.Verdict != "" {
		lines = append(lines, "审核 · "+r.Verdict)
	}
	if r.AI != nil {
		lines = append(lines, r.AI.explanation()...)
	} else if r.Width > 0 {
		var parts []string
		for i, v := range r.Quality.Parts {
			parts = append(parts, fmt.Sprintf("%s %d", tr(qualityCriteria[i]), v))
		}
		lines = append(lines, strings.Join(parts, "   "))
	}
	if r.Target.Path != "" {
		lines = append(lines, tr("副本")+"  "+r.Target.Path)
	}
	if r.Similar != "" {
		lines = append(lines, tr("优选")+"  "+r.Similar)
	}
	lines = append(lines, "SHA-256  "+r.Digest)
	setText(jobView.detail, strings.Join(lines, "\r\n"))
}
func exportJob(j *diskJob) error { return exportJobFrom(jobsUI.window, j) }
func exportJobFrom(owner uintptr, j *diskJob) error {
	if j.Finished.IsZero() {
		return errors.New("请等待任务结束再导出完整报告。")
	}
	id := j.ID
	path, err := chooseLocalFile(owner, "export", "")
	if err != nil || path == "" {
		return err
	}
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		return errors.New("请指定 JSON 文件。")
	}
	if privateMode() {
		return nil
	}
	if !privacyLocalPath(path) || vaultLocked() {
		return errLocalOnly
	}
	if strings.EqualFold(filepath.Dir(path), jobs.base) {
		return errors.New("请将报告保存到程序数据目录之外。")
	}
	return jobs.startMaintenance(id, path)
}

type jobMaintenance struct {
	album    string
	paths    []string
	id, path string
	done     chan struct{}
	cancel   context.CancelFunc
	err      error
}

func (m *jobsState) startMaintenance(id, path string) error {
	if m.maintenance != nil {
		return errors.New("正在处理上一份报告，请稍候。")
	}
	if j := m.find(id); j == nil || j.Finished.IsZero() {
		return errors.New("请选择已结束的任务。")
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &jobMaintenance{id: id, path: path, cancel: cancel, done: make(chan struct{})}
	m.maintenance = w
	m.notice = "正在后台处理报告…"
	base := m.base
	go func() {
		defer close(w.done)
		w.err = manageJobReport(ctx, base, id, path)
	}()
	return nil
}
func (m *jobsState) finishMaintenance() {
	w := m.maintenance
	if w == nil {
		return
	}
	select {
	case <-w.done:
	default:
		return
	}
	w.cancel()
	m.maintenance = nil
	if w.err != nil {
		m.notice = "报告处理失败 · " + w.err.Error()
		return
	}
	if w.album != "" {
		if privateMode() || !m.live {
			return
		}
		if err := aiSaveAlbum(w.album, w.paths, false); err != nil {
			m.notice = err.Error()
		} else {
			m.notice = "已保存虚拟相册"
		}
		return
	}
	if w.path != "" {
		m.notice = "报告已导出"
		return
	}
	m.List = slices.DeleteFunc(m.List, func(item diskJob) bool { return item.ID == w.id })
	m.notice = "已清理任务记录"
	_ = m.save()
}
func manageJobReport(ctx context.Context, base, id, path string) error {
	d, err := openJobData(base)
	if err != nil {
		return err
	}
	defer d.close()
	if err = ctx.Err(); err != nil {
		return err
	}
	if path == "" {
		return d.query("DELETE FROM reports WHERE job=?", nil, id)
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".report-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	buf := bufio.NewWriterSize(file, 64*1024)
	_, err = buf.WriteString("[\n")
	sep := ""
	last := ""
	for err == nil {
		count := 0
		readErr := d.query("SELECT record FROM reports WHERE job=? AND path>? ORDER BY path LIMIT 256", func(row string) {
			if err != nil {
				return
			}
			if err = ctx.Err(); err != nil {
				return
			}
			var item jobRecord
			if e := json.Unmarshal([]byte(row), &item); e != nil {
				err = e
				return
			}
			if !vaultHidden(item.Source.Path) && !vaultHidden(item.Target.Path) && !sensitivePending(item.Digest) {
				_, err = buf.WriteString(sep + row)
				sep = ",\n"
			}
			count++
			if count == 256 && err == nil {
				var r jobRecord
				err = json.Unmarshal([]byte(row), &r)
				next := catKey(r.Source.Path)
				if d.pathOrder(next) <= d.pathOrder(last) {
					err = errors.New("任务明细排序异常")
				}
				last = next
			}
		}, id, last)
		if err == nil {
			err = readErr
		}
		if count < 256 {
			break
		}
	}
	if err == nil {
		_, err = buf.WriteString("\n]\n")
	}
	if err == nil {
		err = buf.Flush()
	}
	if e := file.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}
