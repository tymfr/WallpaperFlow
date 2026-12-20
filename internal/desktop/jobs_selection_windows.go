package desktop

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
)

func init() {
	for zh, en := range map[string]string{
		"甄选强度":     "Strictness",
		"收藏级":      "Collector",
		"上限（0 不限）": "Limit (0 = all)",
		"同组写真择优":   "Best per series",
		"权重 ↓":     "Weights ↓",
		"补选":       "Include",
		"去选":       "Omit",
		"补选和去选仅更新待复核名单。开启自动学习后，AI 会参考你的选择。": "Review changes update the shortlist. Auto learning uses these decisions locally.",
		"手动补选":                     "Manually included",
		"手动去选":                     "Manually omitted",
		"边缘疑似水印或文字":                "Possible watermark or lettering",
		"细节不足，疑似虚焦":                "Low detail or focus",
		"曝光异常，亮暗部细节不足":             "Clipped highlights or shadows",
		"头部贴边，建议人工复核":              "Head near edge, check original",
		"构图或技术质量未达收藏级":             "Framing or quality below collector threshold",
		"已更新待复核名单":                 "Review list updated",
		"已更新名单并学习本机偏好":             "Review list and preferences updated",
		"请核对甄选强度和数量上限（0–1000000）。": "Check strictness and limit (0–1000000).",
		"请选择已完成的先复核甄选任务。":          "Select a finished review-first job.",
		"此项无法调整，请检查原图和隐私设置。":       "Check the source and privacy settings.",
		"可补选未入选图片，或去选待复核图片。":       "Include rejected items or omit shortlisted items.",
		"报告已变化，请刷新后重试。":            "Report changed. Refresh and retry.",
		"名单已更新，保存本机偏好失败。":          "Review list updated. Failed to save preferences.",
		"迁移目录":                     "Relink folder",
		"失效 · ":                    "Missing · ",
		"不可用目录":                    "Unavailable folder",
		"检查下方目录或开始扫描，回收前请核对原图。":    "Check folders below or scan. Verify originals before recycling.",
		"请在扫描结束后选择目录。":             "Select a folder after the scan.",
		"重新定位已移动的图库目录":             "Locate the moved library folder",
		"目录引用已更新。请检查独立屏幕、监听目录和安全壁纸设置。":                                    "Updated. Check dedicated screens, folder watches and safety wallpaper.",
		"原目录\n%s\n新目录\n%s\n\n按相对路径更新图库、收藏、排除项和手动相册，不移动文件。请确认新目录内容与原目录一致。": "From\n%s\nTo\n%s\n\nUpdate library, favorite, exclusion and manual album paths. No files will move. Confirm that the contents match.",
		"新目录不可用。":                                            "New folder unavailable.",
		"请先保存主窗口中的目录更改。":                                     "Save pending folder changes first.",
		"此目录含隐藏项目，请先在隐私中心处理。":                                "Review hidden files in Privacy first.",
		"请确认原目录仍已绑定，且新目录尚未绑定。":                               "Check the old folder and select an unlinked destination.",
		"待复核 %.1f MB  ·  完全重复 %.1f MB  ·  勾选 %d 张 / %.1f MB": "Review %.1f MB  ·  Exact %.1f MB  ·  Selected %d / %.1f MB",
		"例  近30天未播放的横屏人像，AI评分80以上":                           "Example   @unseen-30 @wide @portrait @ai-80",
	} {
		if _, ok := english[zh]; !ok {
			english[zh] = en
		}
	}
}

// Zero retains existing tasks, templates and their incremental cache keys.
var pickLevels = []string{"自定义", "宽松", "标准", "收藏级"}
var pickFloors = []int{0, 45, 60, 78}

func (r *jobRecord) rejectQuality(s jobSpec) bool {
	if s.Selectivity == 0 {
		return false
	}
	q := r.Quality
	var tags []string
	if r.AI != nil {
		tags = r.AI.Tags
	}
	switch {
	case s.Selectivity >= 2 && (strings.Contains(q.Notes, "水印") || slices.Contains(tags, "水印")):
		r.Error = "边缘疑似水印或文字"
	case q.Parts[1] < [4]int{0, 15, 32, 50}[s.Selectivity]:
		r.Error = "细节不足，疑似虚焦"
	case q.Parts[5] < [4]int{0, 5, 24, 42}[s.Selectivity]:
		r.Error = "曝光异常，亮暗部细节不足"
	case s.Selectivity == 3 && slices.Contains(tags, "头部贴边，请核对原图"):
		r.Error = "头部贴边，建议人工复核"
	case s.Selectivity == 3 && (q.Parts[3] < 50 || r.AI != nil && r.AI.Parts[1] < 55):
		r.Error = "构图或技术质量未达收藏级"
	default:
		return false
	}
	r.Reason = resultReject
	return true
}

