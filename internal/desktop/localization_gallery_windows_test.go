package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestGalleryLocalizedMessages(t *testing.T) {
	old := appearance
	defer func() { appearance = old }()
	const file = "E:\\测试目录\\已恢复-照片 100%.png"
	for _, lang := range []int{0, 1, 2} {
		appearance.Language = lang
		if got := galleryIndexProgress("已索引 7 / 12 · " + file); got != fmt.Sprintf(tr("已索引 %d / %d"), 7, 12)+" · "+file {
			t.Fatal(lang, got)
		}
		if got := galleryError(fmt.Errorf("下载未完成，请更换来源或离线导入。%w", errors.New(file))); got != tr("下载未完成，请更换来源或离线导入。")+file {
			t.Fatal(lang, got)
		}
		if got := galleryRecommendation("本时段停留较久 · 暂缓至 2026-11-02"); got != tr("本时段停留较久")+" · "+tr("暂缓至 ")+"2026-11-02" {
			t.Fatal(lang, got)
		}
		if got := galleryCategory(CatalogItem{Category: "未播放", Tags: []string{"未播放"}}); got != "未播放" {
			t.Fatal("manual label changed", got)
		}
		if got := galleryCategory(CatalogItem{Category: "深色", Predicted: "深色"}); got != "深色" {
			t.Fatal("prediction changed", got)
		}
		if got := albumNameForList(album{Name: "我的最爱"}); got != "我的最爱" {
			t.Fatal("manual album name changed", got)
		}
		if got := albumNameForList(albumDefaults().Albums[0]); got != tr("我的最爱") {
			t.Fatal("builtin album not localized", got)
		}
		_, _, err := galleryQuery("width=目录")
		if err == nil || galleryError(err) != fmt.Sprintf(tr("筛选条件 %q 无效，请查看筛选说明。"), "width=目录") {
			t.Fatal(lang, err, galleryError(err))
		}
		// Search expressions and metadata remain locale-invariant.
		if galleryDate(0) != "未知" || len(filterItems([]CatalogItem{{Path: file, Width: 2200, Height: 1300, Quality: 91}}, 2, 0, "横屏 quality>=90")) != 1 {
			t.Fatal("search changed", lang)
		}
		if !strings.Contains(tr(galleryHelp), "width>=1920") || !strings.Contains(tr(galleryHelp), "plays=0") {
			t.Fatal("filter syntax lost")
		}
		if lang == 2 {
			for _, key := range []string{galleryDetailFormat, galleryHelp, clipDownloadFormat, clipScanFormat, clipResultFormat, "图片详情", "第 %d 组  ·  %d 张    %s", "恢复到原位置？\n"} {
				if tr(key) == key || strings.Count(key, "%") != strings.Count(tr(key), "%") {
					t.Fatal("missing or malformed mapping", key)
				}
			}
			if got := galleryRecommendation("本时段快速跳过 · 画质优秀"); got != "Often skipped at this hour · High quality" {
				t.Fatal(got)
			}
		}
	}
}

func localizedGalleryControlText(t *testing.T, h, id uintptr) string {
	t.Helper()
	var buf [2048]uint16
	n, _, _ := user.NewProc("SendMessageW").Call(h, id, 0, uintptr(unsafe.Pointer(&buf[0])))
	if int32(n) < 0 || n >= uintptr(len(buf)) {
		t.Fatal("control text unavailable")
	}
	return syscall.UTF16ToString(buf[:])
}

