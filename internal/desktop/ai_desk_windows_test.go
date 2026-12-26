package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"
)

func TestAIStudioGeometry(t *testing.T) {
	for i := range studioPageSize {
		b := (&studioUI{}).tileBounds(i)
		if b.Left < 178 || b.Top < 113 || b.Right > 693 || b.Bottom >= 499 {
			t.Fatal(i, b)
		}
		for j := range i {
			a := (&studioUI{}).tileBounds(j)
			if a.Left < b.Right && a.Right > b.Left && a.Top < b.Bottom && a.Bottom > b.Top {
				t.Fatal("overlap", i, j)
			}
		}
	}
	if len(studioModes) != len(studioRanks)+3 {
		t.Fatal("missing mode")
	}
	lang := appearance.Language
	defer func() { appearance.Language = lang }()
	appearance.Language = 2
	for axis, tags := range aiCategories() {
		for _, tag := range append(tags, axis) {
			if strings.IndexFunc(studioTag(tag), func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
				t.Errorf("untranslated %q", tag)
			}
		}
	}
}

// Synthetic view data isolates UI event tests from inference, disk indexing,
// the user's active wallpaper and operating-system power state.
func TestAIStudioNative(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, prior := mainWindow, studio
	defer func() { mainWindow, studio = old, prior }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	const cls = "WallpaperFlowAIStudioTest"
	initStyle()
	defer freeStyle()
	if err := register(cls, studioProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	var cards []aiCard
	root := t.TempDir()
	for n, name := range []string{"星河入梦", "日照金山", "林深见雾", "暮色来信", "月下潮汐", "琥珀沙丘", "山外青山", "春日湖畔", "星夜", "云海"} {
		path := filepath.Join(root, name+".jpg")
		data, err := welcomeArt.ReadFile(fmt.Sprintf("welcome/%d.jpg", n%6+1))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		cards = append(cards, aiCard{Item: CatalogItem{Path: path, Width: 1920, Height: 1080}, Score: 96 - n, Aesthetic: 95, Technical: 94, Fit: 100, Composition: 98, Color: 92, Clean: 97, Preference: 93, Tags: []string{"星空", "湖泊", "蓝色", "宁静"}, Reason: "画质清晰，适合横屏。"})
	}
	dest := os.Getenv("WF_STUDIO_CAPTURE")
	if dest != "" {
		if err := os.MkdirAll(dest, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for language := range 3 {
		appearance = appearanceSettings{Language: language, Theme: 2 - language%2}
		updateTheme()
		h, err := createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, studioW, studioH, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer user.NewProc("DestroyWindow").Call(h)
		mainWindow = h
		canceled := make(chan struct{}, 1)
		setupStudio(h, func(ctx context.Context, mode, q string) ([]aiCard, error) {
			if mode == "like" {
				<-ctx.Done()
				canceled <- struct{}{}
				return nil, ctx.Err()
			}
			if mode == "explore" {
				return nil, nil
			}
			return cards, nil
		}, adModels)
		u := studio
		if u.tab != adModels || u.incoming != nil || u.mode != "" {
			t.Fatal("opening models started a photo query")
		}
		for id := uintptr(adPicks); id <= adScoring; id++ {
			if u.controls[id] == 0 {
				t.Fatalf("missing analysis control %d", id)
			}
		}
		u.setTab(adPicks)
		u.status = aiState{Indexed: len(cards), Economy: true, Fullscreen: true, Battery: true}
		user.NewProc("ShowWindow").Call(h, 4)
		wait := func() {
			t.Helper()
			deadline := time.Now().Add(7 * time.Second)
			for {
				u.pollResults()
				user.NewProc("RedrawWindow").Call(h, 0, 0, 0x101)
				if u.incoming == nil && !u.poll {
					return
				}
				if time.Now().After(deadline) {
					t.Fatal("studio did not idle")
				}
				time.Sleep(16 * time.Millisecond)
			}
		}
		capture := func(name string) {
			t.Helper()
			if dest != "" {
				capturePlayer(t, filepath.Join(dest, fmt.Sprintf("%s-%d.png", name, language)), studioW, studioH)
			}
		}
		press := func(id uintptr) { t.Helper(); send(u.controls[id], 0xf5, 0, 0) }
		wait()
		if len(u.cards) != len(cards) || u.mode != "daily" || u.tab != adPicks {
			t.Fatal("picks", u.mode, len(u.cards))
		}
		capture("ai-studio")
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, 1344, 812, 6)
		wait()
		if u.pageSize() <= 9 || u.dx != 360 || u.dy != 200 {
			t.Fatal("resize", u.dx, u.dy, u.pageSize())
		}
		b := u.tileBounds(9)
		send(h, 0x201, 0, uintptr(b.Left+12)|uintptr(b.Top+12)<<16)
		wait()
		if u.pick != 9 || u.photoAt(point{730 + u.dx, 60}) != 9 {
			t.Fatal("expanded selection", u.pick)
		}
		if dest != "" {
			capturePlayer(t, filepath.Join(dest, fmt.Sprintf("expanded-%d.png", language)), 1344, 812)
		}
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, studioW, studioH, 6)
		wait()
		if u.pick != 9 || u.pageSize() != 9 || u.photoAt(point{190, 130}) != 9 {
			t.Fatal("restore selection", u.pick)
		}
		press(adPrev)
		wait()
		press(adInspect)
		if !u.editing || !strings.Contains(editText(u.controls[adCorrect]), studioTag("星空")) {
			t.Fatal("tags")
		}
		capture("details")
		press(adInspect)
		if u.editing {
			t.Fatal("could not close editor")
		}
		send(h, 0x20a, uintptr(0xff88)<<16, 0)
		if u.pick != studioPageSize {
			t.Fatal("mouse wheel", u.pick)
		}
		press(adPrev)
		send(h, 0x201, 0, uintptr(382+182*65536))
		if u.pick != 1 {
			t.Fatal("selection", u.pick)
		}
		press(adSimilar)
		wait()
		if u.mode != "similar" || u.param != cards[1].Item.Path || u.tab != adSearch {
			t.Fatal("similarity source", u.param)
		}
		setText(u.controls[adText], studioTag("湖泊"))
		press(adFind)
		wait()
		if u.mode != "search" || u.param != "湖泊" {
			t.Fatal("search", u.param)
		}
		press(adTags)
		wait()
		setSelection(u.controls[adAxis], 6)
		send(h, wmCommand, adAxis|1<<16, u.controls[adAxis])
		wait()
		if u.mode != "S+" {
			t.Fatal("quality routing", u.mode)
		}
		press(adPicks)
		press(adLike)
		press(adExplore)
		select {
		case <-canceled:
		case <-time.After(time.Second):
			t.Fatal("previous query not canceled")
		}
		wait()
		if len(u.cards) != 0 {
			t.Fatal("stale cards")
		}
		send(h, 0x20a, uintptr(0xff88)<<16, 0)
		for i, m := range studioModes[3:] {
			setSelection(u.controls[adRank], i+1)
			send(h, wmCommand, adRank|1<<16, u.controls[adRank])
			if u.mode != m {
				t.Error("rank", m, u.mode)
			}
		}
		wait()
		press(adTaste)
		if u.incoming != nil || len(u.cards) != 0 {
			t.Fatal("retained search results")
		}
		press(adPlay)
		capture("play")
		press(adModels)
		u.status = aiState{Indexed: len(cards), Economy: true, Fullscreen: true, Battery: true}
		u.setOptions()
		capture("models")
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, 1344, 812, 6)
		for _, tab := range []uintptr{adModels, adPlay, adTaste, adCurate, adAssistant, adScoring, adCurate} {
			press(tab)
			if u.tab != tab {
				t.Fatal("panel", tab, u.tab, u.notice)
			}
			if tab == adAssistant {
				setText(assistantForm95.input, "test selection")
			}
			if tab >= adCurate {
				p := u.panel(tab)
				if p == nil || !belongs(h, p.h) || p.layout.w != 1184 {
					t.Fatal("not embedded", tab, p)
				}
			}
			if dest != "" && language == 0 {
				user.NewProc("RedrawWindow").Call(h, 0, 0, 0x185)
				capturePlayer(t, filepath.Join(dest, fmt.Sprintf("pane-%d.png", tab)), 1344, 812)
			}
		}
		press(adAssistant)
		if editText(assistantForm95.input) != "test selection" {
			t.Fatal("lost assistant input")
		}
		user.NewProc("ShowWindow").Call(h, 0)
		before := windowBounds(h)
		press(adFullscreen)
		if u.savedStyle == 0 || u.tab != adAssistant {
			t.Fatal("fullscreen entry")
		}
		press(adScoring)
		press(adFullscreen)
		if u.savedStyle != 0 || u.tab != adScoring || windowBounds(h) != before {
			t.Fatal("restore fullscreen", before, windowBounds(h))
		}
		user.NewProc("ShowWindow").Call(h, 4)
		press(adModels)
		user.NewProc("SetWindowPos").Call(h, 0, 0, 0, studioW, studioH, 6)
		u.status = aiStatus()
		u.setOptions()
		if u.tab != adModels || ticked(u.controls[adEco]) != aiStatus().Economy {
			t.Fatal("model state")
		}
		if language == 0 {
			small, err := createWindow(0x08000080, cls, title, wsPopup|0x02300000, -18000, -18000, 820, 495, 0, 0)
			if err != nil {
				t.Fatal(err)
			}
			v := &studioUI{h: small}
			v.fit()
			v.scroll(true, 7)
			v.scroll(false, 7)
			if v.offset.X < 150 || v.offset.Y < 100 {
				t.Fatal("viewport range", v.offset)
			}
			v.scroll(true, 6)
			v.scroll(false, 6)
			if v.offset != (point{}) {
				t.Fatal(v.offset)
			}
			user.NewProc("DestroyWindow").Call(small)
		}
		prefs.Safety = true
		aiDeskTick()
		if aiDeskWindow() != 0 {
			t.Fatal("private view retained")
		}
		prefs.Safety = false
		select {
		case <-u.thumbs.done:
		case <-time.After(5 * time.Second):
			t.Fatal("decoder leaked")
		}
	}
}

