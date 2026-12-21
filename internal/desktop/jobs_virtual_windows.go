package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

type pickBreakdown struct{ Size, Blur, Marks, Portrait, Preference, Limit, Series int }

func (b *pickBreakdown) add(r jobRecord) {
	if r.Reason == resultCandidate {
		return
	}
	if r.Reason == resultWeak {
		b.Series++
		return
	}
	if r.Reason == resultReject {
		switch {
		case strings.Contains(r.Error, "比例"):
			b.Size++
		case strings.Contains(r.Error, "虚焦") || strings.Contains(r.Error, "纯色"):
			b.Blur++
		case strings.Contains(r.Error, "水印") || r.Error == pickShot || r.Error == pickSeam:
			b.Marks++
		case strings.Contains(r.Error, "审美") || strings.Contains(r.Error, "屏蔽") || strings.Contains(r.Error, "个人评分"):
			b.Preference++
		case r.Error == pickQuota:
			b.Limit++
		}
		return
	}
	if r.AI != nil && portraitTag(r.AI.Tags) && r.Quality.Score >= 75 {
		b.Portrait++
	}
}
func (j *diskJob) reportSummary() string {
	if j.Spec.Kind != jobCuration {
		return tr(j.Spec.Kind) + " · " + tr(j.State) + "    " + j.Spec.Source
	}
	b := j.Stats.Breakdown
	return fmt.Sprintf(tr("重复 %d · 尺寸 %d · 模糊/纯色 %d · 水印/截图/拼接 %d · 偏好 %d · 同组 %d · 超额 %d · 优质人像 %d"), j.Stats.Duplicate, b.Size, b.Blur, b.Marks, b.Preference, b.Series, b.Limit, b.Portrait)
}
func virtualPickPaths(ctx context.Context, d *catDatabase, id string) ([]string, error) {
	var paths []string
	seen := map[string]bool{}
	var corrupt bool
	err := d.query("SELECT record FROM reports WHERE job=? AND reason=? ORDER BY score DESC,path", func(raw string) {
		if ctx.Err() != nil {
			return
		}
		var r jobRecord
		if json.Unmarshal([]byte(raw), &r) != nil || r.Digest == "" {
			corrupt = true
			return
		}
		if seen[r.Digest] || vaultHidden(r.Source.Path) || skipRecommendation(r.Digest) || sensitivePending(r.Digest) || !privacyLocalPath(r.Source.Path) {
			return
		}
		st, e := jobFileInfo(r.Source.Path)
		if e != nil || st != r.Source {
			return
		}
		seen[r.Digest] = true
		paths = append(paths, r.Source.Path)
	}, id, resultReview)
	if corrupt {
		return nil, errors.New("甄选报告损坏，未生成相册。")
	}
	return paths, errors.Join(err, ctx.Err())
}
func saveVirtualPicks(j *diskJob, paths []string) error {
	if privateMode() || vaultLocked() {
		return errors.New("请先解锁")
	}
	name := tr("虚拟甄选") + " " + j.Created.Format("20060102-150405.000")
	if j.Spec.Daily || j.Spec.Auto && j.Spec.AI == pickStudio {
		b, err := loadAlbums()
		if err != nil {
			return err
		}
		for _, a := range b.Albums {
			if a.Query == "" && slices.Equal(a.Paths, paths) {
				return nil
			}
		}
		if j.Spec.Daily {
			name = tr("每日甄选") + " " + j.Created.Format("20060102-150405.000")
		}
	}
	return aiSaveAlbum(name, paths, false)
}
func init() {
	english["虚拟甄选"] = "Virtual picks"
	english["仅建虚拟相册"] = "Album only"
	english["重复 %d · 尺寸 %d · 模糊/纯色 %d · 水印/截图/拼接 %d · 偏好 %d · 同组 %d · 超额 %d · 优质人像 %d"] = "Dupes %d · Size %d · Blur/flat %d · Marks %d · Taste %d · Similar %d · Limit %d · HQ portraits %d"
	english["虚拟相册不复制文件。图库外照片绑定目录后可见。\r\n模板仅保存评分和筛选条件。"] = "Album only skips copying. Add source folders to view external items.\r\nPresets retain scoring and filter options only."
}
