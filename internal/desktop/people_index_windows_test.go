package desktop

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func personFixture(key, name string, a, b byte) personPhoto {
	v := make([]byte, 128)
	v[0], v[1] = a, b
	r := personPhoto{Path: key, Digest: "sha-" + key, Faces: []indexedFace{{Area: [4]float64{.2, .2, .3, .4}, Vector: v}}}
	if name != "" {
		r.Names = photoNames{{Name: name, Source: "IPTC"}}
	}
	return r
}
func TestPeopleFirstIdentityThenNames(t *testing.T) {
	group := func(rows ...personPhoto) []personMember {
		var out []personMember
		for _, r := range rows {
			out = append(out, r.entries(true)...)
		}
		if e := groupPeople(context.Background(), out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	a := personFixture("a", "", 100, 0)
	b := personFixture("b", "小林", 98, 2)
	c := personFixture("c", "小林", 0, 100)
	d := personFixture("d", "", 0, 95)
	s := group(a, b, c, d)
	if s[0].Name != "小林" || s[0].Name != s[1].Name || s[2].Name == s[1].Name || s[2].Name != s[3].Name {
		t.Fatal("metadata incorrectly decided grouping", s)
	}
	c.Faces[0].Vector = b.Faces[0].Vector
	c.Names[0].Name = "另一个标注"
	if s = group(a, b, c); s[0].Name != s[2].Name || s[0].Source != "姓名冲突" {
		t.Fatal("conflicting annotations")
	}
	if s = group(a, personFixture("uncertain", "", 43, 90)); s[1].Suggest != s[0].Name || s[1].Name == s[0].Name {
		t.Fatal("low confidence")
	}
	a.Faces = append(a.Faces, b.Faces[0])
	if s = group(a); s[0].Name == s[1].Name {
		t.Fatal("merged people in group photo")
	}
	a.Names = photoNames{{"甲", "IPTC", [4]float64{}}, {"乙", "IPTC", [4]float64{}}}
	if s = group(a); len(s) != 4 || s[2].Hint != "" || s[3].Hint != "" {
		t.Fatal("bound unpositioned group names")
	}
	a.Faces[1].Area = [4]float64{.7, .25, .2, .4}
	a.Names[0].Area = a.Faces[1].Area
	a.Names[1].Area = a.Faces[0].Area
	if s = group(a); len(s) != 2 || s[1].Name != "甲" || s[0].Name != "乙" {
		t.Fatal("region match")
	}
	a.Manual = map[string]string{"face/1": "新名字", "face/0": ""}
	if s = group(a); len(s) != 1 || s[0].Name != "新名字" {
		t.Fatal("correction")
	}
	if s := a.entries(false); len(s) != 2 || s[0].feature != nil {
		t.Fatal("metadata-only mode")
	}
}
func TestPeopleOptInEncryptedIndex(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	dir := t.TempDir()
	current.Directories = []string{dir}
	path := catTestPNG(t, dir, "fixture.png", 155, 108, color.RGBA{10, 20, 40, 255})
	name := "人物示例甲"
	xmp := []byte(`<rdf:Description xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#" xmlns:iptc="http://iptc.org/std/Iptc4xmpExt/2008-02-29/"><iptc:PersonInImage><rdf:Bag><rdf:li>` + name + `</rdf:li></rdf:Bag></iptc:PersonInImage></rdf:Description>`)
	if e := os.WriteFile(path+".xmp", xmp, 0600); e != nil {
		t.Fatal(e)
	}
	if e := catalogStart(appBase, current.Directories); e != nil {
		t.Fatal(e)
	}
	defer catalogStop()
	catTestWait(t, 10, func(it []CatalogItem) bool { return len(it) == 1 && it[0].Quality > 0 })
	peopleStart(appBase)
	defer peopleStop()
	peopleTick(time.Now().Add(time.Hour))
	folder := filepath.Join(appBase, peopleDir)
	if _, e := os.Stat(folder); !os.IsNotExist(e) || people.mode != 0 {
		t.Fatal("did not default off")
	}
	if e := peopleConsent(1, false); e != nil {
		t.Fatal(e)
	}
	result := <-people.result
	people.cancel()
	people.result = nil
	people.cancel = nil
	if result.err != nil || len(result.members) != 1 || result.members[0].Name != name || people.progress.faces.Load() != 0 {
		t.Fatal("names", result.err, len(result.members))
	}
	if e := peopleEdit(appBase, result.members, "修改后的名字"); e != nil {
		t.Fatal(e)
	}
	peopleStop()
	peopleStart(appBase)
	if people.mode != 1 {
		t.Fatal("policy")
	}
	db, e := peopleDB(appBase)
	if e != nil {
		t.Fatal(e)
	}
	row, e := peopleRead(db, path)
	if e != nil || row.entries(false)[0].Name != "修改后的名字" {
		db.close()
		t.Fatal("lost annotation", e)
	}
	db.close()
	raw, e := os.ReadFile(filepath.Join(folder, "people.sqlite3"))
	if e != nil || bytes.Contains(raw, []byte(name)) || bytes.Contains(raw, []byte(path)) || bytes.Contains(raw, []byte("修改后的名字")) {
		t.Fatal("unsealed data")
	}
	if e = peopleConsent(0, false); e != nil {
		t.Fatal(e)
	}
	if people.mode != 0 {
		t.Fatal("disable")
	}
	if e = peopleConsent(0, true); e != nil {
		t.Fatal(e)
	}
	if files, e := os.ReadDir(folder); e != nil || len(files) != 0 {
		t.Fatal("data retained")
	}
	if _, e = os.Stat(path); e != nil {
		t.Fatal("original")
	}
	for _, s := range archiveFiles {
		if strings.Contains(s, "people") {
			t.Fatal("private album exported")
		}
	}
}
func TestPeopleNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !peopleRegistered {
		if e := register(peopleClass, peopleProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		peopleRegistered = true
	}
	h, e := createWindow(0x08000080, peopleClass, "", wsPopup|0x02000000, -18000, -18000, 962, 608, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	old := mainWindow
	mainWindow = h
	defer func() { mainWindow = old; peopleStop() }()
	setupPeople(h)
	u := peopleView
	if people.mode != 0 {
		t.Fatal("initial state")
	}
	u.permissions(true)
	if dir := os.Getenv("WF_PEOPLE_CAPTURE"); dir != "" {
		user.NewProc("ShowWindow").Call(h, 4)
		capturePlayer(t, filepath.Join(dir, "privacy.png"), 962, 608)
	}
	people.mode = 2
	u.reset()
	var rows []personMember
	for i, k := range c.paths[:6] {
		r := c.rows[k]
		rows = append(rows, personMember{Path: r.Path, Digest: r.Digest, Name: []string{"示例甲", "示例乙"}[i%2], Source: "测试标记"})
	}
	u.show(rows)
	if len(u.albums) != 2 || len(u.indexes) != 2 {
		t.Fatal("page")
	}
	if dir := os.Getenv("WF_PEOPLE_CAPTURE"); dir != "" {
		u.permissions(true)
		time.Sleep(300 * time.Millisecond)
		u.tick()
		capturePlayer(t, filepath.Join(dir, "albums.png"), 962, 608)
	}
	u.filter(2)
	if len(u.indexes) != 3 {
		t.Fatal("album filter")
	}
	peoplePrivate()
	if peopleView != nil {
		t.Fatal("privacy")
	}
}

func TestPeopleLocalEndToEnd(t *testing.T) {
	path := os.Getenv("WF_CROP_FIXTURE")
	if path == "" {
		t.Skip("opt-in public astronaut fixture")
	}
	privateTest(t)
	dir := t.TempDir()
	f, e := os.Open(path)
	if e != nil {
		t.Fatal(e)
	}
	img, e := png.Decode(f)
	f.Close()
	if e != nil {
		t.Fatal(e)
	}
	// Two different encodings of a public test picture, no name metadata.
	for i, name := range []string{"one.jpg", "two.jpg"} {
		w, e := os.Create(filepath.Join(dir, name))
		if e != nil {
			t.Fatal(e)
		}
		frame := img
		if i == 1 {
			bounds := img.Bounds().Inset(14)
			frame = img.(interface {
				SubImage(image.Rectangle) image.Image
			}).SubImage(bounds)
		}
		e = jpeg.Encode(w, frame, &jpeg.Options{Quality: 90 - i*25})
		w.Close()
		if e != nil {
			t.Fatal(e)
		}
	}
	current.Directories = []string{dir}
	if e := catalogStart(appBase, current.Directories); e != nil {
		t.Fatal(e)
	}
	defer catalogStop()
	catTestWait(t, 15, func(it []CatalogItem) bool { return len(it) == 2 && it[0].Quality > 0 && it[1].Quality > 0 })
	c := catalogLive.Load()
	scan := func(want int64) []personMember {
		cxt, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		progress := &peopleProgress{}
		result := peopleScan(cxt, appBase, c, 2, true, progress)
		if result.err != nil || progress.faces.Load() != want || len(result.members) != 2 {
			t.Fatal("local scan", result.err, result.skipped, progress.faces.Load(), len(result.members))
		}
		return result.members
	}
	rows := scan(2)
	if rows[0].Name != rows[1].Name || !strings.HasPrefix(rows[0].Name, "未命名") {
		t.Fatal("same face without metadata")
	}
	if e := peopleEdit(appBase, rows[:1], "演示人物"); e != nil {
		t.Fatal(e)
	}
	rows = scan(0)
	if rows[0].Name != "演示人物" || rows[1].Name != rows[0].Name {
		t.Fatal("confirmed group")
	}
	if e := peopleEdit(appBase, rows[1:], "单独 · 测试"); e != nil {
		t.Fatal(e)
	}
	rows = scan(0)
	if rows[0].Name == rows[1].Name {
		t.Fatal("split not respected")
	}
}