// Match a run of numbered images within the same folder. Require visual
// agreement as well: a common camera prefix alone is not a photo session.
func seriesKey(path string) string {
	stem := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	trimmed := strings.TrimRight(stem, ")）]")
	prefix := strings.TrimRight(trimmed, "0123456789")
	if prefix == trimmed {
		return ""
	}
	return catKey(filepath.Dir(path)) + "|" + strings.ToLower(strings.TrimRight(prefix, " -_([（"))
}
func (g *pickGroups) matchSeries(r *jobRecord) string {
	key := seriesKey(r.Source.Path)
	if key == "" {
		return ""
	}
	if g.series == nil {
		g.series = make(map[string][]pickRep)
	}
	row := catalogRow{Vector: r.Vector, DHash: r.DHash, CatalogItem: CatalogItem{Width: r.Width, Height: r.Height}}
	var a [512]int8
	var loaded, ok bool
	for _, p := range g.series[key] {
		other := catalogRow{Vector: p.vector, DHash: p.hash, CatalogItem: CatalogItem{Width: p.width, Height: p.height}}
		d := catDistance(&row, &other)
		if d > .23 {
			continue
		}
		if !loaded {
			a, ok = g.vector(r.Digest)
			loaded = true
		}
		if ok {
			if b, found := g.vector(p.digest); found {
				if aiSimilarity(a, b) >= .93 {
					return p.path
				}
				continue
			}
		}
		if d < .102 {
			return p.path
		}
	}
	return ""
}
func (g *pickGroups) keepSeries(r jobRecord) {
	key := seriesKey(r.Source.Path)
	if key != "" && len(g.series[key]) < 64 {
		g.series[key] = append(g.series[key], pickRep{r.Source.Path, r.Digest, r.Width, r.Height, r.DHash, r.Vector})
	}
}

// Review applies to the completed report only. Approval still validates the
// original digest and current privacy restrictions before copying.
func revisePick(j *diskJob, r jobRecord, add bool) error {
	if j == nil || j.Spec.Kind != jobCuration || j.Spec.Approval != "" || (j.State != jobDone && j.State != jobFailed) || !j.Spec.Quality.Review || j.Finished.IsZero() {
		return errors.New("请选择已完成的先复核甄选任务。")
	}
	if privateMode() || vaultHidden(r.Source.Path) || !privacyLocalPath(r.Source.Path) || sensitivePending(r.Digest) || r.Target.Path != "" || r.Width <= 0 || r.Digest == "" || pathIndex(prefs.Excluded, r.Source.Path) >= 0 {
		return errors.New("此项无法调整，请检查原图和隐私设置。")
	}
	if add && r.Reason != resultReject && r.Reason != resultWeak || !add && r.Reason != resultReview {
		return errors.New("可补选未入选图片，或去选待复核图片。")
	}
	if info, err := jobFileInfo(r.Source.Path); err != nil || info != r.Source {
		return errors.New("预览后文件已变化，请重新分析")
	}
	db, err := openJobData(jobs.base)
	if err != nil {
		return err
	}
	defer db.close()
	old, err := lookupDecision(db, j.ID, "", r.Source.Path)
	if err != nil {
		return err
	}
	if old.Reason != r.Reason || old.Source != r.Source || old.Digest != r.Digest {
		return errors.New("报告已变化，请刷新后重试。")
	}
	delta := 1
	r.Reason, r.Error = resultReview, "手动补选"
	if !add {
		delta = -1
		r.Reason, r.Error = resultReject, "手动去选"
	}
	before := j.Stats
	j.Stats.Review += delta
	j.Stats.Rejected -= delta
	if err = writeJobRecord(db, j.ID, r, false); err != nil {
		j.Stats = before
		return err
	}
	if err = jobs.save(); err != nil {
		j.Stats = before
		return errors.Join(err, writeJobRecord(db, j.ID, old, false))
	}
	jobs.notice = "已更新待复核名单"
	if _, off := portraitPolicy(); !off && r.AI != nil {
		if _, ok := aiPickVector(r.Digest); ok {
			f := tasteCurrent()
			f.Feedback = slices.DeleteFunc(slices.Clone(f.Feedback), func(v tasteVote) bool { return v.Digest == r.Digest })
			f.Feedback = append(f.Feedback, tasteVote{Digest: r.Digest, Level: 2 * delta, Portrait: portraitTag(r.AI.Tags)})
			if len(f.Feedback) > 96 {
				f.Feedback = f.Feedback[len(f.Feedback)-96:]
			}
			if err = tasteStore(f); err != nil {
				return errors.New("名单已更新，保存本机偏好失败。")
			}
			jobs.notice = "已更新名单并学习本机偏好"
		}
	}
	return nil
}
