package desktop

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"photo-rotator/internal/photolab"
)

func TestPhotoStudioCropAndCompare(t *testing.T) {
	v := photolab.Vision{Confidence: .6, X: .1, Y: .85}
	for _, s := range []renderSize{{1, 1}, {13, 591}, {600, 9}, {552, 331}, {160, 400}} {
		for mode := range studyModes {
			img := &studyImage{size: s}
			for _, d := range []float64{-1000, 0, 1000} {
				b := (studyCrop{mode: mode, zoom: 1.25, dx: d, dy: -d}).area(img, v)
				if b.w < 1 || b.h < 1 || b.x < 0 || b.y < 0 || b.x+b.w > s.w || b.y+b.h > s.h || studyCropHint(b, s, v) == "" {
					t.Fatalf("mode %d size %v crop %v", mode, s, b)
				}
			}
		}
	}
	if !strings.Contains(studyCropHint(renderBox{80, 0, 20, 100}, renderSize{100, 100}, v), "框外") {
		t.Fatal("missing exclusion hint")
	}
	if !strings.Contains(strings.Join(studyDelta(photoRecord{Digest: "a"}, photoRecord{Digest: "a"}), ""), "相同文件") {
		t.Fatal("duplicate comparison")
	}
	if studyRatio(1, 0) != 0 || studyRatio(1, 4) != .25 {
		t.Fatal("invalid denominator")
	}
	u := studyUI{group: "焦距"}
	for i := range 13 {
		u.report.Stats = append(u.report.Stats, photoStat{Group: u.group, Name: fmt.Sprintf("%dmm", i)})
	}
	u.collectStats("8mm")
	if u.statPage != 1 || u.rows[u.exampleIndex].Name != "8mm" {
		t.Fatal("lost selected lens")
	}
}

func TestPhotoStudioNotebook(t *testing.T) {
	privateTest(t)
	pics := journalFixtures(t, 0)
	book, err := readStudies()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, time.May, 6, 21, 0, 0, 0, time.Local)
	p := book.daily(now, pics, "")
	book.Daily, book.Day = p, now.Format(time.DateOnly)
	if p == "" || p != book.daily(now.Add(time.Hour), pics, "") || p == book.daily(now.AddDate(0, 0, 1), pics, "") {
		t.Fatal("unstable daily practice")
	}
	e := studyEntry{Path: p, Text: "笔记不随照片导出", Finished: book.Day, Saved: true, Lesson: 2}
	e.Completed[e.Lesson] = book.Day
	if err := book.update("hash", e, now); err != nil {
		t.Fatal(err)
	}
	e.Saved = false
	e.Completed[e.Lesson] = book.Day
	if err := book.update("hash", e, now); err != nil {
		t.Fatal(err)
	}
	read, err := readStudies()
	if err != nil || read.Dates[book.Day] != 1 || read.Items["hash"] != e || len(read.studies(false)) != 0 || !slices.Equal(read.studies(true), []string{p}) {
		t.Fatal("independent saves or completion", read, err)
	}
	raw, err := os.ReadFile(dataPath(photoNotebookFile))
	if err != nil || bytes.Contains(raw, []byte(e.Text)) || bytes.Contains(raw, []byte(p)) {
		t.Fatal("plaintext notebook", err)
	}
	if err := book.update("hash", studyEntry{Path: p, Text: strings.Repeat("a", 6001)}, now); err == nil {
		t.Fatal("allowed oversized note")
	}
	prefs.Safety = true
	if studyAllowed(p) || book.daily(now, pics, p) != "" {
		t.Fatal("revealed daily study in private mode")
	}
}

