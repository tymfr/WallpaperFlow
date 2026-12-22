package desktop

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestAssets95CrossDisk(t *testing.T) {
	rows := []assetRecord95{
		{path: "C:\\a.jpg", digest: strings.Repeat("a", 64)},
		{path: "C:\\b.jpg", digest: strings.Repeat("a", 64)},
		{path: "D:\\a.jpg", digest: strings.Repeat("a", 64)},
		{path: "E:\\c.jpg", digest: strings.Repeat("a", 64), offline: true},
	}
	markCopies95(rows)
	for i, r := range rows {
		if r.duplicate != (i == 1 || i == 2) || r.cross != (i < 3) {
			t.Fatal(i, r)
		}
	}
}
func TestAssets95RelinkGuard(t *testing.T) {
	c := ratingFixture(t)
	var e error
	c.db, e = openCatDatabase(filepath.Join(t.TempDir(), "assets.sqlite3"))
	if e != nil {
		t.Fatal(e)
	}
	defer c.db.close()
	src, dst := c.rows[c.paths[0]], c.rows[c.paths[6]]
	src.Tags = []string{"Nature", "Moon"}
	src.Plays = 15
	src.LastPlayed = 50
	dst.Tags = []string{"nature"}
	dst.Plays = 2
	dst.LastPlayed = 72
	// Only generated temp fixtures are ever removed.
	if e := os.Remove(src.Path); e != nil {
		t.Fatal(e)
	}
	dirs := inventory95(context.Background(), c, current.Directories)
	if len(dirs) != 1 || dirs[0].missing != 1 || dirs[0].offline != 0 || dirs[0].duplicates != 0 {
		t.Fatal("missing or duplicate classification", dirs)
	}
	u := inventoryWindow95{dirs: dirs}
	i := slices.IndexFunc(dirs[0].rows, func(r assetRecord95) bool { return r.missing })
	from := dirs[0].rows[i]
	to, ok := u.target(from)
	if !ok || to.path != dst.Path {
		t.Fatal("match")
	}
	m := migration95{from: from, to: to}
	if err := migrateAsset95(&m, false); err != nil {
		t.Fatal(err)
	}
	read := func() assetMetadata95 { return snapshotAsset95(c.rows[catKey(dst.Path)]) }
	if g := read(); !slices.Equal(g.tags, []string{"nature", "Moon"}) || g.plays != 15 || g.last != 72 {
		t.Fatal(g)
	}
	if e := migrateAsset95(&m, true); e != nil || !read().equal(m.old) {
		t.Fatal("undo", e)
	}
	if e := migrateAsset95(&m, false); e != nil {
		t.Fatal(e)
	}
	if e := catalogTags(dst.Path, []string{"Edited later"}); e != nil {
		t.Fatal(e)
	}
	if e := migrateAsset95(&m, true); e == nil || !slices.Equal(read().tags, []string{"Edited later"}) {
		t.Fatal("stale undo")
	}
	if err := os.WriteFile(dst.Path, []byte("another file"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := migrateAsset95(&m, false); err == nil {
		t.Fatal("same-name replacement accepted")
	}
	root := filepath.Join(t.TempDir(), "unplugged")
	stale := filepath.Join(root, "cached.jpg")
	c.rows[catKey(stale)] = &catalogRow{CatalogItem: CatalogItem{Path: stale}}
	offline := inventory95(context.Background(), c, []string{root})
	if len(offline) != 1 || offline[0].missing != 0 || offline[0].offline != 1 {
		t.Fatal("offline root")
	}
}

func TestAssets95Native(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !inventoryRegistered95 {
		if err := register(assetsClass95, inventoryProc95, whiteBrush); err != nil {
			t.Fatal(err)
		}
		inventoryRegistered95 = true
	}
	h, e := createWindow(0x08000080, assetsClass95, "", wsPopup|0x02000000, -18000, -18000, 938, 588, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer user.NewProc("DestroyWindow").Call(h)
	setupAssets95(h)
	u := inventoryUI95
	deadline := time.Now().Add(6 * time.Second)
	for u.result != nil && time.Now().Before(deadline) {
		u.poll()
		time.Sleep(time.Millisecond)
	}
	if len(u.matches) != 8 {
		t.Fatal("inventory", len(u.matches), u.notice)
	}
	setSelection(u.filter, 1)
	send(h, wmCommand, inventoryFilter|(1<<16), 0)
	if len(u.matches) != 1 || !u.matches[0].duplicate {
		t.Fatal("duplicates", u.matches)
	}
	dc, _, _ := user.NewProc("GetDC").Call(h)
	u.paint(dc)
	user.NewProc("ReleaseDC").Call(h, dc)
}
