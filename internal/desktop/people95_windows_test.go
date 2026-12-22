package desktop

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPeople95Truth(t *testing.T) {
	// Twelve independent probes, fixed labels. Never infer truth from policy output.
	type totals struct{ wrong, missed, deferred int }
	for mode, want := range []totals{{1, 1, 3}, {0, 2, 4}, {1, 0, 4}} {
		var got totals
		for _, q := range []struct {
			x, y byte
			same bool
		}{
			{100, 0, true}, {90, 43, true}, {70, 71, true}, {55, 84, true}, {35, 94, true}, {28, 96, true},
			{70, 71, false}, {50, 86, false}, {23, 97, false}, {0, 100, false}, {1, 100, false}, {0, 99, false},
		} {
			rows := []personMember{sampleFace("ref", "A", 100, 0, 0), sampleFace("test", "", q.x, q.y, 0)}
			if err := groupPeople(context.WithValue(context.Background(), peopleTierKey{}, mode), rows); err != nil {
				t.Fatal(err)
			}
			r := rows[1]
			switch {
			case r.Suggest != "":
				got.deferred++
			case r.Name == "A" && !q.same:
				got.wrong++
			case r.Name != "A" && q.same:
				got.missed++
			}
		}
		t.Logf("tier %d, synthetic probes 12, wrong=%d missed=%d deferred=%d", mode, got.wrong, got.missed, got.deferred)
		if got != want {
			t.Errorf("tier %d: %+v", mode, got)
		}
	}
}

func TestPeople95DynamicBackup(t *testing.T) {
	c := ratingFixture(t)
	old := localProtection.Swap(true)
	defer localProtection.Store(old)
	people.base = t.TempDir()
	people.mode = 2
	defer peopleStop()
	d, e := peopleDB(people.base)
	if e != nil {
		t.Fatal(e)
	}
	a, b := c.rows[c.paths[0]], c.rows[c.paths[1]]
	photo := personFixture(a.Path, "", 100, 0)
	photo.Digest = a.Digest
	photo.Manual = map[string]string{"face/0": "River"}
	if e := peopleWrite(d, photo); e != nil {
		t.Fatal(e)
	}
	d.close()
	members := append(photo.entries(true), personMember{Path: b.Path, Digest: b.Digest, Name: "River", Source: "AI 匹配"})
	token := peoplePrefix95 + "test"
	cfg := peopleSettings95{Tier: 1, Cards: map[string]personCard95{"River": {Alias: "R", Pinned: true}}, Rules: map[string]string{token: "River"}}
	if err := savePeopleSettings95(cfg); err != nil {
		t.Fatal(err)
	}
	people.settings95 = peopleSettings95{}
	loadPeopleSettings95()
	publishPeople95(members)
	if !slices.Equal(personPaths95("r"), []string{a.Path}) || peopleTitle95("River") != "★ River · R" {
		t.Fatal("alias / pin / AI match leaked")
	}
	al := album{Name: "live", Query: token}
	items := []CatalogItem{a.CatalogItem, b.CatalogItem}
	if g := screenMatches(al, items); len(g) != 1 || !g[catKey(a.Path)] {
		t.Fatal(g)
	}
	before := playbackAlbum
	defer func() { playbackAlbum = before }()
	setPlaybackAlbum(al)
	if n, err := backupPeople95(); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	raw, err := os.ReadFile(filepath.Join(people.base, peopleDir, peopleBackupFile95))
	if err != nil || !bytes.HasPrefix(raw, []byte(privateHeader)) || bytes.Contains(raw, []byte("River")) {
		t.Fatal("unencrypted")
	}
	snap, err := readSnapshot95()
	if err != nil {
		t.Fatal(err)
	}
	// Restore a lost mark. Leave a subsequent explicit rejection untouched.
	edit := personEdit{member: members[0], forget: true}
	if _, e := applyPersonEdits(people.base, []personEdit{edit}); e != nil {
		t.Fatal(e)
	}
	if n, e := restorePeople95(snap); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	edit.forget = false
	if _, e := applyPersonEdits(people.base, []personEdit{edit}); e != nil {
		t.Fatal(e)
	}
	if n, e := restorePeople95(snap); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	orig := a.Digest
	a.Digest = "changed"
	if len(al.filter(items)) != 0 {
		t.Fatal("replaced photo exposed")
	}
	a.Digest = orig
	people.mode = 0
	publishPeople95(nil)
	if len(albumQueue([]string{a.Path, b.Path})) != 0 || playbackAlbum.fallback || len(personPaths95("River")) != 0 {
		t.Fatal("fallback after revocation")
	}
	if e := peopleClear(people.base); e != nil {
		t.Fatal(e)
	}
	for _, file := range []string{peopleSettingsFile95, peopleBackupFile95} {
		if _, e := os.Stat(filepath.Join(people.base, peopleDir, file)); !os.IsNotExist(e) {
			t.Fatal("left data", file)
		}
	}
}