func TestGalleryLocalizedNativeWindows(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	isolatedSession(t)
	oldAppearance, oldGallery, oldAlbums, oldDupes, oldAI := appearance, gallery, albumsUI, duplicatesUI, galleryAI
	defer func() {
		appearance, gallery, albumsUI, duplicatesUI, galleryAI = oldAppearance, oldGallery, oldAlbums, oldDupes, oldAI
	}()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	create := func(name string, proc func(uintptr, uint32, uintptr, uintptr) uintptr, w, h int32) uintptr {
		cls := "TestLocalized" + name
		if err := register(cls, proc, whiteBrush); err != nil && err != syscall.Errno(1410) {
			t.Fatal(err)
		}
		handle, err := createWindow(0x80, cls, title, wsPopup|0x02000000, -18000, -18000, w, h, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return handle
	}
	for _, lang := range []int{0, 1, 2} {
		func() {
			appearance.Language = lang
			item := CatalogItem{Path: filepath.Join(appBase, "目录_图片 100%.png"), Quality: 89, Width: 1920, Height: 1080, Category: "我的收藏", Tags: []string{"我的收藏", "已恢复"}, Predicted: "图片详情"}
			wall = &playlist{shown: photoSet{item.Path}, locks: map[int]string{0: item.Path}}
			g := create("Gallery", galleryProc, galleryWidth, galleryHeight)
			defer user.NewProc("DestroyWindow").Call(g)
			setupGallery(g)
			gallery.tiles = []tile{{item: item, screen: 0}}
			galleryDetails(true)
			if got := editText(gallery.title); got != filepath.Base(item.Path) {
				t.Fatal("filename changed", got)
			}
			if got := editText(gallery.tags); got != "我的收藏, 已恢复" {
				t.Fatal("tags changed", got)
			}
			if got := editText(gallery.desc); !strings.Contains(got, "我的收藏") || !strings.Contains(got, "图片详情") || strings.Contains(got, "%!") {
				t.Fatal("localized metadata", got)
			}
			if got := editText(gallery.pageLabel); got != fmt.Sprintf(tr("%d / %d 页  ·  %d 项"), 1, 1, 1) {
				t.Fatal("page label", got)
			}
			if got := localizedGalleryControlText(t, gallery.target, 0x148); got != fmt.Sprintf(tr("屏幕 %d"), 1)+tr(" · 锁定") {
				t.Fatal("display list", got)
			}
			h := create("Albums", albumProc, albumsW, albumsH)
			defer user.NewProc("DestroyWindow").Call(h)
			albumsUI.data = albumBook{Albums: []album{{Name: "我的最爱", Paths: []string{item.Path}}}}
			albumsUI.candidate = item.Path
			setupAlbums(h)
			if got := localizedGalleryControlText(t, albumsUI.list, 0x189); got != tr("手动   ")+"我的最爱" {
				t.Fatal(lang, got)
			}
			if got := editText(albumsUI.notice); !strings.Contains(got, filepath.Base(item.Path)) || !strings.Contains(got, tr("图库选中   ")) {
				t.Fatal(lang, got)
			}
			d := create("Duplicates", duplicatesProc, duplicatesW, duplicatesH)
			defer user.NewProc("DestroyWindow").Call(d)
			setupDuplicates(d)
			duplicatesUI.data = []dupeGroup{{members: []CatalogItem{item, item}}}
			duplicateSelectGroup()
			if got := editText(duplicatesUI.detail); got != tr("保留   ")+item.Path {
				t.Fatal(lang, got)
			}
			if got := localizedGalleryControlText(t, duplicatesUI.list, 0x189); !strings.Contains(got, filepath.Base(item.Path)) || strings.Contains(got, "%!") {
				t.Fatal(lang, got)
			}
			a := create("AI", aiProc, 650, 502)
			defer user.NewProc("DestroyWindow").Call(a)
			galleryAI.last = fmt.Sprintf(tr(clipResultFormat), 1, 0, "[风景 人像]")
			setupAI(a)
			if got := editText(galleryAI.result); !strings.Contains(got, "[风景 人像]") || strings.Contains(got, "%!") {
				t.Fatal("AI output", lang, got)
			}
			if lang == 1 && !strings.Contains(editText(gallery.desc), "播放") {
				t.Fatal(editText(gallery.desc))
			}
			if lang == 2 && (!strings.Contains(editText(gallery.desc), "Added") || !strings.Contains(editText(galleryAI.result), "Tagged")) {
				t.Fatal("missing English", editText(gallery.desc), editText(galleryAI.result))
			}
		}()
	}
}
