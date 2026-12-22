package desktop

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestAssistant95Parser(t *testing.T) {
	now := time.Date(2026, 12, 5, 0, 0, 0, 0, time.Local)
	for _, s := range append(slices.Clone(assistantExamples95), "人物「小陈」的夜景，AI评分80以上", "人物:小周 我的评分高于90", "去年拍摄的城市", "近6个月的横屏图片", "AI评分低于60的图片，清理复核", "查找2025年5月拍摄的照片", "AI评分>=60 且 AI评分<80", "适合桌面的风景，创建相册") {
		q, e := parseAssistant95(s, now)
		if e != nil || len(q.labels) == 0 {
			t.Errorf("parse %q: %v", s, e)
		}
	}
	for _, s := range []string{"", "清理", "请上传到网上", "删除这些夜景", "AI评分低于60且AI评分至少60", "竖图横图", "手机壁纸双屏", "天气好的时候", "建立相册开始轮换", "AI评分101", "人物「小孙」 人物「小王」", "2026年13月拍摄的夜景", "去年拍摄今年拍摄", "评分高于100", "人物「小孙」并删除", "复制高分横屏", "高分风景创建相册开始轮换"} {
		if q, e := parseAssistant95(s, now); e == nil {
			t.Errorf("accepted %q: %#v", s, q)
		}
	}
	q, e := parseAssistant95("人物「小青」的AI评分高于80且AI评分不高于90的手机壁纸", now)
	if e != nil || !q.phone || q.person != "小青" || q.score[0].low != 81 || q.score[0].high != 90 {
		t.Fatal(q, e)
	}
}
func TestAssistant95Matches(t *testing.T) {
	privateTest(t)
	now := time.Now()
	r := catalogRow{Digest: "a", CatalogItem: CatalogItem{Path: "a.jpg", Width: 1280, Height: 2160, Captured: "2024:04:01 00:00:00", Category: "夜景", Quality: 95, Added: now.AddDate(0, 0, -2).Unix()}}
	a := assistantScan95{now: now, names: map[string]bool{catKey(r.Path): true}, reference: &catalogRow{Digest: "b", CatalogItem: r.CatalogItem}}
	for text, want := range map[string]bool{"与当前壁纸相似": true, "AI评分低于60": false, "我的评分低于60": false, "质量大于94": true, "质量大于95": false, "最近1天新增的照片": false, "最近3天新增的照片": true, "2024年4月拍摄的夜景": true, "2024年5月拍摄的夜景": false, "人物「小王」的竖图": true, "适合桌面的照片": false, "适合手机壁纸的夜景": true} {
		q, e := parseAssistant95(text, now)
		a.query = q
		if e != nil || a.matches(&r) != want {
			t.Errorf("%q parsed %#v err=%v want=%v", text, q, e, want)
		}
	}
	a.query = assistQuery95{person: "小王"}
	clear(a.names)
	if a.matches(&r) {
		t.Fatal("ignored person")
	}
	a.query = assistQuery95{similar: true}
	a.reference.Digest = r.Digest
	if a.matches(&r) {
		t.Fatal("reference returned as similar")
	}
}
func TestAssistant95NativeIntegration(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	privateTest(t)
	paths := journalFixtures(t, 0)
	prefs.Favorites = slices.Clone(paths[:2])
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	if err := register(assistClass95, assistantProc95, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
		t.Fatal(err)
	}
	assistantRegistered95 = true
	h, err := createWindow(0x08000080, assistClass95, title, wsPopup|0x02000000, -18000, -18000, 730, 474, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	u := setupAssistant95(h)
	defer closeAssistant95()
	setText(u.input, "我的收藏")
	send(h, wmCommand, assistRun95, 0)
	waitPhotoLibrary(t, func() bool { u.tick(); return u.pending == nil })
	if len(u.refs) != 2 || u.viewed {
		t.Fatal("search", len(u.refs), editText(u.status))
	}
	if u.save("测试结果", false) == nil {
		t.Fatal("saved before preview")
	}
	saved, position, priorAlbum := gallery, lastGallery, activeAlbum
	defer func() { gallery, lastGallery, activeAlbum = saved, position, priorAlbum }()
	preview := galleryWindow95(t, "WF95AssistantPreviewTest", galleryProc)
	defer user.NewProc("DestroyWindow").Call(preview)
	setupGallery(preview)
	if e := u.action(assistPreview95); e != nil || !u.viewed || len(gallery.tiles) != 2 || gallery.view.browser.active != 1 {
		t.Fatal("gallery preview", e, len(gallery.tiles))
	}
	if err := u.save("测试结果", false); err != nil {
		t.Fatal(err)
	}
	b, err := loadAlbums()
	if err != nil || len(b.Albums[len(b.Albums)-1].Paths) != 2 || b.Playing != "" {
		t.Fatal("saved album", err)
	}
	u.viewed = true
	u.refs[0].digest = "changed"
	if e := u.save("失效结果", false); e == nil {
		t.Fatal("stale reference")
	}
	setText(u.input, "删除所有图")
	if len(u.refs) != 0 || u.viewed {
		t.Fatal("stale preview")
	}
	if err := u.start(); err == nil {
		t.Fatal("unsafe intent")
	}
	q, err := parseAssistant95("喜欢", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	u.query = q
	a, err := u.snapshot()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if refs := a.search(ctx, catalogLive.Load()); len(refs) != 0 {
		t.Fatal("canceled")
	}
	if !strings.Contains(editText(u.criteria), "查找") {
		t.Fatal("criteria")
	}
	closeAssistant95()
	if assistantWindow95() != 0 {
		t.Fatal("window still alive")
	}
}
