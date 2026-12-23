package desktop

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"photo-rotator/internal/photolab"
)

func TestPhotoCoachLight(t *testing.T) {
	u := coachUI{}
	u.resetLight()
	for y, name := range map[int32]string{165: "逆光", 265: "侧光", 365: "顺光"} {
		u.points[0] = point{714, y}
		if name == "侧光" {
			u.points[0].X = 575
		}
		if _, got, _ := coachAngle(u.points); got != name {
			t.Fatal(y, got)
		}
	}
}
func TestPhotoCoachNativeOffscreen(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	priorBase, priorPrefs, priorPlan := appBase, prefs, plan
	priorProtected := localProtection.Swap(true)
	defer func() { appBase, prefs, plan = priorBase, priorPrefs, priorPlan; localProtection.Store(priorProtected) }()
	appBase = t.TempDir()
	prefs = preferences{}
	plan = AutomationPlan{}
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if e := register(coachClass, coachProc, whiteBrush); e != nil && !errors.Is(e, syscall.Errno(1410)) {
		t.Fatal(e)
	}
	coachRegistered = true
	h, e := createWindow(0x08000080, coachClass, title, wsPopup|0x02000000, -18000, -18000, 942, 584, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	u := &coachUI{ex: photolab.EXIF{Camera: "C", Focal: 85, Equivalent: 85, Aperture: 1.8}}
	u.setup(h, 0)
	defer closePhotoCoach()
	cmd := func(id uintptr) { send(h, wmCommand, id, 0) }
	cmd(coAdd)
	for i, s := range []string{"CameraAlpha", "ZoomPrime", "1.5", "50", "100", "2.8", "softbox"} {
		setText(u.fields[i], s)
	}
	cmd(coSave)
	if u.page != 1 || u.index != 0 {
		t.Fatalf("save failed %s", u.notice)
	}
	g, err := loadCoachGear()
	if err != nil || len(g.Kits) != 1 || g.Kits[0].Lighting != "softbox" {
		t.Fatal("reload", g, err)
	}
	if b, err := os.ReadFile(dataPath(coachData)); err != nil || bytes.Contains(b, []byte("ZoomPrime")) {
		t.Fatal("unencrypted", err)
	}
	setText(u.fields[8], "1.2")
	if _, _, err := u.simulation(); err == nil {
		t.Fatal("bad aperture accepted")
	}
	cmd(coRestore)
	if _, o, err := u.simulation(); err != nil || math.Abs(o.Equivalent-85) > 0.001 {
		t.Fatal("missing restored simulation", o, err)
	}
	u.lightEvent(0x201, u.points[0])
	u.lightEvent(0x202, point{545, 180})
	if u.drag != -1 || u.points[0].X != 546 {
		t.Fatal("drag", u.drag, u.points[0])
	}
	cmd(coReset)
	if u.points[0].X != 594 {
		t.Fatal("reset")
	}
	cmd(coQA)
	cmd(coCloseup)
	if !strings.Contains(editText(u.result), "景深") {
		t.Fatal(editText(u.result))
	}
	cmd(coModelAsk)
	if u.page != 3 || u.cancel != nil {
		t.Fatal("no model should run without setup")
	}
	dc, _, _ := user.NewProc("GetDC").Call(h)
	for _, id := range []uintptr{coKit, coSim, coQA, coModels} {
		cmd(id)
		u.paint(dc)
	}
	user.NewProc("ReleaseDC").Call(h, dc)
	before := photoStudio
	defer func() { photoStudio = before }()
	photoStudio = &studyUI{}
	path := filepath.Join(appBase, "local.jpg")
	sample, err := welcomeArt.ReadFile("welcome/3.jpg")
	if err != nil || os.WriteFile(path, sample, 0600) != nil {
		t.Fatal("local sample fixture", err)
	}
	photoStudio.shot = studyShot{path: path, ready: true, rec: photoRecord{Digest: strings.Repeat("a", 64), EXIF: photolab.EXIF{Camera: "CameraBeta"}}}
	pending, cancel := context.WithCancel(context.Background())
	answered := make(chan string, 1)
	u.cancel, u.done = cancel, answered
	answered <- "obsolete answer"
	u.tickModel()
	if pending.Err() == nil || u.path != path || u.ex.Camera != "CameraBeta" || editText(u.question) != "" || strings.Contains(editText(u.result), "obsolete") {
		t.Fatal("photo change did not invalidate old request")
	}
	cmd(coQA)
	cmd(coSuggest)
	if !strings.Contains(editText(u.result), "检查") && !strings.Contains(editText(u.result), "高光") {
		t.Fatal("missing local review", editText(u.result))
	}
	cmd(coPortrait13)
	if u.portrait13 == nil {
		t.Fatal("portrait request was not started")
	}
	photoStudio.shot.path = ""
	if u.currentFile() {
		t.Fatal("old thumbnail accepted after room advanced")
	}
	prefs.Safety = true
	send(h, wmTimer, 82, 0)
	if photoCoachWindow() != 0 {
		t.Fatal("not closed on privacy mode")
	}
}
func TestPhotoCoachPreview(t *testing.T) {
	im := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		for y := 0; y < 4; y++ {
			im.SetRGBA(x, y, color.RGBA{0, 0, 255, 255})
		}
	}
	jpegData, err := coachJPEG(im)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := jpeg.Decode(bytes.NewReader(jpegData))
	if err != nil {
		t.Fatal(err)
	}
	r, _, b, _ := decoded.At(1, 1).RGBA()
	if r < b || im.RGBAAt(1, 1).R != 0 {
		t.Fatal("BGRA conversion or thumbnail mutation")
	}
	if bytes.Contains(jpegData, []byte("Exif")) {
		t.Fatal("metadata leak")
	}
}

