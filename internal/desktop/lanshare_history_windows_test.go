package desktop

import (
	"bytes"
	"image/color"
	"os"
	"path/filepath"
	"photo-rotator/internal/lanshare"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLANJournalRetention(t *testing.T) {
	privateTest(t)
	path := dataPath(lanJournalName)
	j := openLANJournal(path)
	file := catTestPNG(t, current.Directories[0], "原图.png", 20, 20, color.RGBA{1, 3, 4, 255})
	r := lanRecord{Transfer: lanshare.Transfer{Digest: strings.Repeat("a", 64), Ticket: "transfer", Device: lanshare.NewCode(), Address: "192.168.1.8"}, Path: file}
	j.add(r)
	r.Confirmed = true
	j.add(r)
	if len(j.rows) != 1 || !j.rows[0].Confirmed {
		t.Fatal("did not merge receipt")
	}
	if e := j.flush(time.Now()); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(path)
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte("原图")) {
		t.Fatal("not encrypted", e)
	}
	next := openLANJournal(path)
	if len(next.rows) != 1 || next.device != j.device || next.rows[0].Ticket != "" {
		t.Fatal("restart")
	}
	deadline := next.rows[0].At.Add(24 * time.Hour)
	if len(next.snapshot(deadline.Add(-time.Nanosecond))) != 1 {
		t.Fatal("early cleanup")
	}
	if e = next.flush(deadline); e != nil {
		t.Fatal(e)
	}
	if len(openLANJournal(path).rows) != 0 {
		t.Fatal("expired record retained")
	}
	if _, e = os.Stat(path + ".bak"); !os.IsNotExist(e) {
		t.Fatal("backup of history")
	}
	if _, e = os.Stat(file); e != nil {
		t.Fatal("original removed")
	}
}
func TestLANMultiFolderRecovery(t *testing.T) {
	cfg := autoFixture(t)
	a, b, c := cfg.Dirs[0], t.TempDir(), t.TempDir()
	current.Directories = []string{a, b, c}
	cfg.Dirs = []string{a, b}
	if cfg.destination() != a {
		t.Fatal("legacy destination")
	}
	cfg.Receive = c
	if cfg.validateRoots() == nil {
		t.Fatal("unselected destination")
	}
	cfg.Receive = b
	if e := cfg.validateRoots(); e != nil {
		t.Fatal(e)
	}
	if e := atomicJSON(dataPath(lanSettings), cfg); e != nil {
		t.Fatal(e)
	}
	initLANAuto("startup")
	if !slices.Equal(lanAuto.cfg.Dirs, cfg.Dirs) || lanAuto.cfg.destination() != b {
		t.Fatal("lost selection")
	}
	catTestPNG(t, a, "one.png", 10, 10, color.RGBA{1, 3, 4, 255})
	catTestPNG(t, c, "unshared.png", 20, 12, color.RGBA{1, 3, 4, 255})
	d := lanNewDisk(cfg.Dirs)
	hidden := filepath.Join(a, "未共享")
	if err := os.Mkdir(hidden, 0700); err != nil {
		t.Fatal(err)
	}
	catTestPNG(t, hidden, "excluded.png", 18, 12, color.RGBA{1, 2, 3, 255})
	d.limitToSelection(append(current.Directories, hidden))
	d.out = filepath.Join(cfg.destination(), "局域网同享")
	d.history = openLANJournal(dataPath(lanJournalName))
	ctx := t.Context()
	if _, e := d.scan(ctx); e != nil || len(d.List()) != 1 {
		t.Fatal("selection", e)
	}
	if d.CanReceive(lanshare.Progress{Bytes: 1 << 62}) {
		t.Fatal("insufficient space")
	}
	if e := os.Remove(b); e != nil {
		t.Fatal(e)
	}
	if cfg.validateRoots() != nil {
		t.Fatal("one missing disk blocks active folder")
	}
	if _, e := d.scan(ctx); e != nil || len(d.List()) != 1 || d.unavailable != 1 || d.CanReceive(lanshare.Progress{}) {
		t.Fatal("offline", e)
	}
	if e := os.Mkdir(b, 0700); e != nil {
		t.Fatal(e)
	}
	if _, e := d.scan(ctx); e != nil || d.unavailable != 0 || !d.CanReceive(lanshare.Progress{}) {
		t.Fatal("reconnect", e)
	}
	src := lanNewDisk([]string{c})
	src.scan(ctx)
	id := src.List()[0]
	f, ext, n, e := src.Open(ctx, id)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	if e = d.Save(ctx, id, ext, n, f); e != nil {
		t.Fatal(e)
	}
	if filepath.Dir(d.byID[id].path) != d.out {
		t.Fatal("wrong receiver")
	}
}
func TestLANDetailsNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cfg := autoFixture(t)
	prior := recentLAN
	recentLAN = nil
	defer func() { recentLAN = prior }()
	current.Directories = append(current.Directories, t.TempDir(), t.TempDir())
	initStyle()
	defer freeStyle()
	defer closeLANShare()
	if e := openLANShare(); e != nil {
		t.Fatal(e)
	}
	send(lanForm.buttons[lanManage], 0xf5, 0, 0)
	if ld == nil || len(ld.choices) != 1 || ld.destination != cfg.Dirs[0] {
		t.Fatal("initial selection")
	}
	send(ld.h, wmCommand, ldAll, 0)
	if len(ld.choices) != 3 {
		t.Fatal("select all", len(ld.choices))
	}
	setSelection(ld.combo, 2)
	ld.describe()
	if ld.destination != current.Directories[1] {
		t.Fatal("destination")
	}
	send(ld.list, 0x185, 0, 1)
	ld.pickRoots()
	if ld.destination != "" || ld.apply() == nil {
		t.Fatal("silently moved destination")
	}
	send(ld.h, wmCommand, 2, 0)
	if ld != nil || len(lanForm.selection.Dirs) != 1 {
		t.Fatal("cancel")
	}
	j := lanHistory()
	for i := range 18 {
		r := lanRecord{Transfer: lanshare.Transfer{Digest: strings.Repeat("c", 64), Address: "192.168.1.7", Received: i%2 == 0}, Path: filepath.Join(cfg.Dirs[0], "one.png")}
		if i >= 12 {
			r.Address = "192.168.1.8"
			r.Path = filepath.Join(cfg.Dirs[0], "two.png")
		}
		j.add(r)
	}
	send(lanForm.buttons[lanRecords], 0xf5, 0, 0)
	if ld == nil || len(ld.rows) != 18 || len(ld.peers) != 3 {
		t.Fatal("records")
	}
	send(ld.h, wmCommand, ldNext, 0)
	if ld.page != 1 {
		t.Fatal("next")
	}
	setSelection(ld.combo, 2)
	send(ld.h, wmCommand, ldPeer|1<<16, 0)
	if len(ld.rows) != 6 || ld.page != 0 {
		t.Fatal("peer filter")
	}
	setSelection(ld.filter, 2)
	send(ld.h, wmCommand, ldDirection|1<<16, 0)
	if len(ld.rows) != 3 || !ld.rows[0].Received {
		t.Fatal("direction")
	}
	setText(ld.query, "one")
	send(ld.h, wmCommand, ldRefresh, 0)
	if len(ld.rows) != 0 {
		t.Fatal("search")
	}
	closePrivateViews()
	if ld != nil || lanForm.h != 0 {
		t.Fatal("private view")
	}
}
