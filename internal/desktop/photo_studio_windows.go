package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"
	"unsafe"

	"photo-rotator/internal/photolab"
)

const (
	idPhotoStudio = 13961 + iota
	idPhotoGrid
	idPhotoLight
	idPhotoData
	idPhotoProfile
	idPhotoNotes
	idPhotoDiff
	idPhotoPlan
	idPhotoGear
	idPhotoSim
	idPhotoChat
	idPhotoDaily
	psPick
	psPrev
	psNext
	psOpen
	psLearn
	psSave
	psEdit
	psDone
	psTask
	psList
	psNoted
	psWallpaper
	psCompare
	psLike
	psAll
	psPause
	psGroup
	psExamples
	psGroupPrev
	psGroupNext
	psAlphaDown
	psAlphaUp
	psReset
	psCrop
	psSmaller
	psLarger
	psOriginal
	psProfileNext
	psClear
	psInsight
	psPortrait
	psDailyToggle
	psPlanStart
	psLayers = psPlanStart + 7
)
const (
	studyW     = 960
	studyH     = 604
	studyClass = "WallpaperFlowPhotoStudio"
	studyTick  = 14302
)

var studyLayers = []string{"三分线", "黄金分割", "重心热图", "主体轮廓", "色彩区域", "明暗分布", "空间层次", "引导线", "亮区方向"}
var studyModes = []string{"原始画幅", "三分取景", "居中取景", "电影 2.39:1", "人像 4:5", "桌面裁剪"}
var photoStudioRegistered bool
var photoStudio *studyUI

type studyShot struct {
	path    string
	ready   bool
	rec     photoRecord
	preview *studyImage
	pending <-chan *studyImage
}
type studyUI struct {
	delivery18              *proofJob18
	layout                  layout15
	board                   board13
	shoot                   shootPanel110
	inspect                 *studyInspection
	inspiration             inspirationPanel
	proofMode               int
	research95              researchState95
	mentor                  mentorPanel
	h, tab                  uintptr
	controls                map[uintptr]uintptr
	pages                   map[uintptr]uintptr
	book                    studyBook
	choices, list, examples []string
	shot, other             studyShot
	status                  photoProgress
	report                  photoReport
	group                   string
	statPage, exampleIndex  int
	rows                    []photoStat
	notice                  string
	waiting                 uintptr
	layers                  uint32
	opacity                 int
	crop                    studyCrop
	dragging                bool
	anchor                  point
	frame                   rect
	lesson                  int
	requested               int
	insight                 int
	portrait                <-chan string
	lighting                string
	dirty, binding          bool
	edited                  time.Time
}