// Run a tiny local stand-in instead of distributing a model or relying on
// a user installation. Verify arguments, cancel a live process, and make
// sure the temporary thumbnails and prompts have been removed before return.
func TestPhotoCoachModelCLI(t *testing.T) {
	if testing.Short() {
		t.Skip("build CLI fixture")
	}
	root := t.TempDir()
	main := filepath.Join(root, "fake.go")
	fixture := `package main
import("fmt";"os";"strings";"time")
func main(){
 args:=os.Args
 if len(args)!=16||args[1]!="--offline"||args[2]!="-m"||args[4]!="--mmproj"||args[6]!="--image"||args[8]!="-f"||strings.Contains(strings.Join(args," "),"PRIVATE")||os.Getenv("LLAMA_ARG_RPC")!=""||os.Getenv("HTTPS_PROXY")!=""||os.Getenv("LLAMA_ARG_OFFLINE")!="1"{os.Exit(31)}
 if b,e:=os.ReadFile(args[7]);e!=nil||string(b)!="thumb"{os.Exit(32)}
 q,err:=os.ReadFile(args[9]);if err!=nil{os.Exit(33)}
 if string(q)=="wait"{os.WriteFile("ready",[]byte("1"),0600);time.Sleep(10*time.Second)}
 fmt.Print("收到 ",string(q))
}`
	if err := os.WriteFile(main, []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	m := coachModel{exe: filepath.Join(root, "llama-mtmd-cli.exe"), weights: filepath.Join(root, "模型.gguf"), projector: filepath.Join(root, "vision.gguf")}
	if b, err := exec.Command("go", "build", "-o", m.exe, main).CombinedOutput(); err != nil {
		t.Fatal(err, string(b))
	}
	f, sum, err := lockCoachTool(m.exe)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	m.digest = sum
	for _, p := range []string{m.weights, m.projector} {
		if err := os.WriteFile(p, []byte("GGUF"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("LLAMA_ARG_RPC", "127.0.0.1")
	t.Setenv("HTTPS_PROXY", "localhost:9000")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := runCoachModel(ctx, m, root, []byte("thumb"), "PRIVATE 提问")
	if err != nil || out != "收到 PRIVATE 提问" {
		t.Fatal(out, err)
	}
	done := make(chan error, 1)
	go func() { _, e := runCoachModel(ctx, m, root, []byte("thumb"), "wait"); done <- e }()
	for {
		if _, e := os.Stat(filepath.Join(root, "ready")); e == nil {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("test process failed to start")
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
	if e := <-done; e == nil || !strings.Contains(e.Error(), "取消") {
		t.Fatal("cancellation", e)
	}
	if found, err := filepath.Glob(filepath.Join(root, "wf-coach-*")); err != nil || len(found) > 0 {
		t.Fatal("temp leak", found, err)
	}
	m.digest[0] ^= 1
	if _, err := runCoachModel(context.Background(), m, root, []byte("thumb"), ""); err == nil || !strings.Contains(err.Error(), "变化") {
		t.Fatal("changed executable accepted", err)
	}
	if validCoachWeights(`\\server\network\weights.gguf`) {
		t.Fatal("UNC accepted")
	}
	if _, _, err := lockCoachTool(filepath.Join(root, "other.exe")); err == nil {
		t.Fatal("wrong command accepted")
	}
}