// A real temporary catalog and SQLite feature cache feed the public query
// path. Orthogonal test vectors keep similarity order deterministic.
func TestAIStudioQueryIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	deskSession(t)
	old, prior := mainWindow, studio
	defer func() { mainWindow, studio = old, prior }()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	const cls = "WallpaperFlowAIStudioQueryTest"
	if err := register(cls, studioProc, whiteBrush); err != nil && err != syscall.Errno(1410) {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for i := 0; i < 12; i++ {
		catTestPNG(t, dir, fmt.Sprintf("photo-%02d.png", i), 128, 96, color.RGBA{uint8(i * 20), 80, 130, 255})
	}
	current.Directories = []string{dir}
	if err := catalogStart(appBase, current.Directories); err != nil {
		t.Fatal(err)
	}
	defer catalogStop()
	catalogReady = true
	catTestWait(t, 12, func(items []CatalogItem) bool {
		return len(items) == 12 && !slices.ContainsFunc(items, func(item CatalogItem) bool { return item.Thumb == "" })
	})
	db, err := aiDB()
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	c := catalogLive.Load()
	var paths []string
	func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		for i, key := range c.paths {
			r := c.rows[key]
			paths = append(paths, r.Path)
			r.AI = &aiMarks{Version: aiVersion, Aesthetic: 95 - i, Technical: 91, Fit: 90, Color: 80, Clean: 85, Composition: 85}
			r.AutoTags = []string{"星空"}
			if e := c.db.save(r); e != nil {
				t.Fatal(e)
			}
			var vec [512]float32
			vec[i] = 1
			if i == 1 {
				vec[0] = 2
			}
			b, e := json.Marshal(aiFeature{Vision: aiPack(vec[:])})
			if e != nil {
				t.Fatal(e)
			}
			if e = db.query("INSERT INTO features(hash,data) VALUES(?,?)", nil, aiFeatureKey(r.Digest), string(b)); e != nil {
				t.Fatal(e)
			}
		}
	}()
	mainWindow, err = createWindow(0x08000080, cls, title, wsPopup|0x02000000, -18000, -18000, studioW, studioH, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	setupStudio(mainWindow, aiQuery, adPicks)
	u := studio
	defer func() { closeAIDesk(); <-u.thumbs.done }()
	wait := func(n int) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for u.incoming != nil && time.Now().Before(deadline) {
			u.pollResults()
			time.Sleep(time.Millisecond * 4)
		}
		if u.incoming != nil || len(u.cards) != n {
			t.Fatalf("expected %d got %d in %s (%s)", n, len(u.cards), u.mode, u.notice)
		}
	}
	press := func(id uintptr) { send(u.controls[id], 0xf5, 0, 0) }
	wait(12)
	// A user rating must take effect even if the full-screen viewer was
	// opened over the tag editor. Preserve the draft until the user returns.
	u.selectCard(4)
	target := u.cards[4].Item.Path
	u.cards[4].Score = 88
	press(adInspect)
	setText(u.controls[adManual], "尚未提交")
	if err := prepareCatalogViewer(target, rect{-18000, -18000, -17040, -17360}); err != nil {
		t.Fatal(err)
	}
	defer closePhotoViewer()
	view := catViewer.window
	send(view, 0x100, '4', 0)
	send(view, 0x100, '0', 0)
	if u.cards[u.pick].Rated || !catViewer.rating.changed() {
		t.Fatal("typed score applied before explicit save")
	}
	send(view, 0x100, 13, 0)
	if card := u.cards[u.pick]; !card.Rated || card.Score != 40 || card.Original != 88 || card.Preference != 40 || editText(u.controls[adManual]) != "尚未提交" {
		t.Fatal("stale detail or lost tags", card.Score, catViewer.rating.notice)
	}
	send(view, 0x100, 27, 0)
	press(adInspect)
	if len(u.cards) != 11 || u.incoming == nil || u.photoAt(point{200, 140}) != 0 ||
		slices.ContainsFunc(u.cards, func(c aiCard) bool { return c.Item.Path == target }) {
		t.Fatal("the grid must stay usable without the vetoed photo during re-ranking")
	}
	u.selectCard(2)
	keepPath := u.cards[2].Item.Path
	wait(11)
	if u.cards[u.pick].Item.Path != keepPath {
		t.Fatal("background refresh lost a newer selection")
	}
	if slices.ContainsFunc(u.cards, func(c aiCard) bool { return c.Item.Path == target }) {
		t.Fatal("low rating still in daily picks")
	}
	u.query("score", "")
	wait(12)
	u.selectCard(slices.IndexFunc(u.cards, func(c aiCard) bool { return c.Item.Path == target }))
	if u.cards[u.pick].Score != 40 || !u.cards[u.pick].Rated {
		t.Fatal("manual search lost the score")
	}
	source, ok := ratingSource(target)
	if !ok || savePhotoRating(target, source, 98, false) != nil {
		t.Fatal("rerating")
	}
	wait(12)
	if u.cards[u.pick].Item.Path != target || u.cards[u.pick].Score != 98 {
		t.Fatal("selection changed during rerank")
	}
	if err := savePhotoRating(target, source, 0, true); err != nil {
		t.Fatal(err)
	}
	wait(12)
	press(adDaily)
	wait(12)
	i := slices.IndexFunc(u.cards, func(card aiCard) bool { return card.Item.Path == paths[0] })
	if i < 0 {
		t.Fatal("missing source")
	}
	u.selectCard(i)
	press(adSimilar)
	wait(11)
	if u.cards[0].Item.Path != paths[1] || u.cards[0].Similarity < 0.8 {
		t.Fatal("unexpected nearest neighbor")
	}
	press(adNext)
	if u.pick != 9 {
		t.Fatal("pagination")
	}
	press(adPrev)
	press(adInspect)
	setText(u.controls[adCorrect], "湖泊，月亮")
	press(adCorrectSave)
	setText(u.controls[adManual], "窗口测试")
	press(adManualSave)
	item, ok := catalogLookup(paths[1])
	if !ok || !slices.Equal(item.AutoTags, []string{"湖泊", "月亮"}) || !slices.Equal(item.Tags, []string{"窗口测试"}) {
		t.Fatal("tag edit", u.notice, item.AutoTags, item.Tags)
	}
	press(adInspect)
	setText(u.controls[adAlbumName], "相似图片")
	press(adSave)
	b, e := loadAlbums()
	if e != nil || len(b.Albums[len(b.Albums)-1].Paths) != 11 {
		t.Fatal("virtual album omitted off-screen results", e, u.notice)
	}
	setText(u.controls[adText], "湖泊")
	press(adFind)
	wait(1)
	if u.cards[0].Item.Path != paths[1] {
		t.Fatal("edited label missing")
	}
	setText(u.controls[adAlbumName], "湖泊 · 自动收录")
	press(adDynamic)
	saved, err := loadAlbums()
	if err != nil {
		t.Fatal(err)
	}
	dynamic := saved.Albums[len(saved.Albums)-1]
	if dynamic.Query != visionRulePrefix+"湖泊" || len(dynamic.Paths) != 0 || len(dynamic.filter(catalogItems())) != 1 {
		t.Fatal("dynamic search was not persisted", u.notice)
	}
	if err = aiSetTags(paths[2], []string{"湖泊"}); err != nil {
		t.Fatal(err)
	}
	if len(dynamic.filter(catalogItems())) != 2 {
		t.Fatal("newly corrected image not matched")
	}
	if err = aiSetTags(paths[1], []string{"河流"}); err != nil {
		t.Fatal(err)
	}
	if matches := dynamic.filter(catalogItems()); len(matches) != 1 || matches[0].Path != paths[2] {
		t.Fatal("corrected image remained in album")
	}
	u.thumbs.mu.Lock()
	defer u.thumbs.mu.Unlock()
	if len(u.thumbs.cache) > studioPageSize || len(u.thumbs.wanted) != 1 {
		t.Fatal("unbounded thumbnails")
	}
}