func photoStudioWindow() uintptr {
	if photoStudio != nil {
		return photoStudio.h
	}
	return 0
}
func closePhotoStudio() {
	if h := photoStudioWindow(); h != 0 {
		user.NewProc("DestroyWindow").Call(h)
	}
}
func photoStudioPrivate() {
	closeCullingStudio()
	closePhotoCoach()
	closePhotoStudio()
	photoLibraryClose()
}
func openPhotoStudio(path string, action uintptr) error {
	return openStudioSequence(path, action, viewerSequence{})
}
func openStudioSequence(path string, action uintptr, source viewerSequence) error {
	if privateMode() {
		return nil
	}
	if !vaultGalleryAllowed() {
		return vaultGalleryPrompt()
	}
	if path != "" && !studyAllowed(path) {
		return errLocalOnly
	}
	if !photoStudioRegistered {
		if err := register(studyClass, studyProc, whiteBrush); err != nil {
			return err
		}
		photoStudioRegistered = true
	}
	u := photoStudio
	if u == nil {
		book, err := readStudies()
		if err != nil {
			return errors.New("无法读取摄影笔记，原文件已保留。")
		}
		h, err := centered(studyClass, tr("拾景 · 摄影工作台"), studyW, studyH, 0x02cf0000)
		if err != nil {
			return err
		}
		u = setupStudy(h, book)
	} else if err := u.flush(); err != nil {
		return err
	}
	paths := source.studyContext(path)
	// A tool change belongs to the photo already under review.
	if path == "" && action != idPhotoStudio && u.shot.path != "" && studyAllowed(u.shot.path) {
		path = u.shot.path
		paths = u.list
	}
	u.choices = studySelections()
	if path == "" {
		path = flowPath(flowSlot())
		if !studyAllowed(path) {
			path = u.shot.path
		}
	}
	if path == "" && len(u.choices) > 0 {
		path = u.book.daily(time.Now(), u.choices, "")
	}
	if len(paths) == 0 {
		paths = u.choices
	}
	u.chooseList(paths, path)
	if path == "" || path != u.shot.path || !u.shot.valid() {
		u.load(path)
	} else {
		u.bindState()
	}
	displayForm(u.h)
	if action == idPhotoDaily || action >= idPhotoGear && action <= idPhotoChat {
		return u.action(action)
	}
	u.page(action)
	return nil
}
func setupStudy(h uintptr, book studyBook) *studyUI {
	u := &studyUI{h: h, book: book, controls: map[uintptr]uintptr{}, pages: map[uintptr]uintptr{}, opacity: 75, layers: 0, group: "构图"}
	photoStudio = u
	setWindowIcons(h)
	themeFrame(h)
	btn := func(id, tab uintptr, text string, x, y, w int32) {
		u.controls[id] = formControl(h, "BUTTON", tr(text), 0x1000b, x, y, w, 34, id)
		u.pages[id] = tab
	}
	combo := func(id, tab uintptr, x, y, w int32, opts []string) {
		u.controls[id] = formCombo(h, x, y, w, opts, id)
		u.pages[id] = tab
	}
	combo(psPick, 0, 203, 21, 218, nil)
	btn(idPhotoChat, 0, "问这张照片", 429, 16, 131)
	for i, title := range []string{"复拍方案", "现场与后期", "作业点评", "选择作业", "保存到笔记"} {
		btn(psRetake+uintptr(i), psMentor, title, 30+int32(i)*113, 115, 107)
	}
	u.setupShoot110(btn)
	combo(psGenre, psMentor, 713, 119, 211, []string{"人像与主体", "风光与静物"})
	btn(psPrev, 0, "‹", 569, 16, 38)
	btn(psNext, 0, "›", 611, 16, 38)
	btn(psOpen, 0, "选择照片", 657, 16, 92)
	btn(psOriginal, 0, "全屏评分", 756, 16, 104)
	btn(psInspect, 0, "沉浸", 867, 16, 73)
	for i, t := range []struct {
		id    uintptr
		title string
	}{{psInspire, "灵感"}, {workCull, "选片"}, {idPhotoStudio, "看图"}, {psMentor, "拍摄"}, {psGrowth, "我的"}} {
		btn(t.id, 0, t.title, 20+int32(i)*145, 64, 138)
	}
	combo(workTools, 0, 750, 68, 190, toolNames13())
	u.setupProjects(btn, combo)
	u.setupResearch95(btn)
	btn(idPhotoGrid, 0, "裁剪与构图", 20, 523, 120)
	btn(idPhotoLight, 0, "光影与色彩", 148, 523, 120)
	btn(idPhotoData, 0, "拍摄参数", 276, 523, 120)
	btn(idPhotoDiff, 0, "对比照片", 404, 523, 120)
	btn(idPhotoNotes, 0, "写笔记", 532, 523, 120)
	btn(hub18, 0, "项目交付", 660, 523, 128)
	btn(psLearn, idPhotoPlan, "加入学习清单", 630, 453, 131)
	u.setup18(btn, combo)
	btn(psWallpaper, 0, "设为壁纸", 796, 523, 144)
	btn(mode15, idPhotoStudio, "原片  ›", 704, 399, 106)
	btn(spot18, idPhotoStudio, "局部检查", 815, 399, 106)
	btn(prep15, psInspire, "拍摄清单", 596, 115, 205)
	for i, t := range checklist15 {
		btn(task15+uintptr(i), prep15, t, 556, 166+int32(i)*56, 369)
	}
	u.controls[query15] = formControl(h, "EDIT", "", 0x00810080, 228, 115, 292, 32, query15)
	u.pages[query15] = workBoard
	send(u.controls[query15], 0xc5, 100, 0)
	send(u.controls[query15], 0x1501, 1, uintptr(unsafe.Pointer(wide("搜全部计划，如  暖色 长焦"))))
	btn(search15, workBoard, "搜索", 526, 114, 83)
	btn(workBoard, psInspire, "情绪板", 820, 115, 102)
	btn(workPrev, workBoard, "上一页", 20, 114, 95)
	btn(workNext, workBoard, "下一页", 122, 114, 95)
	btn(workSimilar, workBoard, "相似优先", 788, 114, 150)
	btn(workKit, psGrowth, "器材统计", 580, 415, 145)
	btn(workGrid, idPhotoStudio, "预览裁剪", 700, 450, 106)
	for i, s := range studyLayers {
		btn(psLayers+uintptr(i), idPhotoGrid, s, 632+int32(i%3)*98, 158+int32(i/3)*39, 93)
	}
	btn(psPortrait, idPhotoLight, "人像眼线与受光", 630, 453, 290)
	btn(psInsight, idPhotoStudio, "定位重心", 814, 450, 108)
	btn(psAlphaDown, idPhotoGrid, "－", 632, 280, 45)
	btn(psAlphaUp, idPhotoGrid, "＋", 786, 280, 45)
	btn(psReset, idPhotoGrid, "清空图层", 838, 280, 82)
	combo(psCrop, idPhotoGrid, 632, 337, 176, studyModes)
	btn(psSmaller, idPhotoGrid, "－", 815, 333, 49)
	btn(psLarger, idPhotoGrid, "＋", 871, 333, 49)
	btn(psLike, idPhotoProfile, "分析喜欢的", 630, 158, 132)
	btn(psAll, idPhotoProfile, "分析全库", 772, 158, 148)
	btn(psPause, idPhotoProfile, "暂停分析", 630, 200, 132)
	btn(psClear, idPhotoProfile, "清除分析缓存", 772, 200, 148)
	combo(psGroup, idPhotoProfile, 40, 138, 238, photoGroups)
	btn(psGroupPrev, idPhotoProfile, "‹", 502, 131, 36)
	btn(psGroupNext, idPhotoProfile, "›", 545, 131, 36)
	btn(psExamples, idPhotoProfile, "查看代表作", 630, 450, 155)
	btn(psProfileNext, idPhotoProfile, "生成练习", 793, 450, 127)
	u.controls[psEdit] = formControl(h, "EDIT", "", 0x00800000|0x10000|0x00200000|0x1004|0x40, 630, 211, 290, 151, psEdit)
	send(u.controls[psEdit], 0xc5, 6000, 0)
	u.pages[psEdit] = idPhotoNotes
	user.NewProc("SendMessageW").Call(u.controls[psEdit], 0x1501, 0, uintptr(unsafe.Pointer(wide("记下机位、参数和下一次想尝试的变化…"))))
	btn(psSave, idPhotoNotes, "保存笔记", 630, 373, 132)
	btn(psDone, idPhotoNotes, "完成练习", 772, 373, 148)
	btn(psTask, idPhotoNotes, "换个练习", 630, 453, 132)
	btn(psNoted, idPhotoNotes, "全部笔记", 772, 453, 148)
	btn(psCompare, idPhotoDiff, "选择我的作品", 623, 456, 149)
	btn(idMasterPhoto, idPhotoDiff, "摄影诊断", 782, 456, 142)
	u.setupCritique85(btn)
	btn(proofChoose, idMasterPhoto, "选择我的作品", 20, 466, 128)
	combo(proofStrength, idMasterPhoto, 157, 470, 140, []string{"原片", "试调 50%", "试调 100%", "重心与构图"})
	setSelection(u.controls[proofStrength], 0)
	btn(proofNote, idMasterPhoto, "记录建议", 307, 466, 116)
	btn(proofKind, idMasterPhoto, "切换题材", 433, 466, 116)
	btn(proofGrid, idMasterPhoto, "构图图层", 559, 466, 116)
	btn(proofReturn, idMasterPhoto, "我也想拍", 685, 466, 116)
	for i := range studyTasks {
		btn(psPlanStart+uintptr(i), idPhotoPlan, "练习", 503, 196+int32(i)*42, 74)
	}
	btn(psDailyToggle, idPhotoPlan, lessonWall.caption(), 770, 453, 150)
	setSelection(u.controls[workTools], 0)
	u.page(idPhotoStudio)
	photoLibraryResume()
	user.NewProc("SetTimer").Call(h, studyTick, 180, 0)
	return u
}
func (u *studyUI) refresh() {
	if photoStudio == u {
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x81)
	}
}
func (u *studyUI) page(tab uintptr) {
	if tab == psInspect {
		if u.inspect == nil {
			u.inspectStart()
			if u.inspect != nil {
				u.tab = tab
			}
		}
		u.refresh()
		return
	}
	u.inspectStop()
	u.tab = tab
	u.layout15()
	if tab != workBoard {
		u.board = board13{}
	}
	if tab == psInspire {
		u.loadProject(u.inspiration.index)
	}
	if tab == psMentor || tab == psShoot110 || tab == idMasterPhoto || tab == psCritique85 {
		u.mentor.reload()
	}
	u.dragging = false
	for id, p := range u.pages {
		if p != 0 {
			deskShow(u.controls[id], p == tab)
		}
	}
	if tab == psShoot110 {
		u.updateShoot110()
	}
	if tab == idPhotoProfile || tab == idPhotoPlan || tab == psGrowth || tab == psResearch95 {
		u.refreshReport()
	}
	u.refresh()
}
func (u *studyUI) chooseList(paths []string, selectedPath string) {
	u.list = slices.Clone(paths)
	idx := pathIndex(u.list, selectedPath)
	if idx < 0 && selectedPath != "" {
		u.list = append([]string{selectedPath}, u.list...)
		idx = 0
	}
	var items []string
	for i, p := range u.list {
		items = append(items, fmt.Sprintf("%02d   %s", i+1, filepath.Base(p)))
	}
	u.binding = true
	send(u.controls[psPick], 0xb, 0, 0)
	setRawChoices(u.controls[psPick], items)
	if idx >= 0 {
		setSelection(u.controls[psPick], idx)
	}
	send(u.controls[psPick], 0xb, 1, 0)
	u.binding = false
}
func (u *studyUI) selectShot(path string) {
	u.chooseList(u.choices, path)
	u.load(path)
}
func (u *studyUI) load(path string) {
	u.notice = ""
	u.waiting = 0
	u.lesson = 0
	if u.tab == workBoard {
		u.page(idPhotoStudio)
	}
	u.layout = layout15{base: u.layout.base, dx: u.layout.dx, dy: u.layout.dy}
	setText(u.controls[spot18], "局部检查")
	setText(u.controls[mode15], "原片  ›")
	u.shot = studyShot{path: path}
	u.resetShoot110()
	if u.inspect != nil {
		u.inspect.strip = [5]stripItem18{}
		u.inspect.pending = nil
		u.inspect.image = nil
	}
	u.other = studyShot{}
	u.mentor.page = psRetake
	u.chooseGenre(path)
	u.insight = 0
	u.portrait = nil
	u.lighting = ""
	u.requested = 0
	u.crop = studyCrop{zoom: 1}
	setSelection(u.controls[psCrop], 0)
	u.binding = true
	setText(u.controls[psEdit], "")
	u.binding = false
	u.dirty = false
	u.bindState()
	u.tick()
	u.refresh()
}
func (u *studyUI) bindState() {
	ok := u.shot.valid()
	en := func(id uintptr, yes bool) {
		var f uintptr
		if yes {
			f = 1
		}
		user.NewProc("EnableWindow").Call(u.controls[id], f)
	}
	for _, id := range []uintptr{psLearn, psDone, psSave, psEdit, psPortrait, psOriginal, psWallpaper, psTask, psCompare, workGrid, psInsight, mode15, spot18} {
		en(id, ok)
	}
	for _, id := range []uintptr{psPrev, psNext} {
		en(id, len(u.list) > 1)
	}
	text := "加入学习清单"
	if u.book.Items[u.shot.rec.Digest].Saved {
		text = "移出学习清单"
	}
	setText(u.controls[psLearn], tr(text))
	done := "完成练习"
	if u.book.Items[u.shot.rec.Digest].Completed[u.lesson] == time.Now().Format(time.DateOnly) {
		done = "今日已完成"
	}
	setText(u.controls[psDone], tr(done))
	pause := "暂停分析"
	if u.status.Paused {
		pause = "继续分析"
	}
	setText(u.controls[psPause], tr(pause))
	en(psPause, u.status.Running)
}
func (s *studyShot) valid() bool { return s.ready && s.rec.Error == "" && s.rec.Digest != "" }
func (s *studyShot) poll() bool {
	if s.path == "" {
		return false
	}
	changed := false
	if !s.ready {
		s.rec, s.ready = photoLibraryRequest(s.path)
		if s.valid() {
			if extra := studyCatalogHints(s.path); len(extra) > 0 {
				s.rec.Vision.Insights = append(extra, s.rec.Vision.Insights...)
			}
		}
		changed = s.ready
	}
	if s.preview == nil && s.valid() {
		if s.pending == nil {
			s.pending = startStudyPreview(s.path)
		}
		select {
		case s.preview = <-s.pending:
			s.pending = nil
			changed = true
		default:
		}
	}
	return changed
}
func (u *studyUI) tick() {
	if privateMode() || !vaultGalleryAllowed() || vaultHidden(u.shot.path) || vaultHidden(u.other.path) || sensitivePending(u.shot.rec.Digest) || sensitivePending(u.other.rec.Digest) {
		photoStudioPrivate()
		return
	}
	if (u.dirty || u.inspiration.dirty) && time.Since(u.edited) > 800*time.Millisecond {
		if err := u.flush(); err != nil {
			u.notice = err.Error()
			u.edited = time.Now().Add(4 * time.Second)
			u.refresh()
		}
	}
	select {
	case msg := <-u.portrait:
		u.lighting = msg
		u.portrait = nil
		u.refresh()
	default:
	}
	if u.delivery18 != nil {
		u.advance18()
	}
	was := u.shot.ready
	changed := u.shot.poll()
	if u.poll15() {
		changed = true
	}
	if !was && u.shot.valid() {
		entry, saved := u.book.Items[u.shot.rec.Digest]
		u.binding = true
		setText(u.controls[psEdit], entry.Text)
		u.binding = false
		u.lesson = studyLesson(u.shot.rec.Vision, u.shot.rec.EXIF, time.Now(), 0)
		if saved && entry.Lesson >= 0 && entry.Lesson < len(studyTasks) {
			u.lesson = entry.Lesson
		}
		if u.requested > 0 {
			u.lesson = u.requested - 1
			u.requested = 0
		}
		u.bindState()
	}
	if u.tab == workBoard && u.pollBoard13() {
		changed = true
	}
	if u.inspectPoll() {
		changed = true
	}
	if u.other.poll() {
		changed = true
	}
	if st := photoLibraryStatus(); st != u.status {
		u.status = st
		u.bindState()
		changed = true
	}
	if (u.tab == idPhotoProfile || u.tab == idPhotoPlan || u.tab == psGrowth || u.tab == psResearch95) && u.refreshReport() {
		changed = true
	}
	if changed {
		if u.tab == psShoot110 {
			u.updateShoot110()
		}
		u.refresh()
	}
	if u.waiting != 0 && u.shot.ready {
		id := u.waiting
		u.waiting = 0
		u.perform(id)
	}
}
func (u *studyUI) flush() error {
	if err := u.flushProject(); err != nil {
		return err
	}
	// Windows does not send EN_CHANGE for WM_SETTEXT in multiline edits.
	if !u.dirty && (!u.shot.valid() || editText(u.controls[psEdit]) == u.book.Items[u.shot.rec.Digest].Text) {
		return nil
	}
	if !u.shot.valid() {
		return errStudySave
	}
	key := u.shot.rec.Digest
	e := u.book.Items[key]
	e.Path = u.shot.path
	e.Text = editText(u.controls[psEdit])
	e.Lesson = u.lesson
	if err := u.book.update(key, e, time.Now()); err != nil {
		return errStudySave
	}
	u.dirty = false
	return nil
}
func (u *studyUI) perform(id uintptr) {
	if err := u.action(id); err != nil {
		if id == psPick {
			setSelection(u.controls[psPick], pathIndex(u.list, u.shot.path))
		}
		u.notice = err.Error()
	}
	u.refresh()
}
func (u *studyUI) file(other bool) error {
	path, err := chooseLocalFile(u.h, "study", "")
	if err != nil || path == "" || photoStudio != u {
		return err
	}
	if !studyAllowed(path) {
		return errLocalOnly
	}
	if other {
		u.other = studyShot{path: path}
		u.tick()
	} else {
		u.selectShot(path)
	}
	return nil
}
func (u *studyUI) action(id uintptr) error {
	if privateMode() || !vaultGalleryAllowed() {
		photoStudioPrivate()
		return nil
	}
	if u.binding {
		return nil
	}
	if id == psEdit {
		u.dirty = true
		return nil
	}
	if err := u.flush(); err != nil {
		return err
	}
	if id == 2 {
		closePhotoStudio()
		return nil
	}
	u.notice = ""
	path := u.shot.path
	if id != psPick && id != psCrop && id != psGroup {
		u.waiting = 0
	}
	switch {
	case id >= hub18 && id <= year18:
		return u.action18(id)
	case id == spot18:
		u.layout.spot = (u.layout.spot + 1) % 4
		u.layout.adjusted = nil
		u.layout.mode = 0
		setText(u.controls[mode15], "原片  ›")
		setText(u.controls[spot18], spotNames18[u.layout.spot])
		u.notice = spotNotes18[u.layout.spot]
	case id == mode15:
		u.layout.spot = 0
		setText(u.controls[spot18], "局部检查")
		u.mode15()
	case id == prep15 || id >= task15 && id < task15+uintptr(len(checklist15)):
		return u.prepare15(id)
	case id == search15:
		u.boardAction13(id)
	case id == workTools:
		i := selected(u.controls[id])
		setSelection(u.controls[id], 0)
		if i > 0 && i <= len(tools13) {
			return u.action(tools13[i-1].id)
		}
	case id == idJourney110:
		return openJourney110()
	case id == idMentor105:
		return openMentor105()
	case id == workCull:
		return openCullingStudio()
	case id == workKit:
		u.group = "焦距"
		setSelection(u.controls[psGroup], 4)
		u.updateStats()
		u.page(idPhotoProfile)
	case id >= workBoard && id <= workSimilar:
		u.boardAction13(id)
	case id == workGrid:
		u.crop = studyCrop{zoom: 1, mode: 4}
		setSelection(u.controls[psCrop], 4)
		u.page(idPhotoGrid)
	case id >= psResearch95 && id <= psCompare95:
		return u.researchAction95(id)
	case id >= psInspire && id <= psProjectBack:
		return u.projectAction(id)
	case id >= psCritique85 && id <= psSeries85:
		return u.critiqueAction85(id)
	case id == idMasterPhoto:
		u.page(id)
	case id >= proofChoose && id <= proofReturn:
		return u.proofAction(id)
	case id >= psShoot110 && id <= shootReturn110:
		return u.shootAction110(id)
	case id >= psMentor && id <= psGenre:
		return u.mentorAction(id)
	case id == psDailyToggle:
		s := lessonWall
		s.Enabled = !s.Enabled
		s.next = time.Time{}
		if err := s.store(); err != nil {
			return err
		}
		setText(u.controls[id], tr(s.caption()))
	case id >= psPlanStart && id < psLayers:
		return u.beginStep(int(id - psPlanStart))
	case id >= idPhotoStudio && id <= idPhotoPlan:
		u.page(id)
	case id == psOpen:
		return u.file(false)
	case id == psPick || id == psNext || id == psPrev:
		n := len(u.list)
		if n == 0 {
			return nil
		}
		i := selected(u.controls[psPick])
		if id != psPick {
			step := 1
			if id == psPrev {
				step = -1
			}
			for range n {
				i = (i + n + step) % n
				if studyAllowed(u.list[i]) {
					break
				}
			}
		}
		if i < 0 || i >= n || !studyAllowed(u.list[i]) {
			return errLocalOnly
		}
		setSelection(u.controls[psPick], i)
		u.load(u.list[i])
	case id == idPhotoDaily:
		u.choices = studySelections()
		now := time.Now()
		next := u.book.daily(now, u.choices, path)
		if next == "" {
			return errors.New("请先收藏或选择一张照片。")
		}
		u.book.Day, u.book.Daily = now.Format(time.DateOnly), next
		if err := u.book.save(); err != nil {
			return err
		}
		u.selectShot(next)
		u.page(idPhotoNotes)
		u.notice = "今日摄影课 · 点击「设为壁纸」可将参考图应用到所选屏幕。"
	case id == psList || id == psNoted:
		paths := u.book.studies(id == psNoted)
		if len(paths) == 0 {
			if id == psNoted {
				return errors.New("暂无笔记。")
			}
			return errors.New("请先把参考作品加入学习清单。")
		}
		if !studyAllowed(paths[0]) {
			return errLocalOnly
		}
		u.chooseList(paths, paths[0])
		u.load(paths[0])
		u.page(idPhotoNotes)
	case id == psLike || id == psAll:
		if u.status.Running && (!albumConfirm(u.h, "替换正在进行的分析队列？已有分析结果将保留。") || u != photoStudio) {
			return nil
		}
		if err := photoLibraryBatch(id == psAll); err != nil {
			return err
		}
		u.notice = "可关闭研习室继续后台分析。"
	case id == psPause:
		photoLibraryPause(!u.status.Paused)
	case id == psClear:
		if albumConfirm(u.h, "清除本地摄影分析缓存与队列？原图、器材和笔记将保留。") && photoStudio == u {
			photoLibraryClose()
			if err := photoLibraryClear(appBase); err != nil {
				return err
			}
			u.report = photoReport{}
			u.rows = nil
			u.examples = nil
			u.status = photoProgress{}
			u.notice = "已清除摄影分析缓存。"
		}
	case id == psGroup || id == psGroupNext || id == psGroupPrev:
		if id == psGroup {
			if i := selected(u.controls[psGroup]); i >= 0 && i < len(photoGroups) {
				u.group = photoGroups[i]
			}
			u.statPage = 0
		} else if id == psGroupNext {
			u.statPage++
		} else {
			u.statPage--
		}
		u.updateStats()
	case id == psExamples || id == psProfileNext:
		if len(u.examples) == 0 {
			return errors.New("请先分析喜欢的照片，再选择统计行。")
		}
		if id == psProfileNext && u.exampleIndex < len(u.rows) {
			stat := u.rows[u.exampleIndex]
			return u.practice(u.examples, studySkill(stat.Group, stat.Name))
		}
		u.chooseList(u.examples, u.examples[0])
		u.load(u.examples[0])
		u.page(idPhotoStudio)
	case id >= psLayers && id < psLayers+uintptr(len(studyLayers)):
		u.layers ^= 1 << (id - psLayers)
	case id == psReset:
		u.layers = 0
		u.crop = studyCrop{zoom: 1}
		setSelection(u.controls[psCrop], 0)
	case id == psAlphaDown:
		u.opacity = max(0, u.opacity-5)
	case id == psAlphaUp:
		u.opacity = min(100, u.opacity+5)
	case id == psCrop:
		u.crop = studyCrop{mode: selected(u.controls[id]), zoom: 1}
	case id == psSmaller:
		u.crop.zoom = min(4, u.crop.zoom+.15)
	case id == psLarger:
		u.crop.zoom = max(1, u.crop.zoom-.15)
	case id == idPhotoGear:
		if !u.shot.valid() {
			return openPhotoCoach("", photolab.EXIF{}, photolab.Vision{}, 0)
		}
		return openPhotoCoach(path, u.shot.rec.EXIF, u.shot.rec.Vision, 0)
	case (id == idPhotoSim || id == idPhotoChat) && path != "" && !u.shot.ready:
		u.waiting = id
		u.notice = "当前作品解析完成后自动打开。"
	case !u.shot.valid() || !studyAllowed(path):
		return errors.New("请先选择一张可读取的本地照片。")
	case id == idPhotoSim || id == idPhotoChat:
		return openPhotoCoach(path, u.shot.rec.EXIF, u.shot.rec.Vision, int(id-idPhotoGear))
	case id == psPortrait:
		if u.portrait == nil {
			u.portrait = studyPortrait(path, u.shot.rec.Digest)
			u.lighting = "本机定位中，仅分析当前图，不保存人脸信息…"
		}
	case id == psInsight:
		u.insight ^= 1
		if u.shot.rec.Vision.Confidence == 0 {
			u.notice = "画面没有明确的视觉重心。"
			u.insight = 0
		}
	case id == psCompare:
		return u.file(true)
	case id == psSave:
		u.notice = "笔记已保存在本机。"
	case id == psTask:
		u.lesson = (u.lesson + 1) % len(studyTasks)
		u.bindState()
		if _, saved := u.book.Items[u.shot.rec.Digest]; saved {
			u.dirty = true
			return u.flush()
		}
	case id == psLearn || id == psDone:
		key := u.shot.rec.Digest
		e := u.book.Items[key]
		e.Path = path
		e.Lesson = u.lesson
		if id == psLearn {
			e.Saved = !e.Saved
		} else {
			e.Finished = time.Now().Format(time.DateOnly)
			e.Completed[u.lesson] = e.Finished
			e.Saved = true
		}
		if err := u.book.update(key, e, time.Now()); err != nil {
			return err
		}
		u.bindState()
	case id == psOriginal:
		source := viewerSequence{paths: u.list, index: pathIndex(u.list, path)}
		paths := source.studyContext(path)
		if i := pathIndex(paths, path); i >= 0 {
			return photoSequence(paths, i).open(catFullScreen(), nil)
		}
		if !studyAllowed(path) {
			return errLocalOnly
		}
		return viewPhoto(path)
	case id == psWallpaper:
		if plan.Paused || len(plan.Dirs) > 0 || displays.busy {
			return errors.New("当前场景限制播放。")
		}
		if err := singleScreen(flowSlot(), path); err != nil {
			return err
		}
		u.notice = "已应用到当前屏幕。"
	}
	return nil
}
func studyProc(h uintptr, msg uint32, w, l uintptr) uintptr {
	if u := photoStudio; u != nil && u.h == h {
		switch msg {
		case 0x24:
			if l != 0 && u.inspect == nil {
				r := rect{Right: studyW, Bottom: studyH}
				user.NewProc("AdjustWindowRect").Call(uintptr(unsafe.Pointer(&r)), 0x02cf0000, 0)
				m := *(**[5]point)(unsafe.Pointer(&l))
				m[3] = point{r.Right - r.Left, r.Bottom - r.Top}
				return 0
			}
		case wmSize:
			if w != 1 && u.layout.base != nil {
				u.layout15()
			}
		case wmDestroy:
			user.NewProc("KillTimer").Call(h, studyTick)
			photoStudio = nil
			return 0
		case wmClose:
			u.perform(2)
			return 0
		case wmPaint:
			u.paint()
			return 0
		case 0x14:
			return 1
		case 0x133, 0x138:
			if u.tab != psShoot110 {
				gdi.NewProc("SetTextColor").Call(w, rgb(studyText))
				gdi.NewProc("SetBkColor").Call(w, rgb(studyRaised))
				gdi.NewProc("SetDCBrushColor").Call(w, rgb(studyRaised))
				brush, _, _ := gdi.NewProc("GetStockObject").Call(18)
				return brush
			}
			if u.tab == psShoot110 {
				for id := uintptr(shootField110); id <= shootText110; id++ {
					if u.controls[id] != l {
						continue
					}
					fill := uintptr(studyRaised)
					if id == shootText110 {
						fill = studyCard
					}
					gdi.NewProc("SetTextColor").Call(w, rgb(studyText))
					gdi.NewProc("SetBkColor").Call(w, rgb(fill))
					gdi.NewProc("SetDCBrushColor").Call(w, rgb(fill))
					brush, _, _ := gdi.NewProc("GetStockObject").Call(18)
					return brush
				}
			}
		case 0x2b:
			d := *(**drawItem)(unsafe.Pointer(&l))
			if d != nil && d.Type == 4 {
				u.draw(*d)
				return 1
			}
		case wmTimer:
			if w == studyTick {
				u.tick()
				return 0
			}
		case wmCommand:
			code, id := w>>16, w&0xffff
			if u.binding {
				return 0
			}
			if id >= shootField110 && id <= shootText110 {
				if id != shootText110 && code == 0x300 && u.tab == psShoot110 {
					u.notice = ""
					u.updateShoot110()
					u.refresh()
				}
				return 0
			}
			if id >= psProjectTitle && id <= psProjectReview {
				if code == 0x300 {
					u.inspiration.dirty = true
					u.edited = time.Now()
				}
				return 0
			}
			if id == feedback18 {
				return 0
			}
			if id == psEdit {
				if code == 0x300 {
					u.edited = time.Now()
					u.dirty = true
				}
				return 0
			}
			if code == 0 || code == 1 {
				u.perform(id)
			}
			return 0
		case 0x201, 0x202, 0x200, 0x215:
			if u.inspect != nil {
				if msg == 0x201 {
					u.inspectClick(point{int32(int16(l)), int32(int16(l >> 16))})
				}
				return 0
			}
			if u.tab != idPhotoStudio && msg != 0x215 {
				l = uintptr(uint16(int32(int16(l))-u.layout.dx/2)) | uintptr(uint16(int32(int16(l>>16))-u.layout.dy/2))<<16
			}
			if u.tab == workBoard {
				u.boardDrag18(msg, point{int32(int16(l)), int32(int16(l >> 16))})
				return 0
			}
			if msg == 0x201 && u.tab == psShoot110 {
				u.shootPoint110(point{int32(int16(l)), int32(int16(l >> 16))})
				return 0
			}
			if u.mouse(msg, point{int32(int16(l)), int32(int16(l >> 16))}) {
				return 0
			}
		case 0x100:
			if u.inspect != nil {
				switch w {
				case 32, 9:
					u.inspect.clean = !u.inspect.clean
					u.refresh()
				case 27, vkFullscreen:
					u.page(u.inspect.prior)
				case 0xbb, 0x6b:
					u.perform(psAlphaUp)
				case 0xbd, 0x6d:
					u.perform(psAlphaDown)
				case 37:
					u.perform(psPrev)
				case 39:
					u.perform(psNext)
				}
				return 0
			}
			switch w {
			case 'T':
				u.perform(psMentor)
				return 0
			case 27:
				u.perform(2)
				return 0
			case 37:
				u.perform(psPrev)
				return 0
			case 39:
				u.perform(psNext)
				return 0
			}
		}
	}
	v, _, _ := user.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return v
}
func init() {
	for zh, en := range map[string]string{
		"灵感库": "Inspiration", "成长报告": "Growth", "大图解析": "Overlays", "学习计划": "Study plan", "摄影研习室": "Photo Lab", "拾景 · 摄影研习室": "WallpaperFlow · Photo Lab", "作品解析": "Analysis", "构图实验室": "Framing", "光影与色彩": "Light & color", "拍摄信息": "EXIF", "我的摄影审美": "My taste", "练习与笔记": "Practice", "作品对比": "Compare", "摄影解析  P": "Photo lab  P", "摄影  P": "Lab  P", "选择摄影作品": "Choose a photo", "每日摄影一课": "Daily lesson", "选择照片": "Choose photo", "全屏看图": "Full screen", "学习清单": "Study list", "加入学习清单": "Save to study", "移出学习清单": "Unsave", "我的器材": "My kit", "拍摄模拟": "Simulator", "摄影问答": "Ask coach",
	} {
		english[zh] = en
	}
}
