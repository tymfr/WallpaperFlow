package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"photo-rotator/internal/lanshare"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLANLocalAliasPersistenceAndDHCP(t *testing.T) {
	privateTest(t)
	path := dataPath(lanJournalName)
	j := openLANJournal(path)
	id, other := lanshare.NewCode(), lanshare.NewCode()
	if e := j.saveName("", "我的台式机"); e != nil {
		t.Fatal(e)
	}
	if e := j.saveName(id, "  公司笔记本 "); e != nil {
		t.Fatal(e)
	}
	if e := j.saveName("192.168.1.1", "IP备注"); e == nil {
		t.Fatal("allowed IP alias")
	}
	if e := j.saveName(id, "abc\nxyz"); e == nil {
		t.Fatal("multiline")
	}
	if e := j.saveName(id, strings.Repeat("家", 33)); e == nil {
		t.Fatal("overlong")
	}
	raw, e := os.ReadFile(j.namesPath())
	if e != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte("公司笔记本")) {
		t.Fatal("unprotected aliases", e)
	}
	j.add(lanRecord{Transfer: lanshare.Transfer{Device: id, Address: "192.168.1.57", Name: "W-PC", Digest: strings.Repeat("b", 64)}})
	if e := j.flush(time.Now()); e != nil {
		t.Fatal(e)
	}
	next := openLANJournal(path)
	d := lanDisk{history: next}
	n := next.names.Load()
	if d.DeviceName() != "我的台式机" || n.Aliases[id] != "公司笔记本" {
		t.Fatal("alias leaked as host name or lost on restart")
	}
	live := []lanshare.Peer{{Address: "192.168.1.30", Device: id, Name: "W-PC"}, {Address: "192.168.1.57", Device: other, Name: "W-PC"}}
	m := n.computers(next.snapshot(time.Now()), live, true)
	if len(m) != 2 || m[id].title() != "公司笔记本" || m[id].addr != live[0].Address || m[other].title() != "W-PC" || m[other].alias != "" {
		t.Fatal("same name or address confused identities")
	}
	if e := next.flush(time.Now().Add(25 * time.Hour)); e != nil {
		t.Fatal(e)
	}
	j = openLANJournal(path)
	if len(j.rows) != 0 || j.names.Load().Aliases[id] != "公司笔记本" {
		t.Fatal("alias should outlive records")
	}
	if e = j.saveName(id, ""); e != nil {
		t.Fatal(e)
	}
	if e = j.saveName("", ""); e != nil {
		t.Fatal(e)
	}
	n = openLANJournal(path).names.Load()
	if len(n.Aliases) != 0 || n.broadcastName() != n.host {
		t.Fatal("reset failed")
	}
}
func TestLANComputerEditorNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cfg := autoFixture(t)
	prior := recentLAN
	recentLAN = nil
	defer func() { recentLAN = prior }()
	initStyle()
	defer freeStyle()
	defer closeLANShare()
	j := lanHistory()
	for _, ip := range []string{"192.168.1.2", "192.168.1.3"} {
		j.add(lanRecord{Transfer: lanshare.Transfer{Device: lanshare.NewCode(), Address: ip, Name: "工作站", Digest: strings.Repeat("c", 64)}, Path: filepath.Join(cfg.Dirs[0], "sample.jpg")})
	}
	if e := openLANShare(); e != nil {
		t.Fatal(e)
	}
	send(lanForm.buttons[lanDevices], 0xf5, 0, 0)
	if ld == nil || ld.kind != lanDevices || len(ld.peers) != 2 {
		t.Fatal("device list")
	}
	key := ld.editor.key
	setText(ld.editor.local, "家里台式机")
	send(ld.h, wmCommand, lnSaveLocal, 0)
	if !strings.Contains(editText(lanForm.localName), "家里台式机") {
		t.Fatal("local name")
	}
	setText(ld.editor.alias, "公司电脑")
	ld.refreshNames()
	if editText(ld.editor.alias) != "公司电脑" {
		t.Fatal("refresh lost input")
	}
	send(ld.h, wmCommand, lnSaveAlias, 0)
	if j.names.Load().Aliases[key] != "公司电脑" || !strings.Contains(ld.lastLines[0], "公司电脑") {
		t.Fatal("alias edit")
	}
	send(ld.h, wmCommand, lnHistory, 0)
	if ld == nil || ld.kind != lanRecords || len(ld.rows) != 1 || ld.rows[0].Device != key || !strings.Contains(ld.lastLines[0], "公司电脑") {
		t.Fatal("alias records")
	}
	setSelection(ld.combo, 0)
	setText(ld.query, "公司电脑")
	send(ld.h, wmCommand, ldRefresh, 0)
	if len(ld.rows) != 1 || ld.rows[0].Device != key {
		t.Fatal("remark search")
	}
	send(ld.h, wmCommand, lanDevices, 0)
	if ld == nil || ld.editor == nil || !slices.Contains(ld.peers, key) {
		t.Fatal("manage from records")
	}
	send(ld.h, wmCommand, lnRemove, 0)
	if j.names.Load().Aliases[key] != "" || !strings.Contains(ld.lastLines[0], "工作站") {
		t.Fatal("clear alias")
	}
	closePrivateViews()
	if ld != nil || lanForm.h != 0 {
		t.Fatal("private view")
	}
}
