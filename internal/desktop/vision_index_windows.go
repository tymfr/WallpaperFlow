package desktop

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"photo-rotator/internal/photolab"
	"photo-rotator/internal/vision"
)

func visionMode() int {
	aiService.Lock()
	defer aiService.Unlock()
	m := aiService.conf.IndexMode
	if m < 0 || m >= len(visionModes) {
		return vision.Auto
	}
	return m
}
func setVisionMode(mode int) error {
	aiService.Lock()
	defer aiService.Unlock()
	if aiService.state.Running || mode < 0 || mode >= len(visionModes) {
		return errors.New("请等待当前任务完成再切换模型。")
	}
	prior := aiService.conf.IndexMode
	aiService.conf.IndexMode = mode
	if err := aiWriteLocked(); err != nil {
		aiService.conf.IndexMode = prior
		return err
	}
	return nil
}

func visionIndex(path string, thumb image.Image, marks *aiMarks) []string {
	// Called by the local indexing worker only. Never open an original from a paint
	// or search callback, nor infer missing focal lengths from picture content.
	if f, err := os.Open(path); err == nil {
		ex, _ := photolab.ReadEXIF(f)
		f.Close()
		marks.SceneIndexed = true
		marks.Focal = ex.Focal
	}
	v := photolab.Analyze(thumb)
	tags := []string{v.Light, v.Tone}
	if v.Composition != "特征不足" {
		tags = append(tags, v.Composition)
	}
	return tags
}

func sceneDescription(c aiCard) string {
	orientation := "画面"
	if c.Item.Width > c.Item.Height {
		orientation = "横幅"
	} else if c.Item.Height > c.Item.Width {
		orientation = "竖幅"
	}
	tags := styleMerge(c.Item.Tags, c.Tags)
	if len(tags) == 0 {
		return orientation + " · 暂无标签，可手动补充"
	}
	var parts []string
	// Retain the recognition order within each facet. Explicit manual labels
	// precede automatic ones, so corrections are reflected immediately.
	for _, group := range []string{"内容主体", "艺术风格", "情绪氛围", "时间季节", "色彩风格"} {
		for _, tag := range tags {
			if slices.Contains(aiGroups()[group], tag) {
				parts = append(parts, studioTag(tag))
				break
			}
		}
	}
	for _, tag := range tags {
		if strings.HasSuffix(tag, "构图") || strings.HasSuffix(tag, "较亮") || tag == "亮度均衡" || tag == "三分法" || tag == "多重重心" {
			parts = append(parts, tag)
		}
	}
	if len(parts) == 0 {
		parts = tags[:min(4, len(tags))]
	}
	return orientation + "  ·  " + strings.Join(parts, " / ")
}

func tagEvidence(tags []string, v [512]int8) string {
	var length float64
	for _, x := range v {
		length += float64(x) * float64(x)
	}
	if length == 0 {
		return "当前标签无向量证据，可在下方修订。"
	}
	var labels []string
	for _, tag := range tags {
		for i := range aiLabels() {
			p := &aiLabels()[i]
			if p.label != tag {
				continue
			}
			var dot float64
			for j, x := range v {
				dot += float64(x) * float64(p.unit[j])
			}
			labels = append(labels, studioTag(tag)+" "+vision.Support(dot/math.Sqrt(length)))
			break
		}
	}
	if len(labels) == 0 {
		return "推导或自定义标签无 CLIP 匹配等级。"
	}
	return "CLIP 匹配  ·  " + strings.Join(labels, "   ")
}

const visionRulePrefix = "识图 · "

// Saved searches use the same structured predicates on current catalog rows.
// Similarity and text-vector scores are ranking signals, not membership rules.
func (q aiCriteria) dynamic() bool {
	return !q.current && (q.exact != "" || q.visual.Active() || q.minimum > 0 || q.after != 0 || q.notPlayedAfter != 0 || q.favorite || q.omitFav || q.scene || q.blue || q.night || q.people || q.office || q.hd || q.wide || q.large || q.clean || len(q.terms) > 0)
}

func saveVisionRule(name, text string) error {
	text = strings.TrimSpace(text)
	q := aiParseSearch(text, time.Now())
	if !q.dynamic() {
		return errors.New("相似度与自由描述请保存为普通相册。动态相册需要标签、焦距、时间或收藏等条件。")
	}
	book, err := loadAlbums()
	if err != nil {
		return err
	}
	if err = book.save(-1, album{Name: name, Query: visionRulePrefix + text}); err != nil {
		return err
	}
	if albumsUI.window != 0 {
		albumsUI.data = book
		refreshAlbumChoices(len(book.Albums) - 1)
	}
	return nil
}

func visionRuleFilter(text string, now time.Time) func(CatalogItem) bool {
	q := aiParseSearch(text, now)
	if !q.dynamic() || aiPrivate.Load() {
		return func(CatalogItem) bool { return false }
	}
	c := catalogLive.Load()
	excluded := aiExcluded.Load()
	weights := aiProfile()
	return func(it CatalogItem) bool {
		if c == nil || it.Broken || aiPrivate.Load() || vaultHidden(it.Path) {
			return false
		}
		key := catKey(it.Path)
		if excluded != nil && (*excluded)[key] {
			return false
		}
		c.mu.RLock()
		row := c.rows[key]
		if row == nil || row.AI == nil || row.AI.Version != aiVersion || row.Broken {
			c.mu.RUnlock()
			return false
		}
		r, fav := *row, c.favorites[key]
		c.mu.RUnlock()
		if feedbackBlocked(r.Digest) || sensitivePending(r.Digest) {
			return false
		}
		score, pref := 0, 0
		if q.minimum > 0 || q.exact == "猜你喜欢" || q.exact == "潜在喜欢" || slices.Contains(studioModes[7:13], q.exact) {
			pred := taste6Score(r.Digest, r.AutoTags, *r.AI, aiInterest(r.AutoTags, weights))
			score, pref = pred.Total, pred.Personal
		}
		if !q.filter(&r, fav, score, pref, now) {
			return false
		}
		for _, tag := range q.terms {
			// Conditions with alternative spellings or derived metadata are
			// evaluated above. Other visual tags must be present in the index.
			if slices.Contains(q.visual.Tags, tag) || slices.Contains([]string{"人像", "风景", "横屏", "4K", "办公", "夜景", "蓝色"}, tag) {
				continue
			}
			if !slices.Contains(r.Tags, tag) && !slices.Contains(r.AutoTags, tag) {
				return false
			}
		}
		return true
	}
}

func (u *studioUI) saveDynamic() error {
	if u.tab != adSearch || u.incoming != nil || u.mode != "search" || len(u.cards) == 0 || u.tagKey(editText(u.controls[adText])) != u.param {
		return errors.New("请先按当前描述完成一次搜索。")
	}
	if err := saveVisionRule(editText(u.controls[adAlbumName]), u.param); err != nil {
		return err
	}
	u.notice = fmt.Sprintf("已保存动态条件「%s」。仅按本机索引条件更新，不保存语义排序。", u.param)
	return nil
}
