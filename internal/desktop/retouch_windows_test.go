package desktop

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"
)

func TestRetouchZoomSplit(t *testing.T) {
	u := rtUI{width: 1100, height: 660}
	for _, v := range []rect{{12, 92, 3012, 900}, {-2238, -100, 762, 600}, {200, 92, 574, 485}} {
		u.view = v
		l, r := max(v.Left, int32(12)), min(v.Right, int32(762))
		u.split = rtSplitScale / 2
		if u.splitX() != (l+r)/2 {
			t.Fatal("off center", v, u.splitX())
		}
		for _, x := range []int32{l - 50, l + 37, r - 37, r + 50} {
			u.dragSplit(x)
			if u.splitX() != min(r-1, max(l, x)) {
				t.Fatal("drag", v, x, u.splitX())
			}
		}
	}
}

func TestRetouchTexture(t *testing.T) {
	const w = 400
	p := rtPhoto{src: make([]byte, w*w*4), size: renderSize{w, w}}
	var m rtMesh
	for i := range m {
		m[i] = rtXY{200, 200}
	}
	for j, k := range rtOutline {
		a := 2 * math.Pi * float64(j) / float64(len(rtOutline))
		m[k] = rtXY{200 + 155*math.Cos(a), 200 + 155*math.Sin(a)}
	}
	for j, k := range rtExclude[0] {
		a := 2 * math.Pi * float64(j) / float64(len(rtExclude[0]))
		m[k] = rtXY{165 + 23*math.Cos(a), 148 + 12*math.Sin(a)}
	}
	p.faces = []rtMesh{m}
	for i := range w * w {
		x := i % w
		v := 140 + 8*(x%2) + int(7*math.Sin(float64(x)*.4))
		copy(p.src[i*4:], []byte{byte(v - 15), byte(v), byte(v + 35), 255})
	}
	got, _ := p.render(rtEdit{}, false, 0)
	if !bytes.Equal(p.src, got) {
		t.Fatal("zero changed")
	}
	s := rtNatural
	s.Repair = [3]int{}
	s.Glow = 0
	s.Values = [6]int{100, 100, 0, 0, 0, 0}
	dst, mask := p.render(rtEdit{Base: s}, true, 0)
	if bytes.Equal(dst, p.src) || mask[148*w+165] != 0 || mask[0] != 0 || mask[230*w+220] == 0 {
		t.Fatal("face or eye mask")
	}
	texture := func(p []byte) int {
		a := 0
		for x := 140; x < 260; x++ {
			a += (1 - 2*(x%2)) * int(p[4*(230*w+x)])
		}
		return a
	}
	if math.Abs(float64(texture(dst))/float64(texture(p.src))) < .82 {
		t.Fatal("lost texture")
	}
	_, mask = p.render(rtEdit{Base: s, Strokes: []rtStroke{{220, 230, 15, .5, true, 0}}}, true, 0)
	if mask[230*w+220] != 0 {
		t.Fatal("erase")
	}
	// A face-specific edit must leave the other person untouched.
	other := m
	for i := range other {
		other[i].x += w
	}
	pair := rtPhoto{src: bytes.Repeat(p.src, 2), size: renderSize{2 * w, w}, faces: []rtMesh{m, other}}
	two, _ := pair.render(rtEdit{Faces: map[int]rtSettings{1: s}}, false, 1)
	if bytes.Equal(two, pair.src) {
		t.Fatal("second face not processed")
	}
	for y := 0; y < w; y++ {
		start := y * 2 * w * 4
		if !bytes.Equal(two[start:start+w*4], pair.src[start:start+w*4]) {
			t.Fatal("edit leaked to other person")
		}
	}
}
func TestRetouchPublicationRecovery(t *testing.T) {
	privateTest(t)
	path := filepath.Join(t.TempDir(), "finished.png")
	data := []byte("already published")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	q := rtQueue{Items: []rtItem{{Output: path}}, Digest: fmt.Sprintf("%x", sha256.Sum256(data))}
	if err := q.save(); err != nil {
		t.Fatal(err)
	}
	var loaded rtQueue
	if err := readJSON(rtJournal, &loaded); err != nil {
		t.Fatal(err)
	}
	if err := loaded.step(); err != nil || !loaded.Items[0].Done || loaded.Cursor != 1 {
		t.Fatal(err, loaded)
	}
	if rtMatches(path, "bad digest") {
		t.Fatal("unverified output accepted")
	}
}

