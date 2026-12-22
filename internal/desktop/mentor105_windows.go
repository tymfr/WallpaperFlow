package desktop

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

func lesson105(rec photoRecord, book studyBook, report photoReport, now time.Time) string {
	e, v := rec.EXIF, rec.Vision
	facts := strings.TrimSpace(strings.Join([]string{e.Camera, e.Lens, e.Summary()}, " "))
	if facts == "" {
		facts = "未记录机身、镜头或曝光参数"
	}
	cue := "主体位置待确认"
	if v.Confidence >= .25 {
		cue = fmt.Sprintf("主体约在 (%.0f%%, %.0f%%) · 留白 %.0f%%", v.X*100, v.Y*100, v.Space*100)
	}
	likes := researchLikes(report)
	n, evidence := likes.summary(0)
	lesson := studyLesson(v, e, now, 0)
	task := studyTasks[lesson]
	progress := book.Items[rec.Digest]
	if progress.Text == "" {
		progress.Text = "尚无笔记"
	}
	return fmt.Sprintf("文件记录   %s\n画面估计   %s · 高光 %.1f%% · 暗部 %.1f%%\n偏好样本   有构图记录的喜欢作品 %d 张 · %s\n练习建议   %s（累计练习 %d 次）\n%s\n%s\n本图笔记   %s", facts, cue, v.Highlights*100, v.Shadows*100, n, evidence, task.title, book.Skills[lesson], task.look, task.try, progress.Text)
}
func openMentor105() error {
	if privateMode() || !vaultGalleryAllowed() {
		return errPrivateData
	}
	book, e := readStudies()
	if e != nil {
		return e
	}
	report := photoLibraryReport()
	paths := []string{flowPath(flowSlot())}
	for j := len(prefs.Favorites) - 1; j >= 0 && len(paths) < 9; j-- {
		paths = append(paths, prefs.Favorites[j])
	}
	var groups []result105
	seen := map[string]bool{}
	for _, p := range paths {
		if !studyAllowed(p) {
			continue
		}
		r, ok := scoreRow(p)
		if !ok || r.Digest == "" || seen[r.Digest] {
			continue
		}
		seen[r.Digest] = true
		g := result105{label: filepath.Base(p), refs: []galleryRef95{{p, r.Digest}}}
		rec, ready := photoLibraryRequest(p)
		switch {
		case !ready:
			g.info = "正在本机读取拍摄参数和分析画面。稍后点击刷新。"
		case rec.Error != "" || rec.Digest != r.Digest:
			g.info = "分析暂不可用，请检查文件与图库索引。"
		default:
			g.info = lesson105(rec, book, report, time.Now())
		}
		groups = append(groups, g)
	}
	return showReport105(report105{title: "摄影导师 · 从喜欢的作品练习", summary: "当前作品与最多 8 张收藏 · 每日练习随作品和日期变化。", hint: "在练习笔记中记录观察和完成情况。刷新后可回看。", groups: groups, actions: []string{"刷新", "原片分析", "练习笔记", "学习计划", "摄影研究室"}, handle: func(i int, g result105, _ string) error {
		if i == 0 {
			return openMentor105()
		}
		p, e := paths105(g)
		if e != nil {
			return e
		}
		return openPhotoStudio(p[0], []uintptr{0, idPhotoData, idPhotoNotes, idPhotoPlan, psResearch95}[i])
	}})
}
