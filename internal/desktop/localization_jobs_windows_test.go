package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode"
)

func TestJobsDynamicLocalization(t *testing.T) {
	old := appearance
	defer func() { appearance = old }()
	path := filepath.Join(t.TempDir(), "软件-重试-100%", "图像.jpg")
	for lang := range 3 {
		appearance.Language = lang
		tests := []struct{ actual, zh, en string }{
			{localizedJobNotice("图片甄选已完成，新增 13，待复核 4，失败 2"), "图片甄选已完成，新增 13，待复核 4，失败 2", "Curate · Complete  +13  Review 4  Failed 2"},
			{localizedJobMessage("保存副本失败：" + path), "保存副本失败：", "Could not save the copy. "},
			{galleryIndexProgress("已索引 315 / 502 · " + path), "已索引 315 / 502 · ", "Indexed 315 / 502 · "},
			{localizedMediaStatus("运行中 · 3 块屏幕"), "运行中 · 3 块屏幕", "Running · Displays: 3"},
			{localizedMediaStatus("已自动暂停 · 游戏或全屏应用"), "已自动暂停 · 游戏或全屏应用", "Paused automatically · Games or fullscreen apps"},
			{localizedMediaStatus("解码视频失败 (0xC00D36C4)"), "解码视频失败 (0xC00D36C4)", "Video decoding failed (0xC00D36C4)"},
			{localizedJobNotes("偏暗、曝光溢出、左侧纹理密集"), "偏暗、曝光溢出、左侧纹理密集", "Dark, Clipping, Busy left edge"},
		}
		for i, tc := range tests {
			want := tr(tc.zh)
			if lang == 2 {
				want = tc.en
			}
			if i == 1 || i == 2 {
				want += path
			}
			if tc.actual != want {
				t.Errorf("language %d case %d, got %q want %q", lang, i, tc.actual, want)
			}
		}
		if localizedJobMessage(path) != path {
			t.Error("OS path changed", lang)
		}
		if lang == 2 && mediaDateLabel(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) != "Fri, Dec 18, 2026" {
			t.Error("English date")
		}
	}
}

func TestJobsTranslatedControls(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	_, baseSpec := jobsFixture(t)
	oldAppearance, oldCurate, oldView := appearance, curateUI, jobView
	oldMedia, oldMediaForm, oldWindow := mediaState, mediaForm, mediaWindow
	defer func() {
		appearance, curateUI, jobView = oldAppearance, oldCurate, oldView
		mediaState, mediaForm, mediaWindow = oldMedia, oldMediaForm, oldWindow
	}()
	instance, _, _ = kernel.NewProc("GetModuleHandleW").Call(0)
	initStyle()
	defer freeStyle()
	create := func(name string, proc func(uintptr, uint32, uintptr, uintptr) uintptr, w, h int32) uintptr {
		if err := register(name, proc, whiteBrush); err != nil && !errors.Is(err, syscall.Errno(1410)) {
			t.Fatal(err)
		}
		wnd, err := createWindow(0x80, name, title, wsPopup|0x02000000, -18000, -18000, w, h, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return wnd
	}
	spec := baseSpec
	spec.Source = filepath.Join(spec.Source, "软件-图库-100%")
	jobs.Templates = []jobTemplate{{Name: "图片甄选", Spec: spec}}
	jobs.Watches = []jobSpec{spec}
	jobs.List = []diskJob{{ID: "job", State: jobPaused, Spec: spec, Stats: jobStats{Scanned: 7, Total: 13, Copied: 5, Review: 2}}}
	jobs.changed()
	jobs.notice = "图片甄选已完成，新增 5，待复核 2，失败 0"
	r := jobRecord{Source: jobFile{Path: filepath.Join(spec.Source, "用户原图.jpg")}, Target: jobFile{Path: filepath.Join(spec.Source, "输出文件.jpg")}, Reason: resultReview, Width: 32, Height: 18, Quality: qualityResult{Score: 70, Notes: "偏暗、细节少或模糊"}}
	db, err := openJobData(appBase)
	if err != nil {
		t.Fatal(err)
	}
	defer db.close()
	if err := saveDecision(db, "job", r); err != nil {
		t.Fatal(err)
	}
	for lang := range 3 {
		func() {
			appearance.Language = lang
			check := func(h uintptr, stringsExpected ...string) {
				value := editText(h)
				for _, want := range stringsExpected {
					if !strings.Contains(value, want) {
						t.Errorf("language %d missing %q in %q", lang, want, value)
					}
				}
				if strings.Contains(value, "%!") {
					t.Errorf("invalid substitutions %s", value)
				}
				if lang == 2 {
					for _, literal := range []string{r.Source.Path, r.Target.Path, spec.Source} {
						value = strings.ReplaceAll(value, literal, "")
					}
					if strings.ContainsFunc(value, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
						t.Errorf("untranslated field %q", value)
					}
				}
			}
			j := create("TestTranslatedJobs", jobsProc, jobsWidth, jobsHeight)
			defer user.NewProc("DestroyWindow").Call(j)
			setupJobs(j)
			check(jobView.notice, "5", "2")
			check(jobView.summary, tr(jobPaused), "7", "13")
			check(jobView.info, spec.Source)
			check(jobView.pause, tr("继续"))
			setSelection(jobView.templates, 1)
			if got := editText(jobView.templates); got != "图片甄选" {
				t.Errorf("preset changed %q", got)
			}
			if got := editText(jobView.watches); got != spec.Source {
				t.Errorf("watch path changed %q", got)
			}
			if err := showJobReport(); err != nil {
				t.Fatal(err)
			}
			check(jobView.heading, tr(jobCuration), tr(jobPaused), spec.Source)
			check(jobView.pageLabel, "1")
			check(jobView.detail, tr(resultReview), tr("清晰度"), r.Source.Path, r.Target.Path)
			if jobView.records[0].Reason != resultReview || jobs.List[0].State != jobPaused {
				t.Error("stored values translated")
			}
			c := create("TestTranslatedCuration", curationProc, curateW, curateH)
			defer user.NewProc("DestroyWindow").Call(c)
			curateUI.managedID = "job"
			setupCuration(c)
			check(curateUI.hint, "80%", "70%")
			check(curateUI.summary, tr(jobPaused), "7", "13")
			check(curateUI.pause, tr("继续甄选"))
			check(curateUI.detail, tr("可在任务中心查看明细。关闭窗口后会继续在后台处理。"))
			check(curateUI.source, spec.Source)
			m := create("TestTranslatedLive", mediaProc, mediaW, mediaH)
			defer user.NewProc("DestroyWindow").Call(m)
			mediaState.options = mediaOptions{Path: spec.Source, Screen: displays.screens[0].id}
			mediaState.failure = ""
			mediaState.note = "运行中 · 2 块屏幕"
			setupMedia(m)
			check(mediaForm.screen, "320", "180")
			check(mediaForm.path, spec.Source)
			check(mediaForm.status, "2")
			mediaTick()
			check(mediaForm.status, tr("动态桌面已关闭，沿用静态壁纸。"))
			if got := jobsSummary(); got != fmt.Sprintf(tr("%d 项待处理"), 1) {
				t.Error(got)
			}
		}()
	}
}
