package desktop

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"photo-rotator/internal/filing"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestExportLifecycle(t *testing.T) {
	privateTest(t)
	ctx := context.Background()
	c := &localCatalog{rows: map[string]*catalogRow{}}
	src := current.Directories[0]
	for i, text := range []string{"first", "new shot", "first"} {
		dir := filepath.Join(src, fmt.Sprint(i))
		if e := os.Mkdir(dir, 0700); e != nil {
			t.Fatal(e)
		}
		name := filepath.Join(dir, "shot.jpg")
		if e := os.WriteFile(name, []byte(text), 0600); e != nil {
			t.Fatal(e)
		}
		key := catKey(name)
		digest, e := albumFileHash(name)
		if e != nil {
			t.Fatal(e)
		}
		c.paths = append(c.paths, key)
		c.rows[key] = &catalogRow{Digest: digest, CatalogItem: CatalogItem{Path: name, Captured: "2020-07-10", Size: int64(len(text)), Tags: []string{"森林"}, Width: 1920, Height: 1080}}
	}
	var n atomic.Int64
	p, e := filing.Parse([]byte(recipeExample))
	if e != nil {
		t.Fatal(e)
	}
	list, e := collectExport(ctx, c, src, 3, p, &n)
	if e != nil || len(list.entries) != 2 || list.duplicates != 1 || list.entries[0].group != "风光大片" {
		t.Fatal(list, e)
	}
	dest := t.TempDir()
	if runExport(ctx, src, src, list, &n).err == nil {
		t.Fatal("nested export")
	}
	result := runExport(ctx, src, dest, list, &n)
	if result.err != nil || result.ticket.Count != 2 {
		t.Fatal(result, result.err)
	}
	ticket := result.ticket
	copied := filepath.Join(ticket.path(false), "风光大片", "shot (2).jpg")
	if b, e := os.ReadFile(copied); e != nil || string(b) != "new shot" {
		t.Fatal(e, string(b))
	}
	result = swapExport(ctx, ticket)
	if result.err != nil || !result.ticket.Undone {
		t.Fatal(result.err)
	}
	if _, e := os.Stat(copied); !os.IsNotExist(e) {
		t.Fatal(e)
	}
	result = swapExport(ctx, result.ticket)
	if result.err != nil || result.ticket.Undone {
		t.Fatal(result.err)
	}
	if e = os.WriteFile(copied, []byte("modified"), 0600); e != nil {
		t.Fatal(e)
	}
	if swapExport(ctx, ticket).err == nil {
		t.Fatal("moved modified batch")
	}
	if b, e := os.ReadFile(c.rows[c.paths[0]].Path); e != nil || string(b) != "first" {
		t.Fatal("original modified")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if runExport(cancelCtx, src, dest, list, &n).err == nil {
		t.Fatal("cancel ignored")
	}
}
func TestCraftNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	c := ratingFixture(t)
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if !craftRegistered {
		if e := register(craftClass, craftProc, whiteBrush); e != nil {
			t.Fatal(e)
		}
		craftRegistered = true
	}
	h, e := createWindow(0x8000080, craftClass, "", wsPopup, -18000, -18000, 858, 567, 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	setupCraft(h)
	defer closeCraft()
	u := craft
	u.show(idExtensions)
	for id, v := range u.btn {
		if v == 0 {
			t.Fatal(id)
		}
	}
	setText(u.btn[cfEdit], "{}")
	if u.action(cfApply, 0) == nil {
		t.Fatal("malformed rule accepted")
	}
	if e = u.action(cfDefault, 0); e != nil {
		t.Fatal(e)
	}
	if e = u.action(cfApply, 0); e != nil {
		t.Fatal(e)
	}
	deadline := time.Now().Add(3 * time.Second)
	for u.done != nil && time.Now().Before(deadline) {
		u.poll()
		time.Sleep(time.Millisecond)
	}
	if u.tab != idArchiveDesk || u.list == nil || u.list.checked != len(c.paths) {
		t.Fatal(u.tab, u.notice, u.list)
	}
	b, e := privacyReadFile(dataPath(pluginFile))
	if e != nil || !archiveValid(pluginFile, b) {
		t.Fatal(e)
	}
	prefs.Safety = true
	send(h, wmTimer, cfTimer, 0)
	if craftWindow() != 0 {
		t.Fatal("privacy")
	}
}
func TestQuickSnapshot(t *testing.T) {
	c := ratingFixture(t)
	var idx quickIndex
	for i := 0; i < 4500; i++ {
		key := fmt.Sprint(i)
		c.rows[key] = &catalogRow{CatalogItem: CatalogItem{Path: filepath.Join(current.Directories[0], "tile"+key+".jpg")}}
		c.paths = append(c.paths, key)
	}
	ctx := context.Background()
	words := []string{"tile4401"}
	for range 2 {
		if f := idx.find(ctx, c, words); len(f) != 1 {
			t.Fatal(f)
		}
	}
	if idx.current.Load() == nil && !productLowEffects() {
		t.Fatal("missing snapshot")
	}
	c.rows["4401"].Broken = true
	if f := idx.find(ctx, c, words); len(f) != 0 {
		t.Fatal(f)
	}
	c.rows["4401"].Broken = false
	c.rows["4401"].Tags = []string{"warm-gold"}
	c.revision.Add(1)
	if f := idx.find(ctx, c, []string{"gold"}); len(f) == 0 {
		t.Fatal("stale tags")
	}
	if len(idx.find(ctx, c, []string{"tile"})) != 100 {
		t.Fatal("result cap")
	}
	for id := uintptr(idSmartShelf); id <= idExtensions; id++ {
		seen := 0
		for _, it := range quickActions(strings.Fields("")) {
			if it.action == id {
				seen++
			}
		}
		if seen != 1 {
			t.Fatal(id, seen)
		}
	}
}
