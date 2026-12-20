package desktop

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVirtualPicksNoCopy(t *testing.T) {
	base, s := jobsFixture(t)
	curationFixture(t, s.Source, "场景1.png", 1)
	curationFixture(t, s.Source, "场景2.png", 2)
	curationFixture(t, s.Source, "场景3.png", 3)
	curationFixture(t, s.Source, "场景4.png", 1)
	s.Virtual = true
	s.Quality.Review = true
	s.MaxPicks = 2
	id, err := jobs.enqueue(s)
	if err != nil {
		t.Fatal(err)
	}
	jobs.dispatch()
	w := jobs.worker
	if w == nil {
		t.Fatal("not dispatched")
	}
	select {
	case <-w.done:
	case <-time.After(30 * time.Second):
		t.Fatal("timeout")
	}
	jobs.finish(w)
	j := jobs.find(id)
	if j == nil || j.State != jobDone || j.Stats.Copied != 0 || j.Stats.Review != 2 || j.Stats.Breakdown.Limit+j.Stats.Duplicate != 2 {
		t.Fatalf("unexpected results %+v", j)
	}
	if _, err = os.Stat(s.Destination); !os.IsNotExist(err) {
		t.Fatal("destination created")
	}
	b, err := loadAlbums()
	if err != nil || len(b.Albums) != len(albumDefaults().Albums)+1 || len(b.Albums[len(b.Albums)-1].Paths) != 2 {
		t.Fatal("missing album", err, jobs.notice)
	}
	s.MaxPicks = 0
	s.Quality.Best = false
	for _, testID := range []string{"unranked", "cached"} {
		w := &jobWork{id: testID}
		stats, e := managedJob(context.Background(), w, base, s, []renderSize{{320, 180}}, nil)
		if e != nil || stats.Copied != 0 || stats.Duplicate != 1 || stats.Review != 3 || len(w.virtual) != 3 {
			t.Fatal(testID, e, stats, len(w.virtual))
		}
	}
}
func TestPrivacyNetworkLockAndAudit(t *testing.T) {
	privateTest(t)
	p := privacyPolicy{Mode: 2, Days: 7, Updates: true, Automatic: true}
	if err := privacySave(p); err != nil {
		t.Fatal(err)
	}
	url := ghAssets + "v1.8.2/WallpaperFlow-1.8.2-x64.wfdiff"
	if !networkFirstRequest(networkUpdate, url) || networkFirstRequest(networkModel, url) || networkFirstRequest(networkUpdate, strings.Replace(url, "v1.8.2/", "v1.8.1/", 1)) || networkFirstRequest(networkUpdate, url+"?path=private.jpg") {
		t.Fatal("origin")
	}
	g, err := issuePermit(networkUpdate, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(g.bind(context.Background()), "GET", url, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, e := privateRoundTrip(&auditRecorder{}, req)
	if e != nil {
		t.Fatal(e)
	}
	out.Body.Close()
	text := privacyLogText()
	if !strings.Contains(text, "github.com") || !strings.Contains(text, "HTTP 200") || strings.Contains(text, "wfdiff") {
		t.Fatal(text)
	}
	if e := privacySave(privacyPolicy{Pinned: true, Days: 7}); e != nil {
		t.Fatal(e)
	}
	privacyStop()
	privacyStart(appBase)
	if !networkPolicy().Pinned || !errors.Is(privacySave(p), errOffline) {
		t.Fatal("pin lost")
	}
	if _, err := issuePermit(networkModel, true, func() bool { return true }); !errors.Is(err, errOffline) {
		t.Fatal(err)
	}
	if err := saveNetworkPolicy(defaultPrivacy(), true); err != nil || networkPolicy().Mode != 0 {
		t.Fatal(err)
	}
}
func TestVaultPrivateHelloFailsClosed(t *testing.T) {
	vaultTestSetup(t)
	if _, e := passportName("../bad"); e == nil {
		t.Fatal("invalid identifier")
	}
	if _, e := passportName(strings.Repeat("ab", 16)); e != nil {
		t.Fatal(e)
	}
	key := bytes.Repeat([]byte{11}, 32)
	cred := vaultCredential{Verify: vaultCheck(key)}
	if !passportKeyValid(cred, key) || passportKeyValid(cred, key[:30]) || passportKeyValid(cred, bytes.Repeat([]byte{12}, 32)) {
		t.Fatal("private verifier")
	}
	if err := (&vaultDialog{page: vaultPrivate}).privateHello(); err == nil {
		t.Fatal("orphaned dialog")
	}
	if err := (&vaultDialog{page: vaultPrivate}).authorize(true); err == nil {
		t.Fatal("application Hello bypassed private key")
	}
}