// The preview and export each create a DirectML session on a cold start.
// Wait for both workers before closing the window or deleting the source files.
func waitRetouchCheckpoint(t *testing.T, u *rtUI) {
	t.Helper()
	start := time.Now()
	for time.Since(start) < 90*time.Second {
		u.tick()
		if !u.running && !u.loading {
			t.Logf("preview and export completed in %s", time.Since(start))
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("retouch timeout: exporting=%v loading=%v notice=%s", u.running, u.loading, u.notice)
}

func TestRetouchResume(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	initStyle()
	defer freeStyle()
	dir := t.TempDir()
	for _, d := range []string{"", "子目录", "精修"} {
		sub := filepath.Join(dir, d)
		os.MkdirAll(sub, 0700)
		catTestPNG(t, sub, "照片.png", 120, 100, color.RGBA{132, 110, 90, 255})
	}
	a, e := rtCollect([]string{dir}, true, "", rtNatural)
	if e != nil || len(a) != 2 {
		t.Fatal(e, len(a))
	}
	if ok, err := navCommand(idRetouch); !ok || err != nil {
		t.Fatal(ok, err)
	}
	defer func() {
		if rtWindow != nil {
			send(rtWindow.h, 0x10, 0, 0)
		}
	}()
	u := rtWindow
	// Windows can clamp the requested 1100px client width on small desktops.
	var initial rect
	if ok, _, err := user.NewProc("GetClientRect").Call(u.h, uintptr(unsafe.Pointer(&initial))); ok == 0 {
		t.Fatal(err)
	}
	user.NewProc("ShowWindow").Call(u.h, 3)
	user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
	zoomed, _, _ := user.NewProc("IsZoomed").Call(u.h)
	if zoomed == 0 || u.hit[9].Right != u.width-13 || u.hit[9].Top != u.height-67 || u.hit[50].Left != u.width-219 || u.canvas().Bottom != u.hit[20].Top-4 {
		t.Fatalf("maximize layout %dx%d %+v", u.width, u.height, u.hit)
	}
	user.NewProc("ShowWindow").Call(u.h, 9)
	zoomed, _, _ = user.NewProc("IsZoomed").Call(u.h)
	if zoomed != 0 || u.width != initial.Right || u.height != initial.Bottom {
		t.Fatalf("restore %dx%d, initial %+v", u.width, u.height, initial)
	}
	u.items = a
	u.selectItem(0)
	if e = u.start(false); e != nil {
		t.Fatal(e)
	}
	u.start(false)
	waitRetouchCheckpoint(t, u)
	if u.count != 1 || !u.paused || u.failed != 1 {
		t.Fatal(u.count, u.paused, u.failed)
	}
	send(u.h, 0x10, 0, 0)
	if e = openRetouch(); e != nil {
		t.Fatal(e)
	}
	u = rtWindow
	if u.count != 1 || !u.paused {
		t.Fatal("lost checkpoint")
	}
	u.start(false)
	waitRetouchCheckpoint(t, u)
	if u.count != 2 || u.failed != 2 {
		t.Fatal("failed files not tracked")
	}
}
func TestRetouchPortrait(t *testing.T) {
	src := os.Getenv("WF_RT_FIXTURE")
	if src == "" {
		t.Skip("optional design portrait")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	initStyle()
	defer freeStyle()
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	im, err := png.Decode(f)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "肖像.png")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("WF_RT_RAW") == "" {
		im = im.(interface {
			SubImage(image.Rectangle) image.Image
		}).SubImage(image.Rect(30, 186, 1010, 752))
	}
	err = png.Encode(out, im)
	out.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err = openRetouch(); err != nil {
		t.Fatal(err)
	}
	u := rtWindow
	defer func() {
		if rtWindow != nil {
			send(rtWindow.h, 0x10, 0, 0)
		}
	}()
	u.items, err = rtCollect([]string{dir}, false, "", rtCommercial)
	if err != nil {
		t.Fatal(err)
	}
	u.selectItem(0)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading })
	if u.photo == nil || len(u.photo.faces) == 0 {
		if u.photo != nil {
			t.Log("missed", u.photo.missed)
		}
		t.Fatal(u.notice)
	}
	if u.photo.seg == nil {
		t.Fatal("missing skin model", u.photo.warning)
	}
	q0 := u.photo.faces[0][205]
	sx, sy := int(q0.x), int(q0.y)
	faceProb, _, _ := u.photo.seg.sample(sx, sy, u.photo.src[(sy*u.photo.size.w+sx)*4:])
	t.Log("cheek probability", faceProb, "GPU", u.photo.gpu)
	if faceProb < .40 {
		t.Fatal("skin segmentation", faceProb)
	}
	if bytes.Equal(u.pixels, u.photo.src) {
		t.Fatal("no change")
	}
	u.action(105)
	u.action(15)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty })
	clean := bytes.Clone(u.pixels)
	for id := 106; id <= 108; id++ {
		if err := u.action(id); err != nil {
			t.Fatal(err)
		}
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
		if u.inspect != id-105 || !u.texture || u.hit[id].Left == 0 || !bytes.Equal(clean, u.pixels) {
			t.Fatal("inspection changed preview", id)
		}
	}
	if u.settings() != rtCommercial {
		t.Fatal("default preset")
	}
	u.action(108)
	u.parameter(rtAdaptive, 0)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty })
	if u.inspect != 0 || bytes.Equal(clean, u.pixels) {
		t.Fatal("adaptive control")
	}
	u.parameter(rtAdaptive, 90)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty })
	if !bytes.Equal(clean, u.pixels) {
		t.Fatal("non-deterministic texture")
	}
	var before, after float64
	for y := max(1, sy-20); y < min(u.photo.size.h-1, sy+20); y++ {
		for x := max(1, sx-20); x < min(u.photo.size.w-1, sx+20); x++ {
			k := 4 * (y*u.photo.size.w + x)
			before += math.Abs(rtResidual(u.photo.src, k, 4*u.photo.size.w))
			after += math.Abs(rtResidual(clean, k, 4*u.photo.size.w))
		}
	}
	if before > 0 {
		t.Logf("cheek high frequency ratio %.3f", after/before)
		if after < .8*before {
			t.Fatal("lost cheek texture")
		}
	}
	u.action(109)
	for id := 110; id <= 112; id++ {
		if err := u.action(id); err != nil {
			t.Fatal(err)
		}
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
		if !u.beauty || u.settings() != rtLook(id-109) || u.hit[id].Right == 0 || u.hit[57].Right == 0 {
			t.Fatal("style panel", id)
		}
	}
	u.action(110)
	u.parameter(0, 0)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty })
	if !bytes.Equal(u.pixels, u.photo.src) {
		t.Fatal("zero strength not original")
	}
	u.parameter(0, 88)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty })
	if bytes.Equal(u.pixels, clean) || bytes.Equal(u.pixels, u.photo.src) {
		t.Fatal("cream style not applied")
	}
	if path := os.Getenv("WF_BEAUTY_REF"); path != "" {
		beforeMatch := bytes.Clone(u.pixels)
		u.action(113)
		u.beginReference(path)
		waitPhotoLibrary(t, func() bool { u.tick(); return u.analyzing == nil && !u.loading && !u.dirty })
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
		if u.settings().Match.Target.Count == 0 || u.hit[116].Right == 0 || bytes.Equal(beforeMatch, u.pixels) {
			t.Fatal("reference", u.notice)
		}
		u.parameter(0, 0)
		waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty })
		if !bytes.Equal(beforeMatch, u.pixels) {
			t.Fatal("zero match")
		}
		u.parameter(0, 85)
		waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty })
		if err := u.action(121); err != nil {
			t.Fatal(err)
		}
		var saved []rtSettings
		if err := readJSON("portrait-styles.json", &saved); err != nil || len(saved) != 1 || saved[0] != u.settings() {
			t.Fatal("save reference", err)
		}
		repeat, _ := u.photo.render(rtEdit{Base: saved[0]}, false, 0)
		if !bytes.Equal(repeat, u.pixels) {
			t.Fatal("preset replay")
		}
	}
	u.action(100)
	user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
	if !u.special || u.hit[102].Right == 0 || u.hit[58].Right == 0 {
		t.Fatal("special panel")
	}
	for i := 101; i <= 104; i++ {
		if err := u.action(i); err != nil || (u.zoom == 0) != (i == 104) {
			t.Fatal("focus", i, err)
		}
	}
	original := bytes.Clone(u.pixels)
	u.parameter(3, 97)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty })
	if u.settings().Detail[3] != 97 || bytes.Equal(original, u.pixels) {
		t.Fatal("eye preview unchanged")
	}
	preview, _ := u.photo.render(u.items[0].Edit, false, 0)
	if !bytes.Equal(preview, u.pixels) {
		t.Fatal("preview mismatch")
	}
	u.action(29)
	u.action(39)
	if u.show {
		t.Fatal("brush should default to photo preview")
	}
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading })
	user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
	if u.factor <= 0 || u.show {
		t.Fatal("brush view")
	}
	for _, id := range []int{16, 17} {
		u.action(id)
		u.panX = float64(u.photo.size.w / 2)
		u.action(18)
		user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
		c := u.canvas()
		mid := (c.Left + c.Right) / 2
		pos := uintptr(mid) | uintptr((c.Top+c.Bottom)/2)<<16
		send(u.h, 0x201, 1, pos)
		if u.drag != 80 || !u.compare {
			t.Fatal("cannot grab zoomed divider", id, u.drag, u.view)
		}
		send(u.h, 0x200, 1, pos+75)
		send(u.h, 0x202, 0, pos+75)
		if u.splitX() != mid+75 || !u.compare {
			t.Fatal("zoomed divider did not track cursor", u.splitX())
		}
		before := u.panX
		send(u.h, 0x201, 1, pos)
		if u.drag != 81 {
			t.Fatal("expected hand", u.drag)
		}
		for j := 1; j <= 32; j++ {
			send(u.h, 0x200, 1, pos+uintptr(j))
		}
		send(u.h, 0x202, 0, pos+32)
		if u.panX != before-32/u.factor || !u.compare || u.splitX() != mid+75 {
			t.Fatal("pan", before, u.panX)
		}

		u.action(18)
	}
	u.action(14)
	user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
	q := u.photo.faces[0][205]
	x, y := int32(q.x*u.factor), int32(q.y*u.factor)
	coord := uintptr(x+u.view.Left) | uintptr(y+u.view.Top)<<16
	k := int(float64(y)/u.factor)*u.photo.size.w + int(float64(x)/u.factor)
	stroke := func(expected byte) {
		send(u.h, 0x201, 1, coord)
		if u.drag != 82 || u.show {
			t.Fatal("wrong live tool")
		}
		send(u.h, 0x200, 1, coord+5)
		if u.show || !u.brushChanged {
			t.Fatal("no live photo change while dragging")
		}
		during := bytes.Clone(u.pixels)
		for row := -6; row <= 6; row++ {
			pos := 4 * (k + row*u.photo.size.w - 6)
			if expected == 0 && !bytes.Equal(during[pos:pos+52], u.photo.src[pos:pos+52]) {
				t.Fatal("live erase")
			}
		}
		if expected == 255 {
			replay, _ := u.photo.render(u.items[u.index].Edit, false, 0)
			if !bytes.Equal(during, replay) {
				t.Fatal("live paint disagrees with export")
			}
		}
		send(u.h, 0x202, 0, coord+5)
		if !bytes.Equal(during, u.pixels) {
			t.Fatal("release changed preview")
		}
		waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading })
		if len(u.items[0].Edit.Strokes) != 0 {
			t.Fatal("local brush changed mask")
		}
	}
	stroke(0)
	for dy := -6; dy <= 6; dy++ {
		start := 4 * (k + dy*u.photo.size.w - 6)
		if !bytes.Equal(u.photo.src[start:start+52], u.pixels[start:start+52]) {
			t.Fatal("erase didn't restore source")
		}
	}
	u.action(38)
	u.action(18) // Switching out of split view by painting on the cheek.
	stroke(255)
	if u.compare || u.show {
		t.Fatal("paint hidden by comparison")
	}
	u.action(39)
	stroke(0)
	u.action(38)
	stroke(255)
	changed := 0
	for y := -6; y <= 6; y++ {
		for x := -6; x <= 6; x++ {
			j := k + y*u.photo.size.w + x
			if !bytes.Equal(u.photo.src[4*j:4*j+4], u.pixels[4*j:4*j+4]) {
				changed++
			}
		}
	}
	t.Log("changed pixels in 13x13 brush center", changed)
	if changed < 80 {
		t.Fatal("paint didn't apply")
	}
	once := bytes.Clone(u.pixels)
	stroke(255)
	twice := bytes.Clone(u.pixels)
	if bytes.Equal(once, twice) {
		t.Fatal("second pass had no effect")
	}
	wait := func() { waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading && !u.dirty }) }
	u.action(11)
	wait()
	if !bytes.Equal(once, u.pixels) {
		t.Fatal("undo failed")
	}
	u.action(12)
	wait()
	if !bytes.Equal(twice, u.pixels) {
		t.Fatal("redo failed")
	}
	u.action(41)
	wait()
	n := len(u.items[0].Edit.Local)
	if !u.show || u.tab != rtMask {
		t.Fatal("mask tab")
	}
	for _, id := range []int{39, 38} {
		u.action(id)
		send(u.h, 0x201, 1, coord)
		send(u.h, 0x202, 0, coord)
		wait()
		if (id == 39 && u.mask[k] != 0) || (id == 38 && u.mask[k] != 255) || len(u.items[0].Edit.Local) != n {
			t.Fatal("mask operation", id, u.mask[k])
		}
	}
	u.action(40)
	wait()
	if len(u.items[0].Edit.Strokes) != 0 || !bytes.Equal(twice, u.pixels) {
		t.Fatal("resetting mask affected retouch")
	}
	u.action(19)
	wait()
	if u.show || u.tab != rtLocal {
		t.Fatal("return to local")
	}
	if grab := os.Getenv("WF_RT_CAPTURE"); grab != "" {
		time.Sleep(250 * time.Millisecond)
		old := mainWindow
		mainWindow = u.h
		defer func() { mainWindow = old }()
		capturePlayer(t, grab, 1100, 660)
		u.action(41)
		waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading })
		capturePlayer(t, grab+".mask.png", 1100, 660)
	}
	u.start(false)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.running })
	if u.failed > 0 {
		t.Fatal(u.q.Items[0].Error)
	}
	data, err := os.ReadFile(u.q.Items[0].Output)
	if err != nil {
		t.Fatal(err)
	}
	if grab := os.Getenv("WF_RT_CAPTURE"); grab != "" {
		if err = os.WriteFile(grab+".output.png", data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil || decoded.Bounds().Dx() != u.photo.size.w || decoded.Bounds().Dy() != u.photo.size.h {
		t.Fatal("output resolution", err)
	}
	for y := 0; y < u.photo.size.h; y++ {
		for x := 0; x < u.photo.size.w; x++ {
			j := y*u.photo.size.w + x
			r, g, b, _ := decoded.At(j%u.photo.size.w, j/u.photo.size.w).RGBA()
			if byte(r>>8) != u.pixels[j*4+2] || byte(g>>8) != u.pixels[j*4+1] || byte(b>>8) != u.pixels[j*4] {
				t.Fatal("export disagrees with preview", x, y)
			}
		}
	}
	first := u.q.Items[0].Output
	second := filepath.Join(dir, "肖像B.png")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(second, raw, 0600); err != nil {
		t.Fatal(err)
	}
	u.items, err = rtCollect([]string{path, second}, false, "", rtNatural)
	if err != nil || len(u.items) != 2 {
		t.Fatal(err)
	}
	if err = u.start(false); err != nil {
		t.Fatal(err)
	}
	u.start(false)
	waitRetouchCheckpoint(t, u)
	if u.count != 1 || !u.paused || u.failed != 0 {
		t.Fatal(u.count, u.failed)
	}
	send(u.h, 0x10, 0, 0)
	if err = openRetouch(); err != nil {
		t.Fatal(err)
	}
	u = rtWindow
	if !u.paused || u.count != 1 {
		t.Fatal("failed to restore next photo")
	}
	u.start(false)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.running })
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading })
	if u.count != 2 || u.failed != 0 || !u.q.Items[1].Done {
		t.Fatal("bad resume", u.notice)
	}
	if data2, err := os.ReadFile(first); err != nil || !bytes.Equal(data, data2) {
		t.Fatal("overwrote prior output")
	}
	if _, err := os.Stat(filepath.Join(dir, "精修", "肖像_精修_v3.png")); !os.IsNotExist(err) {
		t.Fatal("duplicate output")
	}
	if filepath.Base(u.q.Items[0].Output) != "肖像_精修_v2.png" {
		t.Fatal(u.q.Items[0])
	}
}
func TestRetouchSpotAndGlow(t *testing.T) {
	const w = 320
	p := rtPhoto{size: renderSize{w, w}, src: make([]byte, 4*w*w)}
	lum := make([]float32, w*w)
	mask := make([]float32, w*w)
	skin := make([]float32, w*w)
	for i := range lum {
		v := byte(160 + i%3)
		x, y := i%w, i/w
		if (x-120)*(x-120)+(y-150)*(y-150) < 25 {
			v = 52
		}
		if (x-200)*(x-200)+(y-150)*(y-150) < 9 {
			v = 136
		}
		if x == 80 {
			v = 40
		}
		for c := range 3 {
			p.src[i*4+c] = v
		}
		lum[i] = float32(v)
		mask[i] = 1
		skin[i] = 1
	}
	dst := bytes.Clone(p.src)
	p.repairSpots(dst, lum, mask, skin, w, w, 0, 0, 400, [3]int{95, 88, 0})
	if lum[150*w+120] < 145 || lum[150*w+200] < 149 || lum[150*w+80] != 40 {
		t.Fatal("spot repair or hair preservation", lum[150*w+120], lum[150*w+200], lum[150*w+80])
	}
	if rtGlow(150, 160, 1, 75) < 6 || rtGlow(220, 250, 1, 100) != 0 || rtGlow(150, 160, 0, 100) != 0 {
		t.Fatal("glow rolloff")
	}
}
func TestRetouchLayerStrength(t *testing.T) {
	p := &rtPhoto{size: renderSize{1, 1}, src: []byte{12, 18, 22, 255}}
	a := &rtBrushLayer{box: renderBox{0, 0, 1, 1}, allowed: []float32{1}, local: []byte{200, 200, 200, 255}, coverage: make([]byte, 1), before: make([]byte, 4), base: []byte{100, 100, 100, 255}}
	dst := bytes.Clone(a.base)
	d := rtStroke{R: 3}
	pass := rtPass{Strength: 50}
	for _, want := range []byte{150, 175, 188} {
		a.beginLocal()
		for range 20 {
			a.localDab(p, pass, d, dst)
		}
		if dst[0] != want {
			t.Fatalf("strength %d want %d", dst[0], want)
		}
	}
	pass.Fixed = true
	for range 3 {
		a.beginLocal()
		a.localDab(p, pass, d, dst)
		if dst[0] != 150 {
			t.Fatal("fixed strength drift")
		}
	}
	pass.Restore = true
	a.beginLocal()
	a.localDab(p, pass, d, dst)
	if !bytes.Equal(dst, p.src) {
		t.Fatal("original not restored")
	}
	a.allowed[0] = 0
	pass.Restore = false
	a.beginLocal()
	if hit, _ := a.localDab(p, pass, d, dst); hit || !bytes.Equal(dst, p.src) {
		t.Fatal("protected feature changed")
	}
}
func TestRetouchFreeCanvas(t *testing.T) {
	p := &rtPhoto{size: renderSize{410, 240}, src: make([]byte, 410*240*4)}
	for i := 0; i < len(p.src); i += 4 {
		copy(p.src[i:], []byte{114, 137, 177, 255})
	}
	for _, x := range []int{1, 191, 192, 193, 388} {
		i := 4 * (120*410 + x)
		copy(p.src[i:], []byte{34, 48, 60, 255})
	}
	pass := rtPass{Free: true, Strength: 80, Dabs: []rtStroke{{X: 192, Y: 120, R: 14}, {X: 1, Y: 120, R: 14}, {X: 388, Y: 120, R: 14}}}
	e := rtEdit{Base: rtDewy, Local: []rtPass{pass}}
	dst, _ := p.render(e, false, 0)
	for _, x := range []int{1, 191, 192, 193, 388} {
		i := 4 * (120*410 + x)
		if dst[i] <= p.src[i] {
			t.Fatal("unpainted tile", x)
		}
	}
	pass.Restore = true
	e.Local = append(e.Local, pass)
	dst, _ = p.render(e, false, 0)
	if !bytes.Equal(dst, p.src) {
		t.Fatal("restore should recover source")
	}
	pass.Restore = false
	pass.Mask = true
	e.Local = nil
	e.Manual = []rtPass{pass}
	dst, m := p.render(e, true, 0)
	if m[120*410+192] != 255 || bytes.Equal(dst, p.src) {
		t.Fatal("mask without a face")
	}
	for _, scope := range []rtScope{{FaceOnly: true}, {SkinOnly: true}} {
		e.Manual[0].Scope = scope
		out, _ := p.render(e, false, 0)
		if !bytes.Equal(out, p.src) {
			t.Fatal("limit ignored")
		}
	}
}
func TestRetouchNoFaceExport(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	initStyle()
	defer freeStyle()
	dir := t.TempDir()
	path := filepath.Join(dir, "手绘.png")
	im := image.NewRGBA(image.Rect(0, 0, 360, 240))
	for y := range 240 {
		for x := range 360 {
			im.SetRGBA(x, y, color.RGBA{180, 135, 105, 255})
		}
	}
	im.SetRGBA(180, 120, color.RGBA{60, 40, 20, 255})
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = png.Encode(f, im); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if err = openRetouch(); err != nil {
		t.Fatal(err)
	}
	u := rtWindow
	defer send(u.h, 0x10, 0, 0)
	u.items, err = rtCollect([]string{path}, false, "", rtDewy)
	if err != nil {
		t.Fatal(err)
	}
	u.items[0].Edit.Options = rtOptions{Quality: 1, NoSkin: true}
	u.selectItem(0)
	u.action(29)
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.loading })
	if u.photo == nil || len(u.photo.faces) != 0 {
		t.Fatal(u.notice)
	}
	user.NewProc("RedrawWindow").Call(u.h, 0, 0, 0x101)
	pt := uintptr(u.view.Left+int32(180*u.factor)) | uintptr(u.view.Top+int32(120*u.factor))<<16
	send(u.h, 0x201, 1, pt)
	send(u.h, 0x202, 0, pt)
	if len(u.items[0].Edit.Local) != 1 {
		t.Fatal("hand tool refused", u.notice)
	}
	if err = u.start(false); err != nil {
		t.Fatal(err)
	}
	waitPhotoLibrary(t, func() bool { u.tick(); return !u.running })
	if u.failed != 0 {
		t.Fatal(u.q.Items[0].Error)
	}
	data, err := os.ReadFile(u.q.Items[0].Output)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	r, _, _, _ := decoded.At(180, 120).RGBA()
	if byte(r>>8) <= 60 || byte(r>>8) != u.pixels[(120*360+180)*4+2] {
		t.Fatal("manual export", r)
	}
}
func TestRetouchDetailDetection(t *testing.T) {
	path := os.Getenv("WF_RT_FIXTURE")
	if path == "" || os.Getenv("WF_RT_RAW") == "" {
		t.Skip("optional portrait")
	}
	p, err := rtLoad(path, rtEdit{Options: rtOptions{Quality: 2}})
	if err != nil || len(p.faces) != 1 || len(p.detail) != 1 || p.detail[0] == nil {
		t.Fatal("tiled detection", err, p.warning, len(p.faces))
	}
	a := p.faces[0][1]
	r := rtROI{int(a.x) - 310, int(a.y) - 450, 620, 760}
	b, err := rtLoad(path, rtEdit{Options: rtOptions{Quality: 1}, Regions: []rtROI{r}})
	if err != nil || len(b.faces) != 1 {
		t.Fatal("ROI refinement", err)
	}
	hair, _, hairScore := p.seg.sample(760, 32, p.src[(32*p.size.w+760)*4:])
	if hair > hairScore {
		t.Fatal("hair boundary")
	}
	t.Log("tiled face count", len(p.faces), "hair score", hairScore)
}
func TestRetouchManualScopes(t *testing.T) {
	const w = 320
	p := &rtPhoto{size: renderSize{w, w}, src: make([]byte, w*w*4)}
	var m rtMesh
	for j := range m {
		m[j] = rtXY{160, 160}
	}
	for i, k := range rtOutline {
		a := 2 * math.Pi * float64(i) / float64(len(rtOutline))
		m[k] = rtXY{160 + 100*math.Cos(a), 160 + 120*math.Sin(a)}
	}
	for i, k := range rtExclude[0] {
		a := 2 * math.Pi * float64(i) / float64(len(rtExclude[0]))
		m[k] = rtXY{133 + 18*math.Cos(a), 123 + 8*math.Sin(a)}
	}
	p.faces = []rtMesh{m}
	for i := range w * w {
		copy(p.src[4*i:], []byte{94, 120, 157, 255})
	}
	check := func(x, y int, scope rtScope, want bool) {
		t.Helper()
		d := rtStroke{X: float64(x), Y: float64(y), R: 2}
		sheet := rtSheet{}
		sheet.begin()
		pix := bytes.Clone(p.src)
		hit, _ := sheet.dab(p, rtPass{Strength: 100, Scope: scope}, d, pix, nil, false)
		if hit != want {
			t.Fatalf("unexpected scope at %d,%d: %+v", x, y, scope)
		}
	}
	check(12, 8, rtScope{}, true)
	check(12, 8, rtScope{FaceOnly: true}, false)
	check(133, 123, rtScope{}, true)
	check(133, 123, rtScope{Guard: true}, false)
	check(160, 191, rtScope{FaceOnly: true, Guard: true}, true)
	p.seg = &rtSeg{box: p.size.box(), rgb: make([]byte, 256*256*4), probs: make([][3]float32, 256*256)}
	for i := range p.seg.probs {
		if i%256 < 128 {
			p.seg.probs[i][1] = 1
		} else {
			p.seg.probs[i][2] = 1
		}
	}
	check(12, 8, rtScope{SkinOnly: true}, true)
	check(299, 8, rtScope{SkinOnly: true}, false)
}
