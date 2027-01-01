package desktop

import (
	"bytes"
	"encoding/json"
	"image/color"
	"net/netip"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"photo-rotator/internal/lanshare"
)

func TestCloud20IntentConsentIsolationAndReplay(t *testing.T) {
	cfg := autoFixture(t)
	d := lanNewDisk(cfg.Dirs)
	if err := d.initCloud20(cfg.Code); err != nil {
		t.Fatal(err)
	}
	c := d.cloud
	peer, unknown := lanshare.NewCode(), lanshare.NewCode()
	c.cfg.Strict = true
	c.cfg.Access[peer] = 1
	c.cfg.Seen[peer] = cloudSeen20{Name: "客厅电脑"}
	if e := c.persist(); e != nil {
		t.Fatal(e)
	}
	if d.AllowDevice(unknown) || d.AllowDevice("") || !d.AllowDevice(peer) || d.CloudData(unknown) != nil {
		t.Fatal("access")
	}
	r := cloudIntent20{strings.Repeat("b", 64), lanshare.NewCode(), true}
	c.cfg.Out[r.Digest] = r
	c.publish()
	if bytes.Contains(d.CloudData(peer), []byte(r.Digest)) {
		t.Fatal("default")
	}
	c.cfg.Review = true
	c.publish()
	if bytes.Contains(d.CloudData(peer), []byte(r.Digest)) {
		t.Fatal("one sided")
	}
	data, _ := json.Marshal(cloudEnvelope20{Version: 1, Review: true, Requests: []cloudIntent20{r}})
	d.cloudReceive20(peer, data)
	if len(c.incoming) != 1 {
		t.Fatal("missing proposal")
	}
	c.process(d, <-c.incoming)
	if len(c.cfg.Pending) != 1 || len(c.blocked) != 0 {
		t.Fatal("remote write without review")
	}
	msg := d.CloudData(peer)
	if !bytes.Contains(msg, []byte(r.Digest)) || bytes.Contains(msg, []byte("客厅电脑")) || bytes.Contains(msg, []byte(cfg.Code)) {
		t.Fatal("wire")
	}
	local := lanNewDisk(cfg.Dirs)
	if e := local.initCloud20(cfg.Code); e != nil || len(local.cloud.cfg.Pending) != 1 || local.AllowDevice(unknown) {
		t.Fatal(e, "restart")
	}
	k := peer + ":" + r.Digest
	c.cfg.Done[k+":"+r.Token] = true
	delete(c.cfg.Pending, k)
	d.cloudReceive20(peer, data)
	c.process(d, <-c.incoming)
	if len(c.cfg.Pending) != 0 {
		t.Fatal("request replay")
	}
	d.cloudReceive20(peer, bytes.ReplaceAll(data, []byte(r.Digest), []byte("../unexpected")))
	d.cloudReceive20(unknown, data)
	if len(c.incoming) > 0 {
		t.Fatal("malformed pending request")
	}
	if err := local.initCloud20(lanshare.NewCode()); err != nil || local.cloud.cfg.Review || len(local.cloud.cfg.Pending) != 0 {
		t.Fatal("wrong group")
	}
	if e := os.WriteFile(dataPath(c.filename()), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := local.initCloud20(cfg.Code); e == nil {
		t.Fatal("loaded insecure permissions")
	}
}
func TestCloud20RecycleRestartRestoreAndPermanent(t *testing.T) {
	cfg := autoFixture(t)
	p := catTestPNG(t, cfg.Dirs[0], "样张.png", 51, 40, color.RGBA{11, 20, 55, 255})
	d := lanNewDisk(cfg.Dirs)
	if e := d.initCloud20(cfg.Code); e != nil {
		t.Fatal(e)
	}
	if _, e := d.scan(t.Context()); e != nil {
		t.Fatal(e)
	}
	digest, e := albumFileHash(p)
	if e != nil {
		t.Fatal(e)
	}
	id, _ := cloudID20(digest)
	f, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	old := sharing
	defer func() { sharing = old }()
	sharing = &lanJob{disk: d}
	book := recycleBook{}
	if e := book.move(p, digest, f.Size(), cfg.Dirs); e != nil {
		t.Fatal(e)
	}
	if !d.Has(id) || !d.cloudBlocked(id) || len(d.List()) != 0 {
		t.Fatal("recycle not blocked")
	}
	empty := lanNewDisk(cfg.Dirs)
	if e := empty.initCloud20(cfg.Code); e != nil || !empty.Has(id) {
		t.Fatal("recycle lost on restart", e)
	}
	if e := book.restore(0, cfg.Dirs); e != nil {
		t.Fatal(e)
	}
	if d.cloudBlocked(id) {
		t.Fatal("restored file blocked")
	}
	if _, e := d.scan(t.Context()); e != nil || len(d.List()) != 1 {
		t.Fatal("restored missing", e)
	}
	if e := book.move(p, digest, f.Size(), cfg.Dirs); e != nil {
		t.Fatal(e)
	}
	if e := purgeRecord(&book, 1, cfg.Dirs); e != nil {
		t.Fatal(e)
	}
	if e := empty.initCloud20(cfg.Code); e != nil || !empty.Has(id) {
		t.Fatal("purged photo redownloaded", e)
	}
}
func TestCloud20NativeBrowser(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cfg := autoFixture(t)
	old := recentLAN
	recentLAN = nil
	defer func() { recentLAN = old }()
	initStyle()
	defer freeStyle()
	defer closeLANShare()
	p := catTestPNG(t, cfg.Dirs[0], "画片.png", 45, 43, color.RGBA{16, 47, 83, 255})
	digest, e := albumFileHash(p)
	if e != nil {
		t.Fatal(e)
	}
	id := lanshare.NewCode()
	j := lanHistory()
	for i := range 13 {
		j.add(lanRecord{Transfer: lanshare.Transfer{Device: id, Name: "书房", Received: true, Digest: digest, Failed: i == 0}, Path: p})
	}
	if e := openLANShare(); e != nil {
		t.Fatal(e)
	}
	send(lanForm.buttons[lanHub20], 0xf5, 0, 0)
	v := hub20
	if v == nil || v.tab != chDevices {
		t.Fatal("hub")
	}
	if e := j.saveName("", "测试工作站"); e != nil {
		t.Fatal(e)
	}
	d := lanNewDisk(cfg.Dirs)
	if e := d.initCloud20(cfg.Code); e != nil {
		t.Fatal(e)
	}
	d.cloud.cfg.Seen[id] = cloudSeen20{Kind: "desktop", Name: "书房电脑", Address: "192.0.2.7", Count: 121, Bytes: 524280000, At: time.Now()}
	d.cloud.cfg.Seen[lanshare.NewCode()] = cloudSeen20{Kind: "laptop", Name: "笔记本", Address: "192.0.2.5", Count: 83, Bytes: 100000000, At: time.Now()}
	oldJob := sharing
	sharing = &lanJob{disk: d, session: &lanshare.Session{}, network: lanshare.Binding{Prefix: netip.MustParsePrefix("192.0.2.3/24")}}
	defer func() { sharing = oldJob }()
	v.refresh(true)
	if len(v.current) != 3 {
		t.Fatal("missing offline cards")
	}
	capture := func(s string) {
		if name := os.Getenv("WF_HUB20_PREVIEW"); name != "" {
			previous := mainWindow
			mainWindow = v.h
			defer func() { mainWindow = previous }()
			user.NewProc("RedrawWindow").Call(v.h, 0, 0, 0x185)
			capturePlayer(t, name+s+".png", 888, 564)
		}
	}
	capture("-devices")
	sharing = oldJob
	send(v.h, wmCommand, chTransfers, 0)
	capture("-browser")
	if len(v.current) != 13 || len(v.cards()) != 8 {
		t.Fatal("rows", len(v.current))
	}
	send(v.h, wmCommand, chSelect, 0)
	send(v.h, wmCommand, chNext, 0)
	if len(v.cards()) != 5 || len(v.chosen) != 8 {
		t.Fatal("paging lost selection")
	}
	v.showTransfers(id, 5, "")
	if len(v.current) != 1 || v.current[0].stat.Failed != 1 || len(v.chosen) != 0 {
		t.Fatal("failed rows")
	}
	v.showTransfers(id, 2, "")
	if len(v.current) != 12 {
		t.Fatal("received counted failures")
	}
	if !cloudPhotoOK20(v.current[0]) {
		t.Fatal("photo unavailable")
	}
	j.mu.Lock()
	for i := range j.rows {
		j.rows[i].At = time.Now().Add(-25 * time.Hour)
	}
	j.mu.Unlock()
	v.refresh(true)
	if len(v.current) != 0 {
		t.Fatal("expiry")
	}
	closePrivateViews()
	if hub20 != nil {
		t.Fatal("not closed")
	}
}
func TestCloud20LookScope(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	autoFixture(t)
	old := appearance
	defer func() { appearance = old; personalClose20() }()
	appearance = appearanceSettings{Language: 1, Welcomed: true, PanelRatio: 62, ReduceMotion: true}
	if e := atomicJSON(dataPath("appearance.json"), appearance); e != nil {
		t.Fatal(e)
	}
	look := pValue20(pLookSettings20{Theme: 2, NoGlow: true})
	if !pValid20(pLookKey20, look) || pValid20(pLookKey20, pValue20(pLookSettings20{Theme: 8})) || pValid20(pLookKey20, pValue20(appearance)) {
		t.Fatal("theme allowlist")
	}
	raw := pInbound20(t, map[string]string{pLookKey20: look}, 1)
	if len(personalFilter20(raw, 1<<pRule20)) != 0 {
		t.Fatal("theme without consent")
	}
	if e := pLocal20("look").options(1 << pLook20); e != nil {
		t.Fatal(e)
	}
	status := personalImport20("look", "study", map[string]string{}, raw)
	var stored appearanceSettings
	if e := readJSON("appearance.json", &stored); e != nil || stored.Theme != 2 || !stored.NoGlow || stored.Language != 1 || !stored.Welcomed || stored.PanelRatio != 62 || !stored.ReduceMotion {
		t.Fatal(e, status, stored)
	}
}