func TestReviewWindow(t *testing.T) {
	for _, v := range [][4]int{{0, 0, 0, 0}, {3, -1, 0, 0}, {3, 3, 0, 0}, {4, 2, 0, 4}, {20000, 0, 0, 101}, {20000, 10000, 9950, 10051}, {20000, 19999, 19899, 20000}} {
		if a, b := studySequenceBounds(v[0], v[1]); a != v[2] || b != v[3] {
			t.Fatal(v, a, b)
		}
	}
}
func TestShotRecordRows(t *testing.T) {
	if len(shotRecordRows(photolab.EXIF{})) != 0 {
		t.Fatal("invented EXIF")
	}
	e := photolab.EXIF{Focal: 35, Equivalent: 52.5, Aperture: 1.8, Shutter: 1.0 / 800, ISO: 100, HasBias: true}
	rows := shotRecordRows(e)
	for _, pair := range [][2]string{{"光圈", "F1.8"}, {"快门", "1/800 s"}, {"感光度", "ISO 100"}, {"曝光补偿", "+0 EV"}, {"焦距", "35 mm · 等效 52.5 mm"}} {
		if !slices.Contains(rows, pair) {
			t.Fatal(pair, rows)
		}
	}
	if slices.ContainsFunc(rows, func(r [2]string) bool { return r[0] == "闪光" }) {
		t.Fatal("assumed flash")
	}
	e.Flash = "未闪光"
	if !slices.Contains(shotRecordRows(e), [2]string{"闪光", "未闪光"}) {
		t.Fatal("explicit flash lost")
	}
}
func TestPhotoStudioNativeIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	photos := journalFixtures(t, 0)
	prefs.Favorites = slices.Clone(photos[:3])
	before, err := os.ReadFile(photos[0])
	if err != nil {
		t.Fatal(err)
	}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if err := register(studyClass, studyProc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	photoStudioRegistered = true
	h, err := createWindow(0x08000080, studyClass, title, wsPopup|0x02000000, -18000, -18000, studyW, studyH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	book, err := readStudies()
	if err != nil {
		t.Fatal(err)
	}
	u := setupStudy(h, book)
	defer photoStudioPrivate()
	user.NewProc("ShowWindow").Call(h, 4)
	u.choices = studySelections()
	u.selectShot(photos[0])
	wait := func(s *studyShot) {
		t.Helper()
		waitPhotoLibrary(t, func() bool {
			u.tick()
			if s.ready && s.rec.Error != "" {
				t.Fatal(s.rec.Error)
			}
			return s.valid() && s.preview != nil && len(s.preview.px) > 0
		})
	}
	wait(&u.shot)
	if len(u.list) != 3 || u.shot.rec.Digest != fmt.Sprintf("%x", sha256.Sum256(before)) {
		t.Fatal("wrong selection")
	}
	cmd := func(id uintptr) { t.Helper(); send(h, wmCommand, id, 0) }
	capture := func(page string) {
		t.Helper()
		user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
		if dest := os.Getenv("WF_STUDY_PREVIEW"); dest != "" {
			old := mainWindow
			mainWindow = h
			defer func() { mainWindow = old }()
			capturePlayer(t, filepath.Join(dest, page+".png"), studyW, studyH)
		}
	}
	order := []string{photos[2], photos[0], photos[1]}
	source := photoSequence(order, 1)
	if err := openStudioSequence(photos[0], idPhotoStudio, source); err != nil || !slices.Equal(u.list, order) {
		t.Fatal("source order", err, u.list)
	}
	cmd(psNext)
	wait(&u.shot)
	if u.shot.path != photos[1] {
		t.Fatal("wrong next photo")
	}
	cmd(psOriginal)
	if catViewer.window == 0 || catViewer.rating.path != photos[1] || !slices.Equal(catViewer.sequence.paths, order) {
		t.Fatal("rating context")
	}
	if err := viewerStudy(catViewer.window, idPhotoData); err != nil || catViewer.window != 0 || u.shot.path != photos[1] || u.tab != idPhotoData || !slices.Equal(u.list, order) {
		t.Fatal("viewer study context", err)
	}
	cmd(idPhotoStudio)
	source.review = map[string]string{}
	if len(source.studyContext(photos[0])) != 0 {
		t.Fatal("sensitive review leaked")
	}
	u.selectShot(photos[0])
	wait(&u.shot)
	last := windowBounds(u.h).Left
	for _, tool := range append(slices.Clone(shotTools), navItem{psWallpaper, "设为壁纸"}) {
		box := windowBounds(u.controls[tool.id])
		if box.Left < last || box.Right > windowBounds(u.h).Right || box.Right <= box.Left {
			t.Fatal("toolbar overlap", tool, box, last, windowBounds(u.h), windowBounds(u.controls[idMasterPhoto]), editText(u.controls[idMasterPhoto]))
		}
		last = box.Right
	}
	capture("01-analysis")
	func() {
		old := appearance
		defer func() { appearance = old; repaintTheme() }()
		for _, i := range []int{0, 1, 3, 4, 7} {
			appearance.choosePreset(i)
			user.NewProc("ValidateRect").Call(h, 0)
			repaintTheme()
			if pending, _, _ := user.NewProc("GetUpdateRect").Call(h, 0, 0); pending == 0 {
				t.Fatalf("no live repaint for %s", visualPresets[i].Name)
			}
			capture(fmt.Sprintf("theme-%d", i))
		}
	}()
	cmd(spot18)
	capture("26-spot")
	cmd(spot18)
	cmd(spot18)
	cmd(spot18)
	cmd(mode15)
	if u.layout.mode != 1 {
		t.Fatal("warning mode")
	}
	capture("22-warnings")
	cmd(mode15)
	cmd(mode15)
	cmd(mode15)
	user.NewProc("SetWindowPos").Call(h, 0, 0, 0, 1340, 780, 0x16)
	if u.layout.dx != 380 || u.layout.dy != 176 {
		t.Fatal("resize", u.layout.dx, u.layout.dy)
	}
	waitPhotoLibrary(t, func() bool { u.tick(); return u.layout.hi != nil })
	if len(u.layout.hi.px) == 0 {
		t.Fatal("large preview missing")
	}
	user.NewProc("SetWindowPos").Call(h, 0, 0, 0, studyW, studyH, 0x16)
	if u.layers != 0 || !slices.ContainsFunc(quickActions([]string{"看图"}), func(a quickItem) bool { return a.action == idPhotoStudio }) {
		t.Fatal("workbench defaults")
	}
	cmd(psInsight)
	cmd(workGrid)
	if u.tab != idPhotoGrid || u.crop.mode != 4 {
		t.Fatal("crop preview")
	}
	cmd(psReset)
	cmd(idPhotoStudio)
	cmd(psInspire)
	setText(u.controls[psProjectTitle], "自动测试计划")
	setText(u.controls[psProjectPose], "动作示例")
	cmd(psProjectAdd)
	cmd(psProjectAdd)
	if len(u.book.Projects) != 1 || len(u.book.Projects[0].Shots) != 1 {
		t.Fatal("missing or duplicate link", u.notice)
	}
	cmd(psNext)
	wait(&u.shot)
	cmd(psProjectMy)
	capture("17-inspiration")
	projectTool := slices.IndexFunc(tools13, func(t struct {
		id   uintptr
		name string
	}) bool {
		return t.id == hub18
	})
	if projectTool < 0 {
		t.Fatal("missing project tool")
	}
	setSelection(u.controls[workTools], projectTool+1)
	cmd(workTools | 1<<16)
	if u.tab != hub18 || selected(u.controls[item18]) != 0 {
		t.Fatal("project entry", u.notice)
	}
	setSelection(u.controls[stage18], 2)
	cmd(stage18 | 1<<16)
	list := own18(u.book.Projects[0])
	if len(list) != 1 || list[0].Stage18 != 2 {
		t.Fatal("proof stage", list)
	}
	dir18 := t.TempDir()
	u.delivery18 = &proofJob18{list: list, dir: dir18}
	waitPhotoLibrary(t, func() bool { u.tick(); return u.delivery18 == nil })
	pages, _ := filepath.Glob(filepath.Join(dir18, "*.html"))
	if len(pages) != 1 {
		t.Fatal("no proof", u.notice)
	}
	markup, e18 := os.ReadFile(pages[0])
	if e18 != nil || bytes.Contains(markup, []byte(filepath.Base(list[0].Path))) || bytes.Contains(markup, []byte("动作示例")) || !bytes.Contains(markup, []byte("data:image/jpeg;base64,")) || !bytes.Contains(markup, []byte(proofID18(list[0]))) {
		t.Fatal("invalid proof", e18)
	}
	setText(u.controls[feedback18], "WF18 "+proofID18(list[0]))
	cmd(apply18)
	book18, e18 := readStudies()
	if e18 != nil || !book18.Projects[0].Shots[1].Pick18 || book18.Projects[0].Shots[0].Pick18 {
		t.Fatal("feedback", e18)
	}
	capture("24-delivery")
	cmd(year18)
	capture("25-year")
	cmd(psInspire)
	cmd(prep15)
	cmd(task15)
	if u.tab != prep15 || u.book.Projects[0].Ready15 != 1 {
		t.Fatal("checklist", u.notice)
	}
	capture("23-checklist")
	cmd(psInspire)
	cmd(workBoard)
	if u.tab != workBoard || len(u.board.shots) != 1 {
		t.Fatal("board reference filter", u.notice)
	}
	waitPhotoLibrary(t, func() bool { u.tick(); return u.board.images[0] != nil })
	if len(u.board.images[0].px) == 0 {
		t.Fatal("empty board preview")
	}
	capture("21-board")
	setText(u.controls[query15], "不存在的计划")
	cmd(search15)
	if len(u.board.shots) != 0 {
		t.Fatal("search")
	}
	setText(u.controls[query15], "自动测试")
	cmd(search15)
	if len(u.board.shots) != 1 {
		t.Fatal("search match")
	}
	cmd(workNext)
	if u.board.start != 0 {
		t.Fatal("board overflow")
	}
	cmd(workSimilar)
	if !u.board.similar {
		t.Fatal("similar mode")
	}
	cmd(psInspire)
	loaded, readErr := readStudies()
	if readErr != nil || len(loaded.Projects) != 1 || loaded.Projects[0].Ready15 != 1 || loaded.Projects[0].Fields[3] != "动作示例" || len(loaded.Projects[0].Shots) != 2 || !loaded.Projects[0].Shots[1].Own {
		t.Fatal("project didn't persist", readErr)
	}
	raw, readErr := os.ReadFile(dataPath(photoNotebookFile))
	if readErr != nil || bytes.Contains(raw, []byte("动作示例")) || bytes.Contains(raw, []byte(photos[0])) {
		t.Fatal("project privacy", readErr)
	}
	cmd(psGrowth)
	capture("18-growth")
	cmd(psResearch95)
	for i, mode := range []uintptr{psSingle95, psBatch95, psPersonal95, psMonth95} {
		cmd(mode)
		if u.tab != psResearch95 || u.research95.mode != mode {
			t.Fatal("research page", mode)
		}
		capture(fmt.Sprintf("research%d", i))
	}
	cmd(psInspire)
	cmd(psProjectView)
	wait(&u.shot)
	if u.shot.path != photos[0] {
		t.Fatal("wrong link")
	}
	cmd(psProjectRemove)
	if len(u.book.Projects[0].Shots) != 1 {
		t.Fatal("unlink failed")
	}
	// Exercise the real compositor and hit targets without switching the user's screen.
	for _, control := range u.controls {
		deskShow(control, false)
	}
	u.inspect = &studyInspection{width: studyW, height: studyH, prior: psInspire, image: u.shot.preview}
	oldLayers := u.layers
	oldPreview := bytes.Clone(u.shot.preview.px)
	rLayer := u.inspect.button(9)
	u.inspectClick(point{rLayer.Left + 4, rLayer.Top + 4})
	waitPhotoLibrary(t, func() bool {
		u.tick()
		return u.inspect.strip[0].im != nil && u.inspect.strip[1].im != nil && u.inspect.strip[2].im != nil
	})
	capture("19-inspect")
	send(h, 0x100, 32, 0)
	if !u.inspect.clean {
		t.Fatal("clean view")
	}
	send(h, 0x100, 32, 0)
	if u.layers&photolab.LayerSpace == 0 || !bytes.Equal(oldPreview, u.shot.preview.px) {
		t.Fatal("destructive layer")
	}
	u.inspect = nil
	for id, p := range u.pages {
		if p == 0 {
			deskShow(u.controls[id], true)
		}
	}
	u.layers = oldLayers
	cmd(idPhotoGrid)
	cmd(psLayers + 2)
	setSelection(u.controls[psCrop], 4)
	send(h, wmCommand, psCrop|1<<16, u.controls[psCrop])
	if u.crop.mode != 4 || u.layers&photolab.LayerHeat == 0 {
		t.Fatal("layer not applied")
	}
	capture("02-framing")
	p := point{u.frame.Left + 5, u.frame.Top + 2}
	if !u.mouse(0x201, p) || !u.dragging {
		t.Fatal("missing crop capture", u.frame)
	}
	u.mouse(0x200, point{p.X + 23, p.Y})
	u.mouse(0x202, p)
	if u.dragging || u.crop.dx == 0 {
		t.Fatal("crop drag did not change")
	}
	cmd(psReset)
	if u.layers != 0 || u.crop.mode != 0 {
		t.Fatal("reset")
	}
	cmd(idPhotoLight)
	capture("03-light")
	cmd(idPhotoData)
	actual := u.shot.rec.EXIF
	u.shot.rec.EXIF = photolab.EXIF{Make: "Example", Camera: "Photo 35", Lens: "Portrait Prime", Focal: 85, Equivalent: 85, Aperture: 1.8, ISO: 100, Shutter: 1.0 / 800, HasBias: true, Flash: "未闪光", Metering: "点测光", Captured: "2026-01-06 15:30:00"}
	capture("04-exif")
	u.shot.rec.EXIF = actual
	cmd(idPhotoProfile)
	cmd(psAll)
	waitPhotoLibrary(t, func() bool { u.tick(); return u.report.Count == 6 && u.report.Liked == 3 && !u.status.Running })
	capture("05-profile")
	cmd(idPhotoNotes)
	cmd(psLearn)
	cmd(psTask)
	lesson, key := u.lesson, u.shot.rec.Digest
	setText(u.controls[psEdit], "主体与背景分开，试一次低机位。")
	cmd(idPhotoData)
	if u.tab != idPhotoData || u.book.Items[key].Text != "主体与背景分开，试一次低机位。" {
		t.Fatal("note not saved during tool change")
	}
	cmd(idPhotoNotes)
	cmd(psSave)
	cmd(psDone)
	capture("06-notes")
	if entry := u.book.Items[key]; entry.Text == "" || !entry.Saved || entry.Finished == "" {
		t.Fatal("missing note", entry)
	}
	cmd(psNext)
	wait(&u.shot)
	if u.shot.path == photos[0] || editText(u.controls[psEdit]) != "" {
		t.Fatal("stale note")
	}
	cmd(psPrev)
	wait(&u.shot)
	if u.lesson != lesson || editText(u.controls[psEdit]) != u.book.Items[key].Text {
		t.Fatal("lost lesson")
	}
	cmd(idPhotoDiff)
	u.other = studyShot{path: photos[2]}
	wait(&u.other)
	capture("07-compare")
	cmd(idMasterPhoto)
	if u.tab != idMasterPhoto || u.other.preview == nil {
		t.Fatal("review tab")
	}
	beforeGrade := string(u.other.preview.px)
	for _, i := range []int{3, 1, 2} {
		setSelection(u.controls[proofStrength], i)
		cmd(proofStrength)
		capture(fmt.Sprintf("proof-%d", i))
		if u.proofMode != i || string(u.other.preview.px) != beforeGrade {
			t.Fatal("destructive preview")
		}
	}
	cmd(proofKind)
	cmd(proofKind)
	cmd(proofNote)
	cmd(psCritique85)
	if u.tab != psCritique85 || !u.critiqueReady85() {
		t.Fatal("critique page", u.notice)
	}
	capture("20-critique")
	reference, other := u.shot.path, u.other.path
	cmd(psSwap85)
	wait(&u.shot)
	if u.shot.path != other || u.other.path != reference {
		t.Fatal("did not swap")
	}
	cmd(psSwap85)
	wait(&u.shot)
	cmd(psChecklist85)
	if u.tab != psInspire || len(u.book.Projects) != 2 {
		t.Fatal("checklist", u.notice)
	}
	cmd(psCritique85)
	cmd(psChecklist85)
	snapshot, loadErr := readStudies()
	if loadErr != nil || len(snapshot.Projects) != 2 || snapshot.Projects[1].Shots[0].Path != reference || len(snapshot.Projects[1].Shots) != 1 {
		t.Fatal("duplicate or misattributed project", loadErr)
	}
	cmd(psCritique85)
	cmd(psSeries85)
	if u.tab != idPhotoProfile || u.group != "焦距" {
		t.Fatal("wrong stats")
	}
	if !strings.Contains(u.book.Items[key].Text, "试调") {
		t.Fatal("missing grade note")
	}

	cmd(psMentor)
	if u.tab != psMentor || u.mentor.page != psRetake || !u.planRetake().Example {
		t.Fatal("mentor entry")
	}
	capture("14-retake")
	setSelection(u.controls[psGenre], 1)
	send(h, wmCommand, psGenre|1<<16, u.controls[psGenre])
	if !u.planRetake().Scenic {
		t.Fatal("unchanged subject type")
	}
	cmd(psField)
	capture("15-field")
	old := u.book.Items[key].Text
	cmd(psRemember)
	base := u.book.Items[key].Text
	if !strings.HasPrefix(base, old) || !strings.Contains(base, "复拍方案") {
		t.Fatal("missing plan")
	}
	cmd(psFeedback)
	capture("16-feedback")
	cmd(psRemember)
	cmd(psRemember)
	restored, err := readStudies()
	if err != nil || strings.Count(restored.Items[key].Text, "作业点评") != 2 || !strings.HasPrefix(restored.Items[key].Text, base) {
		t.Fatal("missing or duplicate review", err)
	}
	if u.book.Skills[lesson] != 1 {
		t.Fatal("repeated completion")
	}
	savedOther := u.other
	u.other = u.shot
	if u.mentorNote() == nil {
		t.Fatal("accepted same file")
	}
	u.other = savedOther
	previousLanguage := appearance.Language
	appearance.Language = 2
	if !strings.Contains(u.retake()[1], "Auto ISO") || strings.Contains(u.critique()[0][0], "构图") {
		t.Error("mentor language")
	}
	appearance.Language = previousLanguage
	if err := photoSequence([]string{photos[0]}, 0).prepare(rect{-18000, -18000, -17040, -17360}, nil); err != nil {
		t.Fatal(err)
	}
	defer closePhotoViewer()
	viewer := catViewer.window
	waitViewerDecoded(t, viewer)
	send(viewer, 0x100, 'T', 0)
	if catViewer.window != 0 || photoStudio != u || u.shot.path != photos[0] || u.tab != psMentor {
		t.Fatal("fullscreen T")
	}
	wait(&u.shot)

	cmd(idPhotoPlan)
	if u.book.Skills[lesson] != 1 {
		t.Fatal("practice coverage")
	}
	capture("08-plan")
	cmd(psPlanStart)
	wait(&u.shot)
	if u.tab != idPhotoNotes || u.lesson == lesson {
		t.Fatal("practice recommendation")
	}
	cmd(idPhotoDaily)
	wait(&u.shot)
	if u.tab != idPhotoNotes || u.book.Daily != u.shot.path {
		t.Fatal("wrong daily")
	}
	after, err := os.ReadFile(photos[0])
	if err != nil || !bytes.Equal(before, after) || !slices.Equal(prefs.Favorites, photos[:3]) {
		t.Fatal("changed library")
	}
	prefs.Safety = true
	send(h, wmTimer, studyTick, 0)
	if photoStudioWindow() != 0 || photoServiceUI != nil {
		t.Fatal("privacy cleanup")
	}
}

func TestPhotoLearningAndFaceLight(t *testing.T) {
	report := photoReport{Stats: []photoStat{
		{Group: "光圈", Name: "F2", Count: 20, Liked: 15, Total: 100, LikedTotal: 20},
		{Group: "色调", Name: "暖", Count: 69, Liked: 13, Total: 100, LikedTotal: 20},
	}}
	var skills [7]int
	if p := studyPlan(report, skills); p[0].lesson != 2 || p[0].example.Name != "F2" {
		t.Fatal("priority bias", p)
	}
	skills[2]++
	if p := studyPlan(report, skills); p[0].lesson != 4 {
		t.Fatal("repeat training", p)
	}
	px := make([]byte, 48*48*4)
	if !strings.Contains(studyFaceLight(px), "接近") {
		t.Fatal("uniform lighting")
	}
	for y := range 48 {
		for x := range 24 {
			px[(y*48+x)*4+1] = 200
		}
	}
	if !strings.Contains(studyFaceLight(px), "左侧") {
		t.Fatal("left key")
	}
}
func TestPhotoDailyWallpaperGuards(t *testing.T) {
	privateTest(t)
	before, album := lessonWall, playbackAlbum
	defer func() { lessonWall = before; playbackAlbum = album }()
	now := time.Now()
	paths := journalFixtures(t, 0)
	prefs.Favorites = paths[:1]
	wall = &playlist{dirs: current.Directories, shown: photoSet{paths[0]}}
	lessonWall = studyDailyState{}
	tickLessonWall(now)
	if lessonWall.Applied != "" || !lessonWall.next.IsZero() {
		t.Fatal("not opt-in")
	}
	if err := (studyDailyState{Enabled: true}).store(); err != nil {
		t.Fatal(err)
	}
	startLessonWall()
	if !lessonWall.Enabled {
		t.Fatal("lost enabled flag")
	}
	playbackAlbum.source.Name = "保留相册"
	tickLessonWall(now)
	if lessonWall.Applied != "" {
		t.Fatal("overrode album")
	}
	playbackAlbum.source.Name = ""
	paused = true
	tickLessonWall(now.Add(time.Minute))
	if lessonWall.Applied != "" {
		t.Fatal("overrode pause")
	}
	paused = false
	tickLessonWall(now.Add(2 * time.Minute))
	if lessonWall.Applied == "" {
		t.Fatal("no daily item")
	}
}
