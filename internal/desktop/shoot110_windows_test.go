package desktop

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestShoot110Card(t *testing.T) {
	privateTest(t)
	s := shootPanel110{lines: []string{"<script>alert(1)</script>", "构图和留白"}}
	dir := t.TempDir()
	a, e := s.card110(dir)
	if e != nil {
		t.Fatal(e)
	}
	b, e := s.card110(dir)
	if e != nil || a == b {
		t.Fatal("card overwrite", e)
	}
	body, e := os.ReadFile(a)
	if e != nil || !strings.Contains(string(body), "&lt;script&gt;") || strings.Contains(string(body), "<script>") || !strings.Contains(string(body), "default-src 'none'") {
		t.Fatal("unsafe card", e)
	}
	prefs.Safety = true
	if _, e = s.card110(dir); e == nil {
		t.Fatal("private mode export")
	}
}
func TestShoot110Native(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	pics := journalFixtures(t, 0)
	prefs.Favorites = pics[:3]
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if e := register(studyClass, studyProc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
		t.Fatal(e)
	}
	photoStudioRegistered = true
	h, e := createWindow(0x08000080, studyClass, title, wsPopup|0x02000000, -18000, -18000, studyW, studyH, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	b, e := readStudies()
	if e != nil {
		t.Fatal(e)
	}
	u := setupStudy(h, b)
	defer photoStudioPrivate()
	user.NewProc("ShowWindow").Call(h, 4)
	u.choices = studySelections()
	u.selectShot(pics[0])
	waitPhotoLibrary(t, func() bool { u.tick(); return u.shot.valid() && u.shot.preview != nil && len(u.shot.preview.px) > 0 })
	setText(u.controls[psEdit], "手写笔记")
	if e = openShoot110(); e != nil || u.tab != psShoot110 {
		t.Fatal("open", e)
	}
	cmd := func(id uintptr) { send(h, wmCommand, id, 0) }
	set := func(i uintptr, text string) { setText(u.controls[shootField110+i], text) }
	set(0, "85")
	set(1, "175")
	cmd(shootTop110)
	box := u.shootFrame110()
	click := func(n int32) {
		x, y := box.Left+(box.Right-box.Left)/2, box.Top+(box.Bottom-box.Top)*n/100
		send(h, 0x201, 0, uintptr(x|y<<16))
	}
	click(10)
	if u.shoot.mark != shootBottom110 || u.shoot.err == nil {
		t.Fatal("partial annotation")
	}
	click(90)
	cmd(shootHorizon110)
	click(60)
	send(h, 0x201, 0, uintptr((shootX110-25)|((shootY110+44)<<16)))
	p := u.shoot.plan
	if u.shoot.err != nil || !p.HasDistance || !p.HasCamera || p.Pitch <= 0 || p.Azimuth < 25 || p.Azimuth > 35 {
		t.Fatal(p, u.shoot.err)
	}
	if dest := os.Getenv("WF_STUDY_PREVIEW"); dest != "" {
		old := mainWindow
		mainWindow = h
		defer func() { mainWindow = old }()
		capturePlayer(t, filepath.Join(dest, "shoot110.png"), studyW, studyH)
	}
	cmd(shootLamp20)
	if !u.shoot.light.manual || !strings.Contains(u.shoot.fieldCard110(), u.shoot.light.direction()) || !strings.Contains(editText(u.controls[shootText110]), "布光建议") {
		t.Fatal("manual lighting did not update the guide")
	}
	lamp := u.shoot.light
	set(5, "110")
	if !u.shoot.plan.HasCamera || u.shoot.plan.CameraCM < 109.9 || u.shoot.plan.CameraCM > 110.1 {
		t.Fatal("height", u.shoot.plan.CameraCM)
	}
	set(6, "NaN")
	if e = u.action(shootSave110); e == nil {
		t.Fatal("bad value")
	}
	set(6, "30")
	cmd(shootSave110)
	cmd(shootSave110)
	b, e = readStudies()
	if e != nil {
		t.Fatal(e)
	}
	note := b.Items[u.shot.rec.Digest].Text
	if !strings.HasPrefix(note, "手写笔记") || strings.Count(note, "机位推演") != 1 || strings.Contains(note, pics[0]) {
		t.Fatal("notes", note, u.notice)
	}
	// Reopen the saved calibration from a different, empty profile.
	exported, _, e := collectJourney110(shareNotes110)
	if e != nil {
		t.Fatal(e)
	}
	files, _, e := journeyFiles110(t.TempDir(), exported.Payload)
	if e != nil {
		t.Fatal(e)
	}
	var imported studyBook
	if e = json.Unmarshal(files[photoNotebookFile], &imported); e != nil {
		t.Fatal(e)
	}
	if entry := imported.Items[u.shot.rec.Digest]; entry.Path != "" || entry.Text != note {
		t.Fatal("portable note lost calibration or kept the source path")
	}
	u.book.Items[u.shot.rec.Digest] = imported.Items[u.shot.rec.Digest]
	cmd(shootReset110)
	cmd(shootRecall110)
	if u.shoot.light != lamp || u.shoot.plan.Azimuth != 30 || !u.shoot.plan.HasDistance || u.shoot.input.CameraCM != 110 {
		t.Fatal("note recall failed", u.notice)
	}
	invalid := u.book.Items[u.shot.rec.Digest]
	invalid.Text = strings.ReplaceAll(invalid.Text, "站位 °=30", "站位 °=400")
	u.book.Items[u.shot.rec.Digest] = invalid
	if u.recallShoot110() == nil || u.shoot.plan.Azimuth != 30 {
		t.Fatal("invalid note overwrote plan")
	}
	if e = os.WriteFile(pics[0], []byte("changed"), 0600); e != nil {
		t.Fatal(e)
	}
	if e = u.action(shootSave110); e == nil {
		t.Fatal("accepted replaced file")
	}
	cmd(psNext)
	if editText(u.controls[shootField110]) != "" || u.shoot.mark != 0 || u.shoot.light.manual {
		t.Fatal("stale annotations")
	}
	cmd(shootReturn110)
	if u.tab != psMentor {
		t.Fatal("return")
	}
	cmd(psShoot110)
	if u.tab != psShoot110 {
		t.Fatal("mentor link")
	}
	closeShoot110()
	if photoStudio != nil {
		t.Fatal("private window")
	}
}
